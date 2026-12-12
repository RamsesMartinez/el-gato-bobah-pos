package mailtpl

import (
	"fmt"
	htmltpl "html/template"
	"strings"
	"time"
)

// ---- Resumen del cierre ----

// DailyClose son las cifras de un día de negocio, como las da la consulta (montos a 2 decimales).
type DailyClose struct {
	Brand                    Brand
	Day                      time.Time
	Shifts                   int
	Sales, Tips, TipsPaidOut string
	TipsPending              string
	DrawerDifference         string
	TerminalDifference       string
	CashOutsWithoutConcept   int
	CashOuts                 []CashOut
	ByMethod                 []CashOut // cobrado por forma de pago: Concept = forma, Total = monto
	URL                      string
}

// CashOut es una salida a mano por concepto.
type CashOut struct{ Concept, Total string }

// RenderDailyClose arma el resumen del cierre.
func RenderDailyClose(d DailyClose) (Message, error) {
	drawer := Difference(d.DrawerDifference)
	term := Difference(d.TerminalDifference)
	var outs []Row
	for _, c := range d.CashOuts {
		outs = append(outs, Row{Label: c.Concept, Value: Money(c.Total)})
	}
	var byMethod []Row
	for _, m := range d.ByMethod {
		byMethod = append(byMethod, Row{Label: m.Concept, Value: Money(m.Total)})
	}
	lead := ""
	if d.CashOutsWithoutConcept > 0 {
		lead = fmt.Sprintf("%d %s sin concepto.", d.CashOutsWithoutConcept, plural(d.CashOutsWithoutConcept, "salida", "salidas"))
	}
	r := report{
		Brand:     d.Brand,
		Title:     "Cierre del " + LongDate(d.Day),
		Subtitle:  fmt.Sprintf("%d %s", d.Shifts, plural(d.Shifts, "turno cerrado", "turnos cerrados")),
		Preheader: fmt.Sprintf("Cobrado %s · %s · terminales: %s", Money(d.Sales), drawer.Sentence, strings.ToLower(term.Short)),
		Hero: Hero{
			Label: "Cobrado", Value: Money(d.Sales), Note: "Sin propinas, antes de devoluciones.",
			Label2: "Cajón", Value2: drawer.Amount, Status: drawer.Short + drawer.Suffix, StatusClass: drawer.Class,
			StatusColor: drawer.Color, Text2: drawer.Text, Note2: "Terminales: " + strings.ToLower(term.Sentence),
		},
		ButtonText: "Ver el día en la caja", ButtonURL: d.URL,
		Sections: []Section{
			{Title: "Cobrado por forma de pago", Head: "Forma de pago", ValueHead: "Monto", Rows: byMethod,
				Empty: "Sin cobros.", Note: "Suma el cobrado. Las propinas y el fondo de caja no son ventas y no suman aquí."},
			{Title: "Propinas", Head: "Concepto", ValueHead: "Monto", Rows: []Row{
				{Label: "Cobradas", Value: Money(d.Tips)},
				{Label: "Entregadas", Value: Money(d.TipsPaidOut)},
				{Label: "Por entregar", Value: Money(d.TipsPending)},
			}, Note: "Las propinas no son ventas ni gastos: se muestran aparte."},
			{Title: "Salidas de efectivo", Lead: lead, Head: "Concepto", ValueHead: "Monto", Rows: outs,
				Empty: "Sin salidas de efectivo."},
		},
		Footer: "Recibes este correo porque tu dirección está en los destinatarios del cierre de " + d.Brand.Name + ".",
	}
	return build("Resumen del cierre del "+d.Day.Format("02/01/2006"), reportTpl, r, d.Brand)
}

// Diff es una diferencia de conteo dicha para quien la lee: sin signo, con la palabra.
type Diff struct {
	Amount, Short, Suffix, Sentence, Text, Class string
	Color                                        htmltpl.CSS
}

// Difference traduce «contado menos esperado» (2 decimales) a lo que se lee: «Faltan $120.00»,
// «Sobran $40.00» o «Cuadró». El signo no se muestra: quien lee no tiene que traducirlo.
func Difference(fixed string) Diff {
	neg := strings.HasPrefix(fixed, "-")
	abs := strings.TrimPrefix(fixed, "-")
	switch {
	case isZero(abs):
		return Diff{Amount: "$0.00", Short: "Cuadró", Sentence: "Cuadró", Text: "Cuadró", Class: "ok", Color: "#067647"}
	case neg:
		return Diff{Amount: Money(abs), Short: "Faltan", Suffix: " en el cajón", Sentence: "faltan " + Money(abs), Text: "Faltan " + Money(abs), Class: "bad", Color: "#B42318"}
	default:
		return Diff{Amount: Money(abs), Short: "Sobran", Suffix: " en el cajón", Sentence: "sobran " + Money(abs), Text: "Sobran " + Money(abs), Class: "bad", Color: "#B42318"}
	}
}

func isZero(s string) bool { return strings.Trim(s, "0.") == "" }

// ---- Avisos de inventario, resumen de la mañana y lista de compra ----

