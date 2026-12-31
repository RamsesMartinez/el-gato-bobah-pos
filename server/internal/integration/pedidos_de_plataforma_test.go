//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/auth"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/config"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/httpapi"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/realtime"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/secrets"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// decisorFalso sustituye a la plataforma. No hay red: lo que se prueba es el servicio.
type decisorFalso struct {
	detalle []byte
	falla   error
	// niega hace que la plataforma no confirme aceptar ni rechazar.
	niega error
	// decisiones cuenta las llamadas a aceptar o rechazar: un pedido vencido no debe llegar a la
	// plataforma.
	decisiones atomic.Int32
	// durante corre mientras la plataforma «responde»: simula lo que otra tableta o un aviso hacen
	// entre la lectura del pedido y su update.
	durante func()
	// listos cuenta los avisos de «listo» (spec 109); listoFalla es lo que responde la plataforma.
	listos     atomic.Int32
	listoFalla error
	// seguimiento es el detalle que devuelve la consulta del repartidor; consultas, cuántas hubo.
	seguimiento      []byte
	seguimientoFalla error
	// horario es el pedido en la forma v1, de donde sale la hora programada.
	horario      []byte
	horarioFalla error
	consultas    atomic.Int32
	// mientrasListo corre dentro del aviso de «listo»: simula una llamada lenta.
	mientrasListo func()
	// cancelaciones cuenta las cancelaciones hacia la plataforma (spec 114); cancelFalla es lo que
	// responde; ultimaCancelacion, el código y el detalle que se mandaron.
	ultimoRechazo     string
	cancelaciones     atomic.Int32
	cancelFalla       error
	ultimaCancelacion [2]string
}

// FetchSchedule responde lo que la prueba diga; sin nada, un pedido normal.
func (d *decisorFalso) FetchSchedule(ctx context.Context, pedidoID string) ([]byte, error) {
	if d.horarioFalla != nil {
		return nil, d.horarioFalla
	}
	if d.horario == nil {
		return []byte(`{"order":{"id":"x"}}`), nil
	}
	return d.horario, nil
}

func (d *decisorFalso) CancelOrder(ctx context.Context, tienda, pedidoID, code, details string) error {
	d.cancelaciones.Add(1)
	d.ultimaCancelacion = [2]string{code, details}
	return d.cancelFalla
}

func (d *decisorFalso) MarkReady(ctx context.Context, tienda, pedidoID string) error {
	d.listos.Add(1)
	if d.mientrasListo != nil {
		d.mientrasListo()
	}
	return d.listoFalla
}
func (d *decisorFalso) FetchTracking(ctx context.Context, tienda, pedidoID string) ([]byte, error) {
	d.consultas.Add(1)
	if d.seguimientoFalla != nil {
		return nil, d.seguimientoFalla
	}
	if d.seguimiento == nil {
		return nil, domain.ErrPlatformFeatureUnsupported
	}
	return d.seguimiento, nil
}

func (d *decisorFalso) TraerDetalleDePedido(ctx context.Context, liga string) ([]byte, error) {
	if d.falla != nil {
		return nil, d.falla
	}
	return d.detalle, nil
}
func (d *decisorFalso) AceptarPedido(ctx context.Context, tienda, pedidoID, ref string) error {
	d.decisiones.Add(1)
	return d.niega
}
func (d *decisorFalso) RechazarPedido(ctx context.Context, tienda, pedidoID, motivo, expl string) error {
	d.decisiones.Add(1)
	d.ultimoRechazo = motivo
	if d.durante != nil {
		d.durante()
	}
	if !domain.MotivoDeRechazoValido(motivo) {
		return domain.ErrMotivoDesconocido
	}
	return d.niega
}
func (d *decisorFalso) ClaseDeFallo(err error) domain.ClaseDeFallo {
	return domain.FalloRespuestaInvalida
}

// cifradorDeLlaves es el respaldo local con una llave fija: el que usan los servicios de estas
// pruebas para la llave de firma.
var signingKeyCipher = func() *secrets.Local {
	l, err := secrets.NewLocal(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		panic(err)
	}
	return l
}()

// clientesFijos entrega los MISMOS clientes a toda empresa. Es el doble de pruebas del servicio de
// credenciales: aquí se prueba qué hace el servicio con un cliente, no de dónde sale.
type fixedClients struct {
	readers  map[string]app.LectorDeMenu
	deciders map[string]app.DecisorDePedidos
}

func (c fixedClients) MenuReaderFor(_ context.Context, plataforma string) (app.LectorDeMenu, error) {
	if l := c.readers[plataforma]; l != nil {
		return l, nil
	}
	return nil, domain.ErrPlataformaSinCredenciales
}

func (c fixedClients) OrderDeciderFor(_ context.Context, plataforma string) (app.DecisorDePedidos, error) {
	if d := c.deciders[plataforma]; d != nil {
		return d, nil
	}
	return nil, domain.ErrPlataformaSinCredenciales
}

const detalleDeUnPedido = `{
  "id":"ped-1","display_id":"K4T2","placed_at":"2026-09-17T18:04:00Z","type":"DELIVERY",
  "eater":{"first_name":"Ana"},
  "payment":{"charges":{"total":{"amount":34200}}},
  "cart":{"items":[{"id":"crepa","title":"Crepa de Nutella","quantity":2,
                    "price":{"unit_price":{"amount":12900}}}]}}`

// tiendaConLlave deja una empresa lista para recibir avisos: su plataforma, su conexión y su llave
// de firma.
func tiendaConLlave(t *testing.T, st *store.Store, empresa int64, tienda, llave string) int64 {
	t.Helper()
	ctx := context.Background()
	conexion, plataforma := tiendaSinLlave(t, st, empresa, tienda)
	// Cifrada como la cifraría el servicio: la columna ya no admite texto.
	cif, err := signingKeyCipher.Encrypt(ctx, []byte(llave), domain.CredentialAAD(empresa, plataforma, domain.SecretSigningKey))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `
		insert into platform_webhook_keys (delivery_platform_id, key_primary_encrypted, company_id)
		values ($1, $2, $3)`, plataforma, cif, empresa); err != nil {
		t.Fatalf("guardar la llave: %v", err)
	}
	// Los métodos de cobro de la plataforma, que en producción los siembra CrearConexion. Se
	// replican aquí porque este helper inserta la conexión directo, sin pasar por el servicio.
	if _, err := st.Pool.Exec(ctx, `
		insert into payment_methods (company_id, name, kind, delivery_platform_id, is_cash,
		                             affects_cash_drawer, is_active, sort_key, auto_declare)
		values ($1, 'Uber Eats en línea', 'plataforma', $2, false, false, true, 400, false),
		       ($1, 'Uber Eats efectivo', 'plataforma', $2, true, true, true, 410, false)
		on conflict (company_id, name) do nothing`, empresa, plataforma); err != nil {
		t.Fatalf("sembrar los métodos de la plataforma: %v", err)
	}
	return conexion
}

// tiendaSinLlave es la tienda recién conectada, antes de que alguien capture su llave de firma.
func tiendaSinLlave(t *testing.T, st *store.Store, empresa int64, tienda string) (conexion int64, plataforma int16) {
	t.Helper()
	plataforma = platformID(t, st, empresa, "Uber Eats")
	if err := st.Pool.QueryRow(context.Background(), `
		insert into platform_connections (delivery_platform_id, external_store_id, label, company_id)
		values ($1, $2, $3, $4) returning id`,
		plataforma, tienda, "Sucursal "+tienda, empresa).Scan(&conexion); err != nil {
		t.Fatalf("crear la conexión: %v", err)
	}
	return conexion, plataforma
}

func avisoDePedido(eventID, tienda string) []byte {
	cuerpo, _ := json.Marshal(map[string]any{
		"event_type":    "orders.notification",
		"event_id":      eventID,
		"meta":          map[string]any{"user_id": tienda, "resource_id": "ped-1"},
		"resource_href": "https://test-api.uber.com/v1/eats/order/ped-1",
	})
	return cuerpo
}

// uberSandboxConfig prende la puerta de Uber: con UBER_EATS_ENV vacío responde 404 (spec 106).
var uberSandboxConfig = config.Config{UberEatsEnv: "sandbox"}

func servicioDePedidos(st *store.Store) *app.PedidosDePlataformaService {
	return app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(detalleDeUnPedido)}}}, signingKeyCipher,
		"sandbox", clock)
}

