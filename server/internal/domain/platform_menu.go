package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Quién maneja el menú de una tienda conectada (spec 123): la plataforma o el POS, nunca los dos.
const (
	MenuManagerPlatform = "platform"
	MenuManagerPOS      = "pos"
)

// Qué hace un cambio por subir.
const (
	MenuChangePrice  = "price"
	MenuChangeAdd    = "add"
	MenuChangeRemove = "remove"
)

// Los estados de una subida, como los guarda platform_menu_uploads.
const (
	MenuUploadInProgress  = "in_progress"
	MenuUploadUploaded    = "uploaded"
	MenuUploadRejected    = "rejected"
	MenuUploadUnconfirmed = "unconfirmed"
)

var (
	// ErrMenuNotManagedHere: la tienda la maneja la plataforma o está desconectada.
	ErrMenuNotManagedHere = errors.New("el menú de esta tienda no lo maneja el POS")
	// ErrMenuStillManagedHere: desconectar dejaría platillos agotados sin quién los reactive.
	ErrMenuStillManagedHere = errors.New("primero regresa el menú de la tienda a la plataforma")
	// ErrStoreHasMenuBackups: los menús guardados son lo único que permite volver atrás.
	ErrStoreHasMenuBackups = errors.New("la tienda tiene menús guardados y no se puede quitar")
	// ErrMenuReviewStale: lo publicado o los cambios por subir ya no son los revisados.
	ErrMenuReviewStale = errors.New("el menú cambió desde la revisión")
	// ErrMenuUploadInProgress: hay otra subida de esa tienda.
	ErrMenuUploadInProgress = errors.New("ya hay una subida en curso de esta tienda")
	// ErrMenuWouldBeEmpty: la subida no dejaría ningún platillo.
	ErrMenuWouldBeEmpty = errors.New("la tienda se quedaría sin platillos")
	// ErrMenuNothingToUpload: no hay nada distinto de lo publicado.
	ErrMenuNothingToUpload = errors.New("no hay cambios que subir")
	// ErrMenuItemAlreadyPublished: el producto que se agrega ya está publicado.
	ErrMenuItemAlreadyPublished = errors.New("ese producto ya está publicado")
	// ErrPlatformMenuRejected: la plataforma contestó que no acepta lo que se le mandó: no se aplicó.
	ErrPlatformMenuRejected = errors.New("la plataforma no aceptó el menú")
	// ErrPlatformMenuUnreadable: no se pudo leer el menú publicado.
	ErrPlatformMenuUnreadable = errors.New("no se pudo leer el menú publicado")
	// ErrPlatformItemUnknown: la plataforma no tiene ese artículo, o su menú nunca se subió por aquí.
	ErrPlatformItemUnknown = errors.New("la plataforma no conoce ese artículo")
)

// ValidMenuPrice acepta el precio de un cambio: dos decimales, dentro del tope, y cero solo en un
// extra (un platillo en cero es un error de captura).
func ValidMenuPrice(p decimal.Decimal, isOption bool) error {
	if !ValidMoney(p, isOption) || !p.Equal(p.Round(2)) {
		return fmt.Errorf("%w: precio inválido", ErrValidation)
	}
	return nil
}

// Cents pasa un precio en pesos a los centavos enteros que usa la plataforma.
func Cents(p decimal.Decimal) int64 { return p.Shift(2).Round(0).IntPart() }

// Pesos es el inverso de Cents.
func Pesos(cents int64) decimal.Decimal { return decimal.New(cents, -2) }

// MenuEdit es lo que se le cambia al menú publicado. Todo lo demás se conserva.
type MenuEdit struct {
	Prices map[string]int64 // id publicado → centavos
	Add    []MenuAddition
	Remove []string
	// Out son los artículos que el POS tiene agotados: subir el menú no los reactiva.
	Out []string
}

// MenuAddition es un producto del catálogo que entra, con sus opciones.
type MenuAddition struct {
	ProductID    int64
	Name         string
	Description  string
	ImageURL     string
	CategoryID   int64
	CategoryName string
	PriceCents   int64
	Groups       []MenuAdditionGroup
}

// MenuAdditionGroup es un grupo de opciones tal como lo pide ese producto.
type MenuAdditionGroup struct {
	GroupID int64
	Name    string
	Min     int
	Max     int // 0: sin tope
	Options []MenuAdditionOption
}

// MenuAdditionOption es una opción del grupo.
type MenuAdditionOption struct {
	OptionID   int64
	Name       string
	PriceCents int64
	Max        int
}

// AddedItemID, AddedOptionID, AddedGroupID y AddedCategoryID son los ids con los que el POS publica lo
// suyo. Son la llave del emparejamiento y del histórico de la plataforma: no cambian nunca.
func AddedItemID(productID int64) string      { return fmt.Sprintf("egb-p-%d", productID) }
func AddedOptionID(optionID int64) string     { return fmt.Sprintf("egb-o-%d", optionID) }
func AddedCategoryID(categoryID int64) string { return fmt.Sprintf("egb-c-%d", categoryID) }

// AddedGroupID lleva el producto porque el mínimo y el máximo se cambian por producto.
func AddedGroupID(productID, groupID int64) string {
	return fmt.Sprintf("egb-g-%d-%d", productID, groupID)
}

// PublishedItem es un artículo del menú publicado, como lo pinta la pantalla.
type PublishedItem struct {
	ID         string
	Kind       ClaseDeItem
	Name       string
	Category   string
	PriceCents int64
	Available  bool
	// OutByPOS: la suspensión que trae la puso el POS (lleva su motivo).
	OutByPOS bool
}

