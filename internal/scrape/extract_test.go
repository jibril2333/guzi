package scrape

import (
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

var testPre = workPrefix([]string{"魔法使いの夜"})

func page(t *testing.T, src string) Page {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://example.com/topics/1/")
	return ExtractPage(doc, u, testPre)
}

func names(items []RawItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return out
}

// Picture above the name, price below: each picture belongs to the item
// after it.
func TestImageAboveName(t *testing.T) {
	p := page(t, `<html><body><nav><a href="/">TOP</a></nav><article>
<p>劇場アニメーション『魔法使いの夜』のグッズが登場！</p>
<div><img src="/a.jpg"><p>劇場アニメーション『魔法使いの夜』 アクリルスタンド</p><p>価格：各1,760円（税込）</p></div>
<div><img src="/b.jpg"><p>劇場アニメーション『魔法使いの夜』 トレーディング缶バッジ</p><p>価格：550円（税込）</p></div>
<div><img src="/c.jpg"><p>ぷちっしゅ！ 劇場アニメーション『魔法使いの夜』</p><p>(株)ブシロードクリエイティブ</p></div>
</article></body></html>`)
	want := []string{"アクリルスタンド", "トレーディング缶バッジ", "ぷちっしゅ！"}
	if got := names(p.Items); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("names = %q, want %q", got, want)
	}
	if p.Items[0].Price != "各1,760円（税込）" {
		t.Errorf("price = %q", p.Items[0].Price)
	}
	for i, img := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		if len(p.Items[i].Images) != 1 || !strings.HasSuffix(p.Items[i].Images[0], img) {
			t.Errorf("item %d images = %v, want %s", i, p.Items[i].Images, img)
		}
	}
}

// Marked name, details, then pictures: pictures belong to the item before.
func TestImageBelowName(t *testing.T) {
	p := page(t, `<html><body><main>
<h2>グッズ詳細</h2>
<p>■ちょいデカアクリルキーホルダー 全3種</p><p>【価格】990円（税込）</p><p>【サイズ】約W60×H92mm</p>
<img src="/k1.jpg"><img src="/k2.jpg">
<p>■アクリルスタンド 全3種</p><p>【価格】1,650円（税込）</p><p>【素材】アクリル</p>
<img src="/s1.jpg">
<p>©奈須きのこ・TYPE-MOON</p><img src="/copyright.jpg">
</main></body></html>`)
	if len(p.Items) != 2 {
		t.Fatalf("items = %q", names(p.Items))
	}
	k := p.Items[0]
	if k.Variants != "全3種" || k.Price != "990円（税込）" || k.Spec != "サイズ：約W60×H92mm" || len(k.Images) != 2 {
		t.Errorf("first item = %+v", k)
	}
	if s := p.Items[1]; len(s.Images) != 1 || !strings.HasSuffix(s.Images[0], "s1.jpg") {
		t.Errorf("second item images = %v (the copyright banner must not attach)", s.Images)
	}
}

// The article shows its pictures below the names, the shop cards after it
// above them: neither takes a picture of the other.
func TestCardsKeepTheirPicture(t *testing.T) {
	p := page(t, `<html><body><article>
<h3>缶バッジコレクション</h3><p>価格：6,600円（税込）</p><img src="/a.jpg">
<h3>クリアファイル</h3><p>価格：550円（税込）</p><img src="/b.jpg">
<h3>ミニメモ</h3><p>価格：440円（税込）</p><img src="/c.jpg">
<ul>
<li><div><img src="/kid.jpg"></div><p>アクリルスタンド/怪盗キッド</p><a href="/1">詳細を見る</a></li>
<li><div><img src="/amuro.jpg"></div><p>アクリルスタンド/安室透</p><a href="/2">詳細を見る</a></li>
<li><div><img src="/heiji.jpg"></div><p>アクリルスタンド/服部平次</p><a href="/3">詳細を見る</a></li>
</ul>
</article></body></html>`)
	want := []string{"a.jpg", "b.jpg", "c.jpg", "kid.jpg", "amuro.jpg", "heiji.jpg"}
	if len(p.Items) != len(want) {
		t.Fatalf("items = %q", names(p.Items))
	}
	for i, img := range want {
		if len(p.Items[i].Images) != 1 || !strings.HasSuffix(p.Items[i].Images[0], "/"+img) {
			t.Errorf("%s images = %v, want %s", p.Items[i].Name, p.Items[i].Images, img)
		}
	}
}

