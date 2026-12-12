package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// El front pinta el nombre del producto que tumbó el cobro, y para eso lo necesita como DATO, no
// escarbado del texto del mensaje: un mensaje es prosa que cambia, y parsearlo en el cliente es
// justo la lógica que no debe vivir ahí.
func TestErrorProductoNoDisponibleViajaConNombreEId(t *testing.T) {
	casos := []struct {
		nombre     string
		err        error
		wantName   string
		wantStatus int
	}{
		{"producto desactivado", domain.ProductUnavailable{ProductID: 7, Name: "Chococino"}, "Chococino", 422},
		{"producto fuera del menú", domain.ProductUnavailable{ProductID: 510}, "", 422},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			w := httptest.NewRecorder()
			Error(w, c.err)

			if w.Code != c.wantStatus {
				t.Fatalf("status = %d, quería %d", w.Code, c.wantStatus)
			}
			var got struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
					Details *struct {
						ProductID   int64  `json:"productId"`
						ProductName string `json:"productName"`
					} `json:"details"`
				} `json:"error"`
			}
			if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
				t.Fatalf("respuesta ilegible: %v", err)
			}
			if got.Error.Code != "MENU_CHANGED" {
				t.Fatalf("code = %q", got.Error.Code)
			}
			if got.Error.Details == nil {
				t.Fatal("falta details: el front no tendría de dónde sacar el producto")
			}
			if got.Error.Details.ProductID != c.err.(domain.ProductUnavailable).ProductID {
				t.Fatalf("productId = %d", got.Error.Details.ProductID)
			}
			if got.Error.Details.ProductName != c.wantName {
				t.Fatalf("productName = %q, quería %q", got.Error.Details.ProductName, c.wantName)
			}
		})
	}
}

// Un error cualquiera no debe cargar `details`: es opcional y sin él la respuesta es la de antes.
func TestErrorSinDetallesNoTraeElCampo(t *testing.T) {
	w := httptest.NewRecorder()
	Error(w, domain.ErrNotFound)

	var got map[string]map[string]any
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("respuesta ilegible: %v", err)
	}
	if _, hay := got["error"]["details"]; hay {
		t.Fatal("details no debe aparecer cuando no hay nada que detallar")
	}
}

// Un folio repetido sale como 409 con código PROPIO, no como el CONFLICT genérico.
//
// El caso va antes de ErrConflict en el switch —que es quien lo envuelve—, y este test es lo que
// impide que alguien lo mueva después y se lo lleve al genérico sin que nada falle: la pantalla
// necesita el código distinguible para llevar el foco al campo del folio con el pedido dueño a la
// vista, en vez de un "conflicto" que no dice qué corregir.
func TestElFolioRepetidoTieneSuPropioCodigo(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, fmt.Errorf("ese folio de Uber Eats ya está en el pedido Tigre (#187) del 5 de septiembre (%w)",
		domain.ErrPlatformRefTaken))

	if rec.Code != http.StatusConflict {
		t.Fatalf("respondió %d y debía ser 409", rec.Code)
	}
	var sobre struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sobre); err != nil {
		t.Fatalf("el cuerpo no es el sobre de siempre: %v", err)
	}
	if sobre.Error.Code != "PLATFORM_REF_TAKEN" {
		t.Fatalf("el código quedó en %q: cayó al CONFLICT genérico y la pantalla no puede distinguirlo",
			sobre.Error.Code)
	}
	// El mensaje conserva QUÉ pedido lo tiene. Sin eso, el operador busca a ciegas entre las ventas
	// del día con el repartidor esperando.
	if !strings.Contains(sobre.Error.Message, "Tigre") || !strings.Contains(sobre.Error.Message, "#187") {
		t.Fatalf("el mensaje perdió el pedido que ya tiene el folio: %q", sobre.Error.Message)
	}
}

