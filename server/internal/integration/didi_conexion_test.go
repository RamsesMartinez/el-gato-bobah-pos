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

func (c *fakeDiDiClient) AuthorizationLink(_ context.Context, shopID string) (string, error) {
	return "https://didi-food.com/es-MX/store/ui-sdk/authorization?appShopId=" + shopID, nil
}

func (c *fakeDiDiClient) StoreAccess(context.Context, string) (bool, time.Time, error) {
	if !c.linked {
		return false, time.Time{}, nil
	}
	return true, fixedNow.Add(30 * 24 * time.Hour), nil
}

// GUARDAR LAS CREDENCIALES DE DIDI GUARDA SU LLAVE DE FIRMA EN LA MISMA TRANSACCIÓN, y cambiar el
// secreto deja el anterior validando: los avisos que DiDi ya firmó con él siguen entrando.
func TestDiDiCredentialsAlsoSaveTheSigningKey(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	company := makeCompany(t, owner, "didi-cred")
	actorID := makeUserIn(t, owner, company, "admin-didi-cred", "admin")
	plat := platformID(t, owner, company, domain.DiDiPlatformName)
	st := appRoleStore(t)
	client := &fakeDiDiClient{}
	creds := app.NewPlatformCredentialsService(st, signingKeyCipher, map[string]app.PlatformClientFactory{
		domain.DiDiPlatformName: func(domain.AppCredentials) (app.PlatformClient, error) { return client, nil },
	}, map[string]string{domain.DiDiPlatformName: "sandbox"})
	ctxT, release, err := st.AcquireTenant(ctx, company)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	const old, isNew = "secreto-viejo-de-la-app-0123456", "secreto-nuevo-de-la-app-0123456"
	if err := creds.Save(ctxT, company, actorID, plat, didiApp, old); err != nil {
		t.Fatal(err)
	}
	state, err := creds.State(ctxT, plat)
	if err != nil || !state.KeyFromCredentials || state.Environment != "sandbox" || state.ClientID != didiApp {
		t.Fatalf("estado %+v %v", state, err)
	}
	keys := func() (primaria, secundaria string) {
		var p, s []byte
		if err := owner.Pool.QueryRow(ctx, `select key_primary_encrypted, key_secondary_encrypted from platform_webhook_keys where company_id = $1`, company).Scan(&p, &s); err != nil {
			t.Fatalf("no se guardó la llave de firma: %v", err)
		}
		aad := domain.CredentialAAD(company, plat, domain.SecretSigningKey)
		cp, _ := signingKeyCipher.Decrypt(ctx, p, aad)
		if s != nil {
			cs, _ := signingKeyCipher.Decrypt(ctx, s, aad)
			return string(cp), string(cs)
		}
		return string(cp), ""
	}
	if p, s := keys(); p != old || s != "" {
		t.Fatalf("llave tras capturar: %q / %q", p, s)
	}
	// El MISMO secreto otra vez no rota: dejaría una «anterior» igual a la vigente.
	if err := creds.Save(ctxT, company, actorID, plat, didiApp, old); err != nil {
		t.Fatal(err)
	}
	if _, s := keys(); s != "" {
		t.Fatal("guardar el mismo secreto movió la llave a secundaria")
	}
	if err := creds.Save(ctxT, company, actorID, plat, didiApp, isNew); err != nil {
		t.Fatal(err)
	}
	if p, s := keys(); p != isNew || s != old {
		t.Fatalf("tras cambiar el secreto: primaria %q, secundaria %q", p, s)
	}

	// Un aviso firmado con el secreto VIEJO sigue entrando durante la rotación.
	connID := 0
	if err := owner.Pool.QueryRow(ctx, `
		insert into platform_connections (delivery_platform_id, external_store_id, label, company_id)
		values ($1, 'egbrotacion', 'DiDi', $2) returning id`, plat, company).Scan(&connID); err != nil {
		t.Fatal(err)
	}
	body := didiNotice("orderFinish", "egbrotacion", didiOrderRef, 0, 0, "")
	if _, err := receiveDiDi(t, didiService(appRoleStore(t), &decisorFalso{}), body, old); err != nil {
		t.Fatalf("tras rotar, un aviso firmado con el secreto anterior se rechazó: %v", err)
	}
}

// LA TIENDA DE DIDI NACE CON SU app_shop_id PROPIO, y se liga con el enlace.
func TestTheDiDiStoreIsLinkedWithTheLink(t *testing.T) {
	t.Parallel()
	owner := newTestStore(t)
	ctx := context.Background()
	company := makeCompany(t, owner, "didi-liga")
	actorID := makeUserIn(t, owner, company, "admin-didi-liga", "admin")
	didiPlat := platformID(t, owner, company, domain.DiDiPlatformName)
	uberPlat := platformID(t, owner, company, "Uber Eats")
	st := appRoleStore(t)
	client := &fakeDiDiClient{}
	var noRejection error
	var built atomic.Int32
	creds := app.NewPlatformCredentialsService(st, signingKeyCipher, map[string]app.PlatformClientFactory{
		domain.DiDiPlatformName: func(domain.AppCredentials) (app.PlatformClient, error) { return client, nil },
		"Uber Eats":             fakeFactory(&built, &noRejection),
	}, nil)
	menus := app.NewMenusDePlataformaService(st, creds, clock)
	ctxT, release, err := st.AcquireTenant(ctx, company)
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
	if _, err := creds.AuthorizationLink(ctxT, id); !errors.Is(err, domain.ErrPlataformaSinCredenciales) {
		t.Fatalf("sin credenciales: %v", err)
	}
	if err := creds.Save(ctxT, company, actorID, didiPlat, didiApp, didiSecret); err != nil {
		t.Fatal(err)
	}
	u, err := creds.AuthorizationLink(ctxT, id)
	if err != nil || !strings.HasSuffix(u, shop) {
		t.Fatalf("el enlace debe llevar el app_shop_id de la tienda: %q %v", u, err)
	}
	if e, err := creds.AuthorizationState(ctxT, id); err != nil || e.Linked {
		t.Fatalf("antes de autorizar: %+v %v", e, err)
	}
	client.linked = true
	e, err := creds.AuthorizationState(ctxT, id)
	if err != nil || !e.Linked || e.ExpiresAt == nil {
		t.Fatalf("después de autorizar: %+v %v", e, err)
	}
}
