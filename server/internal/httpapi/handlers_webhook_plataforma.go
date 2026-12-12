package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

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
func (h *Handlers) WebhookDePlataforma(rw http.ResponseWriter, r *http.Request) {
	// La respuesta se arma completa en memoria y sale con Content-Length ANTES de registrar el aviso:
	// así la plataforma la termina de leer sin esperar a la base (ver afterWebhook).
	w := &webhookResponse{ResponseWriter: rw}
	plataforma := plataformaDeRuta(chi.URLParam(r, "plataforma"))
	if plataforma == "" {
		// No es un aviso de ninguna plataforma nuestra: no se registra.
		Error(rw, domain.ErrNotFound)
		return
	}
	d := app.WebhookDelivery{
		Platform:          plataforma,
		EnvironmentHeader: r.Header.Get("X-Environment"),
		ContentType:       r.Header.Get("Content-Type"),
		UserAgent:         r.Header.Get("User-Agent"),
	}
	// DiDi apagado (DIDI_ENV vacío) es como si la ruta no existiera: un aviso firmado con
	// credenciales que quedaron de cuando estaba prendido entraría y sonaría hasta vencer, sin cliente
	// con qué confirmarlo. Uber igual (spec 106): sin UBER_EATS_ENV no hay contra qué comparar el
	// ambiente del aviso. Se registra sin leer el cuerpo.
	if (plataforma == domain.DiDiPlatformName && !h.cfg.DiDiEnabled()) ||
		(plataforma == uberEatsPlatformName && !h.cfg.UberEatsEnabled()) {
		d.Outcome, d.Reason, d.StatusCode = domain.OutcomeRejected, domain.ReasonPlatformDisabled, http.StatusNotFound
		Error(w, domain.ErrNotFound)
		h.afterWebhook(w, r, d)
		return
	}

	// El techo va ANTES de leer, no después: leer entero para luego medir es justo lo que se quiere
	// evitar. MaxBytesReader corta el cuerpo y hace que el Read devuelva error.
	r.Body = http.MaxBytesReader(rw, r.Body, maxBytesDeAviso)
	crudo, err := io.ReadAll(r.Body)
	d.Body = crudo
	if err != nil {
		d.Outcome, d.Reason, d.StatusCode, d.BodyTooLarge = domain.OutcomeRejected, domain.ReasonTooLarge, http.StatusRequestEntityTooLarge, true
		if plataforma == domain.DiDiPlatformName {
			didiReply(w, http.StatusRequestEntityTooLarge, "too large")
		} else {
			JSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "cuerpo demasiado grande"})
		}
		h.afterWebhook(w, r, d)
		return
	}
	if plataforma == domain.DiDiPlatformName {
		d.HasSignature = r.Header.Get("didi-header-sign") != ""
		h.didiWebhook(w, r, crudo, &d)
		h.afterWebhook(w, r, d)
		return
	}

	// El nombre de la cabecera lo fija la plataforma.
	firma := r.Header.Get("X-Uber-Signature")
	d.HasSignature = firma != ""
	recibido, err := h.pedidosPlataforma.RecibirAviso(r.Context(), plataforma, app.AvisoEntrante{
		Crudo: crudo, Firma: firma, Ambiente: d.EnvironmentHeader,
	})
	d.CompanyID, d.ConnectionID, d.EventType, d.StoreID = recibido.Empresa, recibido.Conexion, recibido.EventType, recibido.StoreID
	d.KnownStore, d.EnvironmentUnknown, d.Authenticated = recibido.KnownStore, recibido.EnvironmentUnknown, recibido.Authenticated

	switch {
	case err == nil:
		d.Outcome, d.StatusCode = domain.OutcomeAccepted, http.StatusOK
		if recibido.Duplicate {
			d.Outcome = domain.OutcomeDuplicate
		}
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
		publishPlatformCancellation(h.broker, recibido.Empresa, recibido.CancelledOrder)
		// La tienda cambió de estado en Uber (spec 115): se descarta la lectura guardada y las
		// tabletas vuelven a preguntar. Solo a la empresa que la firma identificó.
		if recibido.StoreStatusChanged {
			if h.platformStoreStatus != nil {
				h.platformStoreStatus.Forget(recibido.Conexion)
			}
			h.broker.Publish(recibido.Empresa, realtime.Event{Type: PlatformStoreStatusChanged, Data: map[string]any{}})
		}
		// 200 CON CUERPO VACÍO, que es lo que la plataforma espera. Cualquier otra cosa la hace
		// reintentar un aviso que ya procesamos.
		w.WriteHeader(http.StatusOK)

	case errors.Is(err, domain.ErrFirmaInvalida):
		d.Outcome, d.Reason, d.StatusCode = domain.OutcomeRejected, domain.ReasonUnauthenticated, http.StatusUnauthorized
		// Sin empresa: lo que no se autenticó no se le atribuye a nadie.
		d.CompanyID, d.ConnectionID = 0, 0
		// El evento de seguridad lleva clave estable e identificadores, NUNCA el cuerpo (que trae
		// datos del cliente) ni la llave. Es lo que permite notar un barrido sin guardar el barrido.
		logging.SecurityEvent(r.Context(), "webhook_no_autenticado",
			"platform", plataforma, "ip", clientIP(r), "bytes", len(crudo))
		JSON(w, http.StatusUnauthorized, map[string]string{"error": "no autorizado"})

	case errors.Is(err, domain.ErrAmbienteEquivocado):
		d.Outcome, d.Reason, d.StatusCode = domain.OutcomeRejected, domain.ReasonWrongEnvironment, http.StatusBadRequest
		logging.SecurityEvent(r.Context(), "webhook_de_otro_ambiente",
			"platform", plataforma, "ip", clientIP(r))
		JSON(w, http.StatusBadRequest, map[string]string{"error": "solicitud inválida"})

	case errors.Is(err, domain.ErrValidation):
		d.Outcome, d.Reason, d.StatusCode = domain.OutcomeRejected, domain.ReasonInvalid, http.StatusBadRequest
		JSON(w, http.StatusBadRequest, map[string]string{"error": "solicitud inválida"})

	default:
		d.Outcome, d.Reason, d.StatusCode, d.FailureKind = domain.OutcomeFailed, domain.ReasonProcessing, http.StatusBadGateway, recibido.FailureKind
		// 5xx A PROPÓSITO: es lo que hace que la plataforma reintente. Contestar 200 a un aviso que
		// falló lo pierde en silencio, y el cliente se queda esperando comida que nadie prepara.
		// El detalle del error ya quedó en el registro del aviso, con su clase y sin el mensaje
		// crudo de la API ajena.
		JSON(w, http.StatusBadGateway, map[string]string{"error": "no se pudo procesar"})
	}
	h.afterWebhook(w, r, d)
}

