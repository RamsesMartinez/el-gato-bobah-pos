// Package uber habla con Uber Eats. **Casi todo es lectura**: las únicas escrituras son las rutas
// exactas de la lista blanca del transporte (decidir, avisar listo, estado y tiempo de preparación
// de la tienda, la configuración de su integración y, desde la spec 123, subir el menú y agotar un
// artículo). Lo garantiza el transporte, no una convención. Que la tienda esté a cargo del POS lo
// revisa el servicio antes de llegar aquí: este paquete no conoce la base.
//
// Sigue el precedente de internal/hibp: el conocimiento de una API ajena vive en un paquete propio,
// sin base de datos ni lógica de negocio, para que no se mezcle con `app` (principio I).
package uber

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// NombreDeLaPlataforma aparece en los errores del guardia. Está aquí y no interpolado en cada
// mensaje porque el día que exista un paquete gemelo para DiDi, el error tiene que decir cuál de
// las dos se intentó tocar.
const NombreDeLaPlataforma = "Uber Eats"

// escriturasPermitidas es la lista blanca de rutas donde este paquete SÍ puede escribir.
//
// Son dos, y son las dos decisiones sobre un pedido que llegó: aceptarlo y rechazarlo. Toda otra
// escritura va por su forma exacta: el `PUT` de menú reemplaza el menú publicado completo y el
// `DELETE` de `pos_data` desconecta la integración, y ninguno de los dos se deshace.
//
// Se comparan como SUFIJO de la ruta y no como subcadena: `strings.Contains` dejaría pasar
// `/menus?x=accept_pos_order` y cualquier otra cosa que lleve el texto adentro.
var escriturasPermitidas = []string{
	"/accept_pos_order",
	"/deny_pos_order",
}

// soloLectura envuelve un RoundTripper y **rechaza todo verbo distinto de GET antes de abrir el
// socket**, salvo las rutas de escriturasPermitidas y las formas exactas de exactWriteRoute.
//
// POR QUÉ EN EL TRANSPORTE Y NO EN UNA REVISIÓN. El `PUT` de menú de Uber es reemplazo total
// —«overwrites any existing menus»— así que el primer disparo contra la tienda viva sustituye el
// menú publicado por lo que vaya en el cuerpo, sin deshacer. Una regla que vive en la cabeza de
// quien revisa se rompe el día que alguien agrega un método «solo para probar»; ésta no se puede
// evadir sin borrarla a propósito, y borrarla rompe dos pruebas.
//
// Cubre también el escenario que más cuesta imaginar: aunque Uber conceda a la credencial permisos
// de escritura, el sistema no ejerce ninguno.
func soloLectura(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet && !escrituraPermitida(r) {
			return nil, fmt.Errorf(
				"%s: operación %s sobre %s bloqueada — este cliente solo escribe para decidir, cancelar o avisar listo un pedido, para el estado de la tienda, para la configuración de su integración, y para subir el menú o agotar un artículo por su ruta exacta",
				NombreDeLaPlataforma, r.Method, r.URL.Path)
		}
		return base.RoundTrip(r)
	})
}

// soloElHostDeToken permite POST, pero **únicamente contra el host de autenticación**.
//
// El token necesita un POST y por eso viaja por otro cliente. Sin esta restricción, ese segundo
// cliente sería la puerta trasera del guardia de arriba: bastaría usarlo para mandar un PUT al host
// de menú. La comparación es por host exacto, no por prefijo.
func soloElHostDeToken(host string, base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != host {
			return nil, fmt.Errorf(
				"%s: el cliente de token solo habla con %s, se intentó %s contra %s",
				NombreDeLaPlataforma, host, r.Method, r.URL.Host)
		}
		return base.RoundTrip(r)
	})
}