// Las clases de diferencia entre dos menús.
const (
	MenuDiffPrice   = "price"
	MenuDiffAdded   = "added"
	MenuDiffRemoved = "removed"
	MenuDiffOther   = "other"
)

// MenuDiff es una diferencia entre el menú publicado y el que se va a enviar.
type MenuDiff struct {
	Kind        string
	ID          string
	Name        string
	BeforeCents *int64
	AfterCents  *int64
	// Extras son las opciones nuevas que entran con un platillo: su precio también se publica.
	Extras []MenuDiffExtra
}

// MenuDiffExtra es una opción que entra con un platillo.
type MenuDiffExtra struct {
	Name  string
	Cents int64
}

// Los motivos por los que un cambio por subir ya no aplica.
const (
	MenuSkipProductInactive  = "product_inactive"
	MenuSkipItemGone         = "item_gone"
	MenuSkipAlreadyPublished = "already_published"
)

// MenuSkip es un cambio que ya no aplica al menú publicado, y por qué.
type MenuSkip struct {
	ID     string // id publicado, o el que le tocaría al producto que entraba
	Reason string
}

// AvailabilityState es lo que se sabe de un artículo en una tienda.
type AvailabilityState struct {
	Managed   bool // la tienda está activa y a cargo del POS
	Auto      bool // el inventario dice que no hay
	ManualOut bool
	// SentOut: el POS lo agotó, o lo intentó y no se sabe si llegó. Se marca ANTES de llamar: si el
	// proceso muere a media llamada, queda dicho que hay algo que reactivar.
	SentOut bool
	// Unconfirmed: la última llamada no se confirmó y hay que repetirla.
	Unconfirmed bool
	AlreadyOut  bool
}

// WantOut dice si el artículo debe estar agotado por el POS. Lo que ya estaba agotado en la
// plataforma y no fue el POS no se toca.
func (s AvailabilityState) WantOut() bool {
	return s.Managed && !s.AlreadyOut && (s.Auto || s.ManualOut)
}

// NeedsSend dice si hay algo que mandarle a la plataforma.
func (s AvailabilityState) NeedsSend() bool {
	return s.WantOut() != s.SentOut || (s.SentOut && s.Unconfirmed)
}

// Forgettable: ya no hay causa ni nada que reactivar.
func (s AvailabilityState) Forgettable() bool {
	return !s.SentOut && !s.ManualOut && (!s.Managed || !s.Auto)
}

// availabilityAlertAfter es a cuántos intentos fallidos se avisa a soporte (unos 15 minutos).
const availabilityAlertAfter = 6

// AvailabilityRetry es cuándo se vuelve a intentar un agotado que no llegó y si ya toca avisar a
// soporte. Nunca se deja de intentar: un platillo que no se pudo reactivar es venta perdida. Un
// artículo que la plataforma no conoce se intenta cada hora: casi siempre es una tienda cuyo menú
// todavía no se ha subido desde aquí.
func AvailabilityRetry(attempts int, unknownItem bool) (wait time.Duration, alert bool) {
	if unknownItem {
		return time.Hour, attempts >= availabilityAlertAfter
	}
	wait = 30 * time.Second << min(max(attempts-1, 0), 5) // 30 s, 1, 2, 4, 8 y 16 min
	return wait, attempts >= availabilityAlertAfter
}

// FoldName compara nombres sin acentos, mayúsculas ni espacios de más.
func FoldName(s string) string { return normalizarNombre(strings.TrimSpace(s)) }

// OutByStock dice si un producto o extra del POS no se puede preparar: lo consume algo que una persona
// reportó como «Se acabó» (reported), o es un producto que no se vende sin existencia (strict) y ya no
// alcanza. Un aviso que abrió solo el sistema no llega hasta aquí: depende de existencias que pueden
// estar mal cargadas.
func OutByStock(g StockGraph, levels StockLevels, reported map[StockKey]bool, strict map[int64]bool, t PriceTarget) bool {
	line := SaleLine{ProductID: t.ID, Qty: decimal.NewFromInt(1)}
	product := t.ID
	if t.Kind == LocalOpcion {
		line = SaleLine{Qty: line.Qty, Options: []SaleOption{{OptionID: t.ID, Qty: line.Qty}}}
		product = 0
		if o := g.Options[t.ID]; o.LinkedProductID != nil {
			product = *o.LinkedProductID
		}
	}
	deltas, _ := g.ExpandSale(line)
	for _, d := range deltas {
		if reported[keyOf(d)] {
			return true
		}
	}
	return strict[product] && SoldOut(g, levels, product)
}

// AvailabilityFailedAlert arma el correo para nosotros cuando un agotado o reactivado no llega. Quien
// opera no ve nada: no hay nada que pueda hacer desde la tableta.
func AvailabilityFailedAlert(at time.Time, environment, platform string, connectionID, companyID int64, attempts int, unknownItem bool) ServerAlert {
	why := "la plataforma no lo confirma"
	if unknownItem {
		why = "la plataforma no conoce el artículo (¿su menú nunca se ha subido desde el POS?)"
	}
	return ServerAlert{
		At: at, Environment: environment, Method: "WORKER", Route: "platform_availability", CompanyID: companyID,
		Kind:  "platform_item_availability",
		Title: "Platillo agotado o reactivado que no llegó a la plataforma",
		Message: SanitizeAlertText(fmt.Sprintf("Plataforma: %s. Tienda %d: %s después de %d intentos. Se sigue intentando.",
			platform, connectionID, why, attempts)),
	}
}