// An entry with the name first is only the start of its section: the pictures
// after the list belong to it too.
func TestListedNameBeforePictures(t *testing.T) {
	p := page(t, `<html><body><main>
<ul><li>■アクリルカード 全3種<br>【価格】660円（税込）<br><img src="/k1.jpg"></li></ul><img src="/k2.jpg"><img src="/k3.jpg">
<ul><li>■アクリルスタンド 全3種<br>【価格】1,650円（税込）<br><img src="/s1.jpg"></li></ul><img src="/s2.jpg">
</main></body></html>`)
	if len(p.Items) != 2 || len(p.Items[0].Images) != 3 || len(p.Items[1].Images) != 2 {
		t.Fatalf("items = %+v", p.Items)
	}
}

// A press release names each product in a heading and again in a spec
// table; that is one item.
func TestRepeatedNameIsOneItem(t *testing.T) {
	p := page(t, `<html><body><div class="release">
<p>◆劇場アニメーション『魔法使いの夜』 ふぁぶぬい</p><p>【アミューズメント専用景品】</p><img src="/f.jpg">
<p>約13cmのボールチェーン付きぬいぐるみ。</p>
<p>【商品名】劇場アニメーション『魔法使いの夜』 ふぁぶぬい</p><p>【種類】全5種</p><p>【登場時期】2026年11月3週より順次登場予定</p>
</div></body></html>`)
	if len(p.Items) != 1 {
		t.Fatalf("items = %q", names(p.Items))
	}
	it := p.Items[0]
	if it.Name != "ふぁぶぬい" || it.Variants != "全5種" || it.Spec != "登場時期：2026年11月3週より順次登場予定" {
		t.Errorf("item = %+v", it)
	}
}

func TestSentencesAreNotItems(t *testing.T) {
	p := page(t, `<html><body><article>
<p>■特典｜オリジナルコースター（全3種）</p>
<p>『魔法使いの夜焼き』1点、もしくはドリンク1杯につき【オリジナルコースター（全3種）】をランダムで1点プレゼント！</p>
<p>・クレジットカード ・キャリア決済</p>
<p>場所：「コミックマーケット108」イベント内ブース</p>
<p>対象のクレーンゲームへ500円一括投入ごとに、クリアしおりをプレゼント</p>
</article></body></html>`)
	if got := names(p.Items); len(got) != 1 || got[0] != "特典｜オリジナルコースター（全3種）" {
		t.Fatalf("names = %q", got)
	}
	if p.Items[0].Price != "" {
		t.Errorf("price = %q, want none: 500円一括投入 is not a price", p.Items[0].Price)
	}
}

func TestMeta(t *testing.T) {
	toks := []Token{
		{Text: "✧開催期間：2026年12月5日（土）～2027年1月11日（月・祝）"},
		{Text: "期間は地域によって異なります。"},
		{Text: "取扱店舗"},
		{Text: "※各店舗在庫には限りがございます。"},
		{Text: "グッズ詳細"},
		{Text: "■ちょいデカアクリルキーホルダー 全3種"},
		{Text: "開催場所"},
		{Text: "GiGO池袋総本店 / GiGO仙台"},
	}
	period, venue := Meta(toks)
	if period != "2026年12月5日（土）～2027年1月11日（月・祝）" {
		t.Errorf("period = %q", period)
	}
	if venue != "GiGO池袋総本店 / GiGO仙台" {
		t.Errorf("venue = %q", venue)
	}
}

func TestMetaTour(t *testing.T) {
	period, venue := Meta([]Token{
		{Text: "開催期間"},
		{Text: "【東京/新宿】2026年12月4日～12月20日"},
		{Text: "【大阪/なんば】2027年1月22日～1月31日"},
		{Text: "会場"},
		{Text: "【東京/新宿】新宿マルイ アネックス"},
		{Text: "【大阪/なんば】なんばマルイ"},
		{Text: "公式サイト"},
	})
	if period != "【東京/新宿】2026年12月4日～12月20日 / 【大阪/なんば】2027年1月22日～1月31日" {
		t.Errorf("period = %q", period)
	}
	if venue != "【東京/新宿】新宿マルイ アネックス / 【大阪/なんば】なんばマルイ" {
		t.Errorf("venue = %q", venue)
	}
}

