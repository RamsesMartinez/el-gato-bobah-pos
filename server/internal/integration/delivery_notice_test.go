//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// EL AVISO DE ENTREGA DE UBER (spec 111).
//
// Al prender `delivery.state_changed` en la tienda de prueba, el primer aviso llegó 8 s después de
// aceptar y el POS lo rechazó con 400: traía `meta.store_id: null` y solo `meta.order_id`. Estas
// pruebas fijan que se resuelve por el pedido, con la misma firma y la misma respuesta ante lo que
// no autentica.

// avisoDeEntrega arma el cuerpo con la forma medida: `store_id` nulo y `external_order_id` vacío,
// salvo que se le pase la tienda.
func avisoDeEntrega(eventID, pedido, status string, at time.Time, tienda any) []byte {
	cuerpo, _ := json.Marshal(map[string]any{
		"event_id": eventID, "event_type": "delivery.state_changed", "event_time": at.Unix(),
		"meta": map[string]any{
			"courier_trip_id": "viaje-1", "store_id": tienda, "order_id": pedido,
			"external_order_id": "", "status": status,
		},
		"resource_href": "https://api.uber.com/v1/delivery/order/" + pedido,
	})
	return cuerpo
}

func (e escenarioListo) entregaFirmada(t *testing.T, cuerpo []byte, llave string) (app.AvisoRecibido, error) {
	t.Helper()
	return e.cicloEscenario.svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
	})
}

// LA REGRESIÓN: el aviso sin tienda, firmado bien, se procesa. Antes salía ErrValidation (400).
func TestADeliveryNoticeWithoutStoreIsResolvedByItsOrder(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "entrega-sin-tienda")
	entrante, _ := e.aceptado(t, "DLV-1")
	at := e.reloj.now().Add(-10 * time.Second).Truncate(time.Second)

	cuerpo := avisoDeEntrega("evt-dlv-1", "DLV-1", "EN_ROUTE_TO_PICKUP", at, nil)
	r, err := e.entregaFirmada(t, cuerpo, e.llave)
	if errors.Is(err, domain.ErrValidation) {
		t.Fatalf("el aviso de entrega sin store_id se rechazó como mal formado (el 400 de app-dev): %v", err)
	}
	if err != nil {
		t.Fatalf("el aviso de entrega no se procesó: %v", err)
	}
	if r.Empresa != e.empresa || !r.Authenticated {
		t.Fatalf("el aviso se resolvió a la empresa %d (autenticado=%v); era de %d", r.Empresa, r.Authenticated, e.empresa)
	}
	s := e.seguimiento(t, entrante)
	if s.state != "to_pickup" || s.stateAt == nil || !s.stateAt.Equal(at) {
		t.Fatalf("quedó estado %q a las %v; se esperaba to_pickup a la hora del aviso %v", s.state, s.stateAt, at)
	}

	// El reintento de la plataforma se confirma sin volver a procesarse.
	r, err = e.entregaFirmada(t, cuerpo, e.llave)
	if err != nil || !r.Duplicate {
		t.Fatalf("el reintento respondió duplicado=%v, err=%v", r.Duplicate, err)
	}

	t.Run("un aviso más viejo no regresa el estado", func(t *testing.T) {
		viejo := avisoDeEntrega("evt-dlv-viejo", "DLV-1", "SCHEDULED", at.Add(-time.Minute), nil)
		if _, err := e.entregaFirmada(t, viejo, e.llave); err != nil {
			t.Fatal(err)
		}
		if s := e.seguimiento(t, entrante); s.state != "to_pickup" {
			t.Fatalf("un aviso atrasado regresó la tarjeta a %q", s.state)
		}
	})
	t.Run("uno más nuevo sí lo mueve", func(t *testing.T) {
		nuevo := avisoDeEntrega("evt-dlv-nuevo", "DLV-1", "COMPLETED", at.Add(time.Minute), nil)
		if _, err := e.entregaFirmada(t, nuevo, e.llave); err != nil {
			t.Fatal(err)
		}
		if s := e.seguimiento(t, entrante); s.state != "delivered" {
			t.Fatalf("quedó %q; se esperaba delivered", s.state)
		}
	})
	t.Run("un estado desconocido no borra el último", func(t *testing.T) {
		raro := avisoDeEntrega("evt-dlv-raro", "DLV-1", "ALGO_NUEVO", at.Add(2*time.Minute), nil)
		if _, err := e.entregaFirmada(t, raro, e.llave); err != nil {
			t.Fatal(err)
		}
		if s := e.seguimiento(t, entrante); s.state != "delivered" {
			t.Fatalf("un estado desconocido dejó %q", s.state)
		}
	})
}

