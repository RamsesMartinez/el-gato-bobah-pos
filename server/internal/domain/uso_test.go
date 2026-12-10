package domain

import (
	"slices"
	"strings"
	"testing"
)

// LA LISTA BLANCA ES LA ÚNICA PUERTA.
//
// Sin ella, cuántos valores distintos hay en la base lo decide el cliente: un bucle en el front, o
// una versión vieja que manda nombres que ya no existen, llenan la tabla de basura y el agregado
// deja de agregar. Además es lo que hace legible el mapa — «cobrar» es una acción, «clic en el
// botón azul» no.
func TestLaListaBlancaDeUso(t *testing.T) {
	casos := []struct {
		nombre   string
		pantalla string
		accion   string
		valido   bool
	}{
		{"pantalla conocida, sin acción", "pos", "", true},
		{"pantalla y acción conocidas", "caja", "cerrar-turno", true},
		{"pantalla inventada", "pantalla-que-no-existe", "", false},
		{"acción inventada en pantalla buena", "pos", "hacer-magia", false},
		{"pantalla vacía", "", "", false},
		{"pantalla larguísima", strings.Repeat("a", 100), "", false},
		// El servidor no puede confiar en que el cliente recorte: lo que llega, llega.
		{"acción larguísima", "pos", strings.Repeat("b", 100), false},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			if got := EventoDeUsoValido(c.pantalla, c.accion); got != c.valido {
				t.Fatalf("EventoDeUsoValido(%q, %q) = %v, quiere %v", c.pantalla, c.accion, got, c.valido)
			}
		})
	}
}

// LAS ACCIONES DE DIVIDIR LA CUENTA SE CUENTAN (spec 027, D-15). En inglés porque se guardan como
// dato: renombrarlas después dejaría el histórico ilegible.
func TestSplitBillActionsAreCounted(t *testing.T) {
	for _, c := range []struct{ screen, action string }{
		{"pos", "split-by-products"}, {"pos", "move-lines"}, {"pos", "void-payment"},
		{"pedidos", "split-by-products"}, {"pedidos", "move-lines"}, {"pedidos", "void-payment"},
		{"pedidos", "close-order"}, {"pedidos", "cancel-pending"},
	} {
		if !EventoDeUsoValido(c.screen, c.action) {
			t.Errorf("(%s, %s) se descartaría en silencio", c.screen, c.action)
		}
	}
}

// EL LOTE SE PRE-AGREGA ANTES DE ESCRIBIR, Y ESO NO ES UNA OPTIMIZACIÓN COSMÉTICA.
//
// Cada `update` deja en Postgres la versión vieja de la fila muerta. Medido sobre el esquema real:
// 135 filas recibiendo 2,000 incrementos de a uno pasan de 64 kB a 232 kB antes de que autovacuum
// llegue —y con decenas de miles de filas vivas, autovacuum tarda días en disparar—. Agrupar el
// lote convierte hasta 50 escrituras físicas en una.
func TestElLoteDeUsoSePreAgrega(t *testing.T) {
	lote := []EventoDeUso{
		{Pantalla: "pos"},
		{Pantalla: "pos"},
		{Pantalla: "pos", Accion: "cobrar"},
		{Pantalla: "caja", Accion: "cerrar-turno"},
		{Pantalla: "pos"},
	}
	agregado := PreAgregarUso(lote, PermissionsFor(RoleCajero))

	if len(agregado) != 3 {
		t.Fatalf("quedaron %d combinaciones y hay 3 distintas: %+v", len(agregado), agregado)
	}
	for _, a := range agregado {
		quiere := 1
		if a.Pantalla == "pos" && a.Accion == "" {
			quiere = 3
		}
		if a.Veces != quiere {
			t.Errorf("(%s, %q) = %d veces, quiere %d", a.Pantalla, a.Accion, a.Veces, quiere)
		}
	}
}

