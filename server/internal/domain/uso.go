package domain

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

// EL USO DEL SISTEMA (spec 017): qué se puede contar y cómo se cuenta.
//
// Todo lo de aquí es puro: recibe números y cadenas, no toca base ni red. Es lo que permite probar
// la regla de anonimato sin montar un Postgres, y lo que hace que esa regla se decida en un solo
// lugar en vez de repartida por el servicio.

// MaxEventosPorLote acota lo que una tableta puede mandar de un golpe.
//
// El cliente manda de a 20; un lote de cientos solo puede venir de un bucle. El tope no protege la
// base —de eso se encargan la lista blanca y los `check` de las columnas— sino el camino: la llave
// del limitador y la línea de log se arman con lo que llega.
const MaxEventosPorLote = 50

// EventoDeUso es un hecho: alguien abrió una pantalla, o disparó una acción dentro de ella.
//
// SIN QUIÉN. No es un olvido ni algo que el servicio filtre después: este tipo no tiene dónde
// guardar a una persona, y la tabla tampoco. Lo que no existe no se llena por descuido.
type EventoDeUso struct {
	Pantalla string `json:"pantalla"`
	// Vacío = fue una apertura de pantalla. Las dos cosas son el mismo hecho —alguien hizo algo en
	// una pantalla— y por eso viajan y se guardan igual.
	Accion string `json:"accion,omitempty"`
}

// UsoAgregado es una combinación del lote con cuántas veces ocurrió.
type UsoAgregado struct {
	Pantalla string
	Accion   string
	Veces    int
}

// pantallasMedibles es la lista blanca de pantallas.
//
// Es una lista en el código y no una tabla en la base a propósito: un catálogo tendría que
// sembrarse por migración, mantenerse sincronizado con las rutas del front y, al agregar una
// pantalla, fallaría EN PRODUCCIÓN con una FK en vez de fallar al compilar. Esta se revisa en el
// diff y viaja con el binario que la valida.
//
// La consecuencia en la base es la que importa: solo entran valores de aquí, así que el número de
// combinaciones distintas está acotado por construcción y el agregado no se puede inflar.
// Son las rutas que el POS tiene HOY, ni una más: una entrada que no corresponde a ninguna pantalla
// real es un cero permanente en el mapa, y un cero que nunca sube se lee como "nadie la usa" en vez
// de como "no existe".
var pantallasMedibles = map[string]struct{}{
	"pos":        {},
	"pedidos":    {},
	"caja":       {},
	"reportes":   {},
	"ventas":     {},
	"gastos":     {},
	"catalogo":   {},
	"inventario": {},
	"usuarios":   {},
	"negocio":    {},
	"impresion":  {},
	"cuenta":     {},
	// Menús de plataforma (spec 020). VAN AQUÍ Y EN `rutas-medidas.ts` del front: lo que no está
	// en esta lista se descarta en el servidor y solo deja un `usage_descartado` en el log, así
	// que la medición de la pantalla sale vacía SIN un solo error visible.
	"plataformas": {},
	"emparejar":   {},
	// Las otras tres secciones del módulo de Plataformas (spec 107); «plataformas» es Resumen.
	"plataformas-menu":     {},
	"plataformas-conexion": {},
	"liquidaciones":        {},
	// Asistencia (spec 033): checar es de todos; el reporte va en la misma ruta.
	"asistencia": {},
	// Lo que se echó a perder (spec 039): la captura es de todos los del local.
	"merma": {},
	// Interfaz e Integraciones (spec 085): el menú nuevo las movió a Ajustes y no se medían.
	"apariencia":    {},
	"integraciones": {},
	// «Se acabó» (spec 084).
	"se-acabo": {},
	// La campana de avisos (spec 084).
	"avisos": {},
}

