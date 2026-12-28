// Package api serves the JSON API, the cached images and the SPA.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rei/guzi/internal/period"
	"github.com/rei/guzi/internal/scrape"
	"github.com/rei/guzi/internal/store"
	"github.com/rei/guzi/internal/thumb"
)

type Server struct {
	Store   *store.Store
	Runner  *scrape.Runner
	ImgDir  string
	Thumbs  *thumb.Maker
	Web     fs.FS
	Version string
	// Changed, if set, is called after the settings were saved.
	Changed func()

	settingsMu sync.Mutex
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "version": s.Version})
	})
	mux.HandleFunc("GET /api/watches", s.watches)
	mux.HandleFunc("GET /api/themes", s.themes)
	mux.HandleFunc("GET /api/themes/{id}", s.theme)
	mux.HandleFunc("GET /api/favorites", s.favorites)
	mux.HandleFunc("PUT /api/favorites", s.setFavorite)
	mux.HandleFunc("PUT /api/seen", s.setSeen)
	mux.HandleFunc("GET /api/purchases", s.purchases)
	mux.HandleFunc("PUT /api/purchases", s.setPurchase)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/settings", s.settings)
	mux.HandleFunc("PUT /api/settings", s.changeSettings)
	mux.HandleFunc("POST /api/settings/test", s.testNotification)
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.status(r.Context()))
	})
	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		go func() {
			if err := s.Runner.Run(context.Background()); err != nil {
				log.Printf("refresh: %v", err)
			}
		}()
		time.Sleep(50 * time.Millisecond)
		writeJSON(w, s.status(r.Context()))
	})
	mux.HandleFunc("GET /api/app-login", s.appLogin)
	mux.HandleFunc("PUT /api/app", s.appInstalled)
	// Asked for by clients that do not read the page.
	mux.Handle("GET /favicon.ico", http.RedirectHandler("/icon.svg", http.StatusFound))
	mux.Handle("GET /", s.spa())

	// Pictures are compressed already.
	all := http.NewServeMux()
	all.HandleFunc("GET /img/{name}", s.image)
	all.HandleFunc("GET /thumb/{size}/{name}", s.thumb)
	all.Handle("/", compress(mux))
	return all
}

type statusResp struct {
	scrape.Status
	LastRun int64 `json:"lastRun"`
}

func (s *Server) status(ctx context.Context) statusResp {
	last, _ := strconv.ParseInt(s.Store.Meta(ctx, "last_run"), 10, 64)
	return statusResp{Status: s.Runner.Status(), LastRun: last}
}

func (s *Server) watches(w http.ResponseWriter, r *http.Request) {
	ws, err := s.Store.FollowedWatches(r.Context())
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, ws)
}

func (s *Server) themes(w http.ResponseWriter, r *http.Request) {
	ts, err := s.Store.ListThemes(r.Context(), r.URL.Query().Get("watch"))
	if err != nil {
		httpError(w, err)
		return
	}
	ids, err := s.Store.FavoriteThemes(r.Context())
	if err != nil {
		httpError(w, err)
		return
	}
	seen, err := s.Store.SeenThemes(r.Context())
	if err != nil {
		httpError(w, err)
		return
	}
	paused := s.Store.Settings(r.Context()).PausedSet()
	out := make([]card, 0, len(ts))
	for _, t := range ts {
		if paused[t.WatchID] {
			continue
		}
		out = append(out, cardOf(t, slices.Contains(ids, t.ID), seen[t.ID]))
	}
	writeJSON(w, out)
}

// card is what the front page shows of a theme.
type card struct {
	ID        int64    `json:"id"`
	WatchID   string   `json:"watchId"`
	Title     string   `json:"title"`
	Kind      string   `json:"kind"`
	Announced string   `json:"announced"`
	Period    string   `json:"period"`
	Starts    string   `json:"starts"` // YYYY-MM-DD, "" when unknown
	Ends      string   `json:"ends"`
	Cover     string   `json:"cover"`
	Thumbs    []string `json:"thumbs,omitempty"`
	FirstSeen int64    `json:"firstSeen"`
	ItemCount int      `json:"itemCount"`
	Favorite  bool     `json:"favorite"`
	Seen      bool     `json:"seen"`
	// Characters holds the IDs of the characters it names.
	Characters []string `json:"characters"`
}

func cardOf(t store.Theme, favorite, seen bool) card {
	c := card{
		ID: t.ID, WatchID: t.WatchID, Title: t.Title, Kind: t.Kind, Announced: t.Announced, Period: t.Period,
		Cover: t.Cover, Thumbs: t.Thumbs, FirstSeen: t.FirstSeen, ItemCount: t.ItemCount, Favorite: favorite, Seen: seen, Characters: t.Characters,
	}
	c.Starts, c.Ends = days(t)
	return c
}

// days reads the first and last day of a theme out of its period.
func days(t store.Theme) (starts, ends string) {
	announced := t.Announced
	if announced == "" {
		announced = time.Unix(t.FirstSeen, 0).Format("2006-01-02")
	}
	return period.Parse(t.Period, announced)
}

func (s *Server) theme(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	t, err := s.Store.GetTheme(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		httpError(w, err)
		return
	}
	ids, err := s.Store.FavoriteThemes(r.Context())
	if err != nil {
		httpError(w, err)
		return
	}
	seen, err := s.Store.SeenThemes(r.Context())
	if err != nil {
		httpError(w, err)
		return
	}
	items, err := s.Store.FavoriteItems(r.Context(), id)
	if err != nil {
		httpError(w, err)
		return
	}
	d := struct {
		*store.Theme
		Starts   string `json:"starts"`
		Ends     string `json:"ends"`
		Favorite bool   `json:"favorite"`
		Seen     bool   `json:"seen"`
		// FavoriteItems holds the names of the items marked.
		FavoriteItems []string `json:"favoriteItems"`
		// Items stand in for those of the theme, with the price read out.
		Items []pricedItem `json:"items,omitempty"`
		Watch *store.Watch `json:"watch"`
	}{Theme: t, Favorite: slices.Contains(ids, id), Seen: seen[id], FavoriteItems: []string{}, Items: priced(t.Items)}
	ws, err := s.Store.ListWatches(r.Context())
	if err != nil {
		httpError(w, err)
		return
	}
	if i := slices.IndexFunc(ws, func(x store.Watch) bool { return x.ID == t.WatchID }); i >= 0 {
		d.Watch = &ws[i]
	}
	for _, it := range items {
		d.FavoriteItems = append(d.FavoriteItems, it.Name)
	}
	d.Starts, d.Ends = days(*t)
	writeJSON(w, d)
}

func plainName(name string) bool {
	return name == filepath.Base(name) && !strings.HasPrefix(name, ".")
}

// thumb serves a picture scaled to one of thumb.Sizes, or as it is when it
// is not to be scaled.
func (s *Server) thumb(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !plainName(name) {
		http.NotFound(w, r)
		return
	}
	path, err := s.Thumbs.File(r.Context(), r.PathValue("size"), name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		http.NotFound(w, r)
		return
	case err != nil:
		if !errors.Is(err, thumb.ErrUnsupported) && r.Context().Err() == nil {
			log.Printf("thumb %s: %v", name, err)
		}
		s.image(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, path)
}

func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !plainName(name) {
		http.NotFound(w, r)
		return
	}
	// File names are content-addressed by source URL and never rewritten.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(s.ImgDir, name))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, err error) {
	log.Printf("api: %v", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