// Un lote enorme se recorta ANTES de tocar nada.
//
// El tope no protege la base —eso lo hace el resto— sino el camino: la llave del limitador y la
// línea de log viven de lo que llega, y un lote de miles solo puede venir de un bucle.
func TestElLoteDeUsoSeRecorta(t *testing.T) {
	lote := make([]EventoDeUso, MaxEventosPorLote+50)
	for i := range lote {
		lote[i] = EventoDeUso{Pantalla: "pos"}
	}
	if n := len(RecortarLoteDeUso(lote)); n != MaxEventosPorLote {
		t.Fatalf("el lote quedó en %d y el tope es %d", n, MaxEventosPorLote)
	}
	corto := []EventoDeUso{{Pantalla: "pos"}}
	if n := len(RecortarLoteDeUso(corto)); n != 1 {
		t.Fatalf("un lote corto se recortó a %d", n)
	}
}

// EL CORTE POR ROL SE APAGA CUANDO IDENTIFICA A UNA PERSONA (FR-009).
//
// Decir «el rol gerente hizo estas 40 acciones» en una empresa con UN gerente es decir su nombre.
// Es la mitad que hace real la promesa de no guardar la identidad: sin esto, la promesa se rompe en
// la pantalla aunque la columna no exista.
//
// Se decide con un número —cuántos usuarios activos tiene ese rol— y no con la base, para que sea
func TestElCorteDeRolSeApagaCuandoIdentifica(t *testing.T) {
	// Con una sola persona en el rol, el corte no se da. Es el mismo borde de siempre, ahora
	// expresado sobre la plantilla entera: ver TestElBaldeSinCorteNoPuedeSerUnaSolaPersona para el
	// caso que esta versión de la regla agregó.
	plantilla := map[Role]int{RoleCajero: 3, RoleMesero: 3}
	casos := []struct {
		activos int
		quiere  DecisionDeCorte
	}{
		{0, NoGuardar}, // nadie: no hay corte que dar, y el balde no tapa a nadie
		{1, NoGuardar}, // el caso que importa
		{2, GuardarConRol},
		{9, GuardarConRol},
	}
	for _, c := range casos {
		plantilla[RoleGerente] = c.activos
		if got := CortarPorRol(plantilla, RoleGerente); got != c.quiere {
			t.Errorf("con %d gerentes activos = %v, quiere %v", c.activos, got, c.quiere)
		}
	}
}

// Los CUATRO roles del sistema se pueden contar, no tres.
//
// El spec nombraba tres —cajero, gerente, administrador— y `mesero` existe desde la migración 0001.
// Una lista de tres lo manda al camino de error en vez de contarlo, y el mapa se quedaría ciego
// justo con el rol del que menos se sabe.
func TestSeCuentanLosCuatroRoles(t *testing.T) {
	for _, r := range []Role{RoleAdmin, RoleGerente, RoleCajero, RoleMesero} {
		if !RolMedible(r) {
			t.Errorf("el rol %q no se puede medir, y existe en el sistema", r)
		}
	}
	if RolMedible(Role("inventado")) {
		t.Error("un rol que no existe no debería medirse")
	}
}

// TODA PANTALLA MEDIBLE DICE QUIÉN PUEDE ABRIRLA.
//
// La mitad barata de la desincronización: una pantalla nueva en la lista blanca sin su renglón de
// roles se descartaría SIEMPRE —`PantallaPermitidaParaRol` devuelve false para lo que no conoce— y
// el mapa mostraría un cero permanente que se lee como «nadie la usa».
func TestTodaPantallaMedibleTieneRoles(t *testing.T) {
	for _, pantalla := range PantallasMedibles() {
		if !ScreenAllowed(pantalla, AllPermissions()) {
			t.Errorf("la pantalla %q no dice qué roles pueden abrirla: sus eventos se descartarían todos, en silencio", pantalla)
		}
	}
}

