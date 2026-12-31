//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"uuid"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// sent devuelve lo que Uber recibió desde la última vez, y lo limpia.
func (f *fakeMenuUber) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := strings.Join(f.items, ",")
	f.items = nil
	return s
}

func (k *menuKit) ingredient(t *testing.T, name string) int64 {
	t.Helper()
	var id int64
	if err := k.st.Pool.QueryRow(context.Background(), `insert into ingredients (company_id, name, base_unit_id)
		select $1, $2, id from units where code = 'pieza' returning id`, k.e.company, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// uses pone al insumo en la receta de un producto o de un extra.
func (k *menuKit) uses(t *testing.T, table string, id, ingredient int64) {
	t.Helper()
	k.exec(t, `with r as (insert into recipes (company_id) values ($1) returning id),
		i as (insert into recipe_items (company_id, recipe_id, ingredient_id, quantity, unit_id)
			select $1, r.id, $2, 1, u.id from r, units u where u.code = 'pieza')
		update `+table+` set recipe_id = (select id from r) where id = $3`, k.e.company, ingredient, id)
}

func (k *menuKit) stockOut(t *testing.T) *app.StockOutService {
	t.Helper()
	return app.NewStockOutService(k.app, nil)
}

// «SE ACABÓ» SE DECIDE UNA VEZ: reportar el insumo agota en Uber todo lo que lo lleva, y deshacerlo lo
// reactiva, sin subir el menú ni una vez.
func TestReportingAnIngredientOutSuspendsItsDishes(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "agotado-insumo")
	k.manage(t, "pos")
	nutella := k.ingredient(t, "Avellana")
	crepa := storePriceProduct(t, k.st, k.e.company, "Crepa")
	k.uses(t, "products", crepa, nutella)
	// Un producto con dos platillos: los dos se agotan.
	storePriceLink(t, k.st, k.e.company, k.conn, "dulce", crepa)
	k.exec(t, `insert into platform_item_links (company_id, connection_id, external_id, kind, product_id, local_kind, confirmed_at)
		values ($1, $2, 'salada', 'platillo', $3, 'producto', now())`, k.e.company, k.conn, crepa)
	// La otra tienda la maneja Uber Eats: no se toca.
	storePriceLink(t, k.st, k.e.company, k.e.stores[1], "dulce", crepa)

	k.pass(t)
	if s := k.uber.sent(); s != "" {
		t.Fatalf("sin reportes Uber recibió %q", s)
	}
	// Lo que abre el sistema por existencia en cero no es un «se acabó» de una persona.
	k.exec(t, `insert into notifications (company_id, branch_id, warehouse_id, kind, item_type, ingredient_id, item_name)
		select $1, w.branch_id, w.id, 'stock_out', 'ingrediente', $2, 'Avellana' from warehouses w where w.company_id = $1 and w.is_sales`, k.e.company, nutella)
	k.pass(t)
	if s := k.uber.sent(); s != "" {
		t.Fatalf("un aviso del sistema agotó %q", s)
	}
	k.exec(t, `delete from notifications where company_id = $1`, k.e.company)

	so := k.stockOut(t)
	rep, _, err := so.ReportOut(k.ctx, app.ReportOutCmd{ItemType: "ingrediente", ID: nutella, ClientKey: uuid.New(), Actor: k.e.user})
	if err != nil {
		t.Fatal(err)
	}
	k.pass(t)
	if s := k.uber.sent(); s != "agotar:dulce,agotar:salada" && s != "agotar:salada,agotar:dulce" {
		t.Fatalf("Uber recibió %q", s)
	}
	k.pass(t)
	if s := k.uber.sent(); s != "" {
		t.Fatalf("lo ya agotado se volvió a mandar: %q", s)
	}
	v, err := k.svc.Published(k.ctx, k.conn)
	if err != nil || v.OutByPOS != 2 || v.Items[0].Out == nil || *v.Items[0].Out != "pos" {
		t.Fatalf("la pantalla no lo dice: %+v, %v", v, err)
	}
	if err := so.UndoOut(k.ctx, rep.ID, k.e.user, false); err != nil {
		t.Fatal(err)
	}
	k.pass(t)
	for _, id := range []string{"dulce", "salada"} {
		if it, _ := k.uber.published(t, k.ext, id); !it.Available {
			t.Errorf("%s sigue agotado tras deshacer", id)
		}
	}
	if k.uber.puts != 0 {
		t.Fatal("agotar resubió el menú")
	}
}

// Un extra también lleva insumos, y lo que alguien agotó en Uber no es nuestro: ni se agota ni se reactiva.
func TestWhatUberSuspendedIsLeftAlone(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "agotado-ajeno")
	k.manage(t, "pos")
	nuts := k.ingredient(t, "Nuez")
	opt := storePriceOption(t, k.st, k.e.company, "Nuez")
	k.uses(t, "modifier_options", opt, nuts)
	crepa := storePriceProduct(t, k.st, k.e.company, "Crepa")
	k.uses(t, "products", crepa, nuts)
	storePriceLink(t, k.st, k.e.company, k.conn, "dulce", crepa)
	k.exec(t, `insert into platform_item_links (company_id, connection_id, external_id, kind, modifier_option_id, local_kind, confirmed_at)
		values ($1, $2, 'nuez', 'opcion', $3, 'opcion_de_modificador', now())`, k.e.company, k.conn, opt)
	k.uber.menus[k.ext] = []byte(strings.Replace(publishedMenuJSON, `"image_url":`,
		`"suspension_info":{"suspension":{"suspend_until":32503680000,"reason":"from the tablet"}},"image_url":`, 1))

	so := k.stockOut(t)
	rep, _, err := so.ReportOut(k.ctx, app.ReportOutCmd{ItemType: "ingrediente", ID: nuts, ClientKey: uuid.New(), Actor: k.e.user})
	if err != nil {
		t.Fatal(err)
	}
	k.pass(t)
	if s := k.uber.sent(); s != "agotar:nuez" {
		t.Fatalf("Uber recibió %q; la crepa ya estaba agotada allá", s)
	}
	if err := so.UndoOut(k.ctx, rep.ID, k.e.user, false); err != nil {
		t.Fatal(err)
	}
	k.pass(t)
	if s := k.uber.sent(); s != "reactivar:nuez" {
		t.Fatalf("al deshacer Uber recibió %q", s)
	}
	if it, _ := k.uber.published(t, k.ext, "dulce"); it.Available {
		t.Fatal("el POS reactivó lo que se agotó en Uber")
	}
}

