package scrape

import "testing"

func TestClusterMergesAcrossSources(t *testing.T) {
	kw := []string{"魔法使いの夜"}
	cands := []Candidate{
		{Key: "o1", Label: "官网", Rank: 1, Date: "2026-11-18", Title: "8大タイアップ第5弾「GiGO」とのタイアップが決定！"},
		{Key: "o2", Label: "官网", Rank: 1, Date: "2026-11-11", Title: "8大タイアップ第4弾「TSUTAYA」にてPOP UP SHOPの実施が決定！"},
		{Key: "p1", Label: "PR TIMES", Rank: 2, Date: "2026-11-18", Title: "12月5日(土)より『魔法使いの夜 × GiGO キャンペーン』の開催が決定！"},
		{Key: "p2", Label: "PR TIMES", Rank: 2, Date: "2026-11-12", Title: "システムサービスから「劇場アニメーション『魔法使いの夜』」のプライズが連続登場！"},
		{Key: "o3", Label: "官网", Rank: 1, Date: "2026-10-28", Title: "8大タイアップ第2弾「JR東海 推し旅」とのタイアップが決定！"},
		{Key: "p3", Label: "PR TIMES", Rank: 2, Date: "2026-11-13", Title: "「劇場アニメーション『魔法使いの夜』×JR東海 推し旅コラボキャンペーン」が開催決定！"},
	}
	groups := cluster(cands, kw)
	byKey := map[string][]string{}
	for _, g := range groups {
		for _, c := range g {
			byKey[g[0].Key] = append(byKey[g[0].Key], c.Key)
		}
	}
	if got := byKey["o1"]; len(got) != 2 || got[1] != "p1" {
		t.Errorf("GiGO group = %v, want [o1 p1]", got)
	}
	if got := byKey["o3"]; len(got) != 2 || got[1] != "p3" {
		t.Errorf("JR group = %v, want [o3 p3]", got)
	}
	if len(byKey["o2"]) != 1 || len(byKey["p2"]) != 1 {
		t.Errorf("unrelated announcements merged: %v", byKey)
	}
}

// A character name shared by two news write-ups must not pull a third
// campaign into the group.
func TestClusterDoesNotChain(t *testing.T) {
	kw := []string{"魔法使いの夜", "まほよ"}
	cands := []Candidate{
		{Key: "marui", Label: "官网", Rank: 1, Date: "2026-11-04", Title: "8大タイアップ第3弾「新宿マルイ アネックス」にてPOPUPSHOPの実施が決定！"},
		{Key: "demae", Label: "PR TIMES", Rank: 2, Date: "2026-11-13", Title: "劇場アニメーション『魔法使いの夜』×「出前館」コラボキャンペーン「魔法使いの夜食」を本日より開催"},
		{Key: "cc", Label: "collabo-cafe.com", Rank: 3, Date: "2026-11-08", Title: "魔法使いの夜 公開記念 POP UP SHOP in 新宿 11月27日より開催!"},
		{Key: "dengeki", Label: "dengekionline.com", Rank: 3, Date: "2026-11-13", Title: "『魔法使いの夜』×出前館コラボ実施！ 注文回数に応じて限定グッズが当たる"},
		{Key: "pash", Label: "pashplus.jp", Rank: 3, Date: "2026-11-13", Title: "【まほよ】映画『魔法使いの夜』と「出前館」とのコラボが決定！ 限定衣装の草十郎が描かれた限定グッズが当たる"},
		{Key: "niji", Label: "nijimen.kusuguru.co.jp", Rank: 3, Date: "2026-11-19", Title: "『魔法使いの夜』ストローチャーム＆ドリンクカップホルダーがローソン・ユナイテッドシネマで11月20日発売！青子・有珠・草十郎のチャームが購入者特典に"},
	}
	got := map[string]string{}
	for _, g := range cluster(cands, kw) {
		for _, c := range g {
			got[c.Key] = g[0].Key
		}
	}
	want := map[string]string{"marui": "marui", "cc": "marui", "demae": "demae", "dengeki": "demae", "pash": "demae", "niji": "niji"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s grouped under %s, want %s (all: %v)", k, got[k], v, got)
		}
	}
}

func TestClassify(t *testing.T) {
	for title, want := range map[string]string{
		"8大タイアップ第4弾「TSUTAYA」にてPOP UP SHOPの実施が決定！":       "popup",
		"第10週目来場者特典解禁！":                                 "novelty",
		"8大タイアップ第5弾「GiGO」とのタイアップが決定！":                   "collab",
		"8大タイアップ第1弾「ばくだん焼き本舗」とのタイアップが決定！":               "cafe",
		"システムサービスから「劇場アニメーション『魔法使いの夜』」のプライズが連続登場！":      "prize",
		"『劇場アニメーション「魔法使いの夜」Original Soundtrack』の発売が決定！": "music",
	} {
		if got := classify(title); got != want {
			t.Errorf("classify(%q) = %s, want %s", title, got, want)
		}
	}
}

// Two releases of one shop with goods of their own stay apart though they run
// on the same days; two reports of one event do not.
func TestClusterSameDays(t *testing.T) {
	page := func(items ...string) []Page {
		p := Page{Period: "2026年9月11日(金)～9月27日(日)"}
		for _, n := range items {
			p.Items = append(p.Items, RawItem{Name: n})
		}
		return []Page{p}
	}
	cands := []Candidate{
		{Key: "pr", Label: "PR TIMES", Rank: 2, Date: "2026-09-04", Title: "『作品』×「HUB」コラボイベントを開催！", Pages: page("コースター", "アクリルスタンド", "クリアポスター")},
		{Key: "cc", Label: "collabo-cafe.com", Rank: 3, Date: "2026-08-21", Title: "作品 × HUB バーレスクコラボ開催決定!", Pages: page("エコバッグ", "リボン巾着")},
		{Key: "ring", Label: "PR TIMES", Rank: 2, Date: "2026-09-04", Title: "『作品』ソウルジェム ミニフィギュア 受注開始", Pages: page("ミニフィギュア A", "ミニフィギュア B", "ミニフィギュア C")},
		{Key: "neck", Label: "PR TIMES", Rank: 2, Date: "2026-09-04", Title: "『作品』ソウルジェム ネックレス 受注開始", Pages: page("ネックレス A", "ネックレス B", "ネックレス C")},
	}
	got := map[string]string{}
	for _, g := range cluster(cands, []string{"作品"}) {
		for _, c := range g {
			got[c.Key] = g[0].Key
		}
	}
	for k, v := range map[string]string{"pr": "pr", "cc": "pr", "ring": "ring", "neck": "neck"} {
		if got[k] != v {
			t.Errorf("%s grouped under %s, want %s", k, got[k], v)
		}
	}
}
