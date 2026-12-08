//go:build integration

package integration

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

const (
	didiApp      = "5764607636157235207"
	didiSecret   = "secreto-de-la-app-didi-0123456789"
	didiOrderRef = "5764607801871631353"
)

// tiendaDiDi deja una empresa con DiDi conectado: credenciales (capturadas por `quien`), llave de
// firma = secreto, la tienda con su app_shop_id y los métodos de cobro de DiDi.
type didiStore struct {
	company, connection, actor int64
	platform                   int16
	shop                       string
}

func connectDiDi(t *testing.T, st *store.Store, company int64, secret string) didiStore {
	t.Helper()
	ctx := context.Background()
	td := didiStore{company: company, shop: domain.NewDiDiShopID()}
	td.platform = platformID(t, st, company, domain.DiDiPlatformName)
	td.actor = makeUserIn(t, st, company, "admin-didi-"+itoa(int(company)), "admin")
	if err := st.Pool.QueryRow(ctx, `
		insert into platform_connections (delivery_platform_id, external_store_id, label, company_id)
		values ($1, $2, 'DiDi Centro', $3) returning id`, td.platform, td.shop, company).Scan(&td.connection); err != nil {
		t.Fatalf("conexión de DiDi: %v", err)
	}
	key, err := signingKeyCipher.Encrypt(ctx, []byte(secret), domain.CredentialAAD(company, td.platform, domain.SecretSigningKey))
	if err != nil {
		t.Fatal(err)
	}
	cred, err := signingKeyCipher.Encrypt(ctx, []byte(secret), domain.CredentialAAD(company, td.platform, domain.SecretClientSecret))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `
		insert into platform_webhook_keys (delivery_platform_id, key_primary_encrypted, company_id) values ($1, $2, $3)`,
		td.platform, key, company); err != nil {
		t.Fatalf("llave de DiDi: %v", err)
	}
	if _, err := st.Pool.Exec(ctx, `
		insert into platform_credentials (delivery_platform_id, client_id, client_secret_encrypted, updated_by, company_id)
		values ($1, $2, $3, $4, $5)`, td.platform, didiApp, cred, td.actor, company); err != nil {
		t.Fatalf("credenciales de DiDi: %v", err)
	}
	if _, err := st.Pool.Exec(ctx, `
		insert into payment_methods (company_id, name, kind, delivery_platform_id, is_cash,
		                             affects_cash_drawer, is_active, sort_key, auto_declare)
		values ($1, 'Didi en línea', 'plataforma', $2, false, false, true, 400, false),
		       ($1, 'Didi efectivo', 'plataforma', $2, true, true, true, 410, false)
		on conflict (company_id, name) do nothing`, company, td.platform); err != nil {
		t.Fatalf("métodos de DiDi: %v", err)
	}
	return td
}

// didiNotice arma un aviso con la forma de DiDi. `pago` = pay_type, `efectivo` = shop_paid_money.
func didiNotice(kind, shop, orderRef string, payment int, cashPaid int64, promos string) []byte {
	data := `{"order_id":` + orderRef + `}`
	if kind == domain.DiDiOrderNew {
		data = `{"order_id":` + orderRef + `,"order_info":{"order_id":` + orderRef + `,"status":100,"fulfillment_mode":0,
		  "order_index":28,"pay_type":` + itoa(payment) + `,"delivery_type":1,"create_time":1765230000,
		  "price":{"order_price":31000,"items_discount":2000,"shop_paid_money":` + itoa(int(cashPaid)) + `},
		  "receive_address":{"first_name":"Ana"},
		  "order_items":[
		    {"app_item_id":"crepa-1","name":"Crepa de nutella","sku_price":9000,"total_price":11000,"amount":1,
		     "sub_item_list":[{"app_item_id":"plt","name":"Plátano","sku_price":2000,"total_price":2000,"amount":1}]},
		    {"app_item_id":"misterio","name":"Platillo sin pareja","sku_price":10000,"total_price":20000,"amount":2}],
		  "promotions":` + promos + `}}`
	}
	return []byte(`{"app_id":` + didiApp + `,"app_shop_id":"` + shop + `","type":"` + kind + `","timestamp":1765230001,"data":` + data + `}`)
}

