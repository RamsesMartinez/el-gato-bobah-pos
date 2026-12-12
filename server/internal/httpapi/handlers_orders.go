package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/shopspring/decimal"
)

type createOrderBody struct {
	ClientUUID         string `json:"clientUuid"`
	ServiceType        string `json:"serviceType"`
	DeliveryPlatformID *int16 `json:"deliveryPlatformId"`
	// platformOrderRef: el folio con el que la plataforma nombra al pedido. Opcional en el cuerpo
	// porque la pantalla ofrece una salida explícita para mandarlo sin él; el pedido queda entonces
	// listado como pendiente, que es lo que hace visible la falta.
	PlatformOrderRef *string         `json:"platformOrderRef"`
	CustomerName     *string         `json:"customerName"`
	Notes            *string         `json:"notes"`
	DeliveryFee      decimal.Decimal `json:"deliveryFee"`
	// discountAmount / discountPercent: el descuento tal como se capturó, y son EXCLUYENTES —los
	// dos juntos se rechazan—. Punteros y no valores porque ausente y cero significan cosas
	// distintas: ausente es "no hubo descuento"; un cero explícito también guarda cero, pero llegar
	// aquí con `0` por omisión convertiría cada pedido normal en un descuento capturado.
	DiscountAmount  *decimal.Decimal `json:"discountAmount"`
	DiscountPercent *decimal.Decimal `json:"discountPercent"`
	// folioName: el nombre que la pantalla ya le puso a la cuenta. El servidor lo sanea y resuelve
	// los choques del día, así que proponerlo no es decidirlo.
	FolioName string `json:"folioName"`
	Lines     []struct {
		ProductID int64           `json:"productId"`
		Qty       decimal.Decimal `json:"qty"`
		Notes     string          `json:"notes"`
		Modifiers []struct {
			OptionID int64  `json:"optionId"`
			Qty      int    `json:"qty"`
			Portion  string `json:"portion"`
		} `json:"modifiers"`
	} `json:"lines"`
	// payments: 0..N métodos (pago dividido). El front manda una línea por método.
	Payments []struct {
		MethodID  int16           `json:"methodId"`
		Amount    decimal.Decimal `json:"amount"`
		Tip       decimal.Decimal `json:"tip"`
		Reference *string         `json:"reference"`
	} `json:"payments"`
}

// POST /orders
func (h *Handlers) CreateOrder(w http.ResponseWriter, r *http.Request) {
	var body createOrderBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	cid, err := uuid.Parse(body.ClientUUID)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	u, _ := userFrom(r.Context())

	cmd := app.CreateOrderCmd{
		ClientUUID:         cid,
		ServiceType:        body.ServiceType,
		DeliveryPlatformID: body.DeliveryPlatformID,
		PlatformOrderRef:   body.PlatformOrderRef,
		CustomerName:       body.CustomerName,
		Notes:              body.Notes,
		OpenedBy:           u.ID,
		DeliveryFee:        body.DeliveryFee,
		DiscountAmount:     body.DiscountAmount,
		DiscountPercent:    body.DiscountPercent,
		CompanyID:          u.CompanyID,
		FolioName:          body.FolioName,
	}
	for _, l := range body.Lines {
		line := domain.OrderLineInput{ProductID: l.ProductID, Qty: l.Qty, Notes: l.Notes}
		for _, m := range l.Modifiers {
			line.Modifiers = append(line.Modifiers, domain.OrderModInput{OptionID: m.OptionID, Qty: m.Qty, Portion: m.Portion})
		}
		cmd.Lines = append(cmd.Lines, line)
	}
	for _, p := range body.Payments {
		cmd.Payments = append(cmd.Payments, app.PaymentInput{
			MethodID: p.MethodID, Amount: p.Amount, Tip: p.Tip, Reference: p.Reference,
		})
	}

	order, err := h.orders.Create(r.Context(), cmd)
	if err != nil {
		Error(w, err)
		return
	}
	h.suggest.Invalidate(u.CompanyID) // el pedido nuevo debe reflejarse en las recomendaciones al instante
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.created", Data: order})
	JSON(w, http.StatusCreated, order)
}

