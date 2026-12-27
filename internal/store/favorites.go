package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// FavoriteItem is a product marked as a favorite, with the theme it is from.
type FavoriteItem struct {
	Item
	ThemeID    int64  `json:"themeId"`
	ThemeTitle string `json:"themeTitle"`
}

// SetFavorite marks a theme, or the item of that name in it, as a favorite, or
// takes the mark away. It returns sql.ErrNoRows when there is nothing of the
// kind to mark.
func (s *Store) SetFavorite(ctx context.Context, themeID int64, item string, on bool) error {
	if !on {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM favorites WHERE theme_id = ? AND item = ?`, themeID, item)
		return err
	}
	t, err := s.GetTheme(ctx, themeID)
	if err != nil {
		return err
	}
	data := "null"
	if item != "" {
		it := findItem(t.Items, item)
		if it == nil {
			return sql.ErrNoRows
		}
		data = mustJSON(it)
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO favorites (theme_id, item, data, created_at) VALUES (?, ?, ?, ?)
ON CONFLICT(theme_id, item) DO NOTHING`, themeID, item, data, time.Now().Unix())
	return err
}

func findItem(items []Item, name string) *Item {
	for i := range items {
		if items[i].Name == name {
			return &items[i]
		}
	}
	return nil
}

// FavoriteThemes returns the IDs of the themes marked, the latest mark first.
func (s *Store) FavoriteThemes(ctx context.Context) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT theme_id FROM favorites WHERE item = '' ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// FavoriteItems returns the items marked, the latest mark first; those of one
// theme if themeID is not 0. An item its page no longer lists, or lists under
// another name, is returned as it was when it was marked.
func (s *Store) FavoriteItems(ctx context.Context, themeID int64) ([]FavoriteItem, error) {
	rows, err := s.DB.QueryContext(ctx, `
SELECT f.theme_id, t.title, f.data, i.name, i.name_zh, i.price, i.variants, i.spec, i.images, i.src
FROM favorites f JOIN themes t ON t.id = f.theme_id
LEFT JOIN items i ON i.theme_id = f.theme_id AND i.name = f.item
WHERE f.item != '' AND (?1 = 0 OR f.theme_id = ?1)
GROUP BY f.id ORDER BY f.id DESC`, themeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FavoriteItem{}
	for rows.Next() {
		var f FavoriteItem
		var data string
		var name, zh, price, variants, spec, images, src sql.NullString
		if err := rows.Scan(&f.ThemeID, &f.ThemeTitle, &data, &name, &zh, &price, &variants, &spec, &images, &src); err != nil {
			return nil, err
		}
		if name.Valid {
			f.Item = Item{Name: name.String, NameZh: zh.String, Price: price.String, Variants: variants.String, Spec: spec.String, Src: src.String}
			_ = json.Unmarshal([]byte(images.String), &f.Images)
		} else {
			_ = json.Unmarshal([]byte(data), &f.Item)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DropTheme removes a theme and its items, unless something in it is a
// favorite or a purchase. It reports whether the theme is gone.
func (s *Store) DropTheme(ctx context.Context, id int64) (bool, error) {
	var one int
	err := s.DB.QueryRowContext(ctx, `
SELECT 1 FROM favorites WHERE theme_id = ?1 UNION SELECT 1 FROM purchases WHERE theme_id = ?1 LIMIT 1`, id).Scan(&one)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM themes WHERE id = ?`, id)
	return err == nil, err
}
