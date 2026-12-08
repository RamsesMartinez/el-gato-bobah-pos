package domain

import (
	"bytes"
	"crypto/md5" //nolint:gosec // la firma la fija DiDi (MD5 del cuerpo + secreto); no es una elección nuestra
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime"
	"net/url"
	"strconv"
	"strings"
)

// DiDiNotice es el sobre de un aviso de DiDi Food, leído SIN creerle: sirve para saber con qué
// llave verificar la firma (la tienda) y, ya verificado, qué hacer (el tipo y el pedido).
//
// Los identificadores van como TEXTO EXACTO. DiDi los manda como enteros de 64 bits (19 dígitos), y
// cualquier camino que los pase por float64 los corrompe en los últimos dígitos: el folio dejaría
// de conciliar con el reporte de DiDi y dos pedidos distintos podrían chocar.
type DiDiNotice struct {
	AppID          string
	AppShopID      string
	Type           string
	OrderID        string
	ApplyID        string
	DeliveryStatus string
	// Data son los bytes de `data` ya desenvueltos: DiDi lo manda como objeto o como texto con JSON
	// adentro («json or string» en su sección Webhooks).
	Data []byte
	raw  []byte
}

// Tipos de aviso de DiDi que el POS procesa. El resto se guarda crudo y se confirma.
const (
	DiDiOrderNew    = "orderNew"
	DiDiOrderCancel = "orderCancel"
)

// ParseDiDiNotice lee el sobre de JSON o de formulario (la documentación de DiDi menciona que el
// formato del cuerpo es configurable). Lo que no se puede enrutar —sin tipo, sin tienda, ids que no
// son enteros— es solicitud inválida: no hay a quién atribuirlo ni con qué llave verificarlo.
func ParseDiDiNotice(raw []byte, contentType string) (DiDiNotice, error) {
	n := DiDiNotice{raw: raw}
	var appID, data json.RawMessage
	if isForm(contentType) {
		v, err := url.ParseQuery(string(raw))
		if err != nil {
			return DiDiNotice{}, fmt.Errorf("%w: el formulario no se puede leer", ErrValidation)
		}
		appID = json.RawMessage(strconv.Quote(v.Get("app_id")))
		n.AppShopID, n.Type = v.Get("app_shop_id"), v.Get("type")
		data = json.RawMessage(v.Get("data"))
	} else {
		var s struct {
			AppID     json.RawMessage `json:"app_id"`
			AppShopID string          `json:"app_shop_id"`
			Type      string          `json:"type"`
			Data      json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return DiDiNotice{}, fmt.Errorf("%w: el cuerpo no es JSON", ErrValidation)
		}
		appID, data = s.AppID, s.Data
		n.AppShopID, n.Type = s.AppShopID, s.Type
	}
	n.Type = strings.TrimSpace(n.Type)
	if n.Type == "" || len(n.Type) > 100 {
		return DiDiNotice{}, fmt.Errorf("%w: el aviso no trae tipo", ErrValidation)
	}
	if n.AppShopID == "" || len(n.AppShopID) > 200 {
		return DiDiNotice{}, fmt.Errorf("%w: el aviso no trae tienda", ErrValidation)
	}
	var err error
	if n.AppID, err = exactID(appID); err != nil || n.AppID == "" {
		return DiDiNotice{}, fmt.Errorf("%w: app_id inválido", ErrValidation)
	}

	n.Data = unwrapData(data)
	var ids struct {
		OrderID        json.RawMessage `json:"order_id"`
		ApplyID        json.RawMessage `json:"apply_id"`
		DeliveryStatus json.RawMessage `json:"delivery_status"`
	}
	// `data` puede ser una lista (avisos de imágenes) o un objeto sin pedido: no es error, solo no
	// trae ids que leer.
	if len(n.Data) > 0 && n.Data[0] == '{' {
		if err := json.Unmarshal(n.Data, &ids); err != nil {
			return DiDiNotice{}, fmt.Errorf("%w: data ilegible", ErrValidation)
		}
	}
	if n.OrderID, err = exactID(ids.OrderID); err != nil {
		return DiDiNotice{}, fmt.Errorf("%w: order_id inválido", ErrValidation)
	}
	if n.ApplyID, err = exactID(ids.ApplyID); err != nil {
		return DiDiNotice{}, fmt.Errorf("%w: apply_id inválido", ErrValidation)
	}
	if n.DeliveryStatus, err = exactID(ids.DeliveryStatus); err != nil {
		return DiDiNotice{}, fmt.Errorf("%w: delivery_status inválido", ErrValidation)
	}
	return n, nil
}

