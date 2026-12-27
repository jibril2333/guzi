// Package store keeps watches, themes and their items in SQLite.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// Source is one place a watch's announcements are read from.
//
//	aniplex  URL           an Aniplex-built official site (news/ + goods/ + novelty/)
//	site     URL [, Goods]  any official site: its news list, optionally its goods page
//	prtimes  Keyword       PR TIMES keyword search
//	news     Keyword [, URL] news sites by keyword; URL pins the collabo-cafe title page
type Source struct {
	Type    string `json:"type"`
	URL     string `json:"url,omitempty"`
	Goods   string `json:"goods,omitempty"`
	Keyword string `json:"keyword,omitempty"` // comma-separated for several searches
	Title   string `json:"title,omitempty"`   // site: title of the goods-page theme
	Kind    string `json:"kind,omitempty"`    // site: kind of the goods-page theme
}

type Watch struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	NameZh   string   `json:"nameZh"`
	Keywords []string `json:"keywords"`
	Sources  []Source `json:"sources"`
	// Characters are those of the work to tell apart: the front page can show
	// only the announcements that name one of them.
	Characters []Character `json:"characters"`
	// CharactersOnly leaves out announcements that name none of them, for a
	// work followed for its characters alone.
	CharactersOnly bool `json:"charactersOnly"`
}

type Character struct {
	ID     string   `json:"id"` // unique within the work
	NameZh string   `json:"nameZh"`
	Names  []string `json:"names"` // spellings in Japanese text
	// Voice is the voice actor. A mention beside it is a cast list.
	Voice string `json:"voice"`
}

// Link is a source page shown on a theme.
type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type Item struct {
	Name     string   `json:"name"`
	NameZh   string   `json:"nameZh"`
	Price    string   `json:"price"`
	Variants string   `json:"variants"`
	Spec     string   `json:"spec"`
	Images   []string `json:"images"`
	Src      string   `json:"src,omitempty"`
}

type Theme struct {
	ID        int64    `json:"id"`
	WatchID   string   `json:"watchId"`
	Key       string   `json:"key"`
	Title     string   `json:"title"`
	Kind      string   `json:"kind"`
	Announced string   `json:"announced"`
	Period    string   `json:"period"`
	Venue     string   `json:"venue"`
	Summary   string   `json:"summary"`
	Cover     string   `json:"cover"`
	Gallery   []string `json:"gallery"`
	Sources   []Link   `json:"sources"`
	FirstSeen int64    `json:"firstSeen"`
	UpdatedAt int64    `json:"updatedAt"`
	// Characters holds the IDs of the watch's characters it names.
	Characters []string `json:"characters"`

	ItemCount int      `json:"itemCount"`
	Thumbs    []string `json:"thumbs,omitempty"`
	Items     []Item   `json:"items,omitempty"`
}

type Store struct {
	DB *sql.DB
}

func Open(path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	if err := migrateThemeKey(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if err := migrateCharacters(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("characters: %w", err)
	}
	// PR TIMES moved from prtimes.jp to prtimes.com. A theme stored under both
	// addresses is left for the next refresh to merge.
	for _, q := range []string{
		`UPDATE OR IGNORE themes SET key = replace(key, 'https://prtimes.jp/', 'https://prtimes.com/'),
  sources = replace(sources, 'https://prtimes.jp/', 'https://prtimes.com/')
WHERE key LIKE 'https://prtimes.jp/%' OR sources LIKE '%"https://prtimes.jp/%'`,
		`UPDATE OR IGNORE pages SET url = replace(url, 'https://prtimes.jp/', 'https://prtimes.com/') WHERE url LIKE 'https://prtimes.jp/%'`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			db.Close()
			return nil, fmt.Errorf("prtimes address: %w", err)
		}
	}
	return &Store{DB: db}, nil
}

