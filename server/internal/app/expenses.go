package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/store/db"
)

// Gastos con detalle de mercancía y pagos múltiples.
//
// Un gasto tiene tres partes que se mueven en tiempos distintos, y de ahí el diseño:
//   - ENCABEZADO: importe, categoría, proveedor, fecha del documento.
//   - MERCANCÍA (expense_items): qué se compró. Toca el almacén al RECIBIR, no al capturar
//     — una cosa es la fecha en que se pide y otra cuándo entra la mercancía.
//   - PAGOS (expense_payments): un ticket real cobra con más de un medio.

// ---- Vistas ----

type ExpenseView struct {
	ID             int64           `json:"id"`
	ExpenseDate    string          `json:"expenseDate"` // YYYY-MM-DD, día del gasto (spec 032)
	DocumentDate   *string         `json:"documentDate,omitempty"`
	ReceivedAt     *string         `json:"receivedAt"` // null = mercancía no recibida
	Status         string          `json:"status"`
	Category       string          `json:"category"`
	FinancialGroup string          `json:"financialGroup"`
	Supplier       *string         `json:"supplier"`
	Amount         decimal.Decimal `json:"amount"`
	Currency       domain.Currency `json:"currency"`
	Description    *string         `json:"description"`
	DocKind        *string         `json:"docKind"`
	DocFolio       *string         `json:"docFolio"`
	PaymentMethod  *string         `json:"paymentMethod"` // "Tarjeta + Efectivo" si hubo varios
	PaidAt         *time.Time      `json:"paidAt"`
	CreatedBy      *string         `json:"createdBy"`
	ItemCount      int64           `json:"itemCount"`
}

type ExpenseItemView struct {
	ID            int64            `json:"id"`
	ItemType      *string          `json:"itemType"` // null = línea no inventariable
	IngredientID  *int64           `json:"ingredientId"`
	ProductID     *int64           `json:"productId"`
	ItemName      *string          `json:"itemName"`
	Description   string           `json:"description"`
	Quantity      decimal.Decimal  `json:"quantity"`
	UnitCode      *string          `json:"unitCode"`
	QtyReceived   *decimal.Decimal `json:"qtyReceived"`
	UnitCost      decimal.Decimal  `json:"unitCost"`
	Amount        decimal.Decimal  `json:"amount"`
	PackQtyInBase *decimal.Decimal `json:"packQtyInBase"`
	// Lo que este renglón ya sumó al almacén, en la unidad base del artículo: es el `seenApplied`
	// que la pantalla devuelve al corregir (spec 038).
	Applied        decimal.Decimal `json:"applied"`
	BaseUnitCode   *string         `json:"baseUnitCode"`
	NotComing      decimal.Decimal `json:"notComing"`
	IsGift         bool            `json:"isGift"`
	PresentationID *int64          `json:"presentationId"`
	// Excluded: venía en el ticket pero no es del negocio; no cuenta (spec 049).
	Excluded bool `json:"excluded"`
	// OnHand: lo guardado hoy del artículo, en unidad base (solo renglones de almacén).
	OnHand *decimal.Decimal `json:"onHand"`
	// Deliveries: lo que sumó cada día de entrega, en unidad base (spec 053). Siempre un arreglo.
	Deliveries []DeliveryView `json:"deliveries"`
	// DensityGPerMl: con la que el renglón convierte entre peso y líquido (la fija o la vigente), para
	// decir la conversión en palabras (spec 058).
	DensityGPerMl *decimal.Decimal `json:"densityGPerMl"`
	// WarehouseID y WarehouseName: a qué almacén entra (spec 094); nulos en un renglón sin artículo.
	WarehouseID   *int64  `json:"warehouseId"`
	WarehouseName *string `json:"warehouseName"`
}

// DeliveryView es lo que un renglón sumó al almacén en un día de entrega, correcciones incluidas.
type DeliveryView struct {
	On      string          `json:"on"`
	QtyBase decimal.Decimal `json:"qtyBase"`
}

type ExpensePaymentView struct {
	ID          int64           `json:"id"`
	MethodID    int16           `json:"methodId"`
	Method      string          `json:"method"`
	Amount      decimal.Decimal `json:"amount"`
	PaidOn      string          `json:"paidOn"`
	InCashCount bool            `json:"inCashCount"` // atribuido a un corte
	Reference   *string         `json:"reference"`
	AffectsCash bool            `json:"affectsCashDrawer"`
	// IncludeInCount: la casilla «Incluir en el arqueo»; con corte, siempre true (spec 048).
	IncludeInCount bool      `json:"includeInCount"`
	PaidAt         time.Time `json:"paidAt"`
	// SessionClosed: su corte ya se cerró; la casilla ya no se puede cambiar.
	SessionClosed bool `json:"sessionClosed"`
	// DrawerExtra: lo que salió del cajón además del importe (spec 050).
	DrawerExtra decimal.Decimal `json:"drawerExtra"`
}

// ExpenseDetailView es el gasto completo, para la pantalla de detalle/edición.
type ExpenseDetailView struct {
	ExpenseView
	Items    []ExpenseItemView    `json:"items"`
	Payments []ExpensePaymentView `json:"payments"`
	// Paid: suma de pagos. Se calcula en vez de guardarse para que no pueda desincronizarse
	// del detalle.
	Paid decimal.Decimal `json:"paid"`
	// DocumentTotal: el total impreso en el documento leído; null si no hubo (spec 049).
	DocumentTotal *decimal.Decimal `json:"documentTotal"`
	// SupplierID y CategoryID: lo que preselecciona la edición del encabezado (spec 053).
	SupplierID *int64 `json:"supplierId"`
	CategoryID int64  `json:"categoryId"`
	// Quién anuló, cuándo y por qué (#216); los tres vacíos si no está anulado.
	CancelledAt  *time.Time `json:"cancelledAt,omitempty"`
	CancelledBy  *string    `json:"cancelledBy,omitempty"`
	CancelReason *string    `json:"cancelReason,omitempty"`
}

// ---- Entradas ----

type ExpenseItemInput struct {
	ItemType string // "" (no inventariable) | ingrediente | producto
	// WarehouseID: a qué almacén entra (spec 094). Nulo = el de venta.
	WarehouseID  *int64
	IngredientID *int64
	// NewArticle: un artículo que se da de alta con este gasto (spec 042, FR-003). Se crea en la misma
	// transacción: si el gasto no se guarda, el artículo tampoco existe.
	NewArticle    *NewArticle
	ProductID     *int64
	Description   string
	Quantity      decimal.Decimal
	UnitID        *int16
	QtyReceived   *decimal.Decimal // nil = no recibido aún
	Amount        decimal.Decimal
	PackQtyInBase *decimal.Decimal
	// PresentationID: el empaque del insumo («Bulto = 25 kg»). Con él, la unidad es pieza y el
	// contenido se copia al renglón (spec 038).
	PresentationID *int64
	// IsGift: llegó sin costo. Va con importe 0, suma a lo guardado y no mueve el costo.
	IsGift bool
	// RawCode/RawName: el texto del documento del proveedor. Se guardan aparte del Description
	// porque son la LLAVE con la que se aprende el mapeo (ver learnSupplierItems).
	RawCode string
	RawName string
	// Personal: el renglón no es del local (venía en el mismo ticket pero es de la casa). Se
	// aprende, para que la próxima compra a ese proveedor lo marque solo, y se guarda excluido.
	Personal bool
	// Excluded: venía en el ticket pero no es del negocio (spec 049). Se guarda como evidencia y no
	// entra a existencias, ni al costo, ni a la suma contra el total. Personal implica Excluded.
	Excluded bool
}

type ExpensePaymentInput struct {
	MethodID int16
	Amount   decimal.Decimal
	PaidOn   string // YYYY-MM-DD; vacío = hoy
	// RegisterID: la caja a cuyo corte se atribuye el pago. Para métodos que afectan el cajón
	// es OBLIGATORIA (ver validatePayment): efectivo que sale sin movimiento de caja descuadra
	// el corte, y eso no puede quedar a criterio de quien captura.
	RegisterID *int64
	Reference  string
	// OutsideCount confirma el aviso de un pago en efectivo que no entra al corte abierto: con la
	// casilla marcada lo deja pendiente; sin casilla (tableta de la 047), fuera de todo corte.
	OutsideCount bool
	// IncludeInCount es la casilla «Incluir en el arqueo» (spec 048). nil = la tableta no la conoce.
	IncludeInCount *bool
	// DrawerExtra: lo que salió del cajón además de Amount, la parte del ticket que no es del
	// negocio (spec 050). Solo efectivo incluido en el arqueo; el tope lo pone insertPayments.
	DrawerExtra decimal.Decimal
}

