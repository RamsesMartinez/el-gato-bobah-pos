package app

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

type OrdersService struct {
	store *store.Store
	now   func() time.Time
}

func NewOrdersService(s *store.Store, now func() time.Time) *OrdersService {
	if now == nil {
		now = time.Now
	}
	return &OrdersService{store: s, now: now}
}

// location resuelve la zona del local, que es lo que convierte un instante en un día de calendario.
//
// Cae al default del PRODUCTO y no a UTC si no se puede leer, igual que `SalesService.Location`:
// esta función está en el camino de una venta, y caer a UTC correría la fecha seis horas en
// silencio. Un día corrido se ve plausible, y por eso es el peor modo de fallo posible — peor que
// no cobrar, que al menos se nota.
func (s *OrdersService) location(ctx context.Context) *time.Location {
	tz, err := s.store.QC(ctx).GetBusinessTimezone(ctx)
	if err != nil {
		tz = domain.DefaultTimezone
	}
	return domain.LoadBusinessLocation(tz)
}

// today es el día de negocio de ahora, en la zona del local.
func (s *OrdersService) today(ctx context.Context) pgtype.Date {
	return pgtype.Date{Time: domain.BusinessDate(s.now(), s.location(ctx)), Valid: true}
}

type PaymentInput struct {
	MethodID  int16
	Amount    decimal.Decimal
	Tip       decimal.Decimal
	Reference *string
}

type CreateOrderCmd struct {
	ClientUUID         uuid.UUID
	ServiceType        string
	DeliveryPlatformID *int16
	CustomerName       *string
	Notes              *string
	// PlatformOrderRef: el identificador con el que la plataforma nombra al pedido. Se pide al
	// CAPTURAR y no al cobrar porque es el único momento en que el operador lo tiene enfrente en la
	// tablet de la plataforma; al cobrar, esa pantalla ya se movió. Nil = se mandó sin él, que es
	// una salida explícita y no un descuido: el pedido queda listado como pendiente.
	PlatformOrderRef *string
	OpenedBy         int64
	DeliveryFee      decimal.Decimal // capturado en el cobro; solo aplica a domicilio
	// DiscountAmount y DiscountPercent: el descuento tal como lo capturó el operador, y son
	// EXCLUYENTES. Los dos juntos se rechazan en el dominio: no hay precedencia que inventar, hay
	// una ambigüedad sobre dinero. El porcentaje se resuelve contra el subtotal que calcula el
	// servidor, nunca contra uno que mande el cliente.
	DiscountAmount  *decimal.Decimal
	DiscountPercent *decimal.Decimal
	// PlatformPortalTotal y DiscountAbsorbedBy: lo que dijo el portal y quién paga la promoción, desde la
	// cuenta en captura (spec 100). Solo en pedidos de plataforma; el absorbente, solo con descuento.
	PlatformPortalTotal *decimal.Decimal
	DiscountAbsorbedBy  *string
	Lines               []domain.OrderLineInput
	// Payments: 0..N líneas de pago (pago dividido). Vacío = enviar a cocina sin cobrar.
	// La orden queda "pagada" cuando la suma de amounts cubre el total (ver load()).
	Payments []PaymentInput
	// CompanyID identifica al negocio; solo se usa para barajar los nombres de folio, de modo que
	// dos locales de la misma cadena no canten "Tigre" a la misma hora.
	CompanyID int64
	// FolioName es el nombre que la pantalla ya le puso a la cuenta. Viene del cliente para que el
	// operador vea el mismo nombre desde que agrega el primer producto hasta que imprime el
	// ticket; el servidor lo sanea y resuelve los choques, así que proponerlo no es decidirlo.
	// Vacío = que lo reparta el servidor (clientes de API, tests).
	FolioName string
	// BoundFolioName es el nombre que una cuenta en captura amarró al nacer (spec 030, D-2). A
	// diferencia de FolioName, no es una propuesta: se respeta aunque ya esté fuera de la bolsa —lo
	// sacó esa misma cuenta— y solo cambia de número si el turno ya lo cantó («Persa 2»), nunca de
	// animal: el cliente ya lo oyó.
	BoundFolioName string
	// DiscountSetBy y PlatformRefSetBy: quién puso el descuento y quién tecleó el folio de plataforma
	// EN LA CUENTA EN CAPTURA, cuando el pedido nace de una. Nil = quien abre el pedido, que es lo que
	// pasa cuando se crea directo.
	DiscountSetBy    *int64
	PlatformRefSetBy *int64
}

type OrderView struct {
	// Agregados: los ids de los renglones que ACABAN de entrar, para que la estación imprima la
	// comanda del agregado sin volver a preguntar cuáles eran. Vacío en cualquier otra respuesta.
	//
	// Viaja en la respuesta y no se deduce comparando contra lo que la pantalla tenía: dos
	// estaciones pueden estar agregando al mismo pedido, y la diferencia contra el estado local
	// incluiría lo que agregó la otra — cocina prepararía dos veces lo que el compañero ya mandó.
	Agregados []int64 `json:"agregados,omitempty"`
	ID        int64   `json:"id"`
	Number    int     `json:"number"`
	// Reference es la referencia del pedido (spec 104); nula en los anteriores, que se nombran por
	// su número.
	Reference *string `json:"reference"`
	// FolioName es el nombre con el que se canta el pedido ("Tigre"). Vacío en los pedidos
	// anteriores a que existieran: a esos no se les inventa uno, porque el ticket que se imprimió
	// en su día llevaba solo el número.
	FolioName   string `json:"folioName"`
	Status      string `json:"status"`
	ServiceType string `json:"serviceType"`
	// DeliveryPlatformID: con qué lista se armó. Viaja para que el pedido recién creado se baste
	// solo a la hora de cobrarlo — la pantalla que cobra ofrece solo los métodos con los que ese
	// pedido se puede saldar, y preguntárselo a la pantalla que lo creó sería pedirle que se
	// acuerde. Entre dos pantallas, "acordarse" es como ya divergieron otras tres cifras.
	DeliveryPlatformID *int16 `json:"deliveryPlatformId"`
	// PlatformOrderRef viaja en la respuesta para que la pantalla confirme lo que quedó guardado y
	// no lo que ella cree haber mandado: el servidor recorta los extremos, así que lo que se ve en
	// el campo y lo que hay en la base pueden diferir en un espacio.
	PlatformOrderRef *string         `json:"platformOrderRef"`
	CustomerName     *string         `json:"customerName"`
	Notes            *string         `json:"notes"`
	Subtotal         decimal.Decimal `json:"subtotal"`
	// Discount viaja SIEMPRE, también en cero. Un campo que a veces falta obliga a cada pantalla a
	// adivinar, y este repo ya pagó esa lección con los arreglos que llegaban como `null`.
	Discount decimal.Decimal `json:"discount"`
	// DiscountAbsorbedBy: quién pagó el descuento de un pedido de plataforma, «store» o «platform»
	// (spec 100). Null en un descuento de mostrador, en uno de plataforma que no lo registró y sin
	// descuento: la pantalla dice «Descuento» y no inventa quién lo pagó.
	DiscountAbsorbedBy *string `json:"discountAbsorbedBy"`
	// PlatformPortalTotal: lo que dijo el portal de la plataforma al capturar; null si nadie lo tecleó.
	PlatformPortalTotal *decimal.Decimal `json:"platformPortalTotal"`
	DeliveryFee         decimal.Decimal  `json:"deliveryFee"`
	Total               decimal.Decimal  `json:"total"`
	Currency            domain.Currency  `json:"currency"`
	Paid                bool             `json:"paid"`
	// Outstanding es lo que falta por cobrar. Viaja porque la hoja de cobro lo necesita entre pago
	// y pago de una cuenta dividida: sin él tendría que restar por su cuenta, y dos
	// implementaciones de la misma cifra ya dejaron a la barra del POS diciendo $2,141 mientras su
	// propia lista decía $1,928.
	Outstanding decimal.Decimal `json:"outstanding"`
	// WrittenOff: lo dado por perdido («cancelar lo que falta», 2026-10-09). Ya no está en Outstanding.
	WrittenOff decimal.Decimal `json:"writtenOff"`
	// Refund: lo ya devuelto de este pedido. Es el otro extremo del tope de una devolución —se
	// devuelve lo cobrado MENOS esto—, y sin el dato la pantalla ofrecería devolver dos veces lo
	// mismo y el servidor la rebotaría con el cliente enfrente.
	Refund   decimal.Decimal `json:"refund"`
	OpenedAt time.Time       `json:"openedAt"`
	Lines    []OrderLineView `json:"lines"`
	// Payments son los pagos del pedido, vivos y devueltos, en el orden de su número. Siempre
	// arreglo: la hoja de cobro los pinta como fichas y un `null` la tumba sin error en el servidor.
	Payments []PaymentView `json:"payments"`
	// MergedIntoOrderID es el pedido con el que se juntó éste al pasarle todos sus productos.
	MergedIntoOrderID *int64 `json:"mergedIntoOrderId"`
	// CanSplit dice si este pedido se puede dividir por productos, por partes o pasar productos: no
	// es de plataforma y su turno sigue abierto. La hoja no ofrece «Dividir» si no, en vez de
	// dejar que el operador lo descubra en el rechazo.
	CanSplit bool `json:"canSplit"`
	// PlatformName y PlatformDisplayID: la plataforma que cobró un pedido que entró por su API y el
	// número que el cliente ve en su app («CBDAF»), para el ticket y la comanda. Vacíos en uno de
	// mostrador o de plataforma capturado a mano.
	PlatformName      string `json:"platformName"`
	PlatformDisplayID string `json:"platformDisplayId"`
	// ScheduledFrom y ScheduledTo: cuándo espera el cliente un pedido programado; se omiten en uno normal.
	ScheduledFrom *time.Time `json:"scheduledFrom,omitempty"`
	ScheduledTo   *time.Time `json:"scheduledTo,omitempty"`
	// PlatformTracking es lo último que se supo de la entrega de la plataforma (spec 109). Falta —no
	// viaja como `null` con campos— en un pedido que no vino por la API o del que no se sabe nada.
	PlatformTracking *BoardTracking `json:"platformTracking,omitempty"`
}

// PaymentView es un pago del pedido como lo pinta la hoja de cobro.
type PaymentView struct {
	ID int64 `json:"id"`
	// Number es el que lleva su ticket impreso, y no cambia: un pago devuelto conserva el suyo.
	Number     int        `json:"number"`
	Voided     bool       `json:"voided"`
	VoidedAt   *time.Time `json:"voidedAt,omitempty"`
	VoidReason string     `json:"voidReason,omitempty"`
	// Bounced: el pago rebotó (spec 102). Sigue en su turno, pero ya no es dinero del pedido.
	Bounced      bool       `json:"bounced"`
	BouncedAt    *time.Time `json:"bouncedAt,omitempty"`
	BounceReason string     `json:"bounceReason,omitempty"`
	MethodID     int16      `json:"methodId"`
	MethodName   string     `json:"methodName"`
	// MethodKind dice si es tarjeta: solo esos tienen terminal. Vacío en un pago devuelto.
	MethodKind string          `json:"methodKind"`
	Amount     decimal.Decimal `json:"amount"`
	Tip        decimal.Decimal `json:"tip"`
	Reference  string          `json:"reference"`
	PaidAt     time.Time       `json:"paidAt"`
	ReceivedBy string          `json:"receivedBy"`
	Split      *SplitPartView  `json:"split"`
	// TerminalID y TerminalName: en qué terminal se cobró con tarjeta; null en efectivo, en un pago
	// devuelto y en uno de tarjeta anterior a las terminales.
	TerminalID   *int64  `json:"terminalId"`
	TerminalName *string `json:"terminalName"`
	// Lines es lo que cubrió: vacío en un pago por monto o por partes, nunca null.
	Lines []PaymentLineView `json:"lines"`
}

// SplitPartView es la parte de una cuenta repartida entre personas.
type SplitPartView struct {
	Part int `json:"part"`
	Of   int `json:"of"`
}

// PaymentLineView es lo que un pago cubrió de un renglón.
type PaymentLineView struct {
	LineID int64           `json:"lineId"`
	Qty    decimal.Decimal `json:"qty"`
	Amount decimal.Decimal `json:"amount"`
}

type OrderLineView struct {
	ID          int64           `json:"id"`
	ProductName string          `json:"productName"`
	Quantity    decimal.Decimal `json:"quantity"`
	// Delivered: cuánto de este renglón ya se le dio al cliente. Es cantidad y no un booleano
	// porque la comida sale por tandas: de cinco alitas salen tres y dos siguen en la freidora.
	Delivered decimal.Decimal `json:"delivered"`
	Cancelled bool            `json:"cancelled"`
	UnitPrice decimal.Decimal `json:"unitPrice"`
	LineTotal decimal.Decimal `json:"lineTotal"`
	Notes     string          `json:"notes,omitempty"`
	Modifiers []OrderModView  `json:"modifiers,omitempty"`
	// Allergy: lo que el cliente marcó como alergia en la plataforma (spec 114); la comanda la
	// imprime aparte de la nota para que no se lea como una opción más.
	Allergy string `json:"allergy,omitempty"`
}

type OrderModView struct {
	// Group: el grupo de la opción. Distingue «Mozzarella» del grupo incluido de la del grupo de
	// extras cuando un renglón trae las dos (spec 100, FR-021).
	Group      string          `json:"group"`
	Name       string          `json:"name"`
	Quantity   int             `json:"quantity"`
	PriceDelta decimal.Decimal `json:"priceDelta"`
}

func (s *OrdersService) Create(ctx context.Context, cmd CreateOrderCmd) (*OrderView, error) {
	if cmd.ClientUUID == uuid.Nil() {
		return nil, domain.ErrValidation
	}
	if !validServiceType(cmd.ServiceType) {
		return nil, domain.ErrValidation
	}
	if err := domain.ValidPlatformServiceType(cmd.ServiceType, cmd.DeliveryPlatformID); err != nil {
		return nil, err
	}
	// Crear un pedido YA COBRADO se rechaza: era el camino corto que se saltaba la cocina por
	// completo, y por ser el corto era el que se usaba. Confirmar y cobrar son dos momentos, y el
	// segundo entra por Charge.
	//
	// La barrera vive AQUÍ y no en la pantalla. Esconder el botón deja el endpoint abierto a
	// cualquiera con una petición a mano, y el front es espejo del backend, nunca la barrera.
	// El folio se valida ANTES de tocar la base: es puro y barato, y rechazarlo aquí evita gastar
	// consultas en un pedido que no va a entrar.
	if _, err := folioDelPedido(cmd); err != nil {
		return nil, err
	}
	if len(cmd.Payments) > 0 {
		return nil, domain.ErrCobroFueraDeLugar
	}
	// idempotencia: si ya existe una orden con ese client_uuid, devolverla
	if id, err := s.store.QC(ctx).GetOrderIDByClientUUID(ctx, cmd.ClientUUID); err == nil {
		return s.load(ctx, id)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	// Sin caja abierta el pedido se toma igual y nace sin turno (spec 108: «tomar pedidos sí, cobrar
	// no»); el turno se decide dentro de la transacción (saleSessionInTx).
	plan, err := s.prepareCreate(ctx, cmd)
	if err != nil {
		return nil, err
	}
	var orderID int64
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		orderID, err = s.createInTx(ctx, q, plan)
		return err
	})
	if err != nil {
		return nil, s.traduceFolioRepetido(ctx, err, plan.folio, cmd.DeliveryPlatformID)
	}
	return s.load(ctx, orderID)
}

