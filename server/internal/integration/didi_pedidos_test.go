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
	didiApp    = "5764607636157235207"
	didiSecret = "secreto-de-la-app-didi-0123456789"
	didiFolio  = "5764607801871631353"
)

// tiendaDiDi deja una empresa con DiDi conectado: credenciales (capturadas por `quien`), llave de
// firma = secreto, la tienda con su app_shop_id y los métodos de cobro de DiDi.
type tiendaDeDiDi struct {
	empresa, conexion, quien int64
	plataforma               int16
	shop                     string
}

func conectarDiDi(t *testing.T, st *store.Store, empresa int64, secreto string) tiendaDeDiDi {
	t.Helper()
	ctx := context.Background()
	td := tiendaDeDiDi{empresa: empresa, shop: domain.NewDiDiShopID()}
	td.plataforma = platformID(t, st, empresa, domain.DiDiPlatformName)
	td.quien = makeUserIn(t, st, empresa, "admin-didi-"+itoa(int(empresa)), "admin")
	if err := st.Pool.QueryRow(ctx, `
		insert into platform_connections (delivery_platform_id, external_store_id, label, company_id)
		values ($1, $2, 'DiDi Centro', $3) returning id`, td.plataforma, td.shop, empresa).Scan(&td.conexion); err != nil {
		t.Fatalf("conexión de DiDi: %v", err)
	}
	llave, err := signingKeyCipher.Encrypt(ctx, []byte(secreto), domain.CredentialAAD(empresa, td.plataforma, domain.SecretSigningKey))
	if err != nil {
		t.Fatal(err)
	}
	cred, err := signingKeyCipher.Encrypt(ctx, []byte(secreto), domain.CredentialAAD(empresa, td.plataforma, domain.SecretClientSecret))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `
		insert into platform_webhook_keys (delivery_platform_id, key_primary_encrypted, company_id) values ($1, $2, $3)`,
		td.plataforma, llave, empresa); err != nil {
		t.Fatalf("llave de DiDi: %v", err)
	}
	if _, err := st.Pool.Exec(ctx, `
		insert into platform_credentials (delivery_platform_id, client_id, client_secret_encrypted, updated_by, company_id)
		values ($1, $2, $3, $4, $5)`, td.plataforma, didiApp, cred, td.quien, empresa); err != nil {
		t.Fatalf("credenciales de DiDi: %v", err)
	}
	if _, err := st.Pool.Exec(ctx, `
		insert into payment_methods (company_id, name, kind, delivery_platform_id, is_cash,
		                             affects_cash_drawer, is_active, sort_key, auto_declare)
		values ($1, 'Didi en línea', 'plataforma', $2, false, false, true, 400, false),
		       ($1, 'Didi efectivo', 'plataforma', $2, true, true, true, 410, false)
		on conflict (company_id, name) do nothing`, empresa, td.plataforma); err != nil {
		t.Fatalf("métodos de DiDi: %v", err)
	}
	return td
}

// avisoDiDi arma un aviso con la forma de DiDi. `pago` = pay_type, `efectivo` = shop_paid_money.
func avisoDiDi(tipo, shop, folio string, pago int, efectivo int64, promos string) []byte {
	data := `{"order_id":` + folio + `}`
	if tipo == domain.DiDiOrderNew {
		data = `{"order_id":` + folio + `,"order_info":{"order_id":` + folio + `,"status":100,"fulfillment_mode":0,
		  "order_index":28,"pay_type":` + itoa(pago) + `,"delivery_type":1,"create_time":1765230000,
		  "price":{"order_price":31000,"items_discount":2000,"shop_paid_money":` + itoa(int(efectivo)) + `},
		  "receive_address":{"first_name":"Ana"},
		  "order_items":[
		    {"app_item_id":"crepa-1","name":"Crepa de nutella","sku_price":9000,"total_price":11000,"amount":1,
		     "sub_item_list":[{"app_item_id":"plt","name":"Plátano","sku_price":2000,"total_price":2000,"amount":1}]},
		    {"app_item_id":"misterio","name":"Platillo sin pareja","sku_price":10000,"total_price":20000,"amount":2}],
		  "promotions":` + promos + `}}`
	}
	return []byte(`{"app_id":` + didiApp + `,"app_shop_id":"` + shop + `","type":"` + tipo + `","timestamp":1765230001,"data":` + data + `}`)
}

