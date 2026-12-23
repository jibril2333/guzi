package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// A database from the first version, whose theme key was unique across all
// watches, keeps its items through the migration and then accepts the same
// key under a second watch.
func TestMigrateThemeKey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE watches (id TEXT PRIMARY KEY, name TEXT NOT NULL, name_zh TEXT NOT NULL DEFAULT '', keywords TEXT NOT NULL DEFAULT '[]', sources TEXT NOT NULL DEFAULT '[]', created_at INTEGER NOT NULL)`,
		`CREATE TABLE themes (id INTEGER PRIMARY KEY AUTOINCREMENT, watch_id TEXT NOT NULL REFERENCES watches(id) ON DELETE CASCADE, key TEXT NOT NULL UNIQUE, title TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'goods', announced TEXT NOT NULL DEFAULT '', period TEXT NOT NULL DEFAULT '', venue TEXT NOT NULL DEFAULT '', summary TEXT NOT NULL DEFAULT '', cover TEXT NOT NULL DEFAULT '', gallery TEXT NOT NULL DEFAULT '[]', sources TEXT NOT NULL DEFAULT '[]', first_seen INTEGER NOT NULL, updated_at INTEGER NOT NULL)`,
		`CREATE TABLE items (id INTEGER PRIMARY KEY AUTOINCREMENT, theme_id INTEGER NOT NULL REFERENCES themes(id) ON DELETE CASCADE, pos INTEGER NOT NULL, name TEXT NOT NULL, name_zh TEXT NOT NULL DEFAULT '', price TEXT NOT NULL DEFAULT '', variants TEXT NOT NULL DEFAULT '', spec TEXT NOT NULL DEFAULT '', images TEXT NOT NULL DEFAULT '[]', src TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO watches (id, name, created_at) VALUES ('mahoyo', '魔法使いの夜', 0)`,
		`INSERT INTO themes (watch_id, key, title, first_seen, updated_at) VALUES ('mahoyo', 'https://example.com/kuji', 'くじ', 0, 0)`,
		`INSERT INTO items (theme_id, pos, name) VALUES (1, 0, 'A賞')`,
	} {
		if _, err := old.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.GetTheme(ctx, 1)
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("after migration: theme %+v, err %v", got, err)
	}
	if err := s.UpsertWatch(ctx, Watch{ID: "fate", Name: "Fate"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertWatch(ctx, Watch{ID: "haibara", Name: "灰原哀", CharactersOnly: true, Characters: []Character{{ID: "haibara", Names: []string{"灰原"}, Voice: "林原めぐみ"}}}); err != nil {
		t.Fatal(err)
	}
	ws, err := s.ListWatches(ctx)
	if err != nil || len(ws) != 3 {
		t.Fatalf("watches = %+v, err %v", ws, err)
	}
	if len(ws[0].Characters) != 0 || len(ws[1].Characters) != 0 || len(ws[2].Characters) != 1 || !ws[2].CharactersOnly || ws[2].Characters[0].Voice != "林原めぐみ" {
		t.Errorf("watches = %+v", ws)
	}
	isNew, _, err := s.SaveTheme(ctx, &Theme{WatchID: "fate", Key: "https://example.com/kuji", Title: "くじ"}, nil)
	if err != nil || !isNew {
		t.Fatalf("same key under a second watch: new=%v err=%v", isNew, err)
	}
	if ts, err := s.WatchThemes(ctx, "mahoyo"); err != nil || len(ts) != 1 {
		t.Errorf("first watch lost its theme: %v, err %v", ts, err)
	}
}
