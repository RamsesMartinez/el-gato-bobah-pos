package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func mx(t *testing.T) *time.Location {
	t.Helper()
	return LoadBusinessLocation(DefaultTimezone)
}

// El rango de la pantalla se resuelve en la zona del NEGOCIO, no en UTC.
//
// Es el mismo defecto que ya reinició folios a media cena: a las 19:00 de México son las 01:00 del
// día siguiente en UTC, así que "hoy" calculado en UTC devuelve el día equivocado justo en la hora
// de más venta — y el operador ve una pantalla que se ve bien y reporta el día de mañana.
func TestResolveRangeUsaLaZonaDelNegocio(t *testing.T) {
	loc := mx(t)
	// 30 de agosto 19:00 en México = 31 de agosto 01:00 UTC.
	ahora := time.Date(2026, 8, 31, 1, 0, 0, 0, time.UTC)

	r, err := ResolveRange("hoy", time.Time{}, time.Time{}, ahora, loc)
	if err != nil {
		t.Fatalf("hoy: %v", err)
	}
	if r.From.Format(dateOnly) != "2026-08-30" || r.To.Format(dateOnly) != "2026-08-30" {
		t.Fatalf("hoy = %s..%s, quiere 2026-08-30 en los dos: el rango se corrió a UTC",
			r.From.Format(dateOnly), r.To.Format(dateOnly))
	}
}

func TestResolveRangePresets(t *testing.T) {
	loc := mx(t)
	// Miércoles 26 de agosto de 2026, 15:00 en México.
	ahora := time.Date(2026, 8, 26, 21, 0, 0, 0, time.UTC)

	casos := []struct {
		preset, from, to string
	}{
		{"hoy", "2026-08-26", "2026-08-26"},
		{"ayer", "2026-08-25", "2026-08-25"},
		// La semana arranca en LUNES: es como cuenta la semana quien opera el negocio, y con
		// domingo el "esta semana" del lunes en la mañana saldría vacío.
		{"semana", "2026-08-24", "2026-08-26"},
		{"mes", "2026-08-01", "2026-08-26"},
	}
	for _, c := range casos {
		t.Run(c.preset, func(t *testing.T) {
			r, err := ResolveRange(c.preset, time.Time{}, time.Time{}, ahora, loc)
			if err != nil {
				t.Fatalf("%s: %v", c.preset, err)
			}
			if got := r.From.Format(dateOnly); got != c.from {
				t.Fatalf("from = %s, quiere %s", got, c.from)
			}
			if got := r.To.Format(dateOnly); got != c.to {
				t.Fatalf("to = %s, quiere %s", got, c.to)
			}
		})
	}
}

// Un preset desconocido NO cae a "hoy" en silencio. Es la regla que el resto de la frontera ya
// aplica: una pantalla que se ve correcta y reporta un rango que nadie pidió es peor que un error,
// porque nadie la audita.
func TestUnPresetDesconocidoSeRechaza(t *testing.T) {
	if _, err := ResolveRange("el-mes-pasado-pero-solo-martes", time.Time{}, time.Time{}, time.Now(), mx(t)); !errors.Is(err, ErrValidation) {
		t.Fatalf("un preset inventado debe rechazarse, fue %v", err)
	}
}

