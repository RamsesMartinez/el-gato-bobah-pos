package uber

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// archivosDondeSePermiteNombrarUnVerboDeEscritura: el guardia (que menciona los verbos para
// rechazarlos) y el cliente de token (que hace el único POST legítimo, contra el host de auth).
var archivosDondeSePermiteNombrarUnVerboDeEscritura = map[string]bool{
	"solo_lectura.go":        true,
	"solo_lectura_test.go":   true,
	"token.go":               true,
	"token_test.go":          true,
	"sin_escrituras_test.go": true,
	// Las TRES únicas escrituras de toda la integración: aceptar y rechazar un pedido (spec 021) y
	// avisar que está listo (spec 109).
	// Que el archivo esté en esta lista no las autoriza — lo que las autoriza es la lista blanca
	// de rutas del transporte, y TestLaListaBlancaNoAbreElMenuNiLaTienda vigila que no crezca.
	"pedidos.go":      true,
	"pedidos_test.go": true,
	// Las dos de la tienda (spec 115): cambiar su estado y su tiempo de preparación. Mismo trato:
	// las autoriza su forma exacta en el transporte, no estar aquí.
	"store_status.go":      true,
	"store_status_test.go": true,
	// Conectar, cambiar y desconectar la integración (spec 116): POST, PATCH y DELETE de pos_data,
	// y el canje del código de la persona contra el host de autenticación.
	"integration.go":      true,
	"integration_test.go": true,
	// Subir el menú y agotar un artículo (spec 123): PUT y POST, cada uno con su forma exacta.
	"menu_write.go":      true,
	"menu_write_test.go": true,
}

// LA ALARMA TEMPRANA de que nadie agregó una escritura (FR-007).
//
// El transporte de solo_lectura.go es la garantía: bloquea el verbo en tiempo de ejecución. Esta
// prueba es lo que hace que el intento falle en `go test` en vez de en producción, y nombra el
// archivo y la línea para que quien lo agregó sepa de inmediato qué tocó.
//
// Por qué un parse del AST y no un grep: un grep no distingue un `http.MethodPost` dentro de un
// comentario o de una cadena de uno que se ejecuta, y falsos positivos en un gate enseñan a
// ignorarlo.
func TestNingunaEscrituraEnElPaquete(t *testing.T) {
	prohibidos := map[string]bool{"MethodPost": true, "MethodPut": true, "MethodPatch": true, "MethodDelete": true}

	archivos, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, ruta := range archivos {
		if archivosDondeSePermiteNombrarUnVerboDeEscritura[filepath.Base(ruta)] {
			continue
		}
		f, err := parser.ParseFile(fset, ruta, nil, 0)
		if err != nil {
			t.Fatalf("parsear %s: %v", ruta, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok || ident.Name != "http" || !prohibidos[sel.Sel.Name] {
				return true
			}
			t.Errorf("%s: http.%s — este paquete es de SOLO LECTURA y un PUT de menú reemplaza el menú publicado completo, sin deshacer",
				fset.Position(sel.Pos()), sel.Sel.Name)
			return true
		})
		// Y la forma literal, que el chequeo de arriba no ve: `req, _ := http.NewRequest("PUT", …)`.
		for _, verbo := range []string{`"POST"`, `"PUT"`, `"PATCH"`, `"DELETE"`} {
			cuerpo, err := os.ReadFile(ruta)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(cuerpo), verbo) {
				t.Errorf("%s: el verbo %s aparece como literal; este paquete es de solo lectura", ruta, verbo)
			}
		}
	}
}

// FR-008: NO SE AUTOMATIZA EL PORTAL DE COMERCIOS CON UN NAVEGADOR.
//
// Es la misma clase de prohibición que la de escritura, y la que más caro sale: los términos
// mexicanos de Uber prohíben explícitamente «lanzar cualquier programa o script con el objeto de
// extraer… datos de cualquier parte de los Servicios», y la terminación es inmediata y sin causa
// pactada. El beneficio serían minutos de trabajo a la semana; el costo del peor caso es la cuenta
// de la que vive el negocio.
//
// Se vigila en go.mod porque es ahí donde entraría: nadie escribe un navegador a mano.
func TestNingunaDependenciaDeAutomatizacionDeNavegador(t *testing.T) {
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatalf("leer go.mod: %v", err)
	}
	for _, sospechosa := range []string{"chromedp", "go-rod", "playwright", "puppeteer", "selenium", "agouti"} {
		if strings.Contains(string(mod), sospechosa) {
			t.Errorf("go.mod trae %q: automatizar el portal de comercios está prohibido por los términos de la plataforma, y la terminación es inmediata", sospechosa)
		}
	}
}

