package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// IntegrationManager es lo que una plataforma sabe hacer con la integración de una tienda (spec 116).
// Interfaz aparte de PlatformClient, como StoreStatusManager: hoy solo Uber la ofrece.
type IntegrationManager interface {
	AuthorizeURL(redirectURI, state, challenge string) string
	ExchangeCode(ctx context.Context, code, redirectURI, verifier string) (string, error)
	MerchantStores(ctx context.Context, userToken string) ([]domain.MerchantStore, error)
	ActivateIntegration(ctx context.Context, userToken, storeID, integratorStoreID, brandID string) error
	IntegrationConfig(ctx context.Context, storeID string) (domain.PlatformIntegration, error)
	UpdateIntegration(ctx context.Context, storeID string, ordersEnabled, deliveryNotices *bool) error
	RemoveIntegration(ctx context.Context, storeID string) error
}

// IntegrationManagers entrega el de la empresa del contexto.
type IntegrationManagers interface {
	IntegrationManagerFor(ctx context.Context, platform string) (IntegrationManager, error)
}

// IntegrationManagerFor devuelve el gestor de integración de la plataforma para la empresa del
// contexto, o ErrPlatformFeatureUnsupported si esa plataforma no lo ofrece desde aquí.
func (s *PlatformCredentialsService) IntegrationManagerFor(ctx context.Context, platform string) (IntegrationManager, error) {
	c, err := s.clientFor(ctx, platform)
	if err != nil {
		return nil, err
	}
	m, ok := c.(IntegrationManager)
	if !ok {
		return nil, fmt.Errorf("%w: %s no se conecta desde aquí", domain.ErrPlatformFeatureUnsupported, platform)
	}
	return m, nil
}

// UberReturnPath es la pantalla del POS a la que Uber regresa. Se registra EXACTA en el portal de
// Uber, una por app (prueba y producción), con el origen de APP_BASE_URL delante.
const UberReturnPath = "/plataformas/uber/regreso"

type connectStart struct {
	company, user int64
	verifier      string
	expires       time.Time
}

type connectAttempt struct {
	company, user int64
	token         string            // el acceso de la persona: NUNCA sale de este proceso
	stores        map[string]string // id → nombre en la plataforma
	expires       time.Time
}

// ConnectReturn es lo que la pantalla de regreso necesita para elegir la tienda.
type ConnectReturn struct {
	Attempt string                 `json:"attempt"`
	Stores  []domain.MerchantStore `json:"stores"`
}

// ConnectedStore es la tienda que quedó conectada.
type ConnectedStore struct {
	ConnectionID int64  `json:"connectionId"`
	Label        string `json:"label"`
	Reactivated  bool   `json:"reactivated"`
}

// UberIntegrationService conecta, consulta, cambia y desconecta la integración de las tiendas de
// Uber Eats de la empresa (spec 116).
//
// shortcut: el inicio de una conexión y el acceso de la persona viven en memoria del proceso, 10
// minutos. Con una réplica basta; una subida a media conexión hace que la persona empiece de nuevo
// (no pierde nada). Con varias réplicas, el camino es Redis con el verificador y el token cifrados.
type UberIntegrationService struct {
	store       *store.Store
	managers    IntegrationManagers
	redirectURI string
	now         func() time.Time

	mu       sync.Mutex
	starts   map[string]connectStart
	attempts map[string]*connectAttempt
	sim      IntegrationManager
}

func NewUberIntegrationService(s *store.Store, m IntegrationManagers, appBaseURL string, now func() time.Time) *UberIntegrationService {
	if now == nil {
		now = time.Now
	}
	return &UberIntegrationService{
		store: s, managers: m, now: now,
		redirectURI: strings.TrimRight(appBaseURL, "/") + UberReturnPath,
		starts:      map[string]connectStart{}, attempts: map[string]*connectAttempt{},
	}
}

// Simulate atiende sin hablar con Uber. SOLO DESARROLLO: lo enciende main.go con
// PLATFORM_ORDERS_SIMULATED, que config.Validate rechaza fuera de desarrollo.
func (s *UberIntegrationService) Simulate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sim = newSimulatedIntegration()
}