// DOS SUCURSALES Y NADIE ELIGIÓ ES UN 409 CON SU CÓDIGO, NO UN 500. El error nace en un trigger de
// la base (EGB01) y store lo traduce envolviendo el mensaje de Postgres, que trae el id de la
// empresa: la respuesta lleva el texto para quien opera, no ese interior.
func TestAmbiguousBranchFromTheDatabaseIsA409WithItsOwnCode(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, fmt.Errorf("crear pedido: %w (branch_ambiguous: la empresa 2 tiene 2 sucursales activas)",
		domain.ErrBranchAmbiguous))
	if rec.Code != http.StatusConflict {
		t.Fatalf("respondió %d y debía ser 409", rec.Code)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "BRANCH_AMBIGUOUS" {
		t.Fatalf("código %q", body.Error.Code)
	}
	if strings.Contains(body.Error.Message, "empresa 2") {
		t.Fatalf("el mensaje expone el interior del error: %q", body.Error.Message)
	}
}

// KMS SIN RESPONDER AL GUARDAR ES UN 503 CON SU CÓDIGO, NO UN 500. No es culpa de quien captura y
// reintentar es lo correcto; y el mensaje no trae el interior del error (la URL de Google, el estado
// HTTP), que en un 500 se oculta pero aquí viajaría.
func TestKeyServiceDownIsA503WithItsOwnCode(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, fmt.Errorf("cifrar el client secret: %w: %w", domain.ErrKeyServiceUnavailable,
		errors.New("secrets: decrypt returned HTTP 503 https://cloudkms.googleapis.com/v1/projects/p")))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("respondió %d y debía ser 503", rec.Code)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "KEY_SERVICE_UNAVAILABLE" {
		t.Fatalf("código %q", body.Error.Code)
	}
	if strings.Contains(body.Error.Message, "googleapis") || strings.Contains(body.Error.Message, "HTTP") {
		t.Fatalf("el mensaje expone el interior del error: %q", body.Error.Message)
	}
}

// errorOf corre Error y devuelve el status y el sobre, para leer lo que ve quien opera.
func errorOf(t *testing.T, err error) (int, errorBody) {
	t.Helper()
	w := httptest.NewRecorder()
	Error(w, err)
	var env errorEnvelope
	if e := json.Unmarshal(w.Body.Bytes(), &env); e != nil {
		t.Fatalf("respuesta ilegible: %v (%s)", e, w.Body.String())
	}
	return w.Code, env.Error
}

// El prefijo del sentinel («conflicto:», «datos inválidos:») es un detalle de cómo se envuelven los
// errores en Go, no algo que quien opera pueda accionar. Llegaba a la pantalla en TODOS los 400 y
// 409, también en los que envuelven dos veces, y en los 422 que cuelgan de ErrValidation.
func TestOperatorMessagesCarryNoSentinelPrefix(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{"409 envuelto una vez", domain.ErrPedidoYaPagado, 409, "ese pedido ya está cobrado"},
		{"409 con contexto", fmt.Errorf("%w (línea %d)", domain.ErrLineaCancelada, 5), 409, "ese producto está cancelado (línea 5)"},
		{"400 envuelto una vez", domain.ErrEntregaInvalida, 400, "la cantidad a entregar tiene que ser mayor que cero"},
		{"400 envuelto dos veces", fmt.Errorf("%w: faltan 150 y se intentó cobrar 151", domain.ErrCobroExcede), 400,
			"no puedes cobrar más de lo que falta de ese pedido: faltan 150 y se intentó cobrar 151"},
		{"422 que envuelve ErrValidation", domain.ErrCobroFueraDeLugar, 422,
			"el pedido se confirma primero y se cobra después, con /pay"},
		{"403 con texto", fmt.Errorf("%w: %s", domain.ErrForbidden, "Tu usuario no puede devolver pagos"), 403,
			"Tu usuario no puede devolver pagos"},
		{"404 con texto", fmt.Errorf("%w: Ese producto ya no está en el pedido", domain.ErrNotFound), 404,
			"Ese producto ya no está en el pedido"},
		{"sentinels encadenados al inicio", fmt.Errorf("%w: %w: Ese número no existe", domain.ErrConflict, domain.ErrValidation), 400,
			"Ese número no existe"},
		// El nombre del sentinel también es español de todos los días: en medio del texto es parte
		// de la frase, no un prefijo. Quitarlo ahí dejaba «Producto Taco».
		{"el nombre del sentinel en medio del texto se queda", fmt.Errorf("%w: Producto no encontrado: Taco", domain.ErrNotFound), 404,
			"Producto no encontrado: Taco"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := errorOf(t, c.err)
			if status != c.wantStatus {
				t.Fatalf("status = %d, quiere %d", status, c.wantStatus)
			}
			if body.Message != c.wantMsg {
				t.Fatalf("mensaje = %q, quiere %q", body.Message, c.wantMsg)
			}
		})
	}
}

