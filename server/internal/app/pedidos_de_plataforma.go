package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/logging"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/secrets"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// DecisorDePedidos es lo que el servicio necesita de una plataforma para recibir y decidir.
//
// Interfaz de una sola implementación, igual que LectorDeMenu y por la misma razón que no es
// abstracción especulativa: **acota por tipo lo que el servicio puede pedirle a la plataforma**.
// Aquí el recorte importa más, porque este paquete sí tiene permitido escribir: si mañana alguien
// agrega al cliente de Uber un método que toque el menú, el servicio sigue sin poder llamarlo.
type DecisorDePedidos interface {
	TraerDetalleDePedido(ctx context.Context, liga string) ([]byte, error)
	// La tienda (external_store_id) va en cada decisión: DiDi confirma con el token de ESA tienda.
	AceptarPedido(ctx context.Context, tienda, pedidoID, referenciaPropia string) error
	RechazarPedido(ctx context.Context, tienda, pedidoID, motivo, explicacion string) error
	ClaseDeFallo(err error) domain.ClaseDeFallo
	// MarkReady le avisa a la plataforma que el pedido está listo para recoger (spec 109).
	// domain.ErrPlatformFeatureUnsupported si la plataforma no lo ofrece desde aquí;
	// domain.ErrPlatformRejectedPermanently si reintentar no lo arregla.
	MarkReady(ctx context.Context, store, orderID string) error
	// FetchTracking devuelve el detalle crudo del pedido para seguir la entrega, o
	// domain.ErrPlatformFeatureUnsupported.
	FetchTracking(ctx context.Context, store, orderID string) ([]byte, error)
	// CancelOrder cancela en la plataforma un pedido ya aceptado (spec 114). code y details son los
	// de domain.UberCancelReason. domain.ErrPlatformCancelRefused si allá ya no se puede;
	// domain.ErrPlatformFeatureUnsupported si la plataforma no lo ofrece desde aquí.
	CancelOrder(ctx context.Context, store, orderID, code, details string) error
}

// ScheduleReader lo cumple la plataforma que manda la hora de un pedido programado aparte de su
// detalle. Hoy solo Uber; DiDi no lo cumple y sus pedidos entran como siempre.
type ScheduleReader interface {
	FetchSchedule(ctx context.Context, orderID string) ([]byte, error)
}

// AvisoEntrante es lo que la puerta pública entrega al servicio: los bytes crudos y sus cabeceras.
// El servicio decide si son auténticos; el handler no interpreta nada antes.
type AvisoEntrante struct {
	Crudo    []byte
	Firma    string
	Ambiente string
}

// PedidosDePlataformaService recibe los pedidos y los deja listos para que alguien decida.
type PedidosDePlataformaService struct {
	store *store.Store
	// clients entrega el decisor de la empresa del contexto, armado con SUS credenciales: con uno
	// solo para todo el sistema, la empresa B aceptaría pedidos con la aplicación de la A.
	clients PlatformClients
	// cipher guarda la llave de firma: un respaldo de la base no debe servir para firmar avisos.
	cipher Cipher
	// ambiente es "sandbox" o "production", el de ESTE sistema. Un aviso que declara otro se
	// rechaza: procesarlo mezclaría un pedido real con datos de prueba.
	ambiente string
	// plazo es cuánto da la plataforma para decidir. Va como constante del servicio y no como
	// variable de entorno: lo fija la plataforma, no la configuración de este sistema.
	plazo time.Duration
	ahora func() time.Time
	// simulated: solo desarrollo (SimulateDecisions).
	simulated bool

	// La aceptación automática de DiDi (spec 105) corre después de responder el aviso.
	auto autoAcceptor
	// cancelOrder cancela un pedido del POS que la plataforma canceló después de aceptado. Lo pone
	// main con OrdersService.CancelarConDevolucion (WithOrderCanceller).
	cancelOrder func(ctx context.Context, cmd CancelacionCmd) error
}

// PlazoParaDecidir: la plataforma cancela sola a los 11.5 minutos, y a los 90 segundos sin
// respuesta llama por teléfono al local. Se descuenta un margen para que el reloj de la pantalla no
// prometa tiempo que ya no existe.
const PlazoParaDecidir = 11*time.Minute + 30*time.Second

// decisionTimeout acota cuánto espera la confirmación de la plataforma con la transacción del
// pedido abierta: más que eso es una plataforma caída, y el pedido sigue pendiente para reintentar.
const decisionTimeout = 10 * time.Second

func NewPedidosDePlataformaService(s *store.Store, clients PlatformClients, c Cipher, ambiente string, now func() time.Time) *PedidosDePlataformaService {
	if now == nil {
		now = time.Now
	}
	return &PedidosDePlataformaService{
		store: s, clients: clients, cipher: c, ambiente: ambiente,
		plazo: PlazoParaDecidir, ahora: now,
		auto: newAutoAcceptor(),
	}
}

// orderDeciderFor devuelve el decisor de la plataforma para la empresa del contexto, o por qué no hay.
func (s *PedidosDePlataformaService) orderDeciderFor(ctx context.Context, plataforma string) (DecisorDePedidos, error) {
	if s.simulated {
		return simulatedOrderDecider{}, nil
	}
	if s.clients == nil {
		return nil, fmt.Errorf("%w (%s)", domain.ErrPlataformaSinCredenciales, plataforma)
	}
	return s.clients.OrderDeciderFor(ctx, plataforma)
}

// EstadoDeLlave es lo que la pantalla puede saber de la llave de firma: si hay, no cuál es. Un
// secreto que se vuelve a leer desde la interfaz se filtra por una captura de pantalla, así que
// este tipo no tiene dónde llevarlo.
type EstadoDeLlave struct {
	Configurada bool `json:"configured"`
	// Rotando: la llave anterior sigue validando. Mientras nadie la retire se queda válida para
	// siempre, y RotadaEn es lo que deja ver desde cuándo.
	Rotando  bool       `json:"rotating"`
	RotadaEn *time.Time `json:"rotatedAt,omitempty"`
	// NeedsRecapture: hay llave pero este ambiente no la puede leer (un respaldo de otro ambiente).
	// Mientras siga así, ningún aviso de esta empresa valida.
	NeedsRecapture bool `json:"needsRecapture"`
}

// EstadoDeLlave dice si la empresa ya capturó la llave de esa plataforma.
func (s *PedidosDePlataformaService) EstadoDeLlave(ctx context.Context, plataforma int16) (EstadoDeLlave, error) {
	fila, err := s.store.QC(ctx).GetWebhookKeyState(ctx, plataforma)
	if errors.Is(err, pgx.ErrNoRows) {
		return EstadoDeLlave{}, nil
	}
	if err != nil {
		return EstadoDeLlave{}, fmt.Errorf("leer el estado de la llave: %w", err)
	}
	e := EstadoDeLlave{Configurada: fila.Configurada, Rotando: fila.Rotando}
	if fila.RotatedAt.Valid {
		e.RotadaEn = &fila.RotatedAt.Time
	}
	if _, err := s.currentSigningKey(ctx, plataforma); errors.Is(err, secrets.ErrUnreadable) {
		e.NeedsRecapture = true
	}
	return e, nil
}

// currentSigningKey descifra la primaria. ErrNoRows si no hay; secrets.ErrUnreadable si es de otro
// ambiente.
func (s *PedidosDePlataformaService) currentSigningKey(ctx context.Context, plataforma int16) (string, error) {
	fila, err := s.store.QC(ctx).GetWebhookKeyPrimary(ctx, plataforma)
	if err != nil {
		return "", err
	}
	empresa, err := sessionCompanyFor(ctx, fila.CompanyID)
	if err != nil {
		return "", err
	}
	claro, err := s.cipher.Decrypt(ctx, fila.KeyPrimaryEncrypted,
		domain.CredentialAAD(empresa, plataforma, domain.SecretSigningKey))
	return string(claro), err
}

// GuardarLlave captura la llave de firma o, si ya había una, la cambia.
//
// CAMBIARLA NO TIRA LA ANTERIOR: la deja de secundaria y las dos validan. La plataforma no empieza
// a firmar con la nueva en el mismo instante en que alguien la pega aquí, y los avisos que ya
// venían en camino traen la firma vieja; tirarla de golpe los rechaza, y un aviso rechazado es un
// pedido que no entra. La anterior se retira aparte, con RetirarLlaveAnterior.
//
// `empresa` entra explícita porque es la AAD con la que se cifra; es la del usuario que captura.
func (s *PedidosDePlataformaService) GuardarLlave(ctx context.Context, empresa int64, plataforma int16, llave string) error {
	llave, err := domain.NormalizarLlaveDeFirma(llave)
	if err != nil {
		return err
	}
	// «Es la misma» se compara aquí, en claro: la base ya no puede, porque dos cifrados del mismo
	// valor salen distintos. Una vigente ilegible (de otro ambiente) no es «la misma»: se reemplaza.
	current, err := s.currentSigningKey(ctx, plataforma)
	switch {
	case err == nil && current == llave:
		return fmt.Errorf("%w: es la misma llave que ya está guardada", domain.ErrValidation)
	case err != nil && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, secrets.ErrUnreadable):
		return fmt.Errorf("leer la llave current: %w", err)
	}
	ciphertext, err := s.cipher.Encrypt(ctx, []byte(llave), domain.CredentialAAD(empresa, plataforma, domain.SecretSigningKey))
	if err != nil {
		return keyServiceError(ctx, "cifrar la llave de firma", err)
	}
	q := s.store.QC(ctx)
	// Primero se intenta rotar: si ya hay llave, es un cambio. Si no la hay, no toca ninguna fila y
	// es la primera captura. En ese orden no hace falta leer antes de escribir.
	filas, err := q.RotateWebhookKey(ctx, db.RotateWebhookKeyParams{DeliveryPlatformID: plataforma, KeyPrimaryEncrypted: ciphertext})
	if err == nil && filas == 0 {
		err = q.UpsertWebhookKey(ctx, db.UpsertWebhookKeyParams{DeliveryPlatformID: plataforma, KeyPrimaryEncrypted: ciphertext})
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23503":
			// La FK compuesta: o la plataforma no existe, o es de otra empresa.
			return fmt.Errorf("%w: esa plataforma no existe para esta empresa", domain.ErrValidation)
		}
	}
	if err != nil {
		return fmt.Errorf("guardar la llave de firma: %w", err)
	}
	return nil
}

