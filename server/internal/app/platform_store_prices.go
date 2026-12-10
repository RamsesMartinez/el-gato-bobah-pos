package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// effectivePrice es el precio de plataforma con el que se cobra un producto o una opción en la
// captura manual. SyncedAt con valor = lo puso una tienda conectada (y no se captura a mano).
type effectivePrice struct {
	Price    decimal.Decimal
	SyncedAt *time.Time
}

// effectivePlatformPrices es LA regla de precio de la captura manual de un pedido de plataforma
// (spec 107): el precio de la tienda activa de esa plataforma en la sucursal de precios (la dada de
// alta primero si varias tienen el producto); si no, el capturado a mano para la plataforma. Lo
// ausente usa el margen, y eso lo resuelve quien llama con domain.PlatformPrice.
//
// La usan el menú del POS (lo que la pantalla muestra) y la lista de precios del pedido (lo que el
// servidor cobra). Una sola función para los dos: si cada uno armara la suya, la pantalla y el cobro
// se separarían en silencio.
func effectivePlatformPrices(ctx context.Context, q *db.Queries, platformID int16) (products, options map[int64]effectivePrice, err error) {
	products = map[int64]effectivePrice{}
	options = map[int64]effectivePrice{}

	manualP, err := q.ListManualProductPlatformPrices(ctx, platformID)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range manualP {
		products[m.ProductID] = effectivePrice{Price: m.Price}
	}
	storeP, err := q.ListBranchStoreProductPrices(ctx, platformID)
	if err != nil {
		return nil, nil, err
	}
	for _, s := range storeP {
		at := s.SyncedAt
		products[s.ProductID] = effectivePrice{Price: s.Price, SyncedAt: &at}
	}

	manualO, err := q.ListManualOptionPlatformPrices(ctx, platformID)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range manualO {
		options[m.OptionID] = effectivePrice{Price: m.PriceDelta}
	}
	storeO, err := q.ListBranchStoreOptionPrices(ctx, platformID)
	if err != nil {
		return nil, nil, err
	}
	for _, s := range storeO {
		at := s.SyncedAt
		options[s.ModifierOptionID] = effectivePrice{Price: s.PriceDelta, SyncedAt: &at}
	}
	return products, options, nil
}

// StorePriceView es lo que una tienda tiene copiado de su menú, con el precio de mostrador al lado.
type StorePriceView struct {
	Products []StoreProductPrice `json:"products"`
	Options  []StoreOptionPrice  `json:"options"`
}

// StoreProductPrice es el precio copiado de un producto en una tienda.
type StoreProductPrice struct {
	ProductID int64           `json:"productId"`
	Name      string          `json:"name"`
	BasePrice decimal.Decimal `json:"basePrice"`
	Price     decimal.Decimal `json:"price"`
	SyncedAt  time.Time       `json:"syncedAt"`
}

// StoreOptionPrice es el sobreprecio copiado de una opción en una tienda.
type StoreOptionPrice struct {
	OptionID   int64           `json:"optionId"`
	Name       string          `json:"name"`
	BasePrice  decimal.Decimal `json:"basePrice"`
	PriceDelta decimal.Decimal `json:"priceDelta"`
	SyncedAt   time.Time       `json:"syncedAt"`
}

// StorePrices devuelve los precios copiados de una tienda. La tienda se resuelve bajo RLS: una de
// otra empresa responde ErrNotFound, igual que una que no existe.
func (s *MenusDePlataformaService) StorePrices(ctx context.Context, connectionID int64) (*StorePriceView, error) {
	q := s.store.QC(ctx)
	if _, err := q.GetPlatformConnection(ctx, connectionID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	v := &StorePriceView{Products: []StoreProductPrice{}, Options: []StoreOptionPrice{}}
	prods, err := q.ListStoreProductPricesWithNames(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	for _, p := range prods {
		v.Products = append(v.Products, StoreProductPrice{ProductID: p.ProductID, Name: p.Name, BasePrice: p.BasePrice, Price: p.Price, SyncedAt: p.SyncedAt})
	}
	opts, err := q.ListStoreOptionPricesWithNames(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	for _, o := range opts {
		v.Options = append(v.Options, StoreOptionPrice{OptionID: o.ModifierOptionID, Name: o.Name, BasePrice: o.BasePrice, PriceDelta: o.PriceDelta, SyncedAt: o.SyncedAt})
	}
	return v, nil
}

// storeEffectiveProducts es el precio de cada producto para comparar UNA tienda contra la
// plataforma: lo copiado de esa tienda, si no lo capturado a mano. Lo ausente usa el margen.
func storeEffectiveProducts(ctx context.Context, q *db.Queries, platformID int16, connectionID int64) (map[int64]decimal.Decimal, error) {
	out := map[int64]decimal.Decimal{}
	manual, err := q.ListManualProductPlatformPrices(ctx, platformID)
	if err != nil {
		return nil, err
	}
	for _, m := range manual {
		out[m.ProductID] = m.Price
	}
	own, err := q.ListStoreProductPrices(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	for _, o := range own {
		out[o.ProductID] = o.Price
	}
	return out, nil
}

// storeEffectiveOptions es storeEffectiveProducts para las opciones (sobreprecio).
func storeEffectiveOptions(ctx context.Context, q *db.Queries, platformID int16, connectionID int64) (map[int64]decimal.Decimal, error) {
	out := map[int64]decimal.Decimal{}
	manual, err := q.ListManualOptionPlatformPrices(ctx, platformID)
	if err != nil {
		return nil, err
	}
	for _, m := range manual {
		out[m.OptionID] = m.PriceDelta
	}
	own, err := q.ListStoreOptionPrices(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	for _, o := range own {
		out[o.ModifierOptionID] = o.PriceDelta
	}
	return out, nil
}
