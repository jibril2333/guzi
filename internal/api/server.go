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
	"strconv"
	"strings"
	"time"

	"github.com/rei/guzi/internal/scrape"
	"github.com/rei/guzi/internal/store"
)

type Server struct {
	Store   *store.Store
	Runner  *scrape.Runner
	ImgDir  string
	Web     fs.FS
	Version string
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "version": s.Version})
	})
	mux.HandleFunc("GET /api/watches", s.watches)
	mux.HandleFunc("GET /api/themes", s.themes)
	mux.HandleFunc("GET /api/themes/{id}", s.theme)
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.status(r.Context()))
	})
	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		go func() {
			if err := s.Runner.Run(context.Background()); err != nil {
				log.Printf("refresh: %v", err)
			}
			s.Runner.MarkSeeded(context.Background())
		}()
		time.Sleep(50 * time.Millisecond)
		writeJSON(w, s.status(r.Context()))
	})
	mux.HandleFunc("GET /img/{name}", s.image)
	mux.Handle("GET /", s.spa())
	return mux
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
	ws, err := s.Store.ListWatches(r.Context())
	if err != nil {
		httpError(w, err)
		return
	}
	if ws == nil {
		ws = []store.Watch{}
	}
	writeJSON(w, ws)
}

func (s *Server) themes(w http.ResponseWriter, r *http.Request) {
	ts, err := s.Store.ListThemes(r.Context(), r.URL.Query().Get("watch"))
	if err != nil {
		httpError(w, err)
		return
	}
	if ts == nil {
		ts = []store.Theme{}
	}
	writeJSON(w, ts)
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
	writeJSON(w, t)
}

func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	// File names are content-addressed by source URL and never rewritten.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(s.ImgDir, name))
}

func (s *Server) spa() http.Handler {
	files := http.FileServer(http.FS(s.Web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			if _, err := fs.Stat(s.Web, strings.TrimPrefix(r.URL.Path, "/")); err != nil {
				r.URL.Path = "/"
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, err error) {
	log.Printf("api: %v", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