// RetirarLlaveAnterior termina el cambio de llave: la anterior deja de validar. Se hace cuando la
// plataforma ya firma con la nueva; antes, los avisos en camino se pierden.
func (s *PedidosDePlataformaService) RetirarLlaveAnterior(ctx context.Context, plataforma int16) error {
	filas, err := s.store.QC(ctx).FinishWebhookKeyRotation(ctx, plataforma)
	if err != nil {
		return fmt.Errorf("retirar la llave anterior: %w", err)
	}
	if filas == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// sobreDelAviso es lo poco que se lee del cuerpo ANTES de autenticarlo: lo justo para saber a quién
// preguntarle si el cuerpo es auténtico. Nada de esto se cree hasta que la firma valide.
type sobreDelAviso struct {
	EventType string `json:"event_type"`
	EventID   string `json:"event_id"`
	// EventTime en segundos Unix. Crudo y no numérico: el sobre se lee para TODOS los avisos, y un
	// campo estricto que no cuadrara (texto, decimales) rechazaría también los avisos de pedido.
	// Solo el aviso de entrega lo interpreta, y si no se entiende vale la hora de recepción.
	EventTime json.RawMessage `json:"event_time"`
	Meta      struct {
		StoreID    string `json:"user_id"`
		ResourceID string `json:"resource_id"`
		// Lo que trae `delivery.state_changed` (spec 111): la tienda en `store_id` —y a veces
		// nula—, el pedido en `order_id` y el estado del repartidor en `status`.
		DeliveryStoreID string `json:"store_id"`
		OrderID         string `json:"order_id"`
		Status          string `json:"status"`
	} `json:"meta"`
	ResourceHref string `json:"resource_href"`
	// StoreID en la raíz: así llegan los avisos de tienda (`store.*`), sin `meta` ni `event_id`
	// (medido el 2026-12-10 con store.provisioned).
	StoreID string `json:"store_id"`
}

// tienda es el id de la tienda del sobre: los avisos de pedido lo traen en `user_id` y los de
// entrega en `store_id`.
func (s sobreDelAviso) tienda() string {
	if s.Meta.StoreID != "" {
		return s.Meta.StoreID
	}
	if s.Meta.DeliveryStoreID != "" {
		return s.Meta.DeliveryStoreID
	}
	return s.StoreID
}

// llave es la llave de idempotencia del aviso. Los avisos de tienda de Uber no traen `event_id`:
// ahí vale el SHA-256 del cuerpo crudo, de modo que el mismo aviso reintentado se confirma una sola
// vez y uno distinto (otro tipo, otra tienda) es otro. Cualquier otro tipo sin `event_id` sigue
// rechazado: un pedido sin identificador no se puede deduplicar con seguridad.
func (s sobreDelAviso) llave(crudo []byte) string {
	if s.EventID != "" {
		return s.EventID
	}
	switch domain.ClasificarAviso(s.EventType) {
	case domain.AvisoTiendaConectada, domain.AvisoTiendaDesconectada, domain.AvisoEstadoDeTienda:
		h := sha256.Sum256(crudo)
		return "sha256:" + hex.EncodeToString(h[:])
	}
	return ""
}

// AvisoRecibido dice qué dejó un aviso, para que quien lo recibió avise a las tabletas.
type AvisoRecibido struct {
	Empresa int64
	// PedidoNuevo es falso en un reintento, en un segundo aviso del mismo pedido y en cualquier
	// aviso que no sea de pedido: ninguno de ésos trae nada que la tableta no tenga ya.
	PedidoNuevo bool
	// Cambio: lo que pinta «Por aceptar» cambió —llegó un pedido o la plataforma canceló uno pendiente—.
	Cambio bool
	// CancelledOrderID: el pedido del POS que se canceló porque la plataforma canceló un aceptado;
	// el tablero tiene que enterarse y quien opera, verlo.
	CancelledOrderID int64
	CancelledOrder   CancelledPlatformOrder
	// StoreStatusChanged: la plataforma avisó que el estado de la tienda (abierta, pausada) cambió.
	// El aviso no dice el estado nuevo; las tabletas tienen que volver a preguntar (spec 115).
	StoreStatusChanged bool

	// Lo que sigue lo usa el registro de avisos (spec 106), y viene lleno TAMBIÉN cuando hay error:
	// un aviso rechazado por ambiente ya sabe de qué empresa era.
	Conexion  int64
	EventType string
	StoreID   string
	// KnownStore: el sobre nombra una tienda conectada aquí (hubo candidata activa), autentique o no.
	KnownStore bool
	// Authenticated: la firma validó con la llave de una tienda de esta base.
	Authenticated bool
	// EnvironmentUnknown: se procesó con un X-Environment que no es el de este sistema.
	EnvironmentUnknown bool
	// Duplicate: ya se había procesado; se confirma sin volver a hacer nada.
	Duplicate bool
	// FailureKind: la clase del fallo cuando no se pudo procesar.
	FailureKind string
}

// RecibirAviso es el camino completo de un aviso: autenticar, resolver de quién es, traer el
// detalle y registrarlo.
//
// EL ORDEN IMPORTA Y NO ES EL INTUITIVO. Primero se lee el identificador de tienda SIN CREER en el
// cuerpo, porque hace falta para saber con qué llave verificar. Solo después de que la firma valida
// se cree algo de lo que venía adentro. Es el mismo orden que usan todas las plataformas que
// entregan webhooks multi-cuenta.
//
// DEVUELVE ERROR CUANDO NO SE PUDO PROCESAR, y eso es lo que hace que la plataforma reintente. Un
// aviso confirmado que en realidad falló es un pedido perdido en silencio: el cliente espera comida
// que nadie está haciendo.
//
// LA FIRMA VA ANTES QUE EL AMBIENTE (spec 106). Al revés, un aviso auténtico se rechazaba por un
// encabezado que no va firmado —así se perdió el primer pedido de prueba el 2026-12-09— y un aviso
// falso recibía una respuesta distinta según el encabezado que trajera.
func (s *PedidosDePlataformaService) RecibirAviso(ctx context.Context, plataforma string, in AvisoEntrante) (AvisoRecibido, error) {
	var sobre sobreDelAviso
	if err := json.Unmarshal(in.Crudo, &sobre); err != nil {
		return AvisoRecibido{}, fmt.Errorf("%w: el cuerpo no es JSON", domain.ErrValidation)
	}
	r := AvisoRecibido{EventType: sobre.EventType, StoreID: sobre.tienda()}
	verifica := func(l domain.LlavesDeFirma) bool { return l.Verifican(in.Crudo, in.Firma) }
	var conexion, empresa int64
	var err error
	switch {
	case sobre.llave(in.Crudo) == "":
		return r, fmt.Errorf("%w: el aviso no trae identificador", domain.ErrValidation)
	case domain.ValidExternalStoreID(sobre.tienda()):
		var known bool
		conexion, empresa, known, err = s.resolverTienda(ctx, plataforma, sobre.tienda(), verifica)
		r.KnownStore = known
	case domain.ClasificarAviso(sobre.EventType) == domain.AvisoEstadoDeEntrega && domain.ValidExternalStoreID(sobre.Meta.OrderID):
		// Uber manda el aviso de entrega con `store_id` nulo (medido el 2026-12-10): la empresa
		// sale del pedido, que ya está registrado aquí. KnownStore se queda en falso: no nombra
		// tienda, y el presupuesto del registro lo trata como anónimo hasta que autentique.
		r.StoreID = ""
		conexion, empresa, err = s.resolverPorPedido(ctx, plataforma, sobre.Meta.OrderID, verifica)
	default:
		return r, fmt.Errorf("%w: el aviso no trae tienda válida", domain.ErrValidation)
	}
	if err != nil {
		return r, err
	}
	r.Empresa, r.Conexion, r.Authenticated = empresa, conexion, true

	// Antes de guardar nada: un aviso de sandbox no deja ni el evento en producción.
	switch domain.ClassifyEnvironment(s.ambiente, in.Ambiente) {
	case domain.EnvRejected:
		return r, fmt.Errorf("%w: llegó de %q y aquí es %q", domain.ErrAmbienteEquivocado, in.Ambiente, s.ambiente)
	case domain.EnvUnknown:
		r.EnvironmentUnknown = true
	}

	// A partir de aquí TODO corre con el tenant fijado en la empresa que la firma identificó.
	ctx, soltar, err := s.store.AcquireTenant(ctx, empresa)
	if err != nil {
		return r, fmt.Errorf("tomar la conexión de la empresa: %w", err)
	}
	defer soltar()

	// El aviso crudo se guarda ANTES de llamar a la plataforma, en su propia transacción: si el
	// proceso se muere a media llamada, el aviso ya está en disco y el reintento lo encuentra.
	eventoID, repetido, err := s.recordWebhookEvent(ctx, sobre.llave(in.Crudo), sobre.EventType, conexion, in.Crudo)
	if err != nil {
		return r, err
	}
	if repetido {
		// Ya procesado (o otra petición lo procesa ahora). Se CONFIRMA igual: no confirmarlo haría
		// que la plataforma lo reintente para siempre.
		r.Duplicate = true
		return r, nil
	}

	efecto, claseDeFallo, err := s.procesar(ctx, plataforma, conexion, sobre)
	desenlace := "procesado"
	var fallo *string
	if err != nil {
		desenlace, fallo = "fallido", ptr(string(claseDeFallo))
		r.FailureKind = string(claseDeFallo)
	}
	if e := s.store.QC(ctx).MarkWebhookEventDone(ctx, db.MarkWebhookEventDoneParams{
		ID: eventoID, Outcome: &desenlace, FailureKind: fallo,
	}); e != nil {
		return r, fmt.Errorf("cerrar el aviso: %w", e)
	}
	if err != nil {
		return r, err
	}
	r.PedidoNuevo, r.Cambio = efecto.nuevo, efecto.nuevo || efecto.cancelado
	r.StoreStatusChanged = efecto.storeStatus
	r.CancelledOrder = efecto.cancelled
	if !efecto.cancelled.NotApplied {
		r.CancelledOrderID = efecto.cancelled.ID
	}
	return r, nil
}

// recordWebhookEvent guarda el aviso crudo ANTES de llamar a la plataforma, en su propia transacción: si
// el proceso se muere a media llamada, el aviso ya está en disco y el reintento lo encuentra.
//
// UN AVISO QUE FALLÓ SE VUELVE A PROCESAR en el reintento (spec 105). Antes, el reintento chocaba
// con el único y se confirmaba como «ya procesado»: la plataforma reintentaba justo porque falló, y
// el pedido se perdía con un 200. El reclamo es atómico (ReclaimWebhookEvent) para que dos
// reintentos simultáneos no procesen dos veces.
func (s *PedidosDePlataformaService) recordWebhookEvent(ctx context.Context, eventID, kind string, connID int64, raw []byte) (id int64, duplicate bool, _ error) {
	q := s.store.QC(ctx)
	id, err := q.InsertWebhookEvent(ctx, db.InsertWebhookEventParams{
		EventID: eventID, EventType: kind, ConnectionID: connID, RawBody: ptr(string(raw)),
	})
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, fmt.Errorf("registrar el aviso: %w", err)
	}
	previous, err := q.GetWebhookEventByExternalID(ctx, eventID)
	if err != nil {
		return 0, false, fmt.Errorf("leer el aviso repetido: %w", err)
	}
	id, err = q.ReclaimWebhookEvent(ctx, previous.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, true, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("reclamar el aviso fallido: %w", err)
	}
	return id, false, nil
}