func TestRangoLibre(t *testing.T) {
	loc := mx(t)
	d := func(s string) time.Time {
		v, err := time.ParseInLocation(dateOnly, s, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	r, err := ResolveRange("rango", d("2026-08-01"), d("2026-08-15"), time.Now(), loc)
	if err != nil {
		t.Fatalf("rango: %v", err)
	}
	if r.From.Format(dateOnly) != "2026-08-01" || r.To.Format(dateOnly) != "2026-08-15" {
		t.Fatalf("rango = %s..%s", r.From.Format(dateOnly), r.To.Format(dateOnly))
	}

	// Invertido: devolvería CERO filas en silencio y el operador creería que no vendió.
	if _, err := ResolveRange("rango", d("2026-08-15"), d("2026-08-01"), time.Now(), loc); !errors.Is(err, ErrValidation) {
		t.Fatalf("un rango invertido debe rechazarse, fue %v", err)
	}

	// Sin cota, un rango de años escanea sin límite en el gigabyte del VPS.
	if _, err := ResolveRange("rango", d("2020-01-01"), d("2026-08-15"), time.Now(), loc); !errors.Is(err, ErrValidation) {
		t.Fatalf("un rango de años debe rechazarse, fue %v", err)
	}
}

func TestSalesFilterValidate(t *testing.T) {
	base := func() SalesFilter {
		return SalesFilter{Sort: "fecha", Dir: "desc", Limit: 20}
	}
	casos := []struct {
		nombre string
		f      func(*SalesFilter)
		quiere bool // true = válido
	}{
		{"el default es válido", func(*SalesFilter) {}, true},
		{"sin estado son todos", func(f *SalesFilter) { f.Status = "" }, true},
		{"un estado real pasa", func(f *SalesFilter) { f.Status = StatusEntregada }, true},
		{"un estado inventado se rechaza", func(f *SalesFilter) { f.Status = "pagando" }, false},
		{"un tipo de venta real pasa", func(f *SalesFilter) { f.ServiceType = "domicilio" }, true},
		{"un tipo inventado se rechaza", func(f *SalesFilter) { f.ServiceType = "mesas" }, false},
		// Sin whitelist, un `sort` desconocido se ignora en silencio y la tabla sale ordenada por
		// otra cosa que la que dice el encabezado.
		{"una columna de orden inventada se rechaza", func(f *SalesFilter) { f.Sort = "total; drop table" }, false},
		{"una dirección inventada se rechaza", func(f *SalesFilter) { f.Dir = "arriba" }, false},
		{"un tamaño de página absurdo se rechaza", func(f *SalesFilter) { f.Limit = 100000 }, false},
		{"página negativa se rechaza", func(f *SalesFilter) { f.Offset = -1 }, false},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			f := base()
			c.f(&f)
			err := f.Validate()
			if c.quiere && err != nil {
				t.Fatalf("debía ser válido, fue %v", err)
			}
			if !c.quiere && !errors.Is(err, ErrValidation) {
				t.Fatalf("debía rechazarse como validación, fue %v", err)
			}
		})
	}
}

// El resumen clasifica cada peso UNA sola vez.
//
// La propina es dinero del personal que pasa por la caja, no ingreso del negocio. La cancelada y la
// reembolsada son ingreso que NO ocurrió. El envío ya está DENTRO del total del pedido. Un resumen
// que los pone como renglones hermanos invita a sumarlos y a inflar la venta del día — la misma
// forma del fondo de caja que se contó una vez por método y dejó $4,500 de faltante sin explicar.
func TestSummarizeSalesClasificaCadaPesoUnaVez(t *testing.T) {
	filas := []StatusTotals{
		{Status: StatusEntregada, Count: 2, Total: d("300"), Tips: d("15"), DeliveryFee: d("20")},
		{Status: StatusCancelada, Count: 1, Total: d("50")},
		{Status: StatusReembolsada, Count: 1, Total: d("80")},
		{Status: StatusAbierta, Count: 1, Total: d("30")},
	}
	// Lo cobrado neto por medio en el periodo: 250 en efectivo, 92 con tarjeta menos 92 devueltos
	// en una devolución.
	porMedio := []MethodNet{{Net: d("250")}, {Net: d("0"), Refunds: d("92"), RefundCount: 1}}

	s := SummarizeSales(filas, porMedio)

	// EL TOTAL ES LO COBRADO NETO, NO LO VENDIDO (spec 029, decisión del dueño). Sumaba el importe
	// de los pedidos: 330 con el abierto sin cobrar adentro y el devuelto completo sin restar.
	if !s.Total.Equal(d("250")) {
		t.Fatalf("total = %s, quiere 250 (Σ medios): se sumó lo vendido, con lo abierto y lo devuelto", s.Total)
	}
	if !s.Tips.Equal(d("15")) {
		t.Fatalf("propinas = %s, quiere 15", s.Tips)
	}
	if s.Cancelled.Count != 1 || !s.Cancelled.Amount.Equal(d("50")) {
		t.Fatalf("canceladas = %+v, quiere 1 por 50", s.Cancelled)
	}
	// Lo devuelto sale de las MISMAS devoluciones que ya restó el desglose por medio, no del estado
	// de los pedidos del periodo: el pedido reembolsado de 80 es de este día, pero su devolución
	// no cayó en él.
	if s.Refunded.Count != 1 || !s.Refunded.Amount.Equal(d("92")) {
		t.Fatalf("reembolsadas = %+v, quiere 1 por 92 (las devoluciones del periodo)", s.Refunded)
	}
	if !s.DeliveryFees.Equal(d("20")) {
		t.Fatalf("envíos = %s, quiere 20", s.DeliveryFees)
	}
	if s.Count != 3 {
		t.Fatalf("conteo = %d, quiere 3 (entregadas + abierta)", s.Count)
	}
	// El ticket promedio es de los PEDIDOS (330/3), no del cobro: dividir el cobro neto entre
	// pedidos mezclaría cobros de otros días con pedidos de éste.
	if !s.Average.Equal(d("110")) {
		t.Fatalf("promedio = %s, quiere 110 (330/3)", s.Average)
	}
}

