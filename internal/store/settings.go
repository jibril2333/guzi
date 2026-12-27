package store

import (
	"context"
	"encoding/json"
)

// Settings are the values changed on the settings page. They live in the
// database, so they survive updates and need no container configuration.
type Settings struct {
	// IntervalHours is the time between two refreshes.
	IntervalHours int  `json:"intervalHours"`
	Ntfy          Ntfy `json:"ntfy"`
	// SiteURL is where links in notifications lead; without it there is none.
	SiteURL string `json:"siteUrl"`
	// RemindDays is how many days before its end a theme marked is announced
	// once more; with 0 it is not.
	RemindDays int `json:"remindDays"`
	// Paused holds the IDs of watches that are neither refreshed nor shown.
	Paused []string `json:"paused"`
}

// Ntfy says where notifications go. Without a topic none are sent.
type Ntfy struct {
	Server string `json:"server"`
	Topic  string `json:"topic"`
	Token  string `json:"token"`
}

const settingsKey = "settings"

// Settings returns the stored settings, with defaults for those never set.
func (s *Store) Settings(ctx context.Context) Settings {
	v := Settings{IntervalHours: 6, RemindDays: 3, Ntfy: Ntfy{Server: "https://ntfy.sh"}}
	_ = json.Unmarshal([]byte(s.Meta(ctx, settingsKey)), &v)
	return v
}

// SaveSettings stores the settings. A watch paused now loses its seeded mark:
// what was announced in the meantime is history when it is followed again.
func (s *Store) SaveSettings(ctx context.Context, v Settings) error {
	for _, id := range v.Paused {
		if err := s.SetMeta(ctx, "seeded:"+id, ""); err != nil {
			return err
		}
	}
	return s.SetMeta(ctx, settingsKey, mustJSON(v))
}

// FollowedWatches returns the watches that are not paused.
func (s *Store) FollowedWatches(ctx context.Context) ([]Watch, error) {
	ws, err := s.ListWatches(ctx)
	if err != nil {
		return nil, err
	}
	paused := s.Settings(ctx).PausedSet()
	out := make([]Watch, 0, len(ws))
	for _, w := range ws {
		if !paused[w.ID] {
			out = append(out, w)
		}
	}
	return out, nil
}

// PausedSet returns the paused watches as a set.
func (v Settings) PausedSet() map[string]bool {
	m := map[string]bool{}
	for _, id := range v.Paused {
		m[id] = true
	}
	return m
}