// El producto que no se vende sin existencia se agota solo al llegar a cero, y vuelve al reponer; con dos
// sucursales cuenta la de la tienda.
func TestStrictStockFollowsTheStoreBranch(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "agotado-existencia")
	k.manage(t, "pos")
	soda := storePriceProduct(t, k.st, k.e.company, "Refresco")
	k.exec(t, `update products set track_stock = true, allow_oversell = false where id = $1`, soda)
	storePriceLink(t, k.st, k.e.company, k.conn, "dulce", soda)
	second, _ := addBranch(t, k.st, k.e.company, "NORTE")
	stock := func(branch int64, q string) {
		k.exec(t, `insert into stock_movements (company_id, branch_id, warehouse_id, item_type, product_id, movement_type, quantity)
			select $1, $2, id, 'producto', $3, 'ajuste', $4::numeric from warehouses where branch_id = $2 and is_sales`, k.e.company, branch, soda, q)
	}
	hq := headquartersOf(t, k.st, k.e.company)
	stock(second, "10")
	stock(hq, "1")
	k.pass(t)
	if s := k.uber.sent(); s != "" {
		t.Fatalf("con existencia Uber recibió %q", s)
	}
	stock(hq, "-1")
	k.pass(t)
	if s := k.uber.sent(); s != "agotar:dulce" {
		t.Fatalf("en cero Uber recibió %q (la otra sucursal tiene 10)", s)
	}
	stock(hq, "3")
	k.pass(t)
	if s := k.uber.sent(); s != "reactivar:dulce" {
		t.Fatalf("al reponer Uber recibió %q", s)
	}
}

