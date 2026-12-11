//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// EL PRECIO DE PLATAFORMA POR TIENDA (spec 107), bajo el rol de la aplicación.
//
// El caso que lo motivó: un local con dos tiendas de Uber Eats (dos marcas) y la copia de precios
// detenida porque «una pisaría a la otra». Aquí cada tienda tiene lo suyo, y la captura manual de un
// pedido de plataforma cobra el de la tienda sin preguntarle a nadie.

type storePricesFixture struct {
	owner *store.Store
	appSt *store.Store
	ctx   context.Context
	svc   *app.MenusDePlataformaService
	plat  int16
	user  int64
}

func newStorePricesFixture(t *testing.T, lector *lectorFalso) *storePricesFixture {
	t.Helper()
	owner := newTestStore(t)
	f := &storePricesFixture{owner: owner}
	f.svc, f.ctx, f.appSt = servicioDePrueba(t, defaultCompanyID, lector)
	f.plat = plataformaUber(t, owner, defaultCompanyID)
	f.user = makeUser(t, owner, "admin_tiendas", "admin")
	return f
}

// tienda da de alta una tienda de Uber de la empresa por defecto, en su matriz.
func (f *storePricesFixture) tienda(t *testing.T, ext string) int64 {
	t.Helper()
	id, err := f.svc.CrearConexion(f.ctx, app.AltaDeConexion{PlatformID: f.plat, ExternalStoreID: ext, Label: "Tienda " + ext})
	if err != nil {
		t.Fatalf("crear tienda %s: %v", ext, err)
	}
	return id
}

func (f *storePricesFixture) precioDeTienda(t *testing.T, conn, product int64, price string) {
	t.Helper()
	if _, err := f.owner.Pool.Exec(context.Background(), `
		insert into platform_store_product_prices (company_id, connection_id, product_id, price, synced_at)
		values ($1, $2, $3, $4::numeric, now())`, defaultCompanyID, conn, product, price); err != nil {
		t.Fatal(err)
	}
}

func (f *storePricesFixture) deltaDeTienda(t *testing.T, conn, option int64, delta string) {
	t.Helper()
	if _, err := f.owner.Pool.Exec(context.Background(), `
		insert into platform_store_option_prices (company_id, connection_id, modifier_option_id, price_delta, synced_at)
		values ($1, $2, $3, $4::numeric, now())`, defaultCompanyID, conn, option, delta); err != nil {
		t.Fatal(err)
	}
}

func (f *storePricesFixture) menu(t *testing.T) *app.MenuDoc {
	t.Helper()
	doc, err := app.NewMenuService(f.appSt, clock).Build(f.ctx)
	if err != nil {
		t.Fatalf("armar el menú: %v", err)
	}
	return doc
}

func precioEnMenu(doc *app.MenuDoc, plat int16, product int64) string {
	p, ok := doc.PlatformPrices[plat][product]
	if !ok {
		return ""
	}
	return p.StringFixed(2)
}

func leerTienda(t *testing.T, f *storePricesFixture, lector *lectorFalso, conn int64, items []domain.ItemDePlataforma) {
	t.Helper()
	lector.mu.Lock()
	lector.items = items
	lector.mu.Unlock()
	if _, _, err := f.svc.DispararLecturaPor(f.ctx, defaultCompanyID, conn, f.user); err != nil {
		t.Fatal(err)
	}
	esperarLectura(t, f.svc, f.ctx, conn, lector)
}