// UN AVISO NO CAE EN LA EMPRESA EQUIVOCADA, NI CON LA MISMA TIENDA REGISTRADA EN LAS DOS.
//
// Es el caso que decidió el diseño. La primera propuesta fue hacer global el único de
// (plataforma, tienda) para poder resolver la empresa sin conocerla; se descartó porque en el
// ambiente de pruebas las plataformas reparten tiendas de demostración COMPARTIDAS, y la segunda
// empresa que quisiera probar chocaría contra el único.
//
// Lo que resuelve la ambigüedad es LA FIRMA: la empresa la determina quién pudo firmar el cuerpo,
// no un dato que cualquiera escribe adentro. Este test es lo único que lo comprueba, y NO se puede
// hacer con un unitario: exige dos empresas y Postgres real.
func TestUnAvisoNoCaeEnLaEmpresaEquivocada(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const tiendaCompartida = "tienda-demo-de-la-plataforma"
	const llaveA = "llave-de-la-empresa-a-larga"
	const llaveB = "llave-de-la-empresa-b-larga"

	a := makeCompany(t, st, "empresa-a")
	b := makeCompany(t, st, "empresa-b")
	conexionA := tiendaConLlave(t, st, a, tiendaCompartida, llaveA)
	conexionB := tiendaConLlave(t, st, b, tiendaCompartida, llaveB)

	// SE FIRMA CON LA LLAVE DE **B**, LA SEGUNDA REGISTRADA, a propósito: si el servicio se
	// quedara con la primera fila que devuelve la consulta —que es el error fácil— este caso lo
	// atrapa y el inverso no. Firmar con la de A lo dejaría pasar por el orden de las filas.
	svc := servicioDePedidos(st)
	cuerpo := avisoDePedido("evt-de-b", tiendaCompartida)
	_, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llaveB), Ambiente: "sandbox",
	})
	if err != nil {
		t.Fatalf("un aviso firmado con la llave de B no entró: %v", err)
	}

	contar := func(conexion int64) int {
		var n int
		if err := st.Pool.QueryRow(ctx,
			`select count(*) from platform_incoming_orders where connection_id = $1`, conexion).Scan(&n); err != nil {
			t.Fatalf("contar pedidos: %v", err)
		}
		return n
	}
	if got := contar(conexionB); got != 1 {
		t.Fatalf("la empresa B, que es quien firmó, tiene %d pedidos y debería tener 1", got)
	}
	if got := contar(conexionA); got != 0 {
		t.Fatalf("EL PEDIDO CAYÓ EN LA EMPRESA A: tiene %d pedidos y el aviso lo firmó B. "+
			"La tienda es la misma en las dos; lo único que las distingue es quién pudo firmar, "+
			"y quedarse con la primera fila de la consulta es exactamente el error que esto atrapa", got)
	}
}

// UNA FIRMA QUE NO CUADRA NO ESCRIBE NADA, y el error es el MISMO que cuando la tienda no existe:
// distinguirlos le diría a quien prueba a ciegas cuándo va acertando el id de una tienda real.
func TestUnAvisoSinFirmaValidaNoEscribeNada(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	empresa := makeCompany(t, st, "empresa-firma")
	tiendaConLlave(t, st, empresa, "tienda-1", "la-llave-buena-y-larga-aqui")
	svc := servicioDePedidos(st)

	cuerpo := avisoDePedido("evt-malo", "tienda-1")
	casos := []struct {
		nombre string
		firma  string
	}{
		{"sin firma", ""},
		{"firma inventada", "00ff"},
		{"firmado con otra llave", domain.FirmarParaPrueba(cuerpo, "otra-llave-cualquiera-larga")},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			_, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
				Crudo: cuerpo, Firma: c.firma, Ambiente: "sandbox",
			})
			if !errors.Is(err, domain.ErrFirmaInvalida) {
				t.Fatalf("se esperaba ErrFirmaInvalida y llegó: %v", err)
			}
		})
	}

	// Y una tienda que no conocemos: MISMO error, para no delatar cuáles existen.
	cuerpoAjeno := avisoDePedido("evt-ajeno", "tienda-que-no-es-nuestra")
	_, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpoAjeno, Firma: domain.FirmarParaPrueba(cuerpoAjeno, "la-llave-buena-y-larga-aqui"),
		Ambiente: "sandbox",
	})
	if !errors.Is(err, domain.ErrFirmaInvalida) {
		t.Fatalf("una tienda desconocida dio un error distinto y eso delata cuáles existen: %v", err)
	}

	var avisos int
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_webhook_events`).Scan(&avisos); err != nil {
		t.Fatal(err)
	}
	if avisos != 0 {
		t.Fatalf("se escribieron %d avisos que no estaban autenticados", avisos)
	}
}

// EL MISMO AVISO CINCO VECES ES UN PEDIDO. La plataforma reintenta lo que no se le confirma y puede
// entregar dos veces lo mismo. Un duplicado hace que la cocina prepare dos veces, y no truena por
// ningún lado: se descubre cuando el cliente reclama.
func TestElMismoAvisoCincoVecesEsUnPedido(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	empresa := makeCompany(t, st, "empresa-dedup")
	conexion := tiendaConLlave(t, st, empresa, "tienda-dedup", "llave-para-deduplicar-larga")
	svc := servicioDePedidos(st)

	cuerpo := avisoDePedido("evt-repetido", "tienda-dedup")
	firma := domain.FirmarParaPrueba(cuerpo, "llave-para-deduplicar-larga")
	for i := 0; i < 5; i++ {
		if _, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
			Crudo: cuerpo, Firma: firma, Ambiente: "sandbox",
		}); err != nil {
			t.Fatalf("entrega %d: %v", i+1, err)
		}
	}

	var pedidos, renglones int
	if err := st.Pool.QueryRow(ctx,
		`select count(*) from platform_incoming_orders where connection_id = $1`, conexion).Scan(&pedidos); err != nil {
		t.Fatal(err)
	}
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_order_lines`).Scan(&renglones); err != nil {
		t.Fatal(err)
	}
	if pedidos != 1 {
		t.Fatalf("cinco entregas del MISMO aviso dejaron %d pedidos: la cocina prepararía %d veces", pedidos, pedidos)
	}
	if renglones != 1 {
		t.Fatalf("cinco entregas dejaron %d renglones y el pedido tiene 1", renglones)
	}
}

// UN AVISO FIRMADO NO SE PIERDE POR SU ENCABEZADO DE AMBIENTE (spec 106). El 2026-12-09 api-dev
// (sandbox) rechazó con 400 un aviso auténtico cuyo X-Environment no decía «sandbox», y Uber, que no
// reintenta un 4xx, perdió el primer pedido de prueba. Esta prueba afirmaba lo contrario —que un
// aviso «de producción» no entraba a pruebas— y era justo el defecto.
func TestSignedNoticeWithUnexpectedEnvironmentIsNotLost(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	empresa := makeCompany(t, st, "empresa-ambiente")
	tiendaConLlave(t, st, empresa, "tienda-amb", "llave-del-ambiente-de-pruebas")
	svc := servicioDePedidos(st)

	for i, ambiente := range []string{"production", "Sandbox-v2"} {
		cuerpo := avisoDePedido("evt-amb-"+itoa(i), "tienda-amb")
		recibido, err := svc.RecibirAviso(context.Background(), "Uber Eats", app.AvisoEntrante{
			Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, "llave-del-ambiente-de-pruebas"),
			Ambiente: ambiente,
		})
		if err != nil {
			t.Fatalf("aviso firmado rechazado por ambiente (%q): %v — Uber no reintenta y el pedido se pierde", ambiente, err)
		}
		// Los dos avisos son del mismo pedido (ped-1): solo el primero lo crea.
		if (i == 0 && !recibido.PedidoNuevo) || !recibido.EnvironmentUnknown {
			t.Fatalf("ambiente %q: pedido nuevo = %v, ambiente desconocido = %v", ambiente, recibido.PedidoNuevo, recibido.EnvironmentUnknown)
		}
	}
}

