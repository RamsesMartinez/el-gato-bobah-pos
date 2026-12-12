package app

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// fakeIntegration cuenta cada llamada a la plataforma: los rechazos del regreso tienen que ocurrir
// SIN hablar con ella.
type fakeIntegration struct{ calls []string }

func (f *fakeIntegration) AuthorizeURL(redirect, state, challenge string) string {
	return "https://login.example/authorize?" + url.Values{"redirect_uri": {redirect}, "state": {state}, "code_challenge": {challenge}}.Encode()
}
func (f *fakeIntegration) ExchangeCode(_ context.Context, code, _, verifier string) (string, error) {
	f.calls = append(f.calls, "exchange "+code+" "+verifier)
	return "USER-TOKEN", nil
}
func (f *fakeIntegration) MerchantStores(context.Context, string) ([]domain.MerchantStore, error) {
	f.calls = append(f.calls, "stores")
	return nil, nil
}
func (f *fakeIntegration) ActivateIntegration(context.Context, string, string, string, string) error {
	f.calls = append(f.calls, "activate")
	return nil
}
func (f *fakeIntegration) IntegrationConfig(context.Context, string) (domain.PlatformIntegration, error) {
	return domain.PlatformIntegration{}, nil
}
func (f *fakeIntegration) UpdateIntegration(context.Context, string, *bool, *bool) error { return nil }
func (f *fakeIntegration) RemoveIntegration(context.Context, string) error               { return nil }

type fakeIntegrations struct{ m IntegrationManager }

func (f fakeIntegrations) IntegrationManagerFor(context.Context, string) (IntegrationManager, error) {
	return f.m, nil
}

func newTestIntegration(now *time.Time) (*UberIntegrationService, *fakeIntegration) {
	f := &fakeIntegration{}
	s := NewUberIntegrationService(nil, fakeIntegrations{f}, "https://app.example", func() time.Time { return *now })
	return s, f
}

func stateOf(t *testing.T, authorize string) string {
	t.Helper()
	u, err := url.Parse(authorize)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("state")
}

func TestStartSendsAFixedRedirectAndAChallengeNotTheVerifier(t *testing.T) {
	now := time.Now()
	s, _ := newTestIntegration(&now)
	link, err := s.Start(context.Background(), 2, 7)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	if u.Query().Get("redirect_uri") != "https://app.example/plataformas/uber/regreso" {
		t.Fatalf("liga de regreso %q", u.Query().Get("redirect_uri"))
	}
	st := s.starts[u.Query().Get("state")]
	if st.verifier == "" || u.Query().Get("code_challenge") != domain.PKCEChallenge(st.verifier) || strings.Contains(link, st.verifier) {
		t.Fatal("el verificador PKCE viajó por la URL o el desafío no corresponde")
	}
}

// CSRF: un regreso que no inició esta misma persona en esta misma empresa, o que ya se usó o venció,
// se rechaza ANTES de canjear el código. Si se canjeara, otro sitio podría conectar su tienda a
// nombre de quien tiene la sesión abierta.
func TestReturnRejectsForeignStaleOrReusedStatesWithoutCallingUber(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name           string
		company, user  int64
		wait           time.Duration
		reuse, unknown bool
	}{
		{name: "otro usuario", company: 2, user: 8},
		{name: "otra empresa", company: 3, user: 7},
		{name: "vencido", company: 2, user: 7, wait: domain.ConnectAttemptTTL + time.Second},
		{name: "ya usado", company: 2, user: 7, reuse: true},
		{name: "desconocido", company: 2, user: 7, unknown: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			now := time.Now()
			s, f := newTestIntegration(&now)
			link, _ := s.Start(ctx, 2, 7)
			state := stateOf(t, link)
			if c.reuse {
				// El primer uso falla en Uber (aquí, por el error de la persona) y aun así consume el state.
				_, _ = s.Return(ctx, 2, 7, state, "", "access_denied")
			}
			if c.unknown {
				state = domain.NewOAuthToken()
			}
			now = now.Add(c.wait)
			_, err := s.Return(ctx, c.company, c.user, state, "CODE", "")
			if !errors.Is(err, domain.ErrConnectAttemptInvalid) {
				t.Fatalf("err %v", err)
			}
			if len(f.calls) != 0 {
				t.Fatalf("habló con Uber: %v", f.calls)
			}
		})
	}
}

// Un state de otra persona no se consume al rechazarlo: si no, cualquiera con sesión en la empresa
// podría tumbar la conexión que otro está haciendo.
func TestAForeignReturnDoesNotBurnTheState(t *testing.T) {
	now := time.Now()
	s, _ := newTestIntegration(&now)
	link, _ := s.Start(context.Background(), 2, 7)
	state := stateOf(t, link)
	_, _ = s.Return(context.Background(), 2, 8, state, "CODE", "")
	if _, ok := s.starts[state]; !ok {
		t.Fatal("el regreso ajeno consumió el state")
	}
}

func TestReturnWithUberErrorIsDenied(t *testing.T) {
	now := time.Now()
	s, f := newTestIntegration(&now)
	link, _ := s.Start(context.Background(), 2, 7)
	_, err := s.Return(context.Background(), 2, 7, stateOf(t, link), "", "access_denied")
	if !errors.Is(err, domain.ErrPlatformAuthorizationDenied) || len(f.calls) != 0 {
		t.Fatalf("err %v, llamadas %v", err, f.calls)
	}
}

// La autorización de la persona es suya: otra persona de la empresa no la usa, y a los 10 minutos ya
// no existe.
func TestActivateRequiresTheSameUsersFreshAttempt(t *testing.T) {
	now := time.Now()
	s, f := newTestIntegration(&now)
	s.attempts["A"] = &connectAttempt{company: 2, user: 7, token: "USER-TOKEN", stores: map[string]string{"s-1": "Centro"},
		expires: now.Add(domain.ConnectAttemptTTL)}
	ctx := context.Background()
	for _, c := range []struct {
		company, user int64
		attempt, id   string
	}{{2, 8, "A", "s-1"}, {3, 7, "A", "s-1"}, {2, 7, "B", "s-1"}, {2, 7, "A", "s-otra"}} {
		if _, err := s.Activate(ctx, c.company, c.user, c.attempt, c.id); !errors.Is(err, domain.ErrConnectAttemptInvalid) {
			t.Errorf("%+v: err %v", c, err)
		}
	}
	now = now.Add(domain.ConnectAttemptTTL + time.Second)
	if _, err := s.Activate(ctx, 2, 7, "A", "s-1"); !errors.Is(err, domain.ErrConnectAttemptInvalid) {
		t.Errorf("vencido: err %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("habló con Uber: %v", f.calls)
	}
}

func TestUpdateNeedsAChange(t *testing.T) {
	now := time.Now()
	s, _ := newTestIntegration(&now)
	if _, err := s.Update(context.Background(), 1, nil, nil, 7); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err %v", err)
	}
}
