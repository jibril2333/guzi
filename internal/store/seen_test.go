package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestSeen(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.UpsertWatch(ctx, Watch{ID: "w"}); err != nil {
		t.Fatal(err)
	}
	save := func(key string, absorbed ...int64) int64 {
		t.Helper()
		th := &Theme{WatchID: "w", Key: key, Title: key}
		if _, _, err := st.SaveTheme(ctx, th, nil, absorbed...); err != nil {
			t.Fatal(err)
		}
		return th.ID
	}
	mark := func(id int64, on bool) {
		t.Helper()
		if err := st.SetSeen(ctx, id, on); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, id int64, want bool) {
		t.Helper()
		seen, err := st.SeenThemes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if seen[id] != want {
			t.Errorf("%s: seen = %v", what, seen[id])
		}
	}

	a := save("a")
	check("new", a, false)
	mark(a, true)
	mark(a, true) // twice is once
	check("marked", a, true)
	save("a")
	check("saved again", a, true)
	mark(a, false)
	check("unmarked", a, false)
	if err := st.SetSeen(ctx, 999, true); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("marking an unknown theme: %v", err)
	}

	// A merged theme is seen only if all its parts were.
	mark(a, true)
	save("a", save("b"))
	check("merged with one not seen", a, false)
	b := save("b")
	mark(a, true)
	mark(b, true)
	save("a", a, b)
	check("merged with one seen", a, true)
	check("the theme carried on under another key", save("c", a), true)
	b = save("b")
	mark(b, true)
	d := save("d")
	save("d", b)
	check("not seen, merged with one seen", d, false)
}
