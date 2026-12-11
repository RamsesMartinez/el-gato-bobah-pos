package domain

import (
	"encoding/base64"
	"testing"
)

// El vector del RFC 7636 (apéndice B): si el desafío no sale idéntico, Uber rechaza el canje y la
// conexión falla en el último paso, con la persona ya autorizada.
func TestPKCEChallengeMatchesTheRFCVector(t *testing.T) {
	got := PKCEChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("desafío PKCE = %q", got)
	}
}

// Un state o un verificador adivinable deja que otro sitio complete la conexión a nombre de quien
// la inició (CSRF): 32 bytes aleatorios, en base64url sin relleno, y nunca dos iguales.
func TestNewOAuthTokenIsLongRandomAndURLSafe(t *testing.T) {
	a, b := NewOAuthToken(), NewOAuthToken()
	if a == b {
		t.Fatal("dos tokens iguales")
	}
	raw, err := base64.RawURLEncoding.DecodeString(a)
	if err != nil || len(raw) != 32 || len(a) != 43 {
		t.Fatalf("token %q: %d bytes, err %v", a, len(raw), err)
	}
}

func TestDisconnectConfirmed(t *testing.T) {
	cases := []struct {
		label, typed string
		want         bool
	}{
		{"Bobah Centro", "Bobah Centro", true},
		{"Bobah Centro", "  bobah   centro ", true},
		{"Bobah Centro", "BOBAH CENTRO", true},
		{"Bobah Centro", "", false},
		{"Bobah Centro", "Bobah", false},
		{"Bobah Centro", "Bobah Norte", false},
		{"", "", false},
	}
	for _, c := range cases {
		if got := DisconnectConfirmed(c.label, c.typed); got != c.want {
			t.Errorf("DisconnectConfirmed(%q, %q) = %v", c.label, c.typed, got)
		}
	}
}

// El id de la tienda va dentro de la ruta de Uber: uno con `/` o `..` apuntaría a otra ruta.
func TestValidMerchantStoreID(t *testing.T) {
	for _, id := range []string{"", "a/b", ".", "..", "a b", "a?b", "a#b", "a%2Fb", string(make([]byte, 201))} {
		if ValidMerchantStoreID(id) {
			t.Errorf("%q pasó", id)
		}
	}
	for _, id := range []string{"3806dacf-965d-4b09-91b6-6d40ad5e15db", "abc_123"} {
		if !ValidMerchantStoreID(id) {
			t.Errorf("%q no pasó", id)
		}
	}
}