// LOS SUFIJOS NO PUEDEN CRECER HACIA EL MENÚ NI HACIA LA TIENDA: ésos van por forma exacta.
//
// La spec 021 necesita exactamente dos escrituras —aceptar y rechazar un pedido— y para eso el
// guardia dejó de ser «solo GET» y pasó a ser «solo GET, más estas rutas». Ese cambio es el riesgo:
// una lista blanca es una puerta con una cerradura que alguien puede ensanchar con una línea.
//
// Lo que esta prueba impide concretamente es que la lista llegue a admitir el PUT de menú —que
// reemplaza el menú publicado completo y no tiene deshacer— o el DELETE de pos_data, que desconecta
// la integración. Ninguna de las dos se recupera desde aquí.
func TestLaListaBlancaNoAbreElMenuNiLaTienda(t *testing.T) {
	if len(escriturasPermitidas) != 2 {
		t.Fatalf("la lista blanca tiene %d rutas y debería tener 2 (aceptar y rechazar un pedido): %v",
			len(escriturasPermitidas), escriturasPermitidas)
	}
	for _, ruta := range escriturasPermitidas {
		for _, prohibido := range []string{"menu", "pos_data", "status", "holiday"} {
			if strings.Contains(strings.ToLower(ruta), prohibido) {
				t.Errorf("la lista blanca admite %q, que toca %q: eso no se recupera", ruta, prohibido)
			}
		}
		if !strings.Contains(ruta, "pos_order") {
			t.Errorf("la lista blanca admite %q, que no es una decisión sobre un pedido", ruta)
		}
	}
	// La tercera escritura (spec 109) no es sufijo: es UNA forma exacta, sobre un pedido.
	if readyRoute.String() != `^/v1/delivery/order/[^/]+/ready$` {
		t.Fatalf("la ruta de «listo» cambió de forma: %s", readyRoute)
	}
	// La cuarta (spec 114): cancelar un pedido ya aceptado, también como forma exacta.
	if cancelRoute.String() != `^/v1/eats/orders/[^/]+/cancel$` {
		t.Fatalf("la ruta de cancelar cambió de forma: %s", cancelRoute)
	}
	// Las de la tienda (spec 115) son dos formas exactas más, y solo esas dos: los datos de la
	// tienda, su horario y su configuración de reparto siguen fuera.
	if storeStatusRoute.String() != `^/v1/delivery/store/[^/]+/update-store-status$` ||
		storePrepTimeRoute.String() != `^/v1/delivery/store/[^/]+/update-store-prep-time$` {
		t.Fatalf("las rutas de la tienda cambiaron de forma: %s %s", storeStatusRoute, storePrepTimeRoute)
	}
	// La configuración de la integración (spec 116): UNA forma exacta, y solo POST, PATCH y DELETE.
	if posDataRoute.String() != `^/v1/eats/stores/[^/]+/pos_data$` {
		t.Fatalf("la ruta de pos_data cambió de forma: %s", posDataRoute)
	}
	// El menú (spec 123): subirlo y cambiar un artículo, dos formas exactas.
	if menuRoute.String() != `^/v2/eats/stores/[^/]+/menus$` ||
		menuItemRoute.String() != `^/v2/eats/stores/[^/]+/menus/items/[^/]+$` {
		t.Fatalf("las rutas del menú cambiaron de forma: %s %s", menuRoute, menuItemRoute)
	}
}