func didiService(st *store.Store, d *decisorFalso) *app.PedidosDePlataformaService {
	svc := app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{domain.DiDiPlatformName: d}}, signingKeyCipher, "sandbox", clock)
	svc.WithOrderCanceller(app.NewOrdersService(st, nil).CancelarConDevolucion)
	svc.SetAutoAcceptSchedule([]time.Duration{0})
	return svc
}

func receiveDiDi(t *testing.T, svc *app.PedidosDePlataformaService, body []byte, secret string) (app.DiDiWebhookResult, error) {
	t.Helper()
	return svc.ReceiveDiDiWebhook(context.Background(), app.DiDiWebhook{
		Raw: body, Signature: domain.SignDiDiForTest(body, secret), ContentType: "application/json",
	})
}

// acceptNow corre la aceptación automática y espera a que termine (un solo intento).
func acceptNow(t *testing.T, svc *app.PedidosDePlataformaService, company, incoming int64) {
	t.Helper()
	svc.AutoAccept(company, incoming)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.WaitAutoAccepts(ctx); err != nil {
		t.Fatal(err)
	}
}

// EL CAMINO COMPLETO, BAJO EL ROL DE LA APLICACIÓN: un orderNew firmado entra, se confirma ante DiDi
// UNA vez y nace el pedido del POS con cada peso en su lugar.
func TestADiDiOrderIsAcceptedAndGoesToTheKitchen(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	company := makeCompany(t, owner, "didi-entra")
	td := connectDiDi(t, owner, company, didiSecret)
	// Una pareja: «crepa-1» es un product del catálogo; «misterio» no tiene pareja.
	product := productInCompany(t, owner, company)
	if _, err := owner.Pool.Exec(ctx, `
		insert into platform_item_links (connection_id, external_id, kind, local_kind, product_id, company_id)
		values ($1, 'crepa-1', 'platillo', 'producto', $2, $3)`, td.connection, product, company); err != nil {
		t.Fatalf("pareja: %v", err)
	}

	st := appRoleStore(t)
	d := &decisorFalso{}
	svc := didiService(st, d)
	promos := `[{"promo_type":2,"promo_discount":2000,"shop_subside_price":2000}]`
	got, err := receiveDiDi(t, svc, didiNotice(domain.DiDiOrderNew, td.shop, didiOrderRef, 2, 25000, promos), didiSecret)
	if err != nil {
		t.Fatalf("el aviso firmado no entró: %v", err)
	}
	if got.IncomingID == 0 || got.CompanyID != company || !got.Changed {
		t.Fatalf("recibido %+v", got)
	}
	acceptNow(t, svc, company, got.IncomingID)
	if d.decisiones.Load() != 1 {
		t.Fatalf("se confirmó ante DiDi %d veces; debe ser una", d.decisiones.Load())
	}

	var (
		orderID                            int64
		subtotal, disc, total, deliveryFee decimal.Decimal
		absorbs                            *string
		openedBy                           int64
	)
	if err := owner.Pool.QueryRow(ctx, `
		select id, subtotal, discount_total, total, delivery_fee, discount_absorbed_by, opened_by
		  from orders where platform_order_ref = $1 and company_id = $2`, didiOrderRef, company).
		Scan(&orderID, &subtotal, &disc, &total, &deliveryFee, &absorbs, &openedBy); err != nil {
		t.Fatalf("no nació el pedido del POS con el folio de DiDi: %v", err)
	}
	// 110 (crepa con plátano) + 2 × 100 = 310; promoción de 20 que paga la tienda.
	if !subtotal.Equal(decimal.NewFromInt(310)) || !disc.Equal(decimal.NewFromInt(20)) ||
		!total.Equal(decimal.NewFromInt(290)) || !deliveryFee.IsZero() {
		t.Fatalf("dinero del pedido: subtotal %s descuento %s total %s envío %s", subtotal, disc, total, deliveryFee)
	}
	if absorbs == nil || *absorbs != "store" {
		t.Fatalf("la promoción la paga la tienda, quedó %v", absorbs)
	}
	if openedBy != td.actor {
		t.Fatalf("responde por el pedido %d; debía ser quien configuró DiDi (%d)", openedBy, td.actor)
	}

	// CADA PESO EN UN SOLO MÉTODO: 250 en efectivo (lo paga el repartidor) + 40 en línea = 290.
	rows, err := owner.Pool.Query(ctx, `
		select m.name, p.amount from order_payments p join payment_methods m on m.id = p.payment_method_id
		 where p.order_id = $1 order by m.name`, orderID)
	if err != nil {
		t.Fatal(err)
	}
	payments := map[string]string{}
	sumTotal := decimal.Zero
	for rows.Next() {
		var n string
		var a decimal.Decimal
		if err := rows.Scan(&n, &a); err != nil {
			t.Fatal(err)
		}
		payments[n] = a.StringFixed(2)
		sumTotal = sumTotal.Add(a)
	}
	rows.Close()
	if payments["Didi efectivo"] != "250.00" || payments["Didi en línea"] != "40.00" || !sumTotal.Equal(total) {
		t.Fatalf("pagos %v (suma %s, total %s): el efectivo y el en línea deben sumar el total una sola vez", payments, sumTotal, total)
	}

	// La crepa va a su producto; lo que no tiene pareja, al genérico, con el nombre de DiDi.
	var withProduct, toGeneric int
	if err := owner.Pool.QueryRow(ctx, `
		select count(*) filter (where l.product_id = $2),
		       count(*) filter (where p.system_kind = 'platform_unpaired' and l.product_name = 'Platillo sin pareja')
		  from order_lines l join products p on p.id = l.product_id where l.order_id = $1`, orderID, product).
		Scan(&withProduct, &toGeneric); err != nil {
		t.Fatal(err)
	}
	if withProduct != 1 || toGeneric != 1 {
		t.Fatalf("renglones: %d con su producto, %d al genérico", withProduct, toGeneric)
	}

	// La bitácora dice que lo aceptó la configuración, en la misma transacción que el pedido.
	var auto bool
	if err := owner.Pool.QueryRow(ctx, `
		select coalesce((after->>'autoAccepted')::boolean, false) from audit_events
		 where action = 'order.created' and order_id = $1`, orderID).Scan(&auto); err != nil {
		t.Fatalf("sin bitácora del pedido: %v", err)
	}
	if !auto {
		t.Fatal("la bitácora no distingue que se aceptó solo")
	}
}

