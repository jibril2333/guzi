package store

import (
	"path/filepath"
	"testing"
)

// What was bought outlives the pages it was read from.
func TestPurchasesStay(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	if err := st.UpsertWatch(ctx, Watch{ID: "w"}); err != nil {
		t.Fatal(err)
	}
	save := func(key string, items []Item, absorbed ...int64) int64 {
		t.Helper()
		th := &Theme{WatchID: "w", Key: key, Title: key}
		if _, _, err := st.SaveTheme(ctx, th, items, absorbed...); err != nil {
			t.Fatal(err)
		}
		return th.ID
	}
	a := save("a", []Item{{Name: "缶バッジ", NameZh: "徽章", Price: "550円"}})
	yen := 550
	p := Purchase{State: "ordered", Yen: &yen, Count: 2, Day: "2026-12-28"}
	p.ThemeID, p.Name = a, "缶バッジ"
	if err := st.SetPurchase(ctx, p); err != nil {
		t.Fatal(err)
	}
	check := func(what string, theme int64) {
		t.Helper()
		ps, err := st.Purchases(ctx)
		if err != nil || len(ps) != 1 {
			t.Fatalf("%s: %d purchases, %v", what, len(ps), err)
		}
		if g := ps[0]; g.ThemeID != theme || g.Name != "缶バッジ" || g.NameZh != "徽章" || g.Yen == nil || *g.Yen != 550 || g.Count != 2 {
			t.Errorf("%s: %+v", what, g)
		}
	}
	check("bought", a)
	b := save("b", []Item{{Name: "缶バッジ", NameZh: "徽章"}}, a)
	check("merged into another theme", b)
	save("b", []Item{{Name: "ホログラム缶バッジ"}})
	check("the item renamed on the page", b)
	if dropped, err := st.DropTheme(ctx, b); err != nil || dropped {
		t.Errorf("dropped a theme something was bought from: %v, %v", dropped, err)
	}
	// It can still be changed under its old name, and forgotten.
	p.ThemeID = b
	if err := st.SetPurchase(ctx, p); err != nil {
		t.Errorf("changing it: %v", err)
	}
	if err := st.DropPurchase(ctx, b, p.Name); err != nil {
		t.Fatal(err)
	}
	if ps, _ := st.Purchases(ctx); len(ps) != 0 {
		t.Errorf("forgotten: %+v", ps)
	}
}
