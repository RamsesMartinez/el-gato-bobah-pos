package didi

import (
	"fmt"
	"net/http"
)

// allowedCalls es TODO lo que este paquete puede pedirle a DiDi, por método y ruta exacta.
//
// Lo que NO está aquí no sale del proceso: subir o editar el menú (reemplaza el menú publicado),
// cambiar estado, horario o zona de la tienda, ligar o desligar tiendas. Las únicas escrituras son
// las tres que un pedido y una tienda necesitan: el enlace de autorización (no cambia nada hasta que
// el gerente de la tienda lo acepta en DiDi), confirmar y cancelar un pedido. La garantía vive en
// el transporte y no en una revisión: agregar una ruta exige tocar esta lista, y su test la fija.
var allowedCalls = map[string]string{
	"/v1/auth/authtoken/get":            http.MethodGet,
	"/v1/auth/authtoken/refresh":        http.MethodGet,
	"/v1/auth/authorizationpage/getUrl": http.MethodPost,
	"/v1/order/order/confirm":           http.MethodPost,
	"/v1/order/order/cancel":            http.MethodPost,
	"/v3/item/item/list":                http.MethodGet,
}

// guarded rechaza antes del socket todo lo que no esté en allowedCalls, y todo host distinto del de
// la API configurada.
func guarded(host string, base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != host {
			return nil, fmt.Errorf("didi: solo se habla con %s, se intentó %s", host, r.URL.Host)
		}
		if m, ok := allowedCalls[r.URL.Path]; !ok || m != r.Method {
			return nil, fmt.Errorf("didi: %s %s bloqueado: este cliente solo pide token, menú y enlace, y confirma o cancela pedidos", r.Method, r.URL.Path)
		}
		return base.RoundTrip(r)
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
