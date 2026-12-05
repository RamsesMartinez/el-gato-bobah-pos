package mailer

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
)

var at = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func alert(t *testing.T, msg string) mailtpl.Message {
	t.Helper()
	m, err := mailtpl.RenderServerAlert(mailtpl.ServerAlert{Subject: "Recupera tu contraseña · Fonda Ñandú", Message: msg})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func withLogo(t *testing.T) mailtpl.Message {
	t.Helper()
	logo := mailtpl.NewLogo(tinyPNG, "image/png")
	if logo == nil {
		t.Fatal("el PNG de prueba no decodificó")
	}
	m, err := mailtpl.RenderPasswordReset(mailtpl.PasswordReset{Brand: mailtpl.Brand{Name: "Fonda", Logo: logo}, Link: "https://x.mx/r"})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// 1×1 PNG transparente.
var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

// RFC 5322 limita cada línea a 998 octetos; un aviso de error con un mensaje largo la rebasaba y un
// servidor estricto rechaza el correo entero (auditoría de la spec 070).
func TestBuildMessageKeepsLinesShort(t *testing.T) {
	msg := string(buildMessage("a@b.c", "d@e.f", alert(t, strings.Repeat("ñandú ", 2000)), at))
	for i, line := range strings.Split(msg, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("la línea %d mide %d octetos", i, len(line))
		}
	}
}

// Texto y HTML van como alternativas, el texto primero (RFC 2046: el último es el preferido), y los
// dos se recuperan iguales.
func TestBuildMessageCarriesTextAndHTML(t *testing.T) {
	m := alert(t, "pq: algo")
	parsed, err := mail.ReadMessage(bytes.NewReader(buildMessage("a@b.c", "d@e.f", m, at)))
	if err != nil {
		t.Fatal(err)
	}
	parts := alternatives(t, parsed.Header.Get("Content-Type"), parsed.Body)
	if len(parts) != 2 || parts[0].ctype != "text/plain" || parts[1].ctype != "text/html" {
		t.Fatalf("partes: %+v", parts)
	}
	if parts[0].body != m.Text() || parts[1].body != m.HTML() {
		t.Fatal("el texto o el HTML no se recuperan iguales")
	}
}

// Con logo, el mensaje es multipart/related con la imagen y su Content-ID, que el HTML pide con cid:.
func TestBuildMessageCarriesTheLogoInline(t *testing.T) {
	m := withLogo(t)
	parsed, err := mail.ReadMessage(bytes.NewReader(buildMessage("a@b.c", "d@e.f", m, at)))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, _ := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if mt != "multipart/related" {
		t.Fatalf("tipo %q", mt)
	}
	r := multipart.NewReader(parsed.Body, params["boundary"])
	first, _ := r.NextPart()
	if inner, _, _ := mime.ParseMediaType(first.Header.Get("Content-Type")); inner != "multipart/alternative" {
		t.Fatalf("la primera parte es %q", inner)
	}
	_, _ = io.Copy(io.Discard, first)
	img, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if img.Header.Get("Content-ID") != "<logo>" || img.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("encabezados del logo: %v", img.Header)
	}
}

// El asunto lleva «ñ» y «·»: crudo en el encabezado, un servidor estricto lo rechaza o lo muestra roto.
func TestSubjectIsEncodedAndHeadersArePresent(t *testing.T) {
	raw := buildMessage("POS <a@b.c>", "d@e.f", alert(t, "x"), at)
	head, _, _ := strings.Cut(string(raw), "\r\n\r\n")
	if strings.Contains(head, "ñ") {
		t.Fatal("el encabezado lleva bytes fuera de ASCII")
	}
	parsed, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	dec := new(mime.WordDecoder)
	subject, err := dec.DecodeHeader(parsed.Header.Get("Subject"))
	if err != nil || subject != "Recupera tu contraseña · Fonda Ñandú" {
		t.Fatalf("asunto %q (%v)", subject, err)
	}
	if parsed.Header.Get("Date") == "" || !strings.HasSuffix(parsed.Header.Get("Message-ID"), "@b.c>") {
		t.Fatalf("faltan Date o Message-ID: %v", parsed.Header)
	}
}

type part struct{ ctype, body string }

func alternatives(t *testing.T, ctype string, body io.Reader) []part {
	t.Helper()
	mt, params, err := mime.ParseMediaType(ctype)
	if err != nil || mt != "multipart/alternative" {
		t.Fatalf("tipo %q (%v)", mt, err)
	}
	var out []part
	r := multipart.NewReader(body, params["boundary"])
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		enc, _ := io.ReadAll(p)
		dec, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(enc), "\r\n", ""))
		if err != nil {
			t.Fatal(err)
		}
		ct, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		out = append(out, part{ct, string(dec)})
	}
}
