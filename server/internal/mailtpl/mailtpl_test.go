package mailtpl

import (
	"bytes"
	"encoding/binary"
	"flag"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "reescribe los archivos de referencia")

// Datos inventados: ningún negocio, persona ni cifra real.
var brand = Brand{Name: "Fonda La Esquina", Logo: &Logo{data: []byte("png"), Width: 96, Height: 48}}

func dailyClose() DailyClose {
	return DailyClose{
		Brand: brand, Day: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Shifts: 2,
		Sales: "12345.67", Tips: "1240.00", TipsPaidOut: "900.00", TipsPending: "340.00",
		DrawerDifference: "-120.00", TerminalDifference: "0.00", CashOutsWithoutConcept: 3,
		CashOuts: []CashOut{{Concept: "Gas", Total: "450.00"},
			{Concept: "Pago a proveedor de verduras, frutas y abarrotes del mercado de abastos zona oriente, factura FACT-2026-000123-ABASTOS-ORIENTE", Total: "1234567.89"},
			{Concept: "Hielo <script>alert(1)</script>", Total: "180.00"}},
		ByMethod: []CashOut{{Concept: "Efectivo", Total: "5000.00"}, {Concept: "Tarjeta débito · Terminal barra", Total: "4345.67"},
			{Concept: "Uber Eats", Total: "3000.00"}},
		URL: "https://pos.ejemplo.mx/caja/historico?desde=2026-12-03&hasta=2026-12-03",
	}
}

func stock() StockEmail {
	return StockEmail{
		Brand: brand, Subject: "3 avisos de inventario", Title: "3 avisos nuevos", Period: "Jueves 3 de diciembre de 2026, de 13:05 a 13:10",
		HeroLabel: "Avisos", OpenURL: "https://pos.ejemplo.mx/almacen?tab=compra",
		Footer: "Te llega porque recibes los avisos de inventario.",
		Groups: []Group{
			{Title: "Se acabó", Items: []Item{{Kind: "stock_out", Name: "Tortilla de maíz", Detail: "Lo reportó Ana a las 13:02",
				Buy: "4 × Paquete de 5 kg", Supplier: "Tortillería del Centro", Why: "se usan ~8 kg al día"}}},
			{Title: "Bajo el mínimo", Items: []Item{{Kind: "stock_low", Name: "Aceite vegetal", Detail: "Hay 1.5 L · mínimo 5 L"}}},
			{Title: "No lo encuentran", Items: []Item{{Kind: "not_found", Name: "«servitoallas»", Detail: "Lo buscó Luis a las 13:04"}}},
		},
	}
}