// EL TOTAL ES LA SUMA DE LOS MEDIOS, AL CENTAVO (SC-001). Un medio que en el periodo solo devolvió
// sale negativo y resta: así la pantalla cuadra con lo que se ve debajo.
func TestNetCollectedIsTheSumOfMethods(t *testing.T) {
	got := NetCollected([]decimal.Decimal{d("2261.33"), d("78"), d("-30.67"), d("16.2")})
	if !got.Equal(d("2324.86")) {
		t.Fatalf("NetCollected = %s, quiere 2324.86", got)
	}
	if !NetCollected(nil).IsZero() {
		t.Fatal("sin medios el total es cero")
	}
}

// Un rango sin ventas no puede reventar: dividir entre cero es la forma más tonta de tumbar una
// pantalla de reportes, y pasa el primer día que alguien abre "ayer" en un día que no se abrió.
// Una devolución hecha HOY de un pedido que NO es de hoy, o parcial sobre un pedido que sigue
// entregado, ya se resta en el desglose por medio. El tile de devoluciones decía {0, 0} porque solo
// miraba pedidos del periodo en estado «reembolsada»: la lista y el resumen dejaban de describir el
// mismo dinero (constitución III).
func TestRefundedComesFromTheRefundsTheMethodsAlreadySubtracted(t *testing.T) {
	filas := []StatusTotals{{Status: StatusEntregada, Count: 1, Total: d("100")}}
	porMedio := []MethodNet{{Net: d("70"), Refunds: d("30"), RefundCount: 1}}

	s := SummarizeSales(filas, porMedio)

	if s.Refunded.Count != 1 || !s.Refunded.Amount.Equal(d("30")) {
		t.Fatalf("reembolsadas = %+v, quiere 1 por 30: el desglose ya restó esa devolución", s.Refunded)
	}
}

func TestSummarizeSalesSinVentas(t *testing.T) {
	s := SummarizeSales(nil, nil)
	if s.Count != 0 || !s.Total.IsZero() || !s.Average.IsZero() {
		t.Fatalf("resumen vacío = %+v, quiere todo en cero", s)
	}
}

// El promedio se redondea a dos decimales como cualquier otro peso de la frontera: 100/3 son
// 33.3333… y una columna numeric(10,2) los rechazaría.
func TestElPromedioSeRedondea(t *testing.T) {
	s := SummarizeSales([]StatusTotals{{Status: StatusEntregada, Count: 3, Total: d("100.02")}}, nil)
	if !s.Average.Equal(d("33.34")) {
		t.Fatalf("promedio = %s, quiere 33.34", s.Average)
	}
}