// EL MISMO AVISO CINCO VECES ES UN PEDIDO Y UNA CONFIRMACIÓN.
func TestTheSameDiDiNoticeFiveTimesIsOneOrder(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	company := makeCompany(t, owner, "didi-dedup")
	td := connectDiDi(t, owner, company, didiSecret)
	svc := didiService(appRoleStore(t), &decisorFalso{})
	body := didiNotice(domain.DiDiOrderNew, td.shop, didiOrderRef, 1, 0, `[]`)
	fresh := 0
	for i := range 5 {
		got, err := receiveDiDi(t, svc, body, didiSecret)
		if err != nil {
			t.Fatalf("entrega %d: %v", i+1, err)
		}
		if got.IncomingID > 0 {
			fresh++
		}
	}
	var n int
	if err := owner.Pool.QueryRow(context.Background(),
		`select count(*) from platform_incoming_orders where connection_id = $1`, td.connection).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 || fresh != 1 {
		t.Fatalf("cinco entregas dejaron %d pedidos y pidieron %d aceptaciones", n, fresh)
	}
}

// NADA DEL CUERPO DECIDE LA EMPRESA ANTES DE LA FIRMA, y el error es el mismo en los tres casos.
func TestAnUnauthenticatedDiDiNoticeWritesNothing(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	company := makeCompany(t, owner, "didi-firma")
	td := connectDiDi(t, owner, company, didiSecret)
	svc := didiService(appRoleStore(t), &decisorFalso{})
	valid := didiNotice(domain.DiDiOrderNew, td.shop, didiOrderRef, 1, 0, `[]`)

	cases := map[string]struct {
		cuerpo []byte
		firma  string
	}{
		"sin firma":          {valid, ""},
		"otro secreto":       {valid, domain.SignDiDiForTest(valid, "otro-secreto-cualquiera-largo")},
		"cuerpo re-escrito":  {append([]byte(" "), valid...), domain.SignDiDiForTest(valid, didiSecret)},
		"tienda desconocida": {didiNotice(domain.DiDiOrderNew, "egb-no-existe", didiOrderRef, 1, 0, `[]`), ""},
		"app_id de otra app": {bytes.Replace(valid, []byte(didiApp), []byte("1111111111111111111"), 1), ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			signature := c.firma
			if signature == "" && name != "sin firma" {
				signature = domain.SignDiDiForTest(c.cuerpo, didiSecret)
			}
			_, err := svc.ReceiveDiDiWebhook(context.Background(), app.DiDiWebhook{Raw: c.cuerpo, Signature: signature})
			if !errors.Is(err, domain.ErrFirmaInvalida) {
				t.Fatalf("se esperaba ErrFirmaInvalida, llegó %v", err)
			}
		})
	}
	var notices int
	if err := owner.Pool.QueryRow(context.Background(), `select count(*) from platform_webhook_events`).Scan(&notices); err != nil {
		t.Fatal(err)
	}
	if notices != 0 {
		t.Fatalf("se guardaron %d avisos sin autenticar", notices)
	}
}

