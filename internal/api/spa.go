package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
)

var assetRe = regexp.MustCompile(`((?:href|src)=")/([\w-]+\.(?:js|css|svg|png))"`)

// spa serves the page and its files. The page names each file with a hash of
// its content. A browser or a proxy may hold on to a file for hours whatever
// the header says, and a new page with an old script does not work.
func (s *Server) spa() http.Handler {
	files := http.FileServer(http.FS(s.Web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" || name == "index.html" || !s.has(name) {
			s.page(w)
			return
		}
		cache := "no-cache"
		if v := r.URL.Query().Get("v"); v != "" {
			cache = "no-store" // asked for by a page older than this file
			if v == s.hash(name) {
				cache = "public, max-age=31536000, immutable"
			}
		}
		w.Header().Set("Cache-Control", cache)
		files.ServeHTTP(w, r)
	})
}

func (s *Server) page(w http.ResponseWriter) {
	b, err := fs.ReadFile(s.Web, "index.html")
	if err != nil {
		httpError(w, err)
		return
	}
	b = assetRe.ReplaceAllFunc(b, func(m []byte) []byte {
		g := assetRe.FindSubmatch(m)
		name := string(g[2])
		if !s.has(name) {
			return m
		}
		return []byte(string(g[1]) + "/" + name + "?v=" + s.hash(name) + `"`)
	})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func (s *Server) has(name string) bool {
	st, err := fs.Stat(s.Web, name)
	return err == nil && !st.IsDir()
}

func (s *Server) hash(name string) string {
	b, err := fs.ReadFile(s.Web, name)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:5])
}
