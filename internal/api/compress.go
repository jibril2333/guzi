package api

import (
	"compress/gzip"
	"net/http"
	"strings"
	"sync"
)

var gzips = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}

// compress gzips text for clients that accept it.
func compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g := &gzipWriter{
			ResponseWriter: w,
			// A range counts the bytes of the file itself.
			accepted: strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && r.Header.Get("Range") == "",
		}
		defer g.close()
		next.ServeHTTP(g, r)
	})
}

type gzipWriter struct {
	http.ResponseWriter
	accepted bool
	begun    bool
	on       bool
	gz       *gzip.Writer
}

func (g *gzipWriter) WriteHeader(status int) {
	if !g.begun {
		g.begun = true
		h := g.Header()
		if status == http.StatusOK && isText(h.Get("Content-Type")) {
			h.Add("Vary", "Accept-Encoding")
			if g.on = g.accepted; g.on {
				h.Set("Content-Encoding", "gzip")
				h.Del("Content-Length")
				h.Del("Accept-Ranges")
			}
		}
	}
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.begun {
		g.WriteHeader(http.StatusOK)
	}
	if !g.on {
		return g.ResponseWriter.Write(b)
	}
	if g.gz == nil {
		g.gz = gzips.Get().(*gzip.Writer)
		g.gz.Reset(g.ResponseWriter)
	}
	return g.gz.Write(b)
}

func (g *gzipWriter) close() {
	if g.gz != nil {
		_ = g.gz.Close()
		gzips.Put(g.gz)
	}
}

func isText(contentType string) bool {
	t, _, _ := strings.Cut(contentType, ";")
	switch t {
	case "application/json", "text/html", "text/css", "text/javascript", "application/javascript", "image/svg+xml":
		return true
	}
	return false
}