// Cancelar un pedido con algo entregado ofrece «Quitar lo que falta» y «Cerrar pedido». El texto
// viejo mandaba a «hacer un reembolso», que es salida de dinero y no lo que hace falta ahí.
func TestCancelWithDeliveriesDoesNotSuggestARefund(t *testing.T) {
	_, body := errorOf(t, domain.ErrCancelarConEntregas)
	if strings.Contains(strings.ToLower(body.Message), "reembols") {
		t.Fatalf("el texto sugiere un reembolso: %q", body.Message)
	}
	if strings.HasPrefix(body.Message, "conflicto") {
		t.Fatalf("el texto lleva el prefijo del sentinel: %q", body.Message)
	}
}

// Cada sentinel nuevo de dividir la cuenta sale con su status, su código y el texto exacto de
// contracts/api.md. Un sentinel que cayera al caso por defecto respondería 500 con «Error interno»
// justo cuando quien opera tiene al cliente enfrente.
func TestSplitBillSentinelsMapToStatusCodeAndText(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
		text   string
	}{
		{domain.ErrPieceAlreadyPaid, 409, "CONFLICT", "Ese producto ya se pagó"},
		{domain.ErrSplitPartAlreadyCharged, 409, "CONFLICT", "Esa parte ya se cobró"},
		{domain.ErrChargeKeyMismatch, 409, "CONFLICT", "Ese cobro ya se hizo con otros productos. Vuelve a intentarlo"},
		{domain.ErrPaymentVoidedKey, 409, "CONFLICT", "Ese pago ya se devolvió. Vuelve a cobrar"},
		{domain.ErrPaymentAlreadyVoided, 409, "CONFLICT", "Ese pago ya se devolvió"},
		{domain.ErrPaymentFromClosedShift, 409, "CONFLICT", "Ese pago es de un turno cerrado: devuélvelo desde Pedidos entregados"},
		{domain.ErrOrderFromClosedShift, 409, "CONFLICT", "Ese pedido es de un turno cerrado; no se divide"},
		{domain.ErrPlatformOrderNotSplittable, 409, "CONFLICT", "Los pedidos de plataforma no se dividen"},
		{domain.ErrOrderWouldBeOverpaid, 409, "CONFLICT", "Ya se cobró más de lo que quedaría. Primero hay que devolver un pago"},
		{domain.ErrMixedDeliveredPieces, 409, "CONFLICT", "Ese producto tiene piezas entregadas y otras sin entregar. Pásalas todas juntas"},
		{domain.ErrAlreadyItsOwnOrder, 409, "CONFLICT", "Ya es su propio pedido; no hace falta pasarlo"},
		{domain.ErrMoveKeyMismatch, 409, "CONFLICT", "Esto ya se pasó a otro pedido"},
		{domain.ErrOrderHasPayments, 409, "CONFLICT", "Tiene pagos: hay que devolverlos primero"},
		{domain.ErrNoProducts, 409, "CONFLICT", "Este pedido ya no tiene productos: ciérralo"},
		{domain.ErrDiscountWithPayments, 409, "CONFLICT", "Ya hay pagos; el descuento se pone antes de cobrar"},
		{domain.ErrOneChargeShape, 400, "VALIDATION", "Elige una sola forma de cobrar"},
		{domain.ErrEmptySelection, 400, "VALIDATION", "Elige qué productos paga"},
		{domain.ErrTooManyPieces, 400, "VALIDATION", "No hay tantas piezas por quitar"},
		{domain.ErrMoveWithDiscount, 409, "CONFLICT", "Quita el descuento antes de pasar productos"},
		{domain.ErrMoveTargetClosed, 409, "CONFLICT", "Ese pedido ya no recibe productos"},
		{domain.ErrMoveTargetOtherShift, 409, "CONFLICT", "Ese pedido es de otro turno"},
		{domain.ErrMergeWithShipping, 409, "CONFLICT", "Ese pedido tiene envío; cóbralo o quítalo antes de juntarlo"},
		{domain.ErrMoveRefundedLine, 409, "CONFLICT", "Ese producto tiene una devolución; no se puede pasar"},
		{domain.ErrMoveLegacyLine, 409, "CONFLICT", "Ese producto es de un pedido viejo; no se puede pasar"},
		{domain.ErrOrderClosedForVoid, 409, "CONFLICT", "Ese pedido ya se cerró; no se le pueden devolver pagos"},
		// Las variantes por operación conservan el sentinel y llevan su cola.
		{domain.ErrPieceAlreadyPaidToMove, 409, "CONFLICT", "Ese producto ya se pagó; no se puede pasar"},
		{domain.ErrPieceAlreadyPaidToRemove, 409, "CONFLICT", "Ese producto ya se pagó. Primero hay que devolver el pago"},
		{domain.ErrOrderFromClosedShiftToMove, 409, "CONFLICT", "Ese pedido es de un turno cerrado; no se puede pasar"},
		// No hay fiados (2026-10-09): el cierre se niega con su propio código y sin «conflicto».
		{domain.NoOwingOrders([]domain.OwingOrder{{Number: 7, Name: "Persa", Total: decimal.RequireFromString("65")}}),
			409, "UNPAID_ORDERS", "hay pedidos entregados sin cobrar: Persa · #7 debe $65.00. Cóbralos o cancélalos antes de cerrar"},
		{domain.ErrCancelDeliveredWithPayments, 409, "CONFLICT", "Este pedido ya tiene pagos; cancela lo que falta"},
		{domain.ErrWriteOffWithoutPayments, 409, "CONFLICT", "Este pedido no tiene pagos; cancélalo completo"},
		{domain.ErrWrittenOffNoCharge, 409, "CONFLICT", "Lo que faltaba de este pedido ya se dio por perdido"},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			status, body := errorOf(t, c.err)
			if status != c.status || body.Code != c.code || body.Message != c.text {
				t.Fatalf("= %d %s %q, quiere %d %s %q", status, body.Code, body.Message, c.status, c.code, c.text)
			}
		})
	}
	for variant, base := range map[error]error{
		domain.ErrPieceAlreadyPaidToMove:     domain.ErrPieceAlreadyPaid,
		domain.ErrPieceAlreadyPaidToRemove:   domain.ErrPieceAlreadyPaid,
		domain.ErrOrderFromClosedShiftToMove: domain.ErrOrderFromClosedShift,
	} {
		if !errors.Is(variant, base) {
			t.Errorf("%q no es %q: quien lo compare con errors.Is no lo reconocería", variant, base)
		}
	}
}

