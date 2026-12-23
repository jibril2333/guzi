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

// A restart cancels the refresh in progress. It must not count as done, or the
// next one waits a full interval.
func TestInterruptedRunIsNotRecorded(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	interrupt := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if interrupt {
			cancel()
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body></body></html>"))
	}))
	defer srv.Close()

	bg := context.Background()
	w := store.Watch{ID: "w", Name: "w", Keywords: []string{"w"},
		Sources: []store.Source{{Type: "site", URL: srv.URL + "/news/"}}}
	if err := st.UpsertWatch(bg, w); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Store: st, F: NewFetcher()}

	if err := r.Run(ctx); err == nil {
		t.Error("interrupted run returned no error")
	}
	if got := st.Meta(bg, "last_run"); got != "" {
		t.Errorf("last_run = %q after an interrupted run, want none", got)
	}
	if got := st.Meta(bg, "seeded:w"); got != "" {
		t.Errorf("seeded = %q after an interrupted run, want none", got)
	}

	interrupt = false
	if err := r.Run(bg); err != nil {
		t.Fatal(err)
	}
	if st.Meta(bg, "last_run") == "" || st.Meta(bg, "seeded:w") == "" {
		t.Error("completed run was not recorded")
	}
}

// Corrections to the rules and the glossary reach themes that are no longer
// read again.
func TestRetouch(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	w := store.Watch{ID: "w", Name: "w", Keywords: []string{"w"}}
	if err := st.UpsertWatch(ctx, w); err != nil {
		t.Fatal(err)
	}
	th := &store.Theme{WatchID: "w", Key: "https://example.com/1", Title: "old", Announced: "2026-01-01"}
	if _, _, err := st.SaveTheme(ctx, th, []store.Item{
		{Name: "缶バッジ", NameZh: "罐徽章", Price: "500円", Images: []string{"a.jpg"}},
		{Name: "別の記事のフィギュア 2026.12.22 Tue 19:25", NameZh: "x"},
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := st.GetTheme(ctx, th.ID)
	used := &store.Theme{WatchID: "w", Key: "https://example.com/2", Title: "『中古即納』フィギュアの最安値・価格比較", Announced: "2026-01-01"}
	if _, _, err := st.SaveTheme(ctx, used, nil); err != nil {
		t.Fatal(err)
	}

	r := &Runner{Store: st, F: NewFetcher(), Tr: translate.New(st)}
	if err := r.Run(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetTheme(ctx, th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].NameZh != "吧唧" || got.Items[0].Price != "500円" || len(got.Items[0].Images) != 1 {
		t.Errorf("items = %+v", got.Items)
	}
	if got.UpdatedAt != before.UpdatedAt || got.FirstSeen != before.FirstSeen {
		t.Error("retouching changed the dates of the theme")
	}
	if _, err := st.GetTheme(ctx, used.ID); err == nil {
		t.Error("a second-hand listing is still there")
	}
}

// New rules read an older announcement once more, and only once.
func TestRereadAfterRulesChange(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	date := time.Now().AddDate(0, 0, -100)
	article := `<h3>缶バッジ コレクション 500円(税込)</h3><p>缶バッジ コレクションの詳細</p>
<h3>アクリルスタンド 1,650円(税込)</h3><p>アクリルスタンドの詳細</p><h3>マフラータオル 2,200円(税込)</h3>`
	reads, unlisted := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/news/":
			fmt.Fprintf(w, `<html><body><ul><li><a href="/news/1.html">%s 作品 グッズ発売決定</a></li></ul></body></html>`, date.Format("2006.01.02"))
		case "/news/1.html":
			reads++
			fmt.Fprintf(w, `<html><body><article>%s</article></body></html>`, article)
		case "/old/1.html":
			unlisted++
			fmt.Fprintf(w, `<html><body><article>%s</article></body></html>`, article)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	w := store.Watch{ID: "w", Name: "作品", Keywords: []string{"作品"},
		Sources: []store.Source{{Type: "site", URL: srv.URL + "/news/"}}}
	if err := st.UpsertWatch(ctx, w); err != nil {
		t.Fatal(err)
	}
	key := srv.URL + "/news/1.html"
	th := &store.Theme{WatchID: "w", Key: key, Title: "作品 グッズ発売決定", Announced: date.Format("2006-01-02"),
		Sources: []store.Link{{Label: "官网", URL: key}}}
	if _, _, err := st.SaveTheme(ctx, th, []store.Item{{Name: "缶バッジ コレクション", Price: "1,650円"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPage(ctx, key, "theme"); err != nil {
		t.Fatal(err)
	}

	// A news article no list leads to any more, and one that is gone.
	far := date.AddDate(0, -6, 0).Format("2006-01-02")
	old := &store.Theme{WatchID: "w", Key: srv.URL + "/old/1.html", Title: "作品 ストア 開催!", Announced: far,
		Sources: []store.Link{{Label: "collabo-cafe.com", URL: srv.URL + "/old/1.html"}}}
	gone := &store.Theme{WatchID: "w", Key: srv.URL + "/old/2.html", Title: "作品 くじ 発売!", Announced: far,
		Sources: []store.Link{{Label: "collabo-cafe.com", URL: srv.URL + "/old/2.html"}}}
	for _, o := range []*store.Theme{old, gone} {
		if _, _, err := st.SaveTheme(ctx, o, []store.Item{{Name: "缶バッジ コレクションの詳細", Price: "1,650円"}}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetPage(ctx, o.Key, "theme"); err != nil {
			t.Fatal(err)
		}
	}

	r := &Runner{Store: st, F: NewFetcher(), Img: &Images{Dir: t.TempDir(), Store: st, F: NewFetcher()}, Tr: translate.New(st)}
	for run := 1; run <= 2; run++ {
		if err := r.Run(ctx); err != nil {
			t.Fatal(err)
		}
		o, err := st.GetTheme(ctx, old.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(o.Items) != 3 || o.Items[0].Price != "500円(税込)" || o.Title != old.Title || o.Announced != far || unlisted != 1 {
			t.Errorf("run %d: unlisted theme read %d times = %+v", run, unlisted, o)
		}
		if g, err := st.GetTheme(ctx, gone.ID); err != nil || len(g.Items) != 1 {
			t.Errorf("run %d: theme of a missing page = %+v, %v", run, g, err)
		}
		got, err := st.GetTheme(ctx, th.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Items) != 3 || got.Items[0].Price != "500円(税込)" || got.Items[2].Name != "マフラータオル" {
			t.Errorf("run %d: items = %+v", run, got.Items)
		}
		if reads != 1 {
			t.Errorf("run %d: article read %d times, want once", run, reads)
		}
	}
}

func TestKeepLineUp(t *testing.T) {
	long := make([]store.Item, 9)
	old := []*store.Theme{{Announced: "2020-01-01", Items: long}}
	if got := keepLineUp(long[:2], old); len(got) != 9 {
		t.Errorf("a page that lost its line-up left %d items", len(got))
	}
	if got := keepLineUp(long[:7], old); len(got) != 7 {
		t.Errorf("a corrected line-up has %d items, want 7", len(got))
	}
}