// accionesMedibles son las acciones con nombre que vale la pena contar, por pantalla.
//
// Que sea una lista corta y no «cualquier clic» es lo que mantiene el volumen acotado y el mapa
// legible: lo que se busca es saber qué cuesta trabajo, no registrar cada toque.
//
// SOLO LO QUE ALGUIEN DISPARA HOY. La primera versión de esta lista tenía doce acciones y el front
// enganchaba cuatro: las otras ocho habrían salido en el mapa como ceros permanentes, que se leen
// como «nadie la usa» y no como «nadie la midió» — el mismo modo de falla que el comentario de
// arriba describe para las pantallas. Agregar una es una línea aquí y una llamada allá, juntas.
var accionesMedibles = map[string]map[string]struct{}{
	"pos":      {"cobrar": {}, "split-by-products": {}, "move-lines": {}, "void-payment": {}},
	"pedidos":  {"cobrar": {}, "split-by-products": {}, "move-lines": {}, "void-payment": {}, "close-order": {}, "cancel-pending": {}},
	"caja":     {"abrir-turno": {}, "cerrar-turno": {}, "contar-efectivo": {}, "traspaso": {}},
	"catalogo": {"editar-producto": {}},
	// Compras que suman al almacén (spec 038).
	"gastos": {"registrar-compra": {}, "corregir-compra": {}, "editar-gasto": {}, "recibir-entrega": {}},
	// Salud del inventario (spec 037), Por recibir y Conteo (spec 038) son pestañas de Almacén, no
	// rutas: se miden como acciones.
	"inventario": {
		"ver-salud": {}, "exportar-salud": {},
		"ver-por-recibir": {}, "recibir": {}, "ver-conteo": {}, "cerrar-conteo": {},
		// Spec 039: la pestaña de lo que se echó a perder y el faltante de un conteo.
		"ver-merma": {}, "ver-faltante": {},
		// Spec 096: conteo contra ventas.
		"ver-contra-ventas": {},
		// Spec 084: guardar las alertas de un artículo y las de varios a la vez.
		"alertas": {}, "alertas-lote": {}, "destinatarios": {}, "enviar-lista": {},
		// Spec 042: los artículos del almacén y su ficha.
		"ver-articulos": {}, "crear-articulo": {}, "editar-articulo": {}, "corregir-costo": {},
		"archivar-articulo": {}, "cambiar-unidad": {},
		// Spec 056: unir insumos y descartar un par de posibles duplicados.
		"unir-insumos": {}, "no-son-lo-mismo": {},
		"capturar-densidad": {}, "pesar-con-empaque": {},
	},
	// Lo que se echó a perder (spec 039). Aprobar y rechazar se hacen en la hoja de la franja, que
	// se abre sobre cualquier pantalla: se cuentan aquí para no repartirlas entre pantallas.
	"merma":    {"registrar": {}, "deshacer": {}, "aprobar": {}, "rechazar": {}},
	"se-acabo": {"reportar": {}, "confirmar": {}, "no-lo-encuentro": {}, "deshacer": {}},
	"avisos":   {"abrir": {}, "arrived": {}, "dismiss": {}, "alias": {}, "created": {}},
}

// maxNombreDePantalla y maxNombreDeAccion son el espejo de los `check` de la migración 0069.
//
// Están en los dos lados a propósito: el de Go rechaza en la frontera y el de la columna cierra la
// vía de cualquier ruta futura que se salte esta validación.
const (
	maxNombreDePantalla = 40
	maxNombreDeAccion   = 60
)

// EventoDeUsoValido dice si ese par (pantalla, acción) se puede contar.
//
// Una acción vacía significa apertura de pantalla, no «acción desconocida».
func EventoDeUsoValido(pantalla, accion string) bool {
	if len(pantalla) == 0 || len(pantalla) > maxNombreDePantalla {
		return false
	}
	if _, ok := pantallasMedibles[pantalla]; !ok {
		return false
	}
	if accion == "" {
		return true
	}
	if len(accion) > maxNombreDeAccion {
		return false
	}
	_, ok := accionesMedibles[pantalla][accion]
	return ok
}