// "30d" es la ventana con la que nace la pantalla de Reportes, y son TREINTA días contando hoy.
//
// Antes el handler la armaba con `to.AddDate(0,0,-30)`, que son treinta y un días: el encabezado
// decía "últimos 30 días" y la tabla sumaba uno más. La diferencia es chica y por eso nadie la ve —
// que es justamente lo que la vuelve peligrosa cuando alguien compara dos periodos "de 30 días".
func TestElPresetDeTreintaDiasSonTreintaDiasContandoHoy(t *testing.T) {
	loc := mx(t)
	ahora := time.Date(2026, 8, 26, 21, 0, 0, 0, time.UTC) // 26 de agosto, 15:00 en México.

	r, err := ResolveRange("30d", time.Time{}, time.Time{}, ahora, loc)
	if err != nil {
		t.Fatalf("30d: %v", err)
	}
	if got := r.From.Format(dateOnly); got != "2026-07-28" {
		t.Fatalf("from = %s, quiere 2026-07-28", got)
	}
	if got := r.To.Format(dateOnly); got != "2026-08-26" {
		t.Fatalf("to = %s, quiere 2026-08-26", got)
	}
	if dias := int(r.To.Sub(r.From).Hours()/24) + 1; dias != 30 {
		t.Fatalf("el rango mide %d días, quiere 30", dias)
	}
}

// UNA FECHA QUE SE MANDA Y NO SE USA ES UNA PANTALLA QUE MIENTE.
//
// `from`/`to` solo significan algo con `preset=rango`. Con cualquier otro preset se descartaban en
// silencio: `?preset=hoy&from=2026-01-01&to=2026-01-31` contestaba HOY con la pantalla viéndose
// perfecta, que es el mismo modo de falla que el principio V nombra para un parámetro malformado.
// Un parámetro presente que no se puede atender se rechaza.
func TestUnasFechasQueElPresetNoVaAUsarSeRechazan(t *testing.T) {
	loc := mx(t)
	ahora := time.Date(2026, 8, 26, 21, 0, 0, 0, time.UTC)
	ene := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for _, preset := range []string{"", "hoy", "ayer", "semana", "mes", "30d"} {
		t.Run("preset="+preset, func(t *testing.T) {
			if _, err := ResolveRange(preset, ene, ene, ahora, loc); !errors.Is(err, ErrValidation) {
				t.Fatalf("preset %q con fechas: err = %v, quiere ErrValidation", preset, err)
			}
			// Una sola de las dos también: media fecha ignorada engaña igual que dos.
			if _, err := ResolveRange(preset, ene, time.Time{}, ahora, loc); !errors.Is(err, ErrValidation) {
				t.Fatalf("preset %q con solo from: err = %v, quiere ErrValidation", preset, err)
			}
			if _, err := ResolveRange(preset, time.Time{}, ene, ahora, loc); !errors.Is(err, ErrValidation) {
				t.Fatalf("preset %q con solo to: err = %v, quiere ErrValidation", preset, err)
			}
		})
	}
}