// Y que el guardia siga rechazando lo que no está en la lista, en tiempo de ejecución y no solo en
// el AST: una prueba estática se olvida de un camino nuevo, el transporte no.
func TestElGuardiaSigueRechazandoLoQueNoEstaEnLaLista(t *testing.T) {
	rt := soloLectura(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("no debió llegar al socket")
	}))

	casos := []struct{ metodo, url string }{
		// El menú (spec 123): PUT solo al menú completo y POST solo a UN artículo.
		{"POST", "https://test-api.uber.com/v2/eats/stores/abc/menus"},
		{"DELETE", "https://test-api.uber.com/v2/eats/stores/abc/menus"},
		{"PUT", "https://test-api.uber.com/v2/eats/stores/abc/menus/"},
		{"PUT", "https://test-api.uber.com/v2/eats/stores/abc/menus/x"},
		{"PUT", "https://test-api.uber.com/v2/eats/stores/../menus"},
		{"PUT", "https://test-api.uber.com/v2/eats/stores/%2e%2e/menus"},
		{"PUT", "https://test-api.uber.com/v2/eats/stores//menus"},
		{"PUT", "https://test-api.uber.com/v2/eats/stores/a%2Fb/menus"},
		{"PUT", "https://test-api.uber.com/x/v2/eats/stores/abc/menus"},
		{"PUT", "https://test-api.uber.com/v1/eats/stores/abc/menus"},
		{"PUT", "https://test-api.uber.com/v2/eats/stores/abc"},
		{"PUT", "https://test-api.uber.com/v2/eats/stores/abc/menus/items/xyz"},
		{"PATCH", "https://test-api.uber.com/v2/eats/stores/abc/menus/items/xyz"},
		{"DELETE", "https://test-api.uber.com/v2/eats/stores/abc/menus/items/xyz"},
		{"POST", "https://test-api.uber.com/v2/eats/stores/abc/menus/items"},
		{"POST", "https://test-api.uber.com/v2/eats/stores/abc/menus/items/"},
		{"POST", "https://test-api.uber.com/v2/eats/stores/abc/menus/items/xyz/x"},
		{"POST", "https://test-api.uber.com/v2/eats/stores/abc/menus/items/.."},
		{"POST", "https://test-api.uber.com/v2/eats/stores/abc/menus/items/a%2Fb"},
		{"POST", "https://test-api.uber.com/v2/eats/stores/abc/menus/categories/xyz"},
		// pos_data (spec 116): solo POST, PATCH y DELETE con su forma exacta. Un PUT no es nada que
		// Uber documente y los datos de la tienda siguen cerrados.
		{"PUT", "https://test-api.uber.com/v1/eats/stores/abc/pos_data"},
		{"DELETE", "https://test-api.uber.com/v1/eats/stores/abc"},
		{"PATCH", "https://test-api.uber.com/v1/eats/stores/abc"},
		{"PATCH", "https://test-api.uber.com/v1/eats/stores/abc/pos_data/x"},
		{"DELETE", "https://test-api.uber.com/v1/eats/stores/abc/pos_data/"},
		{"POST", "https://test-api.uber.com/x/v1/eats/stores/abc/pos_data"},
		{"PATCH", "https://test-api.uber.com/v1/eats/stores/../pos_data"},
		{"DELETE", "https://test-api.uber.com/v1/eats/stores/./pos_data"},
		{"PATCH", "https://test-api.uber.com/v1/eats/stores/a%2Fb/pos_data"},
		{"DELETE", "https://test-api.uber.com/v1/eats/stores/%2e%2e/pos_data"},
		{"PATCH", "https://test-api.uber.com/v1/eats/stores/abc/POS_DATA"},
		{"DELETE", "https://test-api.uber.com/v1/eats/stores//pos_data"},
		{"PATCH", "https://test-api.uber.com/v1/eats/stores/a/b/pos_data"},
		{"DELETE", "https://test-api.uber.com/v1/eats/stores/abc/pos_data/../menus"},
		{"PATCH", "https://test-api.uber.com/v2/eats/stores/abc/menus"},
		// Los verbos nuevos no abren las rutas de antes: siguen siendo solo POST.
		{"PATCH", "https://test-api.uber.com/v1/eats/orders/abc/accept_pos_order"},
		{"DELETE", "https://test-api.uber.com/v1/delivery/order/abc/ready"},
		{"PATCH", "https://test-api.uber.com/v1/delivery/store/abc/update-store-status"},
		{"DELETE", "https://test-api.uber.com/v1/eats/orders/abc/deny_pos_order"},
		{"POST", "https://test-api.uber.com/v1/eats/store/abc/status"},
		{"POST", "https://test-api.uber.com/v1/eats/orders/abc/accept_pos_order/../../menus"},
		// «Listo» (spec 109) pasa SOLO con su forma exacta: un sufijo `/ready` abriría cualquier otra
		// ruta que termine igual.
		{"POST", "https://test-api.uber.com/v1/eats/stores/abc/ready"},
		{"POST", "https://test-api.uber.com/v1/delivery/order/a/b/ready"},
		{"POST", "https://test-api.uber.com/v1/delivery/order/abc/ready/x"},
		{"POST", "https://test-api.uber.com/v1/delivery/order//ready"},
		{"PUT", "https://test-api.uber.com/v1/delivery/order/abc/ready"},
		{"POST", "https://test-api.uber.com/v1/delivery/order/abc/../../../v2/eats/stores/x/menus/ready"},
		{"POST", "https://test-api.uber.com/v1/delivery/order/../ready"},
		{"POST", "https://test-api.uber.com/v1/delivery/order/./ready"},
		{"POST", "https://test-api.uber.com/v1/delivery/order/a%2Fb/ready"},
		{"POST", "https://test-api.uber.com/v1/delivery/order/abc/READY"},
		{"POST", "https://test-api.uber.com/v1/DELIVERY/order/abc/ready"},
		// Cancelar (spec 114) pasa SOLO con su forma exacta: `/cancel` es un sufijo demasiado común.
		{"POST", "https://test-api.uber.com/v1/eats/orders/abc/cancel/x"},
		{"POST", "https://test-api.uber.com/v1/eats/orders/a/b/cancel"},
		{"POST", "https://test-api.uber.com/v1/eats/orders//cancel"},
		{"POST", "https://test-api.uber.com/v1/eats/orders/../cancel"},
		{"POST", "https://test-api.uber.com/v1/eats/orders/./cancel"},
		{"POST", "https://test-api.uber.com/v1/eats/orders/abc/../../stores/x/cancel"},
		{"PUT", "https://test-api.uber.com/v1/eats/orders/abc/cancel"},
		{"DELETE", "https://test-api.uber.com/v1/eats/orders/abc/cancel"},
		{"POST", "https://test-api.uber.com/v1/eats/stores/abc/cancel"},
		{"POST", "https://test-api.uber.com/v1/eats/order/abc/cancel"},
		{"POST", "https://test-api.uber.com/v2/eats/orders/abc/cancel"},
		// La tienda (spec 115): solo estado y tiempo de preparación, con su forma exacta. Los datos
		// de la tienda, su reparto propio y sus días festivos siguen cerrados.
		{"POST", "https://test-api.uber.com/v1/delivery/store/abc"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/abc/update-fulfillment-configuration"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/abc/holiday-hours"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/abc/update-store-status/x"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/abc/update-store-prep-time/x"},
		{"POST", "https://test-api.uber.com/x/v1/delivery/store/abc/update-store-status"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/../update-store-status"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/./update-store-prep-time"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/a/b/update-store-status"},
		{"POST", "https://test-api.uber.com/v1/delivery/store//update-store-status"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/a%2Fb/update-store-status"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/%2e%2e/update-store-status"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/%2E/update-store-prep-time"},
		{"POST", "https://test-api.uber.com/v1/delivery/store/abc/update-store-status/../../../../v2/eats/stores/abc/menus"},
		{"POST", "https://test-api.uber.com/v1/delivery/stores/abc/update-store-status"},
		{"PUT", "https://test-api.uber.com/v1/delivery/store/abc/update-store-status"},
		{"PATCH", "https://test-api.uber.com/v1/delivery/store/abc/update-store-prep-time"},
		{"DELETE", "https://test-api.uber.com/v1/delivery/store/abc/update-store-status"},
	}
	for _, c := range casos {
		req, err := http.NewRequest(c.metodo, c.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := rt.RoundTrip(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if err == nil {
			t.Errorf("%s %s pasó el guardia", c.metodo, c.url)
		}
	}

	// Y las dos que SÍ tienen que pasar, o la feature no existe.
	for _, url := range []string{
		"https://test-api.uber.com/v1/eats/orders/abc-123/accept_pos_order",
		"https://test-api.uber.com/v1/eats/orders/abc-123/deny_pos_order",
		"https://test-api.uber.com/v1/delivery/order/abc-123/ready",
		"https://test-api.uber.com/v1/eats/orders/abc-123/cancel",
		"https://test-api.uber.com/v1/delivery/store/bd1ed236-ee79/update-store-status",
		"https://test-api.uber.com/v1/delivery/store/bd1ed236-ee79/update-store-prep-time",
		"https://test-api.uber.com/v2/eats/stores/bd1ed236-ee79/menus/items/Crepa_Dulce%20(1)",
	} {
		req, err := http.NewRequest("POST", url, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := rt.RoundTrip(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if err == nil {
			t.Errorf("%s no llegó al socket", url)
		} else if !strings.Contains(err.Error(), "no debió llegar al socket") {
			t.Errorf("%s lo bloqueó el guardia: %v", url, err)
		}
	}
	// Y la configuración de la integración (spec 116), con sus tres verbos.
	for _, m := range []string{"POST", "PATCH", "DELETE"} {
		req, err := http.NewRequest(m, "https://test-api.uber.com/v1/eats/stores/3806dacf-965d/pos_data", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := rt.RoundTrip(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "no debió llegar al socket") {
			t.Errorf("%s pos_data lo bloqueó el guardia: %v", m, err)
		}
	}
	// Y subir el menú completo (spec 123).
	req, err := http.NewRequest("PUT", "https://test-api.uber.com/v2/eats/stores/bd1ed236-ee79/menus", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "no debió llegar al socket") {
		t.Errorf("subir el menú lo bloqueó el guardia: %v", err)
	}
}