// POST /orders/{id}/status  {status}
func (h *Handlers) SetOrderStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		// El error crudo de strconv no lo reconoce `Error` y sale como 500, que dice "el servidor se
		// rompió" y manda a revisar logs por una petición que nunca valió.
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	if err := h.orders.SetStatus(r.Context(), id, body.Status); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id, "status": body.Status}})
	w.WriteHeader(http.StatusNoContent)
}

// POST /orders/{id}/cancel  {reason}
func (h *Handlers) CancelOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		// El error crudo de strconv no lo reconoce `Error` y sale como 500, que dice "el servidor se
		// rompió" y manda a revisar logs por una petición que nunca valió.
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Reason string `json:"reason"`
		// Devolver: el cajero confirma que el dinero se le regresa al cliente. Sin esto un pedido
		// con cobros NO se cancela — cancelarlo a secas lo sacaba de los reportes y dejaba el arqueo
		// esperando ese dinero en el cajón.
		Devolver bool `json:"devolver"`
		// CardFolio: el folio que imprime la terminal si se devuelve algo cobrado con tarjeta.
		CardFolio string `json:"cardFolio"`
		// PlatformReason y PlatformReasonDetails: el motivo de la plataforma, que exige un pedido que
		// entró por la API de Uber (spec 114). En cualquier otro pedido se ignoran.
		PlatformReason        string `json:"platformReason"`
		PlatformReasonDetails string `json:"platformReasonDetails"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	cmd := app.CancelacionCmd{
		OrderID: id, Motivo: body.Reason, ActorID: u.ID, Devolver: body.Devolver, CardFolio: body.CardFolio,
		PlatformReason: body.PlatformReason, PlatformReasonDetails: body.PlatformReasonDetails,
	}
	cancel := h.orders.CancelarConDevolucion
	if h.pedidosPlataforma != nil {
		cancel = h.pedidosPlataforma.CancelPOSOrder
	}
	if err := cancel(r.Context(), cmd); err != nil {
		Error(w, err)
		return
	}
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id, "status": "cancelada"}})
	w.WriteHeader(http.StatusNoContent)
}

// POST /orders/:id/write-off — «cancelar lo que falta» de un entregado pagado a medias, con motivo.
func (h *Handlers) WriteOffOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	if err := h.orders.WriteOff(r.Context(), app.WriteOffCmd{OrderID: id, Motivo: body.Reason, ActorID: u.ID}); err != nil {
		Error(w, err)
		return
	}
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	w.WriteHeader(http.StatusNoContent)
}

// GET /orders/delivered — entregadas del día (superficie de reembolso, admin/gerente).
func (h *Handlers) DeliveredOrders(w http.ResponseWriter, r *http.Request) {
	items, err := h.orders.DeliveredToday(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"items": items})
}

// GET /orders/platform-not-delivered — lo que entró de una plataforma y no se entregó (vencido,
// rechazado, cancelado), en la misma ventana que los entregados.
func (h *Handlers) PlatformOrdersNotDelivered(w http.ResponseWriter, r *http.Request) {
	items, err := h.orders.PlatformOrdersNotDelivered(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"items": items})
}

// POST /orders/{id}/refund  {reason}  — reembolsa una orden entregada (permiso payments.void).
func (h *Handlers) RefundOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		// El error crudo de strconv no lo reconoce `Error` y sale como 500, que dice "el servidor se
		// rompió" y manda a revisar logs por una petición que nunca valió.
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Reason string `json:"reason"`
		// Amount vacío = todo lo que queda por devolver. LineID vacío = contra la cuenta entera.
		// Los dos opcionales porque el caso de todos los días es "devuélvele todo".
		Amount *decimal.Decimal `json:"amount"`
		LineID *int64           `json:"lineId"`
		// CardFolio: el folio que imprime la terminal al devolver con tarjeta (spec 032).
		CardFolio string `json:"cardFolio"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	monto, err := h.orders.PorDevolver(r.Context(), id, body.LineID)
	if err != nil {
		Error(w, err)
		return
	}
	if body.Amount != nil {
		monto = *body.Amount
	}
	if err := h.orders.Devolver(r.Context(), app.DevolucionCmd{
		OrderID: id, LineID: body.LineID, Monto: monto, Motivo: body.Reason, ActorID: u.ID, CardFolio: body.CardFolio,
	}); err != nil {
		Error(w, err)
		return
	}
	// Salida de dinero: evento de seguridad para detección/auditoría (quién reembolsó qué).
	logging.SecurityEvent(r.Context(), "order_refund", "order_id", id, "user_id", u.ID)
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id, "status": "reembolsada"}})
	w.WriteHeader(http.StatusNoContent)
}

