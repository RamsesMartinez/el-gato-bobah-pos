package domain

import (
	"fmt"
	"slices"
	"time"
)

// AuditAction es una acción que deja huella en la bitácora. El texto se guarda como dato, por eso
// va en inglés y no cambia: renombrarla vuelve inbuscable lo ya guardado.
type AuditAction string

// AuditGroup es el grupo con el que la bitácora cuenta y filtra las acciones.
type AuditGroup string

const (
	AuditGroupMoney      AuditGroup = "money"
	AuditGroupCancel     AuditGroup = "cancel"
	AuditGroupPrice      AuditGroup = "price"
	AuditGroupCash       AuditGroup = "cash"
	AuditGroupAttendance AuditGroup = "attendance"
)

// AllAuditGroups devuelve los grupos en el orden en que la bitácora los muestra.
func AllAuditGroups() []AuditGroup {
	return []AuditGroup{AuditGroupMoney, AuditGroupCancel, AuditGroupPrice, AuditGroupCash, AuditGroupAttendance}
}

// auditActions es la lista blanca, en orden, con el grupo de cada acción. Una devolución, un pago
// devuelto o una merma son dinero que sale: van con las cancelaciones, no con los cobros.
var auditActions = []struct {
	action AuditAction
	group  AuditGroup
}{
	{"order.created", AuditGroupMoney},
	{"order.lines_added", AuditGroupMoney},
	{"order.line_removed", AuditGroupCancel},
	{"order.lines_moved", AuditGroupMoney},
	{"order.delivered", AuditGroupMoney},
	{"order.cancelled", AuditGroupCancel},
	{"order.discount_set", AuditGroupMoney},
	{"order.platform_ref_set", AuditGroupMoney},
	// Spec 100: corregir lo cobrado de un pedido de plataforma (también en un turno cerrado) y cambiar
	// las opciones de un renglón ya guardado. Mueven dinero o inventario de un pedido que ya existía.
	{"order.charge_corrected", AuditGroupMoney},
	{"order.line_modifiers_changed", AuditGroupMoney},
	{"payment.charged", AuditGroupMoney},
	{"payment.voided", AuditGroupCancel},
	{"payment.bounced", AuditGroupCancel},
	{"payment.refunded", AuditGroupCancel},
	{"stock.written_off", AuditGroupCancel},
	{"cash.opened", AuditGroupCash},
	{"cash.closed", AuditGroupCash},
	{AuditSettingsCashTolerance, AuditGroupCash},
	// Spec 046: quien abrió se fue sin marcar su salida y alguien con permiso cerró la caja; su
	// entrada quedó «sin salida».
	{"cash.closed_without_opener_clock_out", AuditGroupCash},
	// Spec 101: en «avisar», se cerró con la entrada de quien abrió todavía abierta (no se tocó).
	{AuditCashClosedWithOpenerClockedIn, AuditGroupCash},
	{AuditSettingsCashCloseOpenerMode, AuditGroupCash},
	{AuditSettingsChargeWithoutRegister, AuditGroupCash},
	{"cash.movement", AuditGroupCash},
	{"cash.movement_corrected", AuditGroupCash},
	// #290: correcciones de un corte cerrado (spec 082, fase 3).
	{"cash.session_adjusted", AuditGroupCash},
	{"cash.session_adjustment_reversed", AuditGroupCash},
	{"expense.created", AuditGroupCash},
	{"expense.paid", AuditGroupCash},
	{"expense.cancelled", AuditGroupCash},
	{"tip.paid_out", AuditGroupCash},
	{"price.set", AuditGroupPrice},
	{"price.deleted", AuditGroupPrice},
	{"price.synced", AuditGroupPrice},
	{"attendance.clock_in", AuditGroupAttendance},
	{"attendance.clock_out", AuditGroupAttendance},
	{"attendance.corrected", AuditGroupAttendance},
	{"attendance.manual_entry", AuditGroupAttendance},
	{"attendance.settings_changed", AuditGroupAttendance},
	{"attendance.schedule_set", AuditGroupAttendance},
	{"user.tracks_attendance_changed", AuditGroupAttendance},
	// Roles por empresa (spec 068): quién puede qué es una decisión sobre el personal, como si lleva
	// asistencia. Ningún grupo nuevo: la rejilla de la bitácora es una disposición de tableta.
	{"role.created", AuditGroupAttendance},
	{"role.renamed", AuditGroupAttendance},
	{"role.permissions_changed", AuditGroupAttendance},
	{"role.reset", AuditGroupAttendance},
	{"role.deactivated", AuditGroupAttendance},
	{"role.reactivated", AuditGroupAttendance},
	{"role.deleted", AuditGroupAttendance},
	{"user.role_changed", AuditGroupAttendance},
	// La puerta para agentes (spec 072): quién tiene una llave y qué hizo con ella. Con los roles,
	// porque es una decisión sobre el acceso del personal.
	{AuditAPITokenCreated, AuditGroupAttendance},
	{AuditAPITokenRevoked, AuditGroupAttendance},
	{AuditMCPToolCalled, AuditGroupAttendance},
	{"payment.terminal_changed", AuditGroupMoney},
	// Qué resta un producto (spec 037). Va con los precios porque es configuración del menú: un
	// grupo propio cambiaría la rejilla de contadores de la bitácora, pensada para la tableta.
	{AuditProductConsumptionMode, AuditGroupPrice},
	{AuditProductSalesChanged, AuditGroupPrice},
	// Compras al almacén (spec 038). Recibir y corregir van con los demás gastos; el conteo con lo
	// dado por perdido, que también reescribe lo guardado; el método de costeo con los precios. Ningún
	// grupo nuevo: la rejilla de la bitácora es una disposición de tableta.
	{AuditExpenseReceived, AuditGroupCash},
	// El arqueo por hora (spec 048): con los demás movimientos de caja.
	{AuditExpenseCountChanged, AuditGroupCash},
	{AuditCashOpeningBackdated, AuditGroupCash},
	{AuditExpenseStockCorrected, AuditGroupCash},
	{AuditStockCounted, AuditGroupCancel},
	{AuditSettingsCostingMethod, AuditGroupPrice},
	// Lo que se echó a perder (spec 039): con lo dado por perdido. El tope de aprobación, con los
	// precios, como el método de costeo.
	{AuditWasteRecorded, AuditGroupCancel},
	{AuditWasteApproved, AuditGroupCancel},
	{AuditWasteRejected, AuditGroupCancel},
	{AuditWasteUndone, AuditGroupCancel},
	// Avisos de inventario (spec 084): «se acabó» con lo dado por perdido, como la merma; la
	// configuración de alertas y de destinatarios, con los precios, como la del almacén.
	{AuditStockOutReported, AuditGroupCancel},
	{AuditStockOutUndone, AuditGroupCancel},
	{AuditLowStockConfigured, AuditGroupPrice},
	{AuditNotificationRecipientsChanged, AuditGroupPrice},
	{AuditNotificationResolved, AuditGroupCancel},
	{AuditSettingsWasteThreshold, AuditGroupPrice},
	{AuditSettingsCountLimits, AuditGroupPrice},
	{AuditSettingsExpectedWaste, AuditGroupPrice},
	{AuditProductExpectedWaste, AuditGroupPrice},
	{AuditIngredientExpectedWaste, AuditGroupPrice},
	{AuditSettingsExpectedWasteDeducts, AuditGroupPrice},
	// Artículos del almacén (spec 042): configuración, con los precios, como el costeo. El costo
	// corregido también. Ningún grupo nuevo, por la misma razón que la 038.
	{AuditIngredientCreated, AuditGroupPrice},
	{AuditIngredientUpdated, AuditGroupPrice},
	{AuditIngredientArchived, AuditGroupPrice},
	{AuditIngredientReactivated, AuditGroupPrice},
	{AuditIngredientCostCorrected, AuditGroupPrice},
	{AuditIngredientUnitChanged, AuditGroupPrice},
	{AuditIngredientUnitChangedDetail, AuditGroupPrice},
	{AuditIngredientDensitySet, AuditGroupPrice},
	{AuditIngredientDensityCleared, AuditGroupPrice},
	{AuditPresentationTareSet, AuditGroupPrice},
	{AuditIngredientReplaced, AuditGroupPrice},
	{AuditPresentationCreated, AuditGroupPrice},
	{AuditPresentationUpdated, AuditGroupPrice},
	{AuditPresentationRetired, AuditGroupPrice},
	// Un aviso del conteo (spec 042): con lo dado por perdido, como el conteo.
	{AuditCountConfirmAsked, AuditGroupCancel},
	// Renglones excluidos y caja que vende (spec 049): con los demás gastos y cajas.
	{AuditExpenseItemExcluded, AuditGroupCash},
	{AuditCashSellingRegisterChanged, AuditGroupCash},
	// Editar un gasto ya guardado (spec 053): con los demás gastos.
	{AuditExpenseEdited, AuditGroupCash},
	// Unir insumos (spec 056): configuración del almacén, con el reemplazo.
	{AuditIngredientMerged, AuditGroupPrice},
	{AuditIngredientMergedInto, AuditGroupPrice},
	// Fotos del catálogo (spec 091): configuración del menú, con los precios.
	{AuditProductImageSet, AuditGroupPrice},
	{AuditProductImageRemoved, AuditGroupPrice},
	{AuditCategoryImageSet, AuditGroupPrice},
	{AuditCategoryImageRemoved, AuditGroupPrice},
	{AuditCategoryFamilySet, AuditGroupPrice},
	// Almacenes (spec 094): configuración del almacén, con los insumos.
	{AuditWarehouseCreated, AuditGroupPrice},
	{AuditWarehouseUpdated, AuditGroupPrice},
	{AuditWarehouseArchived, AuditGroupPrice},
	{AuditWarehouseRestored, AuditGroupPrice},
	{AuditTransferCreated, AuditGroupPrice},
	// Alta y edición de categorías del menú (spec 099): configuración del menú, con su familia.
	{AuditCategoryCreated, AuditGroupPrice},
	{AuditCategoryUpdated, AuditGroupPrice},
	// Reenviar un reporte por correo (spec 103): datos del negocio que salen a un correo; va con caja,
	// donde vive el reporte más reenviado (el resumen del cierre).
	{AuditReportResent, AuditGroupCash},
	// El sonido del aviso de pedido entrante (spec 112): configuración, con los precios, como el resto.
	{AuditSettingsIncomingSound, AuditGroupPrice},
	// Estado de la tienda de plataforma (spec 115): operación del día, como los pedidos.
	{AuditPlatformStorePaused, AuditGroupMoney},
	{AuditPlatformStoreReopened, AuditGroupMoney},
	{AuditPlatformStorePrepTimeChanged, AuditGroupMoney},
	// La integración de la tienda con la plataforma (spec 116): configuración, con los precios.
	{AuditPlatformStoreConnected, AuditGroupPrice},
	{AuditPlatformStoreIntegrationChanged, AuditGroupPrice},
	{AuditPlatformStoreDisconnected, AuditGroupPrice},
	{AuditPlatformStoreMenuManagerChanged, AuditGroupPrice},
	{AuditPlatformStoreMenuUploaded, AuditGroupPrice},
	{AuditPlatformStoreMenuRestored, AuditGroupPrice},
}