func esperarPrecioDeTienda(t *testing.T, st *store.Store, conn, product int64, want string) {
	t.Helper()
	for range 100 {
		var got string
		err := st.Pool.QueryRow(context.Background(),
			`select price::text from platform_store_product_prices where connection_id = $1 and product_id = $2`, conn, product).Scan(&got)
		if err == nil && got == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("el precio de la tienda %d no llegó a %s", conn, want)
}

func TestEachStoreOfTheSamePlatformCopiesItsOwnPrices(t *testing.T) {
	t.Parallel()
	lector := &lectorFalso{items: menuFalso()}
	f := newStorePricesFixture(t, lector)
	alitas := makeProduct(t, f.owner, "Alitas BBQ", decimal.RequireFromString("100"), false)
	crepa := makeProduct(t, f.owner, "Crepa de Nutella", decimal.RequireFromString("80"), false)
	a := f.tienda(t, "marca-alitas")
	b := f.tienda(t, "marca-crepas")
	// Emparejar exige una lectura buena de la tienda.
	ambos := []domain.ItemDePlataforma{
		{ID: "Alitas_BBQ", Clase: domain.ItemPlatillo, Nombre: "Alitas BBQ", Centavos: 13000, Activo: true},
		{ID: "Crepa_Nutella", Clase: domain.ItemPlatillo, Nombre: "Crepa", Centavos: 10000, Activo: true},
	}
	leerTienda(t, f, lector, a, ambos)
	leerTienda(t, f, lector, b, ambos)
	yes := true
	for _, l := range []struct {
		conn int64
		ext  string
		prod int64
	}{{a, "Alitas_BBQ", alitas}, {b, "Crepa_Nutella", crepa}} {
		if err := f.svc.GuardarPareja(f.ctx, app.AltaDePareja{
			ConexionID: l.conn, ExternalID: l.ext, Clase: domain.ItemPlatillo, LocalID: l.prod,
			ClaseLocal: domain.LocalProducto, UsuarioID: f.user, PrecioDeCaptura: &yes,
		}); err != nil {
			t.Fatalf("emparejar %s: %v", l.ext, err)
		}
	}

	leerTienda(t, f, lector, a, []domain.ItemDePlataforma{{ID: "Alitas_BBQ", Clase: domain.ItemPlatillo, Nombre: "Alitas BBQ", Centavos: 13500, Activo: true}})
	esperarPrecioDeTienda(t, f.owner, a, alitas, "135.00")
	leerTienda(t, f, lector, b, []domain.ItemDePlataforma{{ID: "Crepa_Nutella", Clase: domain.ItemPlatillo, Nombre: "Crepa", Centavos: 11000, Activo: true}})
	esperarPrecioDeTienda(t, f.owner, b, crepa, "110.00")

	// Leer la segunda no tocó la primera.
	esperarPrecioDeTienda(t, f.owner, a, alitas, "135.00")
	doc := f.menu(t)
	if got := precioEnMenu(doc, f.plat, alitas); got != "135.00" {
		t.Fatalf("el menú del POS cobra las alitas a %q; la tienda de alitas las publica a 135.00", got)
	}
	if got := precioEnMenu(doc, f.plat, crepa); got != "110.00" {
		t.Fatalf("el menú del POS cobra la crepa a %q; la tienda de crepas la publica a 110.00", got)
	}
	if _, ok := doc.PlatformSynced[f.plat][alitas]; !ok {
		t.Fatalf("el precio de una tienda lo pone la plataforma y el POS debe mostrarlo bloqueado")
	}

	// Cada tienda se compara contra SU precio: con lo copiado, ninguna tiene diferencia de precio.
	for _, conn := range []int64{a, b} {
		cmp, err := f.svc.Diferencias(f.ctx, conn, map[domain.ClaseDeDiferencia]bool{domain.DifPrecio: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Diferencias) != 0 {
			t.Fatalf("la tienda %d se comparó contra un precio que no es el suyo: %+v", conn, cmp.Diferencias)
		}
	}

	// La bitácora dice de qué tienda vino el precio.
	var tiendas int
	if err := f.owner.Pool.QueryRow(context.Background(), `
		select count(distinct after->>'connectionId') from audit_events
		 where action = 'price.synced' and entity_id = any($1)`, []int64{alitas, crepa}).Scan(&tiendas); err != nil || tiendas != 2 {
		t.Fatalf("la bitácora de cada precio copiado nombra su tienda: %d tiendas distintas (%v)", tiendas, err)
	}
}

func TestTheStorePriceRuleForManualCapture(t *testing.T) {
	t.Parallel()
	f := newStorePricesFixture(t, &lectorFalso{items: menuFalso()})
	ctx := context.Background()
	prod := makeProduct(t, f.owner, "Taro regla", decimal.RequireFromString("50"), false)
	primera := f.tienda(t, "regla-1")
	segunda := f.tienda(t, "regla-2")

	// Sin precio de tienda ni manual: el margen de la plataforma (no hay fila en el menú).
	if got := precioEnMenu(f.menu(t), f.plat, prod); got != "" {
		t.Fatalf("sin precio guardado el menú no trae excepción y el POS aplica el margen; trajo %q", got)
	}

	// Manual por plataforma: rige mientras ninguna tienda tenga precio.
	prices := app.NewPlatformPricesService(f.appSt)
	if err := prices.SetProductPrice(f.ctx, prod, f.plat, decimal.RequireFromString("70"), f.user); err != nil {
		t.Fatalf("capturar a mano sin tienda con precio: %v", err)
	}
	if got := precioEnMenu(f.menu(t), f.plat, prod); got != "70.00" {
		t.Fatalf("el precio a mano rige sin tienda con precio: %q", got)
	}

	// Las dos tiendas con precio: gana la dada de alta primero, siempre la misma.
	f.precioDeTienda(t, segunda, prod, "95.00")
	f.precioDeTienda(t, primera, prod, "90.00")
	if got := precioEnMenu(f.menu(t), f.plat, prod); got != "90.00" {
		t.Fatalf("con el mismo producto en dos tiendas, la dada de alta primero: %q", got)
	}

	// Ahora lo pone una tienda: a mano ya no se captura ni se borra.
	if err := prices.SetProductPrice(f.ctx, prod, f.plat, decimal.RequireFromString("60"), f.user); !errors.Is(err, domain.ErrPlatformPriceManaged) {
		t.Fatalf("con precio de tienda, la captura a mano se rechaza: %v", err)
	}
	if _, err := prices.DeleteProductPrice(f.ctx, prod, f.plat); !errors.Is(err, domain.ErrPlatformPriceManaged) {
		t.Fatalf("ni se borra: %v", err)
	}

	// Inactiva la primera: rige la segunda.
	if _, err := f.owner.Pool.Exec(ctx, `update platform_connections set is_active = false where id = $1`, primera); err != nil {
		t.Fatal(err)
	}
	if got := precioEnMenu(f.menu(t), f.plat, prod); got != "95.00" {
		t.Fatalf("una tienda inactiva no cuenta: %q", got)
	}

	// Una tienda de otra sucursal no cuenta.
	var otraSucursal int64
	if err := f.owner.Pool.QueryRow(ctx, `
		insert into branches (company_id, code, name, is_headquarters, is_active) values ($1, 'SUR107', 'Sucursal Sur', false, false) returning id`,
		defaultCompanyID).Scan(&otraSucursal); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Pool.Exec(ctx, `update platform_connections set branch_id = $1 where id = $2`, otraSucursal, segunda); err != nil {
		t.Fatal(err)
	}
	if got := precioEnMenu(f.menu(t), f.plat, prod); got != "70.00" {
		t.Fatalf("sin tienda de la sucursal con precio, vuelve el capturado a mano: %q", got)
	}
}

func TestTheMenuAndTheChargeAgreeOnStorePrices(t *testing.T) {
	t.Parallel()
	f := newStorePricesFixture(t, &lectorFalso{items: menuFalso()})
	prod := makeProduct(t, f.owner, "Matcha cobro", decimal.RequireFromString("60"), false)
	sinPrecio := makeProduct(t, f.owner, "Horchata cobro", decimal.RequireFromString("40"), false)
	opt := optionID(t, f.owner, defaultCompanyID, prod)
	conn := f.tienda(t, "cobro-1")
	f.precioDeTienda(t, conn, prod, "88.00")
	f.deltaDeTienda(t, conn, opt, "12.00")

	doc := f.menu(t)
	if got := precioEnMenu(doc, f.plat, prod); got != "88.00" {
		t.Fatalf("menú: %q", got)
	}
	if d := doc.PlatformModPrices[f.plat][opt]; d.StringFixed(2) != "12.00" {
		t.Fatalf("menú, delta de la opción: %s", d.StringFixed(2))
	}

	cajero := makeUser(t, f.owner, "cajero_cobro_tienda", "cajero")
	abrirCajaPrincipal(t, f.owner, cajero)
	orders := app.NewOrdersService(f.appSt, clock)
	ord, err := orders.Create(f.ctx, app.CreateOrderCmd{
		ClientUUID: uuid.New(), ServiceType: "domicilio", DeliveryPlatformID: &f.plat, OpenedBy: cajero,
		Lines: []domain.OrderLineInput{
			{ProductID: prod, Qty: decimal.RequireFromString("1"), Modifiers: []domain.OrderModInput{{OptionID: opt, Qty: 1}}},
			{ProductID: sinPrecio, Qty: decimal.RequireFromString("1")},
		},
	})
	if err != nil {
		t.Fatalf("capturar el pedido de plataforma: %v", err)
	}
	if !ord.Lines[0].UnitPrice.Equal(decimal.RequireFromString("88")) {
		t.Fatalf("el servidor cobró %s y la pantalla mostró 88.00", ord.Lines[0].UnitPrice)
	}
	if !ord.Lines[0].Modifiers[0].PriceDelta.Equal(decimal.RequireFromString("12")) {
		t.Fatalf("el servidor cobró la opción a %s y la pantalla a 12.00", ord.Lines[0].Modifiers[0].PriceDelta)
	}
	// Sin precio de tienda ni manual: margen, igual que lo calcula la pantalla con `markupPct`.
	var markup decimal.Decimal
	for _, p := range doc.Platforms {
		if p.ID == f.plat {
			markup = p.MarkupPct
		}
	}
	want := domain.PlatformPrice(decimal.RequireFromString("40"), markup, nil)
	if !ord.Lines[1].UnitPrice.Equal(want) {
		t.Fatalf("sin precio guardado el servidor cobró %s y el margen da %s", ord.Lines[1].UnitPrice, want)
	}
}

// Una fila que la sincronía anterior dejó con `source = 'platform'` y sin tienda que la respalde: la
// captura a mano encima tiene que valer (RA1). Antes el upsert no tocaba `source` y la regla nueva
// la seguía ignorando.
func TestAManualCaptureOverAnOldSyncedRowCounts(t *testing.T) {
	t.Parallel()
	f := newStorePricesFixture(t, &lectorFalso{items: menuFalso()})
	prod := makeProduct(t, f.owner, "Fila vieja", decimal.RequireFromString("50"), false)
	if _, err := f.owner.Pool.Exec(context.Background(), `
		insert into product_platform_prices (company_id, product_id, platform_id, price, updated_by, source, synced_at)
		values ($1, $2, $3, 99, $4, 'platform', now())`, defaultCompanyID, prod, f.plat, f.user); err != nil {
		t.Fatal(err)
	}
	if got := precioEnMenu(f.menu(t), f.plat, prod); got != "" {
		t.Fatalf("una fila vieja de la plataforma sin tienda ya no cuenta: %q", got)
	}
	if err := app.NewPlatformPricesService(f.appSt).SetProductPrice(f.ctx, prod, f.plat, decimal.RequireFromString("77"), f.user); err != nil {
		t.Fatal(err)
	}
	if got := precioEnMenu(f.menu(t), f.plat, prod); got != "77.00" {
		t.Fatalf("lo capturado a mano encima de una fila vieja debe regir: %q", got)
	}
}

// Los pedidos que entran por la API cobran lo que manda la plataforma (FR-007): un precio de tienda
// absurdo guardado para todos los productos no mueve un centavo del pedido aceptado.
func TestAnAPIOrderIgnoresTheStorePrice(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	const llave = "llave-para-precio-de-tienda-ok"
	empresa := makeCompany(t, st, "empresa-api-tienda")
	usuario := makeUserIn(t, st, empresa, "cajera-api-tienda", "cajero")
	tiendaConLlave(t, st, empresa, "tienda-api-precio", llave)
	if _, err := st.Pool.Exec(ctx, `
		insert into platform_store_product_prices (company_id, connection_id, product_id, price, synced_at)
		select p.company_id, c.id, p.id, 1.00, now() from products p
		  join platform_connections c on c.company_id = p.company_id and c.external_store_id = 'tienda-api-precio'
		 where p.company_id = $1`, empresa); err != nil {
		t.Fatal(err)
	}
	svc := servicioDePedidos(st)
	cuerpo := avisoDePedido("evt-api-tienda", "tienda-api-precio")
	if _, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("recibir: %v", err)
	}
	ctxT, soltar, err := st.AcquireTenant(ctx, empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar()
	pendientes, err := svc.Pendientes(ctxT)
	if err != nil || len(pendientes) != 1 {
		t.Fatalf("pendientes = %d, err = %v", len(pendientes), err)
	}
	vista, err := svc.Aceptar(ctxT, pendientes[0].ID, usuario)
	if err != nil {
		t.Fatalf("aceptar: %v", err)
	}
	var total string
	if err := st.Pool.QueryRow(ctx, `select total::text from orders where id = $1`, vista.ID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != "342.00" {
		t.Fatalf("el pedido de la API se cobró %s; la plataforma cobró 342.00 y el precio guardado no debe tocarlo", total)
	}
}

func TestDeletingAStoreTakesItsPricesAndNothingElse(t *testing.T) {
	t.Parallel()
	f := newStorePricesFixture(t, &lectorFalso{items: menuFalso()})
	prod := makeProduct(t, f.owner, "Borrar tienda", decimal.RequireFromString("50"), false)
	conn := f.tienda(t, "borrar-1")
	f.precioDeTienda(t, conn, prod, "70.00")
	// Una tienda de Uber se desconecta antes de quitarla (spec 116).
	if _, err := f.owner.Pool.Exec(context.Background(), `update platform_connections set is_active = false where id = $1`, conn); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.BorrarConexion(f.ctx, conn); err != nil {
		t.Fatalf("quitar la tienda: %v", err)
	}
	var n int
	if err := f.owner.Pool.QueryRow(context.Background(), `select count(*) from platform_store_product_prices where connection_id = $1`, conn).Scan(&n); err != nil || n != 0 {
		t.Fatalf("quitar la tienda se lleva sus precios copiados: quedaron %d (%v)", n, err)
	}
}

func TestStorePricesEndpointViewAndIsolation(t *testing.T) {
	t.Parallel()
	f := newStorePricesFixture(t, &lectorFalso{items: menuFalso()})
	prod := makeProduct(t, f.owner, "Precio visible", decimal.RequireFromString("50"), false)
	conn := f.tienda(t, "vista-1")
	vacia := f.tienda(t, "vista-2")
	f.precioDeTienda(t, conn, prod, "70.00")

	// La lista de tiendas dice de qué sucursal es cada una (Resumen y Conexión la muestran).
	cons, err := f.svc.ListarConexiones(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cons {
		if c.ID == conn && c.BranchName == "" {
			t.Fatalf("la tienda %d sale sin el nombre de su sucursal", c.ID)
		}
	}

	v, err := f.svc.StorePrices(f.ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Products) != 1 || v.Products[0].Price.StringFixed(2) != "70.00" || v.Products[0].BasePrice.StringFixed(2) != "50.00" {
		t.Fatalf("precios de la tienda: %+v", v.Products)
	}
	// Una tienda sin precios responde arreglos, nunca null (AGENTS.md: el slice nil).
	empty, err := f.svc.StorePrices(f.ctx, vacia)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(empty)
	if string(raw) != `{"products":[],"options":[]}` {
		t.Fatalf("una tienda sin precios responde arreglos vacíos: %s", raw)
	}

	otra := makeCompany(t, f.owner, "otra-tiendas")
	inTheThreeCases(t, defaultCompanyID, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		svc := app.NewMenusDePlataformaService(st, fixedClients{}, nil)
		if v, err := svc.StorePrices(ctx, conn); err == nil && len(v.Products) > 0 {
			t.Fatalf("otra sesión vio los precios de la tienda ajena")
		}
		var n, m int
		if err := st.Pool.QueryRow(ctx, `select count(*) from platform_store_product_prices`).Scan(&n); err != nil {
			t.Fatalf("contar precios de tienda: %v", err)
		}
		if err := st.Pool.QueryRow(ctx, `select count(*) from platform_store_option_prices`).Scan(&m); err != nil {
			t.Fatalf("contar sobreprecios de tienda: %v", err)
		}
		if n > 0 || m > 0 {
			t.Fatalf("otra sesión vio %d precios de producto y %d de opción de tiendas ajenas", n, m)
		}
		doc, err := app.NewMenuService(st, clock).Build(ctx)
		if err == nil && precioEnMenu(doc, f.plat, prod) != "" {
			t.Fatalf("el menú de otra sesión trae el precio de la tienda ajena")
		}
	})
}

// Deshacer la pareja que daba el precio deja de cobrar ese precio (revisión de código): antes la
// fila copiada se quedaba para siempre, seguía ganando con «lo pone la plataforma» y bloqueaba la
// captura a mano de un producto que la tienda ya no vende.
func TestUnpairingDropsTheStorePrice(t *testing.T) {
	t.Parallel()
	lector := &lectorFalso{items: menuFalso()}
	f := newStorePricesFixture(t, lector)
	prod := makeProduct(t, f.owner, "Desemparejar", decimal.RequireFromString("50"), false)
	conn := f.tienda(t, "desemparejar-1")
	leerTienda(t, f, lector, conn, []domain.ItemDePlataforma{{ID: "Desemp", Clase: domain.ItemPlatillo, Nombre: "D", Centavos: 9000, Activo: true}})
	yes := true
	if err := f.svc.GuardarPareja(f.ctx, app.AltaDePareja{ConexionID: conn, ExternalID: "Desemp", Clase: domain.ItemPlatillo,
		LocalID: prod, ClaseLocal: domain.LocalProducto, UsuarioID: f.user, PrecioDeCaptura: &yes}); err != nil {
		t.Fatal(err)
	}
	f.precioDeTienda(t, conn, prod, "90.00")
	if err := f.svc.BorrarPareja(f.ctx, conn, "Desemp"); err != nil {
		t.Fatal(err)
	}
	if got := precioEnMenu(f.menu(t), f.plat, prod); got != "" {
		t.Fatalf("sin pareja de captura, la tienda ya no pone el precio; el menú sigue con %q", got)
	}
	if err := app.NewPlatformPricesService(f.appSt).SetProductPrice(f.ctx, prod, f.plat, decimal.RequireFromString("60"), f.user); err != nil {
		t.Fatalf("sin pareja, el precio vuelve a capturarse a mano: %v", err)
	}
}
