package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// StoreStatusManager es lo que una plataforma sabe hacer con el estado de su tienda (spec 115).
//
// Interfaz aparte de PlatformClient, igual que StoreAuthorizer: hoy solo Uber la ofrece, y el
// servicio la pide con una aserción en vez de ensanchar lo que toda plataforma debe saber hacer.
type StoreStatusManager interface {
	StoreStatus(ctx context.Context, store string) (domain.PlatformStoreReading, error)
	// SetStoreStatus pausa hasta `until`; con nil, reabre.
	SetStoreStatus(ctx context.Context, store string, until *time.Time) error
	SetPrepTime(ctx context.Context, store string, seconds int) error
}

// StoreStatusManagers entrega el de la empresa del contexto. Interfaz y no el servicio de
// credenciales concreto: las pruebas ponen una tienda falsa sin armar credenciales cifradas.
type StoreStatusManagers interface {
	StoreStatusManagerFor(ctx context.Context, platform string) (StoreStatusManager, error)
}

// StoreStatusManagerFor devuelve el gestor de tienda de la plataforma para la empresa del contexto,
// o ErrPlatformFeatureUnsupported si esa plataforma no lo ofrece desde aquí.
func (s *PlatformCredentialsService) StoreStatusManagerFor(ctx context.Context, platform string) (StoreStatusManager, error) {
	c, err := s.clientFor(ctx, platform)
	if err != nil {
		return nil, err
	}
	m, ok := c.(StoreStatusManager)
	if !ok {
		return nil, fmt.Errorf("%w: %s no cambia el estado de su tienda desde aquí", domain.ErrPlatformFeatureUnsupported, platform)
	}
	return m, nil
}

// storeStatusTTL: cuánto se reusa la última lectura de una tienda. Varias tabletas en Pedidos
// preguntan cada 45 s y Uber no documenta su límite; 15 s + 45 s deja el peor caso sin aviso en un
// minuto (SC-002).
//
// ponytail: caché en memoria del proceso. Con varias réplicas cada una pregunta por su lado; el
// camino, si algún día hay varias, es Redis, que ya es caché compartida. Al vencer, las tabletas
// que pregunten en el mismo instante se juntan en una sola lectura (singleflight).
const storeStatusTTL = 15 * time.Second

type cachedStore struct {
	reading domain.PlatformStoreReading
	at      time.Time
}

// PlatformStoreStatusService consulta y cambia el estado de las tiendas de Uber Eats de la empresa.
// El estado vive en Uber: aquí no se guarda más que la última lectura, unos segundos.
type PlatformStoreStatusService struct {
	store    *store.Store
	managers StoreStatusManagers
	now      func() time.Time

	mu        sync.Mutex
	cache     map[int64]cachedStore // por conexión: su id es global, y solo se llega a él por RLS
	inflight  singleflight.Group
	simulated map[int64]domain.PlatformStoreReading
}

func NewPlatformStoreStatusService(s *store.Store, m StoreStatusManagers, now func() time.Time) *PlatformStoreStatusService {
	if now == nil {
		now = time.Now
	}
	return &PlatformStoreStatusService{store: s, managers: m, now: now, cache: map[int64]cachedStore{}}
}

// Simulate guarda el estado en memoria en vez de hablar con Uber. SOLO DESARROLLO: lo enciende
// main.go con PLATFORM_ORDERS_SIMULATED, que config.Validate rechaza fuera de desarrollo.
func (s *PlatformStoreStatusService) Simulate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.simulated = map[int64]domain.PlatformStoreReading{}
}

// Forget descarta la última lectura de una tienda: llegó el aviso de Uber de que cambió.
func (s *PlatformStoreStatusService) Forget(connection int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, connection)
}

// List devuelve el estado de cada tienda activa de Uber Eats de la empresa. Un fallo de Uber en una
// tienda va en su `problem`; no tumba la lista ni inventa un estado.
func (s *PlatformStoreStatusService) List(ctx context.Context) ([]domain.PlatformStoreStatus, error) {
	conns, err := s.store.QC(ctx).ListPlatformConnections(ctx)
	if err != nil {
		return nil, fmt.Errorf("leer las tiendas: %w", err)
	}
	out := []domain.PlatformStoreStatus{}
	for _, c := range conns {
		if !c.IsActive || c.PlatformName != domain.UberPlatformName {
			continue
		}
		out = append(out, s.status(ctx, c.ID, c.ExternalStoreID, c.Label))
	}
	return out, nil
}