type ExpenseInput struct {
	ExpenseDate string // YYYY-MM-DD: fecha del DOCUMENTO; vacío = sin fecha de documento
	// ExpenseDay: el día del gasto elegido a mano. Solo cuenta sin caja abierta: con turno abierto
	// el día es el del turno (spec 032, punto 5). Vacío = hoy.
	ExpenseDay  string
	ReceivedAt  string // YYYY-MM-DD; vacío = aún no recibido
	CategoryID  int64
	SupplierID  *int64
	Amount      decimal.Decimal
	Description string
	Status      string // pendiente | pagada
	Items       []ExpenseItemInput
	Payments    []ExpensePaymentInput
	DocKind     string
	DocFolio    string
	DocRaw      json.RawMessage // extracción cruda del documento, si vino de uno
	// DocumentTotal: el total impreso en el documento leído (spec 049). Informativo: el total del
	// gasto es Amount. nil = no hubo documento o no traía total.
	DocumentTotal *decimal.Decimal
	UserID        int64
}

// maxExpenseItems acota el detalle: el ticket más largo que hemos visto trae ~30 renglones.
// El techo evita que un payload absurdo genere miles de inserts en una tx.
const maxExpenseItems = 300

// ---- Alta ----

// CreateExpense registra el gasto, su mercancía y sus pagos en UNA transacción, y si viene con
// fecha de recepción también genera los movimientos de almacén.
//
// Todo o nada a propósito: un gasto guardado a medias (con líneas pero sin el pago, o con el
// pago sin la salida de caja) descuadra la contabilidad y nadie se entera hasta el corte.
func (s *BackofficeService) CreateExpense(ctx context.Context, in ExpenseInput) (int64, error) {
	prep, err := s.prepareExpense(ctx, in)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		var err error
		id, err = s.createExpenseIn(ctx, q, prep)
		return err
	})
	return id, err
}

// preparedExpense es un gasto ya validado, listo para escribirse en una transacción.
type preparedExpense struct {
	in          ExpenseInput
	params      db.CreateExpenseParams
	payments    []resolvedPayment
	amount      decimal.Decimal
	received    time.Time
	hasReceived bool
}

// prepareExpense valida un gasto ANTES de abrir la transacción: resolver la caja y el método son
// lecturas, y así un pago inválido no deja una transacción abierta a medias. La vista previa de una
// compra pasa por aquí igual que la captura: lo que una rechaza, la otra también.
func (s *BackofficeService) prepareExpense(ctx context.Context, in ExpenseInput) (preparedExpense, error) {
	amount := domain.Round2(in.Amount)
	if !domain.ValidMoney(amount, false) || in.CategoryID == 0 {
		return preparedExpense{}, domain.ErrValidation
	}
	if in.Status != domain.ExpensePendiente && in.Status != domain.ExpensePagada {
		return preparedExpense{}, domain.ErrValidation // no se crea directo como cancelada
	}
	if len(in.Items) > maxExpenseItems {
		return preparedExpense{}, domain.ErrValidation
	}
	var docTotal *decimal.Decimal
	if in.DocumentTotal != nil {
		v := domain.Round2(*in.DocumentTotal)
		if !domain.ValidMoney(v, true) {
			return preparedExpense{}, fmt.Errorf("%w: el total del ticket no es válido", domain.ErrValidation)
		}
		docTotal = &v
	}
	docDate, hasDoc, err := s.parseOptionalDay(in.ExpenseDate)
	if err != nil {
		return preparedExpense{}, err
	}
	chosen, hasChosen, err := s.parseOptionalDay(in.ExpenseDay)
	if err != nil {
		return preparedExpense{}, err
	}
	var chosenPtr, shiftDay *time.Time
	if hasChosen {
		chosenPtr = &chosen
	}
	if d, ok, err := s.openShiftDay(ctx, in.Payments); err != nil {
		return preparedExpense{}, err
	} else if ok {
		shiftDay = &d
		// Con turno abierto el día lo pone el turno: un día elegido se rechaza, no se ignora.
		if hasChosen {
			return preparedExpense{}, fmt.Errorf("%w: con la caja abierta el día del gasto es el del turno", domain.ErrValidation)
		}
	}
	expenseDay := domain.ExpenseDay(shiftDay, s.businessDate(ctx), chosenPtr)
	received, hasReceived, err := s.parseOptionalDay(in.ReceivedAt)
	if err != nil {
		return preparedExpense{}, err
	}
	if hasReceived {
		if err := domain.ValidDeliveryDate(received, s.businessDate(ctx)); err != nil {
			return preparedExpense{}, err
		}
	}

	// Los pagos se validan ANTES de abrir la transacción: resolver la caja y el método son
	// lecturas, y así un pago inválido no deja una tx abierta a medias.
	payments, err := s.validatePayments(ctx, in.Payments, expenseDay)
	if err != nil {
		return preparedExpense{}, err
	}
	if in.Status == domain.ExpensePagada {
		if err := checkPaymentsCover(payments, amount); err != nil {
			return preparedExpense{}, err
		}
	}

	params := db.CreateExpenseParams{
		ExpenseDate:  pgtype.Date{Time: expenseDay, Valid: true},
		DocumentDate: pgtype.Date{Time: docDate, Valid: hasDoc},
		CategoryID:   in.CategoryID, SupplierID: in.SupplierID, Amount: amount,
		Description: strPtr(in.Description), CreatedBy: in.UserID,
		Status:   db.ExpenseStatus(in.Status),
		DocKind:  strPtr(in.DocKind),
		DocFolio: strPtr(in.DocFolio),
		DocRaw:   in.DocRaw, DocumentTotal: docTotal,
	}
	if in.Status == domain.ExpensePagada {
		params.PaidAt = pgtype.Timestamptz{Time: s.now(), Valid: true}
		params.PaidBy = &in.UserID
	}

	return preparedExpense{in: in, params: params, payments: payments, amount: amount,
		received: received, hasReceived: hasReceived}, nil
}

// createExpenseIn escribe un gasto ya validado dentro de la transacción de quien llama: el gasto, su
// mercancía (que suma al almacén si ya llegó), sus pagos, el aprendizaje del proveedor y la bitácora.
func (s *BackofficeService) createExpenseIn(ctx context.Context, q *db.Queries, prep preparedExpense) (int64, error) {
	in, params, payments, amount, received, hasReceived := prep.in, prep.params, prep.payments, prep.amount,
		prep.received, prep.hasReceived
	var id int64
	err := func() error {
		var err error
		for i, it := range in.Items {
			if it.NewArticle == nil {
				continue
			}
			if it.IngredientID != nil || it.ProductID != nil || it.ItemType != "ingrediente" {
				return fmt.Errorf("%w: un artículo nuevo va solo, como insumo", domain.ErrValidation)
			}
			aid, err := ensureArticleTx(ctx, q, *it.NewArticle)
			if err != nil {
				return err
			}
			in.Items[i].IngredientID = &aid
		}
		var ids []int64
		for _, it := range in.Items {
			if it.IngredientID != nil {
				ids = append(ids, *it.IngredientID)
			}
		}
		if err := lockIngredients(ctx, q, ids); err != nil {
			return err
		}
		if id, err = q.CreateExpense(ctx, params); err != nil {
			return err
		}
		lines, err := s.insertItems(ctx, q, id, in.Items, amount, hasReceived)
		if err != nil {
			return err
		}
		if err := s.insertPayments(ctx, q, id, in.Description, in.UserID, payments); err != nil {
			return err
		}
		// Lo que llegó suma en la misma tx: el caso normal es volver de la tienda con las cosas y
		// capturar una sola vez. `received_at` lo fija applyStockLines, y solo si el gasto trae
		// mercancía y ya no falta nada (R0: antes un gasto sin mercancía quedaba «recibido»).
		var day *time.Time
		if hasReceived {
			day = &received
		}
		applied, err := s.applyStockLines(ctx, q, id, in.UserID, day)
		if err != nil {
			return err
		}
		if applied {
			if err := auditEntity(ctx, q, domain.AuditExpenseReceived, "expense", id, nil, &in.UserID, nil,
				map[string]any{"receivedAt": in.ReceivedAt}); err != nil {
				return err
			}
		}
		if err := s.learnSupplierItems(ctx, q, in.SupplierID, in.Items); err != nil {
			return err
		}
		return auditEntity(ctx, q, "expense.created", "expense", id, nil, &in.UserID, nil,
			map[string]any{"amount": params.Amount, "reason": in.Description, "status": in.Status, "lines": lines})
	}()
	return id, err
}