// migrateThemeKey rebuilds a themes table from the first version, whose key
// was unique across all watches, so a key becomes unique per watch. Foreign
// keys are off while the table is swapped, or dropping it would delete every
// item.
func migrateThemeKey(ctx context.Context, db *sql.DB) error {
	var ddl string
	err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type='table' AND name='themes'`).Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.Contains(ddl, "UNIQUE") {
		return nil
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer db.ExecContext(ctx, `PRAGMA foreign_keys=ON`)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`CREATE TABLE themes_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  watch_id TEXT NOT NULL REFERENCES watches(id) ON DELETE CASCADE,
  key TEXT NOT NULL, title TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'goods',
  announced TEXT NOT NULL DEFAULT '', period TEXT NOT NULL DEFAULT '', venue TEXT NOT NULL DEFAULT '',
  summary TEXT NOT NULL DEFAULT '', cover TEXT NOT NULL DEFAULT '', gallery TEXT NOT NULL DEFAULT '[]',
  sources TEXT NOT NULL DEFAULT '[]', first_seen INTEGER NOT NULL, updated_at INTEGER NOT NULL)`,
		`INSERT INTO themes_new SELECT id, watch_id, key, title, kind, announced, period, venue, summary, cover, gallery, sources, first_seen, updated_at FROM themes`,
		`DROP TABLE themes`,
		`ALTER TABLE themes_new RENAME TO themes`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// migrateCharacters brings the tables up to several characters per watch.
func migrateCharacters(ctx context.Context, db *sql.DB) error {
	has := func(table, column string) (bool, error) {
		var n int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&n)
		return n > 0, err
	}
	var qs []string
	// At first a watch had one character at most, and pages that did not name
	// it were skipped for every watch. All skipped pages are judged once more.
	if old, err := has("watches", "character"); err != nil {
		return err
	} else if old {
		qs = append(qs, `ALTER TABLE watches DROP COLUMN character`, `DELETE FROM pages WHERE status = 'skip'`)
	}
	if ok, err := has("watches", "characters"); err != nil {
		return err
	} else if !ok {
		qs = append(qs, `ALTER TABLE watches ADD COLUMN characters TEXT NOT NULL DEFAULT '[]'`,
			`ALTER TABLE watches ADD COLUMN characters_only INTEGER NOT NULL DEFAULT 0`)
	}
	if ok, err := has("themes", "characters"); err != nil {
		return err
	} else if !ok {
		qs = append(qs, `ALTER TABLE themes ADD COLUMN characters TEXT NOT NULL DEFAULT '[]'`)
	}
	for _, q := range qs {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error { return s.DB.Close() }

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// --- watches ---

// UpsertWatch inserts or refreshes a watch definition.
func (s *Store) UpsertWatch(ctx context.Context, w Watch) error {
	if w.Characters == nil {
		w.Characters = []Character{}
	}
	_, err := s.DB.ExecContext(ctx, `
INSERT INTO watches (id, name, name_zh, keywords, sources, characters, characters_only, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name, name_zh=excluded.name_zh,
  keywords=excluded.keywords, sources=excluded.sources, characters=excluded.characters,
  characters_only=excluded.characters_only`,
		w.ID, w.Name, w.NameZh, mustJSON(w.Keywords), mustJSON(w.Sources), mustJSON(w.Characters), w.CharactersOnly, time.Now().Unix())
	return err
}

func (s *Store) ListWatches(ctx context.Context) ([]Watch, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, name_zh, keywords, sources, characters, characters_only FROM watches ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Watch
	for rows.Next() {
		var w Watch
		var kw, src, char string
		if err := rows.Scan(&w.ID, &w.Name, &w.NameZh, &kw, &src, &char, &w.CharactersOnly); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(kw), &w.Keywords)
		_ = json.Unmarshal([]byte(src), &w.Sources)
		_ = json.Unmarshal([]byte(char), &w.Characters)
		out = append(out, w)
	}
	return out, rows.Err()
}

// --- themes ---

// WatchThemes returns every theme of a watch with its items, oldest first.
func (s *Store) WatchThemes(ctx context.Context, watchID string) ([]Theme, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+themeCols+` FROM themes t WHERE t.watch_id = ? ORDER BY t.id`, watchID)
	if err != nil {
		return nil, err
	}
	var out []Theme
	for rows.Next() {
		var t Theme
		if err := scanTheme(rows, &t); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Items, err = s.themeItems(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SaveTheme writes a theme and replaces its items. It reports whether the
// theme is new and how many item names were not there before. Themes merged
// into this one are given as absorbed: they are removed, and the date the
// first of them was seen carries over.
func (s *Store) SaveTheme(ctx context.Context, t *Theme, items []Item, absorbed ...int64) (isNew bool, added int, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback()

	now := time.Now().Unix()
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM themes WHERE watch_id = ? AND key = ?`, t.WatchID, t.Key).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		isNew = true
		res, err := tx.ExecContext(ctx, `
INSERT INTO themes (watch_id, key, title, kind, announced, period, venue, summary, cover, gallery, sources, characters, first_seen, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.WatchID, t.Key, t.Title, t.Kind, t.Announced, t.Period, t.Venue, t.Summary, t.Cover,
			mustJSON(nonNil(t.Gallery)), mustJSON(nonNilLinks(t.Sources)), mustJSON(nonNil(t.Characters)), now, now)
		if err != nil {
			return false, 0, err
		}
		id, _ = res.LastInsertId()
	case err != nil:
		return false, 0, err
	default:
		if _, err := tx.ExecContext(ctx, `
UPDATE themes SET title=?, kind=?, announced=?, period=?, venue=?, summary=?, cover=?, gallery=?, sources=?, characters=?, updated_at=?
WHERE id=?`,
			t.Title, t.Kind, t.Announced, t.Period, t.Venue, t.Summary, t.Cover,
			mustJSON(nonNil(t.Gallery)), mustJSON(nonNilLinks(t.Sources)), mustJSON(nonNil(t.Characters)), now, id); err != nil {
			return false, 0, err
		}
	}
	t.ID = id

	old := map[string]bool{}
	for _, from := range append([]int64{id}, absorbed...) {
		rows, err := tx.QueryContext(ctx, `SELECT name FROM items WHERE theme_id = ?`, from)
		if err != nil {
			return false, 0, err
		}
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil {
				old[n] = true
			}
		}
		rows.Close()
	}
	merged := slices.DeleteFunc(slices.Clone(absorbed), func(from int64) bool { return from == id })
	if len(merged) > 0 {
		all := merged
		if !isNew {
			all = append([]int64{id}, merged...)
		}
		if err := mergeSeen(ctx, tx, id, all); err != nil {
			return false, 0, err
		}
	}
	for _, from := range merged {
		if _, err := tx.ExecContext(ctx, `
UPDATE themes SET first_seen = min(first_seen, (SELECT first_seen FROM themes WHERE id = ?)) WHERE id = ?`, from, id); err != nil {
			return false, 0, err
		}
		// Both themes may be marked; one mark is enough then.
		for _, table := range []string{"favorites", "purchases", "reminders"} {
			if _, err := tx.ExecContext(ctx, `UPDATE OR IGNORE `+table+` SET theme_id = ? WHERE theme_id = ?`, id, from); err != nil {
				return false, 0, err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM themes WHERE id = ?`, from); err != nil {
			return false, 0, err
		}
	}

	for _, it := range items {
		if !old[it.Name] {
			added++
		}
	}
	if err := putItems(ctx, tx, id, items); err != nil {
		return false, 0, err
	}
	return isNew, added, tx.Commit()
}

