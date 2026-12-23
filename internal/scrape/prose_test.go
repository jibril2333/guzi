package scrape

import (
	"strings"
	"testing"
)

func TestProseItems(t *testing.T) {
	for text, want := range map[string]string{
		"各賞の商品として、アクリルボード、マフラータオル、アクリルスタンド、アクリルキーホルダー、缶バッジなど、喜んでいただけるラインナップです。": "アクリルボード,マフラータオル,アクリルスタンド,アクリルキーホルダー,缶バッジ",
		"新発売となるグッズは、でかアクリルスタンド（各1980円）、アクリルキーホルダー（各990円）、Tシャツ（5830円）。":          "でかアクリルスタンド 各1980円,アクリルキーホルダー 各990円,Tシャツ 5830円",
		"まずは、「IGGY TOTE」23,100円。続いて、「IGGY WALLET」22,000円。":                      "IGGY TOTE 23,100円,IGGY WALLET 22,000円",
		"「えらべるPay®」1,000円分 ・・・ 20名様":                                            "",
		"缶バッジ、アクリルスタンドが当たる。":                                                    "",
		"カードを使うたびに、その「好き」という気持ちが図書館を支え、大切な場所を守る力になります。":                         "",
	} {
		var got []string
		for _, it := range proseItems([]Token{{Text: text}}) {
			got = append(got, strings.TrimSpace(it.Name+" "+it.Price))
		}
		if s := strings.Join(got, ","); s != want {
			t.Errorf("%s\n got %q\nwant %q", text, s, want)
		}
	}
}

func TestOnlyPrice(t *testing.T) {
	for want, lines := range map[string][]string{
		"2万2000円":     {"価格：2万2000円"},
		"22,000円(税込)": {"【販売価格】22,000円(税込)"},
		"":            {"価格：1,100円", "価格：2,200円"},
	} {
		var toks []Token
		for _, l := range lines {
			toks = append(toks, Token{Text: l})
		}
		if got := onlyPrice(toks); got != want {
			t.Errorf("%v = %q, want %q", lines, got, want)
		}
	}
}

func TestHeadlineProduct(t *testing.T) {
	madoka := []string{"魔法少女まどか☆マギカ", "まどか☆マギカ", "まどマギ"}
	for _, c := range []struct {
		title, want string
		keywords    []string
	}{
		{"劇場版 魔法少女まどか☆マギカ〈ワルプルギスの廻天〉 つながるアクリルスタンドvol.1が登場！", "つながるアクリルスタンドvol.1", madoka},
		{"『劇場版 まどか☆マギカ〈ワルプルギスの廻天〉』からさやか達のソウルジェムリングが登場！", "さやか達のソウルジェムリング", madoka},
		{"「ジョジョの奇妙な冒険 黄金の風 コレクションフィギュアRICH」発売決定！", "黄金の風 コレクションフィギュアRICH", []string{"ジョジョの奇妙な冒険"}},
		{"超かぐや姫! ぬいぐるみチャーム付き公式ファンブック 2月8日発売!", "ぬいぐるみチャーム付き公式ファンブック", []string{"超かぐや姫"}},
		{"使うたびに「涼宮ハルヒ」の聖地を守る「涼宮ハルヒ エポスカード」がデビュー！", "エポスカード", []string{"涼宮ハルヒ"}},
		{"アニメ『ジョジョの奇妙な冒険 スターダストクルセイダース』のグッズが全国の100円ショップで販売！", "", []string{"ジョジョの奇妙な冒険"}},
		{"全国劇場にてムビチケ前売券の発売が開始！劇場公開に向けて最新情報も公開！", "ムビチケ前売券", madoka},
		{"Original Soundtrackダウンロード購入キャンペーン開催決定", "", nil},
		{"第10週目来場者特典解禁！", "", nil},
	} {
		if got := headlineProduct(c.title, c.keywords); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.title, got, c.want)
		}
	}
}

func TestLists(t *testing.T) {
	items := []RawItem{{Name: "カレンダーボード（B6判）"}, {Name: "アクリルスタンド 全8種"}}
	for name, want := range map[string]bool{"40周年記念 特製Tシャツ": false, "ソウルジェムのアクリルスタンド": true} {
		if got := lists(items, name); got != want {
			t.Errorf("lists(%q) = %v, want %v", name, got, want)
		}
	}
}
