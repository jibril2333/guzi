package api

import (
	"cmp"
	"database/sql"
	"errors"
	"net/http"

	"github.com/rei/guzi/internal/store"
)

type favoritesView struct {
	Themes []card      `json:"themes"`
	Items  []foundItem `json:"items"`
	// Works holds the names of all watches by ID, those not followed included.
	Works map[string]string `json:"works"`
}

// favorites returns everything marked, whether or not its work is still
// followed.
func (s *Server) favorites(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ids, err := s.Store.FavoriteThemes(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	all, err := s.Store.ListThemes(ctx, "")
	if err != nil {
		httpError(w, err)
		return
	}
	seen, err := s.Store.SeenThemes(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	byID := make(map[int64]store.Theme, len(all))
	for _, t := range all {
		byID[t.ID] = t
	}
	out := favoritesView{Themes: make([]card, 0, len(ids))}
	for _, id := range ids {
		if t, ok := byID[id]; ok {
			out.Themes = append(out.Themes, cardOf(t, true, seen[id]))
		}
	}
	ws, err := s.Store.ListWatches(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	out.Works = make(map[string]string, len(ws))
	for _, x := range ws {
		out.Works[x.ID] = cmp.Or(x.NameZh, x.Name)
	}
	items, err := s.Store.FavoriteItems(ctx, 0)
	if err != nil {
		httpError(w, err)
		return
	}
	out.Items = make([]foundItem, 0, len(items))
	for _, it := range items {
		out.Items = append(out.Items, foundItem{priced([]store.Item{it.Item})[0], it.ThemeID, it.ThemeTitle, true})
	}
	writeJSON(w, out)
}

func (s *Server) setFavorite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ThemeID int64  `json:"themeId"`
		Item    string `json:"item"` // name; "" for the theme itself
		On      bool   `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	err := s.Store.SetFavorite(r.Context(), in.ThemeID, in.Item, in.On)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