func servicioDiDi(st *store.Store, d *decisorFalso) *app.PedidosDePlataformaService {
	svc := app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{domain.DiDiPlatformName: d}}, signingKeyCipher, "sandbox", clock)
	svc.WithOrderCanceller(app.NewOrdersService(st, nil).CancelarConDevolucion)
	svc.SetAutoAcceptSchedule([]time.Duration{0})
	return svc
}

func recibirDiDi(t *testing.T, svc *app.PedidosDePlataformaService, cuerpo []byte, secreto string) (app.AvisoDiDiRecibido, error) {
	t.Helper()
	return svc.RecibirAvisoDiDi(context.Background(), app.AvisoDeDiDi{
		Crudo: cuerpo, Firma: domain.FirmarDiDiParaPrueba(cuerpo, secreto), ContentType: "application/json",
	})
}

// aceptarYa corre la aceptación automática y espera a que termine (un solo intento).
func aceptarYa(t *testing.T, svc *app.PedidosDePlataformaService, empresa, entrante int64) {
	t.Helper()
	svc.AceptarSolo(empresa, entrante)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.EsperarAceptaciones(ctx); err != nil {
		t.Fatal(err)
	}
}

// EL CAMINO COMPLETO, BAJO EL ROL DE LA APLICACIÓN: un orderNew firmado entra, se confirma ante DiDi
// UNA vez y nace el pedido del POS con cada peso en su lugar.
func TestUnPedidoDeDiDiEntraSoloYSaleACocina(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, owner, "didi-entra")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	// Una pareja: «crepa-1» es un producto del catálogo; «misterio» no tiene pareja.
	producto := productoEn(t, owner, empresa)
	if _, err := owner.Pool.Exec(ctx, `
		insert into platform_item_links (connection_id, external_id, kind, local_kind, product_id, company_id)
		values ($1, 'crepa-1', 'platillo', 'producto', $2, $3)`, td.conexion, producto, empresa); err != nil {
		t.Fatalf("pareja: %v", err)
	}

	st := appRoleStore(t)
	d := &decisorFalso{}
	svc := servicioDiDi(st, d)
	promos := `[{"promo_type":2,"promo_discount":2000,"shop_subside_price":2000}]`
	got, err := recibirDiDi(t, svc, avisoDiDi(domain.DiDiOrderNew, td.shop, didiFolio, 2, 25000, promos), didiSecret)
	if err != nil {
		t.Fatalf("el aviso firmado no entró: %v", err)
	}
	if got.EntranteID == 0 || got.Empresa != empresa || !got.Cambio {
		t.Fatalf("recibido %+v", got)
	}
	aceptarYa(t, svc, empresa, got.EntranteID)
	if d.decisiones.Load() != 1 {
		t.Fatalf("se confirmó ante DiDi %d veces; debe ser una", d.decisiones.Load())
	}

	var (
		orderID                           int64
		subtotal, descuento, total, envio decimal.Decimal
		absorbe                           *string
		openedBy                          int64
	)
	if err := owner.Pool.QueryRow(ctx, `
		select id, subtotal, discount_total, total, delivery_fee, discount_absorbed_by, opened_by
		  from orders where platform_order_ref = $1 and company_id = $2`, didiFolio, empresa).
		Scan(&orderID, &subtotal, &descuento, &total, &envio, &absorbe, &openedBy); err != nil {
		t.Fatalf("no nació el pedido del POS con el folio de DiDi: %v", err)
	}
	// 110 (crepa con plátano) + 2 × 100 = 310; promoción de 20 que paga la tienda.
	if !subtotal.Equal(decimal.NewFromInt(310)) || !descuento.Equal(decimal.NewFromInt(20)) ||
		!total.Equal(decimal.NewFromInt(290)) || !envio.IsZero() {
		t.Fatalf("dinero del pedido: subtotal %s descuento %s total %s envío %s", subtotal, descuento, total, envio)
	}
	if absorbe == nil || *absorbe != "store" {
		t.Fatalf("la promoción la paga la tienda, quedó %v", absorbe)
	}
	if openedBy != td.quien {
		t.Fatalf("responde por el pedido %d; debía ser quien configuró DiDi (%d)", openedBy, td.quien)
	}

	// CADA PESO EN UN SOLO MÉTODO: 250 en efectivo (lo paga el repartidor) + 40 en línea = 290.
	rows, err := owner.Pool.Query(ctx, `
		select m.name, p.amount from order_payments p join payment_methods m on m.id = p.payment_method_id
		 where p.order_id = $1 order by m.name`, orderID)
	if err != nil {
		t.Fatal(err)
	}
	pagos := map[string]string{}
	suma := decimal.Zero
	for rows.Next() {
		var n string
		var a decimal.Decimal
		if err := rows.Scan(&n, &a); err != nil {
			t.Fatal(err)
		}
		pagos[n] = a.StringFixed(2)
		suma = suma.Add(a)
	}
	rows.Close()
	if pagos["Didi efectivo"] != "250.00" || pagos["Didi en línea"] != "40.00" || !suma.Equal(total) {
		t.Fatalf("pagos %v (suma %s, total %s): el efectivo y el en línea deben sumar el total una sola vez", pagos, suma, total)
	}

	// La crepa va a su producto; lo que no tiene pareja, al genérico, con el nombre de DiDi.
	var conProducto, alGenerico int
	if err := owner.Pool.QueryRow(ctx, `
		select count(*) filter (where l.product_id = $2),
		       count(*) filter (where p.system_kind = 'platform_unpaired' and l.product_name = 'Platillo sin pareja')
		  from order_lines l join products p on p.id = l.product_id where l.order_id = $1`, orderID, producto).
		Scan(&conProducto, &alGenerico); err != nil {
		t.Fatal(err)
	}
	if conProducto != 1 || alGenerico != 1 {
		t.Fatalf("renglones: %d con su producto, %d al genérico", conProducto, alGenerico)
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
func TestElMismoAvisoDeDiDiCincoVecesEsUnPedido(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	empresa := makeCompany(t, owner, "didi-dedup")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	svc := servicioDiDi(appRoleStore(t), &decisorFalso{})
	cuerpo := avisoDiDi(domain.DiDiOrderNew, td.shop, didiFolio, 1, 0, `[]`)
	nuevos := 0
	for i := range 5 {
		got, err := recibirDiDi(t, svc, cuerpo, didiSecret)
		if err != nil {
			t.Fatalf("entrega %d: %v", i+1, err)
		}
		if got.EntranteID > 0 {
			nuevos++
		}
	}
	var n int
	if err := owner.Pool.QueryRow(context.Background(),
		`select count(*) from platform_incoming_orders where connection_id = $1`, td.conexion).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 || nuevos != 1 {
		t.Fatalf("cinco entregas dejaron %d pedidos y pidieron %d aceptaciones", n, nuevos)
	}
}

// NADA DEL CUERPO DECIDE LA EMPRESA ANTES DE LA FIRMA, y el error es el mismo en los tres casos.
func TestUnAvisoDeDiDiNoAutenticadoNoEscribeNada(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	empresa := makeCompany(t, owner, "didi-firma")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	svc := servicioDiDi(appRoleStore(t), &decisorFalso{})
	bueno := avisoDiDi(domain.DiDiOrderNew, td.shop, didiFolio, 1, 0, `[]`)

	casos := map[string]struct {
		cuerpo []byte
		firma  string
	}{
		"sin firma":          {bueno, ""},
		"otro secreto":       {bueno, domain.FirmarDiDiParaPrueba(bueno, "otro-secreto-cualquiera-largo")},
		"cuerpo re-escrito":  {append([]byte(" "), bueno...), domain.FirmarDiDiParaPrueba(bueno, didiSecret)},
		"tienda desconocida": {avisoDiDi(domain.DiDiOrderNew, "egb-no-existe", didiFolio, 1, 0, `[]`), ""},
		"app_id de otra app": {bytes.Replace(bueno, []byte(didiApp), []byte("1111111111111111111"), 1), ""},
	}
	for nombre, c := range casos {
		t.Run(nombre, func(t *testing.T) {
			firma := c.firma
			if firma == "" && nombre != "sin firma" {
				firma = domain.FirmarDiDiParaPrueba(c.cuerpo, didiSecret)
			}
			_, err := svc.RecibirAvisoDiDi(context.Background(), app.AvisoDeDiDi{Crudo: c.cuerpo, Firma: firma})
			if !errors.Is(err, domain.ErrFirmaInvalida) {
				t.Fatalf("se esperaba ErrFirmaInvalida, llegó %v", err)
			}
		})
	}
	var avisos int
	if err := owner.Pool.QueryRow(context.Background(), `select count(*) from platform_webhook_events`).Scan(&avisos); err != nil {
		t.Fatal(err)
	}
	if avisos != 0 {
		t.Fatalf("se guardaron %d avisos sin autenticar", avisos)
	}
}

// LO QUE FALLÓ SE REPROCESA EN EL REINTENTO. Antes el reintento chocaba con el único y se confirmaba
// como «ya procesado»: la plataforma reintentaba justo porque falló, y el pedido se perdía con un 200.
func TestUnAvisoQueFallóSeReprocesaAlReintentarse(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, st, "reintento")
	const llave = "llave-del-reintento-suficiente"
	conexion := tiendaConLlave(t, st, empresa, "tienda-reintento", llave)
	d := &decisorFalso{detalle: []byte(detalleDeUnPedido), falla: errors.New("caída")}
	svc := app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": d}}, signingKeyCipher, "sandbox", clock)
	cuerpo := avisoDePedido("evt-reintento", "tienda-reintento")
	in := app.AvisoEntrante{Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox"}
	if _, err := svc.RecibirAviso(ctx, "Uber Eats", in); err == nil {
		t.Fatal("el primer intento debía fallar")
	}
	d.falla = nil
	if _, err := svc.RecibirAviso(ctx, "Uber Eats", in); err != nil {
		t.Fatalf("el reintento: %v", err)
	}
	var pedidos int
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_orders where connection_id = $1`, conexion).Scan(&pedidos); err != nil {
		t.Fatal(err)
	}
	if pedidos != 1 {
		t.Fatalf("EL REINTENTO SE CONFIRMÓ SIN PROCESARSE: hay %d pedidos y la plataforma ya no lo vuelve a mandar", pedidos)
	}
	var desenlace string
	if err := st.Pool.QueryRow(ctx, `select outcome from platform_webhook_events where event_id = 'evt-reintento'`).Scan(&desenlace); err != nil {
		t.Fatal(err)
	}
	if desenlace != "procesado" {
		t.Fatalf("desenlace %q", desenlace)
	}
}

// DOS REINTENTOS A LA VEZ NO PROCESAN DOS VECES: el reclamo es atómico, y uno sin cerrar reciente
// es de otra petición que lo procesa ahora.
func TestElReclamoDeUnAvisoEsAtomico(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, st, "reclamo")
	conexion := tiendaConLlave(t, st, empresa, "tienda-reclamo", "llave-del-reclamo-suficiente")
	var id int64
	if err := st.Pool.QueryRow(ctx, `
		insert into platform_webhook_events (event_id, event_type, connection_id, outcome, processed_at, failure_kind, company_id)
		values ('evt-x', 'orderNew', $1, 'fallido', now(), 'tiempo_agotado', $2) returning id`, conexion, empresa).Scan(&id); err != nil {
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
func TestDiDiCancelaElPedido(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, owner, "didi-cancela")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	d := &decisorFalso{}
	svc := servicioDiDi(appRoleStore(t), d)

	t.Run("pendiente deja de pedir decisión", func(t *testing.T) {
		const folio = "5764607801871630001"
		if _, err := recibirDiDi(t, svc, avisoDiDi(domain.DiDiOrderNew, td.shop, folio, 1, 0, `[]`), didiSecret); err != nil {
			t.Fatal(err)
		}
		got, err := recibirDiDi(t, svc, avisoDiDi(domain.DiDiOrderCancel, td.shop, folio, 0, 0, ""), didiSecret)
		if err != nil || !got.Cambio {
			t.Fatalf("cancelación: %+v %v", got, err)
		}
		var estado string
		_ = owner.Pool.QueryRow(ctx, `select state from platform_incoming_orders where external_order_id = $1`, folio).Scan(&estado)
		if estado != "cancelado" {
			t.Fatalf("estado %q", estado)
		}
	})

	t.Run("la cancelación que llega antes impide confirmar el pedido tardío", func(t *testing.T) {
		const folio = "5764607801871630002"
		if _, err := recibirDiDi(t, svc, avisoDiDi(domain.DiDiOrderCancel, td.shop, folio, 0, 0, ""), didiSecret); err != nil {
			t.Fatal(err)
		}
		got, err := recibirDiDi(t, svc, avisoDiDi(domain.DiDiOrderNew, td.shop, folio, 1, 0, `[]`), didiSecret)
		if err != nil {
			t.Fatal(err)
		}
		if got.EntranteID != 0 {
			t.Fatal("un pedido que DiDi ya canceló se mandó a confirmar y a cocina")
		}
	})

	t.Run("aceptado: se cancela en el POS con devolución", func(t *testing.T) {
		const folio = "5764607801871630003"
		got, err := recibirDiDi(t, svc, avisoDiDi(domain.DiDiOrderNew, td.shop, folio, 1, 0, `[]`), didiSecret)
		if err != nil {
			t.Fatal(err)
		}
		aceptarYa(t, svc, empresa, got.EntranteID)
		// EsperarAceptaciones cerró los reintentos de este servicio: el siguiente usa otro.
		svc2 := servicioDiDi(appRoleStore(t), d)
		c, err := recibirDiDi(t, svc2, avisoDiDi(domain.DiDiOrderCancel, td.shop, folio, 0, 0, ""), didiSecret)
		if err != nil || c.PedidoCancelado == 0 {
			t.Fatalf("cancelación de un aceptado: %+v %v", c, err)
		}
		var estado, motivo string
		if err := owner.Pool.QueryRow(ctx, `select status, cancel_reason from orders where id = $1`, c.PedidoCancelado).Scan(&estado, &motivo); err != nil {
			t.Fatal(err)
		}
		if estado != "cancelada" || motivo != app.MotivoDeCancelacionDeDiDi {
			t.Fatalf("pedido del POS: %s / %q", estado, motivo)
		}
	})
}

// LO QUE NO SE PROCESA SE GUARDA Y SE CONFIRMA, para que DiDi no lo reintente para siempre.
func TestUnAvisoDeDiDiDeOtroTipoSeGuardaCrudo(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	empresa := makeCompany(t, owner, "didi-otros")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	svc := servicioDiDi(appRoleStore(t), &decisorFalso{})
	for _, tipo := range []string{"orderRefundApply", "orderFinish", "tipoQueDiDiAgregaraManana"} {
		cuerpo := avisoDiDi(tipo, td.shop, didiFolio, 0, 0, "")
		if _, err := recibirDiDi(t, svc, cuerpo, didiSecret); err != nil {
			t.Fatalf("%s: %v", tipo, err)
		}
		var desenlace, crudo string
		if err := owner.Pool.QueryRow(context.Background(),
			`select outcome, raw_body from platform_webhook_events where event_type = $1`, tipo).Scan(&desenlace, &crudo); err != nil {
			t.Fatalf("%s no se guardó: %v", tipo, err)
		}
		if desenlace != "ignorado" || crudo != string(cuerpo) {
			t.Fatalf("%s: desenlace %q, crudo intacto %v", tipo, desenlace, crudo == string(cuerpo))
		}
	}
}

// AISLAMIENTO EN LOS TRES CASOS: una sesión ajena, una conexión reciclada o sin empresa no acepta,
// no ve el estado de autorización ni cancela lo de la dueña.
func TestDiDiAislaEnLosTresCasos(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	empresa := makeCompany(t, owner, "didi-duena")
	otra := makeCompany(t, owner, "didi-otra")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	got, err := recibirDiDi(t, servicioDiDi(appRoleStore(t), &decisorFalso{}),
		avisoDiDi(domain.DiDiOrderNew, td.shop, didiFolio, 1, 0, `[]`), didiSecret)
	if err != nil {
		t.Fatal(err)
	}
	inTheThreeCases(t, empresa, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		d := &decisorFalso{}
		svc := servicioDiDi(st, d)
		if _, err := svc.Aceptar(ctx, got.EntranteID, td.quien); err == nil {
			t.Fatal("aceptó el pedido de otra empresa")
		}
		if d.decisiones.Load() != 0 {
			t.Fatal("llegó a confirmar ante DiDi un pedido ajeno")
		}
		creds := app.NewPlatformCredentialsService(st, signingKeyCipher, nil, nil)
		if _, err := creds.EstadoDeAutorizacion(ctx, td.conexion); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("vio la tienda ajena: %v", err)
		}
	})

	// Y la aceptación automática fija SU empresa aunque la conexión venga reciclada.
	st := appRoleStoreWithOneConn(t)
	_, release, err := st.AcquireTenant(context.Background(), otra)
	if err != nil {
		t.Fatal(err)
	}
	release()
	svc := servicioDiDi(st, &decisorFalso{})
	aceptarYa(t, svc, empresa, got.EntranteID)
	var n int
	if err := owner.Pool.QueryRow(context.Background(),
		`select count(*) from orders where platform_order_ref = $1 and company_id = $2`, didiFolio, empresa).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("con una conexión reciclada, la aceptación automática no vio el pedido de su empresa")
	}
}

// LA PUERTA PÚBLICA DE DIDI: el formato que DiDi entiende, y nada que delate tiendas.
func TestLaPuertaPublicaDeDiDi(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	empresa := makeCompany(t, owner, "didi-puerta")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	svc := servicioDiDi(appRoleStore(t), &decisorFalso{})
	h := httpapi.NewHandlers(httpapi.Deps{Cfg: config.Config{DiDiEnv: "sandbox"}, JWT: jm, Broker: realtime.NewBroker(), PedidosPlataforma: svc})
	r := httpapi.Router(config.Config{}, jm, h, owner)
	pegar := func(cuerpo []byte, firma string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/didi", bytes.NewReader(cuerpo))
		if firma != "" {
			req.Header.Set("didi-header-sign", firma)
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	bueno := avisoDiDi(domain.DiDiOrderNew, td.shop, didiFolio, 1, 0, `[]`)
	w := pegar(bueno, domain.FirmarDiDiParaPrueba(bueno, didiSecret))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"errmsg":"ok","errno":0}` {
		t.Fatalf("aceptado: %d %s", w.Code, w.Body.String())
	}
	ajeno := avisoDiDi(domain.DiDiOrderNew, "egb-no-existe", didiFolio, 1, 0, `[]`)
	mala := pegar(bueno, "00")
	desconocida := pegar(ajeno, domain.FirmarDiDiParaPrueba(ajeno, didiSecret))
	if mala.Code != http.StatusUnauthorized || mala.Body.String() != desconocida.Body.String() || desconocida.Code != mala.Code {
		t.Fatalf("firma mala y tienda desconocida deben responder igual: %d %s / %d %s", mala.Code, mala.Body, desconocida.Code, desconocida.Body)
	}
	if !strings.Contains(mala.Body.String(), `"errno":401`) {
		t.Fatalf("un rechazo debe llevar errno distinto de 0: %s", mala.Body)
	}
	if w := pegar([]byte(`no es json`), "x"); w.Code != http.StatusBadRequest {
		t.Fatalf("cuerpo ilegible: %d", w.Code)
	}
	// Con DiDi apagado (DIDI_ENV vacío) la ruta no existe, aunque la empresa conserve credenciales.
	hApagado := httpapi.NewHandlers(httpapi.Deps{Cfg: config.Config{}, JWT: jm, Broker: realtime.NewBroker(), PedidosPlataforma: svc})
	rApagado := httpapi.Router(config.Config{}, jm, hApagado, owner)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/didi", bytes.NewReader(bueno))
	req.Header.Set("didi-header-sign", domain.FirmarDiDiParaPrueba(bueno, didiSecret))
	wa := httptest.NewRecorder()
	rApagado.ServeHTTP(wa, req)
	if wa.Code != http.StatusNotFound {
		t.Fatalf("con DiDi apagado el aviso entró: %d", wa.Code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.EsperarAceptaciones(ctx); err != nil {
		t.Fatal(err)
	}
}

// LA RESPUESTA NO ESPERA A DIDI: confirmar puede tardar más que los 6 s que DiDi da al aviso.
func TestElAvisoDeDiDiRespondeAntesDeConfirmar(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	empresa := makeCompany(t, owner, "didi-lento")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	var confirmando atomic.Bool
	lento := &decisorFalso{durante: func() {}}
	lentoDecisor := decisorLento{decisorFalso: lento, espera: 3 * time.Second, confirmando: &confirmando}
	svc := app.NewPedidosDePlataformaService(appRoleStore(t),
		fixedClients{deciders: map[string]app.DecisorDePedidos{domain.DiDiPlatformName: lentoDecisor}}, signingKeyCipher, "sandbox", clock)
	svc.SetAutoAcceptSchedule([]time.Duration{0})
	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{Cfg: config.Config{DiDiEnv: "sandbox"}, JWT: jm, Broker: realtime.NewBroker(), PedidosPlataforma: svc})
	r := httpapi.Router(config.Config{}, jm, h, owner)
	cuerpo := avisoDiDi(domain.DiDiOrderNew, td.shop, didiFolio, 1, 0, `[]`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/didi", bytes.NewReader(cuerpo))
	req.Header.Set("didi-header-sign", domain.FirmarDiDiParaPrueba(cuerpo, didiSecret))
	w := httptest.NewRecorder()
	inicio := time.Now()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || time.Since(inicio) > 2*time.Second {
		t.Fatalf("el aviso esperó a la confirmación: %d en %s", w.Code, time.Since(inicio))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.EsperarAceptaciones(ctx); err != nil {
		t.Fatal(err)
	}
	if !confirmando.Load() {
		t.Fatal("la confirmación nunca corrió")
	}
}

// decisorLento confirma después de una espera, como una DiDi lenta.
type decisorLento struct {
	*decisorFalso
	espera      time.Duration
	confirmando *atomic.Bool
}

func (d decisorLento) AceptarPedido(ctx context.Context, tienda, pedido, ref string) error {
	d.confirmando.Store(true)
	time.Sleep(d.espera)
	return d.decisorFalso.AceptarPedido(ctx, tienda, pedido, ref)
}

// productoEn crea un producto en la empresa dada (makeProduct escribe en la empresa por omisión).
func productoEn(t *testing.T, st *store.Store, empresa int64) int64 {
	t.Helper()
	ctx := context.Background()
	var cat, id int64
	if err := st.Pool.QueryRow(ctx, `insert into categories (name, company_id) values ('Crepas', $1) returning id`, empresa).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `
		insert into products (name, category_id, price, track_stock, company_id) values ('Crepa', $1, 90, false, $2) returning id`,
		cat, empresa).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// UN PEDIDO GUARDADO CUYO AVISO FALLÓ SE VUELVE A ACEPTAR EN EL REINTENTO. Si el primer intento
// guardó el entrante y murió antes de cerrar el aviso, el reintento de DiDi lo encuentra ya guardado:
// sin esto devolvía «nada que aceptar» y el pedido esperaba a mano hasta que DiDi lo cancelara.
func TestElReintentoDeUnPedidoYaGuardadoLoVuelveAAceptar(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, owner, "didi-reintento")
	td := conectarDiDi(t, owner, empresa, didiSecret)
	svc := servicioDiDi(appRoleStore(t), &decisorFalso{})
	cuerpo := avisoDiDi(domain.DiDiOrderNew, td.shop, didiFolio, 1, 0, `[]`)
	primero, err := recibirDiDi(t, svc, cuerpo, didiSecret)
	if err != nil || primero.EntranteID == 0 {
		t.Fatalf("primer aviso: %+v %v", primero, err)
	}
	// El primer intento «murió»: el aviso quedó fallido y el entrante, pendiente.
	if _, err := owner.Pool.Exec(ctx, `update platform_webhook_events set outcome = 'fallido', failure_kind = 'tiempo_agotado' where company_id = $1`, empresa); err != nil {
		t.Fatal(err)
	}
	segundo, err := recibirDiDi(t, svc, cuerpo, didiSecret)
	if err != nil {
		t.Fatal(err)
	}
	if segundo.EntranteID != primero.EntranteID {
		t.Fatalf("el reintento no volvió a pedir la aceptación del pedido pendiente: %+v", segundo)
	}
}