// Con la tienda presente, el camino de siempre.
func TestADeliveryNoticeWithStoreUsesTheStore(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "entrega-con-tienda")
	entrante, _ := e.aceptado(t, "DLV-2")
	cuerpo := avisoDeEntrega("evt-dlv-2", "DLV-2", "ARRIVED_AT_PICKUP", e.reloj.now(), e.tienda)
	r, err := e.entregaFirmada(t, cuerpo, e.llave)
	if err != nil {
		t.Fatalf("el aviso con tienda no se procesó: %v", err)
	}
	if r.StoreID != e.tienda || !r.KnownStore {
		t.Fatalf("no se resolvió por la tienda: %+v", r)
	}
	if s := e.seguimiento(t, entrante); s.state != "at_pickup" {
		t.Fatalf("quedó %q; se esperaba at_pickup", s.state)
	}
}

// LO QUE NO AUTENTICA RESPONDE IGUAL, Y NO ESCRIBE NADA: firma mala, pedido que no existe y pedido
// de otra empresa firmado con la llave propia. Distinguirlos diría qué pedidos existen aquí.
func TestADeliveryNoticeThatDoesNotAuthenticateLooksTheSameAndWritesNothing(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "entrega-mala")
	entrante, _ := e.aceptado(t, "DLV-3")
	otra := makeCompany(t, e.owner, "entrega-mala-otra")
	const llaveOtra = "llave-de-la-otra-empresa-larga"
	tiendaConLlave(t, e.owner, otra, "tienda-de-la-otra", llaveOtra)

	at := e.reloj.now()
	casos := []struct {
		nombre string
		cuerpo []byte
		llave  string
	}{
		{"firmado con otra llave", avisoDeEntrega("evt-m1", "DLV-3", "COMPLETED", at, nil), "una-llave-que-nadie-tiene"},
		{"pedido que no existe", avisoDeEntrega("evt-m2", "NO-EXISTE", "COMPLETED", at, nil), e.llave},
		{"pedido de otra empresa, firmado por la otra", avisoDeEntrega("evt-m3", "DLV-3", "COMPLETED", at, nil), llaveOtra},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			_, err := e.entregaFirmada(t, c.cuerpo, c.llave)
			if !errors.Is(err, domain.ErrFirmaInvalida) {
				t.Fatalf("se esperaba ErrFirmaInvalida (la misma respuesta para los tres) y llegó: %v", err)
			}
		})
	}
	if s := e.seguimiento(t, entrante); s.state != "" {
		t.Fatalf("un aviso no autenticado dejó el estado en %q", s.state)
	}
	var avisos int
	if err := e.owner.Pool.QueryRow(context.Background(),
		`select count(*) from platform_webhook_events where event_id like 'evt-m%'`).Scan(&avisos); err != nil {
		t.Fatal(err)
	}
	if avisos != 0 {
		t.Fatalf("se guardaron %d avisos que no autenticaron", avisos)
	}
}

// CON UNA SOLA APLICACIÓN DE UBER, DOS EMPRESAS TIENEN LA MISMA LLAVE. Por tienda eso es ambiguo y
// se rechaza; por pedido no lo es: el pedido es de una sola, y el aviso cae solo en ella.
func TestADeliveryNoticeWithASharedKeyLandsOnlyOnTheOrdersCompany(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "entrega-llave-compartida")
	entrante, _ := e.aceptado(t, "DLV-4")
	otra := makeCompany(t, e.owner, "entrega-compartida-otra")
	conexionOtra := tiendaConLlave(t, e.owner, otra, "tienda-compartida-otra", e.llave)
	ajeno := pendienteDirecto(t, e.owner, otra, conexionOtra, "DLV-4-OTRA", e.reloj.now().Add(5*time.Minute))

	r, err := e.entregaFirmada(t, avisoDeEntrega("evt-dlv-4", "DLV-4", "EN_ROUTE_TO_DROPOFF", e.reloj.now(), nil), e.llave)
	if err != nil {
		t.Fatalf("el aviso no se procesó: %v", err)
	}
	if r.Empresa != e.empresa {
		t.Fatalf("el aviso cayó en la empresa %d; el pedido es de %d", r.Empresa, e.empresa)
	}
	if s := e.seguimiento(t, entrante); s.state != "to_dropoff" {
		t.Fatalf("quedó %q; se esperaba to_dropoff", s.state)
	}
	if s := e.seguimiento(t, ajeno); s.state != "" {
		t.Fatalf("el pedido de la otra empresa quedó en %q", s.state)
	}
}

