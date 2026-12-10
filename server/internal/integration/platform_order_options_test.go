//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// sembrarRenglonEntrante agrega un renglón (o una opción, con padre) al pedido entrante, como lo deja
// el webhook: con su pareja del catálogo cuando la tiene.
func sembrarRenglonEntrante(t *testing.T, e cicloEscenario, pedido int64, padre *int64, externo, nombre, qty, precio string, producto, opcion *int64) int64 {
	t.Helper()
	var id int64
	if err := e.owner.Pool.QueryRow(context.Background(), `
		insert into platform_incoming_order_lines (company_id, incoming_order_id, parent_line_id, external_item_id,
		       external_name, quantity, unit_price, product_id, modifier_option_id)
		values ($1, $2, $3, $4, $5, $6::numeric, $7::numeric, $8, $9) returning id`,
		e.empresa, pedido, padre, externo, nombre, qty, precio, producto, opcion).Scan(&id); err != nil {
		t.Fatalf("sembrar el renglón %s: %v", nombre, err)
	}
	return id
}

// LAS OPCIONES EMPAREJADAS DE UN PEDIDO DE PLATAFORMA LLEGAN AL RENGLÓN COMO OPCIONES DEL CATÁLOGO
// (pruebas con Uber del 2026-12-10). Antes solo viajaban como texto en la nota: el ticket reimpreso
// salía sin ellas, los reportes de opciones vendidas y de salud de inventario no las contaban, y el
// costo del renglón quedaba en cero.
//
// Lo que NO debe pasar al arreglarlo, y que este test nombra:
//   - Cobrar la opción dos veces: el precio del platillo que manda la plataforma ya la incluye, así
//     que la opción entra sin precio propio y el total del pedido no cambia.
//   - Descontar la opción dos veces del almacén: ya la descuenta el árbol al aceptar; guardar la
//     opción en el renglón no descuenta nada.
//   - Repetirla en la nota: cocina la leería dos veces.
func TestPairedPlatformOptionsReachTheLineWithoutChargingOrDepletingTwice(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "opciones-al-renglon", fixedNow)
	ctx := e.tenant(t)
	bg := context.Background()

	var perlaInsumo, receta, categoria, frappe, grupo, perla int64
	if err := e.owner.Pool.QueryRow(bg, `
		insert into ingredients (company_id, name, base_unit_id) select $1, 'Perla opciones', id from units where code = 'g' returning id`,
		e.empresa).Scan(&perlaInsumo); err != nil {
		t.Fatal(err)
	}
	if err := e.owner.Pool.QueryRow(bg, `insert into recipes (company_id) values ($1) returning id`, e.empresa).Scan(&receta); err != nil {
		t.Fatal(err)
	}
	if _, err := e.owner.Pool.Exec(bg, `
		insert into recipe_items (company_id, recipe_id, ingredient_id, quantity, unit_id)
		select $1, $2, $3, 50, id from units where code = 'g'`, e.empresa, receta, perlaInsumo); err != nil {
		t.Fatal(err)
	}
	if err := e.owner.Pool.QueryRow(bg, `insert into categories (company_id, name) values ($1, 'Bebidas opciones') returning id`, e.empresa).Scan(&categoria); err != nil {
		t.Fatal(err)
	}
	if err := e.owner.Pool.QueryRow(bg, `
		insert into products (company_id, name, category_id, price, current_cost) values ($1, 'Frappé catálogo', $2, 70, 20) returning id`,
		e.empresa, categoria).Scan(&frappe); err != nil {
		t.Fatal(err)
	}
	if err := e.owner.Pool.QueryRow(bg, `insert into modifier_groups (company_id, name) values ($1, 'Toppings') returning id`, e.empresa).Scan(&grupo); err != nil {
		t.Fatal(err)
	}
	if err := e.owner.Pool.QueryRow(bg, `
		insert into modifier_options (company_id, group_id, name, price_delta, current_cost, recipe_id)
		values ($1, $2, 'Perla', 10, 3.5, $3) returning id`, e.empresa, grupo, receta).Scan(&perla); err != nil {
		t.Fatal(err)
	}

	pedido := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "OP-1", fixedNow.Add(5*time.Minute))
	// 2 frappés a $60 (el precio de la plataforma ya trae la perla de $10) = $120, el total del pedido.
	platillo := sembrarRenglonEntrante(t, e, pedido, nil, "taro", "Frappé Taro", "2", "60", &frappe, nil)
	sembrarRenglonEntrante(t, e, pedido, &platillo, "perla", "Extra perla", "1", "10", nil, &perla)
	sembrarRenglonEntrante(t, e, pedido, &platillo, "hielo", "Sin hielo", "1", "0", nil, nil)

	aceptado, err := e.svc.Aceptar(ctx, pedido, e.usuario)
	if err != nil {
		t.Fatalf("aceptar: %v", err)
	}

	var grupoT, nombre string
	var cantidad int
	var precio, costo decimal.Decimal
	var opciones int
	if err := e.owner.Pool.QueryRow(bg, `
		select count(*) over (), m.group_title, m.option_name, m.quantity, m.price_delta, m.unit_cost
		  from order_line_modifiers m join order_lines l on l.id = m.order_line_id
		 where l.order_id = $1 and m.modifier_option_id = $2`, aceptado.ID, perla).
		Scan(&opciones, &grupoT, &nombre, &cantidad, &precio, &costo); err != nil {
		t.Fatalf("la opción emparejada no llegó a las opciones del renglón (el ticket sale sin ella): %v", err)
	}
	if opciones != 1 || grupoT != "Toppings" || nombre != "Perla" || cantidad != 1 {
		t.Fatalf("la opción del renglón quedó %d× %q / %q ×%d; quería una Perla de Toppings, 1 por frappé", opciones, grupoT, nombre, cantidad)
	}
	if !precio.IsZero() {
		t.Fatalf("la perla entró con precio %s: el precio del platillo de la plataforma ya la incluye y "+
			"la opción se COBRARÍA DOS VECES en cualquier recálculo del renglón", precio)
	}
	if !costo.Equal(decimal.RequireFromString("3.5")) {
		t.Fatalf("el costo de la opción quedó en %s; es copia del costo vigente (3.5)", costo)
	}
	var sinPareja int
	if err := e.owner.Pool.QueryRow(bg, `
		select count(*) from order_line_modifiers m join order_lines l on l.id = m.order_line_id where l.order_id = $1`,
		aceptado.ID).Scan(&sinPareja); err != nil || sinPareja != 1 {
		t.Fatalf("el pedido trae %d opciones de catálogo (err %v); la que no tiene pareja no tiene a qué apuntar", sinPareja, err)
	}

	var total, sumaRenglones, totalRenglon, costoRenglon decimal.Decimal
	var nota string
	if err := e.owner.Pool.QueryRow(bg, `
		select o.total, (select sum(line_total) from order_lines where order_id = o.id),
		       l.line_total, l.unit_cost, coalesce(l.notes, '')
		  from orders o join order_lines l on l.order_id = o.id where o.id = $1`, aceptado.ID).
		Scan(&total, &sumaRenglones, &totalRenglon, &costoRenglon, &nota); err != nil {
		t.Fatal(err)
	}
	if !total.Equal(decimal.NewFromInt(120)) || !sumaRenglones.Equal(total) || !totalRenglon.Equal(decimal.NewFromInt(120)) {
		t.Fatalf("total %s, renglones %s: la plataforma cobró 120 y la opción no suma otra vez", total, sumaRenglones)
	}
	// Costo por unidad, como en el mostrador: el del platillo más el de sus opciones.
	if !costoRenglon.Equal(decimal.RequireFromString("23.5")) {
		t.Fatalf("el costo del renglón quedó en %s; quería 20 del frappé + 3.5 de la perla", costoRenglon)
	}
	if nota != "Sin hielo" {
		t.Fatalf("la nota dice %q: la perla ya va en las opciones del renglón y cocina la leería dos veces; "+
			"lo que no tiene pareja («Sin hielo») sí va", nota)
	}

	// EL TICKET Y LA COMANDA SE ARMAN CON EL DETALLE DEL PEDIDO: tiene que traer la opción, la nota con
	// lo que no tiene pareja y el número que el cliente ve en Uber. La reimpresión salía con
	// «1x Combo @$333» y nada más.
	detalle, err := e.orders.Detail(ctx, aceptado.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detalle.PlatformName != "Uber Eats" || detalle.PlatformDisplayID != "OP-1" {
		t.Fatalf("el detalle dice plataforma %q, número %q; el ticket no puede decir qué pedido de Uber es",
			detalle.PlatformName, detalle.PlatformDisplayID)
	}
	if l := detalle.Lines[0]; len(l.Modifiers) != 1 || l.Modifiers[0].Name != "Perla" || l.Notes != "Sin hielo" {
		t.Fatalf("el renglón del detalle trae opciones %+v y nota %q; quería Perla y «Sin hielo»", l.Modifiers, l.Notes)
	}

	var perlaSalio decimal.Decimal
	if err := e.owner.Pool.QueryRow(bg, `
		select coalesce(sum(quantity), 0) from stock_movements where order_id = $1 and ingredient_id = $2`,
		aceptado.ID, perlaInsumo).Scan(&perlaSalio); err != nil {
		t.Fatal(err)
	}
	if !perlaSalio.Equal(decimal.NewFromInt(-100)) {
		t.Fatalf("salieron %s g de perla; quería -100 (50 por frappé): la opción se DESCONTÓ DOS VECES o ninguna", perlaSalio)
	}
}

