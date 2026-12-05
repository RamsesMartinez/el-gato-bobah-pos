//go:build integration

package integration

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

func headquartersCode(t *testing.T, st *store.Store, company int64) string {
	t.Helper()
	var code string
	if err := st.Pool.QueryRow(context.Background(),
		`select code::text from branches where company_id = $1 and is_headquarters`, company).Scan(&code); err != nil {
		t.Fatal(err)
	}
	return code
}

func orderReferenceRow(t *testing.T, st *store.Store, id int64) (ref string, number int, bizDate time.Time) {
	t.Helper()
	if err := st.Pool.QueryRow(context.Background(),
		`select reference, daily_number, business_date from orders where id = $1`, id).Scan(&ref, &number, &bizDate); err != nil {
		t.Fatalf("leer la referencia del pedido %d: %v", id, err)
	}
	return ref, number, bizDate
}

// UN PEDIDO NUEVO NACE CON SU REFERENCIA Y SIN NÚMERO (spec 104).
//
// El código de su sucursal completado a 6, la fecha de negocio del PEDIDO (no la del turno: un
// turno abierto la víspera no estampa su fecha, 0062) y 6 al azar. El contador por turno ya no se
// toca: seguir contando dejaría el conteo visible por la API.
func TestANewOrderIsBornWithItsReferenceAndNoNumber(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	cajero := makeUser(t, st, "cajero_ref", "cajero")
	prod := makeProduct(t, st, "Café con referencia", decimal.RequireFromString("40"), true)
	sesion := abrirCajaPrincipal(t, st, cajero)
	// El turno se abrió la víspera: es el turno nocturno que cruza la medianoche.
	if _, err := st.Pool.Exec(ctx, `update register_sessions set business_date = $2::date - 1 where id = $1`, sesion, fixedNow); err != nil {
		t.Fatal(err)
	}
	svc := app.NewOrdersService(st, clock)

	llave := uuid.New()
	pedido, err := svc.Create(ctx, app.CreateOrderCmd{
		ClientUUID: llave, ServiceType: "mostrador", OpenedBy: cajero,
		Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
	})
	if err != nil {
		t.Fatalf("crear el pedido: %v", err)
	}
	ref, number, bizDate := orderReferenceRow(t, st, pedido.ID)
	code := headquartersCode(t, st, defaultCompanyID)
	want := code + strings.Repeat("0", 6-len(code)) + bizDate.Format("060102")
	if _, err := domain.ParseOrderReference(ref); err != nil || !strings.HasPrefix(ref, want) {
		t.Fatalf("el pedido nació con la referencia %q; quiere 18 caracteres que empiecen por %q (sucursal + fecha del pedido)", ref, want)
	}
	if number != 0 {
		t.Fatalf("el pedido nació con el número %d: el número por turno ya no se reparte", number)
	}
	if pedido.Reference == nil || *pedido.Reference != ref {
		t.Fatalf("la respuesta trae la referencia %v y la base %q", pedido.Reference, ref)
	}
	var contadores int
	if err := st.Pool.QueryRow(ctx, `select count(*) from folio_counters where register_session_id = $1`, sesion).Scan(&contadores); err != nil {
		t.Fatal(err)
	}
	if contadores != 0 {
		t.Fatalf("el contador del turno se escribió: la versión nueva ya no debe tocarlo")
	}

	// El mismo pedido reenviado (doble toque, reintento tras perder la red) devuelve el mismo, no
	// otro con otra referencia: el reintento por choque de referencia no se confunde con éste.
	otra, err := svc.Create(ctx, app.CreateOrderCmd{
		ClientUUID: llave, ServiceType: "mostrador", OpenedBy: cajero,
		Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
	})
	if err != nil || otra.ID != pedido.ID {
		t.Fatalf("el reenvío con la misma llave dio %v (pedido %v); quiere el mismo pedido %d", err, otra, pedido.ID)
	}

	// Cambiar el código de la sucursal no reescribe la referencia de un pedido ya hecho: es un hecho
	// impreso en el ticket del cliente.
	if _, err := st.Pool.Exec(ctx, `update branches set code = 'NVO' where company_id = $1 and is_headquarters`, defaultCompanyID); err != nil {
		t.Fatal(err)
	}
	if again, _, _ := orderReferenceRow(t, st, pedido.ID); again != ref {
		t.Fatalf("cambiar el código de la sucursal cambió la referencia vieja: %q → %q", ref, again)
	}
	nuevo, err := svc.Create(ctx, app.CreateOrderCmd{
		ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: cajero,
		Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _ := orderReferenceRow(t, st, nuevo.ID); !strings.HasPrefix(r, "NVO000") {
		t.Fatalf("el pedido siguiente nació con %q; quiere el código nuevo NVO000", r)
	}
}

// DOS TABLETAS CREANDO A LA VEZ EN EL MISMO TURNO: nombres y referencias distintos, y ninguna venta
// rechazada. Antes el contador del número serializaba también la elección del nombre; ahora la
// serializa su propio candado.
func TestTwoTabletsCreatingAtOnceGetDistinctNamesAndReferences(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	cajero := makeUser(t, st, "cajero_concurrente_ref", "cajero")
	prod := makeProduct(t, st, "Té concurrente", decimal.RequireFromString("30"), true)
	abrirCajaPrincipal(t, st, cajero)
	svc := app.NewOrdersService(st, clock)

	const n = 6
	var wg sync.WaitGroup
	ids := make([]int64, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			o, err := svc.Create(ctx, app.CreateOrderCmd{
				ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: cajero,
				Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
			})
			errs[i] = err
			if o != nil {
				ids[i] = o.ID
			}
		}(i)
	}
	wg.Wait()
	names, refs := map[string]bool{}, map[string]bool{}
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("una de %d ventas simultáneas falló: %v", n, errs[i])
		}
		var name, ref string
		if err := st.Pool.QueryRow(ctx, `select folio_name, reference from orders where id = $1`, ids[i]).Scan(&name, &ref); err != nil {
			t.Fatal(err)
		}
		if names[name] || refs[ref] {
			t.Fatalf("dos ventas simultáneas con el mismo nombre %q o referencia %q", name, ref)
		}
		names[name], refs[ref] = true, true
	}
}