// createPlan es lo que Create lee ANTES de su transacción: precios, totales, composición y fecha.
// Separado de la escritura para que el envío de una cuenta en captura (DraftsService.Send) escriba el
// pedido en la MISMA transacción que marca la cuenta enviada (research R-4).
type createPlan struct {
	cmd     CreateOrderCmd
	folio   *string
	built   domain.BuiltOrder
	graph   domain.StockGraph
	bizDate pgtype.Date
	// stockLines: los renglones de mostrador de productos con «vender sin existencia» apagado
	// (spec 092), que se revisan contra la existencia dentro de la transacción.
	stockLines []domain.StockCheckLine
}

// prepareCreate valúa el pedido con la lista de precios de su canal. No escribe nada.
func (s *OrdersService) prepareCreate(ctx context.Context, cmd CreateOrderCmd) (*createPlan, error) {
	folio, err := folioDelPedido(cmd)
	if err != nil {
		return nil, err
	}
	// La lista de precios de la venta, ANTES que los métodos de pago: si la plataforma no es de
	// esta empresa hay que decir eso y no "el método no corresponde a la plataforma", que compara
	// contra una plataforma que no existe y manda al operador a revisar lo que no es.
	//
	// Sin plataforma es la de mostrador (margen 0, sin excepciones): el caso de todos los días, que
	// no toca la base ni una vez más.
	lista, err := s.listaDePrecios(ctx, cmd.DeliveryPlatformID)
	if err != nil {
		return nil, err
	}

	// Cada método de pago se resuelve BAJO RLS. La llave foránea no alcanza: los chequeos de
	// integridad referencial de Postgres saltan RLS por diseño, así que el id de otra empresa
	// entraría sin protestar. El daño sería silencioso — el corte hace join con payment_methods
	// bajo RLS, así que ese pago no saldría en ningún renglón, desaparecería del reporte de ventas,
	// y el cajero encontraría un faltante por el monto exacto sin nada que lo explique.
	// cargar catálogo priceado (autoritativo)
	prodIDs, optIDs := collectIDs(cmd.Lines)
	prodRows, err := s.store.QC(ctx).GetPricedProducts(ctx, prodIDs)
	if err != nil {
		return nil, err
	}
	optRows, err := s.store.QC(ctx).GetPricedOptions(ctx, optIDs)
	if err != nil {
		return nil, err
	}

	groups, err := modifierGroupsOf(ctx, s.store.QC(ctx), prodIDs)
	if err != nil {
		return nil, err
	}

	// Si algo del pedido necesita prepararse. Lo dice el CATÁLOGO, no la pantalla: preguntárselo al
	products := map[int64]domain.PricedProduct{}
	for _, p := range prodRows {
		products[p.ID] = domain.PricedProduct{
			ID: p.ID, Name: p.Name, Cost: p.CurrentCost, Active: sellable(p, cmd.DeliveryPlatformID), ModifierGroups: groups[p.ID],
			// El costo NO lleva margen: el margen es de precio de VENTA. Vender por Uber consume
			// exactamente el mismo inventario, y el margen extra es lo que se va en comisión.
			Price: domain.PlatformPrice(p.Price, lista.margen, lista.producto[p.ID]),
		}
	}
	options := map[int64]domain.PricedOption{}
	for _, o := range optRows {
		options[o.ID] = domain.PricedOption{
			ID: o.ID, GroupID: o.GroupID, Name: o.Name, Cost: o.CurrentCost, GroupTitle: o.GroupTitle,
			MaxPerLine: int(o.MaxPerLine),
			PriceDelta: domain.PlatformPrice(o.PriceDelta, lista.margen, lista.opcion[o.ID]),
		}
	}

	built, err := domain.BuildOrder(cmd.Lines, products, options)
	if err != nil {
		return nil, err
	}
	// El descuento va ANTES del envío: se descuenta la comida, no el reparto. Al revés, una
	// promoción del menú le recortaría al repartidor lo que se le paga por llevarla.
	descuento, err := domain.ResolverDescuento(built.Subtotal, cmd.DiscountAmount, cmd.DiscountPercent)
	if err != nil {
		return nil, err
	}
	built, err = domain.AplicarDescuento(built, descuento)
	if err != nil {
		return nil, err
	}

	// El costo de envío solo aplica a domicilio Y sin plataforma: el reparto de Uber/DiDi/Rappi lo
	// cobra la plataforma, así que sumarle el envío del negocio le carga $20 de más a cada pedido.
	cobraEnvio := cmd.ServiceType == "domicilio" && cmd.DeliveryPlatformID == nil
	built, err = domain.ApplyDeliveryFee(built, cmd.DeliveryFee, cobraEnvio)
	if err != nil {
		return nil, err
	}

	// composición para el descuento de almacén (lectura antes de la tx)
	stockGraph, err := loadStockGraph(ctx, s.store.QC(ctx))
	if err != nil {
		return nil, err
	}

	// La fecha de la venta la da el RELOJ, en la zona del local, y es la que lleva la referencia.
	//
	// Antes esta fecha se HEREDABA del turno, y eso resolvía la numeración del turno nocturno a
	// costa de un defecto sin techo: un turno que nadie cerraba seguía estampando su fecha días
	// después. Se midió el 2026-09-04: 158 pedidos y $6,664 archivados como 31 de agosto, con la
	// pantalla de Ventas del día saliendo vacía mientras el negocio vendía.
	bizDate := pgtype.Date{Time: domain.BusinessDate(s.now(), s.location(ctx)), Valid: true}

	return &createPlan{cmd: cmd, folio: folio, built: built, graph: stockGraph, bizDate: bizDate,
		stockLines: stockLinesOf(built, prodRows, cmd.DeliveryPlatformID)}, nil
}

// createInTx escribe el pedido dentro de la transacción de quien llama: folio del turno, nombre,
// renglones, inventario por renglón y todo marcado como enviado a cocina.
func (s *OrdersService) createInTx(ctx context.Context, q *db.Queries, p *createPlan) (int64, error) {
	cmd, built, folio := p.cmd, p.built, p.folio
	sessionID, err := saleSessionInTx(ctx, q)
	if err != nil {
		return 0, err
	}
	folioNombre, err := resolverFolio(ctx, q, cmd, sessionID, p.bizDate)
	if err != nil {
		return 0, err
	}
	sinCaja, err := takenWithoutRegister(ctx, q, sessionID)
	if err != nil {
		return 0, err
	}
	ord, err := insertOrderWithReference(ctx, q, db.CreateOrderParams{
		WithoutRegister:     sinCaja,
		ClientUuid:          cmd.ClientUUID,
		BusinessDate:        p.bizDate,
		DailyNumber:         0,
		ServiceType:         db.ServiceType(cmd.ServiceType),
		DeliveryPlatformID:  cmd.DeliveryPlatformID,
		CustomerName:        cmd.CustomerName,
		Notes:               cmd.Notes,
		RegisterSessionID:   sessionID,
		OpenedBy:            cmd.OpenedBy,
		Subtotal:            built.Subtotal,
		Total:               built.Total,
		DeliveryFee:         built.DeliveryFee,
		FolioName:           strPtr(folioNombre),
		Status:              db.OrderStatusAbierta,
		PlatformOrderRef:    folio,
		PlatformRefSetBy:    rastroDe(folio, authorOr(cmd.PlatformRefSetBy, cmd.OpenedBy)),
		PlatformRefSetAt:    rastroCuando(folio, s.now()),
		DiscountTotal:       built.Discount,
		PlatformPortalTotal: platformOnly(cmd.DeliveryPlatformID, cmd.PlatformPortalTotal),
		DiscountAbsorbedBy:  platformOnly(cmd.DeliveryPlatformID, domain.DiscountAbsorber(cmd.DiscountAbsorbedBy, built.Discount)),
		// El autor del descuento lo estampa la consulta solo si hubo monto (el check de la
		// tabla exige esa correspondencia); aquí se manda siempre quien capturó el pedido.
		DiscountSetBy: authorOr(cmd.DiscountSetBy, cmd.OpenedBy),
	})
	if err != nil {
		return 0, err
	}
	// Antes del primer descuento (spec 092): así ninguna venta toma un candado de existencia por el
	// trigger sin haber tomado antes los de este chequeo.
	if err := checkSalesStock(ctx, q, ord.BranchID, p.graph, p.stockLines); err != nil {
		return 0, err
	}
	for _, l := range built.Lines {
		lineID, err := q.CreateOrderLine(ctx, db.CreateOrderLineParams{
			OrderID: ord.ID,
			// SIEMPRE con producto por este camino: la captura del POS resuelve el renglón
			// contra el catálogo antes de llegar aquí. La columna es opcional desde la 0073
			// solo para el pedido que llega de una plataforma y todavía no se empareja.
			ProductID:      &l.ProductID,
			ProductName:    l.ProductName,
			Quantity:       l.Qty,
			UnitPrice:      l.UnitPrice,
			ModifiersTotal: l.ModifiersTotal,
			UnitCost:       l.UnitCost,
			LineTotal:      l.LineTotal,
			Notes:          strPtr(l.Notes),
			NaceEntregada:  false,
		})
		if err != nil {
			return 0, err
		}
		for _, m := range l.Modifiers {
			if err := q.CreateOrderLineModifier(ctx, db.CreateOrderLineModifierParams{
				OrderLineID:      lineID,
				ModifierOptionID: m.OptionID,
				GroupTitle:       m.GroupTitle,
				OptionName:       m.OptionName,
				Quantity:         int16(m.Qty),
				PriceDelta:       m.PriceDelta,
				UnitCost:         m.UnitCost,
			}); err != nil {
				return 0, err
			}
		}
		// Descuento de almacén atribuido a ESTE renglón (el trigger mantiene stock_levels).
		//
		// Por renglón y no agregada por producto, que es como estaba: sin saber de qué renglón
		// salió cada descuento, cancelar UNO obliga a recalcular su consumo con la receta de HOY,
		// y una receta que cambió entre la venta y la cancelación repone otra cantidad.
		if err := descontarRenglon(ctx, q, p.graph, ord.ID, lineID, cmd.OpenedBy, saleLineOf(l)); err != nil {
			return 0, err
		}
	}
	// El pedido nace con todos sus renglones ya en cocina: la comanda del confirmado sale con el
	// pedido completo. Sin marcarlos, el primer agregado sacaría otra vez el pedido entero y
	// cocina prepararía dos veces lo que ya tenía en la plancha.
	if err := q.MarcarTodoElPedidoEnviadoACocina(ctx, ord.ID); err != nil {
		return 0, err
	}
	if err := auditOrder(ctx, q, "order.created", ord.ID, &cmd.OpenedBy, nil,
		map[string]any{"total": built.Total, "lines": len(built.Lines), "serviceType": cmd.ServiceType}); err != nil {
		return 0, err
	}
	return ord.ID, nil
}

// authorOr es quien firma un dato del pedido: el que lo puso en la cuenta en captura, o quien abrió
// el pedido si llegó directo.
func authorOr(author *int64, fallback int64) int64 {
	if author != nil {
		return *author
	}
	return fallback
}

// SetPlatformRef escribe o corrige el folio de un pedido que YA existe.
//
// Funciona sobre un pedido cobrado, cancelado o de un arqueo cerrado, y toca exactamente cuatro
// columnas —ninguna de dinero—: es lo que hace que ninguna cifra de venta, corte ni arqueo se mueva.
//
// NO hay borrado. El folio es el único dato irrecuperable de esta feature (el reporte de pagos de
// Rappi expone 3 meses y el de Uber 31 días), y corregir un dedazo es sobrescribir, no vaciar: un
// camino que lo destruye no resuelve ningún caso que el otro no resuelva ya.
// SetPlatformRefResult dice qué había antes y qué quedó. El anterior viaja para que el evento de
// seguridad lo registre: sobrescribir un folio ES borrarlo —el UPDATE es en sitio, sin historia— y
// pasada la ventana del reporte de la plataforma (Uber 31 días) no se reconstruye.
type SetPlatformRefResult struct {
	Anterior string
	Actual   string
}

// SetPlatformRef escribe o corrige el folio de plataforma. reason es opcional (la pantalla no lo
// manda); el MCP lo exige, y va a la bitácora (spec 100).
func (s *OrdersService) SetPlatformRef(ctx context.Context, id int64, raw string, quien int64, reason string) (SetPlatformRefResult, error) {
	ref, err := domain.NormalizePlatformRef(raw)
	if err != nil {
		return SetPlatformRefResult{}, err
	}
	why := domain.MotivoLimpio(reason)
	if utf8.RuneCountInString(why) > domain.MaxMotivo {
		return SetPlatformRefResult{}, fmt.Errorf("%w: el motivo no puede pasar de %d caracteres", domain.ErrValidation, domain.MaxMotivo)
	}
	// Se lee el pedido ANTES de escribir para poder distinguir "no existe en esta empresa" de "no
	// es de plataforma". El update solo devolvería cero filas en los dos casos, y un 404 sobre un
	// pedido que el operador está viendo en pantalla manda a buscar el problema donde no está.
	ord, err := s.store.QC(ctx).GetOrder(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SetPlatformRefResult{}, domain.ErrNotFound
		}
		return SetPlatformRefResult{}, err
	}
	if ord.DeliveryPlatformID == nil {
		return SetPlatformRefResult{}, fmt.Errorf(
			"%w: ese pedido no es de plataforma, así que no tiene folio de plataforma", domain.ErrValidation)
	}

	var row db.SetPlatformRefRow
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		// El «antes» se lee dentro de la transacción, con candado: leído antes de ella, otra
		// corrección simultánea dejaría un valor anterior que ya no era.
		if ord.PlatformOrderRef, err = q.GetPlatformRefForUpdate(ctx, id); err != nil {
			return err
		}
		if row, err = q.SetPlatformRef(ctx, db.SetPlatformRefParams{
			ID: id, PlatformOrderRef: &ref, PlatformRefSetBy: &quien,
		}); err != nil {
			return err
		}
		after := map[string]any{"ref": derefStr(row.PlatformOrderRef)}
		if why != "" {
			after["reason"] = why
		}
		return auditOrder(ctx, q, "order.platform_ref_set", id, &quien,
			map[string]any{"ref": derefStr(ord.PlatformOrderRef)}, after)
	})
	if err != nil {
		return SetPlatformRefResult{}, s.traduceFolioRepetido(ctx, err, &ref, ord.DeliveryPlatformID)
	}
	return SetPlatformRefResult{
		Anterior: derefStr(ord.PlatformOrderRef),
		Actual:   derefStr(row.PlatformOrderRef),
	}, nil
}

// folioDelPedido traduce el comando a la regla de dominio. La regla vive en `domain` porque es
// pura y se prueba sin base de datos; aquí solo se desempaqueta el cmd.
// SetDiscountResult dice qué descuento había antes y cuál quedó.
//
// El anterior viaja para que el evento de seguridad lo registre: la columna se sobrescribe EN SITIO
// y sin historia, igual que el folio de plataforma, así que dos cambios seguidos borran la
// evidencia del primero. El rastro (`discount_set_by`) solo guarda al último, y este es un dato de
// dinero que sale del total.
type SetDiscountResult struct {
	Vista    *OrderView
	Anterior decimal.Decimal
	Actual   decimal.Decimal
}

// SetDiscountCmd es el cambio de descuento de un pedido que YA existe. Amount y Percent son
// excluyentes, y los dos nil significan "quítalo".
type SetDiscountCmd struct {
	OrderID int64
	Amount  *decimal.Decimal
	Percent *decimal.Decimal
	Actor   int64
}