func TestYenSignPrice(t *testing.T) {
	p := page(t, `<html><body><main>
<img src="/goods/p1.jpg"><p>パンフレット（豪華版）</p><p>¥2,800(税込)</p>
<img src="/goods/c1.jpg"><img src="/goods/c2.jpg"><p>クリアファイル（全4種）</p><p>¥500(税込)</p><p>[仕様]</p><p>サイズ：A4</p>
<img src="/goods/s1.jpg"><p>アクリルスタンド（全4種）</p><p>¥1,400(税込)</p>
</main></body></html>`)
	if len(p.Items) != 3 || p.Items[0].Price != "¥2,800(税込)" || len(p.Items[1].Images) != 2 || p.Items[1].Variants != "全4種" {
		t.Fatalf("items = %+v", p.Items)
	}
}

func TestLazyImages(t *testing.T) {
	p := page(t, `<html><body><article>
<p>■アクリルカード 全3種</p><p>【価格】660円（税込）</p>
<img src="data:image/svg+xml;utf8,<svg></svg>" data-sd-img-src="https://cdn.example.com/card.jpg">
<img src="/icon_x.png">
</article></body></html>`)
	if len(p.Items) != 1 || len(p.Items[0].Images) != 1 || p.Items[0].Images[0] != "https://cdn.example.com/card.jpg" {
		t.Fatalf("items = %+v", p.Items)
	}
}

func TestDecodeLateMetaCharset(t *testing.T) {
	// A <meta charset> beyond the first 1024 bytes must still be honoured.
	body := []byte("<html><head>" + strings.Repeat("<link rel=preload href=x>", 80) +
		`<meta charset="UTF-8"></head><body>アクリルスタンド</body></html>`)
	doc, err := html.Parse(decode(body, "text/html"))
	if err != nil {
		t.Fatal(err)
	}
	if got := textOf(body0(doc)); got != "アクリルスタンド" {
		t.Errorf("text = %q", got)
	}
}

func body0(doc *html.Node) *html.Node { return body(doc) }

func TestHeaderName(t *testing.T) {
	for line, want := range map[string]string{
		"描き下ろしデスクマット めぐみん の詳細":                       "描き下ろしデスクマット めぐみん",
		"アクリルスタンド(全4種)":                              "アクリルスタンド(全4種)",
		"エポスカードの概要":                                  "",
		"コレクションフィギュアRICHが登場":                         "",
		"特典イラストカードは選べる?":                             "",
		"A賞 かぐや フィギュア(約18cm)が先行公開":                   "A賞 かぐや フィギュア(約18cm)",
		"【E賞】岸波白野 ぬいジェニック（サイズ：約12cm）":                "【E賞】岸波白野 ぬいジェニック（サイズ：約12cm）",
		"フレームサイズ：約100×120mm以内":                       "",
		"※ポストカードはレシートの合算不可":                          "",
		"「鬼滅の刃」童磨のプライズフィギュア第2弾 2026.12.22 Tue 19:25": "",
		"取り扱い店舗のカードはInstagramで確認可能":                  "",
		"季節呼び起こす一幕を飾るキャンバスプレート他 9月発売":                "",
		"【アニスト】「 モフフサぬいぐるみ 全5種」商品一覧ページ":              "",
	} {
		if got, _, _ := headerName(line); got != want {
			t.Errorf("headerName(%q) = %q, want %q", line, got, want)
		}
	}
}