// UN ROL NO PUEDE REPORTAR USO DE UNA PANTALLA QUE NO PUEDE ABRIR.
//
// La lista blanca acota el CONJUNTO de valores, no su coherencia. Sin esto, un mesero manda treinta
// aperturas por minuto de la pantalla de usuarios —que un GET suyo recibiría con 403— y el mapa
// dice que es la más usada del sistema. No es una fuga: es una medición que se puede llenar de
// mentiras desde adentro, y entonces deja de servir para lo único que existe.
func TestUnRolNoReportaPantallasQueNoPuedeAbrir(t *testing.T) {
	mentira := []EventoDeUso{{Pantalla: "usuarios"}, {Pantalla: "negocio"}}
	if n := len(PreAgregarUso(mentira, PermissionsFor(RoleMesero))); n != 0 {
		t.Fatalf("el mesero reportó %d pantallas de administración: el mapa se llena de mentiras desde adentro", n)
	}
	// Y lo que sí puede abrir, se cuenta.
	if n := len(PreAgregarUso([]EventoDeUso{{Pantalla: "pos"}}, PermissionsFor(RoleMesero))); n != 1 {
		t.Fatal("el mesero no pudo reportar el POS, que es donde trabaja")
	}
	// El admin sí ve las de administración.
	if n := len(PreAgregarUso(mentira, PermissionsFor(RoleAdmin))); n != 2 {
		t.Fatalf("el admin reportó %d de 2 pantallas suyas", n)
	}
}

// EL BALDE «SIN CORTE» PUEDE SER UNA SOLA PERSONA, y ése es el caso que la regla vieja no veía.
//
// La supresión se decidía rol por rol y de forma independiente: cada rol bajo el umbral caía en el
// mismo `role is null`. Cuando **exactamente un rol** queda por debajo, ese balde ES esa persona —y
// la consola lo pinta con la etiqueta «sin corte», que promete justo lo contrario—.
//
// El escenario es la plantilla típica del cliente de hoy, no una hipótesis.
func TestElBaldeSinCorteNoPuedeSerUnaSolaPersona(t *testing.T) {
	casos := []struct {
		nombre  string
		activos map[Role]int
		rol     Role
		quiere  DecisionDeCorte
	}{
		{
			// 1 admin · 2 gerentes · 3 cajeros · 2 meseros: el único suprimido es el admin, así que
			// `sin corte` es el dueño y su rejilla completa queda etiquetada con su puesto.
			nombre:  "un solo rol bajo el umbral: no se guarda nada",
			activos: map[Role]int{RoleAdmin: 1, RoleGerente: 2, RoleCajero: 3, RoleMesero: 2},
			rol:     RoleAdmin,
			quiere:  NoGuardar,
		},
		{
			nombre:  "y los roles que sí se cortan siguen contándose",
			activos: map[Role]int{RoleAdmin: 1, RoleGerente: 2, RoleCajero: 3, RoleMesero: 2},
			rol:     RoleCajero,
			quiere:  GuardarConRol,
		},
		{
			// Dos roles de una persona cada uno: el balde tiene dos, y ya no señala a nadie.
			nombre:  "dos roles bajo el umbral: el balde tapa a los dos",
			activos: map[Role]int{RoleAdmin: 1, RoleMesero: 1, RoleCajero: 3},
			rol:     RoleAdmin,
			quiere:  GuardarSinCorte,
		},
		{
			nombre:  "un local de una sola persona no se mide",
			activos: map[Role]int{RoleAdmin: 1},
			rol:     RoleAdmin,
			quiere:  NoGuardar,
		},
		{
			// Un rol sin nadie activo no aporta al balde: no hay a quién tapar con él.
			nombre:  "los roles vacíos no cuentan como personas en el balde",
			activos: map[Role]int{RoleAdmin: 1, RoleGerente: 0, RoleMesero: 0, RoleCajero: 4},
			rol:     RoleAdmin,
			quiere:  NoGuardar,
		},
		{
			nombre:  "un rol que no existe en la plantilla no se guarda",
			activos: map[Role]int{RoleCajero: 5},
			rol:     Role("cocina"),
			quiere:  NoGuardar,
		},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			if got := CortarPorRol(c.activos, c.rol); got != c.quiere {
				t.Fatalf("CortarPorRol(%v, %q) = %v, quiere %v", c.activos, c.rol, got, c.quiere)
			}
		})
	}
}

