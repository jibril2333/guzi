package store

import (
	"context"
	"database/sql"
	"time"
)

// SetSeen marks a theme as seen, or takes the mark away. It returns
// sql.ErrNoRows when there is no such theme to mark.
func (s *Store) SetSeen(ctx context.Context, themeID int64, on bool) error {
	if !on {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM seen WHERE theme_id = ?`, themeID)
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `
INSERT OR IGNORE INTO seen (theme_id, created_at) SELECT id, ? FROM themes WHERE id = ?`, time.Now().Unix(), themeID); err != nil {
		return err
	}
	var id int64
	return s.DB.QueryRowContext(ctx, `SELECT theme_id FROM seen WHERE theme_id = ?`, themeID).Scan(&id)
}

// SetAllSeen marks several themes at once, or takes their marks away. Those that
// are gone are passed over.
func (s *Store) SetAllSeen(ctx context.Context, themeIDs []int64, on bool) error {
	q, args := `DELETE FROM seen WHERE theme_id IN (SELECT value FROM json_each(?))`, []any{mustJSON(themeIDs)}
	if on {
		q = `INSERT OR IGNORE INTO seen (theme_id, created_at) SELECT id, ?2 FROM themes WHERE id IN (SELECT value FROM json_each(?1))`
		args = append(args, time.Now().Unix())
	}
	_, err := s.DB.ExecContext(ctx, q, args...)
	return err
}

// SeenThemes returns the IDs of the themes marked as seen.
func (s *Store) SeenThemes(ctx context.Context) (map[int64]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT theme_id FROM seen`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// mergeSeen marks the theme id as seen if every theme merged into it was, and
// takes the mark away otherwise: there is something in it not seen yet.
func mergeSeen(ctx context.Context, tx *sql.Tx, id int64, merged []int64) error {
	for _, from := range merged {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM seen WHERE theme_id = ?`, from).Scan(&one)
		if err == sql.ErrNoRows {
			_, err = tx.ExecContext(ctx, `DELETE FROM seen WHERE theme_id = ?`, id)
			return err
		}
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO seen (theme_id, created_at) VALUES (?, ?)`, id, time.Now().Unix())
	return err
}
