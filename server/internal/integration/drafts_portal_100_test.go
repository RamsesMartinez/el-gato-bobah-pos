//go:build integration

package integration

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/ramthedev/el-gato-bobah-pos/server/internal/app"
	"github.com/ramthedev/el-gato-bobah-pos/server/internal/domain"
)

// LA CUENTA DE PLATAFORMA CUADRA CONTRA EL PORTAL (spec 100, US4). Lleva el total que dice el portal y
// la diferencia contra el suyo, y una promoción con quién la paga. Las dos cosas viajan al pedido.
func TestDraftPortalTotalAndPromotion(t *testing.T) {
	t.Parallel()
	k := newDraftsKit(t)
	abrirCajaPrincipal(t, k.st, k.user)
	ramen := makeProduct(t, k.st, "Ramen portal", pesos("100"), false)
	uber := platformID(t, k.st, defaultCompanyID, "Uber Eats")
	if _, err := k.st.Pool.Exec(k.ctx, `update delivery_platforms set price_markup_pct = 0 where id = $1`, uber); err != nil {
		t.Fatal(err)
	}
	v := k.newDraft(t, addOf(ramen, "3")) // 300 en Uber, sin margen
	patch := func(t *testing.T, p app.DraftHeaderPatch) (*app.DraftView, error) {
		t.Helper()
		cur, err := k.drafts.Get(k.ctx, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		p.ExpectedVersion = cur.HeaderVersion
		res, err := k.drafts.PatchHeader(k.ctx, v.ID, p, k.user)
		return res.View, err
	}
	dec := func(s string) *decimal.Decimal { d := pesos(s); return &d }

	if _, err := patch(t, app.DraftHeaderPatch{PortalTotal: app.Field[decimal.Decimal]{Set: true, Value: dec("250")}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("total del portal en una cuenta de mostrador = %v; quiere 400", err)
	}
	if _, err := patch(t, app.DraftHeaderPatch{PlatformID: app.Field[int16]{Set: true, Value: &uber}}); err != nil {
		t.Fatal(err)
	}
	got, err := patch(t, app.DraftHeaderPatch{PortalTotal: app.Field[decimal.Decimal]{Set: true, Value: dec("250")}})
	if err != nil {
		t.Fatal(err)
	}
	if got.PlatformPortalTotal == nil || got.PortalDifference == nil || !got.PortalDifference.Equal(pesos("50")) {
		t.Fatalf("total del portal %v diferencia %v; quiere 250 y 50 de más", got.PlatformPortalTotal, got.PortalDifference)
	}
	store := domain.DiscountAbsorbedByStore
	if _, err := patch(t, app.DraftHeaderPatch{DiscountAbsorbedBy: app.Field[string]{Set: true, Value: &store}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("absorbente sin descuento = %v; quiere 400", err)
	}
	got, err = patch(t, app.DraftHeaderPatch{Discount: app.Field[app.DraftDiscount]{Set: true, Value: &app.DraftDiscount{Amount: dec("50")}},
		DiscountAbsorbedBy: app.Field[string]{Set: true, Value: &store}})
	if err != nil {
		t.Fatal(err)
	}
	if got.DiscountAbsorbedBy == nil || *got.DiscountAbsorbedBy != "store" || !got.PortalDifference.IsZero() {
		t.Fatalf("absorbente %v diferencia %v; quiere store y 0", got.DiscountAbsorbedBy, got.PortalDifference)
	}

	t.Run("un descuento puesto sin decir que es promoción es de mostrador", func(t *testing.T) {
		got, err := patch(t, app.DraftHeaderPatch{Discount: app.Field[app.DraftDiscount]{Set: true, Value: &app.DraftDiscount{Amount: dec("40")}}})
		if err != nil {
			t.Fatal(err)
		}
		if got.DiscountAbsorbedBy != nil {
			t.Fatalf("absorbente %v tras un descuento de mostrador; quiere null", *got.DiscountAbsorbedBy)
		}
		if _, err := patch(t, app.DraftHeaderPatch{Discount: app.Field[app.DraftDiscount]{Set: true, Value: &app.DraftDiscount{Amount: dec("50")}},
			DiscountAbsorbedBy: app.Field[string]{Set: true, Value: &store}}); err != nil {
			t.Fatal(err)
		}
	})

	sent, err := k.drafts.Send(k.ctx, v.ID, k.user)
	if err != nil {
		t.Fatal(err)
	}
	o := sent.Order
	if o.PlatformPortalTotal == nil || !o.PlatformPortalTotal.Equal(pesos("250")) || o.DiscountAbsorbedBy == nil || *o.DiscountAbsorbedBy != "store" {
		t.Fatalf("el pedido nació con portal %v y absorbente %v; quiere 250 y store", o.PlatformPortalTotal, o.DiscountAbsorbedBy)
	}

	t.Run("quitar la plataforma limpia el total del portal y la promoción", func(t *testing.T) {
		w := k.newDraft(t, addOf(ramen, "1"))
		v = w
		if _, err := patch(t, app.DraftHeaderPatch{PlatformID: app.Field[int16]{Set: true, Value: &uber},
			PortalTotal: app.Field[decimal.Decimal]{Set: true, Value: dec("90")}}); err != nil {
			t.Fatal(err)
		}
		got, err := patch(t, app.DraftHeaderPatch{PlatformID: app.Field[int16]{Set: true}})
		if err != nil {
			t.Fatal(err)
		}
		if got.PlatformPortalTotal != nil || got.PortalDifference != nil {
			t.Fatalf("sin plataforma quedó total del portal %v", got.PlatformPortalTotal)
		}
	})
}