// Salud del inventario (spec 037) es una pestaña de Almacén, no una ruta: se cuenta como acciones de
// «inventario». Si alguien la saca de la lista, la medición de la pestaña sale en cero sin un error.
func TestInventoryHealthIsMeasuredInsideInventory(t *testing.T) {
	for _, a := range []string{"ver-salud", "exportar-salud"} {
		if !EventoDeUsoValido("inventario", a) {
			t.Errorf("la acción %q de inventario se descarta: la pestaña Salud no se mediría", a)
		}
	}
	// Quien puede ver la pestaña puede abrir la pantalla que la contiene; si no, sus aperturas se
	// descartarían por rol.
	for _, r := range []Role{RoleAdmin, RoleGerente, RoleCajero, RoleMesero} {
		if slices.Contains(PermissionsFor(r), PermInventoryHealthView) && !ScreenAllowed("inventario", PermissionsFor(r)) {
			t.Errorf("el rol %q ve la salud del inventario pero su medición se descarta por rol", r)
		}
	}
}

// Las pestañas y acciones de compras y conteo (spec 038): si alguna sale de la lista blanca, su
// medición se descarta en el servidor sin un solo error.
func TestPurchasesAndCountsAreMeasured(t *testing.T) {
	for pantalla, acciones := range map[string][]string{
		"gastos":     {"registrar-compra", "corregir-compra"},
		"inventario": {"ver-por-recibir", "recibir", "ver-conteo", "cerrar-conteo"},
	} {
		for _, a := range acciones {
			if !EventoDeUsoValido(pantalla, a) {
				t.Errorf("la acción %q de %q se descarta", a, pantalla)
			}
		}
	}
}

// Lo que cada rol sugerido puede medir es lo mismo que antes de los roles por empresa (spec 068),
// salvo «negocio»: la medición lo tenía solo para el admin, y el router siempre se lo dejó abrir
// también al gerente. Ahora la medición dice lo mismo que el router.
func TestEachSuggestedRoleMeasuresTheSameScreensAsBefore(t *testing.T) {
	antes := map[string][]Role{
		"pos": {RoleAdmin, RoleGerente, RoleCajero, RoleMesero}, "pedidos": {RoleAdmin, RoleGerente, RoleCajero, RoleMesero},
		"cuenta": {RoleAdmin, RoleGerente, RoleCajero, RoleMesero}, "caja": {RoleAdmin, RoleGerente, RoleCajero},
		"ventas": {RoleAdmin, RoleGerente}, "reportes": {RoleAdmin, RoleGerente}, "gastos": {RoleAdmin, RoleGerente},
		"inventario": {RoleAdmin, RoleGerente}, "catalogo": {RoleAdmin, RoleGerente}, "usuarios": {RoleAdmin},
		"negocio": {RoleAdmin, RoleGerente}, "impresion": {RoleAdmin, RoleGerente}, "plataformas": {RoleAdmin, RoleGerente},
		"emparejar": {RoleAdmin, RoleGerente}, "asistencia": {RoleAdmin, RoleGerente, RoleCajero, RoleMesero},
		"merma":    {RoleAdmin, RoleGerente, RoleCajero, RoleMesero},
		"se-acabo": {RoleAdmin, RoleGerente, RoleCajero, RoleMesero},
		"avisos":   {RoleAdmin, RoleGerente, RoleCajero, RoleMesero},
	}
	for pantalla, roles := range antes {
		for _, r := range []Role{RoleAdmin, RoleGerente, RoleCajero, RoleMesero} {
			if got, want := ScreenAllowed(pantalla, PermissionsFor(r)), slices.Contains(roles, r); got != want {
				t.Errorf("%s abre %q = %v, antes %v", r, pantalla, got, want)
			}
		}
	}
}

