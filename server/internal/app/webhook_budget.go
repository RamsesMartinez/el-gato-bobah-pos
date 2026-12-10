package app

import (
	"sync"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// Topes del registro de avisos NO autenticados (spec 106, research R4). Lo no autenticado lo fabrica
// cualquiera desde una puerta pública y nada se poda: sin topes, un barrido llena el disco de la VM
// y Postgres deja de aceptar escrituras para todo el POS.
const (
	anonRowsPerMinute   = 60
	anonBodiesPerMinute = 30
	anonRowsPerDay      = 5000
	anonBodyBytesPerDay = 20 << 20
	// storeRowsPerMinute: una tienda conectada aquí tiene presupuesto propio. Son pocas y reales, y
	// la falla más probable de un aviso legítimo es su llave rotada. Su identificador es público
	// (sale en la URL de la tienda), así que también lleva techo diario, por tienda y de bytes.
	storeRowsPerMinute   = 20
	storeRowsPerDay      = 1000
	knownBodyBytesPerDay = 20 << 20
)

// webhookBudget decide qué se guarda de lo no autenticado.
//
// ponytail: los contadores viven en memoria y son POR PROCESO (durante una subida azul/verde hay
// dos, y el tope efectivo es el doble). Si un barrido real lo pide, se mueven a Redis.
type webhookBudget struct {
	mu  sync.Mutex
	now func() time.Time

	minute        time.Time
	day           time.Time
	anonRows      int
	anonBodies    int
	anonRowsDay   int
	anonBytesDay  int
	knownBytesDay int
	storeRows     map[string]int
	storeRowsDay  map[string]int
	dropped       map[string]int64 // del minuto en curso
	droppedToTell map[string]int64 // de los minutos cerrados, hasta que alguien los reporte
}

// budgetDecision: si el aviso deja renglón y si el renglón lleva cuerpo.
type budgetDecision struct{ write, keepBody bool }

func newWebhookBudget(now func() time.Time) *webhookBudget {
	if now == nil {
		now = time.Now
	}
	return &webhookBudget{now: now, storeRows: map[string]int{}, storeRowsDay: map[string]int{}, dropped: map[string]int64{}, droppedToTell: map[string]int64{}}
}

// admit decides whether to record a notice. `authenticated` es un HECHO del servicio (la firma
// validó), no algo que se deduzca de la razón: un fallo de la base antes de la firma también sale
// como «no se pudo procesar», y no es auténtico.
func (b *webhookBudget) admit(platform string, reason domain.WebhookReason, authenticated, knownStore bool, storeID string, bodyLen int) budgetDecision {
	if authenticated {
		return budgetDecision{write: true, keepBody: true}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll()

	keepBody := reason != domain.ReasonPlatformDisabled
	if knownStore {
		if b.storeRows[storeID] >= storeRowsPerMinute || b.storeRowsDay[storeID] >= storeRowsPerDay {
			b.dropped[platform+"/"+string(reason)]++
			return budgetDecision{}
		}
		b.storeRows[storeID]++
		b.storeRowsDay[storeID]++
		if keepBody && b.knownBytesDay+bodyLen <= knownBodyBytesPerDay {
			b.knownBytesDay += bodyLen
			return budgetDecision{write: true, keepBody: true}
		}
		return budgetDecision{write: true}
	}
	if b.anonRows >= anonRowsPerMinute || b.anonRowsDay >= anonRowsPerDay {
		b.dropped[platform+"/"+string(reason)]++
		return budgetDecision{}
	}
	b.anonRows++
	b.anonRowsDay++
	if keepBody && b.anonBodies < anonBodiesPerMinute && b.anonBytesDay+bodyLen <= anonBodyBytesPerDay {
		b.anonBodies++
		b.anonBytesDay += bodyLen
		return budgetDecision{write: true, keepBody: true}
	}
	return budgetDecision{write: true}
}

// roll renueva los cupos al cambiar de minuto o de día. Lo descartado en el minuto que cierra queda
// esperando a takeDropped.
func (b *webhookBudget) roll() {
	now := b.now()
	minute := now.Truncate(time.Minute)
	if !minute.Equal(b.minute) {
		for k, v := range b.dropped {
			b.droppedToTell[k] += v
		}
		b.minute, b.anonRows, b.anonBodies = minute, 0, 0
		b.storeRows, b.dropped = map[string]int{}, map[string]int64{}
	}
	y, m, d := now.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	if !day.Equal(b.day) {
		b.day, b.anonRowsDay, b.anonBytesDay, b.knownBytesDay = day, 0, 0, 0
		b.storeRowsDay = map[string]int{}
	}
}

// takeDropped returns what was dropped in closed minutes, by "platform/reason", and forgets it.
func (b *webhookBudget) takeDropped() map[string]int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll()
	out := b.droppedToTell
	b.droppedToTell = map[string]int64{}
	return out
}
