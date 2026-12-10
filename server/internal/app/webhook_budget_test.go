package app

import (
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func newTestBudget() (*webhookBudget, *fakeClock) {
	c := &fakeClock{t: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	return newWebhookBudget(c.now), c
}

// LO AUTÉNTICO NO TIENE TOPE: es lo que el dueño quiere completo, «ni un pedido menos».
func TestBudgetNeverLimitsAuthenticatedNotices(t *testing.T) {
	b, _ := newTestBudget()
	for range 1000 {
		if d := b.admit("Uber Eats", "", true, false, "", 60000); !d.write || !d.keepBody {
			t.Fatal("un aviso autenticado se quedó sin renglón o sin cuerpo por el tope anti-abuso")
		}
	}
}

// UN BARRIDO ANÓNIMO: el 31º cuerpo del minuto ya no se guarda, el 61º renglón tampoco, y el
// excedente queda contado para el log.
func TestBudgetCapsAnonymousNoticesPerMinute(t *testing.T) {
	b, c := newTestBudget()
	var rows, bodies int
	for range 100 {
		d := b.admit("Uber Eats", domain.ReasonInvalid, false, false, "", 100)
		if d.write {
			rows++
		}
		if d.keepBody {
			bodies++
		}
	}
	if rows != anonRowsPerMinute || bodies != anonBodiesPerMinute {
		t.Fatalf("renglones = %d (tope %d), cuerpos = %d (tope %d)", rows, anonRowsPerMinute, bodies, anonBodiesPerMinute)
	}
	c.t = c.t.Add(time.Minute)
	dropped := b.takeDropped()
	if dropped["Uber Eats/invalid"] != 40 {
		t.Fatalf("descartados contados = %v, se esperaban 40 de Uber Eats/invalid", dropped)
	}
	if d := b.admit("Uber Eats", domain.ReasonInvalid, false, false, "", 100); !d.write || !d.keepBody {
		t.Fatal("el cupo no se renovó al minuto siguiente")
	}
	if len(b.takeDropped()) != 0 {
		t.Fatal("el conteo de descartados no se reinició después de reportarlo")
	}
}

// SIN PODA, EL TOPE QUE IMPORTA ES EL DIARIO: 5,000 renglones y 20 MB de cuerpos anónimos.
func TestBudgetCapsAnonymousNoticesPerDay(t *testing.T) {
	b, c := newTestBudget()
	var rows, bodyBytes int
	for i := range 20000 {
		if i%anonRowsPerMinute == 0 {
			c.t = c.t.Add(time.Minute)
		}
		d := b.admit("Didi", domain.ReasonUnauthenticated, false, false, "", domain.MaxUnauthenticatedBody)
		if d.write {
			rows++
		}
		if d.keepBody {
			bodyBytes += domain.MaxUnauthenticatedBody
		}
	}
	if rows > anonRowsPerDay || bodyBytes > anonBodyBytesPerDay {
		t.Fatalf("en un día entraron %d renglones (tope %d) y %d bytes de cuerpo (tope %d)", rows, anonRowsPerDay, bodyBytes, anonBodyBytesPerDay)
	}
}

// UNA TIENDA CONECTADA TIENE SU PROPIO PRESUPUESTO: la falla real más probable es su llave rotada, y
// un barrido anónimo no debe desplazar su renglón.
func TestBudgetKnownStoreSurvivesAnonymousFlood(t *testing.T) {
	b, _ := newTestBudget()
	for range 100 {
		b.admit("Uber Eats", domain.ReasonUnauthenticated, false, false, "", 100)
	}
	if d := b.admit("Uber Eats", domain.ReasonUnauthenticated, false, true, "tienda-real", 100); !d.write || !d.keepBody {
		t.Fatal("tras un barrido anónimo, el aviso de una tienda conectada no dejó renglón con cuerpo")
	}
	var rows int
	for range 50 {
		if b.admit("Uber Eats", domain.ReasonUnauthenticated, false, true, "tienda-x", 100).write {
			rows++
		}
	}
	if rows != storeRowsPerMinute {
		t.Fatalf("una tienda escribió %d renglones en un minuto (tope %d)", rows, storeRowsPerMinute)
	}
	if !b.admit("Uber Eats", domain.ReasonUnauthenticated, false, true, "tienda-y", 100).write {
		t.Fatal("el barrido a la tienda X agotó el presupuesto de la tienda Y")
	}
}

// DiDi apagado: el aviso se registra, el cuerpo no.
func TestBudgetDisabledPlatformKeepsNoBody(t *testing.T) {
	b, _ := newTestBudget()
	if d := b.admit("Didi", domain.ReasonPlatformDisabled, false, false, "", 100); !d.write || d.keepBody {
		t.Fatalf("plataforma apagada: write=%v keepBody=%v", d.write, d.keepBody)
	}
}

// UN FALLO ANTES DE LA FIRMA NO ES AUTÉNTICO, aunque su razón sea «no se pudo procesar»: una base
// que falla al buscar la tienda, o un \0 en el identificador, salían como «processing» y se
// guardaban completos y sin tope (revisión de código de la 106).
func TestBudgetCapsUnauthenticatedProcessingFailures(t *testing.T) {
	b, _ := newTestBudget()
	var rows int
	for range 100 {
		if b.admit("Uber Eats", domain.ReasonProcessing, false, false, "", 100).write {
			rows++
		}
	}
	if rows != anonRowsPerMinute {
		t.Fatalf("un fallo previo a la firma escribió %d renglones en un minuto (tope %d)", rows, anonRowsPerMinute)
	}
}

// LA TIENDA CONECTADA TAMBIÉN TIENE TECHO DIARIO: su identificador es público (sale en la URL de la
// tienda), y sin techo un barrido dirigido escribía 20 renglones por minuto todo el día.
func TestBudgetCapsKnownStoresPerDay(t *testing.T) {
	b, c := newTestBudget()
	c.t = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC) // un día completo, sin cruzar la medianoche
	var rows, bytes int
	for i := range 1439 * storeRowsPerMinute {
		if i%storeRowsPerMinute == 0 {
			c.t = c.t.Add(time.Minute)
		}
		d := b.admit("Uber Eats", domain.ReasonUnauthenticated, false, true, "tienda-publica", domain.MaxUnauthenticatedBody)
		if d.write {
			rows++
		}
		if d.keepBody {
			bytes += domain.MaxUnauthenticatedBody
		}
	}
	if rows > storeRowsPerDay || bytes > knownBodyBytesPerDay {
		t.Fatalf("una tienda conectada escribió %d renglones (tope %d) y %d bytes (tope %d) en un día", rows, storeRowsPerDay, bytes, knownBodyBytesPerDay)
	}
}