// UN ROL PROPIO SE MIDE SIN ROL (spec 068): puede ser de una sola persona. Su gente cae en el balde
// sin corte, y el balde solo se guarda si tapa a dos o más.
func TestACustomRoleIsMeasuredWithoutRole(t *testing.T) {
	if got := CortarPorRol(map[Role]int{RoleGerente: 3, "": 1}, ""); got != NoGuardar {
		t.Errorf("una sola persona con rol propio = %v, quiere NoGuardar", got)
	}
	if got := CortarPorRol(map[Role]int{RoleAdmin: 1, "": 1}, ""); got != GuardarSinCorte {
		t.Errorf("rol propio + un admin en el balde = %v, quiere GuardarSinCorte", got)
	}
	if got := CortarPorRol(map[Role]int{RoleAdmin: 1, "": 1}, RoleAdmin); got != GuardarSinCorte {
		t.Errorf("el admin solo, con un rol propio en el balde = %v, quiere GuardarSinCorte", got)
	}
}

// INTERFAZ E INTEGRACIONES SE MIDEN (spec 085, issue #293). Sin medirlas, su cero en el mapa se leía
// como «nadie entra», justo cuando el menú nuevo las movió a Ajustes. Integraciones exige su permiso:
// un mesero con su propio token no puede inflar una pantalla que no abre.
func TestInterfaceAndIntegrationsAreMeasured(t *testing.T) {
	for _, p := range []string{"apariencia", "integraciones"} {
		if !EventoDeUsoValido(p, "") {
			t.Errorf("la apertura de %q se descarta", p)
		}
	}
	for _, r := range []Role{RoleAdmin, RoleGerente, RoleCajero, RoleMesero} {
		if !ScreenAllowed("apariencia", PermissionsFor(r)) {
			t.Errorf("%s no puede medir Interfaz, que abre cualquier sesión", r)
		}
		if got, want := ScreenAllowed("integraciones", PermissionsFor(r)), r == RoleAdmin; got != want {
			t.Errorf("%s mide Integraciones = %v, quiere %v (solo con integrations.manage)", r, got, want)
		}
	}
}

// «Se acabó» (spec 084) se mide: los cuatro roles reportan, y sus cuatro acciones cuentan.
func TestOutReportsAreMeasured(t *testing.T) {
	for _, a := range []string{"reportar", "confirmar", "no-lo-encuentro", "deshacer"} {
		if !EventoDeUsoValido("se-acabo", a) {
			t.Errorf("la acción %q de «Se acabó» no se cuenta", a)
		}
	}
}

// Las cuatro secciones del módulo de Plataformas se miden por separado (spec 107), cada una con el
// permiso con que se abre: Liquidaciones con «ver ventas», las otras con «configurar plataformas».
func TestPlatformsSectionsAreMeasured(t *testing.T) {
	want := map[string]Permission{
		"plataformas": PermPlatformsConfigure, "plataformas-menu": PermPlatformsConfigure,
		"plataformas-conexion": PermPlatformsConfigure, "liquidaciones": PermSalesView,
	}
	for p, perm := range want {
		if !EventoDeUsoValido(p, "") {
			t.Errorf("la apertura de %q se descarta", p)
		}
		if !ScreenAllowed(p, []Permission{perm}) {
			t.Errorf("%q no se mide con %s", p, perm)
		}
		if ScreenAllowed(p, []Permission{PermMenuConfigure}) {
			t.Errorf("%q se mide sin su permiso", p)
		}
	}
}
