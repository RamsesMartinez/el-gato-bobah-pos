package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
)

// Menús de plataforma (spec 020): leer lo publicado y decir en qué difiere del catálogo.
//
// Handlers finos: decodifican, llaman al servicio y mapean el error. **Ninguno escribe en una
// plataforma** — el guardia real está en el transporte de internal/uber, que rechaza todo verbo
// distinto de GET antes de abrir el socket.

func conexionDeRuta(r *http.Request) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
}

// maxExternalID es el mismo tope que el `check` de la migración. Se valida AQUÍ, en la frontera, y
// no solo en la base.
const maxExternalID = 200

// externalIDDeRuta lee el id de la plataforma y lo acota ANTES de que toque nada.
//
// Sin la cota, un id de 900 KB llega hasta la consulta, Postgres lo rechaza —un byte nulo da
// `22021`— y el error se envuelve interpolando el valor: `fmt.Errorf("... %q", externalID)`. Ese
// mensaje termina íntegro en la bitácora, que rota a 1 MB por 10 respaldos: **doce peticiones
// borran todo el histórico de eventos de seguridad**, y destruir el rastro es justo lo que quiere
// quien ya se hizo de esa cuenta.
//
// Es el mismo defecto que la tercera ronda de docs/security-owasp.md ya cerró para `username`. Se
// reintrodujo aquí, y por eso la cota va en la frontera: lo que no entra no se puede registrar.
func externalIDDeRuta(r *http.Request) (string, error) {
	crudo, err := url.PathUnescape(chi.URLParam(r, "externalId"))
	if err != nil {
		return "", domain.ErrValidation
	}
	if crudo == "" || len(crudo) > maxExternalID {
		return "", domain.ErrValidation
	}
	// Un byte nulo no lo rechaza PathUnescape y sí Postgres, con un 500 en vez de un 400.
	if strings.ContainsRune(crudo, 0) || !utf8.ValidString(crudo) {
		return "", domain.ErrValidation
	}
	return crudo, nil
}

// GET /admin/platform-menus/connections
func (h *Handlers) ListPlatformConnections(w http.ResponseWriter, r *http.Request) {
	cons, err := h.menusPlataforma.ListarConexiones(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"connections": cons})
}

type altaDeConexionBody struct {
	PlatformID      int16  `json:"platformId"`
	ExternalStoreID string `json:"externalStoreId"`
	Label           string `json:"label"`
}

// GET /admin/platform-menus/available-stores?platformId=6
//
// Las tiendas que la plataforma reporta, para elegir una en vez de teclear su identificador.
// Solo lectura, y sale del mismo guardia de transporte que todo lo demás de este paquete.
func (h *Handlers) ListAvailablePlatformStores(w http.ResponseWriter, r *http.Request) {
	crudo := r.URL.Query().Get("platformId")
	id, err := strconv.ParseInt(crudo, 10, 16)
	if err != nil || id <= 0 {
		// Rechazado y no caído a un default: sin plataforma no hay lista que dar, y devolver la de
		// otra sería peor que un error.
		Error(w, domain.ErrValidation)
		return
	}
	tiendas, err := h.menusPlataforma.TiendasDisponibles(r.Context(), int16(id))
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"stores": tiendas})
}

// POST /admin/platform-menus/connections
func (h *Handlers) CreatePlatformConnection(w http.ResponseWriter, r *http.Request) {
	var body altaDeConexionBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if body.PlatformID == 0 {
		Error(w, domain.ErrValidation)
		return
	}
	id, err := h.menusPlataforma.CrearConexion(r.Context(), app.AltaDeConexion{
		PlatformID: body.PlatformID, ExternalStoreID: body.ExternalStoreID, Label: body.Label,
	})
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// DELETE /admin/platform-menus/connections/{id}
//
// Se lleva en cascada las lecturas Y el emparejamiento: hasta una sesión completa de trabajo
// manual. La pantalla muestra cuántas parejas se pierden antes de confirmar, con el conteo que
// devuelve GET .../links/count.
func (h *Handlers) DeletePlatformConnection(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	if err := h.menusPlataforma.BorrarConexion(r.Context(), id); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /admin/platform-menus/connections/{id}/links/count
func (h *Handlers) CountPlatformLinks(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	n, err := h.menusPlataforma.ParejasQueSePierden(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"links": n})
}

// GET /admin/platform-menus/connections/{id}/prices — lo que esa tienda tiene copiado de su menú
// (spec 107), para «Menú y precios».
func (h *Handlers) PlatformStorePrices(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	v, err := h.menusPlataforma.StorePrices(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}

// POST /admin/platform-menus/connections/{id}/read
//
// Responde 202 DE INMEDIATO: la lectura corre aparte, con su propio contexto. El menú real pesa
// 211 KB y esperarlo aquí dejaría una conexión ocupada, que es lo que SC-006 prohíbe.
func (h *Handlers) ReadPlatformMenu(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	lecturaID, inicio, err := h.menusPlataforma.DispararLecturaPor(r.Context(), u.CompanyID, id, u.ID)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusAccepted, map[string]any{
		"readId": lecturaID, "status": "en_curso", "startedAt": inicio,
	})
}

// GET /admin/platform-menus/connections/{id}/reads
func (h *Handlers) ListPlatformMenuReads(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	limite, err := limiteDeQuery(r.URL.Query(), 20)
	if err != nil {
		Error(w, err)
		return
	}
	lecturas, err := h.menusPlataforma.ListarLecturas(r.Context(), id, limite)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"reads": lecturas})
}