// QUITAR UN PRODUCTO DE UN PEDIDO QUE COBRÓ LA PLATAFORMA (pruebas con Uber del 2026-12-10). El
// pedido nace cobrado por la plataforma, y el POS respondía «Ya se cobró más de lo que quedaría.
// Primero hay que devolver un pago»: un pago que quien opera nunca registró, y que tampoco puede
// devolver, porque el dinero lo tiene la plataforma. Quitar productos aquí no cambia lo que la
// plataforma cobró ni lo que va a depositar; el cambio se hace en la plataforma.
func TestRemovingProductsFromAPlatformCollectedOrderSaysWhereToDoIt(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "quitar-renglon", fixedNow)
	ctx := e.tenant(t)
	bg := context.Background()

	pedido := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "QR-1", fixedNow.Add(5*time.Minute))
	sembrarRenglonEntrante(t, e, pedido, nil, "crepa", "Crepa Nutella", "1", "70", nil, nil)
	sembrarRenglonEntrante(t, e, pedido, nil, "matcha", "Matcha", "1", "50", nil, nil)
	aceptado, err := e.svc.Aceptar(ctx, pedido, e.usuario)
	if err != nil {
		t.Fatalf("aceptar: %v", err)
	}
	var renglon int64
	if err := e.owner.Pool.QueryRow(bg, `select id from order_lines where order_id = $1 order by id limit 1`, aceptado.ID).Scan(&renglon); err != nil {
		t.Fatal(err)
	}

	esperado := "Este pedido lo cobró Uber Eats"
	_, errQuitar := e.orders.RemovePieces(ctx, aceptado.ID, renglon, e.usuario, "Ya no lo quiere", nil)
	_, errAnular := e.orders.VoidUnpaidLine(ctx, aceptado.ID, renglon, e.usuario, "Ya no lo quiere")
	_, errPendiente := e.orders.CancelPending(ctx, aceptado.ID, e.usuario, "Ya no lo quiere")
	for camino, err := range map[string]error{"quitar": errQuitar, "anular": errAnular, "quitar lo pendiente": errPendiente} {
		if err == nil || !strings.Contains(err.Error(), esperado) {
			t.Errorf("%s un producto de un pedido de Uber respondió %v; quería un mensaje que diga que lo cobró Uber Eats", camino, err)
		}
		if err != nil && strings.Contains(err.Error(), "devolver un pago") {
			t.Errorf("%s manda a devolver un pago que quien opera nunca registró: %v", camino, err)
		}
	}
	var vivos int
	var total decimal.Decimal
	if err := e.owner.Pool.QueryRow(bg, `
		select (select count(*) from order_lines where order_id = o.id and cancelled_at is null), o.total
		  from orders o where o.id = $1`, aceptado.ID).Scan(&vivos, &total); err != nil {
		t.Fatal(err)
	}
	if vivos != 2 || !total.Equal(decimal.NewFromInt(120)) {
		t.Fatalf("el pedido quedó con %d productos y total %s; no se debía tocar", vivos, total)
	}
}

