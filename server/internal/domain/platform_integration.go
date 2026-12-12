package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Conectar, consultar, cambiar y desconectar la tienda de una plataforma desde el POS (spec 116).

var (
	// ErrConnectAttemptInvalid: el regreso de la plataforma no corresponde a un inicio vigente de
	// esta misma persona en esta misma empresa (desconocido, vencido, ya usado o ajeno).
	ErrConnectAttemptInvalid = errors.New("esta conexión ya no es válida: empieza de nuevo")
	// ErrPlatformAuthorizationDenied: la persona canceló o no dio permiso en la plataforma.
	ErrPlatformAuthorizationDenied = errors.New("no se dio permiso en la plataforma")
	// ErrPlatformStoreNotConnected: la plataforma dice que la tienda ya no está conectada a la app.
	ErrPlatformStoreNotConnected = errors.New("esta tienda ya no está conectada en la plataforma")
	// ErrPlatformStoreRoleRequired: quien conecta no es administrador ni gerente de la tienda en la
	// plataforma; las credenciales de la app están bien.
	ErrPlatformStoreRoleRequired = errors.New("hace falta un usuario administrador o gerente de esa tienda")
	// ErrPlatformStoreTaken: la tienda está activa en otro negocio de este sistema. Con la misma
	// tienda en dos, sus avisos se vuelven ambiguos y dejan de entrar en los dos.
	ErrPlatformStoreTaken = errors.New("esa tienda ya está conectada en otro negocio")
	// ErrPlatformStoreStillConnected: quitar del POS una tienda que la plataforma sigue mandando.
	ErrPlatformStoreStillConnected = errors.New("primero desconecta la tienda de la plataforma")
)

// PendingOrdersError: no se desconecta una tienda con pedidos por aceptar; dice cuántos.
type PendingOrdersError struct{ Count int64 }

func (e PendingOrdersError) Error() string {
	return fmt.Sprintf("hay %d pedidos por aceptar de esta tienda", e.Count)
}

// ErrPlatformStoreHasPendingOrders es el sentinel con el que se reconoce un PendingOrdersError.
var ErrPlatformStoreHasPendingOrders = errors.New("hay pedidos por aceptar de esta tienda")

func (e PendingOrdersError) Is(target error) bool { return target == ErrPlatformStoreHasPendingOrders }

// ConnectAttemptTTL: cuánto viven el inicio de una conexión y la autorización de la persona.
const ConnectAttemptTTL = 10 * time.Minute

// MerchantStore es una tienda de la cuenta de quien autorizó, para elegir cuál se conecta.
type MerchantStore struct {
	ExternalStoreID  string `json:"externalStoreId"`
	Name             string `json:"name"`
	Address          string `json:"address"`
	AlreadyConnected bool   `json:"alreadyConnected"`
	// BranchName: la sucursal a la que se liga (la de la conexión que ya existía, o la del negocio).
	BranchName string `json:"branchName"`
}

// PlatformIntegration es la configuración de la integración de una tienda, en lo que le sirve a
// quien opera. Vive en la plataforma; no se guarda.
type PlatformIntegration struct {
	ConnectionID     int64     `json:"connectionId"`
	OrdersEnabled    bool      `json:"ordersEnabled"`
	DeliveryNotices  bool      `json:"deliveryNotices"`
	ManualAcceptance bool      `json:"manualAcceptance"`
	CheckedAt        time.Time `json:"checkedAt"`
}

// NewOAuthToken da 32 bytes aleatorios en base64url: el `state` y el verificador PKCE, y el id de
// la autorización. 256 bits no se adivinan.
func NewOAuthToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read no falla desde Go 1.24
	return base64.RawURLEncoding.EncodeToString(b)
}

// PKCEChallenge es el desafío S256 de un verificador (RFC 7636 §4.2).
func PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// DisconnectConfirmed: lo escrito coincide con el nombre de la tienda sin contar mayúsculas ni
// espacios de más. En una tableta el teclado pone mayúscula inicial sola y un espacio doble no se
// ve; exigir la letra exacta bloquearía a quien sí quiere desconectar.
func DisconnectConfirmed(label, typed string) bool {
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	l := norm(label)
	return l != "" && l == norm(typed)
}

var merchantStoreID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)

// ValidMerchantStoreID: el id viaja dentro de la ruta de la plataforma, y uno con `/`, `%` o `..`
// apuntaría a otra.
func ValidMerchantStoreID(id string) bool { return merchantStoreID.MatchString(id) }
