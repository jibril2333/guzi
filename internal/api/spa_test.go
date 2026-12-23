package api

import (
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rei/guzi"
)

// A page must not run with the script of another version: it stays blank then.
func TestPageNamesItsVersionOfEachFile(t *testing.T) {
	web := fstest.MapFS{
		"index.html": {Data: []byte(`<link rel="stylesheet" href="/styles.css"><a href="#/">x</a><script src="/app.js"></script>`)},
		"app.js":     {Data: []byte("one")}, "styles.css": {Data: []byte("css")},
	}
	h := (&Server{Web: web}).Handler()
	script := regexp.MustCompile(`/app\.js\?v=\w+`)

	page := get(t, h, "/")
	before := script.FindString(page.Body.String())
	if before == "" || !strings.Contains(page.Body.String(), "/styles.css?v=") || page.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("page = %s, %v", page.Body, page.Header())
	}
	if rec := get(t, h, before); rec.Body.String() != "one" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("script = %q, %v", rec.Body, rec.Header())
	}

	web["app.js"] = &fstest.MapFile{Data: []byte("two")}
	after := script.FindString(get(t, h, "/").Body.String())
	if after == before {
		t.Error("a new script has the address of the old one")
	}
	if rec := get(t, h, before); rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("the new script may be kept under the old address: %v", rec.Header())
	}
	if rec := get(t, h, "/no/such/page"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), after) {
		t.Errorf("unknown path: %d %s", rec.Code, rec.Body)
	}
}

func TestRealPageIsVersioned(t *testing.T) {
	web, err := fs.Sub(guzi.WebFS, "web")
	if err != nil {
		t.Fatal(err)
	}
	body := get(t, (&Server{Web: web}).Handler(), "/").Body.String()
	for _, f := range []string{"app.js", "styles.css", "icon.svg", "apple-touch-icon.png"} {
		if !strings.Contains(body, `"/`+f+`?v=`) {
			t.Errorf("%s has no version", f)
		}
	}
}