// resolverTienda traduce (plataforma, id de tienda de allá) → (conexión, empresa).
//
// EN DOS PASOS, Y EL ORDEN ES LO QUE MANTIENE EL SECRETO DENTRO DE RLS:
//
//  1. Las CANDIDATAS salen de una vista con dueño propio, sin empresa fijada — porque la empresa es
//     el resultado, no la entrada. Esa vista no trae ninguna llave: lo más que revela es qué id de
//     tienda pertenece a qué empresa.
//  2. La LLAVE de cada candidata se lee ya con el tenant fijado, o sea bajo RLS y por la vía
//     ordinaria. El secreto nunca sale del aislamiento.
//
// Sin ese corte, la vista tendría que devolver las llaves de firma y un `select` sin filtro sobre
// ella las volcaría todas — y quien las tuviera podría firmar avisos a nombre de cualquier empresa.
//
// SI MÁS DE UNA CANDIDATA VALIDA, SE RECHAZA. El diseño decía que «cuando hay varias, decide la
// firma», y eso solo es cierto si las llaves difieren. Con UNA sola aplicación de la plataforma —el
// despliegue de hoy— la llave es un atributo de esa aplicación, no de la empresa: dos empresas
// capturan la MISMA del mismo tablero. Ahí quien se lleva el pedido lo decidiría el orden físico de
// las filas, que cambia con un VACUUM, y el pedido y su dinero entrarían a la empresa equivocada sin
// que nada falle. Una ambigüedad no se arregla reintentando: elegir a ciegas es peor que no elegir.
//
// `known` dice si la tienda es una conectada aquí (hubo candidata activa), autentique o no: el
// registro de avisos le da su propio presupuesto, para que un barrido no desplace el aviso real de
// una tienda con la llave rotada. No sale en la respuesta: el 401 sigue siendo el mismo.
func (s *PedidosDePlataformaService) resolverTienda(ctx context.Context, plataforma, tienda string, verifica func(domain.LlavesDeFirma) bool) (conexion, empresa int64, known bool, _ error) {
	candidatas, err := s.store.Q.CandidatasDelAviso(ctx, db.CandidatasDelAvisoParams{
		ExternalStoreID: tienda, PlatformName: plataforma,
	})
	if err != nil {
		return 0, 0, false, fmt.Errorf("buscar la tienda del aviso: %w", err)
	}
	return s.elegirDuenia(ctx, plataforma, candidatas, verifica)
}

// resolverPorPedido es resolverTienda para el aviso que no trae tienda: las candidatas salen del
// pedido ya registrado (vista `order_notice_candidates`, mismo corte que la de tiendas: sin
// empresa fijada y sin llaves) y la firma decide igual.
//
// UN PEDIDO QUE NO CONOCEMOS RESPONDE LO MISMO QUE UNA FIRMA INVÁLIDA, y no 200. Lo mismo, porque
// distinguirlos diría qué ids de pedido existen aquí. Y no 200 porque el caso real de un pedido
// desconocido con firma buena es la carrera: el aviso de entrega llegó antes de que su pedido se
// registrara (su `orders.notification` falló y se está reintentando). Con el 4xx la plataforma lo
// reintenta y el reintento sí lo encuentra; un 200 lo tiraría. Si nunca aparece, la plataforma se
// rinde sola y la consulta del seguimiento (spec 109) sigue de respaldo.
func (s *PedidosDePlataformaService) resolverPorPedido(ctx context.Context, plataforma, pedido string, verifica func(domain.LlavesDeFirma) bool) (conexion, empresa int64, _ error) {
	filas, err := s.store.Q.OrderNoticeCandidates(ctx, db.OrderNoticeCandidatesParams{
		ExternalOrderID: pedido, PlatformName: plataforma,
	})
	if err != nil {
		return 0, 0, fmt.Errorf("buscar el pedido del aviso: %w", err)
	}
	candidatas := make([]db.CandidatasDelAvisoRow, len(filas))
	for i, f := range filas {
		candidatas[i] = db.CandidatasDelAvisoRow(f)
	}
	conexion, empresa, _, err = s.elegirDuenia(ctx, plataforma, candidatas, verifica)
	return conexion, empresa, err
}

// elegirDuenia verifica la firma contra la llave de cada candidata activa y se queda con la única
// que valida.
func (s *PedidosDePlataformaService) elegirDuenia(ctx context.Context, plataforma string, candidatas []db.CandidatasDelAvisoRow, verifica func(domain.LlavesDeFirma) bool) (conexion, empresa int64, known bool, _ error) {
	var duenias []db.CandidatasDelAvisoRow
	for _, c := range candidatas {
		if !c.IsActive {
			continue
		}
		known = true
		llaves, err := s.llavesDe(ctx, c.CompanyID, c.ConnectionID)
		if err != nil {
			// Una candidata cuya llave no se puede leer NO se salta en silencio: podría ser la
			// dueña, y saltarla convertiría un problema de permisos en un «firma inválida» que
			// manda a quien depure a buscar en el lugar equivocado.
			return 0, 0, known, fmt.Errorf("leer la llave de la conexión %d: %w", c.ConnectionID, err)
		}
		if verifica(llaves) {
			duenias = append(duenias, c)
		}
	}

	switch len(duenias) {
	case 1:
		return duenias[0].ConnectionID, duenias[0].CompanyID, known, nil
	case 0:
		// MISMO ERROR para «no conocemos esa tienda» y «la firma no cuadra», a propósito:
		// distinguirlos le diría a quien prueba a ciegas cuándo va acertando el identificador de
		// una tienda real.
		return 0, 0, known, domain.ErrFirmaInvalida
	default:
		// Se responde lo MISMO que a una firma inválida —no se delata que la tienda existe ni que
		// hay dos— pero queda el evento de seguridad, que es lo único que permite notarlo.
		logging.SecurityEvent(ctx, "webhook_tienda_ambigua",
			"platform", plataforma, "candidatas", len(duenias))
		return 0, 0, known, fmt.Errorf("%w: %d empresas validan ese aviso", domain.ErrFirmaInvalida, len(duenias))
	}
}

// llavesDe lee la llave de una conexión CON el tenant de su empresa fijado. Es lo que mantiene el
// secreto bajo RLS: la vista que resuelve candidatas no lo entrega.
func (s *PedidosDePlataformaService) llavesDe(ctx context.Context, empresa, conexion int64) (domain.LlavesDeFirma, error) {
	ctxT, soltar, err := s.store.AcquireTenant(ctx, empresa)
	if err != nil {
		return domain.LlavesDeFirma{}, err
	}
	defer soltar()

	fila, err := s.store.QC(ctxT).LlaveDeFirmaDeLaConexion(ctxT, conexion)
	if errors.Is(err, pgx.ErrNoRows) {
		// Sin llave capturada esa empresa no puede recibir avisos todavía. No es un error del
		// sistema: es una configuración que falta, y su aviso simplemente no valida.
		return domain.LlavesDeFirma{}, nil
	}
	if err != nil {
		return domain.LlavesDeFirma{}, err
	}
	// La empresa es la de la CANDIDATA con la que se fijó la sesión, no la de la fila: si RLS
	// dejara pasar la llave de otra empresa, no descifra.
	if _, err := sessionCompanyFor(ctxT, fila.CompanyID); err != nil {
		return domain.LlavesDeFirma{}, err
	}
	aad := domain.CredentialAAD(empresa, fila.DeliveryPlatformID, domain.SecretSigningKey)
	primary, err := s.cipher.Decrypt(ctxT, fila.KeyPrimaryEncrypted, aad)
	if errors.Is(err, secrets.ErrUnreadable) {
		// Una llave de otro ambiente es como no tener llave: sus avisos no validan. NO se devuelve
		// error: tumbaría la resolución de TODAS las candidatas y la plataforma reintentaría para
		// siempre. Queda el evento, y la pantalla dice «por recapturar».
		logging.SecurityEvent(ctx, "webhook_key_unreadable", "connection_id", conexion)
		return domain.LlavesDeFirma{}, nil
	}
	if err != nil {
		return domain.LlavesDeFirma{}, err
	}
	llaves := domain.LlavesDeFirma{Primaria: string(primary)}
	if fila.KeySecondaryEncrypted != nil {
		secondary, err := s.cipher.Decrypt(ctxT, fila.KeySecondaryEncrypted, aad)
		if err != nil && !errors.Is(err, secrets.ErrUnreadable) {
			return domain.LlavesDeFirma{}, err
		}
		llaves.Secundaria = string(secondary)
	}
	return llaves, nil
}