// A drinks menu holds the only prices of a pop-up report; its freebie is
// named in a heading outside the table, and the site's list of latest
// articles is not part of either.
func TestMenuTable(t *testing.T) {
	p := page(t, `<html><body><main><article><p>ヤマハの店舗で『魔法使いの夜』のPOPUPを開催。会場ではコラボメニューのドリンクも楽しめます。体験エリア内での飲食はできません。</p>
<table><tbody><tr><td>青いカクテル</td><td>900円（税込）</td></tr><tr><td>赤いカクテル</td><td>950円（税込）</td></tr><tr><td>月のソーダ</td><td>700円（税込）</td></tr></tbody></table>
<img src="/sticker.jpg"><h3>ドリンク購入特典のオリジナルステッカー</h3><p>ドリンクを1点注文するごとに、1種がランダムでもらえます。</p></article></main>
<section class="extend-area"><ul class="topics-5line"><li><a href="/2"><p>『アルプスの少女ハイジ』ぬいぐるみショルダーバッグ</p><p>4,389円</p></a></li></ul></section></body></html>`)
	if got := strings.Join(names(p.Items), "|"); got != "ドリンク購入特典のオリジナルステッカー" {
		t.Errorf("names = %q", got)
	}
}

// A heading with name and price, its picture, then a link repeating the name:
// each price and picture belongs to the heading above it.
func TestPricedHeadings(t *testing.T) {
	p := page(t, `<h2>「スターライト・パーティー」先行販売グッズラインナップ</h2><p>会場限定グッズの再販です。</p>
<h3>ミニブロマイドコレクション 描き下ろし【BOX】6,050円 (税込)</h3><p><img src="/a.jpg"></p><p>ミニブロマイドコレクション【BOX】の詳細</p>
<h3>アクリルスタンド 全11種 各1,870円 (税込)</h3><p><img src="/b.jpg"></p><p>アクリルスタンドの詳細</p>
<h3>マフラータオル 2,640円 (税込)</h3><p><img src="/c.jpg"></p>
<h3>2,000円以上のお買い上げでポストカードをプレゼント</h3>`)
	want := []struct{ name, price, variants, img string }{
		{"ミニブロマイドコレクション【BOX】", "6,050円 (税込)", "", "/a.jpg"},
		{"アクリルスタンド", "各1,870円 (税込)", "全11種", "/b.jpg"},
		{"マフラータオル", "2,640円 (税込)", "", "/c.jpg"},
	}
	if len(p.Items) != len(want) {
		t.Fatalf("items = %+v", p.Items)
	}
	for i, w := range want {
		it := p.Items[i]
		if it.Name != w.name || it.Price != w.price || it.Variants != w.variants || len(it.Images) != 1 || !strings.HasSuffix(it.Images[0], w.img) {
			t.Errorf("item %d = %+v, want %+v", i, it, w)
		}
	}
}

func TestOwnPrice(t *testing.T) {
	for _, c := range []struct{ line, name, want string }{
		{"アクリルキーホルダー Black outfit ver.：各935円（税込）", "『Fate/strange Fake』アクリルキーホルダー Black outfit ver.", "各935円（税込）"},
		{"Tシャツ(1種)/3,850円", "メタリックポスター 別カット", ""},
		{"1パック550円", "トレーディング缶バッジ", "1パック550円"},
		{"価格：各800円(税抜)", "缶バッジ", "各800円(税抜)"},
		{"︓各2,000円(税抜)", "小物ケース(7種)", "各2,000円(税抜)"},
		{"crayon painting ver.価格：各2,420円（税込）", "デカアクリルスタンド", "各2,420円（税込）"},
	} {
		if got := ownPrice(c.line, c.name); got != c.want {
			t.Errorf("ownPrice(%q, %q) = %q, want %q", c.line, c.name, got, c.want)
		}
	}
}

func TestMarkedPricedLines(t *testing.T) {
	p := page(t, `<p>■D・D｜ショルダーバッグ：5,900円（税込）</p><p><img src="/a.jpg"></p>
<p>■護衛チーム モチーフ｜ロングウォレット：6,500円（税込）</p><p><img src="/b.jpg"></p>
<p>■磁力｜Tシャツ：3,900円（税込）</p><p><img src="/c.jpg"></p>
<p>・アクリルスタンド（全6種）／価格：各1,980円（税込）</p>
<p>・フォト風カード(全8種)価格：660円(税込)BOX価格：5,280円(税込)</p>
<p>・カード発行手数料：550円（税込）</p>
<p>●絵が切り替わるバッジ4種セット（戦闘潮流）各¥3,520（税込）</p>`)
	if len(p.Items) != 5 || p.Items[4].Name != "絵が切り替わるバッジ4種セット（戦闘潮流）" || p.Items[4].Price != "各¥3,520（税込）" || p.Items[0].Name != "D・D｜ショルダーバッグ" || p.Items[0].Price != "5,900円（税込）" ||
		p.Items[1].Name != "磁力｜Tシャツ" || p.Items[1].Price != "3,900円（税込）" ||
		p.Items[2].Name != "アクリルスタンド（全6種）" || p.Items[2].Price != "各1,980円（税込）" ||
		p.Items[3].Name != "フォト風カード(全8種)" || p.Items[3].Price != "660円(税込)BOX価格：5,280円(税込)" {
		t.Errorf("items = %+v", p.Items)
	}
}