// Los códigos de la 030 (contracts/api.md): la pantalla decide qué ofrecer por el código, no por el
// texto. ORDER_CLOSED ofrece «empezar cuenta nueva»; PLATFORM_ORDER_NO_LINES no ofrece nada;
// DRAFT_CHANGED recarga la cuenta. Un CONFLICT genérico no le diría cuál de las tres hacer.
func TestDraftErrorsHaveTheirOwnCode(t *testing.T) {
	casos := []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrDraftChanged, 409, "DRAFT_CHANGED"},
		{domain.ErrDraftDiscarded, 409, "DRAFT_DISCARDED"},
		{domain.ErrDraftAlreadySent, 409, "DRAFT_SENT"},
		{domain.ErrDraftHasOrderHeader, 422, "DRAFT_HAS_ORDER_HEADER"},
		{domain.ErrOrderClosed, 409, "ORDER_CLOSED"},
		{domain.ErrPlatformOrderNoLines, 422, "PLATFORM_ORDER_NO_LINES"},
		// Envuelto con %w por quien agrega contexto, sigue siendo el mismo código.
		{fmt.Errorf("%w (renglón 3)", domain.ErrDraftChanged), 409, "DRAFT_CHANGED"},
		{fmt.Errorf("%w (pedido 12)", domain.ErrDraftAlreadySent), 409, "DRAFT_SENT"},
	}
	for _, c := range casos {
		t.Run(c.code, func(t *testing.T) {
			w := httptest.NewRecorder()
			Error(w, c.err)
			var got struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if w.Code != c.status || got.Error.Code != c.code {
				t.Fatalf("%v → %d %s, quería %d %s", c.err, w.Code, got.Error.Code, c.status, c.code)
			}
			// El texto es para quien opera: sin el nombre del sentinel base ni palabras internas.
			for _, interna := range []string{"conflicto", "datos inválidos", "borrador", "draft", "versión"} {
				if strings.Contains(strings.ToLower(got.Error.Message), interna) {
					t.Fatalf("el mensaje %q nombra %q", got.Error.Message, interna)
				}
			}
		})
	}
}