// claseDeQuery lee el nivel que se está emparejando o comparando.
//
// Un valor desconocido se RECHAZA; nunca cae a un default. Un `kind` mal escrito que se convirtiera
// en "platillo" devolvería una pantalla que se ve correcta y muestra otra cosa — el default es para
// el parámetro AUSENTE, jamás para el presente y malformado (principio V).
func claseDeQuery(q url.Values) (domain.ClaseDeItem, error) {
	crudo := q.Get("kind")
	if crudo == "" {
		return domain.ItemPlatillo, nil
	}
	c := domain.ClaseDeItem(crudo)
	if !domain.ClaseDeItemValida(c) {
		return "", domain.ErrValidation
	}
	return c, nil
}

// GET /admin/platform-menus/connections/{id}/pairing?kind=platillo|opcion
func (h *Handlers) PlatformMenuPairing(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	clase, err := claseDeQuery(r.URL.Query())
	if err != nil {
		Error(w, err)
		return
	}
	emp, err := h.menusPlataforma.Emparejar(r.Context(), id, clase)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, emp)
}

type parejaBody struct {
	LocalID   int64  `json:"localId"`
	LocalKind string `json:"localKind"`
	Kind      string `json:"kind"`
	// Reemplazar una pareja ya confirmada se pide explícito: el `PUT` a secas responde 409 para que
	// la pantalla pregunte antes de pisar una decisión que alguien tomó a mano.
	Replace bool `json:"replace"`
	// CapturePrice: si esta pareja da el precio de la captura a mano. Obligatorio cuando el producto
	// ya tiene otra pareja en la tienda; ausente en los demás casos (0077).
	CapturePrice *bool `json:"capturePrice"`
}

// PUT /admin/platform-menus/connections/{id}/links/{externalId}
//
// El {externalId} viaja url-encoded y **se guarda sin normalizar** (FR-020): los ids de Uber traen
// acentos y emoji, y recortarlos rompe la pareja contra la siguiente lectura.
func (h *Handlers) SetPlatformItemLink(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	externalID, err := externalIDDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	var body parejaBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if body.LocalID == 0 {
		Error(w, domain.ErrValidation)
		return
	}
	err = h.menusPlataforma.GuardarPareja(r.Context(), app.AltaDePareja{
		ConexionID: id, ExternalID: externalID,
		Clase:           domain.ClaseDeItem(body.Kind),
		LocalID:         body.LocalID,
		ClaseLocal:      domain.ClaseLocal(body.LocalKind),
		UsuarioID:       u.ID,
		Reemplazar:      body.Replace,
		PrecioDeCaptura: body.CapturePrice,
	})
	if err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /admin/platform-menus/connections/{id}/links/{externalId}
func (h *Handlers) DeletePlatformItemLink(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	externalID, err := externalIDDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	if err := h.menusPlataforma.BorrarPareja(r.Context(), id, externalID); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clasesDeDiferenciaDeQuery lee qué clases de diferencia se piden.
//
// Por omisión **solo las accionables**: precio y disponibilidad. Los «solo en un lado» van en otra
// pestaña porque la mayoría nunca se van a emparejar a propósito —el POS tiene 174 productos
// activos y la plataforma 65 platillos— y mezclarlos ahoga todos los días lo que sí hay que
// corregir.
func clasesDeDiferenciaDeQuery(q url.Values) (map[domain.ClaseDeDiferencia]bool, error) {
	crudas, hay := q["kind"]
	if !hay {
		return map[domain.ClaseDeDiferencia]bool{
			domain.DifPrecio: true, domain.DifDisponibilidad: true,
		}, nil
	}
	validas := map[domain.ClaseDeDiferencia]bool{
		domain.DifPrecio: true, domain.DifDisponibilidad: true,
		domain.DifSoloEnPlataforma: true, domain.DifSoloEnCatalogo: true,
	}
	out := map[domain.ClaseDeDiferencia]bool{}
	for _, c := range crudas {
		k := domain.ClaseDeDiferencia(c)
		if !validas[k] {
			return nil, domain.ErrValidation
		}
		out[k] = true
	}
	return out, nil
}

// GET /admin/platform-menus/connections/{id}/differences
func (h *Handlers) PlatformMenuDifferences(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	clases, err := clasesDeDiferenciaDeQuery(r.URL.Query())
	if err != nil {
		Error(w, err)
		return
	}
	cmp, err := h.menusPlataforma.Diferencias(r.Context(), id, clases)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, cmp)
}

// idDePlataformaDeRuta lee el id de la plataforma de la ruta. Un id malformado se rechaza, no se
// convierte en otra plataforma.
func idDePlataformaDeRuta(r *http.Request) (int16, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "platformId"), 10, 16)
	if err != nil || id <= 0 {
		return 0, domain.ErrValidation
	}
	return int16(id), nil
}