// LA POLÍTICA NUEVA ES DEL ROL DEL WEBHOOK, NO DE LA APLICACIÓN: bajo `gatobobah_app` los pedidos
// entrantes de una empresa siguen invisibles para la otra en los tres casos donde RLS ya falló, y la
// vista no entrega nada del pedido salvo de quién es.
func TestOrderNoticeCandidatesDoNotOpenIncomingOrders(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "entrega-aislada")
	entrante, _ := e.aceptado(t, "DLV-5")
	otra := makeCompany(t, e.owner, "entrega-aislada-otra")

	inTheThreeCases(t, e.empresa, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		_, err := st.QC(ctx).GetIncomingOrder(ctx, entrante)
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("bajo el rol de la aplicación se alcanza el pedido entrante de otra empresa (err=%v)", err)
		}
	})

	var cols []string
	rows, err := e.owner.Pool.Query(context.Background(), `select column_name from information_schema.columns
		where table_name = 'order_notice_candidates' order by column_name`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	want := "company_id,connection_id,external_order_id,is_active,platform_name"
	if got := strings.Join(cols, ","); got != want {
		t.Fatalf("la vista entrega %s; solo debe decir de quién es el pedido (%s)", got, want)
	}
}

// LEER LA HORA DEL AVISO NO PUEDE TUMBAR EL SOBRE. Si `event_time` llegara como texto en un aviso de
// pedido, un campo numérico estricto haría fallar la lectura entera y el pedido se rechazaría con
// 400: el campo nuevo rompería un camino que ya funcionaba.
func TestAnOrderNoticeWithATextEventTimeStillEnters(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	empresa := makeCompany(t, st, "hora-en-texto")
	const llave = "llave-hora-en-texto-larga"
	tiendaConLlave(t, st, empresa, "tienda-hora-texto", llave)
	cuerpo, _ := json.Marshal(map[string]any{
		"event_type": "orders.notification", "event_id": "evt-hora-texto",
		"event_time":    "2026-12-10T20:04:42Z",
		"meta":          map[string]any{"user_id": "tienda-hora-texto", "resource_id": "ped-1"},
		"resource_href": "https://test-api.uber.com/v1/eats/order/ped-1",
	})
	if _, err := servicioDePedidos(st).RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("un aviso de pedido con event_time en texto se rechazó: %v", err)
	}
}

// GUARDAR EL ESTADO NO CRUZA EMPRESAS: bajo el rol de la aplicación, sin la empresa del pedido, el
// update no alcanza su fila en ninguno de los tres casos donde RLS ya falló.
func TestApplyDeliveryNoticeIsIsolatedInTheThreeCases(t *testing.T) {
	t.Parallel()
	e := nuevoListo(t, "entrega-update-aislado")
	entrante, _ := e.aceptado(t, "DLV-6")
	otra := makeCompany(t, e.owner, "entrega-update-otra")
	inTheThreeCases(t, e.empresa, otra, func(t *testing.T, st *store.Store, ctx context.Context) {
		n, err := st.QC(ctx).ApplyDeliveryNotice(ctx, db.ApplyDeliveryNoticeParams{
			DeliveryState: db.PlatformDeliveryStateDelivered, EventAt: time.Now(),
			ConnectionID: e.conexion, ExternalOrderID: "DLV-6",
		})
		if err != nil && n != 0 {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("el update alcanzó %d filas de otra empresa", n)
		}
	})
	if s := e.seguimiento(t, entrante); s.state != "" {
		t.Fatalf("el pedido de la empresa quedó en %q", s.state)
	}
}