func (s *UberIntegrationService) manager(ctx context.Context) (IntegrationManager, error) {
	s.mu.Lock()
	sim := s.sim
	s.mu.Unlock()
	if sim != nil {
		return sim, nil
	}
	return s.managers.IntegrationManagerFor(ctx, domain.UberPlatformName)
}

// purge tira lo vencido. Llamar con s.mu tomado.
func (s *UberIntegrationService) purge(now time.Time) {
	for k, v := range s.starts {
		if !now.Before(v.expires) {
			delete(s.starts, k)
		}
	}
	for k, v := range s.attempts {
		if !now.Before(v.expires) {
			delete(s.attempts, k)
		}
	}
}

// Start abre una conexión y devuelve a dónde mandar a la persona a iniciar sesión en Uber.
func (s *UberIntegrationService) Start(ctx context.Context, company, user int64) (string, error) {
	m, err := s.manager(ctx)
	if err != nil {
		return "", err
	}
	state, verifier := domain.NewOAuthToken(), domain.NewOAuthToken()
	now := s.now()
	s.mu.Lock()
	s.purge(now)
	s.starts[state] = connectStart{company: company, user: user, verifier: verifier, expires: now.Add(domain.ConnectAttemptTTL)}
	s.mu.Unlock()
	return m.AuthorizeURL(s.redirectURI, state, domain.PKCEChallenge(verifier)), nil
}

// Return atiende el regreso de Uber: solo confía en `code` y `state` (o el error de la persona). El
// state se valida contra la sesión ANTES de canjear nada, y se consume aunque el canje falle.
func (s *UberIntegrationService) Return(ctx context.Context, company, user int64, state, code, uberError string) (ConnectReturn, error) {
	now := s.now()
	s.mu.Lock()
	st, ok := s.starts[state]
	valid := ok && now.Before(st.expires) && st.company == company && st.user == user
	if valid {
		delete(s.starts, state)
	}
	s.mu.Unlock()
	if !valid {
		return ConnectReturn{}, domain.ErrConnectAttemptInvalid
	}
	if uberError != "" {
		return ConnectReturn{}, domain.ErrPlatformAuthorizationDenied
	}
	if code == "" || len(code) > 2048 {
		return ConnectReturn{}, domain.ErrConnectAttemptInvalid
	}
	m, err := s.manager(ctx)
	if err != nil {
		return ConnectReturn{}, err
	}
	token, err := m.ExchangeCode(ctx, code, s.redirectURI, st.verifier)
	if err != nil {
		return ConnectReturn{}, err
	}
	stores, err := m.MerchantStores(ctx, token)
	if err != nil {
		return ConnectReturn{}, err
	}
	stores, err = s.markStores(ctx, stores)
	if err != nil {
		return ConnectReturn{}, err
	}
	a := &connectAttempt{company: company, user: user, token: token, stores: map[string]string{}, expires: now.Add(domain.ConnectAttemptTTL)}
	for _, st := range stores {
		a.stores[st.ExternalStoreID] = st.Name
	}
	id := domain.NewOAuthToken()
	s.mu.Lock()
	s.purge(now)
	s.attempts[id] = a
	s.mu.Unlock()
	return ConnectReturn{Attempt: id, Stores: stores}, nil
}

// markStores quita las tiendas con id inválido y dice cuáles ya están conectadas aquí y a qué
// sucursal se ligarían.
func (s *UberIntegrationService) markStores(ctx context.Context, in []domain.MerchantStore) ([]domain.MerchantStore, error) {
	q := s.store.QC(ctx)
	conns, err := q.ListPlatformConnections(ctx)
	if err != nil {
		return nil, fmt.Errorf("leer las tiendas: %w", err)
	}
	type mine struct {
		active bool
		branch string
	}
	known := map[string]mine{}
	for _, c := range conns {
		if c.PlatformName == domain.UberPlatformName {
			known[c.ExternalStoreID] = mine{c.IsActive, c.BranchName}
		}
	}
	current, err := q.CurrentBranchName(ctx)
	if err != nil {
		// Con dos sucursales y sin selector, no hay a cuál ligar una tienda nueva: se dice vacío y el
		// alta lo rechaza igual que el alta de siempre.
		slog.WarnContext(ctx, "platform_connect_branch_unresolved", "error", err)
		current = ""
	}
	out := []domain.MerchantStore{}
	for _, st := range in {
		if !domain.ValidMerchantStoreID(st.ExternalStoreID) {
			continue
		}
		st.BranchName = current
		if k, ok := known[st.ExternalStoreID]; ok {
			st.AlreadyConnected, st.BranchName = k.active, k.branch
		}
		out = append(out, st)
	}
	return out, nil
}

