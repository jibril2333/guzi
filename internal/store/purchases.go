package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Purchase is an item to be bought or bought, with the theme it is from.
type Purchase struct {
	FavoriteItem
	State string `json:"state"` // want, ordered or arrived
	Yen   *int   `json:"yen"`   // price of one, nil when not known
	Count int    `json:"count"`
	Day   string `json:"day"` // YYYY-MM-DD it was ordered, "" while wanted
}

// States a purchase goes through, in order.
var PurchaseStates = []string{"want", "ordered", "arrived"}

// SetPurchase records the state of the item named in p. It returns
// sql.ErrNoRows when the theme has no such item and none is recorded.
func (s *Store) SetPurchase(ctx context.Context, p Purchase) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE purchases SET state = ?, yen = ?, count = ?, day = ? WHERE theme_id = ? AND item = ?`,
		p.State, p.Yen, p.Count, p.Day, p.ThemeID, p.Name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	t, err := s.GetTheme(ctx, p.ThemeID)
	if err != nil {
		return err
	}
	it := findItem(t.Items, p.Name)
	if it == nil {
		return sql.ErrNoRows
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO purchases (theme_id, item, state, yen, count, day, data, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ThemeID, p.Name, p.State, p.Yen, p.Count, p.Day, mustJSON(it), time.Now().Unix())
	return err
}

// DropPurchase forgets an item that was recorded.
func (s *Store) DropPurchase(ctx context.Context, themeID int64, item string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM purchases WHERE theme_id = ? AND item = ?`, themeID, item)
	return err
}

// Purchases returns everything recorded, the latest order first. The name is
// the one recorded, also where the page has since renamed the item.
func (s *Store) Purchases(ctx context.Context) ([]Purchase, error) {
	rows, err := s.DB.QueryContext(ctx, `
SELECT p.theme_id, t.title, p.item, p.state, p.yen, p.count, p.day, p.data, i.name_zh, i.price, i.variants, i.spec, i.images, i.src
FROM purchases p JOIN themes t ON t.id = p.theme_id
LEFT JOIN items i ON i.theme_id = p.theme_id AND i.name = p.item
GROUP BY p.id ORDER BY p.day DESC, p.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Purchase{}
	for rows.Next() {
		var p Purchase
		var name, data string
		var zh, price, variants, spec, images, src sql.NullString
		if err := rows.Scan(&p.ThemeID, &p.ThemeTitle, &name, &p.State, &p.Yen, &p.Count, &p.Day, &data,
			&zh, &price, &variants, &spec, &images, &src); err != nil {
			return nil, err
		}
		if zh.Valid {
			p.Item = Item{NameZh: zh.String, Price: price.String, Variants: variants.String, Spec: spec.String, Src: src.String}
			_ = json.Unmarshal([]byte(images.String), &p.Images)
		} else {
			_ = json.Unmarshal([]byte(data), &p.Item)
		}
		p.Name = name
		out = append(out, p)
	}
	return out, rows.Err()
}

// AwaitedThemes returns the themes whose end matters: those marked as a
// favorite, and those with an item that is a favorite or wanted and not
// ordered yet.
func (s *Store) AwaitedThemes(ctx context.Context) ([]Theme, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+themeCols+` FROM themes t WHERE t.id IN (
  SELECT f.theme_id FROM favorites f
  LEFT JOIN purchases p ON p.theme_id = f.theme_id AND p.item = f.item
  WHERE p.state IS NULL OR p.state = 'want'
  UNION SELECT theme_id FROM purchases WHERE state = 'want') ORDER BY t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Theme
	for rows.Next() {
		var t Theme
		if err := scanTheme(rows, &t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Reminded returns the last day that was announced ahead for a theme.
func (s *Store) Reminded(ctx context.Context, themeID int64) string {
	var ends string
	_ = s.DB.QueryRowContext(ctx, `SELECT ends FROM reminders WHERE theme_id = ?`, themeID).Scan(&ends)
	return ends
}

// SetReminded records that the end of a theme was announced ahead.
func (s *Store) SetReminded(ctx context.Context, themeID int64, ends string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO reminders (theme_id, ends) VALUES (?, ?)
ON CONFLICT(theme_id) DO UPDATE SET ends = excluded.ends`, themeID, ends)
	return err
}

// AllItems returns the items of every theme by its ID.
func (s *Store) AllItems(ctx context.Context) (map[int64][]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT theme_id, name, name_zh, price, variants, spec, images, src FROM items ORDER BY theme_id, pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]Item{}
	for rows.Next() {
		var id int64
		var it Item
		var images string
		if err := rows.Scan(&id, &it.Name, &it.NameZh, &it.Price, &it.Variants, &it.Spec, &images, &it.Src); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(images), &it.Images)
		out[id] = append(out[id], it)
	}
	return out, rows.Err()
}