// permissionByScreen es el permiso que abre cada pantalla medible ("" = cualquier sesión), el
// mismo que pide el router (spec 068).
//
// Sin esto, la lista blanca acota el conjunto de valores pero no su coherencia: un mesero con su
// propio token puede reportar treinta aperturas por minuto de la pantalla de usuarios —que un GET
// suyo recibiría con 403— y el mapa diría que es la más usada del sistema. Con roles por empresa
// la pregunta es por permiso: un rol propio con «ver ventas» sí mide Ventas.
var permissionByScreen = map[string]Permission{
	"pos":         "",
	"pedidos":     "",
	"cuenta":      "",
	"asistencia":  "",
	"caja":        PermCashOperate,
	"ventas":      PermSalesView,
	"reportes":    PermReportsView,
	"gastos":      PermExpensesCapture,
	"inventario":  PermInventoryView,
	"catalogo":    PermMenuConfigure,
	"usuarios":    PermEmployeesManage,
	"negocio":     PermBusinessConfigure,
	"impresion":   PermBusinessConfigure,
	"plataformas": PermPlatformsConfigure,
	"emparejar":   PermPlatformsConfigure,
	// Spec 107: Liquidaciones con el mismo permiso con que el servidor sirve sus cifras.
	"plataformas-menu":     PermPlatformsConfigure,
	"plataformas-conexion": PermPlatformsConfigure,
	"liquidaciones":        PermSalesView,
	"merma":                PermInventoryWriteOff,
	"apariencia":           "",
	"integraciones":        PermIntegrationsManage,
	"se-acabo":             PermInventoryReportOut,
	"avisos":               PermInventoryReportOut,
}

// ScreenAllowed dice si quien tiene esos permisos puede siquiera abrir esa pantalla.
func ScreenAllowed(pantalla string, perms []Permission) bool {
	p, ok := permissionByScreen[pantalla]
	if !ok {
		return false
	}
	return p == "" || slices.Contains(perms, p)
}

// RolMedible dice si ese rol es uno de los que el sistema tiene.
//
// Son CUATRO y no tres: `mesero` existe desde la primera migración, y el spec lo había olvidado.
// Una lista de tres lo manda al camino de error en vez de contarlo, y el mapa se queda ciego justo
// con el rol del que menos se sabe.
func RolMedible(r Role) bool { return r.Valid() }

// PreAgregarUso agrupa el lote por (pantalla, acción) y cuenta cuántas veces ocurrió cada uno.
//
// NO es una optimización cosmética. Cada `update` deja en Postgres la versión vieja de la fila
// muerta, y las filas del día son pocas y calientes: medido sobre el esquema real, 135 filas
// recibiendo 2,000 incrementos de a uno pasan de 64 kB a 232 kB antes de que autovacuum llegue —y
// con decenas de miles de filas vivas, autovacuum tarda días en disparar—. Agrupar convierte hasta
// 50 escrituras físicas en una.
//
// Descarta lo que no está en la lista blanca Y lo que ese rol no podría haber abierto: un evento
// incoherente con quien lo manda es una mentira, y una medición llena de mentiras no sirve para
// decidir, que es lo único para lo que existe.
func PreAgregarUso(lote []EventoDeUso, perms []Permission) []UsoAgregado {
	if len(lote) == 0 {
		return nil
	}
	type llave struct{ pantalla, accion string }
	// El orden importa para que el resultado sea estable entre corridas: sin él, dos lotes iguales
	// producen `update`s en orden distinto y dos transacciones concurrentes pueden interbloquearse.
	orden := make([]llave, 0, len(lote))
	veces := make(map[llave]int, len(lote))
	for _, e := range lote {
		if !EventoDeUsoValido(e.Pantalla, e.Accion) || !ScreenAllowed(e.Pantalla, perms) {
			continue
		}
		k := llave{e.Pantalla, e.Accion}
		if _, visto := veces[k]; !visto {
			orden = append(orden, k)
		}
		veces[k]++
	}
	agregado := make([]UsoAgregado, 0, len(orden))
	for _, k := range orden {
		agregado = append(agregado, UsoAgregado{Pantalla: k.pantalla, Accion: k.accion, Veces: veces[k]})
	}
	return agregado
}

// RecortarLoteDeUso deja el lote en el tope. Lo que sobra se pierde, que es lo que esta feature
// tiene permitido hacer con una medición.
func RecortarLoteDeUso(lote []EventoDeUso) []EventoDeUso {
	if len(lote) <= MaxEventosPorLote {
		return lote
	}
	return lote[:MaxEventosPorLote]
}