const (
	// AuditExpenseItemExcluded: un renglón de compra se excluyó o se volvió a incluir.
	AuditExpenseItemExcluded AuditAction = "expense.item_excluded"
	// AuditCashSellingRegisterChanged: la venta pasó a otra caja.
	AuditCashSellingRegisterChanged AuditAction = "cash.selling_register_changed"
	// AuditExpenseEdited: se corrigió un gasto ya guardado: su encabezado, renglones agregados o
	// quitados, su importe y las decisiones ante un conteo.
	AuditExpenseEdited AuditAction = "expense.edited"
	// AuditExpenseCancelled: se anuló un gasto, con su motivo y dónde estaba cada pago (#216).
	AuditExpenseCancelled AuditAction = "expense.cancelled"
)

const (
	// AuditIngredientCreated: se dio de alta un artículo del almacén.
	AuditIngredientCreated AuditAction = "ingredient.created"
	// AuditIngredientUpdated: cambió el nombre, la categoría, el lugar o el mínimo de un artículo.
	AuditIngredientUpdated AuditAction = "ingredient.updated"
	// AuditIngredientArchived: un artículo dejó de ofrecerse.
	AuditIngredientArchived AuditAction = "ingredient.archived"
	// AuditIngredientReactivated: un artículo archivado volvió a ofrecerse.
	AuditIngredientReactivated AuditAction = "ingredient.reactivated"
	// AuditIngredientCostCorrected: se corrigió a mano el costo de un artículo.
	AuditIngredientCostCorrected AuditAction = "ingredient.cost_corrected"
	// AuditIngredientUnitChanged: cambió en qué se mide un artículo, en el mismo artículo.
	AuditIngredientUnitChanged AuditAction = "ingredient.unit_changed"
	// AuditIngredientUnitChangedDetail: los valores originales de una tabla convertida por un cambio
	// de unidad, ligados al evento principal por su batch_id. Partido para no crecer sin tope.
	AuditIngredientUnitChangedDetail AuditAction = "ingredient.unit_changed.detail"
	// AuditIngredientReplaced: un artículo se reemplazó por otro en otra unidad y quedó archivado.
	AuditIngredientReplaced AuditAction = "ingredient.replaced"
	// AuditIngredientMerged: se unieron otros insumos en éste (el destino).
	AuditIngredientMerged AuditAction = "ingredient.merged"
	// AuditIngredientMergedInto: este insumo se unió a otro y quedó archivado (cada origen).
	AuditIngredientMergedInto AuditAction = "ingredient.merged_into"
	// AuditWarehouseCreated: se dio de alta un almacén en una sucursal (spec 094).
	AuditWarehouseCreated AuditAction = "warehouse.created"
	// AuditWarehouseUpdated: cambió el nombre de un almacén o cuál es el de venta.
	AuditWarehouseUpdated AuditAction = "warehouse.updated"
	// AuditWarehouseArchived: se archivó un almacén vacío.
	AuditWarehouseArchived AuditAction = "warehouse.archived"
	// AuditWarehouseRestored: se reactivó un almacén archivado.
	AuditWarehouseRestored AuditAction = "warehouse.restored"
	// AuditTransferCreated: se movió mercancía entre almacenes de una sucursal (spec 094).
	AuditTransferCreated AuditAction = "transfer.created"
	// AuditIngredientDensitySet: se puso o se rehízo la densidad de un artículo (spec 058), con el
	// método y los datos de la pesada o de la etiqueta.
	AuditIngredientDensitySet AuditAction = "ingredient.density_set"
	// AuditIngredientDensityCleared: se quitó la densidad de un artículo.
	AuditIngredientDensityCleared AuditAction = "ingredient.density_cleared"
	// AuditPresentationTareSet: cambió lo que pesa vacío un empaque.
	AuditPresentationTareSet AuditAction = "presentation.tare_set"
	// AuditPresentationCreated: se agregó un empaque a un artículo.
	AuditPresentationCreated AuditAction = "presentation.created"
	// AuditPresentationUpdated: cambió el nombre o la cantidad de un empaque.
	AuditPresentationUpdated AuditAction = "presentation.updated"
	// AuditPresentationRetired: un empaque dejó de llegar así, o volvió.
	AuditPresentationRetired AuditAction = "presentation.retired"
	// AuditCountConfirmAsked: el conteo pidió confirmar una cifra fuera de lo razonable. Deja rastro de
	// quien prueba cifras para adivinar lo esperado (riesgo aceptado por el dueño, spec 042).
	AuditCountConfirmAsked AuditAction = "stock.count_confirm_asked"
)