// SetItems replaces the items of a theme and nothing else about it.
func (s *Store) SetItems(ctx context.Context, themeID int64, items []Item) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := putItems(ctx, tx, themeID, items); err != nil {
		return err
	}
	return tx.Commit()
}

func putItems(ctx context.Context, tx *sql.Tx, themeID int64, items []Item) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM items WHERE theme_id = ?`, themeID); err != nil {
		return err
	}
	for i, it := range items {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO items (theme_id, pos, name, name_zh, price, variants, spec, images, src) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			themeID, i, it.Name, it.NameZh, it.Price, it.Variants, it.Spec, mustJSON(nonNil(it.Images)), it.Src); err != nil {
			return err
		}
	}
	return nil
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func nonNilLinks(v []Link) []Link {
	if v == nil {
		return []Link{}
	}
	return v
}

// SetCharacters records which characters a theme names.
func (s *Store) SetCharacters(ctx context.Context, id int64, characters []string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE themes SET characters = ? WHERE id = ?`, mustJSON(nonNil(characters)), id)
	return err
}

// SetTitle renames a theme.
func (s *Store) SetTitle(ctx context.Context, id int64, title string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE themes SET title = ? WHERE id = ?`, title, id)
	return err
}

const themeCols = `t.id, t.watch_id, t.key, t.title, t.kind, t.announced, t.period, t.venue, t.summary,
  t.cover, t.gallery, t.sources, t.characters, t.first_seen, t.updated_at`

func scanTheme(sc interface{ Scan(...any) error }, t *Theme, extra ...any) error {
	var gallery, sources, characters string
	dest := []any{&t.ID, &t.WatchID, &t.Key, &t.Title, &t.Kind, &t.Announced, &t.Period, &t.Venue,
		&t.Summary, &t.Cover, &gallery, &sources, &characters, &t.FirstSeen, &t.UpdatedAt}
	if err := sc.Scan(append(dest, extra...)...); err != nil {
		return err
	}
	_ = json.Unmarshal([]byte(gallery), &t.Gallery)
	_ = json.Unmarshal([]byte(sources), &t.Sources)
	_ = json.Unmarshal([]byte(characters), &t.Characters)
	return nil
}

// ListThemes returns every theme, newest announcement first, with an item
// count and up to four item images for the card.
func (s *Store) ListThemes(ctx context.Context, watchID string) ([]Theme, error) {
	q := `SELECT ` + themeCols + `, (SELECT COUNT(*) FROM items i WHERE i.theme_id = t.id)
FROM themes t`
	var args []any
	if watchID != "" {
		q += ` WHERE t.watch_id = ?`
		args = append(args, watchID)
	}
	q += ` ORDER BY CASE WHEN t.announced = '' THEN date(t.first_seen, 'unixepoch') ELSE t.announced END DESC, t.id DESC`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var out []Theme
	for rows.Next() {
		var t Theme
		if err := scanTheme(rows, &t, &t.ItemCount); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range out {
		r, err := s.DB.QueryContext(ctx, `SELECT images FROM items WHERE theme_id = ? AND images != '[]' ORDER BY pos LIMIT 4`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			var js string
			var imgs []string
			if r.Scan(&js) == nil && json.Unmarshal([]byte(js), &imgs) == nil && len(imgs) > 0 {
				out[i].Thumbs = append(out[i].Thumbs, imgs[0])
			}
		}
		r.Close()
	}
	return out, nil
}

func (s *Store) GetTheme(ctx context.Context, id int64) (*Theme, error) {
	var t Theme
	row := s.DB.QueryRowContext(ctx, `SELECT `+themeCols+` FROM themes t WHERE t.id = ?`, id)
	if err := scanTheme(row, &t); err != nil {
		return nil, err
	}
	items, err := s.themeItems(ctx, id)
	if err != nil {
		return nil, err
	}
	t.Items = items
	t.ItemCount = len(items)
	return &t, nil
}

func (s *Store) themeItems(ctx context.Context, themeID int64) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `
SELECT name, name_zh, price, variants, spec, images, src FROM items WHERE theme_id = ? ORDER BY pos`, themeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		var imgs string
		if err := rows.Scan(&it.Name, &it.NameZh, &it.Price, &it.Variants, &it.Spec, &imgs, &it.Src); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(imgs), &it.Images)
		out = append(out, it)
	}
	return out, rows.Err()
}

// ItemsBySrc returns the stored items of the theme with this key, indexed by
// product page. Sources that need one request per product use it to skip
// products already fetched.
func (s *Store) ItemsBySrc(ctx context.Context, key string) (map[string]Item, error) {
	out := map[string]Item{}
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM themes WHERE key = ?`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	items, err := s.themeItems(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Src != "" {
			out[it.Src] = it
		}
	}
	return out, nil
}