// afterWebhook manda la respuesta completa (spec 106) y DESPUÉS registra el aviso y avisa por correo
// lo que lo amerita: con la base lenta, la plataforma ya terminó de leer —DiDi corta a los 6 s—. El
// registro no se cancela si la plataforma cuelga, pero tiene plazo.
func (h *Handlers) afterWebhook(w *webhookResponse, r *http.Request, d app.WebhookDelivery) {
	w.send()
	_ = http.NewResponseController(w.ResponseWriter).Flush()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), webhookAuditTimeout)
	defer cancel()
	h.webhookAudit.Record(ctx, d)
	if domain.WebhookAlertWanted(d.Reason, d.EnvironmentUnknown) {
		h.alerts.Report(domain.WebhookAlert(domain.WebhookAlertInput{
			At: time.Now(), Environment: h.cfg.AlertEnvironment(), Platform: d.Platform, Reason: d.Reason,
			EnvironmentUnknown: d.EnvironmentUnknown, CompanyID: d.CompanyID, StoreID: d.StoreID,
			EnvironmentHeader: d.EnvironmentHeader,
		}))
	}
}

// webhookAuditTimeout acota cuánto puede tardar el registro de un aviso ya respondido.
const webhookAuditTimeout = 2 * time.Second

// webhookResponse guarda la respuesta del aviso para mandarla de una vez con Content-Length. Sin
// él, la respuesta va en trozos y su final llega cuando el handler termina, o sea después del registro.
type webhookResponse struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (b *webhookResponse) WriteHeader(code int) {
	if b.status == 0 {
		b.status = code
	}
}

