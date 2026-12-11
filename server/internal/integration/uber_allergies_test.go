//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// LAS ALERGIAS LLEGAN A COCINA (spec 114). Uber manda por platillo los alérgenos a evitar y lo que
// escribió el cliente; el POS no las leía y cocina preparaba como si no existieran. Uber exige
// además rechazar el pedido cuyas alergias o instrucciones no se pueden pasar.

const detalleConAlergia = `{
  "id":"ped-alergia","display_id":"4F2A9","placed_at":"2026-09-17T18:04:00Z","type":"DELIVERY",
  "eater":{"first_name":"Mariana"},
  "payment":{"charges":{"total":{"amount":26000}}},
  "cart":{"special_instructions":"Sin cubiertos, tocar el timbre","items":[
    {"id":"taro","title":"Taro con perlas","quantity":1,"price":{"unit_price":{"amount":12000}},
     "special_requests":{"allergy":{"allergens_to_exclude":[{"type":"DAIRY"},{"type":"PEANUTS"}],"allergy_instructions":"soy alérgico a la leche"}},
     "selected_modifier_groups":[{"selected_items":[{"id":"perlas","title":"Perlas","quantity":1,"price":{"unit_price":{"amount":0}},
       "special_requests":[{"allergy":{"allergens_to_exclude":[{"type":"GLUTEN"}]}}]}]}]},
    {"id":"crepa","title":"Crepa de Nutella","quantity":1,"price":{"unit_price":{"amount":14000}}}]}}`

// detalleIntransmisible trae una alergia «otro» sin texto: no se sabe a qué es alérgico el cliente.
const detalleIntransmisible = `{
  "id":"ped-intrans","display_id":"9C1B7","placed_at":"2026-09-17T18:04:00Z","type":"DELIVERY",
  "eater":{"first_name":"Luis"},
  "payment":{"charges":{"total":{"amount":12000}}},
  "cart":{"items":[{"id":"taro","title":"Taro con perlas","quantity":1,"price":{"unit_price":{"amount":12000}},
     "special_requests":{"allergy":{"allergens_to_exclude":[{"type":"OTHER"}]}}}]}}`

const alergiaDelTaro = "Sin: lácteos, cacahuate · «soy alérgico a la leche»"

// capturaDeLogs junta lo que se loguea durante la prueba, para verificar que la alergia —dato de
// salud del cliente— no aparece (FR-014).
func capturaDeLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestAllergiesReachTheCardTheBoardAndTheKitchen(t *testing.T) {
	logs := capturaDeLogs(t)
	e := nuevoCiclo(t, "alergias", fixedNow)
	e.decisor.detalle = []byte(detalleConAlergia)
	cuerpo := avisoDePedido("evt-alergia", e.tienda)
	if _, err := e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, e.llave), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("recibir: %v", err)
	}
	ctx := e.tenant(t)

	pendientes, err := e.svc.Pendientes(ctx)
	if err != nil || len(pendientes) != 1 {
		t.Fatalf("pendientes = %d, %v", len(pendientes), err)
	}
	p := pendientes[0]
	if p.Instructions != "Sin cubiertos, tocar el timbre" {
		t.Errorf("la tarjeta no trae las instrucciones del pedido: %q", p.Instructions)
	}
	if p.Lines[0].Allergy != alergiaDelTaro || p.Lines[0].Options[0].Allergy != "Sin: gluten" {
		t.Errorf("la tarjeta trae %q / %q", p.Lines[0].Allergy, p.Lines[0].Options[0].Allergy)
	}
	// Lo que pinta la tableta sale de la forma común de pedidos entrantes (GET /orders/incoming), no de
	// Pendientes: la prueba con usuario nuevo encontró la alergia en la base y ausente en la tarjeta
	// porque esa traducción no copiaba los campos nuevos.
	comunes, err := app.NewIncomingOrdersService(e.svc).Pending(ctx)
	if err != nil || len(comunes) != 1 {
		t.Fatalf("pedidos entrantes = %d, %v", len(comunes), err)
	}
	if comunes[0].Instructions != "Sin cubiertos, tocar el timbre" || comunes[0].Lines[0].Allergy != alergiaDelTaro ||
		comunes[0].Lines[0].Options[0].Allergy != "Sin: gluten" {
		t.Fatalf("GET /orders/incoming no lleva la alergia o las instrucciones: %+v", comunes[0])
	}
	// JSON crudo: sin alergia, el campo no viaja; los arreglos siguen siendo arreglos.
	crudo, _ := json.Marshal(comunes)
	if strings.Contains(string(crudo), `"allergy":""`) || strings.Contains(string(crudo), `"options":null`) {
		t.Errorf("el JSON de la tarjeta lleva campos vacíos o null: %s", crudo)
	}

	aceptado, err := e.svc.Aceptar(ctx, p.ID, e.usuario)
	if err != nil {
		t.Fatalf("aceptar: %v", err)
	}
	var alergia, notas string
	if err := e.owner.Pool.QueryRow(context.Background(), `select coalesce(l.allergy, ''), coalesce(o.notes, '')
		from order_lines l join orders o on o.id = l.order_id
		where l.order_id = $1 and l.product_name = 'Taro con perlas'`, aceptado.ID).Scan(&alergia, &notas); err != nil {
		t.Fatal(err)
	}
	if want := alergiaDelTaro + " · Perlas: Sin: gluten"; alergia != want {
		t.Errorf("el renglón del POS dice %q; quería %q", alergia, want)
	}
	if notas != "Sin cubiertos, tocar el timbre" {
		t.Errorf("el pedido del POS no trae las instrucciones: %q", notas)
	}
	var sinAlergia *string
	if err := e.owner.Pool.QueryRow(context.Background(), `select allergy from order_lines where order_id = $1 and product_name = 'Crepa de Nutella'`, aceptado.ID).Scan(&sinAlergia); err != nil || sinAlergia != nil {
		t.Errorf("la crepa sin alergia quedó con %v (%v): se espera NULL, nunca ''", sinAlergia, err)
	}

	// El tablero y el detalle (de donde sale la comanda).
	tablero, err := e.orders.Board(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range tablero {
		if o.ID != aceptado.ID {
			continue
		}
		if o.Notes != "Sin cubiertos, tocar el timbre" || o.Lines[0].Allergy == "" {
			t.Errorf("el tablero trae notas %q y alergia %q", o.Notes, o.Lines[0].Allergy)
		}
	}
	detalle, err := e.orders.Detail(ctx, aceptado.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detalle.Lines[0].Allergy == "" || detalle.Notes == nil {
		t.Errorf("el detalle (la comanda) no trae la alergia o las instrucciones: %+v", detalle.Lines[0])
	}

	if strings.Contains(logs.String(), "alérgico") || strings.Contains(logs.String(), "cacahuate") {
		t.Errorf("la alergia del cliente quedó en los registros del servidor:\n%s", logs)
	}
}

// Partir la cuenta o pasar productos copia el renglón: la alergia va con él.
func TestSplittingALineKeepsItsAllergy(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "alergia-partir", fixedNow)
	ctx, id := e.aceptadoDeUber(t, "AP-1")
	var lineID int64
	if err := e.owner.Pool.QueryRow(context.Background(), `insert into order_lines (order_id, product_name,
		quantity, unit_price, line_total, allergy, company_id)
		select $1, 'Taro', 2, 10, 20, 'Sin: lácteos', company_id from orders where id = $1 returning id`, id).Scan(&lineID); err != nil {
		t.Fatal(err)
	}
	q := e.app.QC(ctx)
	nuevo, err := q.SplitOffOrderLine(ctx, db.SplitOffOrderLineParams{OrderID: id, Quantity: decimal.NewFromInt(1), LineTotal: decimal.NewFromInt(10), LineID: lineID})
	if err != nil {
		t.Fatalf("partir: %v", err)
	}
	var alergia string
	if err := e.owner.Pool.QueryRow(context.Background(), `select coalesce(allergy, '') from order_lines where id = $1`, nuevo).Scan(&alergia); err != nil {
		t.Fatal(err)
	}
	if alergia != "Sin: lácteos" {
		t.Fatalf("el renglón partido perdió la alergia: %q", alergia)
	}
}

