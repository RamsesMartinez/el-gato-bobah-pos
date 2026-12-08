//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// fakeDiDiClient es la app de DiDi: verifica, da enlace y dice si la tienda está ligada.
type fakeDiDiClient struct {
	fakeClient
	linked bool
}

func (c *fakeDiDiClient) EnlaceDeAutorizacion(_ context.Context, tienda string) (string, error) {
	return "https://didi-food.com/es-MX/store/ui-sdk/authorization?appShopId=" + tienda, nil
}

func (c *fakeDiDiClient) EstadoDeTienda(context.Context, string) (bool, time.Time, error) {
	if !c.linked {
		return false, time.Time{}, nil
	}
	return true, fixedNow.Add(30 * 24 * time.Hour), nil
}

// GUARDAR LAS CREDENCIALES DE DIDI GUARDA SU LLAVE DE FIRMA EN LA MISMA TRANSACCIÓN, y cambiar el
// secreto deja el anterior validando: los avisos que DiDi ya firmó con él siguen entrando.
func TestLasCredencialesDeDiDiGuardanLaLlaveDeFirma(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, owner, "didi-cred")
	quien := makeUserIn(t, owner, empresa, "admin-didi-cred", "admin")
	plat := platformID(t, owner, empresa, domain.DiDiPlatformName)
	st := appRoleStore(t)
	cliente := &fakeDiDiClient{}
	creds := app.NewPlatformCredentialsService(st, signingKeyCipher, map[string]app.PlatformClientFactory{
		domain.DiDiPlatformName: func(domain.AppCredentials) (app.PlatformClient, error) { return cliente, nil },
	}, map[string]string{domain.DiDiPlatformName: "sandbox"})
	ctxT, release, err := st.AcquireTenant(ctx, empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	const viejo, nuevo = "secreto-viejo-de-la-app-0123456", "secreto-nuevo-de-la-app-0123456"
	if err := creds.Save(ctxT, empresa, quien, plat, didiApp, viejo); err != nil {
		t.Fatal(err)
	}
	estado, err := creds.State(ctxT, plat)
	if err != nil || !estado.KeyFromCredentials || estado.Environment != "sandbox" || estado.ClientID != didiApp {
		t.Fatalf("estado %+v %v", estado, err)
	}
	llaves := func() (primaria, secundaria string) {
		var p, s []byte
		if err := owner.Pool.QueryRow(ctx, `select key_primary_encrypted, key_secondary_encrypted from platform_webhook_keys where company_id = $1`, empresa).Scan(&p, &s); err != nil {
			t.Fatalf("no se guardó la llave de firma: %v", err)
		}
		aad := domain.CredentialAAD(empresa, plat, domain.SecretSigningKey)
		cp, _ := signingKeyCipher.Decrypt(ctx, p, aad)
		if s != nil {
			cs, _ := signingKeyCipher.Decrypt(ctx, s, aad)
			return string(cp), string(cs)
		}
		return string(cp), ""
	}
	if p, s := llaves(); p != viejo || s != "" {
		t.Fatalf("llave tras capturar: %q / %q", p, s)
	}
	// El MISMO secreto otra vez no rota: dejaría una «anterior» igual a la vigente.
	if err := creds.Save(ctxT, empresa, quien, plat, didiApp, viejo); err != nil {
		t.Fatal(err)
	}
	if _, s := llaves(); s != "" {
		t.Fatal("guardar el mismo secreto movió la llave a secundaria")
	}
	if err := creds.Save(ctxT, empresa, quien, plat, didiApp, nuevo); err != nil {
		t.Fatal(err)
	}
	if p, s := llaves(); p != nuevo || s != viejo {
		t.Fatalf("tras cambiar el secreto: primaria %q, secundaria %q", p, s)
	}

	// Un aviso firmado con el secreto VIEJO sigue entrando durante la rotación.
	conexion := 0
	if err := owner.Pool.QueryRow(ctx, `
		insert into platform_connections (delivery_platform_id, external_store_id, label, company_id)
		values ($1, 'egbrotacion', 'DiDi', $2) returning id`, plat, empresa).Scan(&conexion); err != nil {
		t.Fatal(err)
	}
	cuerpo := avisoDiDi("orderFinish", "egbrotacion", didiFolio, 0, 0, "")
	if _, err := recibirDiDi(t, servicioDiDi(appRoleStore(t), &decisorFalso{}), cuerpo, viejo); err != nil {
		t.Fatalf("tras rotar, un aviso firmado con el secreto anterior se rechazó: %v", err)
	}
}

// LA TIENDA DE DIDI NACE CON SU app_shop_id PROPIO, y se liga con el enlace.
func TestLaTiendaDeDiDiSeLigaConElEnlace(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	empresa := makeCompany(t, owner, "didi-liga")
	quien := makeUserIn(t, owner, empresa, "admin-didi-liga", "admin")
	didiPlat := platformID(t, owner, empresa, domain.DiDiPlatformName)
	uberPlat := platformID(t, owner, empresa, "Uber Eats")
	st := appRoleStore(t)
	cliente := &fakeDiDiClient{}
	var sinRechazo error
	var built atomic.Int32
	creds := app.NewPlatformCredentialsService(st, signingKeyCipher, map[string]app.PlatformClientFactory{
		domain.DiDiPlatformName: func(domain.AppCredentials) (app.PlatformClient, error) { return cliente, nil },
		"Uber Eats":             fakeFactory(&built, &sinRechazo),
	}, nil)
	menus := app.NewMenusDePlataformaService(st, creds, clock)
	ctxT, release, err := st.AcquireTenant(ctx, empresa)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	id, err := menus.CrearConexion(ctxT, app.AltaDeConexion{PlatformID: didiPlat, Label: "Centro"})
	if err != nil {
		t.Fatalf("alta de DiDi sin teclear tienda: %v", err)
	}
	var shop string
	_ = owner.Pool.QueryRow(ctx, `select external_store_id from platform_connections where id = $1`, id).Scan(&shop)
	if !strings.HasPrefix(shop, "egb") || len(shop) != 27 {
		t.Fatalf("app_shop_id %q", shop)
	}
	if _, err := menus.CrearConexion(ctxT, app.AltaDeConexion{PlatformID: uberPlat, Label: "Uber"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("en Uber la tienda se elige; vacía debe rechazarse: %v", err)
	}

	// Sin credenciales: no hay a quién pedirle el enlace.
	if _, err := creds.EnlaceDeAutorizacion(ctxT, id); !errors.Is(err, domain.ErrPlataformaSinCredenciales) {
		t.Fatalf("sin credenciales: %v", err)
	}
	if err := creds.Save(ctxT, empresa, quien, didiPlat, didiApp, didiSecret); err != nil {
		t.Fatal(err)
	}
	u, err := creds.EnlaceDeAutorizacion(ctxT, id)
	if err != nil || !strings.HasSuffix(u, shop) {
		t.Fatalf("el enlace debe llevar el app_shop_id de la tienda: %q %v", u, err)
	}
	if e, err := creds.EstadoDeAutorizacion(ctxT, id); err != nil || e.Linked {
		t.Fatalf("antes de autorizar: %+v %v", e, err)
	}
	cliente.linked = true
	e, err := creds.EstadoDeAutorizacion(ctxT, id)
	if err != nil || !e.Linked || e.ExpiresAt == nil {
		t.Fatalf("después de autorizar: %+v %v", e, err)
	}
}