// SetDiscount cambia o quita el descuento de un pedido abierto, y recalcula su total.
//
// Existe porque el descuento se teclea con el cliente enfrente y se teclea mal, y sin esto
// corregirlo obligaría a cancelar el pedido y capturarlo de nuevo — deshacer para rehacer, que es
// justo lo que la vara de UX del producto prohíbe.
//
// Las tres puertas cerradas, y por qué cada una:
//
//   - Pedido cancelado o reembolsado: son estados terminales. Su dinero ya se revirtió.
//   - Pedido saldado: mover el total después de que los pagos lo cubrieron deja un cobro que no
//     corresponde a ninguna venta, y un arqueo ya firmado contando otra cifra.
//   - Descuento que deja el total POR DEBAJO de lo ya abonado: el pedido quedaría sobrepagado sin
//     ninguna forma de devolver la diferencia. Este borde no estaba en el spec —apareció al
//     escribir el servicio, con el pago dividido a la vista— y se cierra aquí porque el pago
//     parcial sí es un caso de todos los días: el cliente deja algo al pedir y termina al recoger.
func (s *OrdersService) SetDiscount(ctx context.Context, cmd SetDiscountCmd) (SetDiscountResult, error) {
	var res SetDiscountResult
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		o, err := q.GetOrderParaDescuento(ctx, cmd.OrderID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if o.Status == db.OrderStatusCancelada || o.Status == db.OrderStatusReembolsada {
			return fmt.Errorf("%w: el pedido está %s y su dinero ya se revirtió", domain.ErrConflict, o.Status)
		}
		// Con un solo pago hecho, el descuento ya no se pone ni se cambia (spec 027, D-17). Con la
		// cuenta dividida, cambiarlo reescribe el monto de lo pendiente y el último pago absorbería
		// una diferencia que nadie vio; antes bastaba con que el total no bajara de lo abonado.
		if o.Paid.IsPositive() {
			return domain.ErrDiscountWithPayments
		}
		descuento, err := domain.ResolverDescuento(o.Subtotal, cmd.Amount, cmd.Percent)
		if err != nil {
			return err
		}
		res.Anterior, res.Actual = o.DiscountTotal, descuento
		if err := q.SetOrderDiscount(ctx, db.SetOrderDiscountParams{
			ID: cmd.OrderID, Descuento: descuento, Quien: cmd.Actor,
		}); err != nil {
			return err
		}
		return auditOrder(ctx, q, "order.discount_set", cmd.OrderID, &cmd.Actor,
			map[string]any{"discount": o.DiscountTotal}, map[string]any{"discount": descuento})
	})
	if err != nil {
		return SetDiscountResult{}, err
	}
	vista, err := s.load(ctx, cmd.OrderID)
	if err != nil {
		return SetDiscountResult{}, err
	}
	res.Vista = vista
	return res, nil
}

func folioDelPedido(cmd CreateOrderCmd) (*string, error) {
	return domain.PlatformRefDelPedido(cmd.PlatformOrderRef, cmd.DeliveryPlatformID)
}

// rastroDe y rastroCuando mantienen el trío del folio TODO O NADA, que es lo que el check del
// esquema exige. Se arman aquí, en un solo lugar, y no en el SQL: dos de los tres decidiéndose en
// un archivo y el tercero en otro es cómo el rastro termina a medias.
func rastroDe(folio *string, quien int64) *int64 {
	if folio == nil {
		return nil
	}
	return &quien
}

func rastroCuando(folio *string, cuando time.Time) pgtype.Timestamptz {
	if folio == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: cuando, Valid: true}
}

