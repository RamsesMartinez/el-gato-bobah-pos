package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
)

// maxBytesDeAviso acota el cuerpo ANTES de leerlo. Un aviso de la plataforma son unos cientos de
// bytes: cuatro campos y una liga. El techo es holgado y su razón de ser es que nadie pueda hacer
// que este proceso lea un cuerpo arbitrariamente grande en una ruta que no pide sesión.
const maxBytesDeAviso = 64 << 10

const uberEatsPlatformName = "Uber Eats"

// WebhookDePlataforma recibe los avisos de una plataforma de reparto.
//
// **ES LA PRIMERA RUTA DEL NEGOCIO SIN SESIÓN DE USUARIO.** Quien llama es la plataforma, no una
// persona: no hay JWT, no hay empresa en el contexto y no puede haberla, porque la empresa es el
// resultado de autenticar el cuerpo. La autenticación entera es la firma.
//
// LO QUE NUNCA SALE DE AQUÍ, y es la mitad del diseño: el mismo 401 para firma ausente, mal formada,
// incorrecta y para una tienda que no es de nadie nuestro. Distinguirlos le diría a quien prueba a
// ciegas cuándo va acertando el identificador de una tienda real — y esos identificadores son lo
// único que hace falta saber para intentarlo.
func (h *Handlers) WebhookDePlataforma(w http.ResponseWriter, r *http.Request) {
	plataforma := plataformaDeRuta(chi.URLParam(r, "plataforma"))
	// DiDi apagado (DIDI_ENV vacío) es como si la ruta no existiera: un aviso firmado con
	// credenciales que quedaron de cuando estaba prendido entraría y sonaría hasta vencer, sin cliente
	// con qué confirmarlo. Uber igual (spec 106): sin UBER_EATS_ENV no hay contra qué comparar el
	// ambiente del aviso.
	if plataforma == "" || (plataforma == domain.DiDiPlatformName && !h.cfg.DiDiEnabled()) ||
		(plataforma == uberEatsPlatformName && !h.cfg.UberEatsEnabled()) {
		Error(w, domain.ErrNotFound)
		return
	}

	// El techo va ANTES de leer, no después: leer entero para luego medir es justo lo que se quiere
	// evitar. MaxBytesReader corta el cuerpo y hace que el Read devuelva error.
	r.Body = http.MaxBytesReader(w, r.Body, maxBytesDeAviso)
	crudo, err := io.ReadAll(r.Body)
	if plataforma == domain.DiDiPlatformName {
		if err != nil {
			didiReply(w, http.StatusRequestEntityTooLarge, "too large")
			return
		}
		h.didiWebhook(w, r, crudo)
		return
	}
	if err != nil {
		JSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "cuerpo demasiado grande"})
		return
	}

	recibido, err := h.pedidosPlataforma.RecibirAviso(r.Context(), plataforma, app.AvisoEntrante{
		Crudo: crudo,
		// El nombre de la cabecera lo fija la plataforma.
		Firma:    r.Header.Get("X-Uber-Signature"),
		Ambiente: r.Header.Get("X-Environment"),
	})

	switch {
	case err == nil:
		// Después de confirmado en la base, nunca antes: una tableta que consulta al oír el evento
		// tiene que encontrar el pedido. Sin datos, a propósito: la tableta vuelve a pedir la
		// lista, que ya sale filtrada por su empresa y su rol.
		if recibido.PedidoNuevo {
			h.broker.Publish(recibido.Empresa, realtime.Event{Type: "platform.order.received"})
		}
		// La alerta continua (093) escucha solo este: llegó un pedido o la plataforma canceló uno.
		if recibido.Cambio {
			h.broker.Publish(recibido.Empresa, realtime.Event{Type: "incoming.changed", Data: map[string]any{}})
		}
		// 200 CON CUERPO VACÍO, que es lo que la plataforma espera. Cualquier otra cosa la hace
		// reintentar un aviso que ya procesamos.
		w.WriteHeader(http.StatusOK)

	case errors.Is(err, domain.ErrFirmaInvalida):
		// El evento de seguridad lleva clave estable e identificadores, NUNCA el cuerpo (que trae
		// datos del cliente) ni la llave. Es lo que permite notar un barrido sin guardar el barrido.
		logging.SecurityEvent(r.Context(), "webhook_no_autenticado",
			"platform", plataforma, "ip", clientIP(r), "bytes", len(crudo))
		JSON(w, http.StatusUnauthorized, map[string]string{"error": "no autorizado"})

	case errors.Is(err, domain.ErrAmbienteEquivocado):
		logging.SecurityEvent(r.Context(), "webhook_de_otro_ambiente",
			"platform", plataforma, "ip", clientIP(r))
		JSON(w, http.StatusBadRequest, map[string]string{"error": "solicitud inválida"})

	case errors.Is(err, domain.ErrValidation):
		JSON(w, http.StatusBadRequest, map[string]string{"error": "solicitud inválida"})

	default:
		// 5xx A PROPÓSITO: es lo que hace que la plataforma reintente. Contestar 200 a un aviso que
		// falló lo pierde en silencio, y el cliente se queda esperando comida que nadie prepara.
		// El detalle del error ya quedó en el registro del aviso, con su clase y sin el mensaje
		// crudo de la API ajena.
		JSON(w, http.StatusBadGateway, map[string]string{"error": "no se pudo procesar"})
	}
}