// DecisionDeCorte dice qué se puede escribir de una medición sin señalar a una persona.
type DecisionDeCorte int

const (
	// GuardarConRol: ese rol tiene suficiente gente como para que el conteo no sea de nadie.
	GuardarConRol DecisionDeCorte = iota
	// GuardarSinCorte: el rol no se escribe, pero la medición sí — el balde de lo suprimido tapa
	// a más de una persona.
	GuardarSinCorte
	// NoGuardar: ni siquiera sin rol. Escribirla sería escribir a una persona.
	NoGuardar
)

// MinimoParaCortar: por debajo de dos personas, un conteo es de alguien.
const MinimoParaCortar = 2

// CortarPorRol decide qué se guarda de una medición hecha por `rol`, mirando la plantilla ENTERA.
//
// La regla obvia —«si ese rol tiene menos de dos activos, déjalo en blanco»— tiene un agujero que
// costó una auditoría: la supresión se decide rol por rol, pero **todo lo suprimido cae en el mismo
// balde `role is null`**. Cuando exactamente un rol queda por debajo del umbral, ese balde ES esa
// persona, y la consola lo pinta con la etiqueta «sin corte», que promete justo lo contrario.
//
// El caso no es hipotético: con 1 admin, 2 gerentes, 3 cajeros y 2 meseros —la plantilla típica de
// un local— el gerente, el cajero y el mesero se guardan con su rol, y `null` es el dueño.
//
// Por eso hay un tercer resultado: cuando el balde no alcanza a tapar a nadie, la medición **se
// pierde**. Es lo que esta feature tiene permitido hacer; escribir un nombre no lo es.
//
// Un rol propio (rol "", spec 068) nunca se corta: puede ser de una sola persona. Su gente
// (activosPorRol[""]) cae siempre en el balde.
func CortarPorRol(activosPorRol map[Role]int, rol Role) DecisionDeCorte {
	if rol != "" && !RolMedible(rol) {
		return NoGuardar
	}
	if rol != "" && activosPorRol[rol] >= MinimoParaCortar {
		return GuardarConRol
	}
	// Cuánta gente cae en el balde de lo suprimido: la suma de los roles que tampoco se pueden
	// cortar, más los de roles propios. Un rol SIN nadie activo aporta cero.
	enElBalde := activosPorRol[""]
	for r, activos := range activosPorRol {
		if r != "" && activos > 0 && activos < MinimoParaCortar {
			enElBalde += activos
		}
	}
	if enElBalde >= MinimoParaCortar {
		return GuardarSinCorte
	}
	return NoGuardar
}

// PantallasMedibles devuelve la lista blanca, ordenada.
//
// La usa el mapa para que las pantallas que NADIE abrió aparezcan en cero: «qué no usa nadie» es la
// mitad de la pregunta, y una pantalla que se omite por no tener filas se lee como que no existe.
func PantallasMedibles() []string {
	nombres := make([]string, 0, len(pantallasMedibles))
	for n := range pantallasMedibles {
		nombres = append(nombres, n)
	}
	sort.Strings(nombres)
	return nombres
}

// RangoDeUsoValido rechaza lo que no se puede contestar.
//
// Un `desde` más viejo que la retención NO se recorta en silencio a lo que hay: devolver otro rango
// del que se pidió es una pantalla que miente, y nadie la audita porque se ve bien (principio V).
func RangoDeUsoValido(desde, hasta time.Time, retencionEnDias int) error {
	if desde.IsZero() || hasta.IsZero() {
		return fmt.Errorf("%w: falta el periodo", ErrValidation)
	}
	if hasta.Before(desde) {
		return fmt.Errorf("%w: el periodo termina antes de empezar", ErrValidation)
	}
	masViejoPosible := time.Now().AddDate(0, 0, -retencionEnDias)
	if desde.Before(masViejoPosible.Truncate(24 * time.Hour)) {
		return fmt.Errorf("%w: solo se conservan %d días de uso", ErrValidation, retencionEnDias)
	}
	return nil
}