// Las tres lecturas nuevas de aceptar y de quitar productos (la plataforma que cobró el pedido, la
// copia de las opciones y el costo de los platillos) no ven lo de otra empresa, ni con la conexión
// reciclada, ni sin empresa.
func TestPlatformOrderSnapshotsAndCollectorAreIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	e := nuevoCiclo(t, "opciones-aisladas", fixedNow)
	otra := makeCompany(t, e.owner, "ciclo-opciones-aisladas-otra")
	ctx := e.tenant(t)
	bg := context.Background()
	var categoria, producto, grupo, opcion int64
	if err := e.owner.Pool.QueryRow(bg, `insert into categories (company_id, name) values ($1, 'Aislada') returning id`, e.empresa).Scan(&categoria); err != nil {
		t.Fatal(err)
	}
	if err := e.owner.Pool.QueryRow(bg, `insert into products (company_id, name, category_id, price, current_cost) values ($1, 'Aislado', $2, 10, 4) returning id`, e.empresa, categoria).Scan(&producto); err != nil {
		t.Fatal(err)
	}
	if err := e.owner.Pool.QueryRow(bg, `insert into modifier_groups (company_id, name) values ($1, 'Aislado') returning id`, e.empresa).Scan(&grupo); err != nil {
		t.Fatal(err)
	}
	if err := e.owner.Pool.QueryRow(bg, `insert into modifier_options (company_id, group_id, name, price_delta, current_cost) values ($1, $2, 'Aislada', 0, 1) returning id`, e.empresa, grupo).Scan(&opcion); err != nil {
		t.Fatal(err)
	}
	pedido := pendienteDirecto(t, e.owner, e.empresa, e.conexion, "AIS-1", fixedNow.Add(5*time.Minute))
	sembrarRenglonEntrante(t, e, pedido, nil, "p", "Aislado", "1", "120", &producto, nil)
	aceptado, err := e.svc.Aceptar(ctx, pedido, e.usuario)
	if err != nil {
		t.Fatalf("aceptar: %v", err)
	}
	q := e.app.QC(ctx)
	if p, err := q.PlatformThatCollectedOrder(ctx, aceptado.ID); err != nil || p.PlatformName != "Uber Eats" || p.DisplayID != "AIS-1" {
		t.Fatalf("la dueña ve que lo cobró %+v (%v); quería Uber Eats, AIS-1", p, err)
	}
	if o, err := q.ListOptionSnapshotsForPlatformLines(ctx, []int64{opcion}); err != nil || len(o) != 1 {
		t.Fatalf("la dueña ve %d opciones (%v); quería 1", len(o), err)
	}

	inTheThreeCases(t, e.empresa, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		q := st.QC(ctx)
		if p, err := q.PlatformThatCollectedOrder(ctx, aceptado.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("vio que el pedido de otra empresa lo cobró %+v (err %v)", p, err)
		}
		if o, err := q.ListOptionSnapshotsForPlatformLines(ctx, []int64{opcion}); err != nil || len(o) != 0 {
			t.Fatalf("vio %d opciones de otra empresa (err %v)", len(o), err)
		}
		if c, err := q.ListProductCostsForPlatformLines(ctx, []int64{producto}); err != nil || len(c) != 0 {
			t.Fatalf("vio el costo de %d productos de otra empresa (err %v)", len(c), err)
		}
	})
}