// procesar hace lo que el tipo de aviso pida. Devuelve la clase del fallo para registrarla sin
// guardar jamás el mensaje crudo del error: el de una API ajena puede traer la dirección del
// cliente adentro.
func (s *PedidosDePlataformaService) procesar(ctx context.Context, plataforma string, conexion int64, sobre sobreDelAviso) (noticeEffect, domain.ClaseDeFallo, error) {
	switch domain.ClasificarAviso(sobre.EventType) {
	case domain.AvisoPedidoNuevo:
		nuevo, clase, err := s.registrarPedido(ctx, plataforma, conexion, sobre)
		return noticeEffect{nuevo: nuevo}, clase, err
	case domain.AvisoEstadoDeEntrega:
		if err := s.applyDeliveryNotice(ctx, conexion, sobre); err != nil {
			return noticeEffect{}, domain.FalloRespuestaInvalida, err
		}
		return noticeEffect{}, "", nil
	case domain.AvisoPedidoCancelado:
		// La plataforma canceló. Sin esto el pedido pendiente sonaba para siempre (093), y el
		// aceptado seguía en cocina y se cobraba al entregarlo.
		changed, cancelled, clase, err := s.cancelPlatformOrder(ctx, conexion, plataforma, sobre.Meta.ResourceID, UberCancelledReason)
		return noticeEffect{cancelado: changed && cancelled.ID == 0, cancelled: cancelled}, clase, err
	case domain.AvisoEstadoDeTienda:
		// Aviso «delgado»: no trae el estado nuevo, solo que cambió. Quien lo recibió descarta la
		// lectura guardada y avisa a las tabletas, que vuelven a preguntar (spec 115).
		return noticeEffect{storeStatus: true}, "", nil
	default:
		// Se confirma y no se procesa. Los demás tipos llegan en fases posteriores; no confirmarlos
		// haría que la plataforma los reintente para siempre.
		return noticeEffect{}, "", nil
	}
}

// applyDeliveryNotice guarda el estado del repartidor que trae `delivery.state_changed`, con el
// mismo mapeo que la consulta del seguimiento. Un estado que el POS no conoce, un pedido que aquí no
// está aceptado o un aviso más viejo que lo guardado se confirman sin cambiar nada: reintentarlos no
// los arregla, y la consulta sigue de respaldo.
func (s *PedidosDePlataformaService) applyDeliveryNotice(ctx context.Context, conexion int64, sobre sobreDelAviso) error {
	state, ok := domain.UberDeliveryState(sobre.Meta.Status)
	if !ok || !domain.ValidExternalStoreID(sobre.Meta.OrderID) {
		return nil
	}
	_, err := s.store.QC(ctx).ApplyDeliveryNotice(ctx, db.ApplyDeliveryNoticeParams{
		DeliveryState:   db.PlatformDeliveryState(state),
		EventAt:         domain.DeliveryNoticeTime(eventSeconds(sobre.EventTime), s.ahora()),
		ConnectionID:    conexion,
		ExternalOrderID: sobre.Meta.OrderID,
	})
	if err != nil {
		return fmt.Errorf("guardar el estado de la entrega: %w", err)
	}
	return nil
}

// eventSeconds lee `event_time` como número; lo que no lo sea vale 0, que DeliveryNoticeTime
// convierte en la hora de recepción.
func eventSeconds(raw json.RawMessage) float64 {
	var f float64
	_ = json.Unmarshal(raw, &f)
	return f
}

// noticeEffect es lo que un aviso cambió de lo que pinta la tableta.
type noticeEffect struct {
	nuevo, cancelado bool
	// storeStatus: la plataforma avisó que cambió el estado de la tienda.
	storeStatus bool
	// cancelled: el pedido del POS que se canceló porque la plataforma canceló un aceptado.
	cancelled CancelledPlatformOrder
}

func (s *PedidosDePlataformaService) registrarPedido(ctx context.Context, plataforma string, conexion int64, sobre sobreDelAviso) (nuevo bool, _ domain.ClaseDeFallo, _ error) {
	decisor, err := s.orderDeciderFor(ctx, plataforma)
	if err != nil {
		return false, domain.FalloSinCredenciales, fmt.Errorf("no hay cliente de %s para esta empresa: %w", plataforma, err)
	}
	crudo, err := decisor.TraerDetalleDePedido(ctx, sobre.ResourceHref)
	if err != nil {
		// NO se confirma: es lo que hace que la plataforma reintente. Confirmar un pedido que no se
		// pudo leer lo pierde en silencio.
		return false, decisor.ClaseDeFallo(err), fmt.Errorf("traer el detalle del pedido: %w", err)
	}

	pedido, err := domain.LeerPedidoDePlataforma(crudo)
	if err != nil {
		return false, domain.FalloDetalleIlegible, fmt.Errorf("interpretar el pedido: %w", err)
	}
	var rechazar func(context.Context, *db.Queries, int64) error
	if pedido.NoTransmisible {
		if rechazar, err = s.autoRejectUnrelayable(ctx, plataforma, decisor, conexion, pedido.ID); err != nil {
			return false, domain.FalloSinCredenciales, err
		}
	} else if err := readSchedule(ctx, decisor, &pedido); err != nil {
		// El pedido entra igual: perder uno ya cobrado es peor que no saber su hora.
		slog.WarnContext(ctx, "platform_order_schedule_unread", "platform", plataforma,
			"external_order_id", pedido.ID, "failure", decisor.ClaseDeFallo(err))
	}
	_, nuevo, err = s.saveIncomingOrder(ctx, conexion, pedido, crudo, s.plazo, rechazar)
	if errors.Is(err, domain.ErrPlatformDidNotConfirm) {
		return false, decisor.ClaseDeFallo(err), err
	}
	if err != nil {
		return false, domain.FalloMapeoImposible, err
	}
	// Rechazado solo: no hay nada que la tableta tenga que pintar ni sonar.
	return nuevo && !pedido.NoTransmisible, "", nil
}

// readSchedule le pone al pedido la hora para la que el cliente lo programó, si la plataforma la da.
func readSchedule(ctx context.Context, decisor DecisorDePedidos, order *domain.PedidoDePlataforma) error {
	reader, ok := decisor.(ScheduleReader)
	if !ok {
		return nil
	}
	raw, err := reader.FetchSchedule(ctx, order.ID)
	if err != nil {
		return err
	}
	order.ScheduledFrom, order.ScheduledTo, err = domain.ReadDeliverySchedule(raw)
	return err
}

// autoRejectUnrelayable arma el rechazo de un pedido cuyas alergias o instrucciones el POS no puede
// pasar completas a cocina (spec 114): Uber exige rechazarlo con SPECIAL_INSTRUCTIONS. Corre dentro
// de la transacción que guarda el pedido y le avisa a la plataforma AL FINAL: si no confirma, no
// queda fila —nunca suena en la tableta— y el aviso responde error para que Uber lo reintente.
//
// Responde por el rechazo quien capturó el acceso de la plataforma, como del aceptado solo de DiDi:
// `rechazado` exige quién decidió (check de la 0073).
func (s *PedidosDePlataformaService) autoRejectUnrelayable(ctx context.Context, plataforma string, decisor DecisorDePedidos, conexion int64, pedidoID string) (func(context.Context, *db.Queries, int64) error, error) {
	actor, err := s.configuredActor(ctx, plataforma)
	if err != nil {
		return nil, err
	}
	con, err := s.store.QC(ctx).GetPlatformConnection(ctx, conexion)
	if err != nil {
		return nil, fmt.Errorf("leer la tienda del pedido: %w", err)
	}
	tienda := con.ExternalStoreID
	razon := domain.RejectSpecialInstructions
	motivo := string(razon)
	return func(ctx context.Context, q *db.Queries, incomingID int64) error {
		n, err := q.DenyIncomingOrder(ctx, db.DenyIncomingOrderParams{ID: incomingID, DecidedBy: &actor, DenyReason: &motivo})
		if err != nil {
			return fmt.Errorf("marcar el rechazo automático: %w", err)
		}
		if n == 0 {
			return errors.New("marcar el rechazo automático: el pedido recién guardado ya no está pendiente")
		}
		// ponytail: si la plataforma confirma y el commit falla, el reintento del aviso vuelve a
		// rechazar y la plataforma puede responder que ya no se puede; el aviso queda fallando en la
		// consola de avisos hasta que la plataforma se rinde. Raro, y el pedido ya está rechazado allá.
		if err := decisor.RechazarPedido(ctx, tienda, pedidoID, razon.PlatformCode(), razon.Label()); err != nil {
			return fmt.Errorf("%w: %s no confirmó el rechazo automático: %w", domain.ErrPlatformDidNotConfirm, plataforma, err)
		}
		slog.InfoContext(ctx, "platform_order_auto_rejected", "platform", plataforma, "incoming_id", incomingID,
			"reason", motivo)
		return nil
	}, nil
}