// GET /orders/{id}/refund-info — en qué terminal se devuelve y si pedirá folio (spec 032).
func (h *Handlers) RefundInfo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	v, err := h.orders.RefundInfo(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, v)
}

// GET /orders (tablero de activas)
func (h *Handlers) ListOrders(w http.ResponseWriter, r *http.Request) {
	orders, err := h.orders.Board(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"items": orders})
}

// GET /orders/{id}
func (h *Handlers) GetOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		// El error crudo de strconv no lo reconoce `Error` y sale como 500, que dice "el servidor se
		// rompió" y manda a revisar logs por una petición que nunca valió.
		Error(w, domain.ErrValidation)
		return
	}
	order, err := h.orders.Detail(r.Context(), id)
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, order)
}

type addLinesBody struct {
	// ClientUuid identifica el LOTE que se agrega, no cada renglón. Es lo que vuelve inocuo el
	// reenvío de un agregado: sin él, un doble tap cobra de más y descuenta el inventario dos veces.
	ClientUuid uuid.UUID `json:"clientUuid"`
	Lines      []struct {
		ProductID int64           `json:"productId"`
		Qty       decimal.Decimal `json:"qty"`
		Notes     string          `json:"notes"`
		Modifiers []struct {
			OptionID int64 `json:"optionId"`
			Qty      int   `json:"qty"`
		} `json:"modifiers"`
	} `json:"lines"`
}

// POST /orders/{id}/lines — agrega renglones a un pedido en curso.
//
// Ruta propia y no un PATCH del pedido: lo que se manda es un DELTA —lo que el cliente pidió de
// más—, no el pedido completo. Un PATCH invitaría a mandar la lista entera, y entonces el servidor
// tendría que adivinar qué renglón es nuevo y cuál ya estaba para no volver a descontar su stock.
func (h *Handlers) AddOrderLines(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body addLinesBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())

	lines := make([]domain.OrderLineInput, 0, len(body.Lines))
	for _, l := range body.Lines {
		in := domain.OrderLineInput{ProductID: l.ProductID, Qty: l.Qty, Notes: l.Notes}
		for _, m := range l.Modifiers {
			in.Modifiers = append(in.Modifiers, domain.OrderModInput{OptionID: m.OptionID, Qty: m.Qty})
		}
		lines = append(lines, in)
	}

	order, err := h.orders.AddLines(r.Context(), id, lines, u.ID, body.ClientUuid)
	if err != nil {
		Error(w, err)
		return
	}
	// El tablero tiene que enterarse: el pedido cambió de total y de contenido, y quien cocina lo
	// está mirando.
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	JSON(w, http.StatusOK, order)
}

type deliverLineBody struct {
	Qty decimal.Decimal `json:"qty"`
}