// AuditProductConsumptionMode: cambió qué resta un producto al venderse.
const AuditProductConsumptionMode AuditAction = "product.consumption_mode"

// AuditProductSalesChanged: cambió dónde se vende un producto o su «vender sin existencia» (spec 092).
const AuditProductSalesChanged AuditAction = "product.sales_changed"

const (
	// AuditExpenseCountChanged: alguien cambió si un pago de gasto ya registrado entra al arqueo.
	AuditExpenseCountChanged AuditAction = "expense.count_changed"
	// AuditCashOpeningBackdated: un corte se abrió desde una hora anterior a la actual.
	AuditCashOpeningBackdated AuditAction = "cash.opening_backdated"
	// AuditExpenseReceived: llegó mercancía de una compra y sumó a lo guardado.
	AuditExpenseReceived AuditAction = "expense.received"
	// AuditExpenseStockCorrected: se corrigió, agregó, cerró o revirtió lo que llegó de una compra.
	AuditExpenseStockCorrected AuditAction = "expense.stock_corrected"
	// AuditStockCounted: se cerró un conteo y lo guardado quedó con lo contado.
	AuditStockCounted AuditAction = "stock.counted"
	// AuditSettingsCostingMethod: cambió el método de costeo o la palabra del almacén.
	AuditSettingsCostingMethod AuditAction = "settings.costing_method"
	// AuditWasteRecorded: se registró algo que se echó a perder (restó o quedó por aprobar).
	AuditWasteRecorded AuditAction = "waste.recorded"
	// AuditWasteApproved: se aprobó una merma que pasaba el tope, y restó.
	AuditWasteApproved AuditAction = "waste.approved"
	// AuditWasteRejected: se rechazó una merma por aprobar; nunca restó.
	AuditWasteRejected AuditAction = "waste.rejected"
	// AuditWasteUndone: se deshizo una merma y volvió lo que había restado.
	AuditWasteUndone AuditAction = "waste.undone"
	// AuditStockOutReported: alguien avisó que algo se acabó (spec 084); la existencia quedó en 0.
	AuditStockOutReported AuditAction = "stock.out_reported"
	// AuditStockOutUndone: se deshizo un «se acabó» y volvió lo que había restado.
	AuditStockOutUndone AuditAction = "stock.out_undone"
	// AuditLowStockConfigured: cambió la configuración de alertas de un artículo (encender, apagar,
	// mínimo, eventos).
	AuditLowStockConfigured AuditAction = "stock.low_stock_configured"
	// AuditNotificationRecipientsChanged: cambió quién recibe los avisos de inventario por correo.
	AuditNotificationRecipientsChanged AuditAction = "notification.recipients_changed"
	// AuditNotificationResolved: alguien cerró un aviso a mano («ya llegó», alta, otro nombre, descartar).
	AuditNotificationResolved AuditAction = "notification.resolved"
	// AuditSettingsCashTolerance: cambió la tolerancia de diferencia de caja (#290, fase 4). Reclasifica
	// los cortes «por explicar» pasados, por eso queda quién y de cuánto a cuánto.
	AuditSettingsCashTolerance AuditAction = "settings.cash_tolerance"
	// AuditSettingsCashCloseOpenerMode: cambió lo que hace el cierre si quien abrió no marcó su
	// salida (spec 101): avisar o bloquear.
	AuditSettingsCashCloseOpenerMode AuditAction = "settings.cash_close_opener_mode"
	// AuditSettingsChargeWithoutRegister: el negocio empezó o dejó de cobrar sin abrir caja (spec 110).
	AuditSettingsChargeWithoutRegister AuditAction = "settings.charge_without_register"
	// AuditCashClosedWithOpenerClockedIn: en «avisar», la caja se cerró con la entrada de quien la
	// abrió todavía abierta; el sujeto es esa persona y su entrada no se tocó.
	AuditCashClosedWithOpenerClockedIn AuditAction = "cash.closed_with_opener_clocked_in"
	// AuditSettingsExpectedWaste: cambió la merma general de la empresa (spec 096); mueve el costo de
	// todo producto con receta que no tenga la suya. Nulo = sin merma general.
	AuditSettingsExpectedWaste AuditAction = "settings.expected_waste"
	// AuditProductExpectedWaste: cambió la merma propia de un producto; nulo = usa la general.
	AuditProductExpectedWaste AuditAction = "product.expected_waste"
	// AuditIngredientExpectedWaste: cambió la merma de un artículo; nulo = sin captura, 0 = capturada en 0.
	AuditIngredientExpectedWaste AuditAction = "ingredient.expected_waste"
	// AuditSettingsExpectedWasteDeducts: se encendió o apagó que la merma esperada descuente del almacén.
	AuditSettingsExpectedWasteDeducts AuditAction = "settings.expected_waste_deducts"
	// AuditSettingsWasteThreshold: cambió el tope a partir del cual una merma espera aprobación.
	AuditSettingsWasteThreshold AuditAction = "settings.waste_threshold"
	// AuditSettingsCountLimits: cambiaron los límites del conteo (máximo y cifra para confirmar).
	AuditSettingsCountLimits AuditAction = "settings.count_limits_changed"
	// AuditSettingsIncomingSound: cambió cómo suena el aviso de pedido entrante (spec 112).
	AuditSettingsIncomingSound AuditAction = "settings.incoming_sound"
)