// La pantalla de caja reacciona a estos rechazos con su propia hoja (motivo de apertura, decisión de
// propinas, folio, terminal): necesita un código estable, no «datos inválidos» (spec 032).
func TestCaja032ErrorsHaveTheirOwnCode(t *testing.T) {
	for err, want := range map[error]string{
		domain.ErrOpeningReasonRequired: "OPENING_REASON_REQUIRED",
		domain.ErrTipsDecisionNeeded:    "TIPS_DECISION_REQUIRED",
		domain.ErrRefundFolioRequired:   "REFUND_FOLIO_REQUIRED",
		domain.ErrCardTerminalRequired:  "CARD_TERMINAL_REQUIRED",
		domain.ErrTerminalCountRequired: "TERMINAL_COUNT_REQUIRED",
	} {
		w := httptest.NewRecorder()
		Error(w, err)
		if w.Code != 422 || !strings.Contains(w.Body.String(), `"code":"`+want+`"`) {
			t.Errorf("%v → %d %s; quería 422 %s", err, w.Code, w.Body.String(), want)
		}
	}
}

// La tableta reacciona a un menú viejo recargándolo y pidiendo elegir de nuevo, y lo decide por el
// código, no por el texto. Un rechazo que no es de menú viejo no puede caer ahí: la tableta
// escondería el motivo real detrás de «el menú se actualizó».
func TestStaleMenuRejectionsShareOneStableCode(t *testing.T) {
	casos := []struct {
		nombre string
		err    error
		code   string
	}{
		{"extra que ya no es del producto", fmt.Errorf("%w: Chocolate no es un extra de Frappé", domain.ErrOptionNotFound), "MENU_CHANGED"},
		{"producto que ya no se vende", domain.ProductUnavailable{ProductID: 7, Name: "Chococino"}, "MENU_CHANGED"},
		{"extra pedido más veces de las que hoy se permite", fmt.Errorf("%w: Perlas admite 1", domain.ErrOptionOverMax), "MENU_CHANGED"},
		{"cuenta vacía", domain.ErrEmptyOrder, "UNPROCESSABLE"},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			w := httptest.NewRecorder()
			Error(w, c.err)
			var got struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusUnprocessableEntity || got.Error.Code != c.code {
				t.Fatalf("status %d code %q, quería 422 %q", w.Code, got.Error.Code, c.code)
			}
		})
	}
}

// Al mandar a cocina o cobrar, la tableta señala el renglón que hay que volver a elegir. Lo decide por
// el dato, no por el texto: el renglón y el producto viajan en details junto al código MENU_CHANGED.
func TestMenuChangedCarriesTheRejectedLine(t *testing.T) {
	casos := []struct {
		nombre string
		err    error
		prod   int64
	}{
		{"extra que ya no es del producto", domain.LineRejected{Index: 1, LineID: "a1b2", ProductID: 630,
			Err: fmt.Errorf("%w: Perlas no es un extra de Frappé", domain.ErrOptionNotFound)}, 630},
		{"producto que ya no se vende", domain.LineRejected{Index: 0, LineID: "a1b2", ProductID: 7,
			Err: domain.ProductUnavailable{ProductID: 7, Name: "Chococino"}}, 7},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			w := httptest.NewRecorder()
			Error(w, c.err)
			var got struct {
				Error struct {
					Code    string `json:"code"`
					Details struct {
						LineID    string `json:"lineId"`
						ProductID int64  `json:"productId"`
					} `json:"details"`
				} `json:"error"`
			}
			if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if got.Error.Code != "MENU_CHANGED" || got.Error.Details.LineID != "a1b2" || got.Error.Details.ProductID != c.prod {
				t.Fatalf("code %q lineId %q productId %d: la tableta no puede señalar qué renglón volver a elegir",
					got.Error.Code, got.Error.Details.LineID, got.Error.Details.ProductID)
			}
		})
	}
}