func cases() map[string]func() (Message, error) {
	return map[string]func() (Message, error){
		"report_daily_close": func() (Message, error) { return RenderDailyClose(dailyClose()) },
		"report_daily_close_no_logo_no_outs": func() (Message, error) {
			d := dailyClose()
			d.Brand.Logo, d.CashOuts, d.CashOutsWithoutConcept, d.DrawerDifference, d.TerminalDifference = nil, nil, 0, "0.00", "35.50"
			return RenderDailyClose(d)
		},
		"report_stock": func() (Message, error) { return RenderStock(stock()) },
		// El resumen de la mañana y la lista de compra salen de la misma plantilla que los avisos, con
		// otro título, otro pie y (la lista) grupos por lugar de compra y la frase de vacío: sin su
		// referencia, un cambio en esas ramas pasaba sin que ninguna prueba lo notara (spec 103, FR-010).
		"report_stock_morning": func() (Message, error) {
			return RenderStock(StockEmail{
				Brand: brand, Subject: "Resumen de la mañana: 2 avisos abiertos", Title: "2 avisos abiertos",
				Period: "Viernes 4 de diciembre de 2026 · resumen de la mañana", HeroLabel: "Avisos",
				OpenURL: "https://pos.ejemplo.mx/almacen?tab=compra",
				Footer:  "Te llega porque recibes los avisos de inventario. Trae todo lo que sigue abierto esta mañana.",
				Groups: []Group{
					{Title: "Se acabó", Items: []Item{{Kind: "stock_out", Name: "Frijol negro", Detail: "Lo reportó Ana a las 21:40"}}},
					{Title: "Bajo el mínimo", Items: []Item{{Kind: "stock_low", Name: "Crema <ácida>", Detail: "Hay 2 L · mínimo 6 L"}}},
				},
			})
		},
		"report_shopping_list": func() (Message, error) {
			return RenderStock(StockEmail{
				Brand: brand, Subject: "Lista de compra", Title: "3 cosas por comprar",
				Period: "Viernes 4 de diciembre de 2026 · agrupada por dónde se compra", HeroLabel: "Por comprar",
				OpenURL: "https://pos.ejemplo.mx/almacen?tab=compra", Footer: "La pediste desde Almacén › Lista de compra.",
				Empty: "No hay nada por comprar.",
				Groups: []Group{
					{Title: "Mercado de la colonia", Items: []Item{
						{Kind: "stock_out", Name: "Cebolla blanca", Buy: "2 × Bulto de 10 kg", Why: "se usan ~6 kg al día"},
						{Kind: "stock_low", Name: "Chile serrano", Buy: "1 × Kilo"}}},
					{Title: "Sin lugar de compra", Items: []Item{{Kind: "stock_low", Name: "Servilletas", Buy: "3 × Paquete de 500"}}},
				},
			})
		},
		"report_shopping_list_empty": func() (Message, error) {
			return RenderStock(StockEmail{
				Brand: brand, Subject: "Lista de compra", Title: "0 cosas por comprar",
				Period: "Viernes 4 de diciembre de 2026 · agrupada por dónde se compra", HeroLabel: "Por comprar",
				OpenURL: "https://pos.ejemplo.mx/almacen?tab=compra", Footer: "La pediste desde Almacén › Lista de compra.",
				Empty: "No hay nada por comprar.",
			})
		},
		"password_reset": func() (Message, error) {
			return RenderPasswordReset(PasswordReset{Brand: brand, PersonName: "Mariana <b>López</b>", Link: "https://pos.ejemplo.mx/restablecer?t=EJEMPLO"})
		},
		"server_alert": func() (Message, error) {
			return RenderServerAlert(ServerAlert{Subject: "[POS pruebas] Error 500: GET /api/v1/ejemplo", Environment: "pruebas",
				What: "Error 500", Message: "pq: <relation> no existe", Rows: [][2]string{{"Petición", "GET /api/v1/ejemplo"}, {"Usuario", "#7 Ana"}},
				Frames: []string{"internal/app/ejemplo.go:42 app.(*Servicio).Hacer"}})
		},
	}
}

// Cada correo sale igual que su referencia, en HTML y en texto; si cambia a propósito, se regenera
// con go test ./internal/mailtpl -update.
func TestEveryEmailMatchesItsGolden(t *testing.T) {
	for name, mk := range cases() {
		t.Run(name, func(t *testing.T) {
			m, err := mk()
			if err != nil {
				t.Fatal(err)
			}
			golden(t, "testdata/"+name+".golden.html", m.HTML())
			golden(t, "testdata/"+name+".golden.txt", m.Text())
			if len(m.HTML()) >= 102*1024 {
				t.Fatalf("pesa %d bytes: Gmail recorta desde 102 KB", len(m.HTML()))
			}
		})
	}
}

func golden(t *testing.T, path, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("sin referencia (corre con -update): %v", err)
	}
	if got != string(want) {
		t.Fatalf("%s cambió respecto a su referencia; si fue a propósito, corre go test ./internal/mailtpl -update", path)
	}
}

// html/template borra todo comentario HTML del texto de la plantilla, incluidos los condicionales
// de Outlook: sin ellos, en Outlook de escritorio el cuerpo se estira a todo el ancho de la ventana.
func TestOutlookConditionalsSurviveTheTemplate(t *testing.T) {
	for name, mk := range cases() {
		m, _ := mk()
		if !strings.Contains(m.HTML(), "<!--[if mso") {
			t.Errorf("%s salió sin los comentarios condicionales de Outlook", name)
		}
		// Letra del sistema: una fuente web (MJML la mete sola si la pila nombra Roboto u Open Sans)
		// no carga en Gmail y es justo el «diseño de IA» que se rechazó.
		if strings.Contains(m.HTML(), "fonts.googleapis") || strings.Contains(m.HTML(), "@import") {
			t.Errorf("%s carga una fuente web", name)
		}
		if strings.Contains(m.HTML(), "EGBMSO") {
			t.Errorf("%s salió con un marcador sin restaurar", name)
		}
	}
}