// Un agotado que no llega se reintenta cada vez más espaciado y nos avisa una sola vez.
func TestAvailabilityRetriesAndAlertsOnce(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "agotado-reintento")
	k.manage(t, "pos")
	var alerts []domain.ServerAlert
	k.avail.WithAlerts(func(a domain.ServerAlert) { alerts = append(alerts, a) })
	k.reader.DispararLecturaPor(k.ctx, k.e.company, k.conn, k.e.user) //nolint:errcheck // se espera abajo
	k.waitRead(t)
	ref := []app.PublishedDishRef{{ConnectionID: k.conn, ExternalID: "dulce"}}
	if _, err := k.avail.SetDishes(k.ctx, ref, true, k.e.user); err != nil {
		t.Fatal(err)
	}
	k.clock.add(time.Second)
	k.uber.itemErr = domain.ErrPlatformDidNotConfirm
	k.pass(t)
	k.pass(t)
	if s := k.uber.sent(); s != "agotar:dulce" {
		t.Fatalf("sin esperar se mandó %q", s)
	}
	for range 10 {
		k.clock.add(20 * time.Minute)
		k.pass(t)
	}
	if n := strings.Count(k.uber.sent(), "agotar:dulce"); n != 10 {
		t.Fatalf("%d reintentos en 10 vueltas", n)
	}
	if len(alerts) != 1 || !strings.Contains(alerts[0].Message, "Uber Eats") {
		t.Fatalf("avisos = %+v", alerts)
	}
	k.uber.itemErr = nil
	k.clock.add(20 * time.Minute)
	k.pass(t)
	if it, _ := k.uber.published(t, k.ext, "dulce"); it.Available {
		t.Fatal("al volver Uber no se agotó")
	}
	// Reactivar algo que ya no existe allá es haber terminado, no un reintento eterno.
	if _, err := k.avail.SetDishes(k.ctx, ref, false, k.e.user); err != nil {
		t.Fatal(err)
	}
	k.uber.itemErr = domain.ErrPlatformItemUnknown
	k.clock.add(time.Second)
	k.pass(t)
	k.pass(t)
	if n := k.count(t, `select count(*) from platform_item_availability where connection_id = $1`, k.conn); n != 0 {
		t.Fatalf("quedaron %d por reactivar", n)
	}
}

// LA TIENDA REGRESA A UBER MIENTRAS EL BARRIDO LEE EL MENÚ: ya no se agota nada. Antes el platillo quedaba
// suspendido un año en Uber, sin renglón que recordara reactivarlo.
func TestNothingIsSuspendedAfterTheStoreGoesBack(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "agotado-regreso")
	k.manage(t, "pos")
	k.reader.DispararLecturaPor(k.ctx, k.e.company, k.conn, k.e.user) //nolint:errcheck // se espera abajo
	k.waitRead(t)
	if _, err := k.avail.SetDishes(k.ctx, []app.PublishedDishRef{{ConnectionID: k.conn, ExternalID: "dulce"}}, true, k.e.user); err != nil {
		t.Fatal(err)
	}
	k.clock.add(time.Second)
	k.uber.afterFetch = func() { k.uber.afterFetch = nil; k.manage(t, "platform") }
	k.pass(t)
	if s := k.uber.sent(); s != "" {
		t.Fatalf("la tienda ya la maneja Uber Eats y se mandó %q", s)
	}
}

// SIN PERMISO DE UBER NO HAY CÓMO REACTIVAR: tras muchos intentos (y nuestro aviso), eso ya no impide
// desconectar la tienda; antes quedaba atrapada para siempre.
func TestAStoreUberNoLongerAnswersCanBeDisconnected(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "agotado-sin-salida")
	k.exec(t, `insert into platform_item_availability (company_id, connection_id, external_id, name, sent_out)
		values ($1, $2, 'dulce', 'Crepa dulce', true)`, k.e.company, k.conn)
	k.uber.itemErr = domain.ErrPlatformMenuRejected
	if err := k.reader.BorrarConexion(k.ctx, k.conn); !errors.Is(err, domain.ErrMenuStillManagedHere) {
		t.Fatalf("recién agotado: %v", err)
	}
	for range 10 {
		k.clock.add(20 * time.Minute)
		k.pass(t)
	}
	if err := k.reader.BorrarConexion(k.ctx, k.conn); err != nil {
		t.Fatalf("tras avisar: %v", err)
	}
}