// ---- Recepción ----

// ReceiveExpenseLines es «Recibir» con las cantidades de cada renglón (itemId → lo que llegó; vacío =
// todo lo que faltaba). La fecha se valida ANTES de fijar cantidades: con una fecha que no ha pasado
// se rechazaba en ReceiveExpense, ya con lo recibido escrito, y el 400 dejaba la compra a medias.
func (s *BackofficeService) ReceiveExpenseLines(ctx context.Context, id int64, receivedAt string, got map[int64]decimal.Decimal, userID int64) error {
	date, err := s.parseDayOrToday(ctx, receivedAt)
	if err != nil {
		return err
	}
	if err := domain.ValidDeliveryDate(date, s.businessDate(ctx)); err != nil {
		return err
	}
	if len(got) > 0 {
		if err := s.SetItemsReceived(ctx, id, got); err != nil {
			return err
		}
	}
	return s.ReceiveExpense(ctx, id, receivedAt, userID)
}

// ReceiveExpense da por llegado todo lo que faltaba de un gasto («Llegó todo») y lo suma al
// almacén por diferencia: un doble toque no duplica nada, porque la segunda vez no hay diferencia.
func (s *BackofficeService) ReceiveExpense(ctx context.Context, id int64, receivedAt string, userID int64) error {
	date, err := s.parseDayOrToday(ctx, receivedAt)
	if err != nil {
		return err
	}
	if err := domain.ValidDeliveryDate(date, s.businessDate(ctx)); err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		exp, err := q.LockExpenseForStock(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return err
		}
		if exp.ReceivedAt.Valid || exp.Status == db.ExpenseStatusCancelada {
			return domain.ErrConflict
		}
		// Los insumos de sus renglones, sin esperar y antes de leerlos para convertir: así la densidad
		// que usa un renglón entre peso y líquido no cambia a media recepción (spec 058, revisión M1).
		lines, err := q.ListStockLines(ctx, id)
		if err != nil {
			return err
		}
		var ings []int64
		for _, l := range lines {
			if l.IngredientID != nil {
				ings = append(ings, *l.IngredientID)
			}
		}
		slices.Sort(ings)
		if err := lockIngredients(ctx, q, slices.Compact(ings)); err != nil {
			return err
		}
		if err := q.FillMissingReceived(ctx, id); err != nil {
			return err
		}
		if _, err := s.applyStockLines(ctx, q, id, userID, &date); err != nil {
			return err
		}
		return auditEntity(ctx, q, domain.AuditExpenseReceived, "expense", id, nil, &userID, nil,
			map[string]any{"receivedAt": date.Format(time.DateOnly)})
	})
}

// SetItemsReceived fija cuánto llegó de cada línea. 0 = no llegó (el renglón "No disponible" de
// un pedido); distinto de lo pedido = entrega parcial o peso ajustado.
func (s *BackofficeService) SetItemsReceived(ctx context.Context, expenseID int64, got map[int64]decimal.Decimal) error {
	exp, err := s.getExpense(ctx, expenseID)
	if err != nil {
		return err
	}
	// Después de recibido las cantidades ya generaron movimientos de almacén; cambiarlas por aquí
	// saltaría la comparación contra lo aplicado. Eso se corrige con SaveStockLines.
	if exp.ReceivedAt.Valid {
		return domain.ErrConflict
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		if _, err := q.LockExpenseForStock(ctx, expenseID); err != nil {
			return err
		}
		lines, err := q.ListStockLines(ctx, expenseID)
		if err != nil {
			return err
		}
		byID := make(map[int64]db.ListStockLinesRow, len(lines))
		for _, l := range lines {
			byID[l.ID] = l
		}
		for itemID, qty := range got {
			v := domain.Round4(qty)
			if !domain.ValidStockQtyOrZero(v) {
				return domain.ErrValidation
			}
			if l, ok := byID[itemID]; ok {
				// Lo de más entra por «Recibir…» con su importe (spec 038), y un renglón que ya sumó
				// algo se corrige comparando contra lo aplicado.
				if v.Add(l.NotComingQty).GreaterThan(l.Quantity) {
					return fmt.Errorf("%w: llegó más de lo pedido; recíbelo con su importe", domain.ErrValidation)
				}
				if !l.AppliedQtyBase.IsZero() {
					return fmt.Errorf("%w: ya llegó una parte; corrígelo desde la compra", domain.ErrConflict)
				}
			}
			n, err := q.SetExpenseItemReceived(ctx, db.SetExpenseItemReceivedParams{
				ID: itemID, ExpenseID: expenseID, QtyReceived: &v,
			})
			if err != nil {
				return err
			}
			if n == 0 {
				return domain.ErrNotFound // la línea no es de este gasto
			}
		}
		return nil
	})
}

// ---- Pagos ----

// resolvedPayment es un pago ya validado contra la caja y el método: lleva resuelto lo que la
// transacción necesita para no volver a consultar.
type resolvedPayment struct {
	in         ExpensePaymentInput
	paidOn     time.Time
	paidAt     time.Time // la hora contra la que se decide el corte (domain.PaymentTime)
	sessionID  *int64    // no-nil = entra al arqueo de ese corte
	registerID *int64    // de qué caja salió, aunque no entre a ningún corte
	isCash     bool
	include    bool // incluido en el arqueo: en un corte o pendiente de uno
}

// AddExpensePayment registra un pago adicional sobre un gasto (el "+1 nuevo pago"), y si con él
// los pagos cubren el importe, marca el gasto como pagado.
func (s *BackofficeService) AddExpensePayment(ctx context.Context, expenseID int64, in ExpensePaymentInput, userID int64) error {
	exp, err := s.getExpense(ctx, expenseID)
	if err != nil {
		return err
	}
	if !domain.CanPayExpense(string(exp.Status)) {
		return domain.ErrConflict // ya pagada o cancelada
	}
	// Sin fecha de pago, el día del NEGOCIO y no el del gasto: pagar hoy un gasto de ayer saca el
	// efectivo del cajón de hoy, y tiene que entrar a su corte.
	payments, err := s.validatePayments(ctx, []ExpensePaymentInput{in}, s.businessDate(ctx))
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		// Con el gasto tomado: dos tabletas que pagan el mismo saldo no lo pagan dos veces.
		locked, err := q.LockExpenseForEdit(ctx, expenseID)
		if err != nil {
			return err
		}
		if err := domain.PaymentFitsDue(domain.Round2(in.Amount), locked.Amount, locked.Paid); err != nil {
			return err
		}
		if err := s.insertPayments(ctx, q, expenseID, derefStr(exp.Description), userID, payments); err != nil {
			return err
		}
		if err := auditEntity(ctx, q, "expense.paid", "expense", expenseID, nil, &userID, nil,
			map[string]any{"amount": in.Amount, "reason": derefStr(exp.Description)}); err != nil {
			return err
		}
		paid, err := q.SumExpensePayments(ctx, expenseID)
		if err != nil {
			return err
		}
		// Un abono parcial deja el gasto pendiente; solo cubrir el importe lo cierra. Así el
		// pago partido (tarjeta + efectivo) funciona sin un estado "parcial" extra.
		if paid.LessThan(exp.Amount) {
			return nil
		}
		n, err := q.MarkExpensePaid(ctx, db.MarkExpensePaidParams{ID: expenseID, PaidBy: &userID})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrConflict // carrera entre el GET y el UPDATE
		}
		return nil
	})
}