// PRODUCCIÓN NUNCA ACEPTA UN AVISO QUE SE DECLARA DE SANDBOX, y lo rechaza ANTES de guardarlo o
// procesarlo. Un valor desconocido sí entra: la firma y la tienda ya lo atan a esta base.
func TestProductionRejectsSandboxNoticesAndKeepsUnknownOnes(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, st, "empresa-prod-amb")
	conexion := tiendaConLlave(t, st, empresa, "tienda-prod", "llave-de-produccion-de-prueba")
	prod := app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(detalleDeUnPedido)}}}, signingKeyCipher,
		"production", clock)
	firmar := func(id string) ([]byte, string) {
		c := avisoDePedido(id, "tienda-prod")
		return c, domain.FirmarParaPrueba(c, "llave-de-produccion-de-prueba")
	}

	cuerpo, firma := firmar("evt-de-sandbox")
	recibido, err := prod.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{Crudo: cuerpo, Firma: firma, Ambiente: " SANDBOX "})
	if !errors.Is(err, domain.ErrAmbienteEquivocado) {
		t.Fatalf("producción aceptó un aviso de sandbox: %v", err)
	}
	if recibido.Empresa != empresa || recibido.Conexion != conexion {
		t.Fatalf("el rechazo no dice de quién era (empresa %d, conexión %d): el registro quedaría sin empresa", recibido.Empresa, recibido.Conexion)
	}
	var eventos, pedidos int
	if err := st.Pool.QueryRow(ctx, `select (select count(*) from platform_webhook_events),
		(select count(*) from platform_incoming_orders)`).Scan(&eventos, &pedidos); err != nil {
		t.Fatal(err)
	}
	if eventos != 0 || pedidos != 0 {
		t.Fatalf("el aviso de sandbox dejó %d eventos y %d pedidos en producción", eventos, pedidos)
	}

	cuerpo, firma = firmar("evt-raro")
	recibido, err = prod.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{Crudo: cuerpo, Firma: firma, Ambiente: "staging-x"})
	if err != nil || !recibido.PedidoNuevo || !recibido.EnvironmentUnknown {
		t.Fatalf("un aviso firmado con ambiente desconocido no entró a producción: err=%v nuevo=%v desconocido=%v", err, recibido.PedidoNuevo, recibido.EnvironmentUnknown)
	}

	// Sin firma válida, el encabezado no cambia nada: el mismo rechazo para todos.
	for _, amb := range []string{"", "sandbox", "production", "zzz"} {
		cuerpo, _ := firmar("evt-falso")
		if _, err := prod.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{Crudo: cuerpo, Firma: "00ff", Ambiente: amb}); !errors.Is(err, domain.ErrFirmaInvalida) {
			t.Fatalf("un aviso sin firma válida con ambiente %q no se rechazó como no autenticado: %v", amb, err)
		}
	}
}

// UN DETALLE QUE NO SE PUDO TRAER NO SE CONFIRMA, y eso es lo que hace que la plataforma reintente.
// Confirmar lo que falló pierde el pedido en silencio: el cliente espera comida que nadie hace.
func TestUnDetalleQueNoSeTraeNoSeConfirma(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	empresa := makeCompany(t, st, "empresa-sin-detalle")
	tiendaConLlave(t, st, empresa, "tienda-sd", "llave-sin-detalle-suficiente")
	svc := app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{falla: errors.New("la plataforma no contestó")}}}, signingKeyCipher,
		"sandbox", clock)

	cuerpo := avisoDePedido("evt-sin-detalle", "tienda-sd")
	_, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, "llave-sin-detalle-suficiente"),
		Ambiente: "sandbox",
	})
	if err == nil {
		t.Fatal("se confirmó un aviso cuyo detalle no se pudo traer: la plataforma no lo reintentaría " +
			"y el pedido se pierde sin que nada falle")
	}

	// El aviso SÍ queda registrado, con su clase de fallo y sin el mensaje crudo del error.
	var desenlace, clase *string
	if err := st.Pool.QueryRow(ctx,
		`select outcome, failure_kind from platform_webhook_events where event_id = $1`,
		"evt-sin-detalle").Scan(&desenlace, &clase); err != nil {
		t.Fatalf("el aviso no quedó registrado: %v", err)
	}
	if desenlace == nil || *desenlace != "fallido" {
		t.Fatalf("desenlace = %v, se esperaba fallido", desenlace)
	}
	if clase == nil {
		t.Fatal("no se registró la clase del fallo")
	}
	var pedidos int
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_orders`).Scan(&pedidos); err != nil {
		t.Fatal(err)
	}
	if pedidos != 0 {
		t.Fatalf("quedaron %d pedidos de un detalle que nunca llegó", pedidos)
	}
}

// LA PUERTA PÚBLICA: qué contesta y qué NO dice.
//
// Es la primera ruta del negocio sin sesión de usuario, así que lo que se prueba aquí no es solo
// que funcione: es que no se le pueda sacar información por tanteo y que un fallo haga reintentar
// a la plataforma en vez de perder el pedido.
func TestLaPuertaPublicaDelWebhook(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	const llave = "la-llave-de-la-puerta-publica"
	empresa := makeCompany(t, st, "empresa-puerta")
	tiendaConLlave(t, st, empresa, "tienda-puerta", llave)

	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{
		Cfg: uberSandboxConfig, JWT: jm, Broker: realtime.NewBroker(),
		PedidosPlataforma: servicioDePedidos(st),
	})
	r := httpapi.Router(config.Config{}, jm, h, st)

	pegar := func(cuerpo []byte, firma, ambiente string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/uber-eats", bytes.NewReader(cuerpo))
		if firma != "" {
			req.Header.Set("X-Uber-Signature", firma)
		}
		if ambiente != "" {
			req.Header.Set("X-Environment", ambiente)
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	bueno := avisoDePedido("evt-puerta", "tienda-puerta")

	t.Run("un aviso firmado entra y contesta 200 con cuerpo vacío", func(t *testing.T) {
		w := pegar(bueno, domain.FirmarParaPrueba(bueno, llave), "sandbox")
		if w.Code != http.StatusOK {
			t.Fatalf("code = %d: %s", w.Code, w.Body.String())
		}
		// La plataforma espera el cuerpo VACÍO. Cualquier otra cosa la hace reintentar.
		if w.Body.Len() != 0 {
			t.Fatalf("contestó con cuerpo %q y debe ir vacío", w.Body.String())
		}
	})

	// EL MISMO CUERPO PARA TODOS LOS FALLOS DE AUTENTICACIÓN. Si difieren, quien prueba a ciegas
	// sabe cuándo acertó el identificador de una tienda real — y eso es lo único que hace falta
	// adivinar para intentarlo.
	t.Run("nada delata si la tienda existe", func(t *testing.T) {
		ajeno := avisoDePedido("evt-ajeno-puerta", "tienda-que-no-existe")
		sinFirma := pegar(bueno, "", "sandbox")
		malaFirma := pegar(bueno, "00ff", "sandbox")
		tiendaAjena := pegar(ajeno, domain.FirmarParaPrueba(ajeno, llave), "sandbox")

		for _, w := range []*httptest.ResponseRecorder{sinFirma, malaFirma, tiendaAjena} {
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("code = %d, se esperaba 401: %s", w.Code, w.Body.String())
			}
		}
		if sinFirma.Body.String() != malaFirma.Body.String() ||
			malaFirma.Body.String() != tiendaAjena.Body.String() {
			t.Fatalf("las tres respuestas difieren y eso se puede usar para tantear:\n  sin firma: %s\n  mala: %s\n  ajena: %s",
				sinFirma.Body.String(), malaFirma.Body.String(), tiendaAjena.Body.String())
		}
	})

	t.Run("un cuerpo enorme se rechaza por tamaño", func(t *testing.T) {
		gordo := append([]byte(`{"relleno":"`), bytes.Repeat([]byte("x"), 128<<10)...)
		gordo = append(gordo, []byte(`"}`)...)
		w := pegar(gordo, domain.FirmarParaPrueba(gordo, llave), "sandbox")
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("code = %d, se esperaba 413", w.Code)
		}
	})

	// FIRMA ANTES QUE AMBIENTE (spec 106): sin firma válida, el encabezado no cambia ni un byte de la
	// respuesta. Antes, «otro ambiente» salía con 400 antes de mirar la firma: un oráculo gratis.
	t.Run("sin firma valida la respuesta es la misma diga lo que diga el ambiente", func(t *testing.T) {
		var primera string
		for _, amb := range []string{"", "sandbox", "production", "zzz"} {
			w := pegar(bueno, "00ff", amb)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("ambiente %q: code = %d, se esperaba 401", amb, w.Code)
			}
			if primera == "" {
				primera = w.Body.String()
			} else if w.Body.String() != primera {
				t.Fatalf("ambiente %q cambió la respuesta: %q vs %q", amb, w.Body.String(), primera)
			}
		}
	})

	t.Run("con la integración de Uber apagada la puerta no existe", func(t *testing.T) {
		hOff := httpapi.NewHandlers(httpapi.Deps{Cfg: config.Config{}, JWT: jm, PedidosPlataforma: servicioDePedidos(st)})
		rOff := httpapi.Router(config.Config{}, jm, hOff, st)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/uber-eats", bytes.NewReader(bueno))
		req.Header.Set("X-Uber-Signature", domain.FirmarParaPrueba(bueno, llave))
		w := httptest.NewRecorder()
		rOff.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("code = %d, se esperaba 404 con UBER_EATS_ENV vacío", w.Code)
		}
	})

	t.Run("una plataforma que no conocemos no existe como ruta", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/rappi", bytes.NewReader(bueno))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("code = %d, se esperaba 404", w.Code)
		}
	})

	// UN FALLO CONTESTA 5xx Y NO 200, y es la diferencia entre que la plataforma reintente y que el
	// pedido se pierda en silencio.
	t.Run("un detalle que no se pudo traer contesta 5xx para que reintenten", func(t *testing.T) {
		hRoto := httpapi.NewHandlers(httpapi.Deps{
			Cfg: uberSandboxConfig, JWT: jm,
			PedidosPlataforma: app.NewPedidosDePlataformaService(st,
				fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{falla: errors.New("caída")}}}, signingKeyCipher,
				"sandbox", clock),
		})
		rRoto := httpapi.Router(config.Config{}, jm, hRoto, st)
		cuerpo := avisoDePedido("evt-roto-puerta", "tienda-puerta")
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/uber-eats", bytes.NewReader(cuerpo))
		req.Header.Set("X-Uber-Signature", domain.FirmarParaPrueba(cuerpo, llave))
		req.Header.Set("X-Environment", "sandbox")
		w := httptest.NewRecorder()
		rRoto.ServeHTTP(w, req)
		if w.Code < 500 {
			t.Fatalf("code = %d: un fallo tiene que contestar 5xx o la plataforma no reintenta y el pedido se pierde", w.Code)
		}
	})
}