// Ningún correo nuevo se salta la base: toda plantilla compilada trae la marca de una base, su texto
// plano y su referencia; y todo .mjml de emails/ tiene su plantilla compilada.
func TestEveryTemplateUsesTheBase(t *testing.T) {
	htmls, _ := filepath.Glob("templates/*.html.tmpl")
	if len(htmls) == 0 {
		t.Fatal("no hay plantillas")
	}
	for _, f := range htmls {
		name := strings.TrimSuffix(filepath.Base(f), ".html.tmpl")
		raw, _ := os.ReadFile(f)
		if !bytes.Contains(raw, []byte("egb-base")) && !bytes.Contains(raw, []byte("egb-dev-base")) {
			t.Errorf("%s no usa la base (emails/_head.mjml con css-class egb-base, o la del aviso de error)", name)
		}
		if _, err := os.Stat("templates/" + name + ".txt.tmpl"); err != nil {
			t.Errorf("%s no tiene versión de texto plano", name)
		}
		if m, _ := filepath.Glob("testdata/" + name + "*.golden.html"); len(m) == 0 {
			t.Errorf("%s no tiene referencia en testdata/", name)
		}
	}
	mjmls, _ := filepath.Glob("../../../emails/*.mjml")
	for _, f := range mjmls {
		base := filepath.Base(f)
		if strings.HasPrefix(base, "_") {
			continue
		}
		if _, err := os.Stat("templates/" + strings.TrimSuffix(base, ".mjml") + ".html.tmpl"); err != nil {
			t.Errorf("emails/%s no está compilado (cd web && bun run compilar-correos)", base)
		}
	}
}

// Un concepto que imita el marcador de los comentarios de Outlook se queda como texto y los
// comentarios llegan completos (revisión de código de la 103).
func TestAConceptThatLooksLikeTheMarkerStaysText(t *testing.T) {
	d := dailyClose()
	d.CashOuts = append(d.CashOuts, CashOut{Concept: "EGBMSO0000EGB", Total: "1.00"})
	m, err := RenderDailyClose(d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.HTML(), "EGBMSO0000EGB") || !strings.Contains(m.HTML(), "<!--[if mso") {
		t.Fatal("el texto de una persona se volvió comentario, o se perdieron los comentarios")
	}
	// Aun con el marcador real (aleatorio por proceso: nadie lo conoce), el correo no sale corrompido:
	// se rechaza.
	d.CashOuts = append(d.CashOuts, CashOut{Concept: marker(0), Total: "1.00"})
	if _, err := RenderDailyClose(d); err == nil {
		t.Fatal("un correo con el marcador repetido salió")
	}
}

// Lo que escribió una persona (un concepto, un nombre) entra escapado, en el HTML del correo.
func TestEmailsEscapeWhatPeopleWrote(t *testing.T) {
	m, _ := RenderDailyClose(dailyClose())
	if strings.Contains(m.HTML(), "<script>alert") {
		t.Error("un concepto entró como HTML en el cierre")
	}
	p, _ := RenderPasswordReset(PasswordReset{Brand: brand, PersonName: "<b>x</b>", Link: "https://pos.ejemplo.mx/r"})
	if strings.Contains(p.HTML(), "<b>x</b>") {
		t.Error("el nombre de la persona entró como HTML en el correo de contraseña")
	}
}

// El cajón se dice igual en la cifra, el preheader y el texto: sin signo, con la palabra.
func TestTheDrawerIsSaidTheSameEverywhere(t *testing.T) {
	cases := []struct{ diff, html, text string }{
		{"-120.00", "Faltan en el cajón", "faltan $120.00"},
		{"40.5", "Sobran en el cajón", "sobran $40.50"},
		{"0.00", "Cuadró", "Cuadró"},
	}
	for _, c := range cases {
		d := dailyClose()
		d.DrawerDifference = c.diff
		m, _ := RenderDailyClose(d)
		if !strings.Contains(m.HTML(), c.html) || !strings.Contains(m.HTML(), c.text) {
			t.Errorf("%s: el HTML no dice %q y %q", c.diff, c.html, c.text)
		}
		if strings.Contains(m.HTML(), "−$") {
			t.Errorf("%s: la diferencia del cajón salió con signo", c.diff)
		}
	}
}

func TestTheCloseSaysTheYear(t *testing.T) {
	m, _ := RenderDailyClose(dailyClose())
	if !strings.Contains(m.HTML(), "jueves 3 de diciembre de 2026") || !strings.Contains(m.Text(), "jueves 3 de diciembre de 2026") {
		t.Error("el cierre no dice el año: un reenvío de días pasados sería ambiguo")
	}
}

func TestADayWithoutCashOutsSaysSoInAPhrase(t *testing.T) {
	d := dailyClose()
	d.CashOuts = nil
	m, _ := RenderDailyClose(d)
	if !strings.Contains(m.HTML(), "Sin salidas de efectivo.") || !strings.Contains(m.Text(), "Sin salidas de efectivo.") {
		t.Error("un día sin salidas no lo dice")
	}
}

