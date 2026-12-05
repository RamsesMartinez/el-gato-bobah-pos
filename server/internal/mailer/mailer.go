// Package mailer envía correo por SMTP con la stdlib (net/smtp), sin dependencias. Cubre dos
// modos con el MISMO código de construcción de mensaje:
//   - Local (Mailpit): host:1025 sin auth ni TLS.
//   - Prod (Zoho Mail): smtp.zoho.com:587 STARTTLS + auth, o :465 TLS implícito + auth.
//
// Es best-effort para correo transaccional de bajo volumen (recuperación de contraseña); no
// reintenta ni encola (YAGNI: si Zoho falla, el usuario reintenta o el admin resetea a mano).
package mailer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
)

type Mailer struct {
	host string
	port int
	user string
	pass string
	from string
}

func New(host string, port int, user, pass, from string) *Mailer {
	return &Mailer{host: host, port: port, user: user, pass: pass, from: from}
}

// Enabled reports whether a host is configured (si no, la recuperación por email no aplica).
func (m *Mailer) Enabled() bool { return m.host != "" }

// Send entrega un correo armado por mailtpl (con su texto plano y su logo). Toda la sesión SMTP está ACOTADA en tiempo (dial timeout +
// deadline de conexión), imprescindible porque el envío corre en una goroutine desacoplada del
// request (ver ResetService.Request): sin cota, un SMTP colgado filtraría goroutines (§4).
// Transporte por puerto/credenciales:
//   - port 465 → TLS implícito + AUTH (Zoho SSL).
//   - user!="" en otro puerto → STARTTLS si el server lo ofrece + AUTH (Zoho :587).
//   - user=="" → plano sin auth (Mailpit local).
func (m *Mailer) Send(to string, msg mailtpl.Message) error {
	if !m.Enabled() {
		return fmt.Errorf("mailer deshabilitado (SMTP_HOST vacío)")
	}
	addr := net.JoinHostPort(m.host, fmt.Sprintf("%d", m.port))
	raw := buildMessage(m.from, to, msg, time.Now())
	tlsCfg := &tls.Config{ServerName: m.host}

	// Dial acotado por timeout (10s) + deadline de sesión (abajo). Background: Send es
	// fire-and-forget desde una goroutine sin ctx de request; el término lo dan los timeouts.
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	dialCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var conn net.Conn
	var err error
	if m.port == 465 {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(dialCtx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(dialCtx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	// Deadline global de la sesión: garantiza que Send (y su goroutine) SIEMPRE termina.
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = c.Close() }()

	if m.port != 465 && m.user != "" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return err
			}
		}
	}
	if m.user != "" {
		if err := c.Auth(smtp.PlainAuth("", m.user, m.pass, m.host)); err != nil {
			return err
		}
	}
	if err := c.Mail(m.from); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(raw); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// buildMessage arma el mensaje MIME: texto y HTML como alternativas (el texto primero: RFC 2046 toma
// la última como la preferida) y, si hay logo, todo dentro de multipart/related con la imagen y su
// Content-ID. Cada parte va en base64 en líneas de 76: RFC 5322 limita la línea a 998 octetos, y un
// HTML sin saltos (el aviso de un error con mensaje largo) la rebasaba; un servidor estricto rechaza
// el correo entero.
func buildMessage(from, to string, m mailtpl.Message, now time.Time) []byte {
	var b bytes.Buffer
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	// RFC 2047: el asunto lleva «ñ» y «·», y crudo en el encabezado un servidor estricto lo rechaza.
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", m.Subject()) + "\r\n")
	b.WriteString("Date: " + now.Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: " + messageID(from) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")

	alt := func(w *multipart.Writer) {
		writePart(w, "text/plain; charset=\"utf-8\"", nil, []byte(m.Text()))
		writePart(w, "text/html; charset=\"utf-8\"", nil, []byte(m.HTML()))
		_ = w.Close()
	}
	if len(m.Inline()) == 0 {
		w := multipart.NewWriter(&b)
		b.WriteString("Content-Type: multipart/alternative; boundary=" + w.Boundary() + "\r\n\r\n")
		alt(w)
		return b.Bytes()
	}
	rel := multipart.NewWriter(&b)
	b.WriteString("Content-Type: multipart/related; type=\"multipart/alternative\"; boundary=" + rel.Boundary() + "\r\n\r\n")
	var inner bytes.Buffer
	aw := multipart.NewWriter(&inner)
	alt(aw)
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", "multipart/alternative; boundary="+aw.Boundary())
	pw, _ := rel.CreatePart(h)
	_, _ = pw.Write(inner.Bytes())
	for _, in := range m.Inline() {
		writePart(rel, in.ContentType, map[string]string{
			"Content-ID":          "<" + in.CID + ">",
			"Content-Disposition": "inline; filename=\"" + in.CID + ".png\"",
		}, in.Data)
	}
	_ = rel.Close()
	return b.Bytes()
}

func writePart(w *multipart.Writer, ctype string, extra map[string]string, data []byte) {
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", ctype)
	h.Set("Content-Transfer-Encoding", "base64")
	for k, v := range extra {
		h.Set(k, v)
	}
	pw, _ := w.CreatePart(h)
	enc := base64.StdEncoding.EncodeToString(data)
	for len(enc) > 76 {
		_, _ = io.WriteString(pw, enc[:76]+"\r\n")
		enc = enc[76:]
	}
	_, _ = io.WriteString(pw, enc+"\r\n")
}

// messageID usa el dominio del remitente: algunos filtros de spam castigan un Message-ID ajeno.
func messageID(from string) string {
	domain := "localhost"
	if a, err := mail.ParseAddress(from); err == nil {
		if _, d, ok := strings.Cut(a.Address, "@"); ok {
			domain = d
		}
	}
	var r [12]byte
	_, _ = rand.Read(r[:])
	return "<" + hex.EncodeToString(r[:]) + "@" + domain + ">"
}