// LO QUE FALLÓ SE REPROCESA EN EL REINTENTO. Antes el reintento chocaba con el único y se confirmaba
// como «ya procesado»: la plataforma reintentaba justo porque falló, y el pedido se perdía con un 200.
func TestAFailedNoticeIsReprocessedOnRetry(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	company := makeCompany(t, st, "reintento")
	const key = "llave-del-reintento-suficiente"
	connID := tiendaConLlave(t, st, company, "tienda-reintento", key)
	d := &decisorFalso{detalle: []byte(detalleDeUnPedido), falla: errors.New("caída")}
	svc := app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": d}}, signingKeyCipher, "sandbox", clock)
	body := avisoDePedido("evt-reintento", "tienda-reintento")
	in := app.AvisoEntrante{Crudo: body, Firma: domain.FirmarParaPrueba(body, key), Ambiente: "sandbox"}
	if _, err := svc.RecibirAviso(ctx, "Uber Eats", in); err == nil {
		t.Fatal("el primer intento debía fallar")
	}
	d.falla = nil
	if _, err := svc.RecibirAviso(ctx, "Uber Eats", in); err != nil {
		t.Fatalf("el reintento: %v", err)
	}
	var orders int
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_orders where connection_id = $1`, connID).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if orders != 1 {
		t.Fatalf("EL REINTENTO SE CONFIRMÓ SIN PROCESARSE: hay %d pedidos y la plataforma ya no lo vuelve a mandar", orders)
	}
	var outcome string
	if err := st.Pool.QueryRow(ctx, `select outcome from platform_webhook_events where event_id = 'evt-reintento'`).Scan(&outcome); err != nil {
		t.Fatal(err)
	}
	if outcome != "procesado" {
		t.Fatalf("desenlace %q", outcome)
	}
}

// DOS REINTENTOS A LA VEZ NO PROCESAN DOS VECES: el reclamo es atómico, y uno sin cerrar reciente
// es de otra petición que lo procesa ahora.
func TestClaimingANoticeIsAtomic(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	company := makeCompany(t, st, "reclamo")
	connID := tiendaConLlave(t, st, company, "tienda-reclamo", "llave-del-reclamo-suficiente")
	var id int64
	if err := st.Pool.QueryRow(ctx, `
		insert into platform_webhook_events (event_id, event_type, connection_id, outcome, processed_at, failure_kind, company_id)
		values ('evt-x', 'orderNew', $1, 'fallido', now(), 'tiempo_agotado', $2) returning id`, connID, company).Scan(&id); err != nil {
		t.Fatal(err)
	}
	q := st.Q
	if _, err := q.ReclaimWebhookEvent(ctx, id); err != nil {
		t.Fatalf("el primero debía reclamarlo: %v", err)
	}
	if _, err := q.ReclaimWebhookEvent(ctx, id); err == nil {
		t.Fatal("el segundo reclamó un aviso que otro está procesando: dos confirmaciones a la plataforma")
	}
}

// LA CANCELACIÓN EN SUS TRES MOMENTOS.
func TestDiDiCancelsTheOrder(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	company := makeCompany(t, owner, "didi-cancela")
	td := connectDiDi(t, owner, company, didiSecret)
	d := &decisorFalso{}
	svc := didiService(appRoleStore(t), d)

	t.Run("pendiente deja de pedir decisión", func(t *testing.T) {
		const orderRef = "5764607801871630001"
		if _, err := receiveDiDi(t, svc, didiNotice(domain.DiDiOrderNew, td.shop, orderRef, 1, 0, `[]`), didiSecret); err != nil {
			t.Fatal(err)
		}
		got, err := receiveDiDi(t, svc, didiNotice(domain.DiDiOrderCancel, td.shop, orderRef, 0, 0, ""), didiSecret)
		if err != nil || !got.Changed {
			t.Fatalf("cancelación: %+v %v", got, err)
		}
		var state string
		_ = owner.Pool.QueryRow(ctx, `select state from platform_incoming_orders where external_order_id = $1`, orderRef).Scan(&state)
		if state != "cancelado" {
			t.Fatalf("estado %q", state)
		}
	})

	t.Run("la cancelación que llega antes impide confirmar el pedido tardío", func(t *testing.T) {
		const orderRef = "5764607801871630002"
		if _, err := receiveDiDi(t, svc, didiNotice(domain.DiDiOrderCancel, td.shop, orderRef, 0, 0, ""), didiSecret); err != nil {
			t.Fatal(err)
		}
		got, err := receiveDiDi(t, svc, didiNotice(domain.DiDiOrderNew, td.shop, orderRef, 1, 0, `[]`), didiSecret)
		if err != nil {
			t.Fatal(err)
		}
		if got.IncomingID != 0 {
			t.Fatal("un pedido que DiDi ya canceló se mandó a confirmar y a cocina")
		}
	})

	t.Run("aceptado: se cancela en el POS con devolución", func(t *testing.T) {
		const folio = "5764607801871630003"
		got, err := receiveDiDi(t, svc, didiNotice(domain.DiDiOrderNew, td.shop, folio, 1, 0, `[]`), didiSecret)
		if err != nil {
			t.Fatal(err)
		}
		acceptNow(t, svc, company, got.IncomingID)
		// WaitAutoAccepts cerró los reintentos de este servicio: el siguiente usa otro.
		svc2 := didiService(appRoleStore(t), d)
		c, err := receiveDiDi(t, svc2, didiNotice(domain.DiDiOrderCancel, td.shop, folio, 0, 0, ""), didiSecret)
		if err != nil || c.CancelledOrderID == 0 {
			t.Fatalf("cancelación de un aceptado: %+v %v", c, err)
		}
		var state, reason string
		if err := owner.Pool.QueryRow(ctx, `select status, cancel_reason from orders where id = $1`, c.CancelledOrderID).Scan(&state, &reason); err != nil {
			t.Fatal(err)
		}
		if state != "cancelada" || reason != app.DiDiCancelledReason {
			t.Fatalf("pedido del POS: %s / %q", state, reason)
		}
	})
}

// LO QUE NO SE PROCESA SE GUARDA Y SE CONFIRMA, para que DiDi no lo reintente para siempre.
func TestADiDiNoticeOfAnotherTypeIsStoredRaw(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	company := makeCompany(t, owner, "didi-otros")
	td := connectDiDi(t, owner, company, didiSecret)
	svc := didiService(appRoleStore(t), &decisorFalso{})
	for _, kind := range []string{"orderRefundApply", "orderFinish", "tipoQueDiDiAgregaraManana"} {
		body := didiNotice(kind, td.shop, didiOrderRef, 0, 0, "")
		if _, err := receiveDiDi(t, svc, body, didiSecret); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		var outcome, raw string
		if err := owner.Pool.QueryRow(context.Background(),
			`select outcome, raw_body from platform_webhook_events where event_type = $1`, kind).Scan(&outcome, &raw); err != nil {
			t.Fatalf("%s no se guardó: %v", kind, err)
		}
		if outcome != "ignorado" || raw != string(body) {
			t.Fatalf("%s: desenlace %q, crudo intacto %v", kind, outcome, raw == string(body))
		}
	}
}

// AISLAMIENTO EN LOS TRES CASOS: una sesión ajena, una conexión reciclada o sin empresa no acepta,
// no ve el estado de autorización ni cancela lo de la dueña.
func TestDiDiIsIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	company := makeCompany(t, owner, "didi-duena")
	other := makeCompany(t, owner, "didi-otra")
	td := connectDiDi(t, owner, company, didiSecret)
	got, err := receiveDiDi(t, didiService(appRoleStore(t), &decisorFalso{}),
		didiNotice(domain.DiDiOrderNew, td.shop, didiOrderRef, 1, 0, `[]`), didiSecret)
	if err != nil {
		t.Fatal(err)
	}
	inTheThreeCases(t, company, other, func(t *testing.T, st *store.Store, ctx context.Context) {
		d := &decisorFalso{}
		svc := didiService(st, d)
		if _, err := svc.Aceptar(ctx, got.IncomingID, td.actor); err == nil {
			t.Fatal("aceptó el pedido de otra empresa")
		}
		if d.decisiones.Load() != 0 {
			t.Fatal("llegó a confirmar ante DiDi un pedido ajeno")
		}
		creds := app.NewPlatformCredentialsService(st, signingKeyCipher, nil, nil)
		if _, err := creds.AuthorizationState(ctx, td.connection); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("vio la tienda ajena: %v", err)
		}
	})

	// Y la aceptación automática fija SU empresa aunque la conexión venga reciclada.
	st := appRoleStoreWithOneConn(t)
	_, release, err := st.AcquireTenant(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	release()
	svc := didiService(st, &decisorFalso{})
	acceptNow(t, svc, company, got.IncomingID)
	var n int
	if err := owner.Pool.QueryRow(context.Background(),
		`select count(*) from orders where platform_order_ref = $1 and company_id = $2`, didiOrderRef, company).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("con una conexión reciclada, la aceptación automática no vio el pedido de su empresa")
	}
}

// LA PUERTA PÚBLICA DE DIDI: el formato que DiDi entiende, y nada que delate tiendas.
func TestTheDiDiPublicEndpoint(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	company := makeCompany(t, owner, "didi-puerta")
	td := connectDiDi(t, owner, company, didiSecret)
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	svc := didiService(appRoleStore(t), &decisorFalso{})
	h := httpapi.NewHandlers(httpapi.Deps{Cfg: config.Config{DiDiEnv: "sandbox"}, JWT: jm, Broker: realtime.NewBroker(), PedidosPlataforma: svc})
	r := httpapi.Router(config.Config{}, jm, h, owner)
	paste := func(body []byte, signature string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/didi", bytes.NewReader(body))
		if signature != "" {
			req.Header.Set("didi-header-sign", signature)
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	valid := didiNotice(domain.DiDiOrderNew, td.shop, didiOrderRef, 1, 0, `[]`)
	w := paste(valid, domain.SignDiDiForTest(valid, didiSecret))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"errmsg":"ok","errno":0}` {
		t.Fatalf("aceptado: %d %s", w.Code, w.Body.String())
	}
	foreign := didiNotice(domain.DiDiOrderNew, "egb-no-existe", didiOrderRef, 1, 0, `[]`)
	bad := paste(valid, "00")
	unknown := paste(foreign, domain.SignDiDiForTest(foreign, didiSecret))
	if bad.Code != http.StatusUnauthorized || bad.Body.String() != unknown.Body.String() || unknown.Code != bad.Code {
		t.Fatalf("firma mala y tienda desconocida deben responder igual: %d %s / %d %s", bad.Code, bad.Body, unknown.Code, unknown.Body)
	}
	if !strings.Contains(bad.Body.String(), `"errno":401`) {
		t.Fatalf("un rechazo debe llevar errno distinto de 0: %s", bad.Body)
	}
	if w := paste([]byte(`no es json`), "x"); w.Code != http.StatusBadRequest {
		t.Fatalf("cuerpo ilegible: %d", w.Code)
	}
	// Con DiDi apagado (DIDI_ENV vacío) la ruta no existe, aunque la empresa conserve credenciales.
	hOff := httpapi.NewHandlers(httpapi.Deps{Cfg: config.Config{}, JWT: jm, Broker: realtime.NewBroker(), PedidosPlataforma: svc})
	rOff := httpapi.Router(config.Config{}, jm, hOff, owner)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/didi", bytes.NewReader(valid))
	req.Header.Set("didi-header-sign", domain.SignDiDiForTest(valid, didiSecret))
	wa := httptest.NewRecorder()
	rOff.ServeHTTP(wa, req)
	if wa.Code != http.StatusNotFound {
		t.Fatalf("con DiDi apagado el aviso entró: %d", wa.Code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.WaitAutoAccepts(ctx); err != nil {
		t.Fatal(err)
	}
}

// LA RESPUESTA NO ESPERA A DIDI: confirmar puede tardar más que los 6 s que DiDi da al aviso.
func TestTheDiDiNoticeIsAnsweredBeforeConfirming(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	company := makeCompany(t, owner, "didi-lento")
	td := connectDiDi(t, owner, company, didiSecret)
	var confirming atomic.Bool
	slow := &decisorFalso{durante: func() {}}
	slowDec := slowDecider{decisorFalso: slow, delay: 3 * time.Second, confirming: &confirming}
	svc := app.NewPedidosDePlataformaService(appRoleStore(t),
		fixedClients{deciders: map[string]app.DecisorDePedidos{domain.DiDiPlatformName: slowDec}}, signingKeyCipher, "sandbox", clock)
	svc.SetAutoAcceptSchedule([]time.Duration{0})
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{Cfg: config.Config{DiDiEnv: "sandbox"}, JWT: jm, Broker: realtime.NewBroker(), PedidosPlataforma: svc})
	r := httpapi.Router(config.Config{}, jm, h, owner)
	body := didiNotice(domain.DiDiOrderNew, td.shop, didiOrderRef, 1, 0, `[]`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/didi", bytes.NewReader(body))
	req.Header.Set("didi-header-sign", domain.SignDiDiForTest(body, didiSecret))
	w := httptest.NewRecorder()
	start := time.Now()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || time.Since(start) > 2*time.Second {
		t.Fatalf("el aviso esperó a la confirmación: %d en %s", w.Code, time.Since(start))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.WaitAutoAccepts(ctx); err != nil {
		t.Fatal(err)
	}
	if !confirming.Load() {
		t.Fatal("la confirmación nunca corrió")
	}
}

// slowDecider confirma después de una espera, como una DiDi lenta.
type slowDecider struct {
	*decisorFalso
	delay      time.Duration
	confirming *atomic.Bool
}

func (d slowDecider) AceptarPedido(ctx context.Context, shopID, order, ref string) error {
	d.confirming.Store(true)
	time.Sleep(d.delay)
	return d.decisorFalso.AceptarPedido(ctx, shopID, order, ref)
}

// productInCompany crea un producto en la empresa dada (makeProduct escribe en la empresa por omisión).
func productInCompany(t *testing.T, st *store.Store, company int64) int64 {
	t.Helper()
	ctx := context.Background()
	var cat, id int64
	if err := st.Pool.QueryRow(ctx, `insert into categories (name, company_id) values ('Crepas', $1) returning id`, company).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `
		insert into products (name, category_id, price, track_stock, company_id) values ('Crepa', $1, 90, false, $2) returning id`,
		cat, company).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// UN PEDIDO GUARDADO CUYO AVISO FALLÓ SE VUELVE A ACEPTAR EN EL REINTENTO. Si el primer intento
// guardó el entrante y murió antes de cerrar el aviso, el reintento de DiDi lo encuentra ya guardado:
// sin esto devolvía «nada que aceptar» y el pedido esperaba a mano hasta que DiDi lo cancelara.
func TestRetryingAnAlreadySavedOrderAcceptsItAgain(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	company := makeCompany(t, owner, "didi-reintento")
	td := connectDiDi(t, owner, company, didiSecret)
	svc := didiService(appRoleStore(t), &decisorFalso{})
	body := didiNotice(domain.DiDiOrderNew, td.shop, didiOrderRef, 1, 0, `[]`)
	first, err := receiveDiDi(t, svc, body, didiSecret)
	if err != nil || first.IncomingID == 0 {
		t.Fatalf("primer aviso: %+v %v", first, err)
	}
	// El primer intento «murió»: el aviso quedó fallido y el entrante, pendiente.
	if _, err := owner.Pool.Exec(ctx, `update platform_webhook_events set outcome = 'fallido', failure_kind = 'tiempo_agotado' where company_id = $1`, company); err != nil {
		t.Fatal(err)
	}
	second, err := receiveDiDi(t, svc, body, didiSecret)
	if err != nil {
		t.Fatal(err)
	}
	if second.IncomingID != first.IncomingID {
		t.Fatalf("el reintento no volvió a pedir la aceptación del pedido pendiente: %+v", second)
	}
}
