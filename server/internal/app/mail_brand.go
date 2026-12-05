package app

import (
	"context"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// MailBrand es la empresa que manda el correo: su nombre y su logo del ticket, leídos con `q` (la
// transacción de esa empresa). Un correo no se deja de mandar por la marca: ante cualquier error,
// o sin empresa en la sesión, sale con el nombre genérico y sin logo.
func MailBrand(ctx context.Context, q *db.Queries) mailtpl.Brand {
	name, err := q.BusinessNameForEmail(ctx)
	if err != nil || name == "" {
		name = "Tu negocio"
	}
	b := mailtpl.Brand{Name: name}
	if l, err := q.GetTicketLogo(ctx); err == nil && l.LogoMime != nil {
		b.Logo = mailtpl.NewLogo(l.LogoBytes, *l.LogoMime)
	}
	return b
}