// saveIncomingOrder deja el pedido esperando decisión, con sus renglones emparejados. Lo comparten
// Uber y DiDi. `nuevo` es falso si el pedido ya estaba (otro aviso ganó, o la cancelación llegó
// antes): en ese caso no hay nada que confirmar.
//
// afterInsert, si viene, corre en la misma transacción con el pedido recién guardado (el rechazo
// automático de la spec 114); su error deshace todo.
func (s *PedidosDePlataformaService) saveIncomingOrder(ctx context.Context, connID int64, order domain.PedidoDePlataforma, raw []byte, window time.Duration, afterInsert func(context.Context, *db.Queries, int64) error) (incomingID int64, isNew bool, _ error) {
	// El catálogo para emparejar: lo que ya se emparejó a mano en la feature anterior.
	pairs, err := s.store.QC(ctx).ListItemLinks(ctx, connID)
	if err != nil {
		return 0, false, fmt.Errorf("leer el emparejamiento: %w", err)
	}
	// Solo las parejas de PRODUCTO: una opción ligada a una opción del POS (0077) no es un producto,
	// y tratarla como tal cargaría la venta a lo que tenga ese número en el catálogo.
	byItem := make(map[string]int64, len(pairs))
	byOption := make(map[string]int64, len(pairs))
	for _, p := range pairs {
		switch {
		case p.ProductID != nil && p.LocalKind == string(domain.LocalProducto):
			byItem[p.ExternalID] = *p.ProductID
		case p.ModifierOptionID != nil:
			byOption[p.ExternalID] = *p.ModifierOptionID
		}
	}

	nowTime := s.ahora()
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		id, err := q.InsertIncomingOrder(ctx, db.InsertIncomingOrderParams{
			ConnectionID: connID, ExternalOrderID: order.ID, DisplayID: opt(order.FolioCorto),
			PlacedAt: optTime(order.Colocado), DecideBefore: optTime(nowTime.Add(window)),
			ServiceType:  db.ServiceType(order.TipoDeServicio),
			CustomerName: opt(order.Cliente), Total: optDec(order.Total),
			RawDetail: ptr(string(raw)), SpecialInstructions: opt(order.Instrucciones),
			ScheduledFrom: optTime(order.ScheduledFrom), ScheduledTo: optTime(order.ScheduledTo),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// Ya estaba: otro aviso del mismo pedido ganó la carrera. No es un fallo.
			return nil
		}
		if err != nil {
			return err
		}
		isNew, incomingID = true, id
		if err := insertarRenglones(ctx, q, id, 0, order.Renglones, byItem, byOption); err != nil {
			return err
		}
		if afterInsert != nil {
			return afterInsert(ctx, q, id)
		}
		return nil
	})
	if err != nil {
		return 0, false, fmt.Errorf("registrar el pedido: %w", err)
	}
	return incomingID, isNew, nil
}