const (
	// AuditAPITokenCreated: alguien creó un token para un agente (spec 072).
	AuditAPITokenCreated AuditAction = "api_token.created"
	// AuditAPITokenRevoked: se revocó un token.
	AuditAPITokenRevoked AuditAction = "api_token.revoked"
	// AuditMCPToolCalled: un agente llamó una herramienta, leyera o escribiera.
	AuditMCPToolCalled AuditAction = "mcp.tool_called"
)

// AllAuditActions devuelve la lista blanca de acciones, en orden fijo.
func AllAuditActions() []AuditAction {
	out := make([]AuditAction, len(auditActions))
	for i, a := range auditActions {
		out[i] = a.action
	}
	return out
}

// ValidAuditAction dice si `s` es una acción de la lista blanca.
func ValidAuditAction(s string) bool {
	return slices.Contains(AllAuditActions(), AuditAction(s))
}

// AuditGroupOf devuelve el grupo de una acción.
func AuditGroupOf(a AuditAction) (AuditGroup, bool) {
	for _, x := range auditActions {
		if x.action == a {
			return x.group, true
		}
	}
	return "", false
}

// ActionsOfGroup devuelve las acciones de un grupo, para filtrar la bitácora por él.
func ActionsOfGroup(g AuditGroup) []AuditAction {
	var out []AuditAction
	for _, x := range auditActions {
		if x.group == g {
			out = append(out, x.action)
		}
	}
	return out
}