// StockEmail es el correo de avisos de inventario (bloque, mañana o reenvío) y la lista de compra.
type StockEmail struct {
	Brand                  Brand
	Subject, Title, Period string
	HeroLabel              string
	OpenURL, Footer        string
	Groups                 []Group
	// Empty es la frase de cuando no hay nada (la lista de compra vacía); sin ella el correo quedaba
	// con un «0» arriba y nada debajo.
	Empty string
}

// Group es un tipo de aviso (o un lugar de compra) con sus artículos.
type Group struct {
	Title string
	Items []Item
}

// Item es un aviso: qué, qué pasó y, si se sabe, qué comprar y por qué.
type Item struct {
	Kind, Name, Detail string
	Buy, Supplier, Why string
}

// RenderStock arma el correo de avisos o de lista de compra.
func RenderStock(e StockEmail) (Message, error) {
	n := 0
	var parts []string
	var sections []Section
	for _, g := range e.Groups {
		n += len(g.Items)
		parts = append(parts, fmt.Sprintf("%s: %d", g.Title, len(g.Items)))
		s := Section{Title: g.Title, Head: "Artículo", ValueHead: "Comprar"}
		for _, it := range g.Items {
			r := Row{Label: it.Name, Value: it.Buy}
			if it.Detail != "" {
				r.Sub = append(r.Sub, it.Detail)
			}
			if it.Supplier != "" {
				r.Sub = append(r.Sub, "Se compra en "+it.Supplier)
			}
			if it.Why != "" {
				r.Sub = append(r.Sub, it.Why)
			}
			s.Rows = append(s.Rows, r)
		}
		sections = append(sections, s)
	}
	if len(sections) == 0 && e.Empty != "" {
		sections = append(sections, Section{Title: e.HeroLabel, Empty: e.Empty})
	}
	note := strings.Join(parts, " · ")
	r := report{
		Brand: e.Brand, Title: e.Title, Subtitle: e.Period, Preheader: note,
		Hero:       Hero{Label: e.HeroLabel, Value: fmt.Sprint(n), Note: note},
		ButtonText: "Ver la lista de compra", ButtonURL: e.OpenURL,
		Sections: sections, Footer: e.Footer,
	}
	return build(e.Subject, reportTpl, r, e.Brand)
}

// ---- Recuperar contraseña ----

// PasswordReset es el correo con la liga para elegir contraseña.
type PasswordReset struct {
	Brand      Brand
	PersonName string
	Link       string
}

// RenderPasswordReset arma el correo de recuperar contraseña.
func RenderPasswordReset(p PasswordReset) (Message, error) {
	hello := "Hola."
	if p.PersonName != "" {
		hello = "Hola, " + p.PersonName + "."
	}
	r := report{
		Brand: p.Brand, Title: "Elige una contraseña nueva",
		Preheader:  "El enlace vale 1 hora.",
		Intro:      []string{hello + " Pediste cambiar la contraseña de tu cuenta en " + p.Brand.Name + "."},
		ButtonText: "Elegir contraseña nueva", ButtonURL: p.Link,
		After:       []string{"El enlace vale 1 hora. Si no lo pediste, ignora este correo: tu contraseña no cambia."},
		FallbackURL: p.Link,
		Footer:      "Recibes este correo porque se pidió un cambio de contraseña para tu cuenta.",
	}
	return build("Recupera tu contraseña · "+p.Brand.Name, passwordTpl, r, p.Brand)
}

// ---- Aviso de error (a quien programa) ----

// ServerAlert es el aviso de un 500 o un panic: lo arma domain.AlertEmail, aquí solo se pinta.
type ServerAlert struct {
	Subject, Environment, What, Message string
	Rows                                [][2]string
	Frames                              []string
}

// RenderServerAlert arma el aviso de error, con su base simple y sin identidad de empresa.
func RenderServerAlert(a ServerAlert) (Message, error) {
	return build(a.Subject, alertTpl, a, Brand{})
}

func build(subject string, p pair, data any, b Brand) (Message, error) {
	html, text, err := p.render(data)
	if err != nil {
		return Message{}, err
	}
	return Message{subject: subject, html: html, text: text, inline: b.inline()}, nil
}

// ---- Formatos ----

// Money formatea un monto a 2 decimales («12345.6», «-120») como «$12,345.60»; el signo va antes del
// símbolo.
func Money(fixed string) string {
	neg := strings.HasPrefix(fixed, "-")
	s := strings.TrimPrefix(fixed, "-")
	whole, frac, _ := strings.Cut(s, ".")
	frac = (frac + "00")[:2]
	if whole == "" {
		whole = "0"
	}
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := "$" + b.String() + "." + frac
	if neg && !isZero(s) {
		return "−" + out
	}
	return out
}

var (
	weekdays = [...]string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"}
	months   = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto",
		"septiembre", "octubre", "noviembre", "diciembre"}
)

// LongDate es «jueves 3 de diciembre de 2026»: con año, porque un reenvío trae días pasados.
func LongDate(t time.Time) string {
	return fmt.Sprintf("%s %d de %s de %d", weekdays[t.Weekday()], t.Day(), months[t.Month()-1], t.Year())
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