// GET /admin/platform-menus/webhook-keys/{platformId}
//
// Dice si hay llave, nunca cuál: el tipo que devuelve no tiene dónde llevarla.
func (h *Handlers) GetWebhookKeyState(w http.ResponseWriter, r *http.Request) {
	plataforma, err := idDePlataformaDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	estado, err := h.pedidosPlataforma.EstadoDeLlave(r.Context(), plataforma)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, estado)
}

type llaveDeFirmaBody struct {
	Key string `json:"key"`
}

// PUT /admin/platform-menus/webhook-keys/{platformId}
//
// Captura la llave o la cambia. Deja evento de seguridad: con esta llave se firma lo que entra a la
// cocina, y quien la cambia puede meter pedidos a nombre de la plataforma. El evento lleva quién y
// cuál plataforma, nunca la llave.
func (h *Handlers) PutWebhookKey(w http.ResponseWriter, r *http.Request) {
	plataforma, err := idDePlataformaDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	var body llaveDeFirmaBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	if err := h.pedidosPlataforma.GuardarLlave(r.Context(), u.CompanyID, plataforma, body.Key); err != nil {
		Error(w, err)
		return
	}
	logging.SecurityEvent(r.Context(), "webhook_llave_cambiada", "user_id", u.ID, "platform_id", plataforma)
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /admin/platform-menus/webhook-keys/{platformId}/previous
//
// Retira la llave anterior de un cambio: desde aquí solo valida la vigente.
func (h *Handlers) DeletePreviousWebhookKey(w http.ResponseWriter, r *http.Request) {
	plataforma, err := idDePlataformaDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	if err := h.pedidosPlataforma.RetirarLlaveAnterior(r.Context(), plataforma); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	logging.SecurityEvent(r.Context(), "webhook_llave_anterior_retirada", "user_id", u.ID, "platform_id", plataforma)
	w.WriteHeader(http.StatusNoContent)
}

// GET /admin/platform-menus/credentials/{platformId}
//
// Qué app está capturada (el client id no es secreto) y si este ambiente puede leerla. Nunca el
// secreto: el tipo que devuelve no tiene dónde llevarlo.
func (h *Handlers) GetPlatformCredentials(w http.ResponseWriter, r *http.Request) {
	plataforma, err := idDePlataformaDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	state, err := h.credentials.State(r.Context(), plataforma)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, state)
}

type credentialsBody struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// PUT /admin/platform-menus/credentials/{platformId}
//
// Captura o reemplaza las credenciales de la app, y solo las guarda si la plataforma las acepta.
// Deja evento de seguridad en los dos desenlaces: con estas credenciales se aceptan pedidos a nombre
// del negocio, y una racha de rechazos es alguien probando parejas. El evento lleva quién, cuál
// plataforma y la clase del rechazo, nunca el secreto.
func (h *Handlers) PutPlatformCredentials(w http.ResponseWriter, r *http.Request) {
	plataforma, err := idDePlataformaDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	var body credentialsBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	if err := h.credentials.Save(r.Context(), u.CompanyID, u.ID, plataforma, body.ClientID, body.ClientSecret); err != nil {
		logging.SecurityEvent(r.Context(), "platform_credentials_rejected",
			"user_id", u.ID, "platform_id", plataforma, "reason", rejectionReason(err))
		Error(w, err)
		return
	}
	logging.SecurityEvent(r.Context(), "platform_credentials_saved", "user_id", u.ID, "platform_id", plataforma)
	w.WriteHeader(http.StatusNoContent)
}

