//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"uuid"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// EL DESGLOSE POR FORMA DE PAGO DEL CIERRE SUMA EXACTAMENTE EL COBRADO.
//
// El correo dice «Cobrado» y debajo cuánto fue en efectivo y en cada tarjeta. Los renglones salen del
// mismo conjunto de cobros que el total; si un pago dividido contara su pedido en los dos métodos,
// o la propina se colara como un renglón, el desglose sumaría más que el total y quien lo lee
// reportaría dinero que el negocio no tuvo.
func TestElDesgloseDelCierreSumaElCobrado(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	orders := app.NewOrdersService(st, clock)
	back := app.NewBackofficeService(st, clock)
	cajero := makeUser(t, st, "cajero_desglose", "admin")
	reg := principalRegister(t, st)
	sinArqueoPorTerminal(t, st)
	efectivo := paymentMethodID(t, st, "Efectivo")
	debito := paymentMethodID(t, st, "Tarjeta débito")

	var correo mailtpl.Message
	resumen := app.NewDailySummaryService(st, clock, func(_ []string, m mailtpl.Message) error { correo = m; return nil }, "https://app.ejemplo.mx")
	if err := resumen.SetEmails(ctx, []string{"dueno@ejemplo.com"}); err != nil {
		t.Fatal(err)
	}

	abrirCajaPrincipal(t, st, cajero)
	cobrarConPropina(t, ctx, st, orders, "desg efectivo", "100", "10", cajero, efectivo)
	cobrarConPropina(t, ctx, st, orders, "desg debito", "200", "0", cajero, debito)
	// Pago dividido: 120 en efectivo y 180 con tarjeta de UN solo pedido.
	prod := makeProduct(t, st, "Dividida desg", dec("300"), false)
	if _, err := st.Pool.Exec(ctx, "update products set needs_prep = false where id = $1", prod); err != nil {
		t.Fatal(err)
	}
	if _, err := crearYCobrar(t, ctx, orders, app.CreateOrderCmd{
		ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: cajero,
		Lines: []domain.OrderLineInput{{ProductID: prod, Qty: dec("1")}},
		Payments: []app.PaymentInput{
			{MethodID: efectivo, Amount: dec("120")},
			{MethodID: debito, Amount: dec("180")},
		},
	}); err != nil {
		t.Fatal(err)
	}
	entregarPendientes(t, st)
	total := dec("230")
	if _, err := back.CloseSession(ctx, reg, cajero, app.CierreCmd{Total: &total, Motivo: "prueba", Propinas: "quedan_en_caja"}); err != nil {
		t.Fatal(err)
	}
	if err := resumen.SendPending(ctx, defaultCompanyID); err != nil {
		t.Fatal(err)
	}

	html, txt := correo.HTML(), correo.Text()
	if !strings.Contains(txt, "Cobrado por forma de pago") {
		t.Fatalf("el cierre no trae el desglose por forma de pago:\n%s", txt)
	}
	// Lo esperado se calcula aparte, con una consulta independiente por método.
	for etiqueta, monto := range map[string]string{"Efectivo": "$220.00", "Tarjeta débito": "$380.00"} {
		var renglon string
		for _, l := range strings.Split(txt, "\n") {
			if strings.HasPrefix(l, etiqueta) && strings.Contains(l, monto) {
				renglon = l
			}
		}
		if renglon == "" {
			t.Fatalf("la forma de pago %q debe salir con %s (el pago dividido cuenta cada parte en su método, una vez):\n%s", etiqueta, monto, txt)
		}
	}
	if !strings.Contains(html, "$600.00") {
		t.Fatalf("«Cobrado» debe ser $600.00 (sin la propina de $10):\n%s", txt)
	}
	if strings.Contains(txt, "$610.00") {
		t.Fatalf("la propina se coló en el desglose:\n%s", txt)
	}
	if !strings.Contains(txt, "no suman") {
		t.Fatalf("el desglose no dice que propinas y fondo no suman:\n%s", txt)
	}

	// La suma de la consulta del desglose es la cifra «Cobrado» de la consulta del total.
	day := domain.BusinessDate(fixedNow, domain.LoadBusinessLocation(domain.DefaultTimezone))
	dia := pgtype.Date{Time: day, Valid: true}
	qc := st.QC(ctx)
	rows, err := qc.DaySummaryByMethod(ctx, dia)
	if err != nil {
		t.Fatal(err)
	}
	money, err := qc.DaySummaryMoney(ctx, dia)
	if err != nil {
		t.Fatal(err)
	}
	suma := dec("0")
	for _, r := range rows {
		suma = suma.Add(r.Total)
	}
	if !suma.Equal(money.Sales) {
		t.Fatalf("el desglose suma %s y «Cobrado» es %s: %s de diferencia en una forma de pago duplicada o perdida", suma, money.Sales, suma.Sub(money.Sales))
	}

	// Aislamiento: ninguna empresa ajena ve estos cobros, en los tres casos.
	inTheThreeCases(t, defaultCompanyID, 999, func(t *testing.T, ast *store.Store, actx context.Context) {
		got, err := ast.QC(actx).DaySummaryByMethod(actx, dia)
		if err == nil && len(got) != 0 {
			t.Fatalf("otra empresa ve %d renglones del desglose", len(got))
		}
	})
}

// Un día sin cobros dice «Sin cobros.» en vez de una tabla vacía.
func TestElDesgloseDelCierreSinCobros(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	back := app.NewBackofficeService(st, clock)
	cajero := makeUser(t, st, "cajero_desglose0", "admin")
	reg := principalRegister(t, st)
	var correo mailtpl.Message
	resumen := app.NewDailySummaryService(st, clock, func(_ []string, m mailtpl.Message) error { correo = m; return nil }, "https://app.ejemplo.mx")
	if err := resumen.SetEmails(ctx, []string{"dueno@ejemplo.com"}); err != nil {
		t.Fatal(err)
	}
	abrirCajaPrincipal(t, st, cajero)
	cero := dec("0")
	if _, err := back.CloseSession(ctx, reg, cajero, app.CierreCmd{Total: &cero, Motivo: "prueba"}); err != nil {
		t.Fatal(err)
	}
	if err := resumen.SendPending(ctx, defaultCompanyID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(correo.Text(), "Sin cobros.") {
		t.Fatalf("un día sin cobros debe decir «Sin cobros.»:\n%s", correo.Text())
	}
}