// Activate conecta en Uber la tienda elegida y la da de alta (o la reactiva) en el POS, en una sola
// transacción: si Uber no confirma, no queda tienda ni bitácora.
//
// shortcut: la llamada a Uber (hasta 10 s) ocurre con la transacción abierta y ocupa una conexión
// del pool; si Uber confirma y el commit falla, la tienda queda conectada allá y no aquí (volver a
// conectar lo arregla: el alta es idempotente). Conectar es raro y va limitado por usuario; si algún
// día no, llamar a Uber primero y dar de alta después.
func (s *UberIntegrationService) Activate(ctx context.Context, company, user int64, attempt, storeID string) (ConnectedStore, error) {
	now := s.now()
	s.mu.Lock()
	a, ok := s.attempts[attempt]
	valid := ok && now.Before(a.expires) && a.company == company && a.user == user
	var name string
	if valid {
		name, valid = a.stores[storeID]
	}
	s.mu.Unlock()
	if !valid {
		return ConnectedStore{}, domain.ErrConnectAttemptInvalid
	}
	m, err := s.manager(ctx)
	if err != nil {
		return ConnectedStore{}, err
	}
	label := storeLabel(name)
	var out ConnectedStore
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		taken, err := q.StoreActiveInOtherCompany(ctx, db.StoreActiveInOtherCompanyParams{
			PlatformName: domain.UberPlatformName, ExternalStoreID: storeID, CompanyID: company})
		if err != nil {
			return fmt.Errorf("revisar la tienda en otros negocios: %w", err)
		}
		if taken {
			return domain.ErrPlatformStoreTaken
		}
		pid, err := q.GetDeliveryPlatformIDByName(ctx, domain.UberPlatformName)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w (%s)", domain.ErrPlataformaSinCredenciales, domain.UberPlatformName)
		}
		if err != nil {
			return fmt.Errorf("leer la plataforma: %w", err)
		}
		row, err := q.UpsertPlatformConnection(ctx, db.UpsertPlatformConnectionParams{
			DeliveryPlatformID: pid, ExternalStoreID: storeID, Label: label})
		if err != nil {
			return fmt.Errorf("dar de alta la tienda: %w", err)
		}
		who := user
		if err := auditEntity(ctx, q, domain.AuditPlatformStoreConnected, "platform_connection", row.ID, &row.BranchID, &who,
			nil, map[string]any{"store": label, "reactivated": row.Reactivated}); err != nil {
			return err
		}
		out = ConnectedStore{ConnectionID: row.ID, Label: label, Reactivated: row.Reactivated}
		return m.ActivateIntegration(ctx, a.token, storeID, fmt.Sprintf("egb-%d", row.ID), fmt.Sprintf("egb-c%d", company))
	})
	if err != nil {
		return ConnectedStore{}, err
	}
	s.mu.Lock()
	delete(s.attempts, attempt)
	s.mu.Unlock()
	return out, nil
}

// storeLabel: el nombre de la tienda en la plataforma, recortado a lo que cabe en la conexión.
func storeLabel(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return domain.UberPlatformName
	}
	for utf8.RuneCountInString(name) > 60 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// connection lee la tienda bajo RLS. La de otra empresa, inactiva o que no es de Uber no existe
// para quien pregunta: 404, sin decir cuál de las tres.
func (s *UberIntegrationService) connection(ctx context.Context, id int64) (db.GetPlatformConnectionRow, error) {
	c, err := s.store.QC(ctx).GetPlatformConnection(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!c.IsActive || c.PlatformName != domain.UberPlatformName)) {
		return c, fmt.Errorf("%w: tienda %d", domain.ErrNotFound, id)
	}
	if err != nil {
		return c, fmt.Errorf("leer la tienda %d: %w", id, err)
	}
	return c, nil
}