// escrituraPermitida: POST a una de las rutas de pedido o de tienda, o POST, PATCH y DELETE a la
// configuración de la integración (spec 116). El método se verifica junto con la ruta: un PUT a
// `/accept_pos_order` no es nada que la plataforma acepte, y dejarlo pasar sería ensanchar la puerta
// sin ganar nada; un DELETE a una ruta de pedido, menos.
func escrituraPermitida(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost:
		if exactWriteRoute(r.URL.Path) || posDataPath(r.URL.Path) {
			return true
		}
		for _, ruta := range escriturasPermitidas {
			if strings.HasSuffix(r.URL.Path, ruta) {
				return true
			}
		}
		return false
	case http.MethodPut:
		return menuRoute.MatchString(r.URL.Path) && !dotSegment(r.URL.Path)
	case http.MethodPatch, http.MethodDelete:
		return posDataPath(r.URL.Path)
	default:
		return false
	}
}

// readyRoute es la TERCERA escritura (spec 109): avisar que un pedido está listo para recoger.
// Va como forma exacta y no como sufijo de escriturasPermitidas: un sufijo `/ready` dejaría pasar
// cualquier otra ruta de la plataforma que terminara igual. `[^/]+` no cruza segmentos (un `%2F`
// llega decodificado en Path y no empata); net/url NO normaliza `.` ni `..`, por eso esos dos
// segmentos se rechazan aparte.
var readyRoute = regexp.MustCompile(`^/v1/delivery/order/[^/]+/ready$`)

// cancelRoute es una escritura más (spec 114): cancelar un pedido ya aceptado, que Uber exige para
// verificar la integración. Forma exacta: `/cancel` es un sufijo demasiado común.
var cancelRoute = regexp.MustCompile(`^/v1/eats/orders/[^/]+/cancel$`)

// storeStatusRoute y storePrepTimeRoute son la cuarta y la quinta escritura (spec 115): pausar o
// reabrir la tienda y cambiar su tiempo de preparación, que Uber exige para verificar la
// integración. Formas exactas por la misma razón que readyRoute; los datos de la tienda
// (`POST /v1/delivery/store/{id}`), su reparto propio y sus días festivos siguen cerrados.
var (
	storeStatusRoute   = regexp.MustCompile(`^/v1/delivery/store/[^/]+/update-store-status$`)
	storePrepTimeRoute = regexp.MustCompile(`^/v1/delivery/store/[^/]+/update-store-prep-time$`)
)

// posDataRoute es la configuración de la integración de una tienda (spec 116): activarla (POST,
// con el acceso de la persona dueña), cambiarla (PATCH) y quitarla (DELETE). Uber exige las cuatro
// operaciones para verificar la integración. Forma exacta: los datos de la tienda
// (`/v1/eats/stores/{id}`) y su menú siguen cerrados.
var posDataRoute = regexp.MustCompile(`^/v1/eats/stores/[^/]+/pos_data$`)

// menuRoute y menuItemRoute son las dos del menú (spec 123): subirlo completo (solo PUT) y cambiar la
// disponibilidad de UN artículo (solo POST). Formas exactas; con otro verbo o un segmento de más
// siguen cerradas.
var (
	menuRoute     = regexp.MustCompile(`^/v2/eats/stores/[^/]+/menus$`)
	menuItemRoute = regexp.MustCompile(`^/v2/eats/stores/[^/]+/menus/items/[^/]+$`)
)

func posDataPath(path string) bool { return posDataRoute.MatchString(path) && !dotSegment(path) }

// exactWriteRoute empata una de las formas exactas y rechaza los segmentos `.` y `..`, que el
// `[^/]+` deja pasar y net/url no normaliza: `/v1/delivery/store/../update-store-status` es otra ruta.
func exactWriteRoute(path string) bool {
	if !readyRoute.MatchString(path) && !cancelRoute.MatchString(path) &&
		!storeStatusRoute.MatchString(path) && !storePrepTimeRoute.MatchString(path) &&
		!menuItemRoute.MatchString(path) {
		return false
	}
	return !dotSegment(path)
}

func dotSegment(path string) bool {
	for _, seg := range strings.Split(path, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
