package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rei/guzi/internal/store"
	"github.com/rei/guzi/internal/translate"
)

func items(names ...string) []RawItem {
	var out []RawItem
	for _, n := range names {
		out = append(out, RawItem{Name: n})
	}
	return out
}

// groupsOf maps each announcement to the main one of its group.
func groupsOf(cands []Candidate, kw ...string) map[string]string {
	for i, c := range cands {
		for j := range c.Pages {
			cands[i].Pages[j].URL = c.Key
		}
	}
	out := map[string]string{}
	for _, g := range cluster(cands, kw) {
		for _, c := range g {
			out[c.Key] = g[0].Key
		}
	}
	return out
}

func check(t *testing.T, got, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s grouped under %s, want %s (all: %v)", k, got[k], v, got)
		}
	}
}

// One pop-up shop, announced in October and with its line-up in December.
func TestClusterSameEvent(t *testing.T) {
	period := func(p string, names ...string) []Page { return []Page{{Period: p, Items: items(names...)}} }
	check(t, groupsOf([]Candidate{
		{Key: "marui-pr", Label: "PR TIMES", Rank: 2, Date: "2026-12-10", Title: "「TVアニメ『進撃の巨人』 POP UP SHOP in マルイ vol.5」の開催が決定！",
			Pages: period("2026年12月25日(金)～2027年1月10日(日)")},
		{Key: "marui-oct", Label: "collabo-cafe.com", Rank: 3, Date: "2026-10-22", Title: "進撃の巨人 月と太陽 POP UP SHOP in 新宿 12月25日より開催!"},
		{Key: "marui-dec", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-11", Title: "進撃の巨人 月と太陽 POP UP in 新宿マルイメン 12月25日開催!"},
		{Key: "loft-pr", Label: "PR TIMES", Rank: 2, Date: "2026-12-17", Title: "「TVアニメ『進撃の巨人』POP UP STORE in ロフト vol.3」の開催が決定！",
			Pages: period("2026年12月17日12:00～12月21日23:59", "描き下ろし 星空コートver. ブロマイド", "描き下ろし 星空コートver. アクリルブロック")},
		{Key: "loft-oct", Label: "collabo-cafe.com", Rank: 3, Date: "2026-10-23", Title: "進撃の巨人 星空コート POP UP STORE in ロフト 1月8日より開催!"},
		{Key: "other", Label: "collabo-cafe.com", Rank: 3, Date: "2026-11-24", Title: "進撃の巨人 再響 POP UP SHOP in 5会場 12月23日より順次開催!"},
	}, "進撃の巨人"), map[string]string{
		"marui-oct": "marui-pr", "marui-dec": "marui-pr", "loft-oct": "loft-pr", "other": "other",
	})

	rivals := "“一番くじ ジョジョの奇妙な冒険 The Gathering of RIVALS”が、2026年11月21日より順次発売される。"
	check(t, groupsOf([]Candidate{
		{Key: "first", Label: "collabo-cafe.com", Rank: 3, Date: "2026-10-30", Title: "ジョジョ The Gathering of RIVALS 一番くじ 11月21日より発売!"},
		{Key: "today", Label: "famitsu.com", Rank: 3, Date: "2026-11-21", Title: "『ジョジョ』各部の宿敵が揃う一番くじが本日（11/21）発売。",
			Pages: []Page{{Period: "2026年07月02日", Summary: rivals}}},
		{Key: "avail", Label: "inside-games.jp", Rank: 3, Date: "2026-11-20", Title: "新作一番くじ「ジョジョ」がアベイルでも買える！",
			Pages: []Page{{Summary: "「一番くじ ジョジョの奇妙な冒険 The Gathering of RIVALS」について、アベイルの一部店舗でも販売が決定！"}}},
		{Key: "gold", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-21", Title: "ジョジョ 黄金の風 STAND RUSH! 一番くじ 2027年5月1日発売!"},
		{Key: "figure", Label: "官网", Rank: 1, Date: "2026-12-19", Title: "「ジョジョの奇妙な冒険 黄金の風 コレクションフィギュアRICH」発売決定！"},
	}, "ジョジョの奇妙な冒険", "ジョジョ"), map[string]string{
		"today": "first", "avail": "first", "gold": "gold", "figure": "figure",
	})
}

// Announcements that look alike but are about different goods.
func TestClusterKeepsApart(t *testing.T) {
	box := []string{"ぬいぐるみ 岩見沢寧々", "ぬいぐるみ 美東美織", "ぬいぐるみ 姫路紗良"}
	with := func(names ...string) []Page { return []Page{{Items: items(append(names, box...)...)}} }
	got := groupsOf([]Candidate{
		// two releases of one day under one headline
		{Key: "room", Label: "PR TIMES", Rank: 2, Date: "2026-11-13", Title: "映画『超かぐや姫！』の新商品が発売決定！",
			Pages: []Page{{Items: items("〈FUSHIのルームウェア〉 アクリルスタンド", "〈FUSHIのルームウェア〉 アクリルキーホルダー", "トレーディング缶バッジB", "〈FUSHIのルームウェア〉 ダイカットステッカー")}}},
		{Key: "idol", Label: "PR TIMES", Rank: 2, Date: "2026-11-13", Title: "映画『超かぐや姫！』の新商品が発売決定！",
			Pages: []Page{{Items: items("〈アイドル風衣装〉 アクリルスタンド", "〈アイドル風衣装〉 アクリルキーホルダー", "トレーディング缶バッジB", "〈アイドル風衣装〉 ダイカットステッカー")}}},
		// the site's product box under every article
		{Key: "birthday", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-03", Title: "超かぐや姫! 彩葉 誕生日グッズ発売!", Pages: with()},
		{Key: "fair", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-05", Title: "超かぐや姫! フェア in ゲーマーズ 12月26日より開催!", Pages: with("イラストカード")},
		{Key: "summer", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-07", Title: "超かぐや姫! 夏服グッズが再販", Pages: with("レザーパスケース", "マウスパッド")},
		// a figure and a shop that share a character's name
		{Key: "yachiyo", Label: "PR TIMES", Rank: 2, Date: "2026-12-09", Title: "『超かぐや姫！』より、「ツクヨミ」での姿でフィギュア化。"},
		{Key: "shop", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-09", Title: "超かぐや姫! ツクヨミ ポップアップストア in 渋谷 12月27日開催!"},
		// two shops opening on one day
		{Key: "umeda", Label: "PR TIMES", Rank: 2, Date: "2026-10-01", Title: "『超かぐや姫！』POP UP STOREが開催決定！", Pages: []Page{{Period: "2026年10月9日～10月20日", Venue: "阪急うめだ本店 9F"}}},
		{Key: "hakata", Label: "collabo-cafe.com", Rank: 3, Date: "2026-10-02", Title: "超かぐや姫! ストア in 博多 10月9日より開催!", Pages: []Page{{Venue: "ハンズ博多店"}}},
	}, "超かぐや姫！", "超かぐや姫!")
	for k, v := range got {
		if k != v {
			t.Errorf("%s merged into %s", k, v)
		}
	}
}

// The best match takes a publisher's place in a group, and stock phrases
// (開催決定) match nothing.
func TestClusterBestMatch(t *testing.T) {
	check(t, groupsOf([]Candidate{
		{Key: "cafe", Label: "官网", Rank: 1, Date: "2026-12-02", Title: "アニメ『ジョジョの奇妙な冒険』のコラボカフェ開催決定！渋谷、心斎橋、名古屋の各PARCOで12月スタート！"},
		{Key: "camper-pr", Label: "PR TIMES", Rank: 2, Date: "2026-12-04", Title: "「CAMPER（カンペール）」・アニメ『ジョジョの奇妙な冒険』コラボレーションアイテム、渋谷PARCO・池袋PARCOにて先行限定発売"},
		{Key: "cafe-pr", Label: "PR TIMES", Rank: 2, Date: "2026-12-04", Title: "アニメ『ジョジョの奇妙な冒険』のコラボカフェ開催決定！渋谷、心斎橋、名古屋PARCOで12月スタート。"},
		{Key: "bazaar", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-10", Title: "ジョジョ × パルコグランバザール&POP UP 12月28日より開催!"},
		{Key: "arima", Label: "famitsu.com", Rank: 3, Date: "2026-12-05", Title: "【ジョジョ】JRA有馬記念コラボが開催決定。グッズ多数公開"},
		{Key: "bazaar-news", Label: "inside-games.jp", Rank: 3, Date: "2026-12-10", Title: "パルコで「ジョジョ」タイアップの「グランバザール」開催決定！"},
		{Key: "camper-news", Label: "getnews.jp", Rank: 3, Date: "2026-12-22", Title: "「CAMPER」と『ジョジョの奇妙な冒険』がコラボ！イギーモチーフのバッグやミニ財布、チャームが登場"},
	}, "ジョジョの奇妙な冒険", "ジョジョ"), map[string]string{
		"cafe-pr": "cafe", "camper-pr": "camper-pr", "camper-news": "camper-pr", "bazaar": "bazaar", "bazaar-news": "bazaar", "arima": "arima",
	})
}

// Words of the work's own title match nothing, and a write-up of the same
// rank that matches better wins over a press release.
func TestClusterWorkWords(t *testing.T) {
	check(t, groupsOf([]Candidate{
		{Key: "game", Label: "PR TIMES", Rank: 2, Date: "2026-12-10", Title: "『キノコ伝説』×TVアニメ『進撃の巨人』12/1(火)よりコラボ開催！キノコ大陸で巨人を駆逐せよ！"},
		{Key: "kuji", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-11", Title: "一番くじ 進撃の巨人 襲撃 2027年5月31日より順次発売!"},
		{Key: "kuji-news", Label: "docomo.ne.jp", Rank: 3, Date: "2026-12-12", Title: "「進撃の巨人」新作一番くじが5月31日発売！“レベリオ襲撃”のエレン巨人や戦鎚が先行公開"},
	}, "進撃の巨人"), map[string]string{"game": "game", "kuji": "kuji", "kuji-news": "kuji"})
}

// A café and a pop-up shop in one city are two events, unless the headline of
// one names both.
func TestClusterCafeAndShop(t *testing.T) {
	check(t, groupsOf([]Candidate{
		{Key: "cafe", Label: "官网", Rank: 1, Date: "2026-10-10", Title: "渋谷・心斎橋・名古屋の各PARCOにてコラボカフェ期間限定開催！"},
		{Key: "shop-news", Label: "collabo-cafe.com", Rank: 3, Date: "2026-10-13", Title: "BLEACH ポップアップストア in 心斎橋PARCO 11月28日より開催!"},
		{Key: "cafe-news", Label: "example.jp", Rank: 3, Date: "2026-10-12", Title: "BLEACH カフェ 心斎橋・名古屋で開催"},
	}, "BLEACH"), map[string]string{"cafe": "cafe", "cafe-news": "cafe", "shop-news": "shop-news"})
	check(t, groupsOf([]Candidate{
		{Key: "cafe", Label: "官网", Rank: 1, Date: "2026-12-02", Title: "コラボカフェ開催決定！静岡PARCOではカフェグッズショップ開催！"},
		{Key: "news", Label: "collabo-cafe.com", Rank: 3, Date: "2026-12-04", Title: "ジョジョ カフェ in 静岡PARCO 開催!"},
	}, "ジョジョ"), map[string]string{"cafe": "cafe", "news": "cafe"})
}

func TestSummaryDate(t *testing.T) {
	for in, want := range map[string]string{
		"予約受付中の「Blu-ray BOX」（2027年2月24日(水)発売）のジャケットが公開": "2027-02-24",
		"2026年12月18日(金)に発売決定！":                          "2026-12-18",
		"第1弾は2026年11月1日発売、第2弾は2026年12月1日発売":             "",
		"2026年2月21日(土)から23日(月・祝)までの3日間":                 "",
	} {
		if got := summaryDate(in); got != want {
			t.Errorf("summaryDate(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsSale(t *testing.T) {
	for in, want := range map[string]bool{
		"Nintendo Switchの人気タイトルが最大93%OFF！サマーセール本日よりスタート": true,
		"対象ソフトに使えるクーポンを配布":                               true,
		"新作フィギュア発売決定！予約で10%OFF":                          false,
		"POP UP STORE開催！初日は5%OFF":                        false,
		"アクリルスタンドなど新商品が公開":                               false,
	} {
		if got := isSale(in); got != want {
			t.Errorf("isSale(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPickPeriod(t *testing.T) {
	if got := pickPeriod("2026-12-23", "2027年3月28日", "【大阪/道頓堀】2026年12月23日～2027年1月11日"); !strings.HasPrefix(got, "【大阪") {
		t.Errorf("pickPeriod = %q", got)
	}
	if got := pickPeriod("", "", "2026年12月下旬"); got != "2026年12月下旬" {
		t.Errorf("pickPeriod = %q", got)
	}
}

func TestStartDate(t *testing.T) {
	for _, c := range []struct{ title, period, announced, want string }{
		{"魔法使いの夜 ポップアップストア in 渋谷 12月25日より開催!", "", "2026-12-21", "2026-12-25"},
		{"進撃の巨人 星空コート POP UP STORE in ロフト 1月8日より開催!", "", "2026-10-23", "2027-01-08"},
		{"『FGO』一番くじが本日（10/31）発売。", "2026年07月02日", "2026-10-31", "2026-10-31"},
		{"『FGO』一番くじ、ファン騒然（1/2）", "", "2025-09-17", ""},
		{"", "2026年 12月 25日(金)～2027年1月11日(月・祝)", "2026-12-09", "2026-12-25"},
		{"", "11/27(金)～12/6(日)…", "2026-11-05", "2026-11-27"},
		{"", "【東京/新宿】2026年9月18日～9月27日", "2026-09-04", "2026-09-18"},
		{"", "～2027年1月10日 23時59分まで", "2026-12-17", ""},
		{"", "2026年11月3週より順次登場予定", "2026-11-12", ""},
	} {
		if got := startDate(c.title, c.period, c.announced); got != c.want {
			t.Errorf("startDate(%q, %q) = %q, want %q", c.title, c.period, got, c.want)
		}
	}
}

func TestFullTitle(t *testing.T) {
	cut := "Nintendo Switchの「シュタインズ・ゲート」「メモリーズオフ」など人気タイトルが最大93…"
	full := "Nintendo Switchの「シュタインズ・ゲート」「メモリーズオフ」など人気タイトルが最大93%OFF！MAGES.サマーセール本日よりスタート"
	if got := fullTitle(cut, full); got != full || !saleRe.MatchString(got) {
		t.Errorf("fullTitle = %q", got)
	}
	if got := fullTitle(cut, "PR TIMES"); got != cut {
		t.Errorf("fullTitle of another page = %q", got)
	}
}

// A refresh merges themes stored apart, keeps what each of them had, removes
// a discount whose headline had been cut short, and then settles.
func TestRunMergesStoredThemes(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if strings.HasPrefix(r.URL.Path, "/sale") {
			fmt.Fprint(w, `<html><head><meta property="og:title" content="作品など人気タイトルが最大93%OFF！"></head></html>`)
			return
		}
		fmt.Fprint(w, "<html><body></body></html>")
	}))
	defer srv.Close()

	if err := st.UpsertWatch(ctx, store.Watch{ID: "w", Name: "作品", Keywords: []string{"作品"},
		Sources: []store.Source{{Type: "site", URL: srv.URL + "/news/"}}}); err != nil {
		t.Fatal(err)
	}
	save := func(label, key, title, date, period string, names ...string) {
		t.Helper()
		var its []store.Item
		for _, n := range names {
			its = append(its, store.Item{Name: n})
		}
		th := &store.Theme{WatchID: "w", Key: key, Title: title, Kind: "popup", Announced: date, Period: period,
			Sources: []store.Link{{Label: label, URL: key}}, Gallery: []string{date + ".jpg"}}
		if _, _, err := st.SaveTheme(ctx, th, its); err != nil {
			t.Fatal(err)
		}
		if err := st.SetPage(ctx, key, "theme"); err != nil {
			t.Fatal(err)
		}
	}
	save("collabo-cafe.com", "https://news.example/shop", "作品 ポップアップストア in 渋谷 12月25日より開催!", "2026-12-21", "", "アクリルスタンド", "デスクマット")
	save("官网", "https://official.example/shop", "POPUP SHOPが開催決定！", "2026-12-09", "2026年12月25日(金)～2027年1月11日(月)")
	save("collabo-cafe.com", "https://news.example/other", "作品 ポップアップストア in 大阪 11月3日より開催!", "2026-10-30", "", "缶バッジ")
	save("PR TIMES", srv.URL+"/sale", "作品など人気タイトルが最大93…", "2026-07-23", "")

	r := &Runner{Store: st, F: NewFetcher(), Img: &Images{Dir: t.TempDir(), Store: st, F: NewFetcher()}, Tr: translate.New(st)}
	for run := 1; run <= 2; run++ {
		if err := r.Run(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := st.WatchThemes(ctx, "w")
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 {
			t.Fatalf("run %d: %d themes, want 2: %+v", run, len(got), got)
		}
		for _, th := range got {
			if th.Key == "https://news.example/other" {
				continue
			}
			if th.Title != "POPUP SHOPが開催決定！" || len(th.Items) != 2 || len(th.Sources) != 2 || len(th.Gallery) != 2 ||
				th.Announced != "2026-12-09" || !strings.HasPrefix(th.Period, "2026年12月25日") {
				t.Errorf("run %d: merged theme = %+v", run, th)
			}
		}
	}
	if status, _, _ := st.PageStatus(ctx, srv.URL+"/sale"); status != "skip" {
		t.Errorf("discount page is %q, want skip", status)
	}
}
