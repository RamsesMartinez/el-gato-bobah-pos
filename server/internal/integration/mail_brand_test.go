//go:build integration

package integration

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// La marca del correo es la de la empresa de la SESIÓN: el nombre y el logo de una empresa no salen
// en el correo de otra, ni con una conexión reciclada, ni sin empresa (spec 103).
func TestMailBrandIsTheSessionCompanys(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	var logo bytes.Buffer
	if err := png.Encode(&logo, image.NewNRGBA(image.Rect(0, 0, 96, 48))); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `update business_settings set business_name = 'Fonda Dueña Ejemplo',
		logo_bytes = $1, logo_mime = 'image/png', logo_updated_at = now() where company_id = $2`,
		logo.Bytes(), defaultCompanyID); err != nil {
		t.Fatal(err)
	}
	other := makeCompany(t, st, "marca-otra")

	t.Run("la dueña sale con su nombre y su logo", func(t *testing.T) {
		as := appRoleStore(t)
		tctx, release, err := as.AcquireTenant(ctx, defaultCompanyID)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		b := app.MailBrand(tctx, as.QC(tctx))
		if b.Name != "Fonda Dueña Ejemplo" || b.Logo == nil || b.Logo.Width != 96 || b.Logo.Height != 48 {
			t.Fatalf("marca de la dueña: %+v", b)
		}
	})

	inTheThreeCases(t, defaultCompanyID, other, func(t *testing.T, s *store.Store, c context.Context) {
		b := app.MailBrand(c, s.QC(c))
		if b.Name == "Fonda Dueña Ejemplo" || b.Logo != nil {
			t.Fatalf("la marca de la dueña salió fuera de su sesión: %+v", b)
		}
		if b.Name == "" {
			t.Fatal("sin marca visible, el correo salió sin nombre: debía caer al genérico")
		}
	})
}
