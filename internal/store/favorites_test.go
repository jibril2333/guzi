package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestFavorites(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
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
	mark := func(id int64, item string, on bool) {
		t.Helper()
		if err := st.SetFavorite(ctx, id, item, on); err != nil {
			t.Fatal(err)
		}
	}
	names := func(id int64) (out []string) {
		t.Helper()
		items, err := st.FavoriteItems(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			out = append(out, it.Name+" "+it.Price)
		}
		return out
	}

	a := save("a", []Item{{Name: "badge", Price: "500円"}, {Name: "stand", Price: "1,650円"}})
	b := save("b", []Item{{Name: "towel", Price: "2,200円"}})
	mark(a, "", true)
	mark(a, "", true) // twice is once
	mark(a, "badge", true)
	mark(a, "stand", true)
	mark(b, "towel", true)
	mark(a, "stand", false)
	for _, miss := range []struct {
		id   int64
		item string
	}{{999, ""}, {a, "none"}} {
		if err := st.SetFavorite(ctx, miss.id, miss.item, true); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("marking %v: %v", miss, err)
		}
	}
	if ids, _ := st.FavoriteThemes(ctx); len(ids) != 1 || ids[0] != a {
		t.Errorf("themes = %v", ids)
	}
	if got := names(0); len(got) != 2 || got[0] != "towel 2,200円" || got[1] != "badge 500円" {
		t.Errorf("items = %q", got)
	}

	// A refresh rewrites the items: a new price shows, a renamed item stays.
	save("a", []Item{{Name: "badge", Price: "550円"}})
	if got := names(a); len(got) != 1 || got[0] != "badge 550円" {
		t.Errorf("after a price change = %q", got)
	}
	save("a", []Item{{Name: "badge vol.1", Price: "550円"}})
	if got := names(a); len(got) != 1 || got[0] != "badge 500円" {
		t.Errorf("after a rename = %q", got)
	}

	// Rules do not remove what is marked, and a merge takes the marks along.
	if gone, err := st.DropTheme(ctx, a); gone || err != nil {
		t.Errorf("DropTheme = %v, %v for a favorite", gone, err)
	}
	mark(b, "", true)
	save("b", []Item{{Name: "towel", Price: "2,200円"}}, a)
	if ids, _ := st.FavoriteThemes(ctx); len(ids) != 1 || ids[0] != b {
		t.Errorf("themes after a merge = %v", ids)
	}
	if got := names(b); len(got) != 2 {
		t.Errorf("items after a merge = %q", got)
	}
	mark(b, "", false)
	mark(b, "towel", false)
	mark(b, "badge", false)
	if gone, err := st.DropTheme(ctx, b); !gone || err != nil {
		t.Errorf("DropTheme = %v, %v", gone, err)
	}
}