// rejectionReason es la clase estable del rechazo para el log: el texto del error puede traer
// palabras de un tercero y no es una clave por la que se pueda buscar.
func rejectionReason(err error) string {
	switch {
	case errors.Is(err, domain.ErrCredentialsRejected):
		return "rejected"
	case errors.Is(err, domain.ErrCredentialsMissingScopes):
		return "missing_scopes"
	case errors.Is(err, domain.ErrPlatformUnavailable):
		return "platform_unavailable"
	case errors.Is(err, domain.ErrKeyServiceUnavailable):
		return "key_service_unavailable"
	case errors.Is(err, domain.ErrValidation):
		return "invalid_input"
	default:
		return "internal_error"
	}
}

// GET /admin/platform-menus/connections/{id}/board — la pantalla de emparejar (spec 026): platillos
// y opciones en sus grupos, con los conteos de esos mismos grupos.
func (h *Handlers) PlatformPairingBoard(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	v, err := h.menusPlataforma.Pairing(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}

// GET /admin/platform-menus/connections/{id}/candidates?externalId=…&q=…
func (h *Handlers) PlatformPairingCandidates(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	ext := r.URL.Query().Get("externalId")
	q := r.URL.Query().Get("q")
	if ext == "" || len(ext) > 200 || len(q) > 100 {
		Error(w, domain.ErrValidation)
		return
	}
	c, err := h.menusPlataforma.Candidates(r.Context(), id, ext, q)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"candidates": c})
}

// maxBatch acota el lote: el menú real tiene 90 renglones, y un cuerpo con miles sería un abuso.
const maxBatch = 500

// POST /admin/platform-menus/connections/{id}/links/batch
func (h *Handlers) ConfirmPlatformLinksBatch(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Confirm []string `json:"confirm"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if len(body.Confirm) == 0 || len(body.Confirm) > maxBatch {
		Error(w, domain.ErrValidation)
		return
	}
	res, err := h.menusPlataforma.ConfirmBatch(r.Context(), id, u.ID, body.Confirm)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, res)
}

// PUT /admin/platform-menus/connections/{id}/exclusions/{externalId} — «solo existe en la plataforma».
func (h *Handlers) SetPlatformItemExclusion(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	ext, err := externalIDDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	if err := h.menusPlataforma.ExcludeItem(r.Context(), id, u.ID, ext); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /admin/platform-menus/connections/{id}/exclusions/{externalId}
func (h *Handlers) DeletePlatformItemExclusion(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	ext, err := externalIDDeRuta(r)
	if err != nil {
		Error(w, err)
		return
	}
	if err := h.menusPlataforma.UnexcludeItem(r.Context(), id, ext); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type localExclusionBody struct {
	LocalKind string `json:"localKind"`
	LocalID   int64  `json:"localId"`
}

// PUT /admin/platform-menus/connections/{id}/local-exclusions — «no se vende en la plataforma».
func (h *Handlers) SetLocalItemExclusion(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body localExclusionBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if body.LocalID <= 0 {
		Error(w, domain.ErrValidation)
		return
	}
	if err := h.menusPlataforma.ExcludeLocal(r.Context(), id, u.ID, domain.ClaseLocal(body.LocalKind), body.LocalID); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /admin/platform-menus/connections/{id}/local-exclusions
func (h *Handlers) DeleteLocalItemExclusion(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body localExclusionBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if body.LocalID <= 0 {
		Error(w, domain.ErrValidation)
		return
	}
	if err := h.menusPlataforma.UnexcludeLocal(r.Context(), id, domain.ClaseLocal(body.LocalKind), body.LocalID); err != nil {
		Error(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /admin/platform-menus/connections/{id}/authorization-link
//
// El enlace de DiDi donde el gerente de la tienda la autoriza (spec 105). Pedirlo no cambia nada en
// DiDi: lo que liga la tienda es que alguien con permiso de gerente en DiDi toque «Authorize».
func (h *Handlers) PlatformAuthorizationLink(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	u, err := h.credentials.AuthorizationLink(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]string{"url": u})
}

// GET /admin/platform-menus/connections/{id}/authorization
//
// Si la tienda ya está ligada y cuándo vence su acceso. Lee el token en memoria cuando sigue vigente:
// DiDi no deja pedirlo más de una vez cada 30 s.
func (h *Handlers) PlatformAuthorizationState(w http.ResponseWriter, r *http.Request) {
	id, err := conexionDeRuta(r)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	st, err := h.credentials.AuthorizationState(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, st)
}