// LOS ARREGLOS SALEN COMO `[]` Y NUNCA COMO `null`, Y SE PRUEBA SOBRE EL JSON CRUDO.
//
// Un slice nil de Go se serializa como `null`. La pantalla hace `.filter()` al pintar cada tarjeta,
// así que un `null` la tumba entera **con la API respondiendo 200 y sin una sola línea de error en
// el log**. Ya pasó con la pantalla de pedidos de producción el 2026-09-13.
//
// El test va sobre los BYTES y no sobre una estructura de Go: deserializar borra justo la
// diferencia entre `null` y `[]`, que es lo único que este caso vigila.
func TestLosPedidosPendientesNuncaTraenNullEnSusArreglos(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const llave = "llave-para-los-pendientes-ok"
	empresa := makeCompany(t, st, "empresa-pendientes")
	tiendaConLlave(t, st, empresa, "tienda-pend", llave)
	svc := servicioDePedidos(st)

	// Un pedido SIN opciones: es el caso que produce el nil, porque el renglón no tiene hijos.
	sinOpciones := `{"id":"ped-sin-op","display_id":"Z9","placed_at":"2026-09-17T18:04:00Z",
	  "type":"DELIVERY","eater":{"first_name":"Beto"},
	  "payment":{"charges":{"total":{"amount":4500}}},
	  "cart":{"items":[{"id":"cafe","title":"Café","quantity":1,
	                    "price":{"unit_price":{"amount":4500}}}]}}`
	svcSinOpciones := app.NewPedidosDePlataformaService(st,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(sinOpciones)}}}, signingKeyCipher,
		"sandbox", clock)
	cuerpo := avisoDePedido("evt-sin-opciones", "tienda-pend")
	if _, err := svcSinOpciones.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("recibir: %v", err)
	}

	ctxT, soltar, err := st.AcquireTenant(ctx, empresa)
	if err != nil {
		t.Fatalf("tomar el tenant: %v", err)
	}
	defer soltar()
	pendientes, err := svc.Pendientes(ctxT)
	if err != nil {
		t.Fatalf("listar pendientes: %v", err)
	}
	crudo, err := json.Marshal(pendientes)
	if err != nil {
		t.Fatal(err)
	}
	texto := string(crudo)
	if strings.Contains(texto, `"lines":null`) {
		t.Fatalf("`lines` salió como null y eso tumba la pantalla entera con la API en 200: %s", texto)
	}
	if strings.Contains(texto, `"options":null`) {
		t.Fatalf("`options` salió como null: %s", texto)
	}
	if !strings.Contains(texto, `"options":[]`) {
		t.Fatalf("un renglón sin opciones debería traer `options: []`: %s", texto)
	}

	// Y sin ningún pendiente, la lista entera también es `[]`.
	vacio := app.NewPedidosDePlataformaService(newTestStore(t), nil, signingKeyCipher, "sandbox", clock)
	st2 := newTestStore(t)
	otra := makeCompany(t, st2, "empresa-vacia")
	ctx2, soltar2, err := st2.AcquireTenant(ctx, otra)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar2()
	_ = vacio
	svc2 := app.NewPedidosDePlataformaService(st2, nil, signingKeyCipher, "sandbox", clock)
	lista, err := svc2.Pendientes(ctx2)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(lista); string(b) != "[]" {
		t.Fatalf("sin pendientes la lista debería ser [] y fue %s", b)
	}
}

// ACEPTAR: EL PEDIDO ENTRA AL POS YA PAGADO POR LA PLATAFORMA.
//
// Es donde vive el dinero de esta feature, y lo que se vigila es el principio III: el total tiene
// que cuadrar al centavo con lo que cobró la plataforma, y el pedido NO puede aparecer como dinero
// por cobrar — la plataforma ya cobró, y pedirlo otra vez en el corte es un faltante inventado.
func TestAceptarDejaElPedidoEnElPOSYaPagado(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const llave = "llave-para-aceptar-pedidos-ok"
	empresa := makeCompany(t, st, "empresa-acepta")
	usuario := makeUserIn(t, st, empresa, "cajera-acepta", "cajero")
	tiendaConLlave(t, st, empresa, "tienda-acepta", llave)
	svc := servicioDePedidos(st)

	cuerpo := avisoDePedido("evt-aceptar", "tienda-acepta")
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

	// EL TOTAL CUADRA AL CENTAVO con lo que cobró la plataforma (34200 centavos = $342.00).
	var total, pagado string
	var estado, folio string
	var sesion *int64
	if err := st.Pool.QueryRow(ctx, `
		select o.total::text, o.status::text, o.platform_order_ref, o.register_session_id,
		       coalesce((select sum(amount) from order_payments where order_id = o.id), 0)::text
		  from orders o where o.id = $1`, vista.ID).Scan(&total, &estado, &folio, &sesion, &pagado); err != nil {
		t.Fatalf("leer el pedido creado: %v", err)
	}
	if total != "342.00" {
		t.Fatalf("total = %s, la plataforma cobró 342.00", total)
	}
	if pagado != "342.00" {
		t.Fatalf("pagado = %s: la plataforma YA cobró, y dejarlo por cobrar inventa un faltante en el corte", pagado)
	}
	if folio != "ped-1" {
		t.Fatalf("platform_order_ref = %q, se esperaba el folio de la plataforma", folio)
	}
	// SIN TURNO ABIERTO SE ACEPTA IGUAL: la cocina no espera a que alguien abra caja.
	if sesion != nil {
		t.Fatalf("register_session_id = %v y no había turno abierto", *sesion)
	}

	// El pedido entrante quedó marcado, con quién y cuándo.
	var estadoEntrante string
	var decidioPor *int64
	if err := st.Pool.QueryRow(ctx,
		`select state::text, decided_by from platform_incoming_orders where id = $1`,
		pendientes[0].ID).Scan(&estadoEntrante, &decidioPor); err != nil {
		t.Fatal(err)
	}
	if estadoEntrante != "aceptado" || decidioPor == nil || *decidioPor != usuario {
		t.Fatalf("el entrante quedó %q por %v", estadoEntrante, decidioPor)
	}

	// Y ya no está pendiente: la tableta deja de mostrarlo.
	if p, _ := svc.Pendientes(ctxT); len(p) != 0 {
		t.Fatalf("sigue pendiente después de aceptarlo: %d", len(p))
	}

	// ACEPTAR DOS VECES SE RECHAZA DICIÉNDOLO, no en silencio: dos tabletas pueden tocar el botón
	// al mismo tiempo y quien no gane tiene que enterarse.
	if _, err := svc.Aceptar(ctxT, pendientes[0].ID, usuario); !errors.Is(err, domain.ErrPedidoYaDecidido) {
		t.Fatalf("aceptar dos veces dio: %v", err)
	}
}