// La caja con asistencia (spec 046): tres 409 con su propio código, porque la hoja ofrece cosas
// distintas en cada uno. El de quien abrió nombra a la persona y llega sin el prefijo del sentinel.
func TestCashAttendanceErrorsHaveTheirOwnCode(t *testing.T) {
	for _, c := range []struct {
		err       error
		code, msg string
	}{
		{domain.ErrCashClockInRequired, "CLOCK_IN_REQUIRED", "Para abrir la caja, primero marca tu entrada"},
		{domain.CashOpenerClockedIn{Name: "Ana"}, "OPENER_NOT_CLOCKED_OUT", "Ana abrió esta caja y no ha marcado su salida"},
		{domain.ErrCashClockOutWithPIN, "CLOCK_OUT_WITH_PIN", "Marca tu salida con tu PIN para cerrar la caja"},
	} {
		w := httptest.NewRecorder()
		Error(w, c.err)
		var body errorEnvelope
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != 409 || body.Error.Code != c.code || body.Error.Message != c.msg {
			t.Errorf("%v → %d %+v; quería 409 %s «%s»", c.err, w.Code, body.Error, c.code, c.msg)
		}
	}
}

// Pasar la venta con una caja abierta es el estado del negocio, no un dato mal escrito: la pantalla
// lo distingue por el código para decir «cierra las dos cajas primero».
func TestMovingSalesWithAnOpenRegisterHasItsOwnCode(t *testing.T) {
	w := httptest.NewRecorder()
	Error(w, domain.ErrRegistersMustBeClosed)
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"code":"REGISTERS_MUST_BE_CLOSED"`) {
		t.Fatalf("→ %d %s; quería 409 REGISTERS_MUST_BE_CLOSED", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	Error(w, domain.ErrOtherBranch)
	if w.Code != 400 {
		t.Fatalf("otra sucursal → %d; quería 400", w.Code)
	}
}

// Los códigos de «Se acabó» (spec 084): la pantalla decide por el código si muestra el tope, si
// esconde el «Deshacer» o si refresca la campana.
func TestStockOutErrorsHaveTheirOwnCode(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrReportLimit, 429, "REPORT_LIMIT"},
		{domain.ErrUndoExpired, 409, "UNDO_EXPIRED"},
		{domain.ErrUndoAfterMovement, 409, "UNDO_AFTER_MOVEMENT"},
		{domain.ErrNotificationClosed, 409, "NOTIFICATION_CLOSED"},
	}
	for _, c := range cases {
		status, body := errorOf(t, c.err)
		if status != c.status || body.Code != c.code || body.Message != c.err.Error() {
			t.Errorf("%v = %d %s %q", c.err, status, body.Code, body.Message)
		}
	}
}

// Un producto agotado (spec 092) responde 409 OUT_OF_STOCK con su id y nombre como dato: la tableta
// lo marca agotado sin escarbar el texto, y el mensaje dice cuántas quedan.
func TestOutOfStockTravelsWithTheProduct(t *testing.T) {
	w := httptest.NewRecorder()
	Error(w, domain.OutOfStock{ProductID: 12, Name: "Refresco de lata", Left: decimal.NewFromInt(1)})
	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, quería 409", w.Code)
	}
	var got struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details *struct {
				ProductID   int64  `json:"productId"`
				ProductName string `json:"productName"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Error.Code != "OUT_OF_STOCK" || got.Error.Details == nil || got.Error.Details.ProductID != 12 || got.Error.Details.ProductName != "Refresco de lata" {
		t.Fatalf("respuesta = %+v", got.Error)
	}
	if got.Error.Message != "Se agotó Refresco de lata: queda 1" {
		t.Fatalf("message = %q", got.Error.Message)
	}
}