// traduceFolioRepetido convierte el 23505 del índice único en un error que NOMBRA al pedido dueño.
//
// Un aviso genérico de duplicado manda al operador a buscar a ciegas entre las ventas del día con
// el repartidor enfrente; el caso es el dedazo de todos los días, no la excepción. La búsqueda
// corre bajo RLS, así que solo puede encontrar un pedido de la misma empresa.
func (s *OrdersService) traduceFolioRepetido(ctx context.Context, err error, folio *string, plataforma *int16) error {
	if folio == nil || plataforma == nil || !isUniqueViolation(err) {
		return err
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "orders_platform_ref" {
		return err
	}
	duenio, buscaErr := s.store.QC(ctx).FindOrderByPlatformRef(ctx, db.FindOrderByPlatformRefParams{
		DeliveryPlatformID: plataforma,
		PlatformOrderRef:   folio,
	})
	if buscaErr != nil {
		// No se pudo resolver quién lo tiene: se devuelve el conflicto igual, sin nombre. Perder el
		// detalle es mejor que perder el rechazo.
		return fmt.Errorf("%w", domain.ErrPlatformRefTaken)
	}
	return fmt.Errorf("ese folio de %s ya está en el pedido %s del %s (%w)",
		derefStr(duenio.Platform), domain.OrderLabel(duenio.Reference, int(duenio.DailyNumber), derefStr(duenio.FolioName)),
		duenio.BusinessDate.Time.Format("2006-01-02"), domain.ErrPlatformRefTaken)
}

func (s *OrdersService) load(ctx context.Context, id int64) (*OrderView, error) {
	o, err := s.store.QC(ctx).GetOrder(ctx, id)
	if err != nil {
		// Un id que no existe es NO ENCONTRADO, no un error interno: el `pgx.ErrNoRows` crudo no lo
		// reconoce `httpapi.Error` y sale como 500, que dice "el servidor se rompió" y manda a
		// revisar logs por un pedido que simplemente no está.
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	lines, err := s.store.QC(ctx).ListOrderLines(ctx, id)
	if err != nil {
		return nil, err
	}
	mods, err := s.store.QC(ctx).ListOrderLineModifiers(ctx, id)
	if err != nil {
		return nil, err
	}
	pays, err := s.store.QC(ctx).ListOrderPayments(ctx, id)
	if err != nil {
		return nil, err
	}
	modsByLine := map[int64][]OrderModView{}
	for _, m := range mods {
		modsByLine[m.OrderLineID] = append(modsByLine[m.OrderLineID], OrderModView{
			Group: m.GroupTitle, Name: m.OptionName, Quantity: int(m.Quantity), PriceDelta: m.PriceDelta,
		})
	}
	var paid decimal.Decimal
	for _, pmt := range pays {
		paid = paid.Add(pmt.Amount)
	}
	view := &OrderView{
		FolioName: derefStr(o.FolioName),
		ID:        o.ID, Number: int(o.DailyNumber), Reference: o.Reference, Status: string(o.Status),
		ServiceType: string(o.ServiceType), DeliveryPlatformID: o.DeliveryPlatformID,
		PlatformOrderRef: o.PlatformOrderRef,
		CustomerName:     o.CustomerName, Notes: o.Notes,
		Subtotal: o.Subtotal, Discount: o.DiscountTotal, DeliveryFee: o.DeliveryFee,
		DiscountAbsorbedBy:  domain.DiscountAbsorber(o.DiscountAbsorbedBy, o.DiscountTotal),
		PlatformPortalTotal: o.PlatformPortalTotal,
		Total:               o.Total, Currency: domain.Currency(o.Currency),
		Paid:        domain.PedidoSaldado(paid, o.Total),
		Outstanding: domain.Owed(o.Total, paid, o.WrittenOffAmount),
		WrittenOff:  o.WrittenOffAmount,
		// Refund se llena aquí también: solo el tablero y las entregadas lo traían, y el detalle
		// respondía 0 de un pedido devuelto completo (spec 029).
		Refund:   o.RefundAmount,
		OpenedAt: o.OpenedAt,
	}
	view.Lines = make([]OrderLineView, 0, len(lines))
	for _, l := range lines {
		view.Lines = append(view.Lines, OrderLineView{
			ID: l.ID, ProductName: l.ProductName, Quantity: l.Quantity,
			Delivered: l.DeliveredQty, Cancelled: l.CancelledAt.Valid,
			UnitPrice: l.UnitPrice, LineTotal: l.LineTotal,
			Notes: derefStr(l.Notes), Modifiers: modsByLine[l.ID], Allergy: derefStr(l.Allergy),
		})
	}
	view.MergedIntoOrderID = o.MergedIntoOrderID
	if view.Payments, err = paymentsOf(ctx, s.store.QC(ctx), id); err != nil {
		return nil, err
	}
	shift, err := s.store.QC(ctx).GetOrderForQuote(ctx, id)
	if err != nil {
		return nil, err
	}
	view.CanSplit = o.DeliveryPlatformID == nil && domain.OrderShiftLive(shift.RegisterSessionID != nil, shift.SessionStatus, string(shift.Status))
	switch plat, err := s.store.QC(ctx).PlatformThatCollectedOrder(ctx, id); {
	case err == nil:
		view.PlatformName, view.PlatformDisplayID = plat.PlatformName, plat.DisplayID
		view.ScheduledFrom, view.ScheduledTo = cuando(plat.ScheduledFrom), cuando(plat.ScheduledTo)
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	return view, nil
}

// paymentsOf arma los pagos de un pedido, vivos y devueltos, en el orden de su número.
//
// Los pagos anteriores a la migración no tienen número: se numeran por hora contando también los
// devueltos, que es la misma regla con la que Charge da el siguiente. Así el número que se ve es el
// que se imprimió y uno nuevo nunca repite el de uno viejo.
func paymentsOf(ctx context.Context, q *db.Queries, orderID int64) ([]PaymentView, error) {
	live, err := q.ListOrderPaymentsForView(ctx, orderID)
	if err != nil {
		return nil, err
	}
	cover, err := q.ListOrderPaymentCoverage(ctx, orderID)
	if err != nil {
		return nil, err
	}
	voids, err := q.ListOrderPaymentVoids(ctx, orderID)
	if err != nil {
		return nil, err
	}
	linesOf := map[int64][]PaymentLineView{}
	for _, c := range cover {
		linesOf[c.OrderPaymentID] = append(linesOf[c.OrderPaymentID], PaymentLineView{LineID: c.OrderLineID, Qty: c.Qty, Amount: c.Amount})
	}
	out := make([]PaymentView, 0, len(live)+len(voids))
	for _, p := range live {
		pl := linesOf[p.ID]
		if pl == nil {
			pl = []PaymentLineView{}
		}
		out = append(out, PaymentView{
			ID: p.ID, Number: int(deref16(p.PaymentNumber)), MethodID: p.PaymentMethodID, MethodName: p.MethodName, MethodKind: p.MethodKind,
			Amount: p.Amount, Tip: p.TipAmount, Reference: p.Reference, PaidAt: p.CreatedAt,
			ReceivedBy: p.ReceivedBy, Split: splitView(p.SplitPart, p.SplitOf), Lines: pl,
			TerminalID: p.CardTerminalID, TerminalName: p.CardTerminalName,
			Bounced: p.BouncedAt.Valid, BouncedAt: nullTime(p.BouncedAt), BounceReason: p.BouncedReason,
		})
	}
	for _, v := range voids {
		at := v.VoidedAt
		out = append(out, PaymentView{
			ID: v.OriginalPaymentID, Number: int(v.PaymentNumber), Voided: true, VoidedAt: &at, VoidReason: v.Reason,
			MethodID: v.PaymentMethodID, MethodName: v.MethodName, Amount: v.Amount, Tip: v.TipAmount,
			Reference: v.Reference, PaidAt: v.PaidAt, ReceivedBy: v.ReceivedBy,
			Split: splitView(v.SplitPart, v.SplitOf), Lines: []PaymentLineView{},
		})
	}
	slices.SortStableFunc(out, func(a, b PaymentView) int { return a.PaidAt.Compare(b.PaidAt) })
	for i := range out {
		if out[i].Number == 0 {
			out[i].Number = i + 1
		}
	}
	slices.SortStableFunc(out, func(a, b PaymentView) int { return a.Number - b.Number })
	return out, nil
}

func splitView(part, of *int16) *SplitPartView {
	if part == nil || of == nil {
		return nil
	}
	return &SplitPartView{Part: int(*part), Of: int(*of)}
}

func deref16(v *int16) int16 {
	if v == nil {
		return 0
	}
	return *v
}

type BoardOrder struct {
	ID          int64   `json:"id"`
	Number      int     `json:"number"`
	Reference   *string `json:"reference"`
	FolioName   string  `json:"folioName"`
	Status      string  `json:"status"`
	ServiceType string  `json:"serviceType"`
	// DeliveryPlatformID deja que el tablero ofrezca solo los métodos con los que ese pedido se
	// puede cobrar. Sin él, cobrar un pedido de Uber con el efectivo del mostrador hace que el
	// sistema espere en el cajón billetes que la plataforma pagó por transferencia.
	DeliveryPlatformID *int16          `json:"deliveryPlatformId"`
	CustomerName       *string         `json:"customerName"`
	Total              decimal.Decimal `json:"total"`
	Currency           domain.Currency `json:"currency"`
	Paid               bool            `json:"paid"`
	// Outstanding es lo que falta por cobrar. Viaja aparte de Paid porque un pedido puede estar
	// ABONADO —el cliente dejó algo al pedir y termina al recoger—, y en ese caso derivar el
	// pendiente del total, como hacía la pantalla, cobra de más y descuadra el aviso del tablero.
	Outstanding decimal.Decimal `json:"outstanding"`
	// WrittenOff: lo dado por perdido («cancelar lo que falta», 2026-10-09). Ya no está en Outstanding.
	WrittenOff decimal.Decimal `json:"writtenOff"`
	// Refund: lo ya devuelto de este pedido. Es el otro extremo del tope de una devolución —se
	// devuelve lo cobrado MENOS esto—, y sin el dato la pantalla ofrecería devolver dos veces lo
	// mismo y el servidor la rebotaría con el cliente enfrente.
	Refund   decimal.Decimal `json:"refund"`
	OpenedAt time.Time       `json:"openedAt"`
	// EnPreparacion: si a este pedido todavía se le puede AGREGAR. Viaja como dato y no se deduce
	// del estado en la pantalla, para que la regla no quede implementada en dos lados y se separen.
	EnPreparacion bool `json:"enPreparacion"`
	// Renglones vivos, para que el chip diga de un vistazo qué tan grande es el pedido sin traerse
	// la lista entera de cada uno.
	Renglones int `json:"renglones"`
	// BusinessDate: de qué día es el pedido. La pantalla lo usa para distinguir el rezago del
	// trabajo de hoy — sin filtro de fecha, un pedido de julio se ve igual que uno de hace un rato.
	BusinessDate string `json:"businessDate"`
	// PlatformName y PlatformDisplayID son la plataforma y el número que el cliente ve en su app
	// («35A34»): sin ellos solo se ve el folio interno y no se cruza con la aplicación. Vacíos en un
	// pedido de mostrador.
	PlatformName      string `json:"platformName"`
	PlatformDisplayID string `json:"platformDisplayId"`
	// ScheduledFrom y ScheduledTo: cuándo espera el cliente un pedido programado; se omiten en uno normal.
	ScheduledFrom *time.Time `json:"scheduledFrom,omitempty"`
	ScheduledTo   *time.Time `json:"scheduledTo,omitempty"`
	// PlatformTracking es lo último que se supo de la entrega de la plataforma (spec 109). Falta —no
	// viaja como `null` con campos— en un pedido que no vino por la API o del que no se sabe nada.
	PlatformTracking *BoardTracking `json:"platformTracking,omitempty"`
	// PlatformCancel: cancelar este pedido le avisa a su plataforma y pide su motivo (spec 114). Solo
	// viaja cuando es cierto.
	PlatformCancel bool `json:"platformCancel,omitempty"`
	// Notes son las instrucciones del cliente para el pedido completo (spec 114).
	Notes string `json:"notes,omitempty"`
	// Los renglones vivos con lo que falta de cada uno. El tablero los pinta desplegados: lo que
	// falta por entregar ES lo que el operador vino a leer, no algo que deba destapar con un tap.
	// Vacío en las entregadas, que ya no tienen nada pendiente.
	Lines []BoardLine `json:"lines"`
}

// BoardTracking es el seguimiento de la entrega tal como lo pinta la tarjeta. Los estados son los
// del dominio (domain.DeliveryState), no los de una plataforma.
type BoardTracking struct {
	DeliveryState     string     `json:"deliveryState,omitempty"`
	CourierName       string     `json:"courierName,omitempty"`
	CourierVehicle    string     `json:"courierVehicle,omitempty"`
	PickupETA         *time.Time `json:"pickupEta,omitempty"`
	PlatformCancelled bool       `json:"platformCancelled,omitempty"`
}

// boardTracking arma el seguimiento de una fila del tablero, o nil si no hay nada que decir.
func boardTracking(state *db.PlatformDeliveryState, name, vehicle *string, eta, cancelled pgtype.Timestamptz) *BoardTracking {
	t := BoardTracking{CourierName: derefStr(name), CourierVehicle: derefStr(vehicle), PlatformCancelled: cancelled.Valid}
	if state != nil {
		t.DeliveryState = string(*state)
	}
	if eta.Valid {
		e := eta.Time
		t.PickupETA = &e
	}
	if t == (BoardTracking{}) {
		return nil
	}
	return &t
}

// BoardLine es un renglón visto desde el tablero. No trae precio: entregar no mueve dinero, y en
// una pantalla de 600 px una columna que no se usa le quita renglones a la que sí.
type BoardLine struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Qty       decimal.Decimal `json:"qty"`
	Delivered decimal.Decimal `json:"delivered"`
	// Notes y Modifiers son lo que vuelve utilizable el tablero en una cocina: "Alitas" y "Alitas
	// BBQ sin cebolla" son platillos distintos.
	Notes     string   `json:"notes,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`
	// Allergy: la alergia del cliente (spec 114), aparte de la nota para que se vea inconfundible.
	Allergy string `json:"allergy,omitempty"`
	// EnviadoACocina decide qué pasa con el insumo si se cancela este renglón: si ya salió, la comida
	// se hizo y el ingrediente no vuelve. La pantalla lo ANUNCIA antes de confirmar — callarlo hace
	// que el almacén cuadre mal y nadie sepa por qué.
	EnviadoACocina bool `json:"enviadoACocina"`
	// PaidQty son las piezas que cubren pagos vivos. Siempre presente, en cero sin pagos: con piezas
	// pagadas la tarjeta deshabilita el bote, porque quitarlas se rechaza.
	PaidQty decimal.Decimal `json:"paidQty"`
}

// Board devuelve las órdenes activas (abierta/lista) para el tablero.
func (s *OrdersService) Board(ctx context.Context) ([]BoardOrder, error) {
	rows, err := s.store.QC(ctx).ListActiveOrders(ctx)
	if err != nil {
		return nil, err
	}
	porPedido, err := s.lineasDelTablero(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BoardOrder, 0, len(rows))
	for _, r := range rows {
		out = append(out, BoardOrder{
			ID: r.ID, Number: int(r.DailyNumber), Reference: r.Reference, FolioName: derefStr(r.FolioName),
			Status:      string(r.Status),
			ServiceType: string(r.ServiceType), DeliveryPlatformID: r.DeliveryPlatformID,
			CustomerName: r.CustomerName,
			PlatformName: r.PlatformName, PlatformDisplayID: r.PlatformDisplayID,
			ScheduledFrom: cuando(r.ScheduledFrom), ScheduledTo: cuando(r.ScheduledTo),
			PlatformTracking: boardTracking(r.DeliveryState, r.CourierName, r.CourierVehicle, r.PickupEta, r.PlatformCancelledAt),
			PlatformCancel:   r.AcceptedByApi && domain.PlatformCancelsOnline(r.PlatformName),
			Notes:            derefStr(r.Notes),
			Total:            r.Total, Currency: domain.Currency(r.Currency),
			Paid:        domain.PedidoSaldado(r.Paid, r.Total),
			Outstanding: domain.Owed(r.Total, r.Paid, r.WrittenOffAmount),
			Refund:      r.RefundAmount,
			OpenedAt:    r.OpenedAt,
			Lines:       porPedido[r.ID],
		})
	}
	return conRenglones(out), nil
}

// conRenglones deja `Lines` como ARREGLO en todos los pedidos, nunca nil.
//
// Un slice nil de Go se serializa como `null`, no como `[]`, y ésa es toda la diferencia entre una
// tarjeta vacía y la pantalla del mostrador caída: el tablero hace `o.lines.filter(...)` al pintar
// cada pedido, así que un `null` lo tumba entero **con el servidor respondiendo 200**. Pasó el
// 2026-09-13 con un pedido cuya única línea se canceló: la consulta filtra `cancelled_at is null`,
// el mapa no tenía entrada para ese pedido, y `porPedido[id]` devolvió el cero de Go.
//
// Va aquí, en una sola función que recorre lo que se va a entregar, y no en cada sitio donde se
// arma un `BoardOrder`: lo que hay que garantizar es el CONTRATO de la respuesta, y el contrato
// dice arreglo. Lo fijan `TestElTableroNuncaMandaRenglonesNulos` y su gemelo de entregadas.
func conRenglones(pedidos []BoardOrder) []BoardOrder {
	for i := range pedidos {
		if pedidos[i].Lines == nil {
			pedidos[i].Lines = []BoardLine{}
		}
	}
	return pedidos
}

// desdeCuandoSeVenLosEntregados resuelve el corte de la vista con el modo que eligió el negocio.
//
// Va aquí y no en la consulta porque depende de tres cosas que solo el servicio tiene juntas: el
// ajuste, la zona y los momentos del turno. La regla en sí es pura y vive en `domain`.
//
// Cualquier cosa que falle cae al corte por MEDIANOCHE: es el único de los tres que no depende de
// que alguien se acuerde de cerrar la caja, así que es el que siempre puede responder.
func (s *OrdersService) desdeCuandoSeVenLosEntregados(ctx context.Context) (time.Time, error) {
	modo := domain.CorteMedianoche
	zona := domain.LoadBusinessLocation(domain.DefaultTimezone)
	if ajustes, err := s.store.QC(ctx).GetBusinessSettings(ctx); err == nil {
		modo = ajustes.CorteDeVista
		zona = domain.LoadBusinessLocation(ajustes.Timezone)
		// Cobrando sin abrir caja (spec 110) no hay turno ni cierre que marquen el corte: el último
		// cierre podría ser de hace semanas y la lista no se limpiaría nunca.
		if ajustes.ChargeWithoutRegister {
			modo = domain.CorteMedianoche
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, err
	}

	// Sin turno abierto o sin cierre previo, la consulta no devuelve filas y el instante queda en
	// cero: es lo que la rama de abajo usa para caer al corte por medianoche.
	var abrio, cerro time.Time
	if t, err := s.store.QC(ctx).AbrioElTurnoPrincipal(ctx); err == nil {
		abrio = t
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, err
	}
	if t, err := s.store.QC(ctx).CerroLaCajaPrincipal(ctx); err == nil {
		cerro = t.Time
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, err
	}
	// Sin turno abierto o sin cierre previo no hay instante que usar, y devolver el cero mostraría
	// todo el histórico. Se cae al corte que siempre puede responder.
	if (modo == domain.CorteTurno && abrio.IsZero()) || (modo == domain.CorteCierreDeCaja && cerro.IsZero()) {
		modo = domain.CorteMedianoche
	}
	return domain.DesdeCuandoSeVen(modo, s.now(), zona, abrio, cerro), nil
}

// DeliveredToday lista las órdenes entregadas desde el corte que configuró el negocio.
func (s *OrdersService) DeliveredToday(ctx context.Context) ([]BoardOrder, error) {
	desde, err := s.desdeCuandoSeVenLosEntregados(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.QC(ctx).ListDeliveredToday(ctx, pgtype.Timestamptz{Time: desde, Valid: true})
	if err != nil {
		return nil, err
	}
	out := make([]BoardOrder, 0, len(rows))
	for _, r := range rows {
		out = append(out, BoardOrder{
			ID: r.ID, Number: int(r.DailyNumber), Reference: r.Reference, FolioName: derefStr(r.FolioName),
			Status:      string(r.Status),
			ServiceType: string(r.ServiceType), DeliveryPlatformID: r.DeliveryPlatformID,
			CustomerName: r.CustomerName,
			PlatformName: r.PlatformName, PlatformDisplayID: r.PlatformDisplayID,
			PlatformTracking: boardTracking(r.DeliveryState, r.CourierName, r.CourierVehicle, r.PickupEta, r.PlatformCancelledAt),
			Total:            r.Total, Currency: domain.Currency(r.Currency),
			Paid:        domain.PedidoSaldado(r.Paid, r.Total),
			Outstanding: domain.Owed(r.Total, r.Paid, r.WrittenOffAmount),
			Refund:      r.RefundAmount,
			OpenedAt:    r.OpenedAt,
		})
	}
	return conRenglones(out), nil
}

// Detail carga una orden completa.
func (s *OrdersService) Detail(ctx context.Context, id int64) (*OrderView, error) {
	return s.load(ctx, id)
}

// SetStatus avanza el estado de una orden (lista / entregada), respetando la
// máquina de estados: no retrocede ni toca órdenes terminales.
func (s *OrdersService) SetStatus(ctx context.Context, id int64, status string) error {
	if status != domain.StatusLista && status != domain.StatusEntregada {
		return domain.ErrValidation
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		o, err := q.GetOrder(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		// mismo estado = no-op idempotente: un doble-tap en el tablero no debe dar error
		// (mantra: nunca hacer que el operador deshaga para rehacer).
		if string(o.Status) == status {
			return nil
		}
		if !domain.CanTransition(string(o.Status), status) {
			return domain.ErrConflict
		}
		if err := q.SetOrderStatus(ctx, db.SetOrderStatusParams{ID: id, Status: db.OrderStatus(status)}); err != nil {
			return err
		}
		// «Lista» es un paso de cocina, no mueve dinero ni producto: no va a la bitácora.
		if status != domain.StatusEntregada {
			return nil
		}
		return auditOrder(ctx, q, "order.delivered", id, nil, map[string]any{"status": o.Status}, map[string]any{"status": status})
	})
}

// Cancel cancela una orden (razón obligatoria) y repone el stock descontado.
// Idempotente: si ya está cancelada (o entregada) rechaza con ErrConflict, así un
// doble-tap no duplica los movimientos de reposición.
// ponytail: el guard se lee dentro de la tx con GetOrder (no FOR UPDATE); cubre el
// caso real (doble-tap secuencial). Si dos cancels concurren, añade SELECT ... FOR
// UPDATE en una query dedicada cuando exista sqlc en el toolchain.
// Cancel cancela una orden SIN devolver dinero. Si el pedido tiene cobros, rechaza.
//
// Es un envoltorio de CancelarConDevolucion a propósito: cancelar tiene una sola implementación, y
// la diferencia entre "cancelar" y "cancelar devolviendo" es un booleano, no otro camino. Dos
// caminos es como este quedó ignorando los cobros mientras el reembolso sí los miraba.
func (s *OrdersService) Cancel(ctx context.Context, id int64, actor int64, reason string) error {
	return s.CancelarConDevolucion(ctx, CancelacionCmd{
		OrderID: id, Motivo: reason, ActorID: actor, Devolver: false,
	})
}

// Refund reembolsa una orden YA entregada (razón obligatoria). A diferencia de Cancel, NO
// repone stock: la mercancía se hizo y se entregó, así que su costo ya consumido ES la
// pérdida de inventario; solo se revierte el ingreso marcando la orden 'reembolsada' con el
// monto devuelto (el total). Idempotente: si no está entregada (ya reembolsada, cancelada,
// abierta…) rechaza con ErrConflict, así un doble-tap no reembolsa dos veces.
func (s *OrdersService) Refund(ctx context.Context, id, actor int64, reason string) error {
	reason, err := domain.MotivoValido(reason)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		o, err := q.GetOrder(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if !domain.CanRefund(string(o.Status)) {
			return domain.ErrConflict
		}
		if err := q.RefundOrder(ctx, db.RefundOrderParams{
			ID: id, RefundedBy: &actor, RefundReason: &reason, RefundAmount: o.Total,
		}); err != nil {
			return err
		}
		return auditOrder(ctx, q, "payment.refunded", id, &actor,
			map[string]any{"status": o.Status}, map[string]any{"status": "reembolsada", "amount": o.Total, "reason": reason})
	})
}

// descontarRenglon registra lo que sale del almacén por UN renglón, atribuido a él: el producto o su
// receta, cada extra y, si es paquete, lo que lleva (ver domain.ExpandSale). Negativos permitidos:
// es verdad contable.
//
// Lo comparten crear y agregar: eran dos copias del mismo bucle, y una copia es la forma en que uno
// de los dos caminos se queda sin el arreglo del otro.
func descontarRenglon(ctx context.Context, q *db.Queries, graph domain.StockGraph,
	orderID, lineID, actorID int64, line domain.SaleLine,
) error {
	const reason = "venta"
	deltas, comps := graph.ExpandSale(line)
	for _, d := range deltas {
		p := movementIngredientOrProduct(orderID, lineID, actorID, reason, d.ItemType, d.IngredientID, d.ProductID, d.Qty.Neg())
		p.ModifierOptionID = d.OptionID
		p.ComponentOfProductID = d.ComponentOf
		if err := insertDepletion(ctx, q, p); err != nil {
			return err
		}
	}
	// La merma esperada, si la empresa la encendió (spec 096): un movimiento propio por insumo y origen,
	// ligado al mismo renglón para que cancelar y partir lo traten como a la venta.
	if graph.DeductExpectedWaste {
		for _, d := range graph.ExpectedWasteOfSale(line) {
			p := movementIngredientOrProduct(orderID, lineID, actorID, "merma esperada", d.ItemType, d.IngredientID, d.ProductID, d.Qty.Neg())
			p.MovementType = db.StockMovementType("merma_esperada")
			p.ModifierOptionID = d.OptionID
			p.ComponentOfProductID = d.ComponentOf
			if err := insertDepletion(ctx, q, p); err != nil {
				return err
			}
		}
	}
	for _, c := range comps {
		qty := domain.StockQty(c.Qty)
		if !domain.ValidQty(qty, domain.MaxStockQty, false) {
			return domain.ErrValidation
		}
		if err := q.InsertOrderLineComponent(ctx, db.InsertOrderLineComponentParams{
			OrderLineID: lineID, ProductID: c.ProductID, Quantity: qty,
		}); err != nil {
			return err
		}
	}
	return nil
}

func movementIngredientOrProduct(orderID, lineID, userID int64, reason, itemType string, ingID, prodID *int64, qty decimal.Decimal) db.InsertStockMovementParams {
	return db.InsertStockMovementParams{
		ItemType:     db.StockItemType(itemType),
		IngredientID: ingID,
		ProductID:    prodID,
		MovementType: db.StockMovementType("venta"),
		Quantity:     qty, // insertDepletion redondea (4dp) y valida
		OrderID:      &orderID,
		OrderLineID:  &lineID,
		UserID:       &userID,
		Reason:       &reason,
	}
}

// insertDepletion registra un movimiento de venta acotando el delta a numeric(14,4): un
// delta que redondea a 0 (depleción despreciable) se omite —un movimiento 0 viola el check
// de la columna—; uno fuera de rango (pedido abusivo: muchas líneas de un producto $0 que
// esquiva el tope del total) es 400, no un overflow del numeric → 500.
func insertDepletion(ctx context.Context, q *db.Queries, p db.InsertStockMovementParams) error {
	p.Quantity = domain.Round4(p.Quantity)
	if p.Quantity.IsZero() {
		return nil
	}
	if !domain.ValidQty(p.Quantity, domain.MaxStockQty, true) {
		return domain.ErrValidation
	}
	return q.InsertStockMovement(ctx, p)
}

// modifierGroupsOf trae los grupos de extras que admite cada producto, para domain.BuildOrder.
func modifierGroupsOf(ctx context.Context, q *db.Queries, productIDs []int64) (map[int64][]int64, error) {
	rows, err := q.GetProductModifierGroups(ctx, productIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]int64, len(productIDs))
	for _, r := range rows {
		out[r.ProductID] = append(out[r.ProductID], r.GroupID)
	}
	return out, nil
}

func collectIDs(lines []domain.OrderLineInput) ([]int64, []int64) {
	pset := map[int64]bool{}
	oset := map[int64]bool{}
	for _, l := range lines {
		pset[l.ProductID] = true
		for _, m := range l.Modifiers {
			oset[m.OptionID] = true
		}
	}
	return keys(pset), keys(oset)
}

func keys(m map[int64]bool) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func validServiceType(s string) bool {
	return s == "mostrador" || s == "para_llevar" || s == "domicilio"
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// listaDePrecios: el margen de la plataforma y sus excepciones capturadas. Sin plataforma devuelve
// la lista de mostrador — margen 0 y sin excepciones — para que el camino de todos los días no
// gaste consultas.
type listaDePrecios struct {
	margen   decimal.Decimal
	producto map[int64]*decimal.Decimal
	opcion   map[int64]*decimal.Decimal
}

func (s *OrdersService) listaDePrecios(ctx context.Context, platformID *int16) (listaDePrecios, error) {
	return listaDePreciosQ(ctx, s.store.QC(ctx), platformID)
}

// listaDePreciosQ es listaDePrecios sobre unas Queries dadas: la cuenta en captura la lee dentro de
// su transacción, donde lo recién escrito todavía no se ve desde otra conexión.
func listaDePreciosQ(ctx context.Context, q *db.Queries, platformID *int16) (listaDePrecios, error) {
	lista := listaDePrecios{
		producto: map[int64]*decimal.Decimal{},
		opcion:   map[int64]*decimal.Decimal{},
	}
	if platformID == nil {
		return lista, nil
	}
	// BAJO RLS y con rechazo explícito: los chequeos de llave foránea de Postgres saltan RLS, así
	// que un id de otra empresa pasaría el insert. Si aquí se cayera a margen 0, la venta se
	// cobraría a precio de mostrador en Uber con el ticket bien impreso, y el descuadre aparecería
	// semanas después al conciliar el depósito.
	plat, err := q.GetPlatformByID(ctx, *platformID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return lista, domain.ErrPlatformNotFound
		}
		return lista, err
	}
	lista.margen = plat.PriceMarkupPct

	prods, opts, err := effectivePlatformPrices(ctx, q, *platformID)
	if err != nil {
		return lista, err
	}
	for id, p := range prods {
		precio := p.Price
		lista.producto[id] = &precio
	}
	for id, d := range opts {
		delta := d.Price
		lista.opcion[id] = &delta
	}
	return lista, nil
}

// AddLines agrega renglones a un pedido que sigue en curso.
//
// Es el caso de todos los días: la libreta vuelve de la mesa con "la 3 pidió dos más". Sin esto, la
// única salida era abrir un segundo pedido —dos folios y dos tickets para el mismo cliente, y el
// corte contando dos ventas donde hubo una— o cancelar y rehacer.
//
// Tres cuidados, cada uno por un fallo distinto:
//
//   - Solo a pedidos en curso. Uno entregado ya tiene su venta en el corte y su ticket en manos del
//     cliente; cambiarle el total después es mover dinero que ya se contó.
//   - El stock se descuenta SOLO de lo nuevo. Recalcularlo sobre el pedido entero volvería a
//     descontar lo que ya se descontó, y el inventario se iría al piso sin explicación.
//   - El total se recalcula desde los renglones GUARDADOS, en la base. Rearmarlo desde el comando
//     obligaría a re-precisar lo viejo con la lista de precios de hoy, y un pedido de ayer
//     cambiaría de precio por agregarle un café.
//
// AddLines agrega renglones a un pedido en curso.
//
// clientUUID identifica el LOTE, no cada renglón: quien opera manda "lo que agregué" de una vez y un
// reintento reenvía el mismo lote completo. Sin llave (uuid.Nil) no hay protección — se acepta para
// no romper a un cliente viejo, pero el front SIEMPRE la manda.
func (s *OrdersService) AddLines(ctx context.Context, orderID int64, lines []domain.OrderLineInput, actor int64, clientUUID uuid.UUID) (*OrderView, error) {
	plan, err := s.prepareAddLines(ctx, orderID, lines)
	if err != nil {
		return nil, err
	}
	var agregados []int64
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		agregados, err = addLinesInTx(ctx, q, orderID, plan, actor, clientUUID)
		return err
	})
	if err != nil {
		return nil, err
	}
	vista, err := s.load(ctx, orderID)
	if err != nil {
		return nil, err
	}
	vista.Agregados = agregados
	return vista, nil
}