// EL CÓDIGO DE SUCURSAL PARA LA REFERENCIA SE LEE BAJO RLS EN LOS TRES CASOS DONDE YA FALLÓ: la
// sucursal de otra empresa, la conexión reciclada y la sesión sin empresa no devuelven su código.
func TestOrderBranchCodeIsIsolated(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	owner := makeCompany(t, st, "empresa-codigo-a")
	other := makeCompany(t, st, "empresa-codigo-b")
	branch := headquartersOf(t, st, owner)

	inTheThreeCases(t, owner, other, func(t *testing.T, st *store.Store, ctx context.Context) {
		err := st.Pool.QueryRow(ctx, "select 1").Scan(new(int))
		if err != nil {
			t.Fatal(err)
		}
		_, err = st.QC(ctx).OrderBranchCode(ctx, db.OrderBranchCodeParams{BranchID: &branch})
		if err == nil {
			t.Fatalf("leyó el código de la sucursal %d de otra empresa", branch)
		}
		if !errors.Is(err, pgx.ErrNoRows) && !strings.Contains(err.Error(), "branch_ambiguous") {
			t.Fatalf("leer una sucursal ajena dio %v; quiere sin filas", err)
		}
	})
}

// VENTAS ENCUENTRA UN PEDIDO POR SU REFERENCIA (en minúsculas y con espacios), POR LOS 6 DEL FINAL Y
// UNO ANTERIOR POR SU «#N»; y bajo RLS, en los tres casos donde ya falló, la referencia de otra
// empresa no aparece.
func TestSalesFindsAnOrderByReferenceSuffixAndLegacyNumber(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	cajero := makeUser(t, st, "cajero_busca_ref", "cajero")
	prod := makeProduct(t, st, "Café buscado", decimal.RequireFromString("40"), true)
	abrirCajaPrincipal(t, st, cajero)
	pedido, err := app.NewOrdersService(st, clock).Create(ctx, app.CreateOrderCmd{
		ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: cajero,
		Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := *pedido.Reference
	// Un pedido anterior: sin referencia y con su número del turno.
	var viejo int64
	if err := st.Pool.QueryRow(ctx, `update orders set reference = null, daily_number = 41
		where id = (select id from orders where id <> $1 order by id limit 1) returning id`, pedido.ID).Scan(&viejo); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		copia, err := app.NewOrdersService(st, clock).Create(ctx, app.CreateOrderCmd{
			ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: cajero,
			Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
		})
		if err != nil {
			t.Fatal(err)
		}
		viejo = copia.ID
		if _, err := st.Pool.Exec(ctx, `update orders set reference = null, daily_number = 41 where id = $1`, viejo); err != nil {
			t.Fatal(err)
		}
	}

	buscar := func(st *store.Store, ctx context.Context, q string) []int64 {
		t.Helper()
		f := filtroDePrueba()
		f.Folio = q
		page, err := app.NewSalesService(st, clock).List(ctx, f)
		if err != nil {
			t.Fatalf("buscar %q: %v", q, err)
		}
		ids := []int64{}
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		return ids
	}
	for _, q := range []string{ref, " " + strings.ToLower(ref) + " ", strings.ToLower(ref[12:])} {
		if ids := buscar(st, ctx, q); len(ids) != 1 || ids[0] != pedido.ID {
			t.Errorf("buscar %q dio %v; quiere solo el pedido %d", q, ids, pedido.ID)
		}
	}
	if ids := buscar(st, ctx, "#41"); len(ids) != 1 || ids[0] != viejo {
		t.Errorf("buscar #41 dio %v; quiere el pedido anterior %d", ids, viejo)
	}

	other := makeCompany(t, st, "empresa-busca-otra")
	inTheThreeCases(t, defaultCompanyID, other, func(t *testing.T, st *store.Store, ctx context.Context) {
		for _, q := range []string{ref, ref[12:], "#41"} {
			f := filtroDePrueba()
			f.Folio = q
			page, err := app.NewSalesService(st, clock).List(ctx, f)
			if err != nil {
				t.Fatalf("buscar %q: %v", q, err)
			}
			if len(page.Items) != 0 {
				t.Fatalf("buscar %q desde otra sesión devolvió %d pedidos de la empresa dueña", q, len(page.Items))
			}
		}
	})
}

// UN FOLIO DE PLATAFORMA CORTO SE SIGUE ENCONTRANDO (revisión de la spec 104): «4821» tiene la forma
// de un número viejo y «234567» la de un final de referencia, pero si son el folio de un pedido de
// plataforma, buscarlos tiene que devolver ese pedido y no una lista vacía.
func TestAShortPlatformRefIsStillFoundInSales(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	ctx := context.Background()
	cajero := makeUser(t, st, "cajero_folio_corto", "cajero")
	prod := makeProduct(t, st, "Café folio corto", decimal.RequireFromString("40"), true)
	abrirCajaPrincipal(t, st, cajero)
	uber := platformID(t, st, defaultCompanyID, "Uber Eats")
	svc := app.NewOrdersService(st, clock)
	for _, folio := range []string{"4821", "234567"} {
		o, err := svc.Create(ctx, app.CreateOrderCmd{
			ClientUUID: uuid.New(), ServiceType: "domicilio", DeliveryPlatformID: &uber,
			OpenedBy: cajero, PlatformOrderRef: &folio,
			Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
		})
		if err != nil {
			t.Fatal(err)
		}
		f := filtroDePrueba()
		f.Folio = folio
		page, err := app.NewSalesService(st, clock).List(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, it := range page.Items {
			found = found || it.ID == o.ID
		}
		if !found {
			t.Errorf("buscar el folio de plataforma %q no encontró su pedido (%d resultados)", folio, len(page.Items))
		}
	}
}

// fixedBytes da siempre los mismos bytes: el sufijo sale igual en cada llamada.
type fixedBytes struct{ b byte }

func (f fixedBytes) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = f.b
	}
	return len(p), nil
}