// insertarRenglones baja el árbol de renglones y opciones. Una opción es un renglón que apunta a
// otro renglón, igual que en la plataforma, donde un modificador ES un item.
//
// La opción emparejada se guarda solo en un renglón hijo: es lo que se descuenta al aceptar como
// extra de su platillo.
func insertarRenglones(ctx context.Context, q *db.Queries, pedido int64, padre int64, renglones []domain.RenglonDePlataforma, porItem, porOpcion map[string]int64) error {
	for _, r := range renglones {
		var padreID, opcion *int64
		if padre != 0 {
			p := padre
			padreID = &p
			if id, ok := porOpcion[r.ItemID]; ok {
				opcion = &id
			}
		}
		var producto *int64
		if id, ok := porItem[r.ItemID]; ok {
			p := id
			producto = &p
		}
		// SIN PAREJA NO IMPIDE NADA: el cliente ya pagó y rechazar su pedido por un hueco de
		// nuestra contabilidad interna no es defendible. Queda contado y visible.
		id, err := q.InsertIncomingOrderLine(ctx, db.InsertIncomingOrderLineParams{
			IncomingOrderID: pedido, ParentLineID: padreID,
			ExternalItemID: r.ItemID, ExternalName: r.Nombre,
			Quantity: r.Cantidad, UnitPrice: r.PrecioUnitario, ProductID: producto,
			ModifierOptionID: opcion, SpecialInstructions: opt(r.Instruccion), Allergy: opt(r.Alergia),
		})
		if err != nil {
			return err
		}
		if err := insertarRenglones(ctx, q, pedido, id, r.Opciones, porItem, porOpcion); err != nil {
			return err
		}
	}
	return nil
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// optTime deja la columna en NULL cuando no hay fecha. Es lo que permite registrar la cancelación
// que llega ANTES que su notificación: ahí nunca hubo un detalle que traer y no hay con qué llenar
// esas columnas.
func optTime(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func optDec(d decimal.Decimal) *decimal.Decimal { return &d }

func textoDe(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// PedidoPendiente es lo que la tableta pinta para decidir.
type PedidoPendiente struct {
	ID           int64              `json:"id"`
	PlatformName string             `json:"platformName"`
	DisplayID    string             `json:"displayId"`
	PlacedAt     *time.Time         `json:"placedAt"`
	DecideBefore *time.Time         `json:"decideBefore"`
	ServiceType  string             `json:"serviceType"`
	CustomerName string             `json:"customerName"`
	Total        decimal.Decimal    `json:"total"`
	Lines        []RenglonPendiente `json:"lines"`
	// Instructions: las del cliente para el pedido completo (spec 114).
	Instructions string `json:"instructions,omitempty"`
	// ScheduledFrom y ScheduledTo: cuándo espera el cliente un pedido programado; se omiten en uno normal.
	ScheduledFrom *time.Time `json:"scheduledFrom,omitempty"`
	ScheduledTo   *time.Time `json:"scheduledTo,omitempty"`
	// Sound: el sonido propio de su plataforma (spec 112); nil = el base de la empresa.
	Sound *string `json:"sound,omitempty"`
}

// RenglonPendiente es un platillo del pedido. `Matched` es lo que la pantalla usa para señalar lo
// que no tiene pareja sin impedir aceptar.
type RenglonPendiente struct {
	ExternalName string             `json:"externalName"`
	Quantity     decimal.Decimal    `json:"quantity"`
	UnitPrice    decimal.Decimal    `json:"unitPrice"`
	ProductID    *int64             `json:"productId"`
	Matched      bool               `json:"matched"`
	Options      []RenglonPendiente `json:"options"`
	// Instruction es lo que el cliente pidió para este platillo, con sus palabras.
	Instruction string `json:"instruction,omitempty"`
	// Allergy: lo que el cliente marcó como alergia en este renglón, ya escrito para cocina.
	Allergy string `json:"allergy,omitempty"`
	// modifierOptionID es la opción del catálogo emparejada: al aceptar, descuenta el almacén.
	modifierOptionID *int64
}

// Pendientes son los pedidos que esperan decisión, con sus renglones.
//
// `Lines` y `Options` se devuelven SIEMPRE como arreglo, nunca nil: un slice nil de Go sale como
// `null` en JSON y la pantalla hace `.filter()` al pintar. Eso ya tumbó la pantalla de pedidos de
// producción con la API respondiendo 200 y sin una línea de error en el log.
func (s *PedidosDePlataformaService) Pendientes(ctx context.Context) ([]PedidoPendiente, error) {
	filas, err := s.store.QC(ctx).ListPendingIncomingOrders(ctx, s.ahora())
	if err != nil {
		return nil, fmt.Errorf("listar los pedidos pendientes: %w", err)
	}
	out := make([]PedidoPendiente, 0, len(filas))
	ids := make([]int64, 0, len(filas))
	for _, f := range filas {
		ids = append(ids, f.ID)
		out = append(out, PedidoPendiente{
			ID: f.ID, PlatformName: f.PlatformName, DisplayID: textoDe(f.DisplayID),
			PlacedAt: cuando(f.PlacedAt), DecideBefore: cuando(f.DecideBefore),
			ServiceType: string(f.ServiceType), CustomerName: textoDe(f.CustomerName),
			Total: valor(f.Total), Sound: f.IncomingSound, Instructions: textoDe(f.SpecialInstructions),
			ScheduledFrom: cuando(f.ScheduledFrom), ScheduledTo: cuando(f.ScheduledTo),
			Lines: []RenglonPendiente{},
		})
	}
	if len(ids) == 0 {
		return out, nil
	}
	renglones, err := s.store.QC(ctx).ListLinesOfIncomingOrders(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("listar los renglones: %w", err)
	}
	arbol := incomingLinesTree(renglones)
	for i := range out {
		if ls, ok := arbol[out[i].ID]; ok {
			out[i].Lines = ls
		}
	}
	return out, nil
}

// incomingLinesTree cuelga cada opción de su renglón padre, por pedido, a cualquier profundidad (la
// opción de una opción: el azúcar del bubble tea que viene dentro de un combo).
//
// Se arma por valor, de las hojas hacia arriba. Guardar punteros a elementos de un slice al que se
// le sigue haciendo append los deja apuntando al arreglo viejo cuando se realoja: así el primer
// platillo de cada pedido perdía todas sus opciones en la tarjeta por aceptar.
func incomingLinesTree(renglones []db.ListLinesOfIncomingOrdersRow) map[int64][]RenglonPendiente {
	hijos := map[int64][]db.ListLinesOfIncomingOrdersRow{}
	for _, r := range renglones {
		if r.ParentLineID != nil {
			hijos[*r.ParentLineID] = append(hijos[*r.ParentLineID], r)
		}
	}
	var armar func(r db.ListLinesOfIncomingOrdersRow) RenglonPendiente
	armar = func(r db.ListLinesOfIncomingOrdersRow) RenglonPendiente {
		n := RenglonPendiente{
			ExternalName: r.ExternalName, Quantity: r.Quantity, UnitPrice: r.UnitPrice,
			ProductID: r.ProductID, Matched: r.ProductID != nil, modifierOptionID: r.ModifierOptionID,
			Instruction: textoDe(r.SpecialInstructions), Allergy: textoDe(r.Allergy),
			Options: make([]RenglonPendiente, 0, len(hijos[r.ID])),
		}
		for _, h := range hijos[r.ID] {
			n.Options = append(n.Options, armar(h))
		}
		return n
	}
	out := map[int64][]RenglonPendiente{}
	for _, r := range renglones {
		if r.ParentLineID == nil {
			out[r.IncomingOrderID] = append(out[r.IncomingOrderID], armar(r))
		}
	}
	return out
}

func cuando(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func valor(d *decimal.Decimal) decimal.Decimal {
	if d == nil {
		return decimal.Zero
	}
	return *d
}

// PedidoAceptado es lo que la tableta necesita para imprimir sin volver a pedir nada.
type PedidoAceptado struct {
	ID          int64   `json:"id"`
	Number      int     `json:"number"`
	Reference   *string `json:"reference"`
	PlatformRef string  `json:"platformRef"`
}

// Aceptar confirma el pedido a la plataforma y lo mete al POS ya pagado.
//
// EL ORDEN ES: PRIMERO LA PLATAFORMA, DESPUÉS NUESTRA BASE. Es lo menos malo de dos caminos malos.
// Si se creara el pedido local primero y la plataforma rechazara la aceptación, quedaría una venta
// en el corte por un pedido que la plataforma va a cancelar sola en minutos — dinero que el negocio
// nunca recibió. Al revés, si la plataforma acepta y la escritura local falla, no se pierde nada:
// el aviso crudo y el detalle siguen guardados y el pedido sigue pendiente en la pantalla.
//
// ponytail: reintentar tras ese fallo vuelve a llamar a la plataforma, y no sabemos todavía qué
// contesta ante un pedido ya aceptado — la documentación no lo dice y no hay forma de generar un
// pedido de prueba para averiguarlo. El techo es ese: si contesta error, el operador tiene que
// decidirlo desde la aplicación de la plataforma. Se resuelve el día que se pueda probar.
func (s *PedidosDePlataformaService) Aceptar(ctx context.Context, entranteID, usuarioID int64) (PedidoAceptado, error) {
	return s.accept(ctx, entranteID, usuarioID, false)
}

// accept es Aceptar; `solo` dice que lo aceptó la configuración (DiDi, spec 105) y no una tableta.
// Queda en la bitácora del pedido, en la misma transacción: es lo único que distingue después un
// pedido aceptado solo de uno que alguien aceptó en la ventana de reintento.
func (s *PedidosDePlataformaService) accept(ctx context.Context, incomingID, userID int64, automatic bool) (PedidoAceptado, error) {
	ent, err := s.store.QC(ctx).GetIncomingOrder(ctx, incomingID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PedidoAceptado{}, fmt.Errorf("%w: ese pedido no existe", domain.ErrNotFound)
	}
	if err != nil {
		// Un fallo de la base NO es «no existe»: la aceptación automática se rendiría por él.
		return PedidoAceptado{}, fmt.Errorf("leer el pedido entrante: %w", err)
	}
	if err := s.sigueDecidible(ent); err != nil {
		return PedidoAceptado{}, err
	}
	decider, err := s.orderDeciderFor(ctx, ent.PlatformName)
	if err != nil {
		return PedidoAceptado{}, err
	}
	orderLines, err := s.store.QC(ctx).ListLinesOfIncomingOrders(ctx, []int64{incomingID})
	if err != nil {
		return PedidoAceptado{}, fmt.Errorf("leer los renglones: %w", err)
	}

	platformID, branchID, err := s.plataformaDeLaConexion(ctx, ent.ConnectionID)
	if err != nil {
		return PedidoAceptado{}, err
	}
	// EL MÉTODO DE PAGO DISTINGUE EN LÍNEA DE CONTRA ENTREGA. Meterlos en el mismo cajón hace que
	// el corte pida efectivo que nadie recibió. Hoy solo llegan pedidos pagados en la aplicación;
	// el día que lleguen de los otros, esto es lo que cambia.
	payMethod, err := s.store.QC(ctx).GetPlatformPaymentMethod(ctx, db.GetPlatformPaymentMethodParams{
		DeliveryPlatformID: &platformID, EnEfectivo: false,
	})
	if err != nil {
		return PedidoAceptado{}, fmt.Errorf("%w: falta el método de pago de %s", domain.ErrValidation, ent.PlatformName)
	}
	money, err := incomingOrderMoney(ent)
	if err != nil {
		return PedidoAceptado{}, err
	}
	var cashMethod int16
	if money.cash.IsPositive() {
		if cashMethod, err = s.store.QC(ctx).GetPlatformPaymentMethod(ctx, db.GetPlatformPaymentMethodParams{
			DeliveryPlatformID: &platformID, EnEfectivo: true,
		}); err != nil {
			return PedidoAceptado{}, fmt.Errorf("%w: falta el método de efectivo de %s", domain.ErrValidation, ent.PlatformName)
		}
	}

	tz, err := s.store.QC(ctx).GetBusinessTimezone(ctx)
	if err != nil {
		tz = domain.DefaultTimezone
	}
	date := pgtype.Date{Time: domain.BusinessDate(s.ahora(), domain.LoadBusinessLocation(tz)), Valid: true}
	total := money.total
	stockGraph, err := loadStockGraph(ctx, s.store.QC(ctx))
	if err != nil {
		return PedidoAceptado{}, fmt.Errorf("leer la composición: %w", err)
	}

	var created PedidoAceptado
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		// La referencia nace aquí, con la sucursal de la tienda y la fecha de la aceptación, haya
		// turno o no (spec 104); reclamarlo después le da turno y no la cambia.
		session, err := s.turnoDeLaTienda(ctx, q, branchID)
		if err != nil {
			return err
		}
		sinCaja, err := takenWithoutRegister(ctx, q, session)
		if err != nil {
			return err
		}
		ord, err := insertOrderWithReference(ctx, q, db.CreateOrderParams{
			WithoutRegister:    sinCaja,
			ClientUuid:         uuid.New(),
			BusinessDate:       date,
			ServiceType:        ent.ServiceType,
			DeliveryPlatformID: &platformID,
			CustomerName:       ent.CustomerName,
			Notes:              ent.SpecialInstructions,
			RegisterSessionID:  session,
			// QUIEN ACEPTA ES QUIEN LO ABRIÓ, y por eso la fila se crea aquí y no al recibir: un
			// pedido que llega solo no tiene quién lo abrió, y `opened_by` es not null. Inventar un
			// usuario de sistema para llenarla es el parche que ya se rechazó una vez.
			OpenedBy:    userID,
			Subtotal:    money.subtotal,
			Total:       total,
			DeliveryFee: money.delivery,
			// La promoción que vio el cliente (DiDi). Con descuento, el check exige quién lo puso:
			// quien aceptó, igual que el resto del pedido.
			DiscountTotal:      money.discount,
			DiscountSetBy:      userID,
			DiscountAbsorbedBy: money.absorber,
			Status:             db.OrderStatusAbierta,
			PlatformOrderRef:   &ent.ExternalOrderID,
			PlatformRefSetBy:   &userID,
			PlatformRefSetAt:   pgtype.Timestamptz{Time: s.ahora(), Valid: true},
			// La de la tienda, también cuando no hay turno: sin ella el trigger pondría «la única de
			// la empresa», que con dos sucursales truena.
			BranchID: &branchID,
		})
		if err != nil {
			return err
		}
		generic, err := productoGenerico(ctx, q)
		if err != nil {
			return err
		}
		if err := copiarRenglones(ctx, q, stockGraph, ord.ID, generic, userID, orderLines); err != nil {
			return err
		}
		// YA PAGADO POR LA PLATAFORMA. Dejarlo por cobrar inventa un faltante en el corte por un
		// dinero que el negocio sí recibió, solo que no por la caja.
		//
		// CADA PESO EN UN SOLO MÉTODO: lo que llega al cajón (efectivo de un pedido de DiDi) con el
		// método de efectivo, y el resto con el de en línea. Sin efectivo, todo en línea, como
		// siempre se hizo con Uber.
		online := total.Sub(money.cash)
		payments := []struct {
			metodo int16
			monto  decimal.Decimal
		}{{cashMethod, money.cash}, {payMethod, online}}
		for _, p := range payments {
			// Solo montos positivos. Un pedido de $0 (un regalo, un 2x1) no tiene cobro que registrar:
			// el pago en cero lo rechaza el check de order_payments, y el Aceptar respondía 500 para
			// siempre (pruebas con Uber del 2026-12-10). Nace saldado igual.
			if !p.monto.IsPositive() {
				continue
			}
			if err := q.CreatePlatformOrderPayment(ctx, db.CreatePlatformOrderPaymentParams{
				OrderID: ord.ID, PaymentMethodID: p.metodo, Amount: p.monto,
				RegisterSessionID: session, ReceivedBy: &userID,
				Reference: &ent.ExternalOrderID, ClientUuid: ptrUUID(uuid.New()),
				// El día del cobro, que es el de la aceptación: la plataforma ya cobró.
				BusinessDate: date,
			}); err != nil {
				return err
			}
		}
		rowCount, err := q.AcceptIncomingOrder(ctx, db.AcceptIncomingOrderParams{
			ID: incomingID, DecidedBy: &userID, OrderID: &ord.ID,
		})
		if err != nil {
			return err
		}
		if rowCount == 0 {
			// Otra tableta ganó entre la lectura y este update. La transacción se deshace entera.
			return domain.ErrPedidoYaDecidido
		}
		created = PedidoAceptado{ID: ord.ID, Number: int(ord.DailyNumber), Reference: ord.Reference, PlatformRef: ent.ExternalOrderID}
		// El autor es la plataforma, no la persona de la tableta: el pedido y su cobro los hizo el
		// cliente en la aplicación.
		events := []domain.AuditEvent{
			{Action: "order.created", After: map[string]any{"total": total, "platformRef": ent.ExternalOrderID, "acceptedBy": userID, "autoAccepted": automatic}},
		}
		if total.IsPositive() {
			events = append(events, domain.AuditEvent{Action: "payment.charged", After: map[string]any{"methodId": payMethod, "amount": total, "reference": ent.ExternalOrderID, "cash": money.cash, "cashMethodId": cashMethod}})
		}
		for _, ev := range events {
			oid, branch := ord.ID, ord.BranchID
			ev.ActorKind, ev.ActorLabel = domain.ActorPlatform, ent.PlatformName
			if ev.ActorLabel == "" {
				ev.ActorLabel = "plataforma"
			}
			ev.EntityType, ev.EntityID, ev.OrderID, ev.BranchID = "order", ord.ID, &oid, &branch
			if err := recordAudit(ctx, q, ev); err != nil {
				return err
			}
		}
		// LA PLATAFORMA SE ENTERA AL FINAL, DENTRO DE LA TRANSACCIÓN. Se le confirmaba
		// antes de registrar: si el registro fallaba, allá quedaba aceptado, el cliente esperaba su
		// comida y ninguna tableta lo tenía. Así, lo que el POS no pudo registrar nunca se confirma,
		// y si la plataforma no confirma, la transacción se deshace entera.
		//
		// ponytail: la transacción queda abierta mientras la plataforma responde (acotado a
		// decisionTimeout), con los renglones de existencias del pedido tomados. Si eso llega a
		// frenar ventas de mostrador en hora pico, el camino es confirmar después del commit con una
		// compensación (cancelar el pedido del POS si la plataforma no confirma).
		decisionCtx, cancel := context.WithTimeout(ctx, decisionTimeout)
		defer cancel()
		if err := decider.AceptarPedido(decisionCtx, ent.ExternalStoreID, ent.ExternalOrderID, ""); err != nil {
			// La plataforma NO confirmó: no queda nada. Aceptar aquí y no allá es la peor
			// combinación posible — la cocina prepara y la plataforma cancela. Se registra la CLASE
			// del fallo y nunca el mensaje crudo, que puede traer datos del cliente.
			slog.WarnContext(ctx, "platform_decision_failed", "action", "accept", "platform", ent.PlatformName,
				"incoming_id", incomingID, "failure", decider.ClaseDeFallo(err))
			return fmt.Errorf("%w: %s no confirmó la aceptación", domain.ErrPlatformDidNotConfirm, ent.PlatformName)
		}
		return nil
	})
	if err != nil {
		// Dos tabletas aceptando EL MISMO pedido: la que pierde puede chocar con el único del folio
		// de la plataforma antes de llegar al `execrows`. Es la misma respuesta: otra ganó. SOLO ese
		// único: cualquier otro choque traducido así dejaría un pedido aceptado allá y pendiente
		// aquí, con la pantalla diciendo que otra tableta lo atendió.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "orders_platform_ref" {
			return PedidoAceptado{}, domain.ErrPedidoYaDecidido
		}
		return PedidoAceptado{}, err
	}
	return created, nil
}

// orderMoney es el desglose con el que nace el pedido del POS.
type orderMoney struct {
	subtotal, discount, delivery, total, cash decimal.Decimal
	absorber                                  *string
}

// incomingOrderMoney: un pedido de DiDi trae su desglose en el detalle crudo y se vuelve a leer con
// la MISMA regla del dominio que lo guardó; el de Uber entra con su total y nada más, como siempre.
func incomingOrderMoney(ent db.GetIncomingOrderRow) (orderMoney, error) {
	if strings.EqualFold(ent.PlatformName, domain.DiDiPlatformName) && ent.RawDetail != nil {
		o, err := domain.ParseDiDiOrder([]byte(*ent.RawDetail))
		if err != nil {
			return orderMoney{}, fmt.Errorf("releer el pedido de DiDi: %w", err)
		}
		return orderMoney{
			subtotal: o.Subtotal, discount: o.Discount, delivery: o.DeliveryFee,
			total: o.Total, cash: o.Cash, absorber: o.Absorber,
		}, nil
	}
	t := valor(ent.Total)
	return orderMoney{subtotal: t, total: t}, nil
}

// sigueDecidible rechaza lo ya decidido y lo vencido ANTES de hablar con la plataforma: decidir un
// pedido que la plataforma ya canceló sola es mandar una decisión que no va a ningún lado.
func (s *PedidosDePlataformaService) sigueDecidible(ent db.GetIncomingOrderRow) error {
	if ent.State != db.PlatformOrderStatePendiente {
		if ent.State == db.PlatformOrderStateCancelado {
			return domain.ErrIncomingCancelledByPlatform
		}
		return fmt.Errorf("%w (está %s)", domain.ErrPedidoYaDecidido, ent.State)
	}
	if !domain.IsPending(string(ent.State), cuando(ent.DecideBefore), s.ahora()) {
		return domain.ErrIncomingExpired
	}
	return nil
}

// Rechazar le dice a la plataforma que no se prepara, con el motivo que eligió quien opera, y lo
// marca rechazado. Como al aceptar: PRIMERO LA PLATAFORMA. Si no confirma, el pedido sigue
// pendiente y sonando, porque allá también sigue esperando.
func (s *PedidosDePlataformaService) Rechazar(ctx context.Context, entranteID, usuarioID int64, motivo string) error {
	razon, err := domain.ParseIncomingRejectReason(motivo)
	if err != nil {
		return err
	}
	ent, err := s.store.QC(ctx).GetIncomingOrder(ctx, entranteID)
	if err != nil {
		return fmt.Errorf("%w: ese pedido no existe", domain.ErrNotFound)
	}
	if err := s.sigueDecidible(ent); err != nil {
		return err
	}
	decisor, err := s.orderDeciderFor(ctx, ent.PlatformName)
	if err != nil {
		return err
	}
	if err := decisor.RechazarPedido(ctx, ent.ExternalStoreID, ent.ExternalOrderID, razon.PlatformCode(), razon.Label()); err != nil {
		slog.WarnContext(ctx, "platform_decision_failed", "action", "reject", "platform", ent.PlatformName,
			"incoming_id", entranteID, "failure", decisor.ClaseDeFallo(err))
		return fmt.Errorf("%w: %s no confirmó el rechazo", domain.ErrPlatformDidNotConfirm, ent.PlatformName)
	}
	motivoGuardado := string(razon)
	filas, err := s.store.QC(ctx).DenyIncomingOrder(ctx, db.DenyIncomingOrderParams{
		ID: entranteID, DecidedBy: &usuarioID, DenyReason: &motivoGuardado,
	})
	if err != nil {
		return fmt.Errorf("marcar el rechazo: %w", err)
	}
	if filas == 0 {
		// Otra tableta lo aceptó entre la lectura y este update. La plataforma recibió dos
		// decisiones; la que vale allá es la primera, que es la de la otra tableta.
		return domain.ErrPedidoYaDecidido
	}
	return nil
}

// turnoDeLaTienda devuelve el turno abierto de la sucursal de la tienda, o nil si no hay turno. Es el
// turno de ESA sucursal y no «el» de la empresa: con dos, un pedido de la tienda de una no puede caer
// en el corte de la otra.
//
// Aceptar NO exige turno abierto: la cocina no puede esperar a que alguien abra caja. Es la
// decisión del dueño del 2026-09-16, y lo que la paga es que al ABRIR turno se vea de un vistazo
// qué pedidos quedan considerados en esa apertura.
func (s *PedidosDePlataformaService) turnoDeLaTienda(ctx context.Context, q *db.Queries, sucursal int64) (*int64, error) {
	sess, err := q.GetOpenPrimarySessionOfBranch(ctx, sucursal)
	if err != nil {
		return nil, nil //nolint:nilerr // sin turno abierto NO es un error: es el camino normal de madrugada
	}
	// Con candado compartido, como un cobro: sin él un cierre podía firmar su esperado entre esta
	// lectura y el pago, y el pago quedaba en un turno cerrado sin entrar a ningún corte (spec 031,
	// revisión de D8). Si el cierre ganó, el pedido entra sin turno y lo reclama la apertura
	// siguiente, como de madrugada.
	if _, err := q.LockOpenSessionForShare(ctx, sess.ID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &sess.ID, nil
}

// ReclamarPedidosDePlataformaHuerfanos le da turno a los pedidos que se aceptaron sin turno abierto. Ya no reciben
// número (spec 104): su referencia nació al aceptarlos y no cambia.
func ReclamarPedidosDePlataformaHuerfanos(ctx context.Context, q *db.Queries, sesionID int64, fecha pgtype.Date) error {
	ids, err := q.ListOrphanPlatformOrders(ctx, db.ListOrphanPlatformOrdersParams{BusinessDate: fecha, SessionID: sesionID})
	if err != nil {
		return fmt.Errorf("buscar pedidos de plataforma sin turno: %w", err)
	}
	for _, id := range ids {
		if err := q.ClaimPlatformOrder(ctx, db.ClaimPlatformOrderParams{
			ID: id, RegisterSessionID: &sesionID,
		}); err != nil {
			return fmt.Errorf("darle turno al pedido %d: %w", id, err)
		}
		// Su pago va al MISMO turno: reclamar solo el pedido dejaba la venta en el corte y el dinero
		// en ninguno (spec 031, D5).
		if err := q.ClaimPlatformOrderPayments(ctx, db.ClaimPlatformOrderPaymentsParams{
			OrderID: id, RegisterSessionID: &sesionID,
		}); err != nil {
			return fmt.Errorf("darle turno al pago del pedido %d: %w", id, err)
		}
	}
	return nil
}

// ReclaimOrphanOrders le da turno a todo lo que se tomó sin caja y le toca al turno que se abre: los
// pedidos de plataforma con su regla de siempre (mismo día) y los de mostrador de la sucursal desde el
// último cierre (spec 108). Va dentro de la transacción de la apertura.
//
// Los nombres se llevan en memoria: el índice único de nombres es por turno y los pedidos sin turno
// no lo tenían encima, así que dos pueden traer el mismo (la API anterior, pasar productos o una
// plataforma no toman el candado de nombres). El repetido cambia de número; la apertura solo truena si
// un mismo nombre ya va en su vuelta 99.
//
// Se lista hasta que no quede ninguno: «Pasar» desde un pedido sin turno crea otro sin turno con el
// primero bloqueado; reclamar el primero espera a que confirme, y solo una segunda lista ve el nuevo.
func ReclaimOrphanOrders(ctx context.Context, q *db.Queries, sessionID int64, fecha pgtype.Date) error {
	if err := ReclamarPedidosDePlataformaHuerfanos(ctx, q, sessionID, fecha); err != nil {
		return err
	}
	used, err := folioNamesUsedInSession(ctx, q, sessionID)
	if err != nil {
		return err
	}
	for {
		orphans, err := q.ListOrphanCounterOrders(ctx, sessionID)
		if err != nil {
			return fmt.Errorf("buscar pedidos de mostrador sin turno: %w", err)
		}
		if len(orphans) == 0 {
			return nil
		}
		if used, err = claimCounterOrphans(ctx, q, sessionID, orphans, used); err != nil {
			return err
		}
	}
}

// claimCounterOrphans le da turno a una tanda de pedidos de mostrador sin turno, renumerando el nombre
// que ya esté en el turno. Devuelve los nombres usados con los de la tanda.
func claimCounterOrphans(ctx context.Context, q *db.Queries, sessionID int64, orphans []db.ListOrphanCounterOrdersRow, used []string) ([]string, error) {
	for _, o := range orphans {
		if o.FolioName != nil {
			name := *o.FolioName
			if contiene(used, name) {
				name = domain.SiguienteFolioLibre(domain.FolioAnimal(name), used)
				if name == "" {
					return nil, fmt.Errorf("%w: se acabaron los nombres del turno", domain.ErrConflict)
				}
				if err := q.RenameOrderFolio(ctx, db.RenameOrderFolioParams{FolioName: &name, ID: o.ID}); err != nil {
					return nil, fmt.Errorf("renombrar el pedido %d: %w", o.ID, err)
				}
			}
			used = append(used, name)
		}
		if err := q.ClaimPlatformOrder(ctx, db.ClaimPlatformOrderParams{ID: o.ID, RegisterSessionID: &sessionID}); err != nil {
			return nil, fmt.Errorf("darle turno al pedido %d: %w", o.ID, err)
		}
		if err := q.ClaimPlatformOrderPayments(ctx, db.ClaimPlatformOrderPaymentsParams{
			OrderID: o.ID, RegisterSessionID: &sessionID,
		}); err != nil {
			return nil, fmt.Errorf("darle turno al pago del pedido %d: %w", o.ID, err)
		}
	}
	return used, nil
}

// plataformaDeLaConexion devuelve la plataforma y la sucursal de la tienda que recibió el pedido.
func (s *PedidosDePlataformaService) plataformaDeLaConexion(ctx context.Context, conexion int64) (int16, int64, error) {
	c, err := s.store.QC(ctx).GetPlatformConnection(ctx, conexion)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: la tienda del pedido ya no está conectada", domain.ErrNotFound)
	}
	return c.DeliveryPlatformID, c.BranchID, nil
}

// copiarRenglones pasa los renglones del pedido entrante al pedido del POS.
//
// EL PRECIO ES EL DE LA PLATAFORMA, no el del catálogo: la dirección de la verdad en precio es de
// arriba hacia abajo. Un renglón sin pareja entra igual, ligado al producto genérico de la empresa
// (0077) con el nombre que mandó la plataforma: rechazar un pedido pagado por un hueco de nuestra
// contabilidad interna no es defendible, y sin producto el renglón no sigue el camino de los demás.
//
// LAS OPCIONES EMPAREJADAS VAN A `order_line_modifiers`, como en el mostrador: es lo que leen el
// ticket, los reportes de opciones vendidas y la salud de inventario. Entran SIN PRECIO PROPIO
// (`price_delta` 0) porque el precio del platillo que manda la plataforma ya las incluye: con su
// precio del catálogo, cualquier recálculo del renglón las cobraría dos veces. Su costo sí es copia
// del vigente, y el del renglón suma el del platillo y el de sus opciones.
//
// Lo que no tiene pareja se queda en la NOTA: `order_line_modifiers.modifier_option_id` exige una
// opción del catálogo. El árbol completo sigue en `platform_incoming_order_lines`, así que pasarlo
// después cuesta lo mismo que hoy (principio VIII).
//
// Y descuenta el almacén como el mostrador: el platillo emparejado y sus opciones emparejadas. El
// genérico no lleva composición y no descuenta; una opción emparejada sobre él sí.
func copiarRenglones(ctx context.Context, q *db.Queries, graph domain.StockGraph, pedido, generico, actor int64, renglones []db.ListLinesOfIncomingOrdersRow) error {
	arbol := incomingLinesTree(renglones)
	snap, err := loadPlatformLineSnapshots(ctx, q, renglones)
	if err != nil {
		return err
	}
	// En el orden de la consulta y no en el del mapa: el id de cada renglón es el orden en que la
	// comanda los imprime.
	for _, raiz := range renglones {
		if raiz.ParentLineID != nil {
			continue
		}
		platillos := arbol[raiz.IncomingOrderID]
		delete(arbol, raiz.IncomingOrderID)
		for _, r := range platillos {
			producto := r.ProductID
			if producto == nil {
				producto = &generico
			}
			emparejadas, paraNota := domain.SplitPlatformOptions(opcionesDeNota(r.Options))
			var nota *string
			if n := domain.PlatformLineNote(paraNota, r.Instruction); n != "" {
				nota = &n
			}
			costo := snap.productCost[*producto]
			for _, o := range emparejadas {
				op, ok := snap.options[o.OptionID]
				if !ok {
					// La FK del renglón entrante garantiza que existe; sin ella se guardaría una opción sin nombre.
					return fmt.Errorf("la opción %d del pedido no está en el catálogo", o.OptionID)
				}
				costo = costo.Add(op.CurrentCost.Mul(decimal.NewFromInt(int64(o.Qty))))
			}
			lineID, err := q.CreateOrderLine(ctx, db.CreateOrderLineParams{
				OrderID:     pedido,
				ProductID:   producto,
				ProductName: r.ExternalName,
				Quantity:    r.Quantity,
				UnitPrice:   r.UnitPrice,
				UnitCost:    domain.Round2(costo),
				LineTotal:   r.Quantity.Mul(r.UnitPrice).Round(2),
				Notes:       nota,
				Allergy:     opt(domain.LineAllergy(r.Allergy, opcionesDeNota(r.Options))),
			})
			if err != nil {
				return err
			}
			for _, o := range emparejadas {
				op := snap.options[o.OptionID]
				if err := q.CreateOrderLineModifier(ctx, db.CreateOrderLineModifierParams{
					OrderLineID: lineID, ModifierOptionID: o.OptionID,
					GroupTitle: op.GroupTitle, OptionName: op.Name, Quantity: o.Qty,
					PriceDelta: decimal.Zero, UnitCost: op.CurrentCost,
				}); err != nil {
					return err
				}
			}
			venta := domain.SaleLine{ProductID: *producto, Qty: r.Quantity, Options: extrasEmparejados(r.Options, decimal.NewFromInt(1))}
			if err := descontarRenglon(ctx, q, graph, pedido, lineID, actor, venta); err != nil {
				return err
			}
		}
	}
	return nil
}

// platformLineSnapshots es lo que el catálogo dice HOY de lo emparejado en un pedido: se copia en
// sus renglones y deja de cambiar cuando cambie el catálogo.
type platformLineSnapshots struct {
	productCost map[int64]decimal.Decimal
	options     map[int64]db.ListOptionSnapshotsForPlatformLinesRow
}

func loadPlatformLineSnapshots(ctx context.Context, q *db.Queries, renglones []db.ListLinesOfIncomingOrdersRow) (platformLineSnapshots, error) {
	var productos, opciones []int64
	for _, r := range renglones {
		if r.ProductID != nil {
			productos = append(productos, *r.ProductID)
		}
		if r.ModifierOptionID != nil {
			opciones = append(opciones, *r.ModifierOptionID)
		}
	}
	out := platformLineSnapshots{productCost: map[int64]decimal.Decimal{}, options: map[int64]db.ListOptionSnapshotsForPlatformLinesRow{}}
	costs, err := q.ListProductCostsForPlatformLines(ctx, productos)
	if err != nil {
		return out, fmt.Errorf("costo de los platillos: %w", err)
	}
	for _, c := range costs {
		out.productCost[c.ID] = c.CurrentCost
	}
	opts, err := q.ListOptionSnapshotsForPlatformLines(ctx, opciones)
	if err != nil {
		return out, fmt.Errorf("opciones del catálogo: %w", err)
	}
	for _, o := range opts {
		out.options[o.ID] = o
	}
	return out, nil
}

// opcionesDeNota pasa las opciones del árbol, con las anidadas y su pareja, al dominio.
func opcionesDeNota(opts []RenglonPendiente) []domain.PlatformLineOption {
	out := make([]domain.PlatformLineOption, 0, len(opts))
	for _, o := range opts {
		out = append(out, domain.PlatformLineOption{
			Name: o.ExternalName, Quantity: o.Quantity, UnitPrice: o.UnitPrice,
			Options: opcionesDeNota(o.Options), OptionID: o.modifierOptionID, Allergy: o.Allergy,
		})
	}
	return out
}

// extrasEmparejados junta las opciones emparejadas con el catálogo, a cualquier profundidad, como
// extras por unidad del platillo. La anidada se multiplica por la cantidad de su opción padre:
// dos bubble teas chicos con perla son dos perlas por platillo.
//
// ponytail: la cantidad de la opción se toma por unidad del platillo, como en el mostrador. Sin un
// pedido real de la plataforma con cantidad > 1 no está comprobado.
func extrasEmparejados(opts []RenglonPendiente, factor decimal.Decimal) []domain.SaleOption {
	var out []domain.SaleOption
	for _, o := range opts {
		qty := o.Quantity.Mul(factor)
		if o.modifierOptionID != nil {
			out = append(out, domain.SaleOption{OptionID: *o.modifierOptionID, Qty: qty})
		}
		out = append(out, extrasEmparejados(o.Options, qty)...)
	}
	return out
}

func ptrUUID(u uuid.UUID) *uuid.UUID { return &u }

// productoGenerico devuelve el producto al que va un renglón de plataforma sin pareja: el de la
// empresa de la sesión, creado si faltara (una empresa de antes de la 0077 que se saltó ambos
// caminos). Crearlo es mejor que rechazar un pedido ya pagado.
func productoGenerico(ctx context.Context, q *db.Queries) (int64, error) {
	id, err := q.GetPlatformUnpairedProduct(ctx)
	if err != nil {
		return 0, fmt.Errorf("producto genérico: %w", err)
	}
	return id, nil
}