// --- images ---

func (s *Store) ImageFile(ctx context.Context, url string) (string, bool) {
	var f string
	if err := s.DB.QueryRowContext(ctx, `SELECT file FROM images WHERE url = ?`, url).Scan(&f); err != nil {
		return "", false
	}
	return f, true
}

func (s *Store) PutImage(ctx context.Context, url, file string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO images (url, file) VALUES (?, ?) ON CONFLICT(url) DO UPDATE SET file=excluded.file`, url, file)
	return err
}

// --- translations ---

func (s *Store) Translation(ctx context.Context, ja string) (zh, via string, ok bool) {
	if err := s.DB.QueryRowContext(ctx, `SELECT zh, via FROM translations WHERE ja = ?`, ja).Scan(&zh, &via); err != nil {
		return "", "", false
	}
	return zh, via, true
}

func (s *Store) PutTranslation(ctx context.Context, ja, zh, via string) error {
	_, err := s.DB.ExecContext(ctx, `
INSERT INTO translations (ja, zh, via) VALUES (?, ?, ?)
ON CONFLICT(ja) DO UPDATE SET zh=excluded.zh, via=excluded.via`, ja, zh, via)
	return err
}

// --- pages ---

func (s *Store) PageStatus(ctx context.Context, url string) (status string, checkedAt int64, ok bool) {
	if err := s.DB.QueryRowContext(ctx, `SELECT status, checked_at FROM pages WHERE url = ?`, url).Scan(&status, &checkedAt); err != nil {
		return "", 0, false
	}
	return status, checkedAt, true
}

func (s *Store) SetPage(ctx context.Context, url, status string) error {
	_, err := s.DB.ExecContext(ctx, `
INSERT INTO pages (url, status, checked_at) VALUES (?, ?, ?)
ON CONFLICT(url) DO UPDATE SET status=excluded.status, checked_at=excluded.checked_at`, url, status, time.Now().Unix())
	return err
}

// --- meta ---

func (s *Store) Meta(ctx context.Context, k string) string {
	var v string
	_ = s.DB.QueryRowContext(ctx, `SELECT v FROM meta WHERE k = ?`, k).Scan(&v)
	return v
}

func (s *Store) SetMeta(ctx context.Context, k, v string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO meta (k, v) VALUES (?, ?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}
