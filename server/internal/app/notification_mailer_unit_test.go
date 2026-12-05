package app

import (
	"errors"
	"testing"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/mailtpl"
)

// Un insumo y un producto con el mismo nombre se pisaban en el correo: el renglón del producto salía
// con el proveedor y la compra sugerida del insumo, porque la lista de compra se buscaba por nombre.
func TestTheEmailFindsThePurchaseByItemNotByName(t *testing.T) {
	buy := buyIndex([]ShoppingLine{
		{ItemType: "ingrediente", ID: 7, Name: "Arizona", Supplier: "Bodega del insumo"},
		{ItemType: "producto", ID: 7, Name: "Arizona", Supplier: "Distribuidora del producto"},
	})
	m := &NotificationMailer{}
	got := m.item(mailItem{kind: string(domain.KindStockOut), name: "Arizona", key: -7}, buy)
	if got.Supplier != "Distribuidora del producto" {
		t.Fatalf("el producto salió con el proveedor %q", got.Supplier)
	}
	got = m.item(mailItem{kind: string(domain.KindStockOut), name: "Arizona", key: 7}, buy)
	if got.Supplier != "Bodega del insumo" {
		t.Fatalf("el insumo salió con el proveedor %q", got.Supplier)
	}
}

// Con el correo apagado, «Enviarme por correo» respondía 500: el error no era el que la API sabe
// decir («el correo no está configurado»).
func TestMailOffIsTheErrorTheAPIKnows(t *testing.T) {
	sent := 0
	send := MailSender(func() bool { return false }, func(string, mailtpl.Message) error { sent++; return nil })
	if err := send([]string{"a@ejemplo.mx"}, mailtpl.Message{}); !errors.Is(err, ErrMailDisabled) || sent != 0 {
		t.Fatalf("correo apagado: %v (enviados %d)", err, sent)
	}
	on := MailSender(func() bool { return true }, func(string, mailtpl.Message) error { sent++; return nil })
	if err := on([]string{"a@ejemplo.mx", "b@ejemplo.mx"}, mailtpl.Message{}); err != nil || sent != 2 {
		t.Fatalf("correo encendido: %v (enviados %d)", err, sent)
	}
}

// «Todos» trae la lista de cada almacén en su orden, sin reordenar: lo sin proveedor de Local llega
// antes que lo con proveedor de Bodega. El grupo «Sin lugar de compra» igual va al final del correo.
func TestTheEmailPutsWithoutSupplierLast(t *testing.T) {
	got := supplierGroups([]ShoppingLine{
		{Name: "Jarabe", Supplier: ""},
		{Name: "Bolsa", Supplier: "Desechables"},
		{Name: "Leche", Supplier: "Lácteos"},
		{Name: "Popotes", Supplier: "Desechables"},
	})
	want := []string{"Desechables", "Lácteos", withoutSupplier}
	if len(got) != len(want) {
		t.Fatalf("grupos = %v; quiere %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("grupos = %v; quiere %v", got, want)
		}
	}
}