// SI EL SUFIJO CHOCA, SE GENERA OTRO SIN QUE EL OPERADOR LO NOTE (FR-003); y si chocara cinco veces
// seguidas lo dice en vez de reintentar sin fin. Sin `t.Parallel`: cambia la fuente de azar del paquete
// y ninguna otra prueba debe correr con ella cambiada.
func TestAReferenceCollisionIsRetriedWithAnotherSuffix(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	cajero := makeUser(t, st, "cajero_choque_ref", "cajero")
	prod := makeProduct(t, st, "Café choque", decimal.RequireFromString("40"), true)
	abrirCajaPrincipal(t, st, cajero)
	svc := app.NewOrdersService(st, clock)
	crear := func() (*app.OrderView, error) {
		return svc.Create(ctx, app.CreateOrderCmd{
			ClientUUID: uuid.New(), ServiceType: "mostrador", OpenedBy: cajero,
			Lines: []domain.OrderLineInput{{ProductID: prod, Qty: decimal.RequireFromString("1")}},
		})
	}
	original := domain.ReferenceRandom
	t.Cleanup(func() { domain.ReferenceRandom = original })

	domain.ReferenceRandom = fixedBytes{b: 7}
	primero, err := crear()
	if err != nil {
		t.Fatal(err)
	}
	// El mismo sufijo cinco veces seguidas: los cinco intentos chocan con el primero.
	if _, err := crear(); err == nil || !strings.Contains(err.Error(), "chocaron") {
		t.Fatalf("con cinco choques seguidos dio %v; quiere el error que lo nombra", err)
	}
	// El primer intento choca y el segundo sale con otro sufijo: el pedido se crea.
	domain.ReferenceRandom = io.MultiReader(bytes.NewReader(bytes.Repeat([]byte{7}, 6)), original)
	segundo, err := crear()
	if err != nil {
		t.Fatalf("un solo choque tumbó la venta: %v", err)
	}
	if *segundo.Reference == *primero.Reference {
		t.Fatalf("dos pedidos con la referencia %s", *primero.Reference)
	}
}
