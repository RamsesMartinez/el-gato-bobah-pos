//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

const storePausePermissionVersion = 147

// LA 0147 (permiso para pausar y reabrir tiendas de plataforma, spec 115) CONTRA UN RESPALDO REAL
// CON DOS EMPRESAS. Solo agrega filas: el permiso llega por herencia a admin, gerente y cajero, y a
// ningún rol propio (pausar desde el POS no existía: nadie pierde algo que ya hacía). Lo delicado es el Down: el Up no repone
// ajustes de roles propios, así que bajar con cualquier ajuste sobre el permiso borraría una decisión
// de una empresa que el Up no devuelve.
func TestMigration0147OnARealBackup(t *testing.T) {
	st := restoredStore(t)
	ctx := context.Background()
	exigeDosEmpresas(t, st)
	migrarAbajoHasta(t, st.Pool, storePausePermissionVersion-1)
	t.Cleanup(func() { migrarArriba(t, st.Pool) })

	up := func() {
		t.Helper()
		if err := goose.UpToContext(ctx, prepararGoose(t, st.Pool), ".", storePausePermissionVersion); err != nil {
			t.Fatal(err)
		}
	}
	up()

	t.Run("llega por herencia a admin, gerente y cajero, y a nadie más", func(t *testing.T) {
		var roles []int16
		rows, err := st.Pool.Query(ctx, `
			select sp.system_role_id from system_role_permissions sp join permissions p on p.id = sp.permission_id
			 where p.code = 'platforms.store_pause' order by 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var r int16
			if err := rows.Scan(&r); err != nil {
				t.Fatal(err)
			}
			roles = append(roles, r)
		}
		if !slices.Equal(roles, []int16{1, 2, 3}) {
			t.Fatalf("platforms.store_pause en los sugeridos %v; debía ser admin, gerente y cajero", roles)
		}
	})

	t.Run("un cajero de cada empresa lo tiene; un rol propio no", func(t *testing.T) {
		rows, err := st.Pool.Query(ctx, `
			select distinct on (u.company_id) u.id from users u join roles r on r.id = u.role_id and r.system_role_id = 3
			 order by u.company_id, u.id`)
		if err != nil {
			t.Fatal(err)
		}
		var users []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			users = append(users, id)
		}
		rows.Close()
		if len(users) == 0 {
			t.Skip("el respaldo no trae cajeros")
		}
		for _, u := range users {
			perms, err := db.New(st.Pool).UserEffectivePermissions(ctx, u)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(perms, "platforms.store_pause") {
				t.Fatalf("el cajero %d no puede pausar la tienda: %v", u, perms)
			}
		}
		var n int
		if err := st.Pool.QueryRow(ctx, `select count(*) from role_permission_overrides where permission_id = 44`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("la migración dio el permiso a %d roles propios: %v", n, err)
		}
	})

	t.Run("bajar sin ajustes borra el permiso, y subir lo repone", func(t *testing.T) {
		if err := goose.DownContext(ctx, prepararGoose(t, st.Pool), "."); err != nil {
			t.Fatalf("el Down se negó sin ajustes de ninguna empresa: %v", err)
		}
		var existe int
		if err := st.Pool.QueryRow(ctx, `select count(*) from permissions where id = 44`).Scan(&existe); err != nil || existe != 0 {
			t.Fatalf("el permiso 44 sigue tras el Down: %d %v", existe, err)
		}
		up()
	})

	// Un ajuste que DA el permiso a un rol propio también cuenta: el Up no lo repone, así que bajar y
	// subir le quitaría a esa empresa algo que decidió, sin aviso.
	for _, granted := range []bool{true, false} {
		t.Run("el Down se niega con un ajuste de empresa", func(t *testing.T) {
			if _, err := st.Pool.Exec(ctx, `
				insert into role_permission_overrides (company_id, role_id, permission_id, granted)
				select company_id, id, 44, $1 from roles where system_role_id = 4 limit 1`, granted); err != nil {
				t.Fatal(err)
			}
			if err := goose.DownContext(ctx, prepararGoose(t, st.Pool), "."); err == nil {
				t.Fatalf("el Down bajó y borró un ajuste granted=%v de una empresa", granted)
			}
			if _, err := st.Pool.Exec(ctx, `delete from role_permission_overrides where permission_id = 44`); err != nil {
				t.Fatal(err)
			}
		})
	}
}