// plataformaDeRuta traduce el segmento de la URL al nombre de la plataforma, contra una lista
// cerrada. No se interpola lo que venga: el valor viaja a una consulta y a los mensajes de error, y
// un segmento sin acotar termina en los registros de seguridad — el mismo defecto que ya se cerró
// para el nombre de usuario.
func plataformaDeRuta(s string) string {
	switch s {
	case "uber-eats":
		return uberEatsPlatformName
	case "didi":
		return domain.DiDiPlatformName
	default:
		return ""
	}
}

// didiWebhook responde con el formato que DiDi espera: JSON con `errno`. Con `errno 0` DiDi da el
// aviso por entregado; con cualquier otra cosa lo reintenta (sección Webhooks).
//
// La confirmación del pedido ante DiDi NO se hace aquí: DiDi corta a los 6 s, y confirmar (token +
// confirmar) puede tardar más. Se responde y AutoAccept sigue en segundo plano.
func (h *Handlers) didiWebhook(w http.ResponseWriter, r *http.Request, raw []byte) {
	received, err := h.pedidosPlataforma.ReceiveDiDiWebhook(r.Context(), app.DiDiWebhook{
		Raw: raw, Signature: r.Header.Get("didi-header-sign"), ContentType: r.Header.Get("Content-Type"),
	})
	switch {
	case err == nil:
		if received.IncomingID > 0 {
			h.broker.Publish(received.CompanyID, realtime.Event{Type: "platform.order.received"})
		}
		if received.Changed {
			h.broker.Publish(received.CompanyID, realtime.Event{Type: "incoming.changed", Data: map[string]any{}})
		}
		if received.CancelledOrderID > 0 {
			h.broker.Publish(received.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": received.CancelledOrderID}})
		}
		didiReply(w, http.StatusOK, "ok")
		// Después de responder: el pedido ya está en la base y el aviso confirmado.
		if received.IncomingID > 0 {
			h.pedidosPlataforma.AutoAccept(received.CompanyID, received.IncomingID)
		}
	case errors.Is(err, domain.ErrFirmaInvalida):
		// Mismo evento y misma respuesta que Uber para firma mala y tienda desconocida.
		logging.SecurityEvent(r.Context(), "webhook_no_autenticado",
			"platform", domain.DiDiPlatformName, "ip", clientIP(r), "bytes", len(raw))
		didiReply(w, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, domain.ErrValidation):
		didiReply(w, http.StatusBadRequest, "bad request")
	default:
		// errno ≠ 0 a propósito: DiDi reintenta, y el reintento se vuelve a procesar (el aviso quedó
		// «fallido»). Confirmarlo perdería el pedido en silencio. El error va al log (sin el cuerpo):
		// un aviso que falla en bucle tiene que verse en algún lugar además de su fila.
		slog.ErrorContext(r.Context(), "didi_webhook_failed", "error", err)
		didiReply(w, http.StatusBadGateway, "retry")
	}
}

// didiReply escribe la respuesta que DiDi entiende. El errno de un error es el código HTTP: DiDi
// solo distingue 0 de lo demás.
func didiReply(w http.ResponseWriter, status int, msg string) {
	errno := 0
	if status != http.StatusOK {
		errno = status
	}
	JSON(w, status, map[string]any{"errno": errno, "errmsg": msg})
}
