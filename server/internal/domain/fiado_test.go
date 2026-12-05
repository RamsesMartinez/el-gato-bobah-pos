package domain

import (
	"errors"
	"strings"
	"testing"
)

// NO HAY FIADOS (decisión del dueño, 2026-10-09). La caja no cierra con un pedido entregado que
// debe, y el mensaje nombra cada uno con lo que debe: un «hay pedidos sin cobrar» a secas manda al
// operador a recorrer la fila comparando, justo cuando cierra y con prisa.
func TestNoOwingOrders(t *testing.T) {
	if err := NoOwingOrders(nil); err != nil {
		t.Fatalf("sin pedidos que deban, la caja cierra: err = %v", err)
	}

	ref := "CEN000261205K7M3PX"
	err := NoOwingOrders([]OwingOrder{
		{ID: 1, Number: 12, Name: "Persa", Total: d("120"), Paid: d("55")},
		{ID: 2, Number: 13, Total: d("20")},
		{ID: 3, Reference: &ref, Name: "Siamés", Total: d("30")},
	})
	if !errors.Is(err, ErrUnpaidOrders) {
		t.Fatalf("err = %v, quiere ErrUnpaidOrders", err)
	}
	for _, want := range []string{"Persa · #12 debe $65.00", "#13 debe $20.00", "Siamés · CEN000261205K7M3PX debe $30.00", "Cóbralos o cancélalos"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("el mensaje %q no dice %q", err.Error(), want)
		}
	}
	if errors.Is(err, ErrConflict) {
		t.Error("no envuelve ErrConflict: su mensaje saldría con el prefijo «conflicto» si alguien lo encadena")
	}

	// Un pedido cubierto al centavo no debe nada: el MISMO predicado que lo da por saldado.
	if err := NoOwingOrders([]OwingOrder{{Number: 14, Total: d("50"), Paid: d("50")}}); err != nil {
		t.Fatalf("un pedido saldado no bloquea: err = %v", err)
	}
}

// «CANCELAR LO QUE FALTA» (dueño, 2026-10-09, opción A). Un entregado pagado a medias cuyo cliente se
// fue: lo pagado se queda como venta y lo que falta se da por perdido con su motivo. Solo con pagos
// (sin pagos se cancela el pedido entero) y solo si debe algo.
func TestWriteOffRemainder(t *testing.T) {
	casos := []struct {
		nombre      string
		status      string
		total, paid string
		want        string
		err         error
	}{
		{"pagó una parte", StatusEntregada, "100", "40", "60", nil},
		{"sin pagos se cancela entero", StatusEntregada, "100", "0", "", ErrWriteOffWithoutPayments},
		{"pagado no debe nada", StatusEntregada, "100", "100", "", ErrCancelDeliveredPaid},
		{"en cocina todavía no", StatusLista, "100", "40", "", ErrWriteOffNotDelivered},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			got, err := WriteOffRemainder(c.status, d(c.total), d(c.paid))
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("err = %v, quiere %v", err, c.err)
				}
				return
			}
			if err != nil || !got.Equal(d(c.want)) {
				t.Fatalf("= %s, %v; quiere %s", got, err, c.want)
			}
		})
	}
}

// Lo perdido deja de deberse: un pedido con su resto dado por perdido no bloquea el cierre. Pero NO
// es un cobro: Owed lo resta de lo que falta y nada más.
func TestOwedSubtractsTheWriteOff(t *testing.T) {
	if got := Owed(d("100"), d("40"), d("60")); !got.IsZero() {
		t.Fatalf("Owed = %s, quiere 0", got)
	}
	if got := Owed(d("100"), d("40"), d("0")); !got.Equal(d("60")) {
		t.Fatalf("Owed = %s, quiere 60", got)
	}
	if err := NoOwingOrders([]OwingOrder{{Number: 1, Total: d("100"), Paid: d("40"), WrittenOff: d("60")}}); err != nil {
		t.Fatalf("un pedido con su resto perdido bloqueó el cierre: %v", err)
	}
}