// addPlan es lo que AddLines lee ANTES de su transacción: solo lo nuevo, valuado con la lista del
// pedido, y la composición para descontar inventario.
type addPlan struct {
	built      domain.BuiltOrder
	graph      domain.StockGraph
	stockLines []domain.StockCheckLine
}

// prepareAddLines valúa lo que se va a agregar. No escribe nada; el estado del pedido se vuelve a
// revisar dentro de la transacción, sobre la fila bloqueada.
func (s *OrdersService) prepareAddLines(ctx context.Context, orderID int64, lines []domain.OrderLineInput) (*addPlan, error) {
	if len(lines) == 0 {
		return nil, fmt.Errorf("%w: no hay nada que agregar", domain.ErrValidation)
	}

	ord, err := s.store.QC(ctx).GetOrder(ctx, orderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	pagado, err := s.store.QC(ctx).SumOrderPayments(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if err := domain.CanReceiveLines(domain.OrderForAdd{
		Status: string(ord.Status), Paid: pagado.Pagado, Total: ord.Total, PlatformID: ord.DeliveryPlatformID,
	}); err != nil {
		return nil, err
	}

	// La lista de precios es la del PEDIDO, no la de la pantalla: un agregado a un pedido de Uber se
	// cobra con los precios de Uber aunque quien captura tenga el mostrador seleccionado.
	lista, err := s.listaDePrecios(ctx, ord.DeliveryPlatformID)
	if err != nil {
		return nil, err
	}

	prodIDs, optIDs := collectIDs(lines)
	prodRows, err := s.store.QC(ctx).GetPricedProducts(ctx, prodIDs)
	if err != nil {
		return nil, err
	}
	optRows, err := s.store.QC(ctx).GetPricedOptions(ctx, optIDs)
	if err != nil {
		return nil, err
	}
	groups, err := modifierGroupsOf(ctx, s.store.QC(ctx), prodIDs)
	if err != nil {
		return nil, err
	}
	products := map[int64]domain.PricedProduct{}
	for _, p := range prodRows {
		products[p.ID] = domain.PricedProduct{
			ID: p.ID, Name: p.Name, Cost: p.CurrentCost, Active: sellable(p, ord.DeliveryPlatformID), ModifierGroups: groups[p.ID],
			Price: domain.PlatformPrice(p.Price, lista.margen, lista.producto[p.ID]),
		}
	}
	options := map[int64]domain.PricedOption{}
	for _, o := range optRows {
		options[o.ID] = domain.PricedOption{
			ID: o.ID, GroupID: o.GroupID, Name: o.Name, Cost: o.CurrentCost, GroupTitle: o.GroupTitle,
			MaxPerLine: int(o.MaxPerLine),
			PriceDelta: domain.PlatformPrice(o.PriceDelta, lista.margen, lista.opcion[o.ID]),
		}
	}

	// Se valúa SOLO lo nuevo: es lo que se va a insertar y lo único de lo que se descuenta stock.
	built, err := domain.BuildOrder(lines, products, options)
	if err != nil {
		return nil, err
	}

	stockGraph, err := loadStockGraph(ctx, s.store.QC(ctx))
	if err != nil {
		return nil, err
	}
	return &addPlan{built: built, graph: stockGraph, stockLines: stockLinesOf(built, prodRows, ord.DeliveryPlatformID)}, nil
}

// addLinesInTx agrega lo valuado en `p` dentro de la transacción de quien llama, y devuelve los
// renglones que ACABAN de entrar.
//
// Esos ids son lo que la comanda del agregado imprime, y por eso se recogen aquí y no se deducen
// después comparando contra lo que la pantalla tenía: dos estaciones pueden estar agregando al mismo
// pedido, y esa diferencia incluiría lo que agregó la otra — cocina prepararía dos veces lo que el
// compañero ya mandó. Vacío en un reintento del mismo lote: la comanda no se reimprime.
func addLinesInTx(ctx context.Context, q *db.Queries, orderID int64, p *addPlan, actor int64, clientUUID uuid.UUID) ([]int64, error) {
	var agregados []int64
	err := func() error {
		// Bloquea el pedido: dos capturas simultáneas sobre la misma cuenta recalcularían el total
		// sobre el estado viejo y uno de los dos agregados desaparecería del importe.
		o, err := q.GetOrderForUpdate(ctx, orderID)
		if err != nil {
			return err
		}
		// Y se REVALIDA el estado sobre la fila ya bloqueada, no solo sobre la lectura de arriba.
		//
		// Entre las dos cabe que la otra estación CANCELE o reembolse el pedido, y el renglón sigue
		// en pantalla hasta el siguiente refresco. Sin esto entra un renglón sobre un reembolso y
		// `RecalcOrderTotals` le sube el total: mover dinero que un arqueo firmado ya contó.
		pagado, err := q.SumOrderPayments(ctx, orderID)
		if err != nil {
			return err
		}
		if err := domain.CanReceiveLines(domain.OrderForAdd{
			Status: string(o.Status), Paid: pagado.Pagado, Total: o.Total, PlatformID: o.DeliveryPlatformID,
		}); err != nil {
			return err
		}

		// IDEMPOTENCIA DEL LOTE. Va DENTRO de la tx y sobre el pedido ya bloqueado: dos reintentos
		// simultáneos sobre el mismo pedido se serializan aquí, y el insert atómico cierra la
		// ventana que dejaría un "consulta y luego inserta".
		//
		// Un reenvío no es un error: es una llamada que no tiene nada que hacer. Devolver el pedido
		// tal cual es lo correcto — contestar un fallo manda al operador a agregar el renglón otra
		// vez a mano, que es justo el cobro doble y el doble descuento de inventario que esto viene
		// a impedir.
		if clientUUID != uuid.Nil() {
			if _, err := q.RegistrarLoteDeRenglones(ctx, db.RegistrarLoteDeRenglonesParams{
				ClientUuid: clientUUID, OrderID: orderID,
			}); err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				// Cero filas = la llave ya estaba. ¿Del mismo pedido?
				dueno, err := q.GetLoteDeRenglones(ctx, clientUUID)
				if err != nil {
					return err
				}
				if dueno != orderID {
					// Mismo lote, OTRO pedido: no es un reintento, es una llamada mal dirigida. Si
					// se aplicara, la comida se le cargaría a una cuenta ajena.
					return fmt.Errorf("%w: esos renglones ya se agregaron al pedido %d",
						domain.ErrConflict, dueno)
				}
				// El pedido queda como está. `agregados` se queda vacío, así que la comanda del
				// agregado NO se reimprime: cocina no vuelve a preparar lo que ya preparó.
				return nil
			}
		}

		if o.DeliveryPlatformID == nil {
			if err := checkSalesStock(ctx, q, o.BranchID, p.graph, p.stockLines); err != nil {
				return err
			}
		}
		agregados = agregados[:0]
		for _, l := range p.built.Lines {
			lineID, err := q.CreateOrderLine(ctx, db.CreateOrderLineParams{
				OrderID:        orderID,
				ProductID:      &l.ProductID,
				ProductName:    l.ProductName,
				Quantity:       l.Qty,
				UnitPrice:      l.UnitPrice,
				ModifiersTotal: l.ModifiersTotal,
				UnitCost:       l.UnitCost,
				LineTotal:      l.LineTotal,
				Notes:          strPtr(l.Notes),
			})
			if err != nil {
				return err
			}
			agregados = append(agregados, lineID)
			if err := descontarRenglon(ctx, q, p.graph, orderID, lineID, actor, saleLineOf(l)); err != nil {
				return err
			}
			for _, m := range l.Modifiers {
				if err := q.CreateOrderLineModifier(ctx, db.CreateOrderLineModifierParams{
					OrderLineID:      lineID,
					ModifierOptionID: m.OptionID,
					GroupTitle:       m.GroupTitle,
					OptionName:       m.OptionName,
					Quantity:         int16(m.Qty),
					PriceDelta:       m.PriceDelta,
					UnitCost:         m.UnitCost,
				}); err != nil {
					return err
				}
			}
		}
		// Marcados como salidos a cocina EN LA MISMA transacción que los inserta: si se marcaran
		// después y la petición muriera en medio, quedarían renglones que la comanda del agregado ya
		// no volvería a considerar y cocina nunca sabría de ellos.
		if err := q.MarcarRenglonesEnviadosACocina(ctx, db.MarcarRenglonesEnviadosACocinaParams{
			OrderID: orderID, Ids: agregados,
		}); err != nil {
			return err
		}
		// El entregado que recibe renglones vuelve a estar EN CURSO: lo nuevo no salió de la cocina
		// y el tablero solo lista abierta y lista, así que dejarlo en `entregada` esconde la comida
		// que acaban de pedir. `completed_at` se queda como está: solo se lee junto al estado
		// `entregada` y la próxima entrega lo vuelve a estampar.
		if domain.ReabreAlAgregar(string(o.Status)) {
			if err := q.SetOrderStatus(ctx, db.SetOrderStatusParams{
				ID: orderID, Status: db.OrderStatusAbierta,
			}); err != nil {
				return err
			}
		}
		if err := q.RecalcOrderTotals(ctx, orderID); err != nil {
			return err
		}
		return auditOrder(ctx, q, "order.lines_added", orderID, &actor, nil, map[string]any{"lines": len(agregados)})
	}()
	return agregados, err
}

// lineasDeEntrega traduce los renglones del pedido a lo que el dominio necesita para razonar sobre
// su entrega. Bloquea las filas: de esto cuelga el cierre automático del pedido, y dos personas
// marcando renglones a la vez podrían dejarlo abierto con todo entregado.
func lineasDeEntrega(ctx context.Context, q *db.Queries, orderID int64) ([]domain.LineaEntrega, error) {
	rows, err := q.ListLinesForDelivery(ctx, orderID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.LineaEntrega, 0, len(rows))
	for _, r := range rows {
		out = append(out, domain.LineaEntrega{
			ID:        r.ID,
			Cantidad:  r.Quantity,
			Entregado: r.DeliveredQty,
			Cancelada: r.CancelledAt.Valid,
		})
	}
	return out, nil
}

// DeliverLine registra que se le dio al cliente `cantidad` de un renglón.
//
// Existe con cantidad —y no como un "listo/no listo"— porque en un pedido grande la comida sale
// por tandas: de cinco alitas salen tres y las otras dos siguen en la freidora. Con un booleano el
// operador tendría que elegir entre mentir y olvidar lo que sí entregó.
func (s *OrdersService) DeliverLine(ctx context.Context, orderID, lineID int64, cantidad decimal.Decimal) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		o, err := q.GetOrderForUpdate(ctx, orderID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if !domain.OrderNotVoided(string(o.Status)) {
			return fmt.Errorf("%w: este pedido ya está cerrado", domain.ErrConflict)
		}

		lineas, err := lineasDeEntrega(ctx, q, orderID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(lineas, func(l domain.LineaEntrega) bool { return l.ID == lineID })
		if i < 0 {
			return domain.ErrNotFound
		}
		if err := domain.ValidarEntrega(lineas[i], cantidad); err != nil {
			return err
		}

		// La base repite el tope que el dominio ya validó: entre leer y escribir cabe otra
		// transacción entregando lo mismo. Si no tocó ninguna fila, eso fue lo que pasó.
		n, err := q.DeliverOrderLine(ctx, db.DeliverOrderLineParams{
			LineID: lineID, OrderID: orderID, Cantidad: cantidad,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: alguien más entregó ese producto mientras tanto", domain.ErrConflict)
		}

		lineas[i].Entregado = lineas[i].Entregado.Add(cantidad)
		if err := cerrarSiYaSeEntregoTodo(ctx, q, orderID, lineas); err != nil {
			return err
		}
		return auditOrder(ctx, q, "order.delivered", orderID, nil, nil, map[string]any{"lineId": lineID, "qty": cantidad})
	})
}

// DeliverAll marca el pedido completo como entregado, que es el caso común y el de un solo tap.
// Marca también sus renglones: si quedaran en desacuerdo, la pantalla mostraría comida pendiente
// de un pedido ya cerrado y nadie sabría cuál de los dos datos creer.
func (s *OrdersService) DeliverAll(ctx context.Context, orderID int64) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		o, err := q.GetOrderForUpdate(ctx, orderID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		// Mismo estado = no-op idempotente, igual que SetStatus: un doble tap en el tablero no
		// puede contestar error sobre un pedido correctamente entregado. Este camino usaba
		// CanTransition a pelo, y `entregada → entregada` es false.
		if string(o.Status) == domain.StatusEntregada {
			return nil
		}
		if !domain.CanTransition(string(o.Status), domain.StatusEntregada) {
			return domain.ErrConflict
		}
		lineas, err := lineasDeEntrega(ctx, q, orderID)
		if err != nil {
			return err
		}
		if err := domain.CanDeliverAll(lineas); err != nil {
			return err
		}
		if err := q.DeliverAllOrderLines(ctx, orderID); err != nil {
			return err
		}
		if err := q.SetOrderStatus(ctx, db.SetOrderStatusParams{ID: orderID, Status: db.OrderStatusEntregada}); err != nil {
			return err
		}
		return auditOrder(ctx, q, "order.delivered", orderID, nil, map[string]any{"status": o.Status}, map[string]any{"status": domain.StatusEntregada})
	})
}