// La lista de compra vacía lo dice en una frase, en HTML y en texto.
func TestAnEmptyShoppingListSaysSo(t *testing.T) {
	m, err := RenderStock(StockEmail{Brand: brand, Subject: "Lista de compra", Title: "0 cosas por comprar", HeroLabel: "Por comprar",
		OpenURL: "https://pos.ejemplo.mx/almacen?tab=compra", Footer: "La pediste.", Empty: "No hay nada por comprar."})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.HTML(), "No hay nada por comprar.") || !strings.Contains(m.Text(), "No hay nada por comprar.") {
		t.Fatal("la lista vacía no lo dice")
	}
}

func TestPasswordSubjectNamesTheCompany(t *testing.T) {
	m, _ := RenderPasswordReset(PasswordReset{Brand: Brand{Name: "Taquería Doña Rosa"}, Link: "https://x.mx/r"})
	if m.Subject() != "Recupera tu contraseña · Taquería Doña Rosa" {
		t.Errorf("asunto %q", m.Subject())
	}
}

func TestLogoGoesInlineOnlyWhenThereIsOne(t *testing.T) {
	m, _ := RenderDailyClose(dailyClose())
	if len(m.Inline()) != 1 || m.Inline()[0].CID != "logo" || !strings.Contains(m.HTML(), `src="cid:logo"`) {
		t.Error("con logo, el correo debe pedirlo por cid:logo y llevarlo en línea")
	}
	d := dailyClose()
	d.Brand.Logo = nil
	m, _ = RenderDailyClose(d)
	if len(m.Inline()) != 0 || strings.Contains(m.HTML(), "cid:logo") {
		t.Error("sin logo, el correo no debe pedir una imagen que no lleva")
	}
}

func TestMoney(t *testing.T) {
	for in, want := range map[string]string{"12345.67": "$12,345.67", "1234567.89": "$1,234,567.89", "0": "$0.00",
		"-120": "−$120.00", "999.5": "$999.50", "-0.00": "$0.00", "100": "$100.00"} {
		if got := Money(in); got != want {
			t.Errorf("Money(%q) = %q, quiero %q", in, got, want)
		}
	}
}

func TestTextRowKeepsTheAmountColumn(t *testing.T) {
	long := textRow(strings.Repeat("concepto ", 12), "$1,234,567.89")
	last := long[strings.LastIndex(long, "\n")+1:]
	if !strings.HasSuffix(last, "$1,234,567.89") || len([]rune(last)) != textWidth {
		t.Errorf("un concepto largo movió la columna de montos: %q", last)
	}
}

func pngOf(w, h int, c color.Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// hugeHeader es un PNG que declara 60000×60000 en su encabezado (el resto no importa: se rechaza
// antes de leerlo).
func hugeHeader() []byte {
	b := pngOf(1, 1, color.Black)
	binary.BigEndian.PutUint32(b[16:], 60000)
	binary.BigEndian.PutUint32(b[20:], 60000)
	// CRC del IHDR (tipo + datos) recalculado: sin él el PNG ya es inválido y la prueba no probaría nada.
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

func TestNewLogo(t *testing.T) {
	cases := []struct {
		name    string
		data    []byte
		mime    string
		nilWant bool
		w, h    int
	}{
		{"cuadrado", pngOf(200, 200, color.Black), "image/png", false, 48, 48},
		{"apaisado se topa a 200 de ancho", pngOf(1000, 100, color.Black), "image/png", false, 200, 20},
		{"webp no", []byte("RIFF"), "image/webp", true, 0, 0},
		{"roto", []byte("no es png"), "image/png", true, 0, 0},
		{"vacío", nil, "", true, 0, 0},
		{"más de 1024 px por lado no se decodifica", pngOf(1100, 10, color.Black), "image/png", true, 0, 0},
		{"un encabezado de 60000×60000 no se decodifica", hugeHeader(), "image/png", true, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := NewLogo(c.data, c.mime)
			if (l == nil) != c.nilWant {
				t.Fatalf("nil = %v", l == nil)
			}
			if l != nil && (l.Width != c.w || l.Height != c.h) {
				t.Fatalf("tamaño %dx%d, quiero %dx%d", l.Width, l.Height, c.w, c.h)
			}
		})
	}
	// Un PNG transparente sale sobre blanco: en el oscuro de Gmail un trazo oscuro sin fondo se pierde.
	l := NewLogo(pngOf(10, 10, color.NRGBA{0, 0, 0, 0}), "image/png")
	img, err := png.Decode(bytes.NewReader(l.data))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, a := img.At(5, 5).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff || a != 0xffff {
		t.Fatalf("el fondo transparente no quedó blanco: %v %v %v %v", r, g, b, a)
	}
}
