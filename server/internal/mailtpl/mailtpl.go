// Package mailtpl arma todos los correos del servidor sobre una sola base (spec 084, rediseño 103).
//
// La fuente vive en emails/*.mjml y se compila en el build (cd web && bun run compilar-correos): aquí
// solo llega el HTML resultante, embebido en el binario y llenado con html/template, que escapa lo que
// escribieron las personas. Cada correo lleva además su versión de texto plano (templates/*.txt.tmpl).
//
// Message solo se construye con los Render… de este paquete, y mailer.Send solo acepta un Message: un
// correo armado a mano, sin la base, no compila.
package mailtpl

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"fmt"
	htmltpl "html/template"
	"regexp"
	"strings"
	texttpl "text/template"
	"unicode/utf8"
)

//go:embed templates/*.tmpl
var files embed.FS

// Inline es una imagen que viaja dentro del correo y el HTML pide con cid:.
type Inline struct {
	CID, ContentType string
	Data             []byte
}

// Message es un correo listo para mandar: asunto, HTML, texto plano e imágenes en línea.
type Message struct {
	subject, html, text string
	inline              []Inline
}

// Subject es el asunto, sin codificar.
func (m Message) Subject() string { return m.subject }

// HTML es el cuerpo en HTML.
func (m Message) HTML() string { return m.html }

// Text es el cuerpo en texto plano.
func (m Message) Text() string { return m.text }

// Inline son las imágenes en línea (hoy, a lo más el logo).
func (m Message) Inline() []Inline { return m.inline }

// Brand es la empresa que manda el correo: su nombre y, si tiene, su logo ya preparado (NewLogo).
type Brand struct {
	Name string
	Logo *Logo
}

// Hero es la caja de arriba: la cifra principal y, opcional, una segunda con su estado.
type Hero struct {
	Label, Value, Note    string
	Label2, Value2, Note2 string
	// Text2 es la segunda cifra como se dice en texto plano («Faltan $120.00»).
	Text2               string
	Status, StatusClass string
	StatusColor         htmltpl.CSS
}

// Row es un renglón de una tabla «Concepto / Monto». Group lo vuelve encabezado de grupo; Indent lo
// sangra bajo su grupo; Sub son líneas chicas debajo del concepto.
type Row struct {
	Label  string
	Sub    []string
	Value  string
	Indent bool
	Group  bool
}

// Section es un apartado con título y tabla; sin renglones dice Empty en una frase.
type Section struct {
	Title, Lead     string
	Head, ValueHead string
	Rows            []Row
	Empty, Note     string
}

// report es lo que llena report.*.tmpl: el cierre, los avisos, la mañana y la lista de compra.
type report struct {
	Brand                         Brand
	Title, Subtitle, Preheader    string
	ButtonText, ButtonURL, Footer string
	Hero                          Hero
	Sections                      []Section
	Intro, After                  []string
	FallbackURL                   string
}

var (
	reportTpl   = parse("report")
	passwordTpl = parse("password_reset")
	alertTpl    = parse("server_alert")
)

type pair struct {
	html *htmltpl.Template
	text *texttpl.Template
	keep []string // comentarios condicionales de Outlook, en el orden de sus marcadores
}

// conditional encuentra cada comentario HTML. Los condicionales de Outlook (`<!--[if mso]>…`,
// `<!--[if !mso]><!-->`, `<!--<![endif]-->`) son comentarios para el navegador y html/template borra
// todo comentario del texto de la plantilla: sin protegerlos, Outlook de escritorio pierde la tabla
// fantasma de 600 px y estira el cuerpo a todo el ancho (research R10).
var conditional = regexp.MustCompile(`<!--[\s\S]*?-->`)

// markerSalt es aleatorio por proceso: un texto de una persona (un producto, un concepto) que imitara
// el marcador cambiaría por el comentario en vez del marcador real.
var markerSalt = func() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}()

func marker(i int) string { return fmt.Sprintf("EGBMSO%s%04dEGB", markerSalt, i) }

func parse(name string) pair {
	raw, err := files.ReadFile("templates/" + name + ".html.tmpl")
	if err != nil {
		panic(err)
	}
	var keep []string
	src := conditional.ReplaceAllStringFunc(string(raw), func(c string) string {
		if !strings.Contains(c, "[if") && !strings.Contains(c, "[endif]") {
			return ""
		}
		// Lo que vuelve tal cual tiene que ser estático: una acción de Go adentro saldría sin escapar.
		if strings.Contains(c, "{{") {
			panic(name + ": un comentario condicional trae una acción de plantilla")
		}
		keep = append(keep, c)
		return marker(len(keep) - 1)
	})
	h := htmltpl.Must(htmltpl.New(name).Parse(src))
	t := texttpl.Must(texttpl.New(name).Funcs(textFuncs).ParseFS(files, "templates/base.txt.tmpl", "templates/"+name+".txt.tmpl"))
	return pair{html: h, text: t.Lookup(name + ".txt.tmpl"), keep: keep}
}

func (p pair) render(data any) (string, string, error) {
	var h, t bytes.Buffer
	if err := p.html.Execute(&h, data); err != nil {
		return "", "", err
	}
	if err := p.text.Execute(&t, data); err != nil {
		return "", "", err
	}
	out := h.String()
	for i, c := range p.keep {
		if strings.Count(out, marker(i)) != 1 {
			return "", "", fmt.Errorf("mailtpl: el marcador %d de Outlook no aparece exactamente una vez", i)
		}
		out = strings.Replace(out, marker(i), c, 1)
	}
	return out, strings.TrimLeft(t.String(), "\n"), nil
}

func (b Brand) inline() []Inline {
	if b.Logo == nil {
		return nil
	}
	return []Inline{{CID: "logo", ContentType: "image/png", Data: b.Logo.data}}
}

// ---- Texto plano ----

const textWidth = 64

var textFuncs = texttpl.FuncMap{
	"row":       textRow,
	"wrap":      func(s string) string { return wrap(s, textWidth) },
	"underline": func(s string) string { return strings.Repeat("=", utf8.RuneCountInString(s)) },
	"indent": func(on bool, s string) string {
		if on {
			return "  " + s
		}
		return s
	},
}

// textRow alinea el monto a la derecha. Un concepto que no cabe parte renglón y deja el monto solo
// en el último, alineado igual: así un concepto largo no empuja la columna de montos.
func textRow(label, value string) string {
	if value == "" {
		return wrap(label, textWidth)
	}
	lw, vw := utf8.RuneCountInString(label), utf8.RuneCountInString(value)
	if lw+vw+2 <= textWidth {
		return label + strings.Repeat(" ", textWidth-lw-vw) + value
	}
	return wrap(label, textWidth) + "\n" + strings.Repeat(" ", max(0, textWidth-vw)) + value
}

func wrap(s string, width int) string {
	var b strings.Builder
	line := 0
	for w := range strings.FieldsSeq(s) {
		n := utf8.RuneCountInString(w)
		if line > 0 && line+1+n > width {
			b.WriteByte('\n')
			line = 0
		} else if line > 0 {
			b.WriteByte(' ')
			line++
		}
		b.WriteString(w)
		line += n
	}
	return b.String()
}