// ActorKind dice quién hizo la acción: una persona, una plataforma de reparto o el sistema.
type ActorKind string

const (
	ActorUser     ActorKind = "user"
	ActorPlatform ActorKind = "platform"
	ActorSystem   ActorKind = "system"
)

// AuditEvent es una acción a registrar. El origen (IP, aparato) lo agrega quien la registra.
type AuditEvent struct {
	Action        AuditAction
	ActorKind     ActorKind
	ActorUserID   *int64
	ActorLabel    string
	EntityType    string
	EntityID      int64
	OrderID       *int64
	SubjectUserID *int64
	BranchID      *int64
	Before        any
	After         any
}

// Validate adelanta los checks de la base para que el error salga con nombre y no como un 23514.
func (e AuditEvent) Validate() error {
	if !ValidAuditAction(string(e.Action)) {
		return fmt.Errorf("%w: acción de auditoría desconocida %q", ErrValidation, e.Action)
	}
	switch e.ActorKind {
	case ActorUser:
		if e.ActorUserID == nil {
			return fmt.Errorf("%w: una acción de persona necesita a la persona", ErrValidation)
		}
	case ActorPlatform, ActorSystem:
		if e.ActorUserID != nil {
			return fmt.Errorf("%w: una acción de %s no lleva persona", ErrValidation, e.ActorKind)
		}
	default:
		return fmt.Errorf("%w: autor desconocido %q", ErrValidation, e.ActorKind)
	}
	if e.EntityType == "" {
		return fmt.Errorf("%w: el evento no dice sobre qué fue", ErrValidation)
	}
	return nil
}