func isForm(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && mt == "application/x-www-form-urlencoded"
}

// unwrapData devuelve el JSON de `data`, desenvolviendo el caso en que llega como texto.
func unwrapData(d json.RawMessage) []byte {
	d = bytes.TrimSpace(d)
	if len(d) > 0 && d[0] == '"' {
		var s string
		if json.Unmarshal(d, &s) == nil {
			return bytes.TrimSpace([]byte(s))
		}
	}
	return d
}

// exactID lee un identificador entero de DiDi como texto exacto, venga como número o como texto.
// Ausente o nulo es "" sin error; cualquier cosa que no sea un entero sin signo de 64 bits (un
// decimal, un exponente, un negativo) se rechaza en vez de redondearse.
func exactID(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	s := string(raw)
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return "", nil
		}
	}
	if _, err := strconv.ParseUint(s, 10, 64); err != nil {
		return "", fmt.Errorf("no es un entero de 64 bits: %w", err)
	}
	return s, nil
}

// EventKey es la llave con la que se deduplica el aviso. DiDi no manda identificador de evento: lo
// estable es el tipo y el pedido, más la solicitud (orderCancelApply llega 6 veces con el mismo
// apply_id) o el estado de reparto (deliveryStatus llega una vez por estado). Un aviso sin pedido
// lleva la huella del cuerpo: dos avisos idénticos son el mismo reintento.
func (n DiDiNotice) EventKey() string {
	if n.OrderID == "" {
		h := sha256.Sum256(n.raw)
		return n.Type + ":" + hex.EncodeToString(h[:16])
	}
	k := n.Type + ":" + n.OrderID
	if n.ApplyID != "" {
		k += ":" + n.ApplyID
	}
	if n.DeliveryStatus != "" {
		k += ":" + n.DeliveryStatus
	}
	return k
}

// VerificanDiDi dice si firma es MD5(cuerpo crudo + secreto) bajo alguna de las dos llaves.
//
// Mismo cuidado que Verifican: comparación en tiempo constante y las dos llaves SIEMPRE, sin
// cortocircuito. El cuerpo es el crudo: DiDi firma los bytes que mandó, y re-serializar cambia la
// firma. DiDi no firma ningún sello de tiempo, así que esto no protege contra reenvío: eso lo hace
// la llave de deduplicación.
func (l LlavesDeFirma) VerificanDiDi(cuerpo []byte, firma string) bool {
	recibida, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(firma)))
	if err != nil || len(recibida) != md5.Size {
		return false
	}
	ok := false
	for _, llave := range []string{l.Primaria, l.Secundaria} {
		if llave == "" {
			continue
		}
		h := md5.New() //nolint:gosec // algoritmo de firma fijado por DiDi
		h.Write(cuerpo)
		h.Write([]byte(llave))
		if subtle.ConstantTimeCompare(recibida, h.Sum(nil)) == 1 {
			ok = true
		}
	}
	return ok
}

// FirmarDiDiParaPrueba produce la firma que mandaría DiDi, para los avisos de prueba en local.
func FirmarDiDiParaPrueba(cuerpo []byte, secreto string) string {
	h := md5.New() //nolint:gosec // algoritmo de firma fijado por DiDi
	h.Write(cuerpo)
	h.Write([]byte(secreto))
	return hex.EncodeToString(h.Sum(nil))
}

// DiDiCancelReason traduce el motivo de rechazo del POS (su código de plataforma) al reason_id que
// acepta el Cancel Order de DiDi. Lo que DiDi no distingue va a «Other reason».
func DiDiCancelReason(platformCode string) int {
	switch platformCode {
	case "ITEM_AVAILABILITY":
		return 1010
	case "STORE_CLOSED":
		return 1020
	case "CAPACITY":
		return 1030
	default:
		return 1080
	}
}

// DiDiPlatformName es como se llama DiDi en `delivery_platforms` (semilla 0010). Es la llave con la
// que se encuentra su fábrica de cliente y su regla de dinero.
const DiDiPlatformName = "Didi"

// NewDiDiShopID genera el app_shop_id de una tienda nueva: «egb» + 24 hex (96 bits aleatorios). DiDi
// acepta letras y números sin espacios. Es lo único que identifica la tienda en un aviso antes de
// verificar la firma, así que no se deriva de nada adivinable (ni el id de la conexión ni la empresa).
func NewDiDiShopID() string {
	var b [12]byte
	_, _ = rand.Read(b[:]) // desde Go 1.24 no devuelve error: si la fuente falla, el proceso se detiene

	return "egb" + hex.EncodeToString(b[:])
}
