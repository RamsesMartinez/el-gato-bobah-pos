//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
)

// singleColumnFKExceptions son las FK de una sola columna entre tablas de empresa que se dejan así a
// propósito, con su porqué. Hoy ninguna: cada referencia entre dos tablas de empresa apunta a una fila
// de la MISMA empresa.
var singleColumnFKExceptions = map[string]string{}

// TODA FK ENTRE TABLAS DE EMPRESA LLEVA company_id, Y SE COMPRUEBA RECORRIENDO EL CATÁLOGO (#344).
//
// Postgres revisa la integridad referencial saltándose RLS: una FK de una sola columna
// (products.category_id → categories.id) acepta el id de una categoría de OTRA empresa, y la fila
// queda apuntando a un registro ajeno. La compuesta (category_id, company_id) → (id, company_id) sí
// lo frena, porque el company_id de la fila es el de la sesión (RLS lo exige al escribir).
//
// Truena, sobre el esquema final, con cualquier FK de una sola columna en tabla con company_id hacia
// tabla con company_id: si no tiene compuesta, porque acepta ids ajenos; si convive con su compuesta,
// porque la 0136 las quitó y una que vuelve (una migración nueva que la recrea, un `references` de una
// columna en un create table) es la puerta por donde regresa el defecto cuando alguien borre la
// compuesta «duplicada». Una compuesta cuyo company_id admite null no cuenta: MATCH SIMPLE no revisa
// una fila con una columna en null.
//
// shortcut: solo mira FK de una columna en el esquema public y no revisa que un SET NULL lleve su
// lista de columnas (lo prueba migration_0135_test para un caso); si aparece una FK multicolumna
// entre tablas de empresa que omita company_id, ampliar la consulta.
func TestEveryCompanyFKIncludesCompanyID(t *testing.T) {
	t.Parallel()
	if wrong := singleColumnCompanyFKs(t, newTestStore(t)); len(wrong) > 0 {
		t.Fatalf("%d FK de una sola columna entre tablas de empresa. Sin compuesta aceptan un id de OTRA "+
			"empresa (Postgres las revisa sin RLS): hazlas (x_id, company_id) → (id, company_id). Junto a su "+
			"compuesta sobran: bórralas. O anótalas en singleColumnFKExceptions con su porqué:\n  %s",
			len(wrong), strings.Join(wrong, "\n  "))
	}
}

// La guardia truena con una FK de una columna que convive con su compuesta: se fabrica una en una base
// propia y la tiene que nombrar.
func TestCompanyFKGuardCatchesASingleBesideItsComposite(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	if _, err := st.Pool.Exec(context.Background(),
		`alter table products add constraint products_category_id_single_fkey foreign key (category_id) references categories (id)`); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(singleColumnCompanyFKs(t, st), "\n")
	if want := "products_category_id_single_fkey (convive con su compuesta)"; !strings.Contains(got, want) {
		t.Errorf("la guardia no nombró %q; dijo:\n%s", want, got)
	}
}

// singleColumnCompanyFKs da las FK de una columna entre tablas de empresa que no están en
// singleColumnFKExceptions, diciendo si conviven con una compuesta válida.
func singleColumnCompanyFKs(t *testing.T, st *store.Store) []string {
	t.Helper()
	rows, err := st.Pool.Query(context.Background(), `
		with fk as (
		  select c.conrelid, c.confrelid, c.conname, c.conkey[1] as col, c.confkey[1] as pcol
		    from pg_constraint c
		   where c.contype = 'f' and c.connamespace = 'public'::regnamespace
		     and array_length(c.conkey, 1) = 1
		     and exists (select 1 from pg_attribute where attrelid = c.conrelid and attname = 'company_id' and not attisdropped)
		     and exists (select 1 from pg_attribute where attrelid = c.confrelid and attname = 'company_id' and not attisdropped)
		     and c.conkey[1] <> (select attnum from pg_attribute where attrelid = c.conrelid and attname = 'company_id')
		)
		select fk.conrelid::regclass::text || '.' || a.attname || ' → ' || fk.confrelid::regclass::text,
		       fk.conname,
		       exists (
		   select 1 from pg_constraint c2
		    where c2.contype = 'f' and c2.conrelid = fk.conrelid and c2.confrelid = fk.confrelid
		      -- la columna apunta al id del padre y company_id al company_id del padre, en la misma posición
		      and exists (select 1 from generate_subscripts(c2.conkey, 1) i
		                   where c2.conkey[i] = fk.col and c2.confkey[i] = fk.pcol)
		      and exists (select 1 from generate_subscripts(c2.conkey, 1) i
		                   where c2.conkey[i] = (select attnum from pg_attribute where attrelid = fk.conrelid and attname = 'company_id')
		                     and c2.confkey[i] = (select attnum from pg_attribute where attrelid = fk.confrelid and attname = 'company_id'))
		      and (select attnotnull from pg_attribute where attrelid = fk.conrelid and attname = 'company_id')) as covered
		  from fk
		  join pg_attribute a on a.attrelid = fk.conrelid and a.attnum = fk.col
		 order by 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var wrong []string
	for rows.Next() {
		var ref, name string
		var covered bool
		if err := rows.Scan(&ref, &name, &covered); err != nil {
			t.Fatal(err)
		}
		if _, ok := singleColumnFKExceptions[name]; ok {
			continue
		}
		why := "sin compuesta"
		if covered {
			why = "convive con su compuesta"
		}
		wrong = append(wrong, ref+" ("+name+" ("+why+"))")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return wrong
}