// Tamaños de página de la bitácora. Una lista corta y fija: la pantalla ofrece estos dos.
var auditPageSizes = []int{25, 50}

// maxAuditPage acota la página: sin tope, página × tamaño desborda el offset y la consulta
// responde 500 en vez de 400.
const maxAuditPage = 10_000

// maxAuditRange acota el rango de una consulta a la bitácora.
const maxAuditRange = 366 * 24 * time.Hour

// AuditFilter es lo que la bitácora general deja filtrar. From y To son días del negocio, ambos
// incluidos.
type AuditFilter struct {
	From, To    time.Time
	ActorUserID *int64
	Action      string
	Group       AuditGroup
	DeviceKey   string
	Page, Size  int
}

// Validate rechaza cualquier filtro mal formado en vez de caer a un default.
func (f AuditFilter) Validate() error {
	if !slices.Contains(auditPageSizes, f.Size) {
		return fmt.Errorf("%w: tamaño de página inválido", ErrValidation)
	}
	if f.Page < 0 || f.Page > maxAuditPage {
		return fmt.Errorf("%w: página inválida", ErrValidation)
	}
	if f.From.IsZero() || f.To.IsZero() || f.To.Before(f.From) {
		return fmt.Errorf("%w: el rango de fechas no es válido", ErrValidation)
	}
	if f.To.Sub(f.From) > maxAuditRange {
		return fmt.Errorf("%w: el rango no puede pasar de un año", ErrValidation)
	}
	if f.Action != "" && !ValidAuditAction(f.Action) {
		return fmt.Errorf("%w: acción desconocida", ErrValidation)
	}
	if f.Group != "" && !slices.Contains(AllAuditGroups(), f.Group) {
		return fmt.Errorf("%w: tipo de acción desconocido", ErrValidation)
	}
	if f.DeviceKey != "" && !deviceKeyRe.MatchString(f.DeviceKey) {
		return fmt.Errorf("%w: clave de aparato inválida", ErrValidation)
	}
	return nil
}