// Integration lee la configuración de la integración de una tienda conectada.
func (s *UberIntegrationService) Integration(ctx context.Context, id int64) (domain.PlatformIntegration, error) {
	c, err := s.connection(ctx, id)
	if err != nil {
		return domain.PlatformIntegration{}, err
	}
	m, err := s.manager(ctx)
	if err != nil {
		return domain.PlatformIntegration{}, err
	}
	r, err := m.IntegrationConfig(ctx, c.ExternalStoreID)
	if err != nil {
		return domain.PlatformIntegration{}, err
	}
	r.ConnectionID, r.CheckedAt = c.ID, s.now()
	return r, nil
}

// Update enciende o apaga recibir pedidos y los avisos de entrega (nil = no cambiar). La bitácora se
// escribe en la transacción de la llamada: si Uber no confirma, no queda renglón.
//
// shortcut: igual que Activate, la llamada a Uber ocurre con la transacción abierta.
func (s *UberIntegrationService) Update(ctx context.Context, id int64, ordersEnabled, deliveryNotices *bool, actor int64) (domain.PlatformIntegration, error) {
	if ordersEnabled == nil && deliveryNotices == nil {
		return domain.PlatformIntegration{}, fmt.Errorf("%w: no hay nada que cambiar", domain.ErrValidation)
	}
	c, err := s.connection(ctx, id)
	if err != nil {
		return domain.PlatformIntegration{}, err
	}
	m, err := s.manager(ctx)
	if err != nil {
		return domain.PlatformIntegration{}, err
	}
	before, err := m.IntegrationConfig(ctx, c.ExternalStoreID)
	if err != nil {
		return domain.PlatformIntegration{}, err
	}
	after := before
	if ordersEnabled != nil {
		after.OrdersEnabled = *ordersEnabled
	}
	if deliveryNotices != nil {
		after.DeliveryNotices = *deliveryNotices
	}
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		who := actor
		if err := auditEntity(ctx, q, domain.AuditPlatformStoreIntegrationChanged, "platform_connection", c.ID, &c.BranchID, &who,
			map[string]any{"ordersEnabled": before.OrdersEnabled, "deliveryNotices": before.DeliveryNotices},
			map[string]any{"store": c.Label, "ordersEnabled": after.OrdersEnabled, "deliveryNotices": after.DeliveryNotices}); err != nil {
			return err
		}
		return m.UpdateIntegration(ctx, c.ExternalStoreID, ordersEnabled, deliveryNotices)
	})
	if err != nil {
		return domain.PlatformIntegration{}, err
	}
	return s.Integration(ctx, id)
}

// Disconnect quita la app de la tienda en Uber y deja la tienda inactiva en el POS.
//
// Primero se apaga la tienda aquí y se cuentan sus pedidos por aceptar; apagada, el aviso de Uber
// ya no la encuentra. Se vuelven a contar DESPUÉS del commit: un aviso que leyó la tienda activa
// antes del commit pudo insertar un pedido entre el conteo y el commit (revisión de código), y sin
// esta segunda cuenta ese pedido quedaría sin poder aceptarse. Si Uber no confirma, se vuelve a
// encender.
func (s *UberIntegrationService) Disconnect(ctx context.Context, id int64, confirm string, actor int64) error {
	c, err := s.connection(ctx, id)
	if err != nil {
		return err
	}
	if !domain.DisconnectConfirmed(c.Label, confirm) {
		return fmt.Errorf("%w: el nombre escrito no es el de la tienda", domain.ErrValidation)
	}
	m, err := s.manager(ctx)
	if err != nil {
		return err
	}
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		// Desconectada, nadie podría reactivar lo que el POS agotó (spec 123).
		locked, err := q.LockConnectionForMenu(ctx, c.ID)
		if err != nil {
			return fmt.Errorf("tomar la tienda: %w", err)
		}
		if err := menuStillHeld(ctx, q, c.ID, locked.MenuManager); err != nil {
			return err
		}
		if _, err := q.SetPlatformConnectionActive(ctx, db.SetPlatformConnectionActiveParams{ID: c.ID, IsActive: false}); err != nil {
			return fmt.Errorf("apagar la tienda: %w", err)
		}
		return pendingOrders(ctx, q, c.ID, s.now())
	})
	if err != nil {
		return err
	}
	if err := pendingOrders(ctx, s.store.QC(ctx), c.ID, s.now()); err != nil {
		s.reactivate(ctx, c.ID)
		return err
	}
	if err := m.RemoveIntegration(ctx, c.ExternalStoreID); err != nil && !errors.Is(err, domain.ErrPlatformStoreNotConnected) {
		s.reactivate(ctx, c.ID)
		return err
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		who := actor
		return auditEntity(ctx, q, domain.AuditPlatformStoreDisconnected, "platform_connection", c.ID, &c.BranchID, &who,
			nil, map[string]any{"store": c.Label})
	})
}