// Cancelar un entregado que debe es la salida de «se fue sin pagar». Solo sin pagos: con un cobro
// adentro, cancelarlo sacaría de Ventas un dinero que sí está en el cajón.
func TestCanCancelDelivered(t *testing.T) {
	casos := []struct {
		nombre      string
		total, paid string
		want        error
	}{
		{"debe todo", "100", "0", nil},
		{"pagó una parte", "100", "40", ErrCancelDeliveredWithPayments},
		{"pagado", "100", "100", ErrCancelDeliveredPaid},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			err := CanCancelDelivered(d(c.total), d(c.paid), d("0"))
			if c.want == nil && err != nil || c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("err = %v, quiere %v", err, c.want)
			}
		})
	}
}

// PAGO REBOTADO (spec 102). Cada borde por el que ya se pierde dinero: rebotar efectivo dejaría el
// arqueo de un turno cerrado con billetes que nadie quitó; un pedido de plataforma lo paga la
// plataforma; un segundo rebote, o uno sobre un pedido que ya dio por perdido lo que faltaba,
// reescribiría la fecha de una pérdida que ya existe.
func TestPaymentBounce(t *testing.T) {
	base := func() BounceInput {
		return BounceInput{
			Status: StatusEntregada, Total: d("100"), PaidLive: d("100"),
			Amount: d("100"), MethodPaid: d("100"),
		}
	}
	casos := []struct {
		nombre   string
		mod      func(*BounceInput)
		want     error
		writeOff string
	}{
		{"pago completo: se pierde su monto", func(*BounceInput) {}, nil, "100"},
		{"dos pagos, rebota uno: se pierde solo ese", func(in *BounceInput) { in.Amount = d("40"); in.MethodPaid = d("40") }, nil, "40"},
		{"pagado de más: no queda nada que perder", func(in *BounceInput) { in.PaidLive = d("150"); in.Amount = d("40"); in.MethodPaid = d("40") }, nil, "0"},
		{"plataforma", func(in *BounceInput) { in.Platform = true }, ErrBouncePlatform, ""},
		{"no entregado", func(in *BounceInput) { in.Status = StatusAbierta }, ErrWriteOffNotDelivered, ""},
		{"ya rebotado", func(in *BounceInput) { in.AlreadyBounced = true }, ErrPaymentAlreadyBounced, ""},
		{"efectivo", func(in *BounceInput) { in.TouchesDrawer = true }, ErrBounceTouchesDrawer, ""},
		{"ya dado por perdido", func(in *BounceInput) { in.WrittenOff = d("20") }, ErrBounceAlreadyWrittenOff, ""},
		{"devoluciones de su medio sin cubrir", func(in *BounceInput) { in.MethodRefunded = d("10") }, ErrBounceUncoversRefunds, ""},
		{"devoluciones cubiertas por otro pago del medio", func(in *BounceInput) {
			in.Amount = d("40")
			in.MethodPaid = d("100")
			in.MethodRefunded = d("10")
		}, nil, "40"},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			in := base()
			c.mod(&in)
			got, err := PaymentBounce(in)
			if c.want != nil {
				if !errors.Is(err, c.want) {
					t.Fatalf("err = %v, quiere %v", err, c.want)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if !got.Equal(d(c.writeOff)) {
				t.Fatalf("se da por perdido %s, quiere %s", got, c.writeOff)
			}
		})
	}
}

// Un pedido con lo perdido ya escrito no se cancela: tras un rebote puede quedar sin un solo pago
// vivo, y cancelarlo repondría inventario de una comida que salió y borraría la pérdida de Ventas.
func TestCanCancelDeliveredWithWriteOff(t *testing.T) {
	if err := CanCancelDelivered(d("100"), d("0"), d("100")); !errors.Is(err, ErrCancelWrittenOff) {
		t.Fatalf("err = %v, quiere ErrCancelWrittenOff", err)
	}
}