// validatePayments resuelve cada pago contra su método y su caja. Es la frontera donde se
// aplica la regla que protege el corte; insertPayments la vuelve a aplicar con la caja tomada.
func (s *BackofficeService) validatePayments(ctx context.Context, in []ExpensePaymentInput, fallbackDate time.Time) ([]resolvedPayment, error) {
	out := make([]resolvedPayment, 0, len(in))
	loc := s.businessLocation(ctx)
	for _, p := range in {
		amount := domain.Round2(p.Amount)
		if !domain.ValidMoney(amount, false) {
			return nil, domain.ErrValidation
		}
		m, err := s.store.QC(ctx).GetPaymentMethod(ctx, p.MethodID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, domain.ErrValidation // método inexistente
			}
			return nil, err
		}
		// Un gasto también mueve dinero por ese método: si el negocio lo apagó, su renglón del corte
		// deja de existir y el gasto desaparece del arqueo.
		if !m.IsActive {
			return nil, domain.ErrMetodoInactivo
		}
		paidOn := fallbackDate
		if p.PaidOn != "" {
			d, err := parseDate(&p.PaidOn)
			if err != nil {
				return nil, err
			}
			paidOn = d.Time
		}
		r := resolvedPayment{in: p, paidOn: paidOn, paidAt: domain.PaymentTime(paidOn, s.now(), loc),
			isCash: m.AffectsCashDrawer, registerID: p.RegisterID}
		r.in.Amount = amount
		r.in.DrawerExtra = domain.Round2(p.DrawerExtra)
		// Una primera decisión sin candados, para rechazar antes de abrir la transacción.
		if err := s.decidePayment(ctx, s.store.QC(ctx), &r); err != nil {
			return nil, err
		}
		if err := checkDrawerExtraAllowed(r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// decidePayment fija el corte y la casilla de un pago según el estado de su caja leído con q.
func (s *BackofficeService) decidePayment(ctx context.Context, q *db.Queries, r *resolvedPayment) error {
	var reg *domain.PaymentRegister
	var openSession *int64
	if r.registerID != nil {
		var err error
		reg, openSession, err = paymentRegisterState(ctx, q, *r.registerID)
		if err != nil {
			return err
		}
	}
	target, err := domain.ExpensePaymentTarget(r.isCash, reg, r.paidOn, r.paidAt,
		domain.PaymentChoice{IncludeInCount: r.in.IncludeInCount, OutsideCount: r.in.OutsideCount})
	if err != nil {
		return err
	}
	r.sessionID = nil
	if target == domain.TargetShift {
		r.sessionID = openSession
	}
	r.include = target != domain.TargetOutside
	return nil
}

// paymentRegisterState lee lo que decide a dónde va un pago de una caja: si se cuenta, su turno
// abierto y su último cierre.
func paymentRegisterState(ctx context.Context, q *db.Queries, registerID int64) (*domain.PaymentRegister, *int64, error) {
	cr, err := q.GetCashRegister(ctx, registerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, domain.ErrValidation // caja inexistente o de otra empresa
		}
		return nil, nil, err
	}
	// Con el negocio cobrando sin abrir caja (spec 110) ninguna caja se cuenta: el efectivo sale fuera
	// de corte sin preguntar y no queda pendiente de una apertura que no va a llegar.
	off, err := q.GetChargeWithoutRegister(ctx)
	if err != nil {
		return nil, nil, err
	}
	reg := &domain.PaymentRegister{CountsCash: domain.EffectiveCountsCash(cr.CountsCash, off)}
	var open *int64
	sess, err := q.GetOpenSessionByRegister(ctx, registerID)
	switch {
	case err == nil:
		day, at := sess.BusinessDate.Time, sess.OpenedAt
		reg.OpenShiftDay, reg.OpenShiftOpenedAt = &day, &at
		open = &sess.ID
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, err
	}
	if reg.LastClose, err = lastCloseOf(ctx, q, registerID); err != nil {
		return nil, nil, err
	}
	return reg, open, nil
}

// lastCloseOf es la hora del último cierre de una caja; nil si nunca cerró.
func lastCloseOf(ctx context.Context, q *db.Queries, registerID int64) (*time.Time, error) {
	c, err := q.LastCloseOfRegister(ctx, registerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c.Time, nil
}

func (s *BackofficeService) insertPayments(ctx context.Context, q *db.Queries, expenseID int64, desc string, userID int64, payments []resolvedPayment) error {
	for _, p := range payments {
		if p.registerID != nil {
			// LA CAJA, Y LUEGO EL TURNO (R4). Con la caja tomada en compartido, una apertura a la vez
			// termina antes —y aquí se ve abierta— o espera a que este pago confirme y lo barre. Lo
			// decidido antes de la transacción se vuelve a decidir con lo que de verdad quedó.
			if _, err := q.GetCashRegisterForShare(ctx, *p.registerID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return domain.ErrValidation
				}
				return err
			}
			if err := s.decidePayment(ctx, q, &p); err != nil {
				return err
			}
			if err := checkDrawerExtraAllowed(p); err != nil {
				return err
			}
		}
		// El turno se bloquea en compartido, como un cobro: un cierre que corre a la vez termina
		// antes —y aquí se ve cerrado— o espera a que este pago confirme y lo cuenta (spec 031, D8).
		if p.sessionID != nil {
			if _, err := q.LockOpenSessionForShare(ctx, *p.sessionID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					// La caja se cerró entre que se leyó y ahora. El efectivo ya no entraría a ningún
					// corte: la pantalla tiene que preguntar, no guardarlo fuera en silencio.
					if p.isCash {
						return domain.ErrExpenseOutsideCount
					}
					return domain.ErrConflict // la caja elegida se cerró
				}
				return err
			}
		}
		if !p.in.DrawerExtra.IsZero() {
			// El tope es por GASTO (R1): con el gasto tomado, dos pagos a la vez deciden uno después
			// del otro, con lo que de verdad usó el primero. Va después de la caja y el turno, en el
			// orden de SetPaymentInCount.
			if _, err := q.LockExpenseForStock(ctx, expenseID); err != nil {
				return err
			}
			if err := drawerExtraFits(ctx, q, expenseID, p.in.Amount, p.in.DrawerExtra); err != nil {
				return err
			}
		}
		payID, err := q.CreateExpensePayment(ctx, db.CreateExpensePaymentParams{
			ExpenseID:         expenseID,
			PaymentMethodID:   p.in.MethodID,
			Amount:            p.in.Amount,
			PaidOn:            pgtype.Date{Time: p.paidOn, Valid: true},
			RegisterSessionID: p.sessionID,
			RegisterID:        p.registerID,
			Reference:         strPtr(p.in.Reference),
			PaidBy:            userID,
			IncludeInCount:    p.include,
			PaidAt:            p.paidAt,
			DrawerExtra:       p.in.DrawerExtra,
		})
		if err != nil {
			return err
		}
		// La salida del cajón va en la MISMA tx que el pago: si una falla no queda dinero
		// fantasma en ningún lado.
		if p.isCash && p.sessionID != nil {
			if err := q.InsertExpenseCashMovement(ctx, db.InsertExpenseCashMovementParams{
				SessionID: *p.sessionID,
				Concept:   expenseConcept(desc), ExpenseID: &expenseID, UserID: userID, ExpensePaymentID: &payID,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkDrawerExtraAllowed: una diferencia solo tiene sentido en efectivo que entra al arqueo (R5).
// En tarjeta o fuera del arqueo ningún corte la vería, y guardarla mentiría sobre el cajón.
func checkDrawerExtraAllowed(p resolvedPayment) error {
	if p.in.DrawerExtra.IsZero() {
		return nil
	}
	// Dinero válido antes de abrir la transacción; el tope por gasto lo pone insertPayments.
	if !domain.ValidMoney(p.in.DrawerExtra, true) || !domain.ValidMoney(p.in.Amount.Add(p.in.DrawerExtra), true) {
		return domain.ErrValidation
	}
	if !p.isCash || !p.include {
		return fmt.Errorf("%w: solo el efectivo que entra al arqueo puede incluir lo que no es del negocio", domain.ErrValidation)
	}
	return nil
}

// drawerExtraFits aplica el tope por gasto con el gasto ya tomado: lo excluido vivo menos lo que
// otros pagos ya usaron.
func drawerExtraFits(ctx context.Context, q *db.Queries, expenseID int64, amount, extra decimal.Decimal) error {
	l, err := q.DrawerExtraLimits(ctx, expenseID)
	if err != nil {
		return err
	}
	var room *decimal.Decimal
	if l.DocumentTotal != nil {
		r := l.DocumentTotal.Sub(l.Amount)
		room = &r
	}
	return domain.ValidDrawerExtra(amount, extra, l.Excluded, l.Used, room)
}

// excludedStillCovers vuelve a revisar, tras cambiar los renglones de un gasto tomado, que lo
// excluido siga cubriendo lo que sus pagos ya sacaron del cajón como «no es del negocio» (R2).
func excludedStillCovers(ctx context.Context, q *db.Queries, expenseID int64) error {
	return drawerExtraFits(ctx, q, expenseID, decimal.Zero, decimal.Zero)
}

// sweepPendingExpenses es el ÚNICO camino por el que un pago pendiente entra a un corte (spec 048):
// pega al turno los pendientes de su caja con hora en [since, until] y saca su efectivo del cajón,
// en la transacción de quien lo llama, que ya tiene la caja o el turno tomados. Devuelve cuántos.
func sweepPendingExpenses(ctx context.Context, q *db.Queries, sessionID, registerID int64, since, until time.Time) (int, error) {
	rows, err := q.SweepPendingExpensePayments(ctx, db.SweepPendingExpensePaymentsParams{
		SessionID: &sessionID, RegisterID: &registerID, Since: since, Until: until,
	})
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		if err := q.InsertExpenseCashMovement(ctx, db.InsertExpenseCashMovementParams{
			SessionID: sessionID, Concept: expenseConcept(derefStr(r.Description)),
			ExpenseID: &r.ExpenseID, UserID: r.PaidBy, ExpensePaymentID: &r.ID,
		}); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

// PendingExpenseView es un gasto sin corte de una caja: la apertura lo ofrece para incluirlo.
type PendingExpenseView struct {
	PaymentID   int64           `json:"paymentId"`
	ExpenseID   int64           `json:"expenseId"`
	Description *string         `json:"description"`
	Amount      decimal.Decimal `json:"amount"`
	PaidAt      time.Time       `json:"paidAt"`
	// DrawerExtra: lo que sale del cajón además del importe (spec 050).
	DrawerExtra decimal.Decimal `json:"drawerExtra"`
}

// PendingExpenses lista los gastos sin corte de una caja desde su último cierre: los únicos que una
// apertura con hora anterior todavía puede incluir.
func (s *BackofficeService) PendingExpenses(ctx context.Context, registerID int64) ([]PendingExpenseView, error) {
	q := s.store.QC(ctx)
	if _, err := q.GetCashRegister(ctx, registerID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	last, err := lastCloseOf(ctx, q, registerID)
	if err != nil {
		return nil, err
	}
	since := pgtype.Timestamptz{}
	if last != nil {
		since = pgtype.Timestamptz{Time: *last, Valid: true}
	}
	rows, err := q.ListPendingExpensePayments(ctx, db.ListPendingExpensePaymentsParams{RegisterID: &registerID, Since: since})
	if err != nil {
		return nil, err
	}
	out := make([]PendingExpenseView, len(rows))
	for i, r := range rows {
		out[i] = PendingExpenseView{PaymentID: r.ID, ExpenseID: r.ExpenseID, Description: r.Description, Amount: r.Amount, PaidAt: r.PaidAt, DrawerExtra: r.DrawerExtra}
	}
	return out, nil
}

// SetPaymentInCount cambia la casilla «Incluir en el arqueo» de un pago en efectivo ya registrado
// (spec 048, US4). El permiso lo revisa la ruta.
//
// Los candados van en el orden de la apertura y el cierre —caja, turno, gasto, pago— para no cruzarse con
// ellos: el barrido toma los pagos después de tener la caja o el turno, y si aquí se tomara el pago
// primero, los dos se esperarían mutuamente.
func (s *BackofficeService) SetPaymentInCount(ctx context.Context, expenseID, paymentID int64, include bool, userID int64) error {
	info, err := s.store.QC(ctx).GetExpensePaymentRegister(ctx, db.GetExpensePaymentRegisterParams{ID: paymentID, ExpenseID: expenseID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return err
	}
	if !info.AffectsCashDrawer || info.RegisterID == nil {
		return fmt.Errorf("%w: solo un pago en efectivo de una caja entra al arqueo", domain.ErrValidation)
	}
	registerID := *info.RegisterID
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		cr, err := q.GetCashRegisterForShare(ctx, registerID)
		if err != nil {
			return err
		}
		if !cr.CountsCash {
			return fmt.Errorf("%w: esta caja no lleva arqueo", domain.ErrValidation)
		}
		reg, open, err := paymentRegisterState(ctx, q, registerID)
		if err != nil {
			return err
		}
		if !reg.CountsCash {
			return fmt.Errorf("%w: el negocio cobra sin abrir caja; ningún pago entra al arqueo", domain.ErrValidation)
		}
		if open != nil {
			if _, err := q.LockOpenSessionForShare(ctx, *open); err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				// Se cerró mientras esperaba: se decide como caja cerrada.
				open = nil
				reg.OpenShiftDay, reg.OpenShiftOpenedAt = nil, nil
				if reg.LastClose, err = lastCloseOf(ctx, q, registerID); err != nil {
					return err
				}
			}
		}
		// El gasto bajo candado: una cancelación a la vez termina antes y aquí se ve cancelado.
		exp, err := q.LockExpenseForStock(ctx, expenseID)
		if err != nil {
			return err
		}
		if exp.Status == db.ExpenseStatusCancelada {
			return domain.ErrConflict
		}
		p, err := q.GetExpensePaymentForUpdate(ctx, db.GetExpensePaymentForUpdateParams{ID: paymentID, ExpenseID: expenseID})
		if err != nil {
			return err
		}
		before := map[string]any{"includeInCount": p.IncludeInCount, "sessionId": p.RegisterSessionID}
		var session *int64
		switch {
		case p.RegisterSessionID != nil:
			if open == nil || *p.RegisterSessionID != *open {
				return domain.ErrPaymentInClosedCount
			}
			if include {
				return nil
			}
			// R2b: el corte sigue abierto y no se ha contado; su salida se borra.
			n, err := q.DeleteExpenseSalidaOfPayment(ctx, &p.ID)
			if err != nil {
				return err
			}
			if n != 1 {
				return domain.ErrPaymentNotLinked
			}
		case include:
			target, err := domain.ExpensePaymentTarget(true, reg, p.PaidOn.Time, p.PaidAt,
				domain.PaymentChoice{IncludeInCount: &include, OutsideCount: true})
			if err != nil {
				return err
			}
			if target == domain.TargetShift {
				session = open
			}
		}
		if p.RegisterSessionID == nil && p.IncludeInCount == include {
			return nil
		}
		if err := q.SetPaymentCount(ctx, db.SetPaymentCountParams{ID: p.ID, SessionID: session, IncludeInCount: include}); err != nil {
			return err
		}
		if session != nil {
			if err := q.InsertExpenseCashMovement(ctx, db.InsertExpenseCashMovementParams{
				SessionID: *session, Concept: expenseConcept(derefStr(info.Description)),
				ExpenseID: &expenseID, UserID: userID, ExpensePaymentID: &p.ID,
			}); err != nil {
				return err
			}
		}
		return auditEntity(ctx, q, domain.AuditExpenseCountChanged, "expense", expenseID, nil, &userID, before,
			map[string]any{"paymentId": p.ID, "includeInCount": include, "sessionId": session})
	})
}

// checkPaymentsCover exige que los pagos cubran el importe antes de dar el gasto por pagado.
// Sin esto un gasto quedaría "pagado" con menos dinero registrado del que salió.
func checkPaymentsCover(payments []resolvedPayment, amount decimal.Decimal) error {
	var sum decimal.Decimal
	for _, p := range payments {
		sum = sum.Add(p.in.Amount)
	}
	if domain.Round2(sum).LessThan(amount) {
		return domain.ErrPaymentsBelowAmount
	}
	return nil
}

// learnedStatus decide con qué estado se recuerda un renglón del proveedor para la próxima compra.
//
// 'personal' gana sobre el artículo elegido: si el operador dice que el renglón es de la casa, no
// importa a qué estuvo mapeado antes — volver a proponer ese artículo sería reintroducir el error
// que acaba de corregir.
//
// Sin artículo se recuerda como 'ignorado' y no como 'pendiente': el operador ya lo revisó y
// decidió que no es inventariable (bolsa, envío, IVA), así que no vuelve a la cola de revisión.
func learnedStatus(it ExpenseItemInput) (string, error) {
	if it.Personal || it.Excluded {
		return domain.SupplierItemPersonal, nil
	}
	itemType, err := itemTypeParam(it)
	if err != nil {
		return "", err
	}
	if itemType != nil {
		return domain.SupplierItemMapeado, nil
	}
	return domain.SupplierItemIgnorado, nil
}

// ---- Líneas ----

// auditLine es un renglón del almacén como queda en la bitácora del alta: a qué almacén va. Sin él,
// una compra que nunca pasó por «Recibir» no dejaba rastro de su destino (spec 094).
type auditLine struct {
	Position    int    `json:"position"`
	Description string `json:"description"`
	WarehouseID int64  `json:"warehouseId"`
}

// insertItems guarda los renglones con las reglas de dinero de la compra (FR-004a): cada renglón de
// mercancía lleva importe, salvo un regalo, y entre todos no pasan del total pagado. Con
// `receivedAll`, un renglón de mercancía sin cantidad recibida se da por llegado completo.
func (s *BackofficeService) insertItems(ctx context.Context, q *db.Queries, expenseID int64, items []ExpenseItemInput, total decimal.Decimal, receivedAll bool) ([]auditLine, error) {
	amounts := make([]decimal.Decimal, 0, len(items))
	lines := []auditLine{}
	for i, it := range items {
		// Un renglón de la casa se guarda excluido: queda como evidencia, sin sumar al importe ni
		// tocar el almacén (spec 049). Lo que diga de recibido se ignora: no es del negocio.
		excluded := it.Personal || it.Excluded
		if excluded {
			it.QtyReceived = nil
		}
		qty := domain.Round4(it.Quantity)
		if !domain.ValidQty(qty, domain.MaxStockQty, false) {
			return nil, domain.ErrValidation
		}
		amount := domain.Round2(it.Amount)
		if !domain.ValidMoney(amount, true) {
			return nil, domain.ErrValidation
		}
		// FR-004a vale para todo renglón que cuenta, sea del almacén o no: con la regla solo en la
		// rama del almacén, el 0 lo rechazaba el CHECK expense_items_amount_positive como un 500.
		if !excluded {
			if err := checkLineMoney(amount, it.IsGift); err != nil {
				return nil, err
			}
		}
		if it.Description == "" {
			return nil, domain.ErrValidation
		}
		itemType, err := itemTypeParam(it)
		if err != nil {
			return nil, err
		}
		if err := checkLineRefs(ctx, q, it.ProductID, it.UnitID); err != nil {
			return nil, err
		}
		if itemType != nil {
			if excluded && it.IsGift && !amount.IsZero() {
				return nil, fmt.Errorf("%w: un regalo va con importe 0", domain.ErrValidation)
			}
			if it.UnitID, it.PackQtyInBase, err = lineUnit(ctx, q, it.IngredientID, it.PresentationID, it.UnitID, it.PackQtyInBase); err != nil {
				return nil, err
			}
			if it.QtyReceived == nil && receivedAll && !excluded {
				it.QtyReceived = &qty
			}
		} else if it.IsGift || it.PresentationID != nil {
			return nil, domain.ErrValidation
		}
		if !excluded {
			amounts = append(amounts, amount)
		}
		// Una línea inventariable exige unidad: sin ella no hay conversión a unidad de almacén
		// (el CHECK de la tabla lo repite como defensa en profundidad).
		if itemType != nil && it.UnitID == nil {
			return nil, domain.ErrValidation
		}
		if it.QtyReceived != nil {
			v := domain.Round4(*it.QtyReceived)
			// Lo que llega de más entra por «Recibir…» con su importe: recibido > pedido dividiría el
			// costo entre lo que no entró.
			if !domain.ValidStockQtyOrZero(v) || v.GreaterThan(qty) {
				return nil, domain.ErrValidation
			}
			it.QtyReceived = &v
		}
		unitCost := domain.UnitCost(amount, qty)
		if !domain.ValidLineUnitCost(unitCost) {
			return nil, fmt.Errorf("%w: el importe por unidad es demasiado grande", domain.ErrValidation)
		}
		wh, err := newLineWarehouse(ctx, q, itemType, it.WarehouseID)
		if err != nil {
			return nil, err
		}
		if _, err := q.CreateExpenseItem(ctx, db.CreateExpenseItemParams{
			ExpenseID: expenseID, ItemType: itemType,
			IngredientID: it.IngredientID, ProductID: it.ProductID,
			Description: it.Description, Quantity: qty, UnitID: it.UnitID,
			QtyReceived: it.QtyReceived, UnitCost: unitCost, Amount: amount,
			PackQtyInBase: it.PackQtyInBase, Position: int32(i),
			PresentationID: it.PresentationID, IsGift: it.IsGift, Excluded: excluded, WarehouseID: wh,
		}); err != nil {
			return nil, err
		}
		if wh != nil {
			lines = append(lines, auditLine{Position: i, Description: it.Description, WarehouseID: *wh})
		}
	}
	return lines, checkLinesFitTotal(amounts, total)
}

// itemTypeParam valida la coherencia tipo↔referencia antes de que el CHECK de la tabla la
// rechace como 500. "" = línea no inventariable (bolsa, envío, IVA): suma al gasto y no toca
// el almacén, que es la mayoría de los renglones de un ticket de tienda mixta.
func itemTypeParam(it ExpenseItemInput) (*db.StockItemType, error) {
	switch it.ItemType {
	case "":
		if it.IngredientID != nil || it.ProductID != nil {
			return nil, domain.ErrValidation
		}
		return nil, nil
	case string(db.StockItemTypeIngrediente):
		if it.IngredientID == nil || it.ProductID != nil {
			return nil, domain.ErrValidation
		}
	case string(db.StockItemTypeProducto):
		if it.ProductID == nil || it.IngredientID != nil {
			return nil, domain.ErrValidation
		}
	default:
		return nil, domain.ErrValidation
	}
	t := db.StockItemType(it.ItemType)
	return &t, nil
}

// learnSupplierItems escribe el mapeo aprendido: cada línea con texto del documento y artículo
// asignado se guarda contra su proveedor, de modo que la próxima compra se autollene.
//
// Es el bucle de aprendizaje completo. Sin proveedor no hay nada que aprender (la llave es
// (proveedor, código|nombre)), y una línea sin texto original tampoco: se capturó a mano y no
// hay nada que reconocer la próxima vez.
func (s *BackofficeService) learnSupplierItems(ctx context.Context, q *db.Queries, supplierID *int64, items []ExpenseItemInput) error {
	if supplierID == nil {
		return nil
	}
	for _, it := range items {
		if it.RawName == "" {
			continue
		}
		itemType, err := itemTypeParam(it)
		if err != nil {
			return err
		}
		status, err := learnedStatus(it)
		if err != nil {
			return err
		}
		var cost *decimal.Decimal
		if c := domain.UnitCost(domain.Round2(it.Amount), domain.Round4(it.Quantity)); c.IsPositive() {
			cost = &c
		}
		if _, err := q.UpsertSupplierItem(ctx, db.UpsertSupplierItemParams{
			SupplierID:    *supplierID,
			RawCode:       strPtr(it.RawCode),
			RawName:       it.RawName,
			NormName:      domain.NormalizeItemName(it.RawName),
			Status:        status,
			ItemType:      itemType,
			IngredientID:  it.IngredientID,
			ProductID:     it.ProductID,
			PackQtyInBase: it.PackQtyInBase,
			UnitID:        it.UnitID,
			LastCost:      cost,
		}); err != nil {
			return err
		}
	}
	return nil
}

// ---- Cancelación ----

// CancelExpense anula un gasto capturado por error, pendiente o pagado (#216). Es borrado lógico: el
// gasto queda `cancelada` con quién, cuándo y el motivo, y sus pagos se quedan como registro de lo que
// se capturó, pero sin contar en ningún arqueo (ver domain.CancelPaymentPlan). No registra devolución:
// el dinero nunca salió por ese concepto. Un pago dentro de un corte cerrado lo impide (eso es la
// devolución del #175). Sacar un pago del arqueo mueve el esperado del cajón: sin canAdjustCount
// (el permiso de la casilla del arqueo) se niega.
func (s *BackofficeService) CancelExpense(ctx context.Context, id int64, reason string, userID int64, canAdjustCount bool) error {
	reason, err := domain.CancelReason(reason)
	if err != nil {
		return err
	}
	exp, err := s.getExpense(ctx, id)
	if err != nil {
		return err
	}
	seen, err := s.store.QC(ctx).ListExpensePayments(ctx, id)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		// LA CAJA, EL TURNO Y DESPUÉS EL GASTO: el orden de la apertura, el cierre y la casilla del
		// arqueo (spec 048). Con la caja en compartido no corre un barrido que meta un pago a un corte,
		// y con el turno en compartido el corte no se cierra mientras se le quita una salida.
		lockedRegs, openLocked, err := lockPaymentRegisters(ctx, q, seen)
		if err != nil {
			return err
		}
		locked, err := q.LockExpenseForEdit(ctx, id)
		if err != nil {
			return err
		}
		if locked.Status == db.ExpenseStatusCancelada {
			return fmt.Errorf("%w: este gasto ya está anulado", domain.ErrConflict)
		}
		pays, err := q.ListExpensePayments(ctx, id)
		if err != nil {
			return err
		}
		type plannedPayment struct {
			p      db.ListExpensePaymentsRow
			action domain.CancelPaymentAction
		}
		plan := make([]plannedPayment, 0, len(pays))
		for _, p := range pays {
			state := domain.PaymentWithoutCount
			if p.RegisterSessionID != nil {
				state = domain.PaymentInOpenCount
				if p.SessionClosed {
					state = domain.PaymentInClosedCount
				}
			}
			// Un turno abierto que no quedó tomado cuenta como caja sin tomar: se cerraría a media anulación.
			regLocked := p.RegisterID != nil && slices.Contains(lockedRegs, *p.RegisterID) &&
				(p.RegisterSessionID == nil || openLocked[*p.RegisterSessionID])
			action, err := domain.CancelPaymentPlan(state, p.IncludeInCount, regLocked)
			if err != nil {
				return err
			}
			if action.MovesCount() && !canAdjustCount {
				return fmt.Errorf("%w: %s", domain.ErrForbidden, domain.PermissionDeniedMessage(domain.PermCashAdjustCount))
			}
			plan = append(plan, plannedPayment{p, action})
		}
		if !domain.CanCancelExpense(string(locked.Status)) {
			return domain.ErrConflict
		}
		before := make([]map[string]any, 0, len(plan))
		for _, pp := range plan {
			// drawerExtra y removedSalida: con ellos la bitácora reconstruye cuánto volvió al esperado
			// del corte (la salida era importe + diferencia, spec 050).
			removedSalida := pp.action == domain.CancelPaymentLeaveOpenCount && pp.p.AffectsCashDrawer
			before = append(before, map[string]any{"paymentId": pp.p.ID, "amount": pp.p.Amount,
				"drawerExtra": pp.p.DrawerExtra, "sessionId": pp.p.RegisterSessionID,
				"includeInCount": pp.p.IncludeInCount, "removedSalida": removedSalida})
			switch pp.action {
			case domain.CancelPaymentLeaveOpenCount:
				if removedSalida {
					n, err := q.DeleteExpenseSalidaOfPayment(ctx, &pp.p.ID)
					if err != nil {
						return err
					}
					if n != 1 {
						return domain.ErrPaymentNotLinked
					}
				}
				fallthrough
			case domain.CancelPaymentDropPending:
				if err := q.SetPaymentCount(ctx, db.SetPaymentCountParams{ID: pp.p.ID, SessionID: nil, IncludeInCount: false}); err != nil {
					return err
				}
			}
		}
		// Lo que la compra sumó al almacén se revierte con movimientos nuevos, en la misma tx:
		// anular el gasto y dejar la mercancía sumada haría que el almacén contara algo que no
		// se compró (spec 038; antes se respondía 409).
		if err := s.reverseStockLines(ctx, q, id, userID); err != nil {
			return err
		}
		// Un «No mover» (spec 053) dejó un ajuste ligado al conteo que no es del renglón: anular revierte
		// la compra del renglón y, sin esto, las existencias quedarían por debajo de lo que dejó el conteo.
		if err := undoKeepCompensations(ctx, q, id, userID); err != nil {
			return err
		}
		n, err := q.CancelExpense(ctx, db.CancelExpenseParams{
			ID: id, CancelledBy: &userID, CancelReason: &reason,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrConflict
		}
		return auditEntity(ctx, q, domain.AuditExpenseCancelled, "expense", id, nil, &userID,
			map[string]any{"amount": exp.Amount, "status": locked.Status, "payments": before},
			map[string]any{"status": domain.ExpenseCancelada, "reason": reason})
	})
}

// lockPaymentRegisters toma en compartido la caja de cada pago que toca un arqueo (en un corte o
// esperándolo) y su turno abierto, en orden de caja para no cruzar candados entre dos anulaciones.
// Devuelve las cajas y los turnos abiertos que quedaron tomados.
func lockPaymentRegisters(ctx context.Context, q *db.Queries, pays []db.ListExpensePaymentsRow) ([]int64, map[int64]bool, error) {
	var registers []int64
	for _, p := range pays {
		if p.RegisterID != nil && (p.RegisterSessionID != nil || p.IncludeInCount) && !slices.Contains(registers, *p.RegisterID) {
			registers = append(registers, *p.RegisterID)
		}
	}
	slices.Sort(registers)
	open := map[int64]bool{}
	for _, reg := range registers {
		if _, err := q.GetCashRegisterForShare(ctx, reg); err != nil {
			return nil, nil, err
		}
		sess, err := q.GetOpenSessionByRegister(ctx, reg)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if _, err := q.LockOpenSessionForShare(ctx, sess.ID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue // se cerró mientras esperaba: sus pagos se deciden como corte cerrado
			}
			return nil, nil, err
		}
		open[sess.ID] = true
	}
	return registers, open, nil
}

// ---- Consultas ----

// ListExpenses devuelve una página de gastos + el total (para el paginador).
// pendingReceipt filtra los que aún no llegan al almacén (la bandeja de "por recibir").
// sort/dir ordenan por columna (ver ListExpenses en queries/expenses.sql). period acota por
// expense_date; nil son todos.
func (s *BackofficeService) ListExpenses(ctx context.Context, status string, pendingReceipt bool, period *domain.Range, sort, dir string, limit, offset int32) ([]ExpenseView, int64, error) {
	var st *db.ExpenseStatus
	if domain.ValidExpenseStatus(status) {
		v := db.ExpenseStatus(status)
		st = &v
	}
	var pending *bool
	if pendingReceipt {
		pending = &pendingReceipt
	}
	var from, to pgtype.Date
	if period != nil {
		from = pgtype.Date{Time: period.From, Valid: true}
		to = pgtype.Date{Time: period.To, Valid: true}
	}
	total, err := s.store.QC(ctx).CountExpenses(ctx, db.CountExpensesParams{Status: st, PendingReceipt: pending, From: from, To: to})
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.store.QC(ctx).ListExpenses(ctx, db.ListExpensesParams{
		Status: st, PendingReceipt: pending, From: from, To: to, Sort: sort, Dir: dir, Lim: limit, Off: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]ExpenseView, len(rows))
	for i, r := range rows {
		out[i] = ExpenseView{
			ID: r.ID, ExpenseDate: r.ExpenseDate.Time.Format(dateFmt),
			ReceivedAt: dateStr(r.ReceivedAt), Status: string(r.Status),
			Category: r.Category, FinancialGroup: string(r.FinancialGroup), Supplier: r.Supplier,
			Amount: r.Amount, Currency: domain.Currency(r.Currency), Description: r.Description,
			DocKind: r.DocKind, DocFolio: r.DocFolio,
			PaymentMethod: bytesPtr(r.PaymentMethod), PaidAt: tsPtr(r.PaidAt),
			CreatedBy: r.CreatedByName, ItemCount: r.ItemCount,
		}
	}
	return out, total, nil
}

// ExpenseDetail devuelve el gasto con su mercancía y sus pagos.
func (s *BackofficeService) ExpenseDetail(ctx context.Context, id int64) (ExpenseDetailView, error) {
	var out ExpenseDetailView
	exp, err := s.store.QC(ctx).GetExpenseView(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrNotFound
		}
		return out, err
	}
	items, err := s.store.QC(ctx).ListExpenseItems(ctx, id)
	if err != nil {
		return out, err
	}
	pays, err := s.store.QC(ctx).ListExpensePayments(ctx, id)
	if err != nil {
		return out, err
	}
	paid, err := s.store.QC(ctx).SumExpensePayments(ctx, id)
	if err != nil {
		return out, err
	}
	out.ExpenseView = ExpenseView{
		ID: exp.ID, ExpenseDate: exp.ExpenseDate.Time.Format(dateFmt), DocumentDate: dateStr(exp.DocumentDate),
		ReceivedAt: dateStr(exp.ReceivedAt), Status: string(exp.Status),
		Category: exp.Category, FinancialGroup: string(exp.FinancialGroup), Supplier: exp.Supplier,
		Amount: exp.Amount, Currency: domain.Currency(exp.Currency), Description: exp.Description,
		DocKind: exp.DocKind, DocFolio: exp.DocFolio, PaidAt: tsPtr(exp.PaidAt),
		CreatedBy: exp.CreatedByName,
	}
	out.Paid = paid
	out.DocumentTotal = exp.DocumentTotal
	out.SupplierID, out.CategoryID = exp.SupplierID, exp.CategoryID
	out.CancelledAt, out.CancelledBy, out.CancelReason = tsPtr(exp.CancelledAt), exp.CancelledByName, exp.CancelReason
	history, err := s.store.QC(ctx).ExpenseDeliveryHistory(ctx, &id)
	if err != nil {
		return out, err
	}
	deliveries := map[int64][]DeliveryView{}
	for _, h := range history {
		if h.Qty.IsZero() || !h.Day.Valid {
			continue
		}
		deliveries[h.ItemID] = append(deliveries[h.ItemID], DeliveryView{On: h.Day.Time.Format(dateFmt), QtyBase: h.Qty})
	}
	// Un renglón quitado en una corrección no se muestra: su rastro son sus movimientos.
	out.Items = make([]ExpenseItemView, 0, len(items))
	for _, r := range items {
		if r.VoidedAt.Valid {
			continue
		}
		v := ExpenseItemView{
			ID: r.ID, IngredientID: r.IngredientID, ProductID: r.ProductID,
			ItemName: firstName(r.IngredientName, r.ProductName), Description: r.Description, Quantity: r.Quantity,
			UnitCode: r.UnitCode, QtyReceived: r.QtyReceived, UnitCost: r.UnitCost,
			Amount: r.Amount, PackQtyInBase: r.PackQtyInBase,
			Applied: r.AppliedQtyBase, BaseUnitCode: r.BaseUnitCode, NotComing: r.NotComingQty,
			IsGift: r.IsGift, PresentationID: r.PresentationID, Excluded: r.Excluded,
			Deliveries: deliveries[r.ID], DensityGPerMl: r.DensityGPerMl,
			WarehouseID: r.WarehouseID, WarehouseName: r.WarehouseName,
		}
		if v.Deliveries == nil {
			v.Deliveries = []DeliveryView{}
		}
		if r.ItemType != nil {
			t := string(*r.ItemType)
			v.ItemType = &t
			v.OnHand = &r.OnHand
		}
		out.Items = append(out.Items, v)
	}
	out.Payments = make([]ExpensePaymentView, len(pays))
	for i, r := range pays {
		out.Payments[i] = ExpensePaymentView{
			ID: r.ID, MethodID: r.PaymentMethodID, Method: r.Method, Amount: r.Amount,
			PaidOn: r.PaidOn.Time.Format(dateFmt), InCashCount: r.RegisterSessionID != nil,
			Reference: r.Reference, AffectsCash: r.AffectsCashDrawer,
			IncludeInCount: r.IncludeInCount, PaidAt: r.PaidAt, SessionClosed: r.SessionClosed,
			DrawerExtra: r.DrawerExtra,
		}
	}
	return out, nil
}

func (s *BackofficeService) getExpense(ctx context.Context, id int64) (db.Expense, error) {
	exp, err := s.store.QC(ctx).GetExpense(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return exp, domain.ErrNotFound
		}
		return exp, err
	}
	return exp, nil
}

// ---- Helpers de fecha ----
// parseDate(*string) → pgtype.Date y dateStr viven en admin.go; aquí solo lo específico del gasto.

// parseDayOrToday: una fecha del formulario, cayendo a hoy cuando no viene. Las fechas del gasto
// son DÍAS (no instantes): la del documento y la de recepción las decide una persona mirando un
// papel, no el reloj del servidor.
func (s *BackofficeService) parseDayOrToday(ctx context.Context, v string) (time.Time, error) {
	if v == "" {
		// El día del NEGOCIO: en UTC, después de las 18:00 de México ya sería mañana (spec 047).
		return s.businessDate(ctx), nil
	}
	d, err := parseDate(&v)
	if err != nil {
		return time.Time{}, err
	}
	return d.Time, nil
}

// openShiftDay: el día de negocio del turno abierto que paga el gasto (la caja de su primer pago
// que la nombre) o, si no nombra caja, el de la caja principal.
func (s *BackofficeService) openShiftDay(ctx context.Context, payments []ExpensePaymentInput) (time.Time, bool, error) {
	q := s.store.QC(ctx)
	namesRegister := false
	for _, p := range payments {
		if p.RegisterID == nil {
			continue
		}
		namesRegister = true
		sess, err := q.GetOpenSessionByRegister(ctx, *p.RegisterID)
		if err == nil {
			return sess.BusinessDate.Time, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, false, err
		}
	}
	// La principal solo manda si ningún pago nombra caja. Un pago de otra caja sin turno —un
	// tercero, un gasto de otro día— no es de ese turno, y su día lo elige quien captura (spec 047).
	if namesRegister {
		return time.Time{}, false, nil
	}
	sess, err := q.GetOpenPrimarySession(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return sess.BusinessDate.Time, true, nil
}

// parseOptionalDay distingue "no viene" (válido: aún no se recibe) de "viene mal" (400).
func (s *BackofficeService) parseOptionalDay(v string) (time.Time, bool, error) {
	if v == "" {
		return time.Time{}, false, nil
	}
	d, err := parseDate(&v)
	if err != nil {
		return time.Time{}, false, err
	}
	return d.Time, true, nil
}

// firstName elige el nombre del artículo entre los dos posibles orígenes (ingrediente o
// producto). Los dos vienen de left joins y AMBOS son null en una línea no inventariable —
// resolverlo con un coalesce en SQL hacía que sqlc lo tipara no-nulable y reventaba al escanear.
func firstName(ingredient, product *string) *string {
	if ingredient != nil {
		return ingredient
	}
	return product
}

// bytesPtr convierte el string_agg de los métodos de pago (que sqlc tipa como []byte por venir
// de una subconsulta agregada) al *string de la vista.
func bytesPtr(b []byte) *string {
	if len(b) == 0 {
		return nil
	}
	s := string(b)
	return &s
}

// undoKeepCompensations deshace las compensaciones de «No mover» que siguen vivas en un gasto, con
// la misma fecha, conteo y sucursal que las dejó.
func undoKeepCompensations(ctx context.Context, q *db.Queries, expenseID, userID int64) error {
	rows, err := q.OpenKeepCompensations(ctx, &expenseID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		ing, cnt, exp, uid := r.IngredientID, r.StockCountID, expenseID, userID
		reason := fmt.Sprintf("compra anulada: deshace «ya contado en el conteo %d»", cnt)
		if err := q.InsertCompensationMovement(ctx, db.InsertCompensationMovementParams{
			IngredientID: &ing, Quantity: r.Qty.Neg(), ExpenseID: &exp, StockCountID: &cnt, UserID: &uid,
			Reason: &reason, BranchID: r.BranchID, EffectiveOn: r.Day,
		}); err != nil {
			return err
		}
	}
	return nil
}
