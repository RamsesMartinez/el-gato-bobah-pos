//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

func (k *menuKit) waitRead(t *testing.T) {
	t.Helper()
	for range 100 {
		if k.count(t, `select count(*) from platform_menu_reads where connection_id = $1 and status = 'ok'`, k.conn) > 0 &&
			k.count(t, `select count(*) from platform_menu_reads where connection_id = $1 and status = 'en_curso'`, k.conn) == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("la subida no volvió a leer el menú")
}

func (k *menuKit) uploadStatus(t *testing.T, id int64) string {
	t.Helper()
	var s string
	if err := k.st.Pool.QueryRow(context.Background(), `select status from platform_menu_uploads where id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// EL CAMINO COMPLETO: lo que se revisa es lo que se publica, el menú anterior queda guardado ANTES de
// llamar, lo que el POS no maneja llega intacto y lo agregado queda emparejado y con su precio.
func TestUploadPublishesWhatWasReviewed(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "subida-completa")
	k.manage(t, "pos")
	fresh := storePriceProduct(t, k.st, k.e.company, "Nueva")
	opt := storePriceOption(t, k.st, k.e.company, "Cajeta")
	k.exec(t, `insert into product_modifier_groups (company_id, product_id, group_id) select $1, $2, group_id from modifier_options where id = $3`, k.e.company, fresh, opt)
	// Un agotado del POS sigue agotado al subir (FR-030).
	k.exec(t, `insert into platform_item_availability (company_id, connection_id, external_id, name, manual_out, manual_by, manual_at, sent_out)
		values ($1, $2, 'dulce', 'Crepa dulce', true, $3, now(), true)`, k.e.company, k.conn, k.e.user)
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95.50")})
	k.change(t, app.MenuChangeInput{Action: "remove", ExternalID: "salada"})
	k.change(t, app.MenuChangeInput{Action: "add", ProductID: fresh, Price: pesosPtr("120")})

	r, err := k.svc.Review(k.ctx, k.conn, nil)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, c := range r.Changes {
		kinds[c.Name] = c.Kind
		if c.Name == "Nueva" && (len(c.Extras) != 1 || c.Extras[0].Name != "Cajeta") {
			t.Errorf("se publicarían extras que nadie vio: %+v", c.Extras)
		}
	}
	if kinds["Crepa dulce"] != domain.MenuDiffPrice || kinds["Crepa salada"] != domain.MenuDiffRemoved || kinds["Nueva"] != domain.MenuDiffAdded {
		t.Fatalf("revisión = %+v", r.Changes)
	}
	if k.uber.puts != 0 {
		t.Fatal("revisar escribió en Uber")
	}
	k.uber.beforePut = func() {
		if n := k.count(t, `select count(*) from platform_menu_uploads where connection_id = $1 and status = 'in_progress' and previous_menu->'items'->0->>'id' = 'dulce'`, k.conn); n != 1 {
			t.Error("se llamó a Uber sin el menú anterior guardado")
		}
	}
	res, err := k.svc.Upload(k.ctx, k.conn, r.Fingerprint, nil, k.e.user)
	if err != nil || res.Status != domain.MenuUploadUploaded {
		t.Fatalf("subida = %+v, %v", res, err)
	}
	if it, _ := k.uber.published(t, k.ext, "dulce"); it.PriceCents != 9550 || it.Available {
		t.Errorf("Crepa dulce quedó %+v; quiere 95.50 y agotada", it)
	}
	if _, ok := k.uber.published(t, k.ext, "salada"); ok {
		t.Error("la crepa quitada sigue publicada")
	}
	if it, ok := k.uber.published(t, k.ext, domain.AddedItemID(fresh)); !ok || it.PriceCents != 12000 {
		t.Errorf("lo agregado quedó %+v", it)
	}
	var menu map[string]any
	if err := json.Unmarshal(k.uber.menus[k.ext], &menu); err != nil {
		t.Fatal(err)
	}
	raw := string(k.uber.menus[k.ext])
	for _, kept := range []string{`"disable_item_instructions":true`, `"start_time":"09:00"`, `"image_url":"https://x/1.jpg"`, `"tax_rate":16`} {
		if !strings.Contains(raw, kept) {
			t.Errorf("se perdió %s", kept)
		}
	}
	if n := k.count(t, `select count(*) from platform_menu_changes where connection_id = $1`, k.conn); n != 0 {
		t.Errorf("quedaron %d cambios ya subidos", n)
	}
	if n := k.count(t, `select count(*) from platform_item_links where connection_id = $1 and confirmed_at is not null and is_capture_price
		and (external_id, coalesce(product_id, modifier_option_id)) in (($2, $3), ($4, $5))`,
		k.conn, domain.AddedItemID(fresh), fresh, domain.AddedOptionID(opt), opt); n != 2 {
		t.Errorf("lo agregado quedó con %d parejas, quiere platillo y extra", n)
	}
	k.waitRead(t)
	if n := k.count(t, `select count(*) from audit_events where action = 'platform_store.menu_uploaded' and entity_id = $1 and actor_user_id = $2`, k.conn, k.e.user); n != 1 {
		t.Errorf("bitácora: %d subidas", n)
	}
	if _, err := k.svc.SaveChange(k.ctx, k.conn, app.MenuChangeInput{Action: "add", ProductID: fresh}, k.e.user); !errors.Is(err, domain.ErrMenuItemAlreadyPublished) {
		t.Errorf("agregarlo otra vez: %v", err)
	}
	// La lista no trae los menús guardados.
	ups, err := k.svc.Uploads(k.ctx, k.conn)
	if err != nil || len(ups) != 1 || ups[0].ChangeCount != int32(len(r.Changes)) {
		t.Fatalf("subidas = %+v, %v", ups, err)
	}

	// RESTAURAR: vuelve el menú guardado salvo lo agotado, guarda también el que había y no toca lo que
	// está por subir.
	k.uber.beforePut = nil
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "nuez", Price: pesosPtr("20")})
	res, err = k.upload(t, &res.ID)
	if err != nil || res.Status != domain.MenuUploadUploaded {
		t.Fatalf("restaurar = %+v, %v", res, err)
	}
	if it, _ := k.uber.published(t, k.ext, "dulce"); it.PriceCents != 9000 || it.Available {
		t.Errorf("restaurada = %+v; quiere 90 y agotada", it)
	}
	if _, ok := k.uber.published(t, k.ext, "salada"); !ok {
		t.Error("restaurar no regresó la crepa quitada")
	}
	if it, _ := k.uber.published(t, k.ext, "nuez"); it.PriceCents != 1500 {
		t.Errorf("restaurar aplicó un cambio por subir: %d", it.PriceCents)
	}
	if n := k.count(t, `select count(*) from platform_menu_changes where connection_id = $1`, k.conn); n != 1 {
		t.Errorf("restaurar dejó %d cambios por subir, quiere 1", n)
	}
	if n := k.count(t, `select count(*) from audit_events where action = 'platform_store.menu_restored' and entity_id = $1 and actor_user_id = $2`, k.conn, k.e.user); n != 1 {
		t.Errorf("bitácora: %d restauraciones", n)
	}
	// El respaldo de otra tienda no existe para ésta.
	foreign := seedMenuUpload(t, k.st, k.e, k.e.stores[1], "uploaded")
	if _, err := k.svc.Review(k.ctx, k.conn, &foreign); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("respaldo de otra tienda: %v", err)
	}
}

func TestUploadIsRefusedWithoutTouchingUber(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "subida-negada")
	k.manage(t, "pos")
	if _, err := k.upload(t, nil); !errors.Is(err, domain.ErrMenuNothingToUpload) {
		t.Errorf("sin cambios: %v", err)
	}
	price := k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95")})
	r, err := k.svc.Review(k.ctx, k.conn, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Alguien lo cambió en Uber entre revisar y confirmar.
	k.uber.menus[k.ext] = []byte(strings.Replace(publishedMenuJSON, `"price":10000`, `"price":11000`, 1))
	if _, err := k.svc.Upload(k.ctx, k.conn, r.Fingerprint, nil, k.e.user); !errors.Is(err, domain.ErrMenuReviewStale) {
		t.Errorf("menú cambiado en Uber: %v", err)
	}
	delete(k.uber.menus, k.ext)
	// Otra persona preparó algo más entre revisar y confirmar.
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "nuez", Price: pesosPtr("16")})
	if _, err := k.svc.Upload(k.ctx, k.conn, r.Fingerprint, nil, k.e.user); !errors.Is(err, domain.ErrMenuReviewStale) {
		t.Errorf("cambio de otra persona: %v", err)
	}
	// Otra subida viajando.
	up := seedMenuUpload(t, k.st, k.e, k.conn, "in_progress")
	if _, err := k.svc.Upload(k.ctx, k.conn, r.Fingerprint, nil, k.e.user); !errors.Is(err, domain.ErrMenuUploadInProgress) {
		t.Errorf("dos a la vez: %v", err)
	}
	if err := k.svc.SetManager(k.ctx, k.conn, "platform", k.e.user); !errors.Is(err, domain.ErrMenuUploadInProgress) {
		t.Errorf("regresar la tienda a media subida: %v", err)
	}
	k.exec(t, `delete from platform_menu_uploads where id = $1`, up)
	// Quitar todo dejaría la tienda sin platillos.
	if err := k.svc.DiscardChange(k.ctx, k.conn, price); err != nil {
		t.Fatal(err)
	}
	k.change(t, app.MenuChangeInput{Action: "remove", ExternalID: "dulce"})
	k.change(t, app.MenuChangeInput{Action: "remove", ExternalID: "salada"})
	if _, err := k.upload(t, nil); !errors.Is(err, domain.ErrMenuWouldBeEmpty) {
		t.Errorf("menú sin platillos: %v", err)
	}
	if k.uber.puts != 0 {
		t.Fatalf("Uber recibió %d menús", k.uber.puts)
	}
}

// Lo que ya no aplica se dice y no estorba a lo demás.
func TestReviewNamesTheChangesThatNoLongerApply(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "subida-omitidos")
	k.manage(t, "pos")
	gone := storePriceProduct(t, k.st, k.e.company, "Se inactivó")
	k.change(t, app.MenuChangeInput{Action: "add", ProductID: gone})
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "salada", Price: pesosPtr("101")})
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95")})
	k.exec(t, `update products set is_active = false where id = $1`, gone)
	without, _, err := k.uber.EditMenu([]byte(publishedMenuJSON), []byte(publishedMenuJSON), domain.MenuEdit{Remove: []string{"salada"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	k.uber.menus[k.ext] = without
	r, err := k.svc.Review(k.ctx, k.conn, nil)
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]bool{}
	for _, s := range r.Skipped {
		if s.Name == "salada" {
			t.Error("la revisión enseñó el id del platillo")
		}
		reasons[s.Reason] = true
	}
	if len(r.Changes) != 1 || len(r.Skipped) != 2 || !reasons[domain.MenuSkipProductInactive] || !reasons[domain.MenuSkipItemGone] {
		t.Fatalf("revisión = %+v", r)
	}
	if _, err := k.svc.Upload(k.ctx, k.conn, r.Fingerprint, nil, k.e.user); err != nil {
		t.Fatal(err)
	}
	if n := k.count(t, `select count(*) from platform_menu_changes where connection_id = $1`, k.conn); n != 0 {
		t.Errorf("quedaron %d por subir; lo que ya no aplica salía en cada revisión para siempre", n)
	}
}

// Rechazada: no se aplicó y los cambios siguen. Sin respuesta: no se sabe, y se resuelve LEYENDO.
func TestAnUploadWithoutAnswerIsResolvedByReading(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "subida-incierta")
	k.manage(t, "pos")
	pending := func() int {
		return k.count(t, `select count(*) from platform_menu_changes where connection_id = $1`, k.conn)
	}
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95")})
	k.uber.putErr = domain.ErrPlatformMenuRejected
	if _, err := k.upload(t, nil); !errors.Is(err, domain.ErrPlatformMenuRejected) {
		t.Fatalf("rechazo: %v", err)
	}
	if pending() != 1 {
		t.Fatal("un rechazo se llevó los cambios")
	}

	// No llegó: al comprobar queda rechazada y los cambios siguen.
	k.uber.putErr = domain.ErrPlatformDidNotConfirm
	res, err := k.upload(t, nil)
	if err != nil || res.Status != domain.MenuUploadUnconfirmed {
		t.Fatalf("sin respuesta = %+v, %v", res, err)
	}
	v, err := k.svc.Published(k.ctx, k.conn)
	if err != nil || v.OpenUpload == nil || v.OpenUpload.Status != domain.MenuUploadUnconfirmed {
		t.Fatalf("la pantalla no sabe que está sin confirmar: %+v, %v", v, err)
	}
	// Recién mandada puede seguir en camino: darla por rechazada dejaría subir otra y que ésta la pise.
	if got, err := k.svc.Check(k.ctx, k.conn, res.ID); err != nil || got.Status != domain.MenuUploadUnconfirmed {
		t.Fatalf("comprobar enseguida = %+v, %v", got, err)
	}
	if _, err := k.svc.Review(k.ctx, k.conn, nil); !errors.Is(err, domain.ErrMenuUploadInProgress) {
		t.Fatalf("con otra que puede estar en camino se dejó revisar: %v", err)
	}
	k.clock.add(6 * time.Minute)
	if res, err = k.svc.Check(k.ctx, k.conn, res.ID); err != nil || res.Status != domain.MenuUploadRejected || pending() != 1 {
		t.Fatalf("comprobar una que no llegó = %+v, %v, %d por subir", res, err, pending())
	}
	k.clock.add(-6 * time.Minute)

	// Sí llegó y se perdió la respuesta. Mientras viajaba, alguien cambió el precio otra vez: eso no se
	// subió y no se pierde.
	k.uber.applyAnyway = true
	k.uber.beforePut = func() {
		k.exec(t, `update platform_menu_changes set price = 97 where connection_id = $1`, k.conn)
	}
	if res, err = k.upload(t, nil); err != nil || res.Status != domain.MenuUploadUnconfirmed {
		t.Fatalf("sin respuesta = %+v, %v", res, err)
	}
	// Un agotado de por medio cambia el menú, no el desenlace.
	if err := k.uber.SetItemOut(k.ctx, k.ext, "salada", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if res, err = k.svc.Check(k.ctx, k.conn, res.ID); err != nil || res.Status != domain.MenuUploadUploaded || pending() != 1 {
		t.Fatalf("comprobar una que sí llegó = %+v, %v, %d por subir", res, err, pending())
	}
	if again, err := k.svc.Check(k.ctx, k.conn, res.ID); err != nil || again.Status != domain.MenuUploadUploaded {
		t.Fatalf("comprobar dos veces = %+v, %v", again, err)
	}

	// El proceso murió a media subida: a los 5 minutos deja de estorbar y la siguiente revisión la resuelve.
	k.uber.beforePut, k.uber.putErr = nil, nil
	dead := seedMenuUpload(t, k.st, k.e, k.conn, "in_progress")
	if _, err := k.svc.Review(k.ctx, k.conn, nil); !errors.Is(err, domain.ErrMenuUploadInProgress) {
		t.Fatalf("recién caída: %v", err)
	}
	k.clock.add(6 * time.Minute)
	if res, err = k.upload(t, nil); err != nil || res.Status != domain.MenuUploadUploaded {
		t.Fatalf("tras la caída = %+v, %v", res, err)
	}
	if s := k.uploadStatus(t, dead); s != domain.MenuUploadRejected {
		t.Fatalf("la subida muerta quedó %q", s)
	}
	if it, _ := k.uber.published(t, k.ext, "dulce"); it.PriceCents != 9700 {
		t.Fatalf("precio final %d", it.PriceCents)
	}
}

// Dos personas confirman a la vez: solo una llega a Uber.
func TestTwoUploadsAtOnceReachUberOnce(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "subida-doble")
	k.manage(t, "pos")
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95")})
	r, err := k.svc.Review(k.ctx, k.conn, nil)
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 4)
	for range 4 {
		ctx := k.tenant(t, k.e.company)
		go func() {
			_, err := k.svc.Upload(ctx, k.conn, r.Fingerprint, nil, k.e.user)
			errs <- err
		}()
	}
	ok := 0
	for range 4 {
		switch err := <-errs; {
		case err == nil:
			ok++
		case !errors.Is(err, domain.ErrMenuUploadInProgress) && !errors.Is(err, domain.ErrMenuReviewStale) && !errors.Is(err, domain.ErrMenuNothingToUpload):
			t.Errorf("la perdedora recibió %v", err)
		}
	}
	if ok != 1 || k.uber.puts != 1 {
		t.Fatalf("pasaron %d y Uber recibió %d menús", ok, k.uber.puts)
	}
}

// UN MENÚ VACÍO DONDE YA HUBO PLATILLOS ES UNA FALLA DE UBER: subir encima borraría el de verdad y lo que
// quedaría guardado para restaurar sería el vacío.
func TestAnEmptyAnswerIsNotTakenForAnEmptyStore(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "subida-vacio")
	k.manage(t, "pos")
	k.change(t, app.MenuChangeInput{Action: "add", ProductID: storePriceProduct(t, k.st, k.e.company, "Nueva"), Price: pesosPtr("90")})
	k.uber.menus[k.ext] = []byte(`{"menus":[],"categories":[],"items":[],"modifier_groups":[]}`)
	if _, err := k.svc.Review(k.ctx, k.conn, nil); err != nil {
		t.Fatalf("una tienda que nunca tuvo menú: %v", err)
	}
	k.exec(t, `insert into platform_menu_reads (company_id, connection_id, status, item_count, finished_at) values ($1, $2, 'ok', 3, now())`, k.e.company, k.conn)
	if _, err := k.svc.Review(k.ctx, k.conn, nil); !errors.Is(err, domain.ErrPlatformMenuUnreadable) {
		t.Fatalf("se aceptó un menú vacío en una tienda con platillos: %v", err)
	}
}

// UN AGOTADO DEL POS QUE VIAJÓ EN EL MENÚ Y YA NO TENÍA RENGLÓN se anota: sin él, nadie lo reactivaría.
func TestAnUploadedSoldOutIsNeverForgotten(t *testing.T) {
	t.Parallel()
	k := newMenuKit(t, "subida-agotado")
	k.manage(t, "pos")
	if err := k.uber.SetItemOut(k.ctx, k.ext, "salada", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	k.change(t, app.MenuChangeInput{Action: "price", ExternalID: "dulce", Price: pesosPtr("95")})
	if res, err := k.upload(t, nil); err != nil || res.Status != domain.MenuUploadUploaded {
		t.Fatalf("subida = %+v, %v", res, err)
	}
	k.clock.add(time.Second)
	k.pass(t)
	if it, _ := k.uber.published(t, k.ext, "salada"); !it.Available {
		t.Fatal("el platillo quedó agotado y sin nadie que lo reactive")
	}
}