// UN DÍA QUE NO HA PASADO NO TIENE VENTAS, y un rango que lo incluye devuelve una pantalla corta o
// vacía que se lee como "no vendimos nada".
//
// La pantalla topa el calendario con el día de hoy, pero un tope de calendario no impide teclear la
// fecha: el navegador marca el campo como inválido y ya. La barrera real es esta.
func TestUnRangoQueTerminaEnElFuturoSeRechaza(t *testing.T) {
	loc := mx(t)
	ahora := time.Date(2026, 9, 3, 21, 0, 0, 0, time.UTC) // 3 de septiembre, 15:00 en México.
	d := func(s string) time.Time {
		v, err := time.ParseInLocation(dateOnly, s, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	if _, err := ResolveRange("rango", d("2026-09-01"), d("2026-10-01"), ahora, loc); !errors.Is(err, ErrValidation) {
		t.Fatalf("un rango que termina en el futuro debe rechazarse, fue %v", err)
	}
	// Hasta HOY inclusive sí: el día de hoy ya empezó a vender.
	if _, err := ResolveRange("rango", d("2026-09-01"), d("2026-09-03"), ahora, loc); err != nil {
		t.Fatalf("un rango que termina hoy debe pasar, fue %v", err)
	}
}

// El "hoy" contra el que se compara es el del NEGOCIO. A las 19:00 de México ya es mañana en UTC:
// con el reloj del servidor, un rango que termina mañana pasaría por bueno justo en la hora de más
// venta, que es cuando alguien lo pediría.
func TestElTopeDelFuturoUsaLaZonaDelNegocio(t *testing.T) {
	loc := mx(t)
	// 3 de septiembre 19:00 en México = 4 de septiembre 01:00 UTC.
	ahora := time.Date(2026, 9, 4, 1, 0, 0, 0, time.UTC)
	d := func(s string) time.Time {
		v, _ := time.ParseInLocation(dateOnly, s, time.UTC)
		return v
	}
	if _, err := ResolveRange("rango", d("2026-09-01"), d("2026-09-04"), ahora, loc); !errors.Is(err, ErrValidation) {
		t.Fatalf("el 4 todavía no es hoy en México; debe rechazarse, fue %v", err)
	}
}

// El filtro de pendientes de folio y la búsqueda por folio.
//
// Los dos son parámetros de FRONTERA, así que la regla que importa es la misma que ya rige al resto
// de esta pantalla: un valor presente y desconocido se RECHAZA, nunca cae a un default. Una pantalla
// que se ve correcta y responde algo que nadie pidió es peor que un error, porque nadie la audita.
func TestElFiltroDePendientesDeFolio(t *testing.T) {
	base := func() SalesFilter {
		return SalesFilter{
			Range: Range{From: time.Now(), To: time.Now()},
			Sort:  "fecha", Dir: "desc", Limit: 20,
		}
	}
	t.Run("ausente no filtra", func(t *testing.T) {
		f := base()
		if err := f.Validate(); err != nil {
			t.Fatalf("sin el parámetro debe pasar: %v", err)
		}
		if f.SoloSinFolio() {
			t.Fatal("sin el parámetro no debe filtrar nada")
		}
	})
	t.Run("pendiente filtra", func(t *testing.T) {
		f := base()
		f.FolioPlataforma = "pendiente"
		if err := f.Validate(); err != nil {
			t.Fatalf("'pendiente' es el único valor conocido y se rechazó: %v", err)
		}
		if !f.SoloSinFolio() {
			t.Fatal("'pendiente' debe filtrar a los pedidos de plataforma sin folio")
		}
	})
	t.Run("un valor desconocido se rechaza", func(t *testing.T) {
		for _, v := range []string{"pendientes", "capturado", "PENDIENTE", "si", "1"} {
			f := base()
			f.FolioPlataforma = v
			if err := f.Validate(); err == nil {
				t.Fatalf("%q se aceptó: caería a 'todos' y la pantalla mostraría un conjunto que nadie pidió", v)
			} else if !errors.Is(err, ErrValidation) {
				t.Fatalf("%q se rechazó pero no como ErrValidation: %v", v, err)
			}
		}
	})
}

func TestLaBusquedaPorFolioSeAcota(t *testing.T) {
	base := func() SalesFilter {
		return SalesFilter{
			Range: Range{From: time.Now(), To: time.Now()},
			Sort:  "fecha", Dir: "desc", Limit: 20,
		}
	}
	t.Run("un folio normal pasa", func(t *testing.T) {
		f := base()
		f.Folio = "4B2E9A10-77C3-4F1E-9E62-0A5C1D3F8B44"
		if err := f.Validate(); err != nil {
			t.Fatalf("el UUID de Uber se rechazó y es el formato más largo que se conoce: %v", err)
		}
		if !f.Buscando() {
			t.Fatal("con folio, la pantalla está buscando y no listando")
		}
	})
	t.Run("más largo que el tope se rechaza", func(t *testing.T) {
		f := base()
		f.Folio = strings.Repeat("x", MaxPlatformRefLen+1)
		if err := f.Validate(); err == nil {
			t.Fatal("un folio más largo que el tope no puede existir en la base, así que buscarlo " +
				"es escanear por nada")
		}
	})
	t.Run("solo espacios se rechaza", func(t *testing.T) {
		f := base()
		f.Folio = "   "
		if err := f.Validate(); err == nil {
			t.Fatal("buscar puros espacios devolvería la lista completa como si nadie hubiera buscado")
		}
	})
}

// PEGAR EL FOLIO CON ESPACIOS ES EL CASO NORMAL, NO EL RARO.
//
// El folio se copia del documento de pago y llega con espacios de los dos lados; el camino de
// ESCRITURA ya lo recorta. Si la BÚSQUEDA no hace lo mismo, la igualdad se compara contra una
// columna que sí está recortada y devuelve cero filas — y cero filas se lee como "ese renglón del
// documento no está capturado", que es un falso negativo silencioso: el operador lo captura otra
// vez y termina con dos pedidos apuntando al mismo depósito.
func TestElFolioQueSeBuscaLlegaRecortado(t *testing.T) {
	f := SalesFilter{
		Range: Range{From: time.Now(), To: time.Now()},
		Sort:  "fecha", Dir: "desc", Limit: 20,
		Folio: "  4B2E9A10-77C3  ",
	}
	if err := f.Validate(); err != nil {
		t.Fatalf("un folio pegado con espacios se rechazó: %v", err)
	}
	if got := f.FolioBuscado(); got != "4B2E9A10-77C3" {
		t.Fatalf("la búsqueda usa %q y la columna guarda %q: la igualdad no encuentra nada y se lee "+
			"como 'no capturado'", got, "4B2E9A10-77C3")
	}
}

// Buscar un folio NO se combina con los demás filtros: se rechaza, no se ignora.
//
// `List` corta en la búsqueda antes de mirar estado, tipo o pendientes, así que combinarlos
// devolvía el pedido buscado aunque no cumpliera el filtro puesto — una pantalla que se ve filtrada
// y contesta otra cosa. Es el mismo modo de falla que ya cierra `preset` con fechas que no usa.
func TestBuscarUnFolioNoSeCombinaConLosDemasFiltros(t *testing.T) {
	base := func() SalesFilter {
		return SalesFilter{
			Range: Range{From: time.Now(), To: time.Now()},
			Sort:  "fecha", Dir: "desc", Limit: 20, Folio: "UBER-1",
		}
	}
	casos := map[string]func(*SalesFilter){
		"con pendientes de folio": func(f *SalesFilter) { f.FolioPlataforma = "pendiente" },
		"con estado":              func(f *SalesFilter) { f.Status = StatusEntregada },
		"con tipo de venta":       func(f *SalesFilter) { f.ServiceType = "domicilio" },
	}
	for nombre, toca := range casos {
		t.Run(nombre, func(t *testing.T) {
			f := base()
			toca(&f)
			err := f.Validate()
			if err == nil {
				t.Fatalf("%s se aceptó: la lista contestaría el pedido buscado aunque no cumpla el filtro", nombre)
			}
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("%s se rechazó pero no como ErrValidation: %v", nombre, err)
			}
		})
	}
	// Y buscar SOLO, sin nada más, sigue pasando.
	if err := base().Validate(); err != nil {
		t.Fatalf("buscar un folio a secas se rechazó: %v", err)
	}
}

// EL BUSCADOR DE VENTAS DECIDE POR LA FORMA (spec 104): referencia de 18, los 6 del final que
// muestra el tablero, el «#N» de un pedido anterior (1 a 5 dígitos, para que un sufijo de 6 dígitos
// no se lea como número) o, si no es nada de eso, el folio de plataforma como siempre.
func TestSalesSearchKind(t *testing.T) {
	cases := []struct {
		in     string
		kind   SalesSearch
		value  string
		number int32
	}{
		{"CEN000261205K7M3PX", SearchByReference, "CEN000261205K7M3PX", 0},
		{" cen000261205k7m3px ", SearchByReference, "CEN000261205K7M3PX", 0},
		{"k7m3px", SearchByReferenceSuffix, "K7M3PX", 0},
		{"234567", SearchByReferenceSuffix, "234567", 0},
		{"#12", SearchByLegacyNumber, "", 12},
		{"12", SearchByLegacyNumber, "", 12},
		{"99999", SearchByLegacyNumber, "", 99999},
		{"4B2E9A10-77C3-4F1A-9C2B-1D2E3F4A5B6C", SearchByPlatformRef, "4B2E9A10-77C3-4F1A-9C2B-1D2E3F4A5B6C", 0},
		{"1234567890", SearchByPlatformRef, "1234567890", 0},
		{"K7M3PO", SearchByPlatformRef, "K7M3PO", 0},
	}
	for _, c := range cases {
		f := SalesFilter{Folio: c.in}
		kind, value, number := f.SearchKind()
		if kind != c.kind || value != c.value || number != c.number {
			t.Errorf("SearchKind(%q) = %v %q %d; esperaba %v %q %d", c.in, kind, value, number, c.kind, c.value, c.number)
		}
	}
}
