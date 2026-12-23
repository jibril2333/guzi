package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rei/guzi/internal/store"
	"github.com/rei/guzi/internal/thumb"
)

// The deploy workflow waits until this response contains the commit it built.
func TestHealthReportsVersion(t *testing.T) {
	h := (&Server{Version: "0123abc", Web: fstest.MapFS{}}).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "0123abc") {
		t.Fatalf("body %q does not contain the version", rec.Body.String())
	}
}

func TestFavicon(t *testing.T) {
	h := (&Server{Web: fstest.MapFS{}}).Handler()
	if rec := get(t, h, "/favicon.ico"); rec.Code != http.StatusFound || rec.Header().Get("Location") != "/icon.svg" {
		t.Errorf("status %d, location %q", rec.Code, rec.Header().Get("Location"))
	}
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestThemeDays(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.UpsertWatch(ctx, store.Watch{ID: "w"}); err != nil {
		t.Fatal(err)
	}
	th := &store.Theme{WatchID: "w", Key: "k", Title: "t", Announced: "2026-12-20", Period: "12月25日(金)～1月10日(日)"}
	if _, _, err := st.SaveTheme(ctx, th, nil); err != nil {
		t.Fatal(err)
	}
	h := (&Server{Store: st, Web: fstest.MapFS{}}).Handler()
	type days struct{ Title, Starts, Ends string }
	want := days{"t", "2026-12-25", "2027-01-10"}

	var list []days
	if err := json.Unmarshal(get(t, h, "/api/themes").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != want {
		t.Errorf("list = %+v", list)
	}
	var one days
	if err := json.Unmarshal(get(t, h, "/api/themes/1").Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if one != want {
		t.Errorf("theme = %+v", one)
	}
}

func TestThumb(t *testing.T) {
	src := t.TempDir()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1600, 1600)), nil); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"a.jpg": buf.Bytes(), "b.avif": []byte("avif bytes")} {
		if err := os.WriteFile(filepath.Join(src, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := (&Server{ImgDir: src, Thumbs: &thumb.Maker{Src: src, Dir: t.TempDir()}, Web: fstest.MapFS{}}).Handler()

	rec := get(t, h, "/thumb/mini/a.jpg")
	img, err := jpeg.Decode(rec.Body)
	if err != nil || img.Bounds().Size() != thumb.Sizes["mini"] {
		t.Errorf("status %d, %v", rec.Code, err)
	}
	// A format that cannot be scaled is served as it is.
	if rec := get(t, h, "/thumb/mini/b.avif"); rec.Code != http.StatusOK || rec.Body.String() != "avif bytes" {
		t.Errorf("avif: status %d, body %q", rec.Code, rec.Body.String())
	}
	for _, p := range []string{"/thumb/mini/none.jpg", "/thumb/huge/a.jpg", "/thumb/mini/..%2Fa.jpg", "/thumb/mini/.tmp"} {
		if rec := get(t, h, p); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", p, rec.Code)
		}
	}
}
