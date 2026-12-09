package didi

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// La lista de lo que este paquete puede pedirle a DiDi está FIJA aquí. Agregarle una ruta —subir el
// menú, cambiar el estado de la tienda— exige cambiar esta prueba, y eso es lo que la vuelve visible
// en la revisión.
func TestAllowedCallsAreOnlyTokenMenuLinkConfirmCancel(t *testing.T) {
	want := []string{
		"GET /v1/auth/authtoken/get",
		"GET /v1/auth/authtoken/refresh",
		"GET /v3/item/item/list",
		"POST /v1/auth/authorizationpage/getUrl",
		"POST /v1/order/order/cancel",
		"POST /v1/order/order/confirm",
	}
	var got []string
	for _, p := range slices.Sorted(maps.Keys(allowedCalls)) {
		got = append(got, allowedCalls[p]+" "+p)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("la lista de llamadas a DiDi cambió:\n%v", got)
	}
}

func TestGuardBlocksBeforeTheSocket(t *testing.T) {
	reached := false
	rt := guarded("openapi.didi-food.com", roundTripFunc(func(*http.Request) (*http.Response, error) {
		reached = true
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	}))
	cases := []struct{ method, url string }{
		{http.MethodPost, "https://openapi.didi-food.com/v3/item/item/upload"},
		{http.MethodPost, "https://openapi.didi-food.com/v1/shop/shop/setstatus"},
		{http.MethodGet, "https://openapi.didi-food.com/v1/order/order/confirm"},
		{http.MethodPost, "https://otro-host.example/v1/order/order/confirm"},
		{http.MethodPost, "https://openapi.didi-food.com/v1/order/order/confirm/extra"},
	}
	for _, c := range cases {
		req, _ := http.NewRequest(c.method, c.url, strings.NewReader("{}"))
		resp, err := rt.RoundTrip(req)
		if err == nil {
			_ = resp.Body.Close()
			t.Errorf("%s %s pasó el guardia", c.method, c.url)
		}
	}
	if reached {
		t.Fatal("una llamada bloqueada llegó al socket")
	}
	ok, _ := http.NewRequest(http.MethodPost, "https://openapi.didi-food.com/v1/order/order/confirm", nil)
	resp, err := rt.RoundTrip(ok)
	if err != nil || !reached {
		t.Fatalf("confirmar debía pasar: %v", err)
	}
	_ = resp.Body.Close()
}