// AL ABRIR TURNO, LOS PEDIDOS HUÉRFANOS SE RECLAMAN Y CONSERVAN SU REFERENCIA.
//
// Dos pedidos aceptados sin turno entran al turno que se abre. Ya no reciben número (spec 104): su
// referencia nació al aceptarlos, con la sucursal de la tienda, y reclamarlos no la cambia.
func TestAlAbrirTurnoLosPedidosHuerfanosSeReclamanConSuReferencia(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const llave = "llave-para-los-huerfanos-ok"
	empresa := makeCompany(t, st, "empresa-huerfanos")
	usuario := makeUserIn(t, st, empresa, "cajera-huerfanos", "cajero")
	tiendaConLlave(t, st, empresa, "tienda-huerf", llave)

	ctxT, soltar, err := st.AcquireTenant(ctx, empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar()

	// DOS pedidos aceptados sin turno: es el caso que choca.
	for i, folio := range []string{"ped-h1", "ped-h2"} {
		detalle := strings.Replace(detalleDeUnPedido, `"id":"ped-1"`, `"id":"`+folio+`"`, 1)
		svc := app.NewPedidosDePlataformaService(st,
			fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(detalle)}}}, signingKeyCipher,
			"sandbox", clock)
		cuerpo := avisoDePedido("evt-huerfano-"+itoa(i), "tienda-huerf")
		if _, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
			Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
		}); err != nil {
			t.Fatalf("recibir %s: %v", folio, err)
		}
		pend, err := svc.Pendientes(ctxT)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Aceptar(ctxT, pend[0].ID, usuario); err != nil {
			t.Fatalf("aceptar %s: %v", folio, err)
		}
	}

	antes := map[int64]string{}
	refs, err := st.Pool.Query(ctx, `select id, reference from orders where delivery_platform_id is not null and company_id = $1`, empresa)
	if err != nil {
		t.Fatal(err)
	}
	for refs.Next() {
		var id int64
		var ref string
		if err := refs.Scan(&id, &ref); err != nil {
			t.Fatalf("un pedido aceptado sin turno quedó sin referencia: %v", err)
		}
		antes[id] = ref
	}
	refs.Close()

	// SE ABRE EL TURNO POR EL CAMINO REAL, no insertando la fila: lo que este caso prueba es que
	// `OpenSession` reclama los huérfanos, y un insert directo se saltaría justo eso.
	//
	// La caja es la de ESTA empresa. Antes se tomaba «la primera principal» por el pool del owner,
	// que salta RLS, y el turno se abría en la caja de otra empresa; con sucursales (0076) los
	// huérfanos se reclaman por la sucursal de la caja, y ese cruce dejó de pasar desapercibido.
	var principal int64
	if err := st.Pool.QueryRow(ctxT,
		`insert into cash_registers (company_id, name, is_primary) values ($1, 'Caja', true) returning id`,
		empresa).Scan(&principal); err != nil {
		t.Fatalf("caja principal: %v", err)
	}
	vista, err := app.NewBackofficeService(st, clock).OpenSession(ctxT, principal, app.AperturaCmd{}, usuario)
	if err != nil {
		t.Fatalf("abrir turno: %v", err)
	}
	sesion := vista.ID

	filas, err := st.Pool.Query(ctx, `
		select id, daily_number, register_session_id, reference from orders
		 where delivery_platform_id is not null and company_id = $1 order by id`, empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer filas.Close()
	reclamados := 0
	for filas.Next() {
		var id int64
		var num int32
		var ses *int64
		var ref string
		if err := filas.Scan(&id, &num, &ses, &ref); err != nil {
			t.Fatal(err)
		}
		if ses == nil || *ses != sesion {
			t.Fatalf("un pedido quedó sin reclamar por el turno: sesión = %v", ses)
		}
		if num != 0 {
			t.Fatalf("reclamar le dio el número %d: el número por turno ya no se reparte", num)
		}
		if ref != antes[id] {
			t.Fatalf("reclamar cambió la referencia %q → %q: el cliente ya la tiene", antes[id], ref)
		}
		reclamados++
	}
	if reclamados != 2 {
		t.Fatalf("se reclamaron %d pedidos y deberían ser 2", reclamados)
	}
}

// EL WEBHOOK BAJO EL ROL DE LA APLICACIÓN, que es como corre producción.
//
// Todo lo demás de este archivo usa `newTestStore`, que conecta como OWNER y por lo tanto SALTA
// RLS. En producción la API se conecta como `gatobobah_app` —`config.Validate` lo exige— y ahí las
// políticas sí aplican.
//
// `resolverTienda` corre por el pool SIN empresa fijada, a propósito: la empresa es el resultado.
// Pero la política `tenant_isolation` de `platform_connections` compara contra
// `current_setting('app.company_id', true)`, que sin tenant es NULL — y `company_id = NULL` nunca
// es verdadero. Bajo el rol de la aplicación, la consulta devuelve CERO filas.
//
// El síntoma no es un error: es un 401 a cada aviso. La plataforma reintenta siete veces, se rinde,
// cancela el pedido, y en el log solo queda «firma no autenticada». Nadie sospecha de RLS.
func TestElWebhookResuelveLaTiendaBajoElRolDeLaAplicacion(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const llave = "llave-bajo-el-rol-de-la-app"
	empresa := makeCompany(t, st, "empresa-rol-app")
	tiendaConLlave(t, st, empresa, "tienda-rol-app", llave)

	// EL MISMO servicio, pero con el store del rol de aplicación: es el único cambio.
	appSt := appRoleStore(t)
	svc := app.NewPedidosDePlataformaService(appSt,
		fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(detalleDeUnPedido)}}}, signingKeyCipher,
		"sandbox", clock)

	cuerpo := avisoDePedido("evt-rol-app", "tienda-rol-app")
	_, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
	})
	if errors.Is(err, domain.ErrFirmaInvalida) {
		t.Fatal("bajo el rol de la aplicación el aviso se rechazó como NO AUTENTICADO: " +
			"RLS bloqueó la consulta que resuelve la tienda, así que no hubo ninguna candidata " +
			"contra la cual verificar la firma. En producción NINGÚN pedido entraría, y el log " +
			"solo diría «firma no autenticada»")
	}
	if err != nil {
		t.Fatalf("recibir bajo el rol de la aplicación: %v", err)
	}
}

// UN AVISO DE OTRA EMPRESA NO SE PUEDE CONFUNDIR CON UNO REPETIDO.
//
// `platform_webhook_events` nació con `unique (event_id)` GLOBAL, con el argumento de que el
// identificador lo genera la plataforma y es único en su universo. Bajo RLS ese argumento se
// derrumba: la fila de OTRA empresa es invisible, así que el `on conflict do nothing` no devuelve
// ninguna fila, el servicio lee ese `ErrNoRows` como «ya lo procesamos» y contesta 200.
//
// La plataforma entonces NO reintenta, y el pedido se pierde **sin una sola línea de error**. Es el
// peor modo de fallo del sistema: el cliente espera comida que nadie está preparando y el log está
// limpio.
func TestUnAvisoRepetidoDeOtraEmpresaNoSeTraga(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const llaveA = "llave-de-la-empresa-a-colision"
	const llaveB = "llave-de-la-empresa-b-colision"
	a := makeCompany(t, st, "colision-a")
	b := makeCompany(t, st, "colision-b")
	conexionA := tiendaConLlave(t, st, a, "tienda-de-a", llaveA)
	conexionB := tiendaConLlave(t, st, b, "tienda-de-b", llaveB)
	svc := servicioDePedidos(st)

	// EL MISMO `event_id` para las dos. La plataforma no lo haría, pero el argumento del único
	// global era justamente que no puede pasar — y si el resolutor se equivocara de empresa, sí.
	const mismoID = "evt-que-choca"

	cuerpoA := avisoDePedido(mismoID, "tienda-de-a")
	if _, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpoA, Firma: domain.FirmarParaPrueba(cuerpoA, llaveA), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("el aviso de A no entró: %v", err)
	}

	cuerpoB := avisoDePedido(mismoID, "tienda-de-b")
	if _, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpoB, Firma: domain.FirmarParaPrueba(cuerpoB, llaveB), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("el aviso de B no entró: %v", err)
	}

	contar := func(conexion int64) int {
		var n int
		if err := st.Pool.QueryRow(ctx,
			`select count(*) from platform_incoming_orders where connection_id = $1`, conexion).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := contar(conexionA); got != 1 {
		t.Fatalf("la empresa A tiene %d pedidos y debería tener 1", got)
	}
	if got := contar(conexionB); got != 1 {
		t.Fatalf("EL PEDIDO DE LA EMPRESA B SE PERDIÓ (tiene %d): su aviso chocó con el de A, que es "+
			"invisible bajo RLS, el servicio lo leyó como «ya procesado» y contestó 200. La "+
			"plataforma no reintenta y nadie se entera: el log queda limpio", got)
	}
}

