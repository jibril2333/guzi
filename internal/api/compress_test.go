package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rei/guzi/internal/thumb"
)

func TestCompress(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.jpg"), []byte("jpeg bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := strings.Repeat("let a = 1;\n", 400)
	h := (&Server{
		ImgDir: src,
		Thumbs: &thumb.Maker{Src: src, Dir: t.TempDir()},
		Web:    fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}, "app.js": {Data: []byte(script)}},
	}).Handler()
	ask := func(path string, header ...string) *http.Response {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Result()
	}
	read := func(r io.Reader) string {
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	for path, want := range map[string]string{"/": "<!doctype html>", "/app.js": script, "/api/health": `"ok":true`} {
		res := ask(path, "Accept-Encoding", "gzip, br")
		if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Content-Length") != "" || res.Header.Get("Vary") != "Accept-Encoding" {
			t.Errorf("%s: headers %v", path, res.Header)
			continue
		}
		z, err := gzip.NewReader(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if got := read(z); !strings.Contains(got, want) {
			t.Errorf("%s: body %.40q", path, got)
		}
	}

	// As it is for other clients, for a part of a file, and for pictures.
	if res := ask("/app.js"); res.Header.Get("Content-Encoding") != "" || read(res.Body) != script {
		t.Errorf("plain: headers %v", res.Header)
	}
	if res := ask("/app.js", "Accept-Encoding", "gzip", "Range", "bytes=0-4"); res.StatusCode != http.StatusPartialContent || read(res.Body) != "let a" {
		t.Errorf("range: status %d", res.StatusCode)
	}
	if res := ask("/img/a.jpg", "Accept-Encoding", "gzip"); res.Header.Get("Content-Encoding") != "" || read(res.Body) != "jpeg bytes" {
		t.Errorf("picture: headers %v", res.Header)
	}
	if res := ask("/img/none.jpg", "Accept-Encoding", "gzip"); res.StatusCode != http.StatusNotFound {
		t.Errorf("missing picture: status %d", res.StatusCode)
	}
}
