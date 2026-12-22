package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSiteNewsRefs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><body>
<a href="/news/archives/category/information">INFORMATION</a>
<a href="/news/archives/">ARCHIVES</a>
<a href="/news/archives/9584"><time>2026 10.23</time> セリフジオラマアクリルスタンド 予約受付開始！</a>
<a href="/news/archives/2039"><time>2024.4.15</time> ショーグッズの事後通販が決定！</a>
</body>`)
	}))
	defer srv.Close()

	f := NewFetcher()
	f.Delay = 0
	refs, err := (&env{f: f}).siteNewsRefs(context.Background(), srv.URL+"/news/", 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []newsRef{
		{url: srv.URL + "/news/archives/9584", title: "セリフジオラマアクリルスタンド 予約受付開始！", date: "2026-10-23"},
		{url: srv.URL + "/news/archives/2039", title: "ショーグッズの事後通販が決定！", date: "2024-04-15"},
	}
	if len(refs) != len(want) {
		t.Fatalf("got %d refs %+v, want %d", len(refs), refs, len(want))
	}
	for i := range want {
		if refs[i] != want[i] {
			t.Errorf("ref %d = %+v, want %+v", i, refs[i], want[i])
		}
	}
}

func TestIsoDate(t *testing.T) {
	for in, want := range map[string]string{
		"2026.12.4 お知らせ":    "2026-12-04",
		"2026年7月3日":         "2026-07-03",
		"2026 12.04 お知らせ":   "2026-12-04",
		"2026 1/7スケールフィギュア": "",
	} {
		if got := isoDate(in); got != want {
			t.Errorf("isoDate(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFirstRecentDate(t *testing.T) {
	day := func(n int) time.Time { return time.Now().AddDate(0, 0, n) }
	text := "2011年1月7日放送開始。【受注開始日】" + day(-20).Format("2006年1月2日") +
		"【締切】" + day(-5).Format("2006年1月2日") + "【発売日】" + day(40).Format("2006年1月2日")
	if got, want := firstRecentDate(text), day(-20).Format("2006-01-02"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := firstRecentDate("【発売日】" + day(40).Format("2006年1月2日")); got != "" {
		t.Errorf("future date: got %q, want none", got)
	}
}
