package scrape

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rei/guzi/internal/store"
)

func TestRemind(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	type message struct{ Title, Message, Click string }
	var sent []message
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m message
		_ = json.NewDecoder(r.Body).Decode(&m)
		if status == http.StatusOK {
			sent = append(sent, m)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()

	if err := st.UpsertWatch(ctx, store.Watch{ID: "w", NameZh: "作品"}); err != nil {
		t.Fatal(err)
	}
	save := func(key, period string) int64 {
		t.Helper()
		th := &store.Theme{WatchID: "w", Key: key, Title: key, Kind: "popup", Announced: "2026-12-01", Period: period}
		if _, _, err := st.SaveTheme(ctx, th, []store.Item{{Name: "x"}, {Name: "y"}}); err != nil {
			t.Fatal(err)
		}
		return th.ID
	}
	mark := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ends := "2026年12月4日～2026年12月31日"
	theme, item, wanted, ordered := save("主题", ends), save("品项", ends), save("想买", ends), save("已下单", ends)
	save("未收藏", ends)
	later, over, open := save("以后", "2026年12月4日～2027年1月1日"), save("结束", "2026年12月4日～2026年12月26日"), save("发售", "2026年12月4日")
	for _, id := range []int64{theme, later, over, open} {
		mark(st.SetFavorite(ctx, id, "", true))
	}
	mark(st.SetFavorite(ctx, item, "x", true))
	buy := func(id int64, state string) {
		p := store.Purchase{State: state, Count: 1}
		p.ThemeID, p.Name = id, "x"
		mark(st.SetPurchase(ctx, p))
	}
	buy(wanted, "want")
	mark(st.SetFavorite(ctx, ordered, "x", true))
	buy(ordered, "ordered")

	r := &Runner{Store: st}
	at := func(day, hour int) []string {
		t.Helper()
		sent = nil
		_ = r.Remind(ctx, time.Date(2026, 12, day, hour, 0, 0, 0, tokyo))
		var out []string
		for _, m := range sent {
			out = append(out, m.Message)
		}
		return out
	}
	want := func(what string, got []string, last string, titles ...string) {
		t.Helper()
		var all []string
		for _, s := range titles {
			all = append(all, s+"\n快闪店\n"+last+" 结束")
		}
		if !slices.Equal(got, all) {
			t.Errorf("%s: %q, want %q", what, got, all)
		}
	}

	want("without a topic", at(28, 12), "")
	set := st.Settings(ctx)
	set.Ntfy = store.Ntfy{Server: srv.URL, Topic: "goods"}
	set.SiteURL = "https://guzi.example.com"
	mark(st.SaveSettings(ctx, set))
	want("four days before", at(27, 12), "")
	want("at night", at(28, 8), "")
	status = http.StatusBadGateway
	want("while ntfy is down", at(28, 12), "")
	status = http.StatusOK
	want("three days before", at(28, 12), "2026.12.31", "主题", "品项", "想买")
	if m := sent[0]; m.Title != "谷子 · 作品 剩余 3 天" || m.Click != "https://guzi.example.com/#/t/1" {
		t.Errorf("message = %+v", m)
	}
	want("once", at(28, 13), "")

	ends = "2026年12月4日～2027年1月5日"
	save("主题", ends)
	want("another", at(29, 12), "2027.01.01", "以后")
	want("put off", at(31, 12), "")
	want("near once more", at(33, 12), "2027.01.05", "主题")
}