// POST /orders/{id}/lines/{lineId}/deliver
func (h *Handlers) DeliverOrderLine(w http.ResponseWriter, r *http.Request) {
	orderID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	lineID, err := strconv.ParseInt(chi.URLParam(r, "lineId"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body deliverLineBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	// La cantidad lleva el mismo tope que una línea de venta: entregar cierra comida contra un
	// renglón, y un valor absurdo aquí llega a una columna numeric igual que en el cobro. Sin esto
	// un NaN o un 1e300 saldrían como 500 en vez de 400.
	if !domain.ValidQty(body.Qty, domain.MaxOrderQty, false) {
		Error(w, fmt.Errorf("%w: la cantidad a entregar no es válida", domain.ErrValidation))
		return
	}
	if err := h.orders.DeliverLine(r.Context(), orderID, lineID, body.Qty); err != nil {
		Error(w, err)
		return
	}
	// Entregar TAMBIÉN avisa. Sin esto, la segunda tableta sigue ofreciendo "Entregar" sobre comida
	// que ya salió hasta su refresco de 30 segundos, y quien la toca recibe un error sobre una
	// entrega que sí ocurrió — el operador concluye que el sistema se equivocó y la vuelve a sacar.
	u, _ := userFrom(r.Context())
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": orderID}})
	JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /orders/{id}/deliver
func (h *Handlers) DeliverOrder(w http.ResponseWriter, r *http.Request) {
	orderID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	if err := h.orders.DeliverAll(r.Context(), orderID); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": orderID}})
	JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// GET /pos/folio-names — los nombres que la pantalla puede proponer AHORA.
//
// Ya no es la lista completa: son los que quedan en la bolsa del negocio y que además no se han
// cantado hoy. Devolver la lista entera haría que la pantalla propusiera nombres ya consumidos, y
// el servidor los cambiaría al crear el pedido — el operador vería otro nombre que el que le dijo
// al cliente.
//
// Sin caché HTTP a propósito, y ahora con más razón: la lista se encoge con cada venta. El cliente
// la vuelve a pedir después de cada pedido.
func (h *Handlers) FolioNames(w http.ResponseWriter, r *http.Request) {
	items, err := h.orders.NombresDisponibles(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string][]string{"items": items})
}

type chargeOrderBody struct {
	MethodID int16           `json:"methodId"`
	Amount   decimal.Decimal `json:"amount"`
	Tip      decimal.Decimal `json:"tip"`
	// ClientUuid identifica ESTE cobro. Opcional: sin él el pago se registra igual, pero se pierde
	// la red que hace inocuo el reenvío — y al dividir la cuenta esa red es lo único que impide
	// que el reenvío de una mitad deje el pedido saldado con la otra sin cobrar.
	ClientUuid uuid.UUID `json:"clientUuid"`
	Reference  *string   `json:"reference"`
	// Lines, AllRemaining y Split: las otras formas de cobrar, excluyentes entre sí y con amount.
	// Con cualquiera de ellas el monto lo calcula el servidor.
	Lines        []selectedPiecesBody `json:"lines"`
	AllRemaining bool                 `json:"allRemaining"`
	Split        *app.ChargeSplit     `json:"split"`
	// TerminalID: la terminal de un cobro con tarjeta (spec 032). Opcional: sin ella, la del usuario.
	TerminalID *int64 `json:"terminalId"`
}

type selectedPiecesBody struct {
	LineID int64           `json:"lineId"`
	Qty    decimal.Decimal `json:"qty"`
}

func selectedPieces(in []selectedPiecesBody) []domain.SelectedPieces {
	out := make([]domain.SelectedPieces, len(in))
	for i, l := range in {
		out[i] = domain.SelectedPieces{LineID: l.LineID, Qty: l.Qty}
	}
	return out
}

// POST /orders/{id}/pay
//
// Cobra un pedido que se mandó a cocina sin cobrar. El tablero lo marcaba "POR COBRAR" y no había
// con qué saldarlo: el único lugar que registraba un pago de pedido era la creación.
func (h *Handlers) ChargeOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body chargeOrderBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	// Se devuelve lo que QUEDA del pedido, no un "ok": con la cuenta dividida la pantalla tendría
	// que restar por su cuenta después de cada comensal, y dos implementaciones de la misma cifra
	// son de donde salió la barra diciendo $2,141 mientras su lista decía $1,928.
	res, err := h.orders.Charge(r.Context(), app.ChargeCmd{
		OrderID: id, MethodID: body.MethodID, Amount: body.Amount, Tip: body.Tip,
		ClientUUID: body.ClientUuid, Reference: body.Reference, ActorID: u.ID,
		Lines: selectedPieces(body.Lines), AllRemaining: body.AllRemaining, Split: body.Split,
		TerminalID: body.TerminalID,
	})
	if err != nil {
		Error(w, err)
		return
	}
	// Con la cuenta dividida esto deja de ser un retraso y pasa a ser dinero: la caja B cobra el
	// pedido entero y la hoja abierta en la caja A sigue diciendo "Falta $500" indefinidamente —su
	// lista se refresca por otra llave— hasta que el operador de A cobra el primer pedazo y rebota
	// con el efectivo del cliente en la mano.
	//
	// Este comentario decía que cobrar era la ÚNICA mutación que no avisaba, y era falso: entregar
	// tampoco lo hacía. Ya avisan las dos.
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	JSON(w, http.StatusOK, res)
}

// POST /orders/{id}/payments/{paymentId}/void  {reason}
//
// Devuelve un pago de un turno abierto: sale de los pagos y queda en la bitácora, y lo que cubrió
// vuelve a quedar por cobrar.
func (h *Handlers) VoidOrderPayment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	paymentID, err := strconv.ParseInt(chi.URLParam(r, "paymentId"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	res, err := h.orders.VoidPayment(r.Context(), id, paymentID, u.ID, body.Reason)
	if err != nil {
		Error(w, err)
		return
	}
	// Salida de dinero del pedido: evento de seguridad con quién y qué pago, sin montos ni PII.
	logging.SecurityEvent(r.Context(), "order_payment_voided", "user_id", u.ID, "order_id", id, "payment_id", paymentID)
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	JSON(w, http.StatusOK, res)
}

// POST /orders/{id}/payments/{paymentId}/terminal  {fromTerminalId, terminalId, reason}
func (h *Handlers) ChangePaymentTerminal(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	paymentID, err := strconv.ParseInt(chi.URLParam(r, "paymentId"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		FromTerminalID *int64 `json:"fromTerminalId"`
		TerminalID     int64  `json:"terminalId"`
		Reason         string `json:"reason"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	order, err := h.orders.ChangePaymentTerminal(r.Context(), app.ChangeTerminalCmd{OrderID: id, PaymentID: paymentID,
		ActorID: u.ID, FromTerminalID: body.FromTerminalID, TerminalID: body.TerminalID, Reason: body.Reason})
	if err != nil {
		Error(w, err)
		return
	}
	// Mueve dinero entre terminales del corte: evento de seguridad con quién y qué pago, sin montos.
	logging.SecurityEvent(r.Context(), "order_payment_terminal_changed", "user_id", u.ID, "order_id", id, "payment_id", paymentID)
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	JSON(w, http.StatusOK, order)
}

// POST /orders/{id}/lines/move  {clientUuid, toOrderId, lines}
//
// Pasa productos a otro pedido abierto, o a uno nuevo con toOrderId null. Responde los dos pedidos
// como quedaron.
func (h *Handlers) MoveOrderLines(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		ClientUuid uuid.UUID            `json:"clientUuid"`
		ToOrderID  *int64               `json:"toOrderId"`
		Lines      []selectedPiecesBody `json:"lines"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	res, err := h.orders.MoveLines(r.Context(), app.MoveLinesCmd{
		ClientUUID: body.ClientUuid, FromOrderID: id, ToOrderID: body.ToOrderID,
		Lines: selectedPieces(body.Lines), ActorID: u.ID,
	})
	if err != nil {
		Error(w, err)
		return
	}
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	kind := "order.updated"
	if body.ToOrderID == nil {
		kind = "order.created"
	}
	h.broker.Publish(u.CompanyID, realtime.Event{Type: kind, Data: map[string]any{"id": res.To.ID}})
	JSON(w, http.StatusOK, res)
}

// POST /orders/{id}/quote — cuánto cobraría /pay por una selección, sin cobrarla.
//
// Mismo cuerpo que /pay con lines, split o allRemaining, sin método ni monto. Existe para que la
// hoja muestre el monto antes de cobrar sin calcularlo ella (spec 027, D-3).
func (h *Handlers) QuoteOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Lines        []selectedPiecesBody `json:"lines"`
		AllRemaining bool                 `json:"allRemaining"`
		Split        *app.ChargeSplit     `json:"split"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	res, err := h.orders.Quote(r.Context(), app.QuoteCmd{
		OrderID: id, Lines: selectedPieces(body.Lines), AllRemaining: body.AllRemaining, Split: body.Split,
	})
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, res)
}

// POST /orders/{id}/lines/{lineId}/cancel — cancela UN renglón del pedido.
//
// Existía la columna y no la operación, mientras el error de cancelar un pedido con entregas
// parciales mandaba al operador a "cancela los que falten" — una acción que no se podía hacer desde
// ningún lado. La única salida practicable era marcar como entregado lo que seguía en la plancha.
//
// Devuelve si repuso el inventario: cancelar algo que YA salió a cocina baja el total pero no
// devuelve el insumo, y la pantalla tiene que poder decirlo. Callarlo descuadra el almacén sin que
// nadie sepa por qué.
func (h *Handlers) CancelOrderLine(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	lineID, err := strconv.ParseInt(chi.URLParam(r, "lineId"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Reason string `json:"reason"`
		// Qty es cuántas piezas quitar; sin él, todas las pendientes.
		Qty *decimal.Decimal `json:"qty"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	repuso, err := h.orders.RemovePieces(r.Context(), id, lineID, u.ID, body.Reason, body.Qty)
	if err != nil {
		Error(w, err)
		return
	}
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	JSON(w, http.StatusOK, map[string]any{"repusoInventario": repuso})
}

// POST /orders/{id}/lines/{lineId}/void-unpaid  {reason}
//
// Quita un renglón al que ningún pago cubre aunque figure como entregado. Lo cubierto por un pago
// sigue yendo por reembolso. Pide la capacidad de cancelar pedidos porque toca un pedido ya cerrado.
func (h *Handlers) VoidUnpaidOrderLine(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	lineID, err := strconv.ParseInt(chi.URLParam(r, "lineId"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	repuso, err := h.orders.VoidUnpaidLine(r.Context(), id, lineID, u.ID, body.Reason)
	if err != nil {
		Error(w, err)
		return
	}
	logging.SecurityEvent(r.Context(), "order_line_void_unpaid", "order_id", id, "line_id", lineID, "user_id", u.ID)
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	JSON(w, http.StatusOK, map[string]any{"repusoInventario": repuso})
}

// POST /orders/{id}/lines/cancel-pending  {reason}
//
// El cuerpo es opcional: «Cerrar pedido» lo manda vacío sobre un pedido sin productos, donde el
// motivo es fijo. Con productos pendientes, el servicio exige el motivo.
func (h *Handlers) CancelPendingLines(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, fmt.Errorf("%w: Ese número de pedido no es válido", domain.ErrValidation))
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		Error(w, fmt.Errorf("%w: No se pudo leer el motivo", domain.ErrValidation))
		return
	}
	u, _ := userFrom(r.Context())
	res, err := h.orders.CancelPending(r.Context(), id, u.ID, body.Reason)
	if err != nil {
		Error(w, err)
		return
	}
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	JSON(w, http.StatusOK, res)
}

type discountBody struct {
	DiscountAmount  *decimal.Decimal `json:"discountAmount"`
	DiscountPercent *decimal.Decimal `json:"discountPercent"`
}

// PUT /orders/{id}/discount
//
// PUT y no PATCH porque el cuerpo describe el descuento COMPLETO del pedido: `{}` lo quita. Con
// PATCH, "no mandé el campo" y "mándalo a cero" se verían igual, y un descuento que se borra por
// omisión es dinero que cambia sin que nadie lo haya pedido.
//
// `{}` y no un cuerpo VACÍO: sin bytes, el decodificador devuelve 400 antes de llegar aquí. La
// diferencia importa porque quitar un descuento es una acción deliberada y tiene que verse como tal
// en el cuerpo de la petición.
//
// Sub-recurso, como platform-ref: no existe un endpoint de edición de pedido, y abrirlo por una
// columna pondría todas las demás detrás del mismo gate.
func (h *Handlers) SetOrderDiscount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body discountBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	// Falla CERRADO si el contexto no trae usuario. Hoy es inalcanzable —RequireAuth responde 401
	// antes—, pero esta ruta es la única que escribe dinero sin un RequireRole que vuelva a mirar al
	// usuario: si algún día se recablea mal, con u.ID = 0 el insert reventaría contra la FK del
	// rastro y saldría un 500 sobre un descuento aplicado a medias.
	u, ok := userFrom(r.Context())
	if !ok {
		Error(w, domain.ErrUnauthorized)
		return
	}
	res, err := h.orders.SetDiscount(r.Context(), app.SetDiscountCmd{
		OrderID: id, Amount: body.DiscountAmount, Percent: body.DiscountPercent, Actor: u.ID,
	})
	if err != nil {
		Error(w, err)
		return
	}
	// El evento lleva el descuento ANTERIOR por la misma razón que el del folio: el UPDATE es en
	// sitio y sin historia, así que `discount_set_by` solo guarda al último y dos cambios seguidos
	// borran la evidencia del primero. Este endpoint no pide rol —esa es la decisión de la
	// feature— y el rastro es TODO el control que queda; sin el evento, el rastro solo sirve para
	// el último valor.
	//
	// Ni PII ni secreto: son dos cantidades de dinero y quién las movió.
	logging.SecurityEvent(r.Context(), "order_discount_set",
		"user_id", u.ID, "order_id", id,
		"descuento_anterior", res.Anterior.StringFixed(2),
		"descuento_nuevo", res.Actual.StringFixed(2))
	// Solo el id, como los otros `order.updated`: cada tableta relee el pedido bajo su propia
	// autorización. Mandar la vista completa empujaría el nombre del cliente y las notas por el
	// abanico, y un evento descartado por canal lleno dejaría estado viejo en vez de un refetch.
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.updated", Data: map[string]any{"id": id}})
	JSON(w, http.StatusOK, res.Vista)
}

type platformRefBody struct {
	PlatformOrderRef string `json:"platformOrderRef"`
	// Reason: opcional; la pantalla no lo manda y el MCP sí (spec 100). Va a la bitácora.
	Reason string `json:"reason"`
}

// PATCH /orders/{id}/platform-ref
//
// Sub-recurso y no un PATCH genérico sobre el pedido: no existe hoy un endpoint de edición de
// pedido, y abrirlo para una columna pondría todas las demás al alcance del mismo gate.
func (h *Handlers) SetOrderPlatformRef(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		Error(w, domain.ErrValidation)
		return
	}
	var body platformRefBody
	if err := Decode(r, &body); err != nil {
		Error(w, err)
		return
	}
	u, _ := userFrom(r.Context())
	res, err := h.orders.SetPlatformRef(r.Context(), id, body.PlatformOrderRef, u.ID, body.Reason)
	if err != nil {
		Error(w, err)
		return
	}
	// El evento lleva el folio ANTERIOR porque sobrescribir ES borrar: el UPDATE es en sitio, sin
	// historia, y `platform_ref_set_by`/`_set_at` solo guardan al último. Sin esto, alguien que
	// reemplace folios buenos por basura no deja rastro de qué había, y pasada la ventana del
	// reporte de la plataforma (Uber 31 días) esa conciliación no se reconstruye.
	//
	// No es PII ni secreto: es el identificador que la plataforma le puso a un pedido.
	logging.SecurityEvent(r.Context(), "platform_ref_set",
		"user_id", u.ID, "order_id", id, "folio_anterior", res.Anterior)
	JSON(w, http.StatusOK, map[string]any{"id": id, "platformOrderRef": res.Actual})
}

// PlatformPendingOrders lista los pedidos de plataforma que esperan decisión. Ruta de la spec 021,
// reemplazada por /orders/incoming (093); se conserva una subida para el front anterior en caché.
func (h *Handlers) PlatformPendingOrders(w http.ResponseWriter, r *http.Request) {
	pedidos, err := h.pedidosPlataforma.Pendientes(r.Context())
	if err != nil {
		Error(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"orders": pedidos})
}

// AcceptPlatformOrder acepta un pedido de plataforma: se lo confirma a la plataforma y lo mete al
// POS ya pagado.
func (h *Handlers) AcceptPlatformOrder(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		Error(w, domain.ErrValidation)
		return
	}
	pedido, err := h.pedidosPlataforma.Aceptar(r.Context(), id, u.ID)
	if err != nil {
		Error(w, err)
		return
	}
	h.broker.Publish(u.CompanyID, realtime.Event{Type: "order.created", Data: pedido})
	// Y el aviso de que ESTE pedido ya se atendió, a las tabletas con el front nuevo y con el viejo.
	h.publishIncomingDecided(u.CompanyID, id)
	JSON(w, http.StatusOK, pedido)
}
