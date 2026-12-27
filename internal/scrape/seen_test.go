package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/rei/guzi/internal/store"
	"github.com/rei/guzi/internal/translate"
)

// A theme seen before comes back once there is something new in it.
func TestSeenUntilItGrows(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	items := `<h3>缶バッジ コレクション 500円(税込)</h3><p>詳細</p><h3>アクリルスタンド 1,650円(税込)</h3><p>詳細</p>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/news/":
			fmt.Fprintf(w, `<html><body><ul><li><a href="/news/1.html">%s 作品 グッズ発売決定</a></li></ul></body></html>`, time.Now().Format("2006.01.02"))
		case "/news/1.html":
			fmt.Fprintf(w, `<html><body><article>%s</article></body></html>`, items)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if err := st.UpsertWatch(ctx, store.Watch{ID: "w", Name: "作品", Keywords: []string{"作品"},
		Sources: []store.Source{{Type: "site", URL: srv.URL + "/news/"}}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	run := func() (id int64, n int, seen bool) {
		t.Helper()
		r := &Runner{Store: st, F: NewFetcher(), Img: &Images{Dir: dir, Store: st, F: NewFetcher()}, Tr: translate.New(st)}
		if err := r.Run(ctx); err != nil {
			t.Fatal(err)
		}
		ts, err := st.WatchThemes(ctx, "w")
		if err != nil || len(ts) != 1 {
			t.Fatalf("%d themes, %v", len(ts), err)
		}
		marks, _ := st.SeenThemes(ctx)
		return ts[0].ID, len(ts[0].Items), marks[ts[0].ID]
	}
	id, n, _ := run()
	if err := st.SetSeen(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if _, again, seen := run(); again != n || !seen {
		t.Errorf("read again: %d items, seen %v; want %d, true", again, seen, n)
	}
	items += `<h3>マフラータオル 2,200円(税込)</h3><p>詳細</p>`
	if _, more, seen := run(); more <= n || seen {
		t.Errorf("grown: %d items, seen %v; want more than %d, false", more, seen, n)
	}
}