// Las fotos del catálogo (spec 091): la pantalla y el MCP distinguen «otro archivo» de «la misma
// foto, más chica» y de «el servidor no tiene dónde guardarla». Un VALIDATION genérico no lo diría.
func TestCatalogMediaErrorsHaveTheirOwnCode(t *testing.T) {
	casos := []struct {
		err    error
		status int
		code   string
		msg    string
	}{
		{fmt.Errorf("%w: la foto de 1200 mide 800×600; debe medir 1200×1200", domain.ErrImageInvalid), 422, "IMAGE_INVALID",
			"la foto de 1200 mide 800×600; debe medir 1200×1200"},
		{fmt.Errorf("%w: la foto de 400 pesa 120 KB; el máximo es 100 KB", domain.ErrImageTooLarge), 413, "IMAGE_TOO_LARGE",
			"la foto de 400 pesa 120 KB; el máximo es 100 KB"},
		{domain.ErrMediaDisabled, 503, "MEDIA_DISABLED", "las fotos no están configuradas en este servidor"},
		{fmt.Errorf("%w: objstore: PUT respondió 500", domain.ErrMediaUnavailable), 502, "MEDIA_UNAVAILABLE",
			"no se pudo guardar la foto; vuelve a intentar"},
	}
	for _, c := range casos {
		t.Run(c.code, func(t *testing.T) {
			w := httptest.NewRecorder()
			Error(w, c.err)
			var got struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if w.Code != c.status || got.Error.Code != c.code || got.Error.Message != c.msg {
				t.Fatalf("%v → %d %s %q, quería %d %s %q", c.err, w.Code, got.Error.Code, got.Error.Message, c.status, c.code, c.msg)
			}
		})
	}
}

// Un bloqueo mutuo (40P01) que Postgres resolvió abortando esta transacción no es un error del
// servidor: la otra terminó y ésta se puede reintentar. Como 500 dispara el aviso por correo y la
// pantalla dice «error del servidor» a quien solo tiene que volver a tocar.
func TestADeadlockIsAConflictToRetry(t *testing.T) {
	w := httptest.NewRecorder()
	Error(w, fmt.Errorf("traspaso: %w", &pgconn.PgError{Code: "40P01", Message: "deadlock detected"}))
	if w.Code != http.StatusConflict {
		t.Fatalf("un bloqueo mutuo respondió %d; quiere 409", w.Code)
	}
	if !strings.Contains(w.Body.String(), "vuelve a intentar") || strings.Contains(w.Body.String(), "deadlock") {
		t.Fatalf("el mensaje del bloqueo mutuo = %s; quiere «vuelve a intentar» y sin el texto de Postgres", w.Body.String())
	}
}

// LAS FECHAS QUE PASAN LO CONTADO TIENEN SU CÓDIGO (spec 098). ErrLotsExceedCounted envuelve
// ErrValidation: si su caso va después del genérico, la pantalla recibe VALIDATION y no puede decirlo
// en el artículo.
func TestLotsOverTheCountKeepTheirOwnCode(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, domain.ErrLotsExceedCounted)
	var sobre struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sobre); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || sobre.Error.Code != "LOTS_EXCEED_COUNTED" {
		t.Fatalf("respondió %d %q: cayó al VALIDATION genérico", rec.Code, sobre.Error.Code)
	}
}

// Las reglas de categoría (spec 099) llevan código propio: el MCP le dice al agente qué hacer por el
// código, y sin él todas caían a CONFLICT o VALIDATION genéricos.
func TestErrorCategoryRulesHaveTheirCode(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{fmt.Errorf("%w: «Bebidas» (id 3)", domain.ErrCategoryNameTaken), 409, "CATEGORY_NAME_TAKEN"},
		{fmt.Errorf("%w: 3 productos", domain.ErrCategoryHasActiveProducts), 409, "CATEGORY_HAS_ACTIVE_PRODUCTS"},
		{fmt.Errorf("%w: Frías", domain.ErrCategoryHasActiveChildren), 409, "CATEGORY_HAS_ACTIVE_CHILDREN"},
		{fmt.Errorf("%w: el padre debe ser raíz", domain.ErrCategoryParentInvalid), 422, "CATEGORY_PARENT_INVALID"},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			w := httptest.NewRecorder()
			Error(w, c.err)
			var got struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			_ = json.NewDecoder(w.Body).Decode(&got)
			if w.Code != c.status || got.Error.Code != c.code {
				t.Fatalf("= %d %q, quiere %d %q", w.Code, got.Error.Code, c.status, c.code)
			}
		})
	}
}