// Pause pausa la tienda por una de las duraciones de la lista.
func (s *PlatformStoreStatusService) Pause(ctx context.Context, connection int64, duration string, actor int64) (domain.PlatformStoreStatus, error) {
	d, err := domain.ParsePauseDuration(duration)
	if err != nil {
		return domain.PlatformStoreStatus{}, err
	}
	c, err := s.connection(ctx, connection)
	if err != nil {
		return domain.PlatformStoreStatus{}, err
	}
	tz, err := s.store.QC(ctx).GetBusinessTimezone(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		tz = domain.DefaultTimezone
	case err != nil:
		// Con la zona por omisión, «resto del día» mandaría a Uber una hora de regreso equivocada.
		return domain.PlatformStoreStatus{}, fmt.Errorf("leer la zona del negocio: %w", err)
	}
	until := domain.PauseUntil(s.now(), domain.LoadBusinessLocation(tz), d)
	after := map[string]any{"store": c.Label, "duration": string(d), "until": until}
	return s.write(ctx, c, domain.AuditPlatformStorePaused, actor, nil, after, func(m StoreStatusManager) error {
		return m.SetStoreStatus(ctx, c.ExternalStoreID, &until)
	}, func(r *domain.PlatformStoreReading) {
		*r = domain.PlatformStoreReading{Status: "OFFLINE", OfflineReason: "PAUSED_BY_API_INTEGRATION", OfflineUntil: &until, PrepSeconds: r.PrepSeconds}
	})
}

// Reopen reabre la tienda. Si Uber no lo permite (falla detectada) responde
// domain.ErrPlatformStoreReopenBlocked y no queda nada en la bitácora.
func (s *PlatformStoreStatusService) Reopen(ctx context.Context, connection, actor int64) (domain.PlatformStoreStatus, error) {
	c, err := s.connection(ctx, connection)
	if err != nil {
		return domain.PlatformStoreStatus{}, err
	}
	return s.write(ctx, c, domain.AuditPlatformStoreReopened, actor, nil, map[string]any{"store": c.Label}, func(m StoreStatusManager) error {
		return m.SetStoreStatus(ctx, c.ExternalStoreID, nil)
	}, func(r *domain.PlatformStoreReading) {
		*r = domain.PlatformStoreReading{Status: "ONLINE", PrepSeconds: r.PrepSeconds}
	})
}

// SetPrepTime cambia el tiempo de preparación por omisión, en minutos (5 a 180, de 5 en 5).
func (s *PlatformStoreStatusService) SetPrepTime(ctx context.Context, connection int64, minutes int, actor int64) (domain.PlatformStoreStatus, error) {
	if !domain.ValidPrepMinutes(minutes) {
		return domain.PlatformStoreStatus{}, fmt.Errorf("%w: tiempo de preparación de %d min", domain.ErrValidation, minutes)
	}
	c, err := s.connection(ctx, connection)
	if err != nil {
		return domain.PlatformStoreStatus{}, err
	}
	// El «antes» sale de la última lectura, si hay: preguntarle a Uber solo para la bitácora es una
	// llamada más en el camino de quien espera.
	var before any
	s.mu.Lock()
	if prev, ok := s.cache[c.ID]; ok && prev.reading.PrepSeconds != nil {
		before = map[string]any{"minutes": (*prev.reading.PrepSeconds + 59) / 60}
	}
	s.mu.Unlock()
	seconds := minutes * 60
	return s.write(ctx, c, domain.AuditPlatformStorePrepTimeChanged, actor, before,
		map[string]any{"store": c.Label, "minutes": minutes}, func(m StoreStatusManager) error {
			return m.SetPrepTime(ctx, c.ExternalStoreID, seconds)
		}, func(r *domain.PlatformStoreReading) { r.PrepSeconds = &seconds })
}

// connection lee la tienda bajo RLS. La de otra empresa, inactiva o que no es de Uber no existe
// para quien pregunta: 404, sin decir cuál de las tres.
func (s *PlatformStoreStatusService) connection(ctx context.Context, id int64) (db.GetPlatformConnectionRow, error) {
	c, err := s.store.QC(ctx).GetPlatformConnection(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!c.IsActive || c.PlatformName != domain.UberPlatformName)) {
		return c, fmt.Errorf("%w: tienda %d", domain.ErrNotFound, id)
	}
	if err != nil {
		return c, fmt.Errorf("leer la tienda %d: %w", id, err)
	}
	return c, nil
}