// CUANDO MÁS DE UNA CANDIDATA VALIDA LA FIRMA, EL AVISO SE RECHAZA.
//
// El diseño dice que «cuando hay varias candidatas, decide la firma», y eso solo es cierto si las
// llaves difieren. Con UNA sola aplicación de la plataforma —que es el despliegue de hoy— la llave
// de firma es un atributo de esa aplicación, no de la empresa: dos empresas capturan la MISMA del
// mismo tablero.
//
// Ahí la firma deja de desempatar y quien se lleva el pedido lo decide el orden físico del heap,
// que cambia con un VACUUM. El pedido y su dinero entran a la empresa equivocada sin que nada
// falle, y el corte de esa empresa suma una venta ajena.
//
// Rechazar es lo correcto: una ambigüedad no se arregla reintentando, y elegir a ciegas es peor
// que no elegir.
func TestDosCandidatasConLaMismaLlaveSeRechazan(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const laMisma = "la-misma-llave-de-la-misma-app"
	const tienda = "tienda-de-demostracion-compartida"
	a := makeCompany(t, st, "ambigua-a")
	b := makeCompany(t, st, "ambigua-b")
	tiendaConLlave(t, st, a, tienda, laMisma)
	tiendaConLlave(t, st, b, tienda, laMisma)
	svc := servicioDePedidos(st)

	cuerpo := avisoDePedido("evt-ambiguo", tienda)
	_, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, laMisma), Ambiente: "sandbox",
	})
	if err == nil {
		t.Fatal("el aviso entró aunque DOS empresas validan su firma: se lo quedó la que Postgres " +
			"devolvió primero, y ese orden cambia con un VACUUM. El pedido y su dinero caen en la " +
			"empresa equivocada sin que nada falle")
	}

	var pedidos int
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_incoming_orders`).Scan(&pedidos); err != nil {
		t.Fatal(err)
	}
	if pedidos != 0 {
		t.Fatalf("se registraron %d pedidos de un aviso ambiguo", pedidos)
	}
}

// LA LLAVE SE CAPTURA Y SE CAMBIA SIN DEJAR DE RECIBIR PEDIDOS.
//
// Lo que se prueba es la FIRMA, no las filas: que la llave guardada sea la que valida. Una llave
// que se guarda distinta de como se pegó, o una rotación que tira la vieja antes de tiempo, dejan
// la tienda sin pedidos sin que nada falle — la plataforma reintenta, se rinde, y el cliente
// espera.
//
// Corre bajo gatobobah_app: el grant de update que la rotación necesita solo falla con RLS puesto.
func TestLaLlaveDeFirmaSeCapturaYSeCambiaSinPerderAvisos(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, st, "empresa-llave")
	otra := makeCompany(t, st, "empresa-llave-ajena")
	_, plataforma := tiendaSinLlave(t, st, empresa, "tienda-llave")
	plataformaAjena := platformID(t, st, otra, "Uber Eats")

	appSt := appRoleStore(t)
	svc := servicioDePedidos(appSt)
	ctxT, soltar, err := appSt.AcquireTenant(ctx, empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar()

	const vieja = "whsec_la-llave-de-antes-0001"
	const nueva = "whsec_la-llave-de-ahora-0002"
	n := 0
	entra := func(llave string) error {
		n++
		cuerpo, _ := json.Marshal(map[string]any{
			"event_type": "prueba.de.llave", "event_id": "evt-llave-" + itoa(n),
			"meta": map[string]any{"user_id": "tienda-llave"},
		})
		_, err := svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
			Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
		})
		return err
	}
	estado := func() app.EstadoDeLlave {
		t.Helper()
		e, err := svc.EstadoDeLlave(ctxT, plataforma)
		if err != nil {
			t.Fatalf("leer el estado de la llave: %v", err)
		}
		return e
	}

	if e := estado(); e.Configurada {
		t.Fatalf("una tienda recién conectada ya dice tener llave: %+v", e)
	}

	// Una corta es un dedazo, y se rechaza como 400 antes de llegar al `check`.
	if err := svc.GuardarLlave(ctxT, empresa, plataforma, "corta"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("una llave corta dio %v; se esperaba ErrValidation", err)
	}

	// Pegada con el salto de línea del portapapeles: se guarda SIN él, o no valida ninguna firma.
	if err := svc.GuardarLlave(ctxT, empresa, plataforma, vieja+"\n"); err != nil {
		t.Fatalf("guardar la primera llave: %v", err)
	}
	if e := estado(); !e.Configurada || e.Rotando {
		t.Fatalf("tras la primera captura el estado es %+v", e)
	}
	if err := entra(vieja); err != nil {
		t.Fatalf("un aviso firmado con la llave recién capturada no entró: %v", err)
	}

	// Volver a pegar la misma no es un cambio de llave, y no debe dejar la vieja de secundaria.
	if err := svc.GuardarLlave(ctxT, empresa, plataforma, vieja); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("guardar la misma llave dos veces dio %v; se esperaba ErrValidation", err)
	}

	// CAMBIARLA DEJA LAS DOS VÁLIDAS: la plataforma tarda en empezar a firmar con la nueva, y los
	// avisos que ya venían en camino se firmaron con la vieja.
	if err := svc.GuardarLlave(ctxT, empresa, plataforma, nueva); err != nil {
		t.Fatalf("cambiar la llave: %v", err)
	}
	if e := estado(); !e.Configurada || !e.Rotando || e.RotadaEn == nil {
		t.Fatalf("a media rotación el estado es %+v", e)
	}
	if err := entra(vieja); err != nil {
		t.Fatalf("a media rotación la llave vieja ya no valida, y los avisos en camino se pierden: %v", err)
	}
	if err := entra(nueva); err != nil {
		t.Fatalf("a media rotación la llave nueva no valida: %v", err)
	}

	// Retirar la anterior la invalida de verdad: una llave filtrada que se «cambia» y sigue
	// firmando no se cambió.
	if err := svc.RetirarLlaveAnterior(ctxT, plataforma); err != nil {
		t.Fatalf("retirar la llave anterior: %v", err)
	}
	if e := estado(); e.Rotando {
		t.Fatalf("tras retirar la anterior sigue rotando: %+v", e)
	}
	if err := entra(vieja); !errors.Is(err, domain.ErrFirmaInvalida) {
		t.Fatalf("la llave retirada sigue firmando: %v", err)
	}
	if err := entra(nueva); err != nil {
		t.Fatalf("la llave vigente dejó de validar al retirar la anterior: %v", err)
	}

	// EL ESTADO NUNCA TRAE LA LLAVE: lo que se puede volver a leer desde la pantalla se filtra por
	// una captura de pantalla.
	crudo, _ := json.Marshal(estado())
	if strings.Contains(string(crudo), "whsec_") {
		t.Fatalf("el estado de la llave expone la llave: %s", crudo)
	}

	// La plataforma de OTRA empresa no se puede configurar desde ésta, ni se ve su estado.
	if err := svc.GuardarLlave(ctxT, empresa, plataformaAjena, "whsec_una-llave-para-la-ajena"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("guardar la llave en la plataforma de otra empresa dio %v; se esperaba ErrValidation", err)
	}
	if e, err := svc.EstadoDeLlave(ctxT, plataformaAjena); err != nil || e.Configurada {
		t.Fatalf("el estado de la plataforma ajena = %+v, %v", e, err)
	}
	if err := svc.RetirarLlaveAnterior(ctxT, plataformaAjena); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("retirar la llave de la plataforma ajena dio %v; se esperaba ErrNotFound", err)
	}
}

// UN PEDIDO QUE ENTRA SUENA EN LAS TABLETAS DE SU EMPRESA, Y SOLO EN ÉSAS.
//
// Sin el evento, la tableta se entera en la siguiente consulta —hasta 30 s después— de un pedido
// que tiene 90 s antes de que la plataforma llame al local. Y el broker reparte por empresa: un
// evento publicado con la empresa equivocada le suena la alarma a otro negocio con un pedido que no
// puede ver.
func TestUnPedidoRecibidoAvisaASuEmpresa(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	const llave = "llave-para-el-evento-en-vivo"
	empresa := makeCompany(t, st, "empresa-evento")
	otra := makeCompany(t, st, "empresa-evento-ajena")
	tiendaConLlave(t, st, empresa, "tienda-evento", llave)

	broker := realtime.NewBroker()
	suyo, soltarSuyo := broker.Subscribe(empresa)
	defer soltarSuyo()
	ajeno, soltarAjeno := broker.Subscribe(otra)
	defer soltarAjeno()

	jm := auth.NewManager(secretoDelNegocioEnPruebas, nil)
	h := httpapi.NewHandlers(httpapi.Deps{
		Cfg: uberSandboxConfig, JWT: jm, Broker: broker,
		PedidosPlataforma: servicioDePedidos(st),
	})
	r := httpapi.Router(config.Config{}, jm, h, st)
	pegar := func(cuerpo []byte) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/uber-eats", bytes.NewReader(cuerpo))
		req.Header.Set("X-Uber-Signature", domain.FirmarParaPrueba(cuerpo, llave))
		req.Header.Set("X-Environment", "sandbox")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	recibidos := func(ch <-chan realtime.Event) (n int) {
		for {
			select {
			case ev := <-ch:
				if ev.Type == "platform.order.received" {
					n++
				}
			default:
				return n
			}
		}
	}

	aviso := avisoDePedido("evt-en-vivo", "tienda-evento")
	if code := pegar(aviso); code != http.StatusOK {
		t.Fatalf("el aviso respondió %d", code)
	}
	if n := recibidos(suyo); n != 1 {
		t.Fatalf("la empresa del pedido recibió %d eventos; se esperaba 1", n)
	}
	if n := recibidos(ajeno); n != 0 {
		t.Fatalf("OTRA empresa recibió %d eventos de un pedido que no es suyo", n)
	}

	// El reintento de la plataforma no vuelve a sonar: el pedido ya estaba en la tableta.
	if code := pegar(aviso); code != http.StatusOK {
		t.Fatalf("el reintento respondió %d", code)
	}
	// Otro aviso del MISMO pedido (la plataforma no garantiza un solo aviso por pedido).
	if code := pegar(avisoDePedido("evt-en-vivo-otra-vez", "tienda-evento")); code != http.StatusOK {
		t.Fatalf("el segundo aviso del mismo pedido respondió %d", code)
	}
	// Un aviso que no es de pedido nuevo tampoco suena.
	otroTipo, _ := json.Marshal(map[string]any{
		"event_type": "store.provisioned", "event_id": "evt-no-es-pedido",
		"meta": map[string]any{"user_id": "tienda-evento"},
	})
	if code := pegar(otroTipo); code != http.StatusOK {
		t.Fatalf("el aviso de otro tipo respondió %d", code)
	}
	if n := recibidos(suyo); n != 0 {
		t.Fatalf("sonaron %d eventos de más: reintento, aviso repetido del pedido u otro tipo", n)
	}
}

// detalleConOpcionesAnidadas tiene la forma del primer pedido real de la plataforma de punta a
// punta: un platillo con dos opciones y otro con una opción repetida y otra que trae su propia
// opción. El precio del platillo YA incluye sus opciones (100 = 75 + 25 de «Grande").
const detalleConOpcionesAnidadas = `{
  "id":"ped-anidado","display_id":"N3S7","placed_at":"2026-12-10T18:04:00Z","type":"DELIVERY",
  "eater":{"first_name":"Ana"},
  "payment":{"charges":{"total":{"amount":24900}}},
  "cart":{"items":[
    {"id":"taro","title":"Bubble tea Taro","quantity":1,"price":{"unit_price":{"amount":10000}},
     "selected_modifier_groups":[
       {"selected_items":[{"id":"grande","title":"Grande","quantity":1,"price":{"unit_price":{"amount":2500}}}]},
       {"selected_items":[{"id":"az50","title":"50%","quantity":1,"price":{"unit_price":{"amount":0}}}]}]},
    {"id":"alitas","title":"Alitas 6 pzas","quantity":1,"price":{"unit_price":{"amount":14900}},
     "selected_modifier_groups":[
       {"selected_items":[
         {"id":"bufalo","title":"Búfalo","quantity":2,"price":{"unit_price":{"amount":0}}},
         {"id":"bbq","title":"BBQ","quantity":1,"price":{"unit_price":{"amount":0}}}]},
       {"selected_items":[
         {"id":"chico","title":"Bubble tea chico","quantity":1,"price":{"unit_price":{"amount":2000}},
          "selected_modifier_groups":[
            {"selected_items":[{"id":"az25","title":"25%","quantity":1,"price":{"unit_price":{"amount":0}}}]}]}]}]}]}}`

// LAS OPCIONES DE UN PEDIDO DE PLATAFORMA LLEGAN COMPLETAS A LA TARJETA Y A COCINA.
//
// El primer pedido real destapó dos huecos: la tarjeta por aceptar mostraba el primer platillo sin
// ninguna opción, y al aceptar la nota del renglón (lo que pintan «En preparación» y la comanda)
// perdía la opción de una opción. El total no cambia: el precio del platillo ya incluye las suyas.
func TestPlatformOrderOptionsReachTheCardAndTheKitchenComplete(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const llave = "llave-para-opciones-anidadas"
	empresa := makeCompany(t, st, "empresa-anidadas")
	usuario := makeUserIn(t, st, empresa, "cajera-anidadas", "cajero")
	tiendaConLlave(t, st, empresa, "tienda-anidadas", llave)
	clientes := fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(detalleConOpcionesAnidadas)}}}
	// El aviso entra como en los demás tests; lo que ve y acepta la tableta va como la API, bajo RLS.
	webhook := app.NewPedidosDePlataformaService(st, clientes, signingKeyCipher, "sandbox", clock)
	appSt := appRoleStore(t)
	svc := app.NewPedidosDePlataformaService(appSt, clientes, signingKeyCipher, "sandbox", clock)

	cuerpo := avisoDePedido("evt-anidadas", "tienda-anidadas")
	if _, err := webhook.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("recibir: %v", err)
	}

	ctxT, soltar, err := appSt.AcquireTenant(ctx, empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar()

	pendientes, err := svc.Pendientes(ctxT)
	if err != nil || len(pendientes) != 1 {
		t.Fatalf("pendientes = %d, err = %v", len(pendientes), err)
	}
	lineas := pendientes[0].Lines
	if len(lineas) != 2 {
		t.Fatalf("el pedido trae 2 platillos y la tarjeta tiene %d", len(lineas))
	}
	if len(lineas[0].Options) != 2 {
		t.Fatalf("la tarjeta por aceptar muestra el Taro con %d opciones; el cliente eligió Grande y 50%%", len(lineas[0].Options))
	}
	if o := lineas[1].Options; len(o) != 3 || len(o[2].Options) != 1 || o[2].Options[0].ExternalName != "25%" {
		t.Fatalf("la tarjeta por aceptar perdió la opción anidada de las alitas: %+v", o)
	}

	vista, err := svc.Aceptar(ctxT, pendientes[0].ID, usuario)
	if err != nil {
		t.Fatalf("aceptar: %v", err)
	}
	var total string
	if err := st.Pool.QueryRow(ctx, `select total::text from orders where id = $1`, vista.ID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != "249.00" {
		t.Fatalf("total = %s: la plataforma cobró 249.00 y el precio del platillo ya incluye sus opciones", total)
	}
	rows, err := st.Pool.Query(ctx, `select product_name, coalesce(notes, '') from order_lines where order_id = $1 order by id`, vista.ID)
	if err != nil {
		t.Fatal(err)
	}
	notas := map[string]string{}
	for rows.Next() {
		var nombre, nota string
		if err := rows.Scan(&nombre, &nota); err != nil {
			t.Fatal(err)
		}
		notas[nombre] = nota
	}
	rows.Close()
	if got, want := notas["Bubble tea Taro"], "Grande (+$25.00) · 50%"; got != want {
		t.Fatalf("la comanda del Taro dice %q, quería %q", got, want)
	}
	if got, want := notas["Alitas 6 pzas"], "2× Búfalo · BBQ · Bubble tea chico (25%) (+$20.00)"; got != want {
		t.Fatalf("la comanda de las alitas dice %q, quería %q: cocina no sabe cuánta azúcar lleva el bubble tea", got, want)
	}
}

const detalleConInstruccion = `{
  "id":"ped-instr","display_id":"35A34","placed_at":"2026-09-17T18:04:00Z","type":"DELIVERY",
  "eater":{"first_name":"Ana"},
  "payment":{"charges":{"total":{"amount":14000}}},
  "cart":{"items":[
    {"id":"taro","title":"Bubble tea Taro","quantity":1,"special_instructions":"sin popote",
     "price":{"unit_price":{"amount":11000}},
     "selected_modifier_groups":[{"selected_items":[{"id":"med","title":"Mediano","quantity":1,"price":{"unit_price":{"amount":0}}}]}]},
    {"id":"agua","title":"Agua natural","quantity":1,"price":{"unit_price":{"amount":3000}}}]}}`

// LA INSTRUCCIÓN ESPECIAL DE UN PLATILLO («sin popote») LLEGA A LA TARJETA, A «EN PREPARACIÓN» Y A
// LA COMANDA, y el tablero trae el número que el cliente ve en Uber. Antes la instrucción se perdía
// en silencio y las tarjetas solo mostraban el folio interno.
func TestPlatformOrderInstructionAndCustomerNumberReachTheBoard(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()

	const llave = "llave-para-instrucciones"
	empresa := makeCompany(t, st, "empresa-instrucciones")
	usuario := makeUserIn(t, st, empresa, "cajera-instrucciones", "cajero")
	tiendaConLlave(t, st, empresa, "tienda-instrucciones", llave)
	clientes := fixedClients{deciders: map[string]app.DecisorDePedidos{"Uber Eats": &decisorFalso{detalle: []byte(detalleConInstruccion)}}}
	webhook := app.NewPedidosDePlataformaService(st, clientes, signingKeyCipher, "sandbox", clock)
	appSt := appRoleStore(t)
	svc := app.NewPedidosDePlataformaService(appSt, clientes, signingKeyCipher, "sandbox", clock)

	cuerpo := avisoDePedido("evt-instrucciones", "tienda-instrucciones")
	if _, err := webhook.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{
		Crudo: cuerpo, Firma: domain.FirmarParaPrueba(cuerpo, llave), Ambiente: "sandbox",
	}); err != nil {
		t.Fatalf("recibir: %v", err)
	}
	ctxT, soltar, err := appSt.AcquireTenant(ctx, empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer soltar()

	pendientes, err := svc.Pendientes(ctxT)
	if err != nil || len(pendientes) != 1 {
		t.Fatalf("pendientes = %d, err = %v", len(pendientes), err)
	}
	if got := pendientes[0].Lines[0].Instruction; got != "sin popote" {
		t.Fatalf("la tarjeta por aceptar no trae la instrucción del cliente: %q", got)
	}
	if got := pendientes[0].Lines[1].Instruction; got != "" {
		t.Fatalf("el agua no pidió nada y trae %q", got)
	}

	vista, err := svc.Aceptar(ctxT, pendientes[0].ID, usuario)
	if err != nil {
		t.Fatalf("aceptar: %v", err)
	}
	var nota string
	if err := st.Pool.QueryRow(ctx, `select coalesce(notes, '') from order_lines where order_id = $1 and product_name = 'Bubble tea Taro'`, vista.ID).Scan(&nota); err != nil {
		t.Fatal(err)
	}
	if want := "Mediano · Nota: sin popote"; nota != want {
		t.Fatalf("la comanda dice %q, quería %q: cocina no ve la instrucción", nota, want)
	}

	tablero, err := app.NewOrdersService(appSt, clock).Board(ctxT)
	if err != nil {
		t.Fatal(err)
	}
	var visto bool
	for _, o := range tablero {
		if o.ID == vista.ID {
			visto = true
			if o.PlatformDisplayID != "35A34" || o.PlatformName != "Uber Eats" {
				t.Fatalf("el tablero muestra %q / %q; el cliente ve «35A34» en Uber Eats", o.PlatformDisplayID, o.PlatformName)
			}
		}
	}
	if !visto {
		t.Fatal("el pedido aceptado no está en el tablero")
	}
}

// EL AVISO DE TIENDA REAL DE UBER NO TRAE event_id NI meta: la tienda viene en la raíz. Se rechazaba
// con 400 «sin tienda»; ahora autentica con la misma firma, queda registrado una sola vez (la llave
// de idempotencia es el hash del cuerpo) y no hace nada más.
func TestStoreNoticeWithRootStoreAndNoEventIDAuthenticatesAndIsIdempotent(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	const llave = "llave-del-aviso-de-tienda"
	const tienda = "7f3c1e52-9a4b-4d1e-8c2a-0b6d5e4f3a21"
	empresa := makeCompany(t, st, "empresa-aviso-tienda")
	tiendaConLlave(t, st, empresa, tienda, llave)
	svc := servicioDePedidos(st)
	cuerpo := func(tipo string) []byte {
		b, _ := json.Marshal(map[string]any{
			"store_id": tienda, "event_type": tipo, "partner_store_id": "",
			"resource_href": "https://api.uber.com/v1/eats/stores/" + tienda + "/pos_data", "perform_refresh_menu": false,
		})
		return b
	}
	recibir := func(b []byte, firma string) (app.AvisoRecibido, error) {
		return svc.RecibirAviso(ctx, "Uber Eats", app.AvisoEntrante{Crudo: b, Firma: firma, Ambiente: "sandbox"})
	}

	for _, tipo := range []string{"store.provisioned", "store.deprovisioned", "store.status.changed"} {
		b := cuerpo(tipo)
		r, err := recibir(b, domain.FirmarParaPrueba(b, llave))
		if err != nil || !r.Authenticated || r.Duplicate || r.PedidoNuevo {
			t.Fatalf("%s: err=%v recibido=%+v; debía autenticar, registrarse y no hacer nada más", tipo, err, r)
		}
		// Solo el cambio de estado manda a las tabletas a volver a preguntar (spec 115).
		if r.StoreStatusChanged != (tipo == "store.status.changed") {
			t.Fatalf("%s: StoreStatusChanged = %v", tipo, r.StoreStatusChanged)
		}
		if r, err = recibir(b, domain.FirmarParaPrueba(b, llave)); err != nil || !r.Duplicate || r.StoreStatusChanged {
			t.Fatalf("%s: el mismo aviso otra vez: err=%v duplicado=%v cambio=%v", tipo, err, r.Duplicate, r.StoreStatusChanged)
		}
	}
	var n int
	if err := st.Pool.QueryRow(ctx, `select count(*) from platform_webhook_events where company_id = $1`, empresa).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("hay %d avisos registrados; se esperaban 3 (uno por tipo, sin duplicar el reintento)", n)
	}

	// Sin firma válida no entra, aunque traiga la tienda en la raíz.
	b := cuerpo("store.provisioned")
	if _, err := recibir(b, domain.FirmarParaPrueba(b, "otra-llave-cualquiera")); !errors.Is(err, domain.ErrFirmaInvalida) {
		t.Fatalf("firma ajena: %v; debía ser ErrFirmaInvalida", err)
	}

	// La excepción es SOLO de los avisos de tienda: un pedido sin event_id sigue rechazado.
	p, _ := json.Marshal(map[string]any{"store_id": tienda, "event_type": "orders.notification", "meta": map[string]any{"resource_id": "ped-1"}})
	if _, err := recibir(p, domain.FirmarParaPrueba(p, llave)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("pedido sin event_id: %v; debía seguir siendo ErrValidation", err)
	}
}

// El aviso de cambio de estado como lo documenta Uber (spec 115): con event_id y la tienda en
// `meta.store_id`. Es «delgado» —meta.status siempre vale "pos"—, así que el POS no lee el estado del
// aviso: solo sabe que cambió y de qué conexión, para descartar la lectura guardada y avisar.
func TestTheDocumentedStoreStatusNoticeMarksItsConnection(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	const llave = "llave-estado-115"
	const tienda = "bd1ed236-ee79-11ed-a05b-0242ac120003"
	empresa := makeCompany(t, st, "empresa-estado-115")
	conexion := tiendaConLlave(t, st, empresa, tienda, llave)
	b, _ := json.Marshal(map[string]any{
		"event_id": "3a9c57e8-f9b5-5efb-8cbd-8b29b10d5979", "event_type": "store.status.changed", "event_time": 1700000000000,
		"resource_href": "https://api.uber.com/v1/delivery/store/" + tienda + "/status",
		"meta":          map[string]any{"user_id": tienda, "store_id": tienda, "status": "pos", "integrator_store_id": "mypos-downtown-42"},
	})
	r, err := servicioDePedidos(st).RecibirAviso(context.Background(), "Uber Eats",
		app.AvisoEntrante{Crudo: b, Firma: domain.FirmarParaPrueba(b, llave), Ambiente: "sandbox"})
	if err != nil || !r.StoreStatusChanged || r.Conexion != conexion || r.Empresa != empresa || r.Cambio {
		t.Fatalf("err=%v recibido=%+v; debía marcar el cambio de la conexión %d sin tocar «por aceptar»", err, r, conexion)
	}
}