// A MANO: solo platillos publicados de tiendas a cargo del POS en la sucursal de quien vende.
func TestDishesAreSuspendedByHand(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "agotado-mano")
	read := func(conn int64) {
		t.Helper()
		k.conn = conn
		if _, _, err := k.reader.DispararLecturaPor(k.ctx, k.e.company, conn, k.e.user); err != nil {
			t.Fatal(err)
		}
		k.waitRead(t)
	}
	a, b := k.e.stores[0], k.e.stores[1]
	read(b)
	read(a)
	refs := []app.PublishedDishRef{{ConnectionID: a, ExternalID: "dulce"}, {ConnectionID: b, ExternalID: "dulce"}}
	if _, err := k.avail.SetDishes(k.ctx, refs, true, k.e.user); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("con Uber Eats a cargo: %v", err)
	}
	k.manage(t, "pos")
	// Una de las dos tiendas no la maneja el POS: no se agota ninguna.
	if _, err := k.avail.SetDishes(k.ctx, refs, true, k.e.user); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("una tienda ajena al POS: %v", err)
	}
	if n := k.count(t, `select count(*) from platform_item_availability where company_id = $1`, k.e.company); n != 0 {
		t.Fatal("se agotó a medias")
	}
	if err := k.svc.SetManager(k.ctx, b, "pos", k.e.user); err != nil {
		t.Fatal(err)
	}
	got, err := k.avail.Dishes(k.ctx, "CREPA dul")
	if err != nil || len(got) != 1 || len(got[0].Refs) != 2 || got[0].Out {
		t.Fatalf("el mismo platillo en dos tiendas = %+v, %v", got, err)
	}
	if got, err := k.avail.Dishes(k.ctx, "nuez"); err != nil || len(got) != 0 {
		t.Fatalf("un extra salió como platillo: %+v, %v", got, err)
	}
	if _, err := k.avail.SetDishes(k.ctx, []app.PublishedDishRef{{ConnectionID: a, ExternalID: "nuez"}}, true, k.e.user); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("agotar un extra a mano: %v", err)
	}
	if _, err := k.avail.SetDishes(k.ctx, got[0].Refs, true, k.e.user); err != nil {
		t.Fatal(err)
	}
	if list, err := k.avail.Dishes(k.ctx, ""); err != nil || len(list) != 1 || !list[0].Out || len(list[0].Stores) != 2 {
		t.Fatalf("agotados a mano = %+v, %v", list, err)
	}
	k.clock.add(time.Second)
	k.pass(t)
	if s := k.uber.sent(); s != "agotar:dulce,agotar:dulce" {
		t.Fatalf("Uber recibió %q", s)
	}

	// Reactivar a mano no pasa por encima de un insumo que sigue sin haber.
	ing := k.ingredient(t, "Cajeta")
	crepa := storePriceProduct(t, k.st, k.e.company, "Crepa")
	k.uses(t, "products", crepa, ing)
	storePriceLink(t, k.st, k.e.company, a, "dulce", crepa)
	if _, _, err := k.stockOut(t).ReportOut(k.ctx, app.ReportOutCmd{ItemType: "ingrediente", ID: ing, ClientKey: uuid.New(), Actor: k.e.user}); err != nil {
		t.Fatal(err)
	}
	if still, err := k.avail.SetDishes(k.ctx, got[0].Refs, false, k.e.user); err != nil || !still {
		t.Fatalf("no avisó que sigue agotado: %v, %v", still, err)
	}
	k.clock.add(time.Second)
	k.pass(t)
	if s := k.uber.sent(); s != "reactivar:dulce" {
		t.Fatalf("al reactivar Uber recibió %q; una tienda sigue sin cajeta", s)
	}
	if it, _ := k.uber.published(t, k.ext, "dulce"); it.Available {
		t.Fatal("se reactivó un platillo sin insumo")
	}
}

// UN PLATILLO QUE UBER NO CONTESTA no gasta el intento de los demás.
func TestOneFailingDishDoesNotHoldTheOthers(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "agotado-atorado")
	k.manage(t, "pos")
	k.reader.DispararLecturaPor(k.ctx, k.e.company, k.conn, k.e.user) //nolint:errcheck // se espera abajo
	k.waitRead(t)
	refs := []app.PublishedDishRef{{ConnectionID: k.conn, ExternalID: "dulce"}, {ConnectionID: k.conn, ExternalID: "salada"}}
	if _, err := k.avail.SetDishes(k.ctx, refs, true, k.e.user); err != nil {
		t.Fatal(err)
	}
	k.uber.itemErrs = map[string]error{"dulce": domain.ErrPlatformDidNotConfirm}
	for range 2 {
		k.clock.add(time.Second)
		k.pass(t)
	}
	if it, _ := k.uber.published(t, k.ext, "salada"); it.Available {
		t.Fatalf("la salada nunca se agotó; Uber recibió %q", k.uber.sent())
	}
}