// Corregir lo cobrado y las opciones de un renglón (spec 100): cada rechazo lleva su código, porque el
// MCP le dice al agente de finanzas qué hacer por el código (repetir la vista previa, usar otra
// herramienta) y con el CONFLICT genérico no sabría cuál.
func TestErrorModifierGroupLimitsHasItsCode(t *testing.T) {
	w := httptest.NewRecorder()
	Error(w, fmt.Errorf("%w: «Aderezos» pide al menos 1", domain.ErrModifierGroupLimits))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "MODIFIER_GROUP_LIMITS") {
		t.Fatalf("= %d %s; quiere 422 MODIFIER_GROUP_LIMITS (cayó al VALIDATION genérico)", w.Code, w.Body.String())
	}
}

func TestErrorChargeCorrectionHasItsCodes(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{domain.ErrNotPlatformOrder, "NOT_PLATFORM_ORDER"},
		{domain.ErrOrderHasRefund, "ORDER_HAS_REFUND"},
		{domain.ErrChargeCorrectionNeedsSettled, "CHARGE_CORRECTION_NEEDS_SETTLED"},
		{domain.ErrNoPlatformPayment, "NO_PLATFORM_PAYMENT"},
		{domain.ErrChargeCorrectionSplit, "CHARGE_CORRECTION_SPLIT"},
		{domain.ErrChargeCorrectionTooLarge, "CHARGE_CORRECTION_TOO_LARGE"},
		{domain.ErrClosedShiftCountedMethod, "CLOSED_SHIFT_COUNTED_METHOD"},
		{domain.ErrOrderChanged, "ORDER_CHANGED"},
		{domain.ErrModifiersChangePriceWithPayments, "MODIFIERS_CHANGE_PRICE_WITH_PAYMENTS"},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			w := httptest.NewRecorder()
			Error(w, c.err)
			var got struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			_ = json.NewDecoder(w.Body).Decode(&got)
			if w.Code != http.StatusConflict || got.Error.Code != c.code {
				t.Fatalf("= %d %q, quiere 409 %q", w.Code, got.Error.Code, c.code)
			}
		})
	}
}

// Un Aceptar tardío NO es «otra tableta ya lo atendió» (pruebas con Uber del
// 2026-12-10): el pedido venció o la plataforma lo canceló, y la tableta tiene que poder decirlo. Los
// dos siguen siendo ErrPedidoYaDecidido para quien solo pregunta si se puede decidir.
func TestALateDecisionSaysWhyItCannotBeDecided(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{domain.ErrIncomingExpired, "INCOMING_EXPIRED"},
		{domain.ErrIncomingCancelledByPlatform, "INCOMING_CANCELLED"},
		{fmt.Errorf("%w (está aceptado)", domain.ErrPedidoYaDecidido), "ALREADY_DECIDED"},
	}
	// Que la plataforma no confirme tiene su código: un 500 del POS NO es «la plataforma no lo
	// confirmó», y la tableta decía eso para los dos.
	if status, body := errorOf(t, fmt.Errorf("%w: Uber Eats", domain.ErrPlatformDidNotConfirm)); status != 409 || body.Code != "PLATFORM_DID_NOT_CONFIRM" {
		t.Errorf("la plataforma no confirmó = %d %s", status, body.Code)
	}
	// «Allá ya no se puede cancelar» (spec 114) no es «no confirmó»: reintentar no sirve.
	if status, body := errorOf(t, fmt.Errorf("%w: HTTP 404", domain.ErrPlatformCancelRefused)); status != 409 || body.Code != "PLATFORM_CANCEL_REFUSED" {
		t.Errorf("la plataforma ya no deja cancelar = %d %s", status, body.Code)
	}
	for _, c := range cases {
		if !errors.Is(c.err, domain.ErrPedidoYaDecidido) {
			t.Errorf("%v dejó de ser «ya decidido»", c.err)
		}
		status, body := errorOf(t, c.err)
		if status != 409 || body.Code != c.code {
			t.Errorf("%v = %d %s; quería 409 %s", c.err, status, body.Code, c.code)
		}
	}
}

func TestStoreRoleRequiredIs422WithItsOwnCode(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, fmt.Errorf("x: %w", domain.ErrPlatformStoreRoleRequired))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"PLATFORM_STORE_ROLE_REQUIRED"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}