// A bundle is named after a character, not after goods; what it holds follows
// its price.
func TestBundles(t *testing.T) {
	p := page(t, `<html><body><article>
<p>コナン&amp;灰原セット(メンズ)</p><p>3,300円(税込)</p><p>トレーナー/トートバッグ/アクリルキーホルダー</p>
<p>新一セット(メンズ)</p><p>3,300円(税込)</p><p>トレーナー/トートバッグ/コインケース</p>
<p>アクリルスタンド 全8種</p><p>880円(税込)</p><p>コンプリートセット</p><p>7,040円(税込)</p>
</article></body></html>`)
	want := []string{"コナン&灰原セット(メンズ)", "新一セット(メンズ)", "アクリルスタンド 全8種"}
	if got := names(p.Items); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("names = %q, want %q", got, want)
	}
	if it := p.Items[0]; it.Price != "3,300円(税込)" || it.Spec != "セット内容：トレーナー/トートバッグ/アクリルキーホルダー" {
		t.Errorf("bundle = %+v", it)
	}
	if p.Items[2].Price != "880円(税込)" {
		t.Errorf("price = %q", p.Items[2].Price)
	}
}

func TestCountHeadings(t *testing.T) {
	p := page(t, `<html><body><article>
<h3>全2種のサウンドキーホルダー!</h3><img src="/a.jpg"><p>価格：790円(税込)</p>
<h3>博士の発明品をモチーフにしたラバーチャームが全10種!</h3><img src="/b.jpg"><p>価格：790円(税込)</p>
<h3>◾️オーバル缶バッジ</h3><img src="/c.jpg"><p>価格：550円(税込)</p>
<h3>① アクリルスタンド</h3><img src="/d.jpg"><p>価格：550円(税込)</p>
</article></body></html>`)
	want := []string{"サウンドキーホルダー", "博士の発明品をモチーフにしたラバーチャーム", "オーバル缶バッジ", "アクリルスタンド"}
	if got := names(p.Items); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("names = %q, want %q", got, want)
	}
	if p.Items[0].Variants != "全2種" || p.Items[1].Variants != "全10種" {
		t.Errorf("variants = %q, %q", p.Items[0].Variants, p.Items[1].Variants)
	}
}

// "商品名／" labels, with the types of a product listing its characters.
func TestSlashLabels(t *testing.T) {
	p := page(t, `<html><body><article>
<p>■商品名／『魔法使いの夜』なめらかマイクロファイバー毛布</p><p>価格／4,290円（税込）</p><p>タイプ／3タイプ（江戸川コナン、灰原哀、怪盗キッド）</p>
<p>■商品名／『魔法使いの夜』アクリルカップ麺ストッパー</p><p>価 格 ：1,290円（税込）</p><p>サイズ／約6.7×8.5cm</p><p>■素 材：アクリル</p>
</article></body></html>`)
	want := []string{"なめらかマイクロファイバー毛布", "アクリルカップ麺ストッパー"}
	if got := names(p.Items); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("names = %q, want %q", got, want)
	}
	if it := p.Items[0]; it.Price != "4,290円（税込）" || it.Spec != "タイプ：3タイプ（江戸川コナン、灰原哀、怪盗キッド）" {
		t.Errorf("item = %+v", it)
	}
	if it := p.Items[1]; it.Price != "1,290円（税込）" || !strings.HasPrefix(it.Spec, "サイズ：約6.7×8.5cm") {
		t.Errorf("item = %+v", it)
	}
}
