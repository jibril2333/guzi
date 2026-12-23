package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rei/guzi/internal/store"
	"github.com/rei/guzi/internal/translate"
)

var haibara = store.Character{ID: "haibara", Names: []string{"灰原", "哀ちゃん"}, Voice: "林原めぐみ"}

func TestMentions(t *testing.T) {
	const head = `<html><body><article><h1>名探偵コナンの新商品が発売!</h1>`
	for name, c := range map[string]struct {
		title, body string
		want        bool
	}{
		"headline":      {"『名探偵コナン』灰原哀のフィギュアが登場", "", true},
		"line-up":       {"名探偵コナンの新商品が発売!", `<p>江戸川コナン・灰原哀・安室透の全8種</p>`, true},
		"product":       {"名探偵コナンの新商品が発売!", `<h3>コナン&amp;灰原セット(メンズ)</h3><p>3,300円(税込)</p>`, true},
		"nowhere":       {"名探偵コナンの新商品が発売!", `<p>江戸川コナン・安室透の全2種</p>`, false},
		"cast":          {"名探偵コナンの新刊が発売!", `<table><tr><th>灰原哀</th><td>林原めぐみ</td></tr></table>`, false},
		"cast line":     {"名探偵コナンの新刊が発売!", `<p>灰原哀役 林原めぐみ</p>`, false},
		"other article": {"名探偵コナン くじ発売!", `<a href="/x"><h3>名探偵コナン × しまむら</h3><div class="card-excerpt">「コナンと灰原」のセットです。</div></a>`, false},
	} {
		p := page(t, head+c.body+`</article></body></html>`)
		if got := mentions(Candidate{Title: c.title, Pages: []Page{p}}, haibara); got != c.want {
			t.Errorf("%s: mentions = %v, want %v\n%s", name, got, c.want, p.Text)
		}
	}
}

func TestNamed(t *testing.T) {
	for text, want := range map[string]bool{
		"レムのフィギュアが登場": true, "ラム&レム アクリルスタンド": true, "レム・ラム": true, "ハーレム王": false, "プレミアム": false,
		"レムリア大陸": false, "ハーレムのレム": true, "Emiのグッズ": true, "Emilia ver.": false, "": false,
	} {
		if got := named(text, []string{"レム", "Emi"}); got != want {
			t.Errorf("named(%q) = %v, want %v", text, got, want)
		}
	}
}

// One work, two characters: every announcement stays, each with the characters
// it names. Followed for the characters alone, those that name none go.
func TestCharactersOfAWork(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	articles := []string{
		`<h3>アクリルスタンド 青子 1,650円(税込)</h3><h3>アクリルスタンド 有珠 1,650円(税込)</h3>`,
		`<h3>缶バッジ 500円(税込)</h3><p>描き下ろしの有珠を使用</p>`,
		`<h3>マフラータオル 2,200円(税込)</h3>`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		var n int
		if _, err := fmt.Sscanf(r.URL.Path, "/news/%d.html", &n); err == nil {
			fmt.Fprintf(w, `<html><body><article>%s</article></body></html>`, articles[n])
			return
		}
		date := time.Now().AddDate(0, 0, -30).Format("2006.01.02")
		for i, name := range []string{"コラボカフェ グッズ", "一番くじ グッズ", "ポップアップ グッズ"} {
			fmt.Fprintf(w, `<li><a href="/news/%d.html">%s %s発売決定</a></li>`, i, date, name)
		}
	}))
	defer srv.Close()

	aoko := store.Character{ID: "aoko", NameZh: "青子", Names: []string{"青子"}}
	alice := store.Character{ID: "alice", NameZh: "有珠", Names: []string{"有珠"}}
	run := func(w store.Watch) map[string][]string {
		t.Helper()
		w.ID, w.Name, w.Keywords = "w", "w", []string{"作品"}
		w.Sources = []store.Source{{Type: "site", URL: srv.URL + "/news/"}}
		if err := st.UpsertWatch(ctx, w); err != nil {
			t.Fatal(err)
		}
		f := NewFetcher()
		f.Delay = 0
		if err := (&Runner{Store: st, F: f, Tr: translate.New(st)}).Run(ctx); err != nil {
			t.Fatal(err)
		}
		ts, err := st.ListThemes(ctx, "w")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]string{}
		for _, th := range ts {
			out[th.Key[len(srv.URL):]] = th.Characters
		}
		return out
	}
	check := func(what string, got map[string][]string, want ...[]string) {
		t.Helper()
		for i, w := range want {
			key := fmt.Sprintf("/news/%d.html", i)
			if g, ok := got[key]; !ok || !slices.Equal(g, w) {
				t.Errorf("%s: %s names %v (%v), want %v", what, key, g, ok, w)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: %d themes, want %d", what, len(got), len(want))
		}
	}
	// The characters are added to a work that is followed already.
	check("work", run(store.Watch{}), []string{}, []string{}, []string{})
	check("one", run(store.Watch{Characters: []store.Character{aoko}}), []string{"aoko"}, []string{}, []string{})
	check("two", run(store.Watch{Characters: []store.Character{aoko, alice}}), []string{"aoko", "alice"}, []string{"alice"}, []string{})
	check("one again", run(store.Watch{Characters: []store.Character{alice}}), []string{"alice"}, []string{"alice"}, []string{})

	// For its characters alone at first, then as a whole.
	if _, err := st.DB.Exec(`DELETE FROM themes; DELETE FROM pages; DELETE FROM meta`); err != nil {
		t.Fatal(err)
	}
	if got := run(store.Watch{Characters: []store.Character{aoko}, CharactersOnly: true}); len(got) != 1 || !slices.Equal(got["/news/0.html"], []string{"aoko"}) {
		t.Errorf("alone = %v", got)
	}
	check("whole", run(store.Watch{Characters: []store.Character{aoko}}), []string{"aoko"}, []string{}, []string{})
}
