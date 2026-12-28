package scrape

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rei/guzi/internal/store"
)

func TestAnnouncement(t *testing.T) {
	w := store.Watch{ID: "w", Name: "魔法使いの夜", NameZh: "魔法使之夜"}
	theme := func(period string) *store.Theme {
		return &store.Theme{Title: "魔法使いの夜 POP UP STORE", Kind: "popup", Announced: "2026-12-01", Period: period}
	}
	for _, c := range []struct {
		name  string
		theme *store.Theme
		isNew bool
		added int
		event string
		lines []string
	}{
		{"new", theme("2026年12月17日〜2027年1月31日"), true, 24, "魔法使之夜 新周边 24 件",
			[]string{"魔法使いの夜 POP UP STORE", "快闪店", "2026.12.17 – 2027.01.31"}},
		{"without items", theme(""), true, 0, "魔法使之夜 新周边 0 件",
			[]string{"魔法使いの夜 POP UP STORE", "快闪店"}},
		{"grown", theme("2026年12月17日 7:00〜"), false, 5, "魔法使之夜 新增品项 5 件",
			[]string{"魔法使いの夜 POP UP STORE", "快闪店", "2026.12.17 开始"}},
		{"until", theme("～2027年1月31日 23時59分まで"), true, 1, "魔法使之夜 新周边 1 件",
			[]string{"魔法使いの夜 POP UP STORE", "快闪店", "2027.01.31 结束"}},
	} {
		n := 24
		if c.isNew {
			n = c.added
		}
		m, ok := announcement(w, c.theme, n, c.isNew, c.added)
		if !ok || m.Event != c.event || !slices.Equal(m.Lines, c.lines) {
			t.Errorf("%s: %v %q %q", c.name, ok, m.Event, m.Lines)
		}
	}
	if _, ok := announcement(w, theme(""), 24, false, 0); ok {
		t.Error("a theme that gained nothing is announced")
	}
	if m, _ := announcement(store.Watch{Name: "EVA"}, theme(""), 1, true, 1); m.Event != "EVA 新周边 1 件" {
		t.Errorf("without a Chinese name: %q", m.Event)
	}
}

// What reaches the phone: the site first, and the theme behind a tap.
func TestAnnounceSends(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		got = append(got, m)
	}))
	defer srv.Close()
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	set := store.Settings{Ntfy: store.Ntfy{Server: srv.URL, Topic: "goods"}, SiteURL: "https://guzi.example.com"}
	if err := st.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Store: st}
	w := store.Watch{ID: "w", Name: "作品", NameZh: "作品"}
	th := &store.Theme{ID: 7, Title: "作品 くじ", Kind: "kuji"}

	r.announce(ctx, w, th, 3, true, 3)
	if len(got) != 0 {
		t.Fatalf("the history of a watch is announced: %v", got)
	}
	_ = st.SetMeta(ctx, "seeded:w", "1")
	r.announce(ctx, w, th, 3, true, 3)
	set.SiteURL = ""
	_ = st.SaveSettings(ctx, set)
	r.announce(ctx, w, th, 3, true, 3)
	if len(got) != 2 {
		t.Fatalf("%d messages, want 2", len(got))
	}
	m := got[0]
	if m["topic"] != "goods" || m["title"] != "谷子 · 作品 新周边 3 件" || m["message"] != "作品 くじ\n抽赏" ||
		m["click"] != "https://guzi.example.com/#/t/7" || len(m["tags"].([]any)) != 1 || m["tags"].([]any)[0] != "package" {
		t.Errorf("sent %v", m)
	}
	if _, ok := m["actions"]; ok {
		t.Errorf("a button without the app: %v", m)
	}
	if _, ok := got[1]["click"]; ok {
		t.Errorf("a link without a site address: %v", got[1])
	}

	_ = st.SetAppUntil(ctx, time.Now().Add(time.Hour))
	r.announce(ctx, w, th, 3, true, 3)
	set.SiteURL = "https://guzi.example.com"
	_ = st.SaveSettings(ctx, set)
	r.announce(ctx, w, th, 3, true, 3)
	if m := got[2]; m["click"] != "guzi://t/7" || m["actions"] != nil {
		t.Errorf("with the app and no site address: %v", m)
	}
	button, _ := json.Marshal(got[3]["actions"])
	if got[3]["click"] != "guzi://t/7" || string(button) != `[{"action":"view","label":"打开网页","url":"https://guzi.example.com/#/t/7"}]` {
		t.Errorf("with the app: %v", got[3])
	}
}
