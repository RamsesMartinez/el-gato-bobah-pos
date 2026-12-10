package uber

import (
	"errors"
	"testing"
)

// EL SANDBOX DE UBER ENTREGA EL AVISO CON LA LIGA DEL PEDIDO EN EL HOST DE PRODUCCIÓN. Un pedido
// firmado y válido de la tienda de prueba respondió 502 en los 11 reintentos porque exigíamos el
// host del sandbox. El detalle sí está en test-api.uber.com (200 con el token del sandbox; en
// api.uber.com responde 401), así que la liga se sigue por el host configurado.
func TestTheSandboxOrderLinkWithTheProductionHostIsFollowedOnTheSandboxHost(t *testing.T) {
	casos := []struct {
		nombre  string
		apiBase string
		liga    string
		quiere  string
		rechaza bool
	}{
		{"sandbox con liga de produccion se reescribe", apiSandbox,
			"https://api.uber.com/v2/eats/order/abc?expand=carts", "https://test-api.uber.com/v2/eats/order/abc?expand=carts", false},
		{"sandbox con liga propia se respeta", apiSandbox,
			"https://test-api.uber.com/v2/eats/order/abc", "https://test-api.uber.com/v2/eats/order/abc", false},
		{"sandbox con IP de metadatos se rechaza", apiSandbox, "https://169.254.169.254/v2/eats/order/abc", "", true},
		{"sandbox con host que empieza como el de produccion se rechaza", apiSandbox,
			"https://api.uber.com.evil.com/v2/eats/order/abc", "", true},
		{"sandbox con liga de produccion en http se rechaza", apiSandbox, "http://api.uber.com/v2/eats/order/abc", "", true},
		{"sandbox con credenciales en la liga se rechaza", apiSandbox, "https://x@api.uber.com/v2/eats/order/abc", "", true},
		{"sandbox con puerto distinto se rechaza", apiSandbox, "https://api.uber.com:8443/v2/eats/order/abc", "", true},
		{"produccion con liga de produccion sigue igual", apiProd,
			"https://api.uber.com/v2/eats/order/abc", "https://api.uber.com/v2/eats/order/abc", false},
		{"produccion con liga del sandbox se rechaza", apiProd, "https://test-api.uber.com/v2/eats/order/abc", "", true},
	}
	for _, tc := range casos {
		t.Run(tc.nombre, func(t *testing.T) {
			c := &Client{apiBase: tc.apiBase}
			got, err := c.ligaDeLaPlataforma(tc.liga)
			if tc.rechaza {
				if !errors.Is(err, ErrRespuesta) {
					t.Fatalf("se esperaba rechazo y salió %q, %v", got, err)
				}
				return
			}
			if err != nil || got != tc.quiere {
				t.Fatalf("got %q, %v; quería %q", got, err, tc.quiere)
			}
		})
	}
}