func (b *webhookResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}

func (b *webhookResponse) send() {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	b.ResponseWriter.Header().Set("Content-Length", strconv.Itoa(b.body.Len()))
	b.ResponseWriter.WriteHeader(b.status)
	_, _ = b.ResponseWriter.Write(b.body.Bytes())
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
func (h *Handlers) didiWebhook(w http.ResponseWriter, r *http.Request, raw []byte, d *app.WebhookDelivery) {
	received, err := h.pedidosPlataforma.ReceiveDiDiWebhook(r.Context(), app.DiDiWebhook{
		Raw: raw, Signature: r.Header.Get("didi-header-sign"), ContentType: r.Header.Get("Content-Type"),
	})
	d.CompanyID, d.ConnectionID, d.EventType, d.StoreID = received.CompanyID, received.ConnectionID, received.EventType, received.StoreID
	d.KnownStore, d.Authenticated = received.KnownStore, received.Authenticated
	switch {
	case err == nil:
		d.Outcome, d.StatusCode = domain.OutcomeAccepted, http.StatusOK
		if received.Duplicate {
			d.Outcome = domain.OutcomeDuplicate
		}
		if received.IncomingID > 0 {
			h.broker.Publish(received.CompanyID, realtime.Event{Type: "platform.order.received"})
		}
		if received.Changed {
			h.broker.Publish(received.CompanyID, realtime.Event{Type: "incoming.changed", Data: map[string]any{}})
		}
		publishPlatformCancellation(h.broker, received.CompanyID, received.CancelledOrder)
		didiReply(w, http.StatusOK, "ok")
		// Después de responder: el pedido ya está en la base y el aviso confirmado.
		if received.IncomingID > 0 {
			h.pedidosPlataforma.AutoAccept(received.CompanyID, received.IncomingID)
		}
	case errors.Is(err, domain.ErrFirmaInvalida):
		d.Outcome, d.Reason, d.StatusCode = domain.OutcomeRejected, domain.ReasonUnauthenticated, http.StatusUnauthorized
		d.CompanyID, d.ConnectionID = 0, 0
		// Mismo evento y misma respuesta que Uber para firma mala y tienda desconocida.
		logging.SecurityEvent(r.Context(), "webhook_no_autenticado",
			"platform", domain.DiDiPlatformName, "ip", clientIP(r), "bytes", len(raw))
		didiReply(w, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, domain.ErrValidation):
		d.Outcome, d.Reason, d.StatusCode = domain.OutcomeRejected, domain.ReasonInvalid, http.StatusBadRequest
		didiReply(w, http.StatusBadRequest, "bad request")
	default:
		d.Outcome, d.Reason, d.StatusCode, d.FailureKind = domain.OutcomeFailed, domain.ReasonProcessing, http.StatusBadGateway, received.FailureKind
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

// publishPlatformCancellation avisa a las tabletas que la plataforma canceló un pedido ya aceptado:
// el tablero lo quita (order.updated) y quien opera ve cuál dejar de preparar
// (platform.order.cancelled), sin que nadie tenga que decidir nada.
func publishPlatformCancellation(b *realtime.Broker, company int64, c app.CancelledPlatformOrder) {
	if c.ID == 0 {
		return
	}
	if !c.NotApplied {
		b.Publish(company, realtime.Event{Type: "order.updated", Data: map[string]any{"id": c.ID}})
	}
	// `applied: false`: el POS no lo pudo cancelar solo y la tableta pide hacerlo desde su tarjeta.
	b.Publish(company, realtime.Event{Type: "platform.order.cancelled", Data: map[string]any{
		"id": c.ID, "platform": c.Platform, "displayId": c.DisplayID, "applied": !c.NotApplied,
	}})
}
