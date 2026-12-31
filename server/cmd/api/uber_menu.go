package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/uber"
)

// El menú de Uber desde el POS (spec 123): el adaptador del cliente y el Uber en memoria de desarrollo,
// que comparten las mismas funciones puras de edición.
var (
	_ app.MenuPublisher = uberClient{}
	_ app.MenuPublisher = simulatedUber{}
)

// uberMenuEditor son las operaciones sobre el JSON del menú, sin red.
type uberMenuEditor struct{}

func (uberMenuEditor) EditMenu(base, current []byte, edit domain.MenuEdit, now time.Time) ([]byte, []domain.MenuSkip, error) {
	return uber.EditMenu(base, current, edit, now)
}
func (uberMenuEditor) DiffMenus(before, after []byte) ([]domain.MenuDiff, error) {
	return uber.DiffMenus(before, after)
}
func (uberMenuEditor) DescribeMenu(menu []byte, now time.Time) ([]domain.PublishedItem, error) {
	return uber.Describe(menu, now)
}
func (uberMenuEditor) MenuFingerprint(menu []byte) (string, error) { return uber.Fingerprint(menu) }
func (uberMenuEditor) SameMenu(previous, sent, published []byte) (bool, error) {
	return uber.SameMenu(previous, sent, published)
}

func (u uberClient) FetchMenu(ctx context.Context, storeID string) ([]byte, error) {
	m, err := u.c.FetchMenu(ctx, storeID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrPlatformMenuUnreadable, err)
	}
	return m, nil
}

func (u uberClient) PutMenu(ctx context.Context, storeID string, menu []byte) error {
	return menuWriteError(u.c.PutMenu(ctx, storeID, menu))
}

func (u uberClient) SetItemOut(ctx context.Context, storeID, itemID string, out bool, now time.Time) error {
	return menuWriteError(u.c.SetItemOut(ctx, storeID, itemID, out, now))
}

// menuWriteError separa «no se aplicó» de «no se sabe»: lo segundo se resuelve leyendo el menú.
func menuWriteError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, uber.ErrItemUnknown):
		return fmt.Errorf("%w: %w", domain.ErrPlatformItemUnknown, err)
	case errors.Is(err, uber.ErrMenuRejected), errors.Is(err, uber.ErrAuth):
		return fmt.Errorf("%w: %w", domain.ErrPlatformMenuRejected, err)
	default:
		return fmt.Errorf("%w: %w", domain.ErrPlatformDidNotConfirm, err)
	}
}

// simulatedMenus es el menú de cada tienda simulada; se pierde al reiniciar la API.
var simulatedMenus = struct {
	sync.Mutex
	byStore map[string][]byte
}{byStore: map[string][]byte{}}

const simulatedMenu = `{"menus":[{"id":"menu","title":{"translations":{"en":"Todo el día"}},
"service_availability":[{"day_of_week":"monday","time_periods":[{"start_time":"09:00","end_time":"21:00"}]}],"category_ids":["cat-crepas","cat-bebidas"]}],
"categories":[
{"id":"cat-crepas","title":{"translations":{"en":"Crepas"}},"entities":[{"id":"crepa-dulce","type":"ITEM"},{"id":"crepa-salada","type":"ITEM"}]},
{"id":"cat-bebidas","title":{"translations":{"en":"Bebidas"}},"entities":[{"id":"malteada","type":"ITEM"},{"id":"limonada","type":"ITEM"}]}],
"items":[
{"id":"crepa-dulce","title":{"translations":{"en":"Crepa de cajeta"}},"price_info":{"price":9500},"tax_info":{},"modifier_group_ids":{"ids":["extras"]}},
{"id":"crepa-salada","title":{"translations":{"en":"Crepa de jamón y queso"}},"price_info":{"price":10500},"tax_info":{}},
{"id":"malteada","title":{"translations":{"en":"Malteada de fresa"}},"price_info":{"price":8000},"tax_info":{}},
{"id":"limonada","title":{"translations":{"en":"Limonada mineral"}},"price_info":{"price":5500},"tax_info":{}},
{"id":"extra-nuez","title":{"translations":{"en":"Nuez"}},"price_info":{"price":1500},"tax_info":{}}],
"modifier_groups":[{"id":"extras","title":{"translations":{"en":"Extras"}},"quantity_info":{"quantity":{"min_permitted":0,"max_permitted":2}},"modifier_options":[{"id":"extra-nuez","type":"ITEM"}]}]}`

func (simulatedUber) FetchMenu(_ context.Context, storeID string) ([]byte, error) {
	simulatedMenus.Lock()
	defer simulatedMenus.Unlock()
	if m, ok := simulatedMenus.byStore[storeID]; ok {
		return m, nil
	}
	return []byte(simulatedMenu), nil
}

func (simulatedUber) PutMenu(_ context.Context, storeID string, menu []byte) error {
	simulatedMenus.Lock()
	defer simulatedMenus.Unlock()
	simulatedMenus.byStore[storeID] = menu
	return nil
}

func (u simulatedUber) SetItemOut(ctx context.Context, storeID, itemID string, out bool, now time.Time) error {
	m, err := u.FetchMenu(ctx, storeID)
	if err != nil {
		return err
	}
	m, found, err := uber.SuspendInMenu(m, itemID, out, now)
	if err != nil {
		return err
	}
	if !found {
		return domain.ErrPlatformItemUnknown
	}
	return u.PutMenu(ctx, storeID, m)
}

func (u simulatedUber) LeerMenu(ctx context.Context, storeID string) ([]domain.ItemDePlataforma, error) {
	m, err := u.FetchMenu(ctx, storeID)
	if err != nil {
		return nil, err
	}
	items, err := uber.Describe(m, time.Now())
	if err != nil {
		return nil, err
	}
	out := make([]domain.ItemDePlataforma, 0, len(items))
	for _, it := range items {
		out = append(out, domain.ItemDePlataforma{ID: it.ID, Clase: it.Kind, Nombre: it.Name, Centavos: it.PriceCents, Activo: it.Available})
	}
	return out, nil
}