// cerrarSiYaSeEntregoTodo cierra el pedido cuando ya no le falta nada por entregar.
//
// Lo hace el servidor y no el operador: obligarlo a marcar el último renglón y además el pedido
// es pedirle dos veces lo mismo, y la segunda es la que se olvida — el pedido se quedaría abierto
// toda la tarde con la comida ya entregada, y el cierre de caja lo reclamaría al final del turno.
func cerrarSiYaSeEntregoTodo(ctx context.Context, q *db.Queries, orderID int64, lineas []domain.LineaEntrega) error {
	if !domain.TodoEntregado(lineas) {
		return nil
	}
	return q.SetOrderStatus(ctx, db.SetOrderStatusParams{ID: orderID, Status: db.OrderStatusEntregada})
}

// insertOrderWithReference crea el pedido con su referencia (spec 104): lee el código de la sucursal
// con la que va a nacer, genera la referencia con su fecha de negocio y, si el sufijo ya lo tiene
// otro pedido de la empresa, el insert no devuelve fila y se genera otro. Con 31^6 sufijos por
// sucursal y día, cinco choques seguidos no son mala suerte sino un defecto, y se dice así.
//
// Los pedidos nuevos guardan `daily_number = 0`: el número por turno ya no se muestra ni se cuenta.
func insertOrderWithReference(ctx context.Context, q *db.Queries, p db.CreateOrderParams) (db.Order, error) {
	if !p.BusinessDate.Valid {
		// Sin fecha la referencia saldría con «010101» y el check la aceptaría: es un defecto de quien llama.
		return db.Order{}, errors.New("crear un pedido sin fecha de negocio")
	}
	code, err := q.OrderBranchCode(ctx, db.OrderBranchCodeParams{BranchID: p.BranchID, SessionID: p.RegisterSessionID})
	if err != nil {
		return db.Order{}, fmt.Errorf("leer el código de la sucursal del pedido: %w", err)
	}
	p.DailyNumber = 0
	for range 5 {
		ref, err := domain.NewOrderReference(code, p.BusinessDate.Time)
		if err != nil {
			return db.Order{}, fmt.Errorf("la sucursal tiene un código con el que no se arma la referencia (%q): %v", code, err)
		}
		p.Reference = &ref
		o, err := q.CreateOrder(ctx, p)
		if !errors.Is(err, pgx.ErrNoRows) {
			return o, err
		}
	}
	return db.Order{}, errors.New("cinco referencias seguidas chocaron con otras de la empresa")
}

// resolverFolio decide con qué nombre se canta el pedido, sacándolo de la BOLSA del negocio.
//
// La bolsa se agota antes de repetir: mientras quede un nombre del esquema sin salir, el sorteo es
// entre esos. Antes el nombre se calculaba del folio numérico sobre una lista barajada por día, lo
// que reparte bien DENTRO de un día pero no entre días: con 40 pedidos diarios los mismos nombres
// salían una y otra vez y media lista no se usaba nunca.
//
// Gana el que propuso la pantalla —es el que el operador lleva viendo desde que abrió la cuenta y
// el que ya le dijo al cliente—, pero solo si SIGUE en la bolsa y libre hoy. Honrar uno ya
// consumido lo repetiría antes de agotar la vuelta, que es justo lo que esta bolsa viene a evitar;
// la pantalla pide su lista al servidor y la refresca con cada venta, así que ese caso es una
// carrera entre dos cajas, no lo normal.
//
// LOS DOS CAMINOS SE VERIFICAN CONTRA LO YA USADO HOY, y el que faltaba costó caro: el pedido 24 de
// un día tumbaba la venta con un 500 por un choque del índice único de nombres, y el operador se
// quedaba sin poder cobrar hasta el día siguiente — un choque de NOMBRE impidiendo una venta,
// cuando el nombre existe para cantar el pedido, no para autorizarlo.
func resolverFolio(ctx context.Context, q *db.Queries, cmd CreateOrderCmd, sessionID *int64, day pgtype.Date) (string, error) {
	// Dos ventas del mismo turno no eligen nombre a la vez (spec 104: antes lo serializaba el contador
	// del número por turno). Lo llaman crear (con el turno ya tomado `for share`) y pasar renglones
	// (con el pedido de origen bloqueado); en los dos va al final, sin otro candado después que pueda
	// cruzarse. Sin turno (spec 108) el candado es el de los pedidos sin turno de la sucursal.
	if sessionID != nil {
		if err := q.LockSessionFolioNames(ctx, *sessionID); err != nil {
			return "", err
		}
	} else if err := q.LockShiftlessFolioNames(ctx); err != nil {
		return "", err
	}
	usados, err := usedFolioNames(ctx, q, sessionID, day)
	if err != nil {
		return "", err
	}
	esquema, err := esquemaDeFolio(ctx, q)
	if err != nil {
		return "", err
	}
	marcar := func(nombre string) error {
		return q.MarcarFolioConsumido(ctx, db.MarcarFolioConsumidoParams{
			Scheme: db.FolioScheme(esquema), Name: nombre,
		})
	}

	// El nombre que amarró una cuenta en captura (D-2) gana siempre: el cliente ya lo oyó. Se acepta
	// aunque esté fuera de la bolsa —lo sacó esa misma cuenta— y se vuelve a marcar por si la bolsa
	// se vació entretanto. Si el turno ya lo cantó (la cuenta cruzó un cierre de turno), cambia de
	// número y no de animal.
	//
	// Puede venir ya numerado («Persa 2»): la cuenta nació después de que el turno pasó del largo de
	// la lista. Se marca su animal, y si el turno ya cantó ese mismo nombre se numera el animal, no el
	// nombre («Persa 3», nunca «Persa 2 2»).
	if bound := domain.BoundFolio(cmd.BoundFolioName); bound != "" {
		animal := domain.FolioAnimal(bound)
		if err := marcar(animal); err != nil {
			return "", err
		}
		if !contiene(usados, bound) {
			return bound, nil
		}
		if libre := domain.SiguienteFolioLibre(animal, usados); libre != "" {
			return libre, nil
		}
		return "", fmt.Errorf("%w: se acabaron los nombres del día", domain.ErrConflict)
	}

	lista := domain.NombresDelEsquema(esquema)
	consumidos, err := q.FolioNamesConsumidos(ctx, db.FolioScheme(esquema))
	if err != nil {
		return "", err
	}
	// Los nombres de las cuentas vivas se leen AQUÍ, dentro de la transacción que crea el pedido, y
	// no antes: la ventana con una cuenta que nace a la vez queda en milisegundos. Sin excluirlos, un
	// pedido creado por otro camino (pasar productos, la API) se llevaría el nombre que ya se le dijo
	// a un cliente al empezar su cuenta.
	vivos, err := q.ListLiveDraftNames(ctx)
	if err != nil {
		return "", err
	}
	opciones, vaciar := domain.AvailableNames(lista, consumidos, usados, vivos)

	if base := domain.SanitizarFolio(cmd.FolioName); base != "" && contiene(opciones, base) && !contiene(consumidos, base) && !contiene(usados, base) {
		return base, marcar(base)
	}
	if len(opciones) == 0 {
		// Todo nombre está vivo en una cuenta: no puede pasar con 88 nombres y la operación de un
		// local, pero un pedido sin nombre se queda sin con qué cantarse y el 500 crudo no dice nada.
		return "", fmt.Errorf("%w: no hay nombres con qué nombrar el pedido", domain.ErrConflict)
	}
	nombre := opciones[rand.IntN(len(opciones))] //nolint:gosec // G404: el nombre de un pedido se canta en voz alta; no es secreto
	if vaciar {
		if err := q.VaciarBolsaDeFolios(ctx, db.FolioScheme(esquema)); err != nil {
			return "", err
		}
	}
	if err := marcar(nombre); err != nil {
		return "", err
	}
	// El sufijo numerado es la ÚLTIMA red, y solo entra cuando el día ya pasó del largo de la lista:
	// ahí todo lo disponible ya se cantó hoy y "Persa 2" es mejor que "#187".
	// Contra los vivos también: una cuenta nacida con el turno ya pasado de la lista lleva su número
	// («Persa 2»), y numerar sin verla le daría ese mismo nombre a este pedido.
	libre := domain.SiguienteFolioLibre(nombre, append(append([]string(nil), usados...), vivos...))
	if libre == "" {
		return "", fmt.Errorf("%w: se acabaron los nombres del día", domain.ErrConflict)
	}
	return libre, nil
}

// NombresDisponibles devuelve los nombres que la pantalla puede proponer al abrir una cuenta.
//
// Sale del MISMO predicado del que sortea el servidor al crear el pedido (domain.DisponiblesDeLaBolsa):
// con dos listas, la pantalla propondría nombres que el servidor descarta y el operador vería
// cambiar el que ya le dijo al cliente. Consultarla no consume nada.
//
// El alcance es el TURNO, el mismo del que sale el nombre al crear el pedido. Sin turno abierto, los
// pedidos sin turno que la siguiente apertura reclamará (spec 108).
func (s *OrdersService) NombresDisponibles(ctx context.Context) ([]string, error) {
	q := s.store.QC(ctx)
	sessionID, err := openPrimarySessionID(ctx, q)
	if err != nil {
		return nil, err
	}
	usados, err := usedFolioNames(ctx, q, sessionID, s.today(ctx))
	if err != nil {
		return nil, err
	}
	esquema, err := esquemaDeFolio(ctx, q)
	if err != nil {
		return nil, err
	}
	consumidos, err := q.FolioNamesConsumidos(ctx, db.FolioScheme(esquema))
	if err != nil {
		return nil, err
	}
	// Sin los nombres de las cuentas vivas: es el mismo predicado con el que reparte el servidor.
	vivos, err := q.ListLiveDraftNames(ctx)
	if err != nil {
		return nil, err
	}
	disponibles, _ := domain.AvailableNames(domain.NombresDelEsquema(esquema), consumidos, usados, vivos)
	return disponibles, nil
}

// esquemaDeFolio lee con qué se nombran los pedidos del negocio.
//
// Sin fila de ajustes cae al default del DOMINIO —razas— y nunca a la otra lista: un negocio recién
// creado tiene que nombrar igual que uno con su fila puesta, o la pantalla mostraría un esquema y el
// ticket saldría con el otro. Un valor que no se entiende se trata igual y no se propaga.
func esquemaDeFolio(ctx context.Context, q *db.Queries) (domain.EsquemaDeFolio, error) {
	e, err := q.FolioSchemeDelNegocio(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.EsquemaPorDefecto, nil
	}
	if err != nil {
		return "", err
	}
	if !domain.EsquemaValido(string(e)) {
		return domain.EsquemaPorDefecto, nil
	}
	return domain.EsquemaDeFolio(e), nil
}

// usedFolioNames devuelve los nombres ya cantados en el turno o, sin turno (spec 108), los de los
// pedidos sin turno de la sucursal que la siguiente apertura va a reclamar. Si la empresa cobra sin
// abrir caja (spec 110) no hay apertura ni cierre que acote el periodo: el día de negocio `day` (el
// del pedido que se nombra) hace de turno.
func usedFolioNames(ctx context.Context, q *db.Queries, sessionID *int64, day pgtype.Date) ([]string, error) {
	if sessionID != nil {
		return folioNamesUsedInSession(ctx, q, *sessionID)
	}
	off, err := q.GetChargeWithoutRegister(ctx)
	if err != nil {
		return nil, err
	}
	if off {
		return q.FolioNamesUsedOnBusinessDay(ctx, day)
	}
	return q.FolioNamesUsedWithoutShift(ctx)
}

// takenWithoutRegister dice si lo que nace sin turno nace «sin caja» (spec 110): la empresa cobra sin
// abrir caja, así que ningún turno lo va a reclamar. Con turno, nunca.
func takenWithoutRegister(ctx context.Context, q *db.Queries, sessionID *int64) (bool, error) {
	if sessionID != nil {
		return false, nil
	}
	return q.GetChargeWithoutRegister(ctx)
}