func pendingOrders(ctx context.Context, q *db.Queries, connection int64, now time.Time) error {
	n, err := q.CountPendingIncomingOrdersOfConnection(ctx, db.CountPendingIncomingOrdersOfConnectionParams{ConnectionID: connection, Now: now})
	if err != nil {
		return fmt.Errorf("contar pedidos por aceptar: %w", err)
	}
	if n > 0 {
		return domain.PendingOrdersError{Count: n}
	}
	return nil
}

// reactivate vuelve a encender una tienda que no se pudo desconectar. Con un contexto propio: si el
// request se cortó mientras Uber respondía, ese contexto ya no sirve, y la tienda quedaría apagada
// aquí y conectada en Uber, perdiendo pedidos en silencio.
func (s *UberIntegrationService) reactivate(ctx context.Context, id int64) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := s.store.QC(rctx).SetPlatformConnectionActive(rctx, db.SetPlatformConnectionActiveParams{ID: id, IsActive: true}); err != nil {
		slog.ErrorContext(rctx, "platform_disconnect_rollback_failed", "connection_id", id, "error", err)
	}
}

// simulatedIntegration es Uber en memoria para probar en local. Su liga de autorización regresa
// directo a la pantalla de regreso (relativa: en local APP_BASE_URL puede apuntar a otro lado).
type simulatedIntegration struct {
	mu      sync.Mutex
	configs map[string]domain.PlatformIntegration
}

func newSimulatedIntegration() *simulatedIntegration {
	return &simulatedIntegration{configs: map[string]domain.PlatformIntegration{}}
}

func (s *simulatedIntegration) AuthorizeURL(_, state, _ string) string {
	return UberReturnPath + "?" + url.Values{"code": {"simulated"}, "state": {state}}.Encode()
}

func (s *simulatedIntegration) ExchangeCode(context.Context, string, string, string) (string, error) {
	return "simulated-user-token", nil
}

func (s *simulatedIntegration) MerchantStores(context.Context, string) ([]domain.MerchantStore, error) {
	return []domain.MerchantStore{
		{ExternalStoreID: "simulated-centro", Name: "Tienda de prueba Centro", Address: "Av. Juárez 120, Centro"},
		{ExternalStoreID: "simulated-norte", Name: "Tienda de prueba Norte", Address: "Calle Roble 45, Las Lomas"},
	}, nil
}

func (s *simulatedIntegration) ActivateIntegration(_ context.Context, _, storeID, _, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.configs[storeID] = domain.PlatformIntegration{DeliveryNotices: true}
	return nil
}

func (s *simulatedIntegration) IntegrationConfig(_ context.Context, storeID string) (domain.PlatformIntegration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.configs[storeID]; ok {
		return c, nil
	}
	// Una tienda que ya estaba conectada (un respaldo restaurado) se simula operando.
	return domain.PlatformIntegration{OrdersEnabled: true, DeliveryNotices: true}, nil
}

func (s *simulatedIntegration) UpdateIntegration(ctx context.Context, storeID string, orders, notices *bool) error {
	c, _ := s.IntegrationConfig(ctx, storeID)
	if orders != nil {
		c.OrdersEnabled = *orders
	}
	if notices != nil {
		c.DeliveryNotices = *notices
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.configs[storeID] = c
	return nil
}

func (s *simulatedIntegration) RemoveIntegration(_ context.Context, storeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.configs, storeID)
	return nil
}
