package scrape

import "testing"

func TestBingURL(t *testing.T) {
	link := "http://www.bing.com/news/apiclick.aspx?ref=FexRss&aid=&tid=x&url=https%3a%2f%2fdengekionline.com%2farticle%2f202611%2f94045&c=1&mkt=ja-jp"
	if got := bingURL(link); got != "https://dengekionline.com/article/202611/94045" {
		t.Errorf("bingURL = %q", got)
	}
}

func TestSameHeadline(t *testing.T) {
	full := titleKey("劇場アニメーション『魔法使いの夜』×「出前館」コラボキャンペーン「魔法使いの夜食」を本日より開催")
	for _, h := range []string{
		"劇場アニメーション『魔法使いの夜』×「出前館」コラボ ...",
		"劇場アニメーション『魔法使いの夜』×「出前館」コラボキャンペーン「魔法使いの夜食」を本日より開催（PR TIMES）",
		"HOME PR TIMES 劇場アニメーション『魔法使いの夜』×「出前館」コラボ ...",
	} {
		if !sameHeadline(titleKey(h), full) {
			t.Errorf("%q not recognised as the same headline", h)
		}
	}
	if sameHeadline(titleKey("『魔法使いの夜』×出前館コラボ実施！ 注文回数に応じて限定 ..."), full) {
		t.Error("a different outlet's own headline was treated as a copy")
	}
}

func TestIsGoodsTitle(t *testing.T) {
	for title, want := range map[string]bool{
		"『魔法使いの夜』ストローチャーム＆ドリンクカップホルダーが ...":                                            true,  // product name, truncated
		"スマホ版『魔法使いの夜』が本日（11/20）発売。":                                                    false, // an app
		"『魔法使いの夜』×『まどマギ』コラボビジュアル公開":                                                    false,
		"「2026阿波おどり」とのコラボを記念しコラボイラストのグッズ販売が決定":                                         true,
		"第2期最終話にて、milet「Trace」が特別EDテーマとしてサプライズオンエア":                                    false, // サプライズ is not プライズ
		"システムサービスから劇場アニメーションのプライズが連続登場":                                                true,
		"『中古即納』{FIG} マシュ・キリエライト Fate/Grand Order フィギュアの最安値・価格比較":                       false,
		"Fate/Grand Order ぬーどるストッパーフィギュア アサシン/光のコヤンスカヤ 最終再臨 箱無し":                       false,
		"ウルトラジャンプ2027年1月特大号発売!!『The JOJOLands』最新話掲載!":                                  false, // a magazine
		"『無職転生』蛇足編最終４巻が本日発売！":                                                          false,
		"「シュタゲ」などNintendo Switchの人気タイトルが最大93%オフ":                                       false, // a sale
		"「超！めちゃトクSALE」クーポンキャンペーン第2弾は『呪術廻戦』など":                                          false,
		"「魔法使いの夜」コミックス 第1巻 2月17日発売!":                                                   true,
		"ウルトラジャンプ1月特大号 応募者全員サービス！『特製Tシャツ』":                                             true,
		"劇場用ポスタービジュアルを公開！":                                                             false,
		"Blu-ray&DVD ブックレット誤表記のお詫び":                                                    false,
		"『オーバーロード』原作のスマホゲーム「MASS FOR THE DEAD」でイベント『赤華シャルのシットマス』を開催！【赤華ドレスの執行者】シャルティア": false,
		"新作スマートフォンゲーム「BLEACH Mirrors High」事前登録開始！ 事前登録者数50万達成で一護とルキアがもらえるキャンペーンも実施！":   false,
		"「TOKYO AVATAR GATE」 が TVアニメ『Re:ゼロから始める異世界生活』とコラボレーション。VRChat向け公式デジタルファッション":   false,
		"VRChat公式ストアにて映画『超かぐや姫！』コラボアイテム第2弾が期間限定で登場！12月12日（土）0時より販売開始！":                 true,
		"アプリゲーム『オラオラオーバードライブ』オリジナルグッズ第5弾が登場":                                           true,
	} {
		if got := isGoodsTitle(title); got != want {
			t.Errorf("isGoodsTitle(%q) = %v, want %v", title, got, want)
		}
	}
}

func TestSiteTitle(t *testing.T) {
	if got := siteTitle("『魔法使いの夜』×出前館コラボ実施！ 注文回数に応じて限定グッズが当たる | 電撃オンライン"); got != "『魔法使いの夜』×出前館コラボ実施！ 注文回数に応じて限定グッズが当たる" {
		t.Errorf("siteTitle = %q", got)
	}
}