// openPrimarySessionID devuelve el turno abierto de la caja principal, o nil con la caja cerrada.
func openPrimarySessionID(ctx context.Context, q *db.Queries) (*int64, error) {
	sess, err := q.GetOpenPrimarySession(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sess.ID, nil
}

// saleSessionInTx decide en qué turno nace un pedido, DENTRO de su transacción (spec 108).
//
// Con turno abierto, lo toma `for share` como el cobro: un cierre que corre a la vez espera, y el
// pedido nunca cae en un turno ya cerrado. Sin turno, toma la caja principal `for share` y vuelve a
// leer: la apertura toma esa fila `for update`, así que o confirmó primero y el pedido ve su turno, o
// espera y reclama el pedido al abrir. Devuelve nil si la caja sigue cerrada.
//
// Si la caja principal cambia mientras se espera (spec 049), la fila deja de cumplir el `where` y no
// vuelve: se reintenta una vez y, si sigue sin caja principal activa, se rechaza en vez de crear sin
// candado (lo mismo que antes respondía crear sin caja principal: no hay caja).
func saleSessionInTx(ctx context.Context, q *db.Queries) (*int64, error) {
	for range 2 {
		if sess, err := q.LockOpenPrimarySession(ctx); err == nil {
			return &sess.ID, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if _, err := q.LockPrimaryRegisterForShare(ctx); errors.Is(err, pgx.ErrNoRows) {
			continue
		} else if err != nil {
			return nil, err
		}
		sess, err := q.LockOpenPrimarySession(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &sess.ID, nil
	}
	return nil, domain.ErrNoOpenRegister
}

// chargeRegister es dónde cae un cobro: el turno abierto de la caja principal o, si la empresa cobra
// sin abrir caja (spec 110), ninguno; la caja es la principal de la sucursal en los dos casos.
type chargeRegister struct {
	sessionID  *int64
	registerID int64
}

// chargeRegisterInTx decide el turno de un cobro DENTRO de su transacción. El turno se lee y se BLOQUEA
// aquí: leerlo fuera dejaba caber un cierre de turno completo entre la lectura y el insert, y ese
// pago quedaba huérfano de los dos arqueos.
//
// Sin turno, el ajuste se toma `for share`: apagarlo espera a este cobro, y una apertura que llegue
// después ya no convive con un pago sin turno nuevo. Apagado, como siempre: ErrNoOpenRegister.
func chargeRegisterInTx(ctx context.Context, q *db.Queries) (chargeRegister, error) {
	sess, err := q.LockOpenPrimarySession(ctx)
	if err == nil {
		return chargeRegister{sessionID: &sess.ID, registerID: sess.RegisterID}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return chargeRegister{}, err
	}
	off, err := q.LockChargeWithoutRegister(ctx)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !off) {
		return chargeRegister{}, domain.ErrNoOpenRegister
	}
	if err != nil {
		return chargeRegister{}, err
	}
	regID, err := q.LockPrimaryRegisterForShare(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return chargeRegister{}, domain.ErrNoOpenRegister // sin caja principal activa en la sucursal
	}
	if err != nil {
		return chargeRegister{}, err
	}
	return chargeRegister{registerID: regID}, nil
}

// folioNamesUsedInSession devuelve los nombres ya cantados en el turno, sin los nulos de antes de 0046.
func folioNamesUsedInSession(ctx context.Context, q *db.Queries, sessionID int64) ([]string, error) {
	usados, err := q.FolioNamesUsedInSession(ctx, &sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(usados))
	for _, u := range usados {
		if u != nil {
			out = append(out, *u)
		}
	}
	return out, nil
}

func contiene(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// lineasDelTablero trae los renglones de TODOS los pedidos activos en dos consultas y los agrupa.
//
// Dos consultas y no una por tarjeta: el tablero se refresca solo cada diez segundos, así que
// pedir el detalle pedido por pedido serían N peticiones cada diez segundos en la pantalla que la
// cocina deja abierta todo el turno.
func (s *OrdersService) lineasDelTablero(ctx context.Context) (map[int64][]BoardLine, error) {
	q := s.store.QC(ctx)
	filas, err := q.ListLinesOfActiveOrders(ctx)
	if err != nil {
		return nil, err
	}
	mods, err := q.ListModifiersOfActiveOrders(ctx)
	if err != nil {
		return nil, err
	}
	porLinea := map[int64][]string{}
	for _, m := range mods {
		nombre := m.OptionName
		// La cantidad solo se dice cuando repite: "Ranch" y no "1× Ranch", que es ruido en una
		// tarjeta que se lee de un vistazo.
		if m.Quantity > 1 {
			nombre = fmt.Sprintf("%d× %s", m.Quantity, m.OptionName)
		}
		porLinea[m.OrderLineID] = append(porLinea[m.OrderLineID], nombre)
	}
	ids := make([]int64, 0, len(filas))
	for _, l := range filas {
		ids = append(ids, l.OrderID)
	}
	pagadas, err := q.ListPaidQtyForOrders(ctx, ids)
	if err != nil {
		return nil, err
	}
	paidQty := make(map[int64]decimal.Decimal, len(pagadas))
	for _, p := range pagadas {
		paidQty[p.OrderLineID] = p.PaidQty
	}
	porPedido := map[int64][]BoardLine{}
	for _, l := range filas {
		porPedido[l.OrderID] = append(porPedido[l.OrderID], BoardLine{
			ID: l.ID, Name: l.ProductName, Qty: l.Quantity, Delivered: l.DeliveredQty,
			Notes: derefStr(l.Notes), Modifiers: porLinea[l.ID], Allergy: derefStr(l.Allergy),
			EnviadoACocina: l.EnviadoACocina, PaidQty: paidQty[l.ID],
		})
	}
	return porPedido, nil
}

// ChargeCmd es un cobro sobre un pedido que ya existe.
type ChargeCmd struct {
	OrderID  int64
	MethodID int16
	Amount   decimal.Decimal
	Tip      decimal.Decimal
	// ClientUUID identifica ESTE cobro, no el pedido. Es lo que vuelve inocuo el reenvío de un pago
	// que ya entró — el que la pantalla manda cuando la tableta no pintó la respuesta y el operador
	// volvió a tocar. Sin él, dividir la cuenta se come el dinero de un comensal: dos mitades de
	// $250 son indistinguibles entre sí, así que la segunda llamada pasa todas las validaciones y
	// deja el pedido saldado con una sola mitad cobrada. Ver la migración 0057.
	//
	// Cero significa "sin llave": el cobro se registra, sin la red. Es lo que hacen las pruebas
	// viejas y cualquier cliente que no la mande.
	ClientUUID uuid.UUID
	Reference  *string
	ActorID    int64
	// Lines, AllRemaining y Split son las otras formas de cobrar (spec 027), excluyentes entre sí y
	// con Amount: con cualquiera de ellas el monto lo calcula el servidor y Amount va en cero.
	Lines        []domain.SelectedPieces
	AllRemaining bool
	Split        *ChargeSplit
	// TerminalID: la terminal de un cobro con tarjeta (spec 032). Nil = la única de
	// la sucursal; con varias y sin ninguna, el cobro se rechaza.
	TerminalID *int64
}

// ChargeSplit es la parte de una cuenta repartida entre personas.
type ChargeSplit struct {
	Part int `json:"part"`
	Of   int `json:"of"`
}

// ChargeResult es lo que queda del pedido después de cobrar.
//
// El cobro respondía `{"ok":true}` y la pantalla se quedaba restando por su cuenta para saber
// cuánto faltaba todavía — con la cuenta dividida, una vez por comensal. Dos implementaciones de la
// misma cifra es de donde salieron el $2,141 contra $1,928 de la barra: aquí la cifra sale del
// mismo lugar que la calcula, y la pantalla la pinta.
type ChargeResult struct {
	Outstanding decimal.Decimal `json:"outstanding"`
	Paid        bool            `json:"paid"`
	// YaEstaba dice que este cobro ya se había registrado y esta llamada no movió dinero. La
	// pantalla lo necesita para no volver a sumar la propina ni cantar un cobro que no ocurrió.
	YaEstaba bool `json:"yaEstaba"`
	// PaymentID y Number identifican el pago, y Amount es lo que se cobró: con productos o por
	// partes lo calcula el servidor, y la pantalla refresca el botón y «Falta» con esta cifra.
	PaymentID int64           `json:"paymentId"`
	Number    int             `json:"number"`
	Amount    decimal.Decimal `json:"amount"`
}

// Charge cobra un pedido que se mandó a cocina sin cobrar.
//
// Existía el hueco al revés: el tablero marcaba "POR COBRAR" y no había forma de saldarlo — el
// único lugar del sistema que registraba un pago de pedido era la creación. El operador veía la
// deuda y su única salida era levantar un pedido nuevo con los mismos productos, que descuenta el
// inventario dos veces y reporta una venta que no ocurrió.
//
// El pago entra en el turno ABIERTO AHORA, no en el del pedido: el dinero cae en el cajón de hoy,
// y meterlo en un arqueo ya firmado dejaría ese turno cuadrando contra efectivo que no estaba.
func (s *OrdersService) Charge(ctx context.Context, cmd ChargeCmd) (*ChargeResult, error) {
	shape, err := domain.ChargeShapeOf(!cmd.Amount.IsZero(), len(cmd.Lines) > 0, cmd.AllRemaining, cmd.Split != nil)
	if err != nil {
		return nil, err
	}
	// Antes de cualquier aritmética, también la de la huella de un reenvío (sameChargeShape): una
	// cantidad con exponente absurdo calcula 10^|exp| y tira la API.
	if err := validSelection(cmd.Lines); err != nil {
		return nil, err
	}
	if shape == domain.ShapeAmount {
		// Antes de redondear: $0.005 se redondeaba a $0.01 y entraba como pago (spec 029).
		if err := domain.ValidChargeAmount(cmd.Amount); err != nil {
			return nil, err
		}
	}
	if shape == domain.ShapeAmount && !domain.ValidMoney(domain.Round2(cmd.Amount), false) {
		return nil, domain.ErrValidation
	}
	if !domain.ValidMoney(domain.Round2(cmd.Tip), true) {
		return nil, domain.ErrValidation
	}
	var res ChargeResult
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		// FOR UPDATE: entre leer lo cobrado y escribir el pago cabe otro cajero haciendo lo mismo,
		// y sin el lock los dos verían el pedido a cero y registrarían el total completo cada uno.
		// Con la cuenta dividida es además lo que impide que dos tabletas cubran la misma pieza.
		row, err := q.GetOrderForCharge(ctx, cmd.OrderID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		// Lo que faltaba ya se dio por perdido: cobrarlo ahora lo contaría como cobrado Y como perdido.
		if row.WrittenOffAmount.IsPositive() {
			return domain.ErrWrittenOffNoCharge
		}
		o := chargeOrderFrom(row.ID, string(row.Status), row.DeliveryPlatformID, row.Subtotal, row.DiscountTotal,
			row.DeliveryFee, row.Total, row.RegisterSessionID != nil, row.SessionStatus)
		sumas, err := q.SumOrderPayments(ctx, cmd.OrderID)
		if err != nil {
			return err
		}
		pagado := sumas.Pagado
		// La llave se consulta ANTES de validar, y ese orden importa: al reenviar el ÚLTIMO pago de
		// una división el pedido ya está saldado, así que ValidarCobro lo rechazaría con
		// ErrPedidoYaPagado y la pantalla cantaría un fallo sobre dinero que sí entró. Un reenvío
		// no es un error: es una llamada que no tiene nada que hacer.
		//
		// Y va antes que la caja abierta: un cobro que YA entró se tiene que poder reconocer aunque
		// entretanto se haya cerrado el turno. Contestar "no hay caja abierta" sobre un pago que sí
		// está registrado manda al operador a borrar el renglón y rehacerlo con llave nueva, que es
		// exactamente el cobro doble que esta llave existe para impedir.
		if cmd.ClientUUID != uuid.Nil() {
			// Una llave de un pago devuelto no lo revive: reenviarla volvería a cobrar justo lo que
			// se acaba de devolver.
			if _, err := q.GetPaymentVoidByClientUUID(ctx, &cmd.ClientUUID); err == nil {
				return domain.ErrPaymentVoidedKey
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			ya, err := q.GetOrderPaymentShapeByClientUUID(ctx, &cmd.ClientUUID)
			switch {
			case err == nil && ya.OrderID == cmd.OrderID:
				// Mismo pedido, MISMA carga: es el reenvío de una llamada que ya entró.
				//
				// Si la carga cambió no es un reintento. El caso real: el pago se commiteó, la
				// respuesta se perdió, y el operador —"la terminal no jaló, me paga en efectivo"—
				// cambia el método y vuelve a tocar. Darlo por hecho deja la pantalla cantando
				// cobrado, los billetes en el cajón, y el corte esperando la tarjeta que nunca llegó
				// sin esperar el efectivo que sí está: descuadre en los dos métodos a la vez.
				if ya.PaymentMethodID != cmd.MethodID || !ya.TipAmount.Equal(domain.Round2(cmd.Tip)) ||
					(shape == domain.ShapeAmount && !ya.Amount.Equal(domain.Round2(cmd.Amount))) {
					return fmt.Errorf("%w: ese cobro ya se registró con otro método o monto", domain.ErrConflict)
				}
				if !sameChargeShape(shape, cmd, ya.Covered, ya.SplitPart, ya.SplitOf) {
					return domain.ErrChargeKeyMismatch
				}
				res = ChargeResult{
					Outstanding: domain.PorCobrar(o.Total, pagado),
					Paid:        domain.PedidoSaldado(pagado, o.Total),
					YaEstaba:    true,
					PaymentID:   ya.ID, Number: int(deref16(ya.PaymentNumber)), Amount: ya.Amount,
				}
				return nil
			case err == nil:
				// La misma llave sobre OTRO pedido no es un reintento: es un cobro mal dirigido, y
				// darlo por hecho se saltaría un cobro de verdad.
				return fmt.Errorf("%w: ese cobro ya se registró en otro pedido", domain.ErrConflict)
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		// La caja se lee y se BLOQUEA dentro de la transacción. Leerla fuera dejaba caber un cierre
		// de turno completo entre la lectura y el insert, y ese pago quedaba huérfano de los dos
		// arqueos: el cerrado ya persistió su esperado y el nuevo filtra los pagos por su sesión.
		reg, err := chargeRegisterInTx(ctx, q)
		if err != nil {
			return err
		}
		// Un pedido de mostrador tomado sin caja que la apertura no alcanzó (más viejo que el último
		// cierre, la caja principal cambió) entra al turno de su pago (spec 108): si no, el dinero caería
		// en este corte y la venta en ninguno. Con el turno ya tomado, un cierre no se cruza.
		switch {
		case reg.sessionID != nil && row.RegisterSessionID == nil:
			if _, err := q.ClaimCounterOrder(ctx, db.ClaimCounterOrderParams{SessionID: reg.sessionID, ID: row.ID}); err != nil {
				return err
			}
		case reg.sessionID == nil:
			// Cobrado sin abrir caja (spec 110): el pedido queda fuera de todo corte, también si se
			// tomó antes de encender el ajuste. Ninguna apertura ni cobro posterior lo reclama. Un
			// pedido de un turno ya cerrado (una deuda) no se mueve: su venta sigue en su corte y este
			// cobro en ninguno, como el de una deuda cobrada en otro turno cuenta en el turno del pago.
			if err := q.MarkOrderWithoutRegister(ctx, row.ID); err != nil {
				return err
			}
		}
		amount, covered, err := chargeAmount(ctx, q, o, pagado, shape, cmd.Amount, cmd.Lines, cmd.Split)
		if err != nil {
			return err
		}
		if err := domain.ValidarCobro(o.Status, o.Total, pagado, amount); err != nil {
			return err
		}
		// La propina se topa contra la cuenta, POR PAGO y no acumulada.
		//
		// El tope existe para atrapar el dedo gordo —un pedido de $250 aceptaba $9,999 de propina, que
		// entra al esperado del cajón y cierra el turno con ese faltante—, y un dedo gordo es UNA
		// cifra absurda, no la suma de varias plausibles. Acumular bloqueaba un caso cotidiano: una
		// cuenta de $60 que pagan dos amigos y cada uno le deja $40 al repartidor. El segundo rebotaba
		// con el dinero del cliente ya en la mano, que es justo lo que este tope no debe provocar.
		if err := domain.ValidarPropina(o.Total, domain.Round2(cmd.Tip)); err != nil {
			return err
		}
		if err := domain.ValidarPropinaDeCanal(o.PlatformID, domain.Round2(cmd.Tip)); err != nil {
			return err
		}
		// El método se resuelve BAJO RLS y contra la plataforma del pedido, igual que al crearlo:
		// un método de otra empresa entraría por la llave foránea (sus chequeos saltan RLS) y el
		// pago desaparecería del corte, dejando un faltante por el monto exacto sin explicación.
		m, err := q.GetPaymentMethod(ctx, cmd.MethodID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if !m.IsActive {
			return domain.ErrMetodoInactivo
		}
		if !domain.MetodoCorrespondeALaPlataforma(m.DeliveryPlatformID, o.PlatformID) {
			return domain.ErrPaymentMethodPlatform
		}
		// La terminal se resuelve antes de escribir: un cobro con tarjeta sin terminal no entra.
		var terminal *db.ActiveTerminalsOfRegisterBranchRow
		if m.Kind == db.PaymentKindTarjeta {
			t, err := resolveTerminal(ctx, q, reg.registerID, cmd.TerminalID)
			if err != nil {
				return err
			}
			terminal = &t
		}
		// El número cuenta los pagos vivos y los devueltos, viejos sin número incluidos: el que se
		// imprime en el ticket no se repite aunque un pago se devuelva.
		n, err := q.CountOrderPaymentsForNumber(ctx, cmd.OrderID)
		if err != nil {
			return err
		}
		number := int16(n + 1)
		var part, of *int16
		if cmd.Split != nil {
			p, f := int16(cmd.Split.Part), int16(cmd.Split.Of)
			part, of = &p, &f
		}
		paymentID, err := q.CreateOrderPaymentNumbered(ctx, db.CreateOrderPaymentNumberedParams{
			OrderID:           cmd.OrderID,
			PaymentMethodID:   cmd.MethodID,
			Amount:            amount,
			TipAmount:         domain.Round2(cmd.Tip),
			RegisterSessionID: reg.sessionID,
			ReceivedBy:        &cmd.ActorID,
			Reference:         cmd.Reference,
			ClientUuid:        llaveDeCobro(cmd.ClientUUID),
			PaymentNumber:     &number,
			SplitPart:         part,
			SplitOf:           of,
			// El día del COBRO, no el del pedido (spec 031): un pedido de ayer cobrado hoy es dinero
			// de hoy en Ventas por método, igual que en el corte de hoy.
			BusinessDate: pgtype.Date{Time: domain.BusinessDate(s.now(), s.location(ctx)), Valid: true},
		})
		if err != nil {
			return err
		}
		if terminal != nil {
			if err := q.SetPaymentTerminal(ctx, db.SetPaymentTerminalParams{ID: paymentID, CardTerminalID: &terminal.ID, CardTerminalName: &terminal.Name}); err != nil {
				return err
			}
		}
		for _, c := range covered {
			if err := q.CreateOrderPaymentLine(ctx, db.CreateOrderPaymentLineParams{
				OrderPaymentID: paymentID, OrderLineID: c.LineID, Qty: c.Qty, Amount: c.Amount,
			}); err != nil {
				return err
			}
		}
		yaPagado := pagado.Add(amount)
		res = ChargeResult{
			Outstanding: domain.PorCobrar(o.Total, yaPagado),
			Paid:        domain.PedidoSaldado(yaPagado, o.Total),
			PaymentID:   paymentID, Number: int(number), Amount: amount,
		}
		if err := auditOrder(ctx, q, "payment.charged", cmd.OrderID, &cmd.ActorID, map[string]any{"paid": pagado},
			map[string]any{"paymentId": paymentID, "methodId": cmd.MethodID, "amount": amount, "tip": cmd.Tip,
				"terminalId": cmd.TerminalID, "reference": cmd.Reference, "paid": yaPagado}); err != nil {
			return err
		}

		// El pedido que no pasa por cocina y queda SALDADO se cierra aquí mismo.
		//
		// Antes nacía entregado, porque crear y cobrar eran una sola llamada. Al separarlos —que es
		// lo que obliga a que cocina vea todo— esa regla se quedó sin dónde correr, y una embotellada
		// del mostrador se habría quedado abierta para siempre en la barra: el operador tendría que
		// entregarla a mano en la venta más frecuente del día. La regla no se perdió, se movió al
		// momento en que ahora ocurre.
		//
		// Las dos condiciones siguen siendo necesarias: cerrar algo que cocina tiene que preparar lo
		// borraría del tablero antes de hacerlo, y cerrar algo sin saldar escondería el faltante
		// hasta el corte.
		if !domain.PagosCubren(yaPagado, o.Total) {
			return nil
		}
		necesita, err := q.PedidoNecesitaPreparacion(ctx, cmd.OrderID)
		if err != nil {
			return err
		}
		if necesita || !domain.CanTransition(o.Status, domain.StatusEntregada) {
			return nil
		}
		if err := q.DeliverAllOrderLines(ctx, cmd.OrderID); err != nil {
			return err
		}
		return q.SetOrderStatus(ctx, db.SetOrderStatusParams{
			ID: cmd.OrderID, Status: db.OrderStatusEntregada,
		})
	})
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// QuoteCmd es una selección sin cobrarla: las mismas formas de Charge salvo el monto tecleado.
type QuoteCmd struct {
	OrderID      int64
	Lines        []domain.SelectedPieces
	AllRemaining bool
	Split        *ChargeSplit
}

// QuoteResult es lo que /pay cobraría con esa selección, y lo que faltaría después.
type QuoteResult struct {
	Amount           decimal.Decimal   `json:"amount"`
	Lines            []PaymentLineView `json:"lines"`
	OutstandingAfter decimal.Decimal   `json:"outstandingAfter"`
}

// Quote dice cuánto se cobraría por una selección, sin cobrarla y sin escribir nada.
//
// Existe para que la pantalla muestre el monto antes de cobrar SIN calcularlo ella: si lo
// calculara, habría dos reglas de dinero y tarde o temprano dirían cosas distintas con el cliente
// enfrente. Usa la misma función que Charge. Es una cotización, no una reserva: lee sin candado y
// /pay recalcula siempre, así que si otra tableta cobró entre medias, /pay cobra lo de ese momento.
func (s *OrdersService) Quote(ctx context.Context, cmd QuoteCmd) (*QuoteResult, error) {
	shape, err := domain.ChargeShapeOf(false, len(cmd.Lines) > 0, cmd.AllRemaining, cmd.Split != nil)
	if err != nil {
		return nil, err
	}
	if err := validSelection(cmd.Lines); err != nil {
		return nil, err
	}
	q := s.store.QC(ctx)
	row, err := q.GetOrderForQuote(ctx, cmd.OrderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	o := chargeOrderFrom(row.ID, string(row.Status), row.DeliveryPlatformID, row.Subtotal, row.DiscountTotal,
		row.DeliveryFee, row.Total, row.RegisterSessionID != nil, row.SessionStatus)
	sumas, err := q.SumOrderPayments(ctx, cmd.OrderID)
	if err != nil {
		return nil, err
	}
	amount, covered, err := chargeAmount(ctx, q, o, sumas.Pagado, shape, decimal.Zero, cmd.Lines, cmd.Split)
	if err != nil {
		return nil, err
	}
	if err := domain.ValidarCobro(o.Status, o.Total, sumas.Pagado, amount); err != nil {
		return nil, err
	}
	lines := make([]PaymentLineView, len(covered))
	for i, c := range covered {
		lines[i] = PaymentLineView{LineID: c.LineID, Qty: c.Qty, Amount: c.Amount}
	}
	return &QuoteResult{Amount: amount, Lines: lines, OutstandingAfter: domain.PorCobrar(o.Total, sumas.Pagado.Add(amount))}, nil
}

// validSelection rechaza una selección con cantidades que no son piezas (ver domain.ValidPieces).
func validSelection(sel []domain.SelectedPieces) error {
	for _, l := range sel {
		if !domain.ValidPieces(l.Qty) {
			return domain.ErrEmptySelection
		}
	}
	return nil
}

// chargeOrder es el pedido como lo necesita el cálculo de un cobro.
type chargeOrder struct {
	ID         int64
	Status     string
	PlatformID *int16
	Subtotal   decimal.Decimal
	Discount   decimal.Decimal
	Shipping   decimal.Decimal
	Total      decimal.Decimal
	// ShiftOpen dice si el pedido se cobra en el turno abierto: su turno sigue vivo
	// (domain.OrderShiftLive), o es de mostrador sin turno, que el cobro reclama (spec 108). La misma
	// regla en /quote y en /pay: si no, la cotización rechazaría lo que el cobro sí cobra.
	ShiftOpen bool
}

func chargeOrderFrom(id int64, status string, platform *int16, subtotal, discount, shipping, total decimal.Decimal, hasSession bool, session string) chargeOrder {
	return chargeOrder{ID: id, Status: status, PlatformID: platform, Subtotal: subtotal, Discount: discount,
		Shipping: shipping, Total: total, ShiftOpen: domain.OrderShiftLive(hasSession, session, status) || (!hasSession && platform == nil)}
}

// chargeAmount decide cuánto se cobra y qué cubre, para Charge y para Quote: una sola regla.
//
// Por monto, lo tecleado y sin cobertura. Por partes, la parte sobre lo que falta ahora. Por
// productos o «todo lo que falta», domain.SelectionAmount con las piezas que ya cubren pagos vivos.
// Las tres formas nuevas no aplican a un pedido de plataforma (lo cobró la plataforma entero) ni a
// uno de un turno cerrado (su dinero ya se arqueó).
func chargeAmount(ctx context.Context, q *db.Queries, o chargeOrder, paid decimal.Decimal, shape domain.ChargeShape,
	typed decimal.Decimal, sel []domain.SelectedPieces, split *ChargeSplit,
) (decimal.Decimal, []domain.CoveredLine, error) {
	if shape == domain.ShapeAmount {
		return domain.Round2(typed), nil, nil
	}
	if o.Status == domain.StatusCancelada || o.Status == domain.StatusReembolsada {
		return decimal.Zero, nil, fmt.Errorf("%w (%s)", domain.ErrPedidoNoCobrable, o.Status)
	}
	if o.PlatformID != nil {
		return decimal.Zero, nil, domain.ErrPlatformChargeByAmount
	}
	if !o.ShiftOpen {
		return decimal.Zero, nil, domain.ErrOrderFromClosedShift
	}
	outstanding := domain.PorCobrar(o.Total, paid)
	if shape == domain.ShapeSplit {
		of := int16(split.Of)
		charged, err := q.ListChargedSplitParts(ctx, db.ListChargedSplitPartsParams{OrderID: o.ID, SplitOf: &of})
		if err != nil {
			return decimal.Zero, nil, err
		}
		parts := make([]int, len(charged))
		for i, c := range charged {
			parts[i] = int(c)
		}
		amount, err := domain.SplitPartAmount(outstanding, split.Part, split.Of, parts)
		return amount, nil, err
	}
	rows, err := q.ListLinesForSelection(ctx, o.ID)
	if err != nil {
		return decimal.Zero, nil, err
	}
	lines := make([]domain.SelectionLine, len(rows))
	for i, r := range rows {
		lines[i] = domain.SelectionLine{LineID: r.ID, Qty: r.Quantity, UnitPrice: r.UnitPrice.Add(r.ModifiersTotal), CoveredQty: r.CoveredQty}
	}
	cover, err := q.ListOrderPaymentCoverage(ctx, o.ID)
	if err != nil {
		return decimal.Zero, nil, err
	}
	coveredMoney := decimal.Zero
	for _, c := range cover {
		coveredMoney = coveredMoney.Add(c.Amount)
	}
	res, err := domain.SelectionAmount(domain.SelectionInput{
		Lines: lines, Selection: sel, AllRemaining: shape == domain.ShapeAllRemaining,
		Discount: o.Discount, Subtotal: o.Subtotal, Shipping: o.Shipping, Outstanding: outstanding,
		PaidWithoutProducts: decimal.Max(decimal.Zero, paid.Sub(coveredMoney)),
	})
	if err != nil {
		return decimal.Zero, nil, err
	}
	return res.Amount, res.Lines, nil
}

// sameChargeShape dice si un reenvío con la misma llave pide lo mismo que el pago que ya entró.
// Con productos compara la selección; por partes, la parte; «todo lo que falta» cubre lo que
// faltaba entonces, así que solo exige que no fuera por partes.
func sameChargeShape(shape domain.ChargeShape, cmd ChargeCmd, covered string, part, of *int16) bool {
	wasSplit := part != nil
	switch shape {
	case domain.ShapeLines:
		return !wasSplit && covered == domain.CoverageKey(cmd.Lines)
	case domain.ShapeSplit:
		return wasSplit && int(*part) == cmd.Split.Part && int(deref16(of)) == cmd.Split.Of
	case domain.ShapeAllRemaining:
		return !wasSplit
	default:
		return !wasSplit && covered == ""
	}
}

// llaveDeCobro traduce "sin llave" al NULL de la columna: el índice único es PARCIAL, así que un
// NULL no compite con nadie y el cobro sin llave se registra como siempre.
func llaveDeCobro(u uuid.UUID) *uuid.UUID {
	if u == uuid.Nil() {
		return nil
	}
	return &u
}

// sellable dice si el producto se puede poner en este pedido: activo y, si es de mostrador, no
// apagado para Mostrador (spec 092). Un pedido de plataforma no mira el lugar de venta: la
// plataforma ya lo vendió.
func sellable(p db.GetPricedProductsRow, platformID *int16) bool {
	return p.IsActive && (platformID != nil || p.SoldAtCounter)
}

// stockLinesOf junta los renglones de mostrador de productos con «vender sin existencia» apagado:
// los únicos que la venta revisa contra la existencia. Un pedido de plataforma no se revisa nunca.
func stockLinesOf(built domain.BuiltOrder, rows []db.GetPricedProductsRow, platformID *int16) []domain.StockCheckLine {
	if platformID != nil {
		return nil
	}
	off := map[int64]bool{}
	for _, r := range rows {
		if !r.AllowOversell {
			off[r.ID] = true
		}
	}
	var out []domain.StockCheckLine
	for _, l := range built.Lines {
		if off[l.ProductID] {
			out = append(out, domain.StockCheckLine{ProductID: l.ProductID, Name: l.ProductName, Qty: l.Qty})
		}
	}
	return out
}

// platformOnly deja pasar un dato que solo existe en un pedido de plataforma.
func platformOnly[T any](platformID *int16, v *T) *T {
	if platformID == nil {
		return nil
	}
	return v
}