// Actions es la lista de acciones por la que se filtra, o nil si no se filtra por acción.
func (f AuditFilter) Actions() []AuditAction {
	if f.Group == "" && f.Action == "" {
		return nil
	}
	if f.Group == "" {
		return []AuditAction{AuditAction(f.Action)}
	}
	of := ActionsOfGroup(f.Group)
	if f.Action == "" {
		return of
	}
	if slices.Contains(of, AuditAction(f.Action)) {
		return []AuditAction{AuditAction(f.Action)}
	}
	return []AuditAction{}
}

// Fotos del catálogo (spec 091). Antes y después son la URL de la foto (o la familia).
const (
	AuditProductImageSet      AuditAction = "product.image_set"
	AuditProductImageRemoved  AuditAction = "product.image_removed"
	AuditCategoryImageSet     AuditAction = "category.image_set"
	AuditCategoryImageRemoved AuditAction = "category.image_removed"
	AuditCategoryFamilySet    AuditAction = "category.family_set"
)

// Alta y edición de categorías (spec 099). Antes y después llevan solo los campos que cambiaron.
const (
	AuditCategoryCreated AuditAction = "category.created"
	AuditCategoryUpdated AuditAction = "category.updated"
	// AuditReportResent: alguien reenvió por correo un reporte de un día (qué, de qué día, a quién).
	AuditReportResent AuditAction = "report.resent"
)

// Estado de la tienda de plataforma (spec 115). Sobre la conexión (`platform_connection`); el
// después lleva el nombre de la tienda para que la bitácora se lea sin cruzar tablas.
const (
	AuditPlatformStorePaused          AuditAction = "platform_store.paused"
	AuditPlatformStoreReopened        AuditAction = "platform_store.reopened"
	AuditPlatformStorePrepTimeChanged AuditAction = "platform_store.prep_time_changed"
)

// La integración de la tienda con la plataforma (spec 116). Sobre la conexión; nunca guardan el
// acceso de la persona que autorizó.
const (
	AuditPlatformStoreConnected          AuditAction = "platform_store.connected"
	AuditPlatformStoreIntegrationChanged AuditAction = "platform_store.integration_changed"
	AuditPlatformStoreDisconnected       AuditAction = "platform_store.disconnected"
)

// El menú de la tienda desde el POS (spec 123). Guardan cuántos cambios, nunca el menú.
const (
	AuditPlatformStoreMenuManagerChanged AuditAction = "platform_store.menu_manager_changed"
	AuditPlatformStoreMenuUploaded       AuditAction = "platform_store.menu_uploaded"
	AuditPlatformStoreMenuRestored       AuditAction = "platform_store.menu_restored"
)
