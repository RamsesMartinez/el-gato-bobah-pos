package domain

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func didiSign(body, secret string) string {
	s := md5.Sum([]byte(body + secret))
	return hex.EncodeToString(s[:])
}

// Un order_id de 19 dígitos no cabe en float64: 5764607801871631353 se vuelve ...1000 al pasar por
// JSON.parse (la documentación de DiDi lo advierte). El folio se guarda exacto o no concilia.
func TestDiDiNoticeKeepsSixtyFourBitIDsExact(t *testing.T) {
	cases := map[string]string{
		"número":        `{"app_id":5764607584567296012,"app_shop_id":"egb1","type":"orderCancel","timestamp":1,"data":{"order_id":5764607801871631353}}`,
		"texto":         `{"app_id":"5764607584567296012","app_shop_id":"egb1","type":"orderCancel","timestamp":1,"data":{"order_id":"5764607801871631353"}}`,
		"data en texto": `{"app_id":5764607584567296012,"app_shop_id":"egb1","type":"orderCancel","timestamp":1,"data":"{\"order_id\":5764607801871631353}"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			n, err := ParseDiDiNotice([]byte(body), "application/json")
			if err != nil {
				t.Fatal(err)
			}
			if n.OrderID != "5764607801871631353" {
				t.Fatalf("el folio se corrompió: %q", n.OrderID)
			}
			if n.AppID != "5764607584567296012" {
				t.Fatalf("el app_id se corrompió: %q", n.AppID)
			}
		})
	}
}

func TestDiDiNoticeFromForm(t *testing.T) {
	body := "app_id=5764607584567296012&app_shop_id=egb1&type=orderCancel&timestamp=1&data=%7B%22order_id%22%3A5764607801871631353%7D"
	n, err := ParseDiDiNotice([]byte(body), "application/x-www-form-urlencoded; charset=utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if n.OrderID != "5764607801871631353" || n.AppShopID != "egb1" || n.Type != "orderCancel" {
		t.Fatalf("formulario mal leído: %+v", n)
	}
}

func TestDiDiNoticeRejectsWhatCannotBeRouted(t *testing.T) {
	cases := map[string]string{
		"no es JSON":             `hola`,
		"sin tipo":               `{"app_id":1,"app_shop_id":"egb1","data":{}}`,
		"sin tienda":             `{"app_id":1,"type":"imageAuditStatus","data":[]}`,
		"app_id flotante":        `{"app_id":1.5,"app_shop_id":"egb1","type":"orderNew","data":{}}`,
		"order_id negativo":      `{"app_id":1,"app_shop_id":"egb1","type":"orderNew","data":{"order_id":-3}}`,
		"order_id con exponente": `{"app_id":1,"app_shop_id":"egb1","type":"orderNew","data":{"order_id":5.7e18}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseDiDiNotice([]byte(body), "application/json"); !errors.Is(err, ErrValidation) {
				t.Fatalf("debió rechazarse como solicitud inválida, salió %v", err)
			}
		})
	}
}

// DiDi no manda identificador de evento: la llave es tipo + pedido (+ solicitud o estado de reparto).
// orderCancelApply llega 6 veces con el mismo apply_id; deliveryStatus llega una vez por estado.
func TestDiDiEventKey(t *testing.T) {
	parse := func(body string) DiDiNotice {
		n, err := ParseDiDiNotice([]byte(body), "")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	nuevo := parse(`{"app_id":1,"app_shop_id":"s","type":"orderNew","data":{"order_id":77}}`)
	cancel := parse(`{"app_id":1,"app_shop_id":"s","type":"orderCancel","data":{"order_id":77}}`)
	if nuevo.EventKey() == cancel.EventKey() {
		t.Fatal("el aviso de cancelación se confundiría con el del pedido y se descartaría como repetido")
	}
	if nuevo.EventKey() != "orderNew:77" {
		t.Fatalf("llave inesperada %q", nuevo.EventKey())
	}
	a := parse(`{"app_id":1,"app_shop_id":"s","type":"orderCancelApply","data":{"order_id":77,"apply_id":9}}`)
	if a.EventKey() != "orderCancelApply:77:9" {
		t.Fatalf("llave de solicitud %q", a.EventKey())
	}
	d1 := parse(`{"app_id":1,"app_shop_id":"s","type":"deliveryStatus","data":{"order_id":77,"delivery_status":120}}`)
	d2 := parse(`{"app_id":1,"app_shop_id":"s","type":"deliveryStatus","data":{"order_id":77,"delivery_status":160}}`)
	if d1.EventKey() == d2.EventKey() {
		t.Fatal("dos estados de reparto distintos se tratarían como el mismo aviso")
	}
	u1 := parse(`{"app_id":1,"app_shop_id":"s","type":"shopStatus","data":{"biz_status":1}}`)
	u2 := parse(`{"app_id":1,"app_shop_id":"s","type":"shopStatus","data":{"biz_status":2}}`)
	if u1.EventKey() == u2.EventKey() || !strings.HasPrefix(u1.EventKey(), "shopStatus:") {
		t.Fatalf("un aviso sin pedido debe llevar la huella del cuerpo: %q %q", u1.EventKey(), u2.EventKey())
	}
	if len(u1.EventKey()) > 200 {
		t.Fatal("la llave rebasa el check de la tabla de avisos")
	}
}

func TestDiDiSignature(t *testing.T) {
	body := `{"app_id":1,"app_shop_id":"s","type":"orderNew","data":{"order_id":77}}`
	k := LlavesDeFirma{Primaria: "nuevo-secreto-0123456789"}
	good := didiSign(body, k.Primaria)
	if !k.VerificanDiDi([]byte(body), good) {
		t.Fatal("una firma correcta no validó")
	}
	if !k.VerificanDiDi([]byte(body), strings.ToUpper(good)) {
		t.Fatal("la firma en mayúsculas es la misma firma")
	}
	if k.VerificanDiDi([]byte(body+" "), good) {
		t.Fatal("un cuerpo re-serializado (un espacio de más) validó con la firma del original")
	}
	if k.VerificanDiDi([]byte(body), "") {
		t.Fatal("sin firma validó")
	}
	if k.VerificanDiDi([]byte(body), "zz") {
		t.Fatal("una firma que no es hex validó")
	}
	// Secreto rotado: lo firmado con el anterior sigue entrando mientras no se retire.
	rot := LlavesDeFirma{Primaria: "nuevo-secreto-0123456789", Secundaria: "viejo-secreto-0123456789"}
	if !rot.VerificanDiDi([]byte(body), didiSign(body, rot.Secundaria)) {
		t.Fatal("tras rotar el secreto, un aviso firmado con el anterior se rechazó")
	}
	if (LlavesDeFirma{}).VerificanDiDi([]byte(body), didiSign(body, "")) {
		t.Fatal("sin llave capturada, la firma del secreto vacío validó")
	}
}

func TestDiDiCancelReason(t *testing.T) {
	cases := map[string]int{"STORE_CLOSED": 1020, "ITEM_AVAILABILITY": 1010, "CAPACITY": 1030, "ADDRESS": 1080, "OTHER": 1080, "": 1080}
	for code, want := range cases {
		if got := DiDiCancelReason(code); got != want {
			t.Errorf("%q → %d, quería %d", code, got, want)
		}
	}
}

func TestNewDiDiShopID(t *testing.T) {
	a, b := NewDiDiShopID(), NewDiDiShopID()
	if a == b || len(a) != 27 || !strings.HasPrefix(a, "egb") || strings.ContainsAny(a, " ") {
		t.Fatalf("ids %q %q", a, b)
	}
}