func TestAnOrderWhoseAllergiesCannotBeRelayedIsRejectedAlone(t *testing.T) {
	logs := capturaDeLogs(t)
	e := nuevoCiclo(t, "intransmisible", fixedNow)
	credencialesDeUber(t, e)
	e.decisor.detalle = []byte(detalleIntransmisible)

	// Uber no confirma el rechazo: no queda nada y el aviso responde error (Uber lo reintenta).
	e.decisor.niega = errors.New("HTTP 503")
	cuerpo := avisoDePedido("evt-intrans", e.tienda)
	if _, err := e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, e.llave), Ambiente: "sandbox",
	}); err == nil {
		t.Fatal("un rechazo que Uber no confirmó se dio por bueno")
	}
	var filas int
	if err := e.owner.Pool.QueryRow(context.Background(), `select count(*) from platform_incoming_orders where external_order_id = 'ped-intrans'`).Scan(&filas); err != nil || filas != 0 {
		t.Fatalf("quedaron %d filas del pedido no rechazado (%v): sonaría en la tableta", filas, err)
	}

	// Uber confirma en el reintento.
	e.decisor.niega = nil
	if _, err := e.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, e.llave), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("reintento: %v", err)
	}
	if e.decisor.ultimoRechazo != "SPECIAL_INSTRUCTIONS" {
		t.Fatalf("Uber recibió el rechazo %q", e.decisor.ultimoRechazo)
	}
	var estado, motivo string
	var quien *int64
	if err := e.owner.Pool.QueryRow(context.Background(), `select state::text, coalesce(deny_reason, ''), decided_by
		from platform_incoming_orders where external_order_id = 'ped-intrans'`).Scan(&estado, &motivo, &quien); err != nil {
		t.Fatal(err)
	}
	if estado != "rechazado" || motivo != "special_instructions" || quien == nil || *quien != e.usuario {
		t.Fatalf("quedó %s / %q / %v; quería rechazado por quien capturó el acceso", estado, motivo, quien)
	}
	pendientes, _ := e.svc.Pendientes(e.tenant(t))
	if len(pendientes) != 0 {
		t.Fatal("el pedido rechazado solo apareció por aceptar")
	}
	if strings.Contains(logs.String(), "Taro") {
		t.Errorf("el detalle del pedido quedó en los registros:\n%s", logs)
	}
}

func credencialesDeUber(t *testing.T, e cicloEscenario) {
	t.Helper()
	if _, err := e.owner.Pool.Exec(context.Background(), `
		insert into platform_credentials (delivery_platform_id, client_id, client_secret_encrypted, updated_by, company_id)
		select id, 'cliente-uber', decode(repeat('00', 32), 'hex'), $1, $2 from delivery_platforms where name = 'Uber Eats' and company_id = $2`, e.usuario, e.empresa); err != nil {
		t.Fatalf("credenciales de Uber: %v", err)
	}
}