// write registra la bitácora y le pide el cambio a Uber DENTRO de la misma transacción: si Uber no
// confirma, el renglón se deshace y la bitácora no dice que se pausó una tienda que sigue abierta.
// Después vuelve a leer el estado, que es la única forma de interpretarlo.
//
// ponytail: si Uber confirma y el commit falla, la tienda queda cambiada sin renglón. Es la ventana
// de un commit, y el estado se sigue viendo bien porque se le pregunta a Uber.
func (s *PlatformStoreStatusService) write(ctx context.Context, c db.GetPlatformConnectionRow, action domain.AuditAction,
	actor int64, before, after any, call func(StoreStatusManager) error, simulate func(*domain.PlatformStoreReading)) (domain.PlatformStoreStatus, error) {
	var m StoreStatusManager
	if !s.isSimulated() {
		var err error
		if m, err = s.managers.StoreStatusManagerFor(ctx, domain.UberPlatformName); err != nil {
			return domain.PlatformStoreStatus{}, err
		}
	}
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		var who *int64
		if actor > 0 {
			who = &actor
		}
		if err := auditEntity(ctx, q, action, "platform_connection", c.ID, &c.BranchID, who, before, after); err != nil {
			return err
		}
		if m == nil {
			s.mu.Lock()
			r := s.simulatedReading(c.ID)
			simulate(&r)
			s.simulated[c.ID] = r
			s.mu.Unlock()
			return nil
		}
		return call(m)
	})
	if err != nil {
		return domain.PlatformStoreStatus{}, err
	}
	s.Forget(c.ID)
	return s.status(ctx, c.ID, c.ExternalStoreID, c.Label), nil
}

func (s *PlatformStoreStatusService) isSimulated() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.simulated != nil
}

// simulatedReading: una tienda simulada nace abierta con 15 min. Llamar con s.mu tomado.
func (s *PlatformStoreStatusService) simulatedReading(connection int64) domain.PlatformStoreReading {
	if r, ok := s.simulated[connection]; ok {
		return r
	}
	return domain.PlatformStoreReading{Status: "ONLINE", PrepSeconds: new(900)}
}

// status lee (o reusa) el estado de una tienda y lo traduce.
func (s *PlatformStoreStatusService) status(ctx context.Context, connection int64, storeID, label string) domain.PlatformStoreStatus {
	now := s.now()
	reading, err := s.read(ctx, connection, storeID, now)
	if err != nil {
		slog.WarnContext(ctx, "platform_store_status_unavailable", "connection_id", connection, "error", err)
		return domain.PlatformStoreStatus{ConnectionID: connection, Label: label, CheckedAt: now, Problem: storeProblemOf(err)}
	}
	st := domain.StoreStatusFrom(reading)
	st.ConnectionID, st.Label, st.CheckedAt = connection, label, now
	return st
}

func (s *PlatformStoreStatusService) read(ctx context.Context, connection int64, storeID string, now time.Time) (domain.PlatformStoreReading, error) {
	s.mu.Lock()
	if s.simulated != nil {
		r := s.simulatedReading(connection)
		s.mu.Unlock()
		return r, nil
	}
	if c, ok := s.cache[connection]; ok && now.Sub(c.at) < storeStatusTTL {
		s.mu.Unlock()
		return c.reading, nil
	}
	s.mu.Unlock()

	// El evento de cambio llega a todas las tabletas juntas: una sola lectura por tienda a la vez.
	v, err, _ := s.inflight.Do(strconv.FormatInt(connection, 10), func() (any, error) {
		m, err := s.managers.StoreStatusManagerFor(ctx, domain.UberPlatformName)
		if err != nil {
			return domain.PlatformStoreReading{}, err
		}
		r, err := m.StoreStatus(ctx, storeID)
		if err != nil {
			return r, err
		}
		s.mu.Lock()
		s.cache[connection] = cachedStore{reading: r, at: now}
		s.mu.Unlock()
		return r, nil
	})
	return v.(domain.PlatformStoreReading), err
}

// storeProblemOf traduce un fallo a lo que la pantalla sabe decir. Lo que no se reconoce es «Uber
// no respondió»: nunca un estado.
func storeProblemOf(err error) domain.StoreProblem {
	switch {
	case errors.Is(err, domain.ErrPlataformaSinCredenciales), errors.Is(err, domain.ErrPlatformFeatureUnsupported):
		return domain.StoreProblemNotConnected
	case errors.Is(err, domain.ErrCredentialsUnreadable):
		return domain.StoreProblemNeedsRecapture
	case errors.Is(err, domain.ErrCredentialsMissingScopes):
		return domain.StoreProblemMissingPermission
	case errors.Is(err, domain.ErrCredentialsRejected):
		return domain.StoreProblemCredentialsRejected
	default:
		return domain.StoreProblemUnavailable
	}
}
