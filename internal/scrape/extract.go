package scrape

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/width"
)

// RawItem is an item as read off a page, images still remote.
type RawItem struct {
	Name     string
	Price    string
	Variants string
	Spec     string
	Images   []string
	Src      string
}

// Page is what the generic extractor reads from an announcement page.
type Page struct {
	URL     string
	Title   string
	Cover   string
	Items   []RawItem
	Images  []string
	Period  string
	Venue   string
	Summary string
	Links   []string // outbound links in the content area
}

var (
	priceRe    = regexp.MustCompile(`[0-9０-９][0-9０-９,，]*\s*円|[¥￥]\s*[0-9０-９][0-9０-９,，]*`)
	variantsRe = regexp.MustCompile(`全\s*[0-9０-９]+\s*種(類)?`)
	markerRe   = regexp.MustCompile(`^[■◆●◇□▼▽★☆◎◉▶▷►・✧]+\s*`)
	nameTagRe  = regexp.MustCompile(`^[【\[［]?\s*(商品名|品名|アイテム名|グッズ名)\s*[】\]］]?\s*[：:]?\s*`)
	fieldRe    = regexp.MustCompile(`^[【\[［<＜(（■・]?\s*(価格|販売価格|頒布価格|参考価格|税込|サイズ|素材|材質|仕様|種類|種別|登場時期|発売日|発売時期|発売予定|販売時期|販売元|発売元|製造元|JAN|商品番号|内容|セット内容|個数|数量|備考|予約|受注|お届け|発送|規格|形状|付属|配布期間|配布)`)
	specRe     = regexp.MustCompile(`^[【\[［<＜(（■・]?\s*(サイズ|素材|材質|仕様|種類|登場時期|発売日|発売時期|発売予定|販売時期|内容|セット内容|規格|配布期間)\s*[】\]］>＞)）]?\s*[：:]?\s*(.*)$`)
	sentenceRe = regexp.MustCompile(`(。|ます|です|ください|ません|ました|でしょう|します|など|決定|開催|解禁|発表|について|こちら|につき|ごとに|毎に|プレゼント|いただ|ござい|ご購入|お買い上げ|ご利用|の場合|、.{12,}|より(開催|発売|配布|登場|順次|開始|提供)|(発売|開催|配布|登場)[!！]|\d{1,2}月\d{1,2}日)`)
	stopRe     = regexp.MustCompile(`^(©|\(C\)|（C）)|著作権|お問い合わせ|問い合わせ|注意事項|購入制限|ご注意|関連記事|一覧に戻る`)
	// Lines about paying, shipping or applying, which mention カード etc.
	notItemRe = regexp.MustCompile(`クレジット|決済|支払|払い|ログイン|会員|送料|配送|応募|抽選|当選|整理券`)
	// "場所：…", "日時：…" — a labelled fact, not a product name.
	labelColonRe = regexp.MustCompile(`^[\p{Han}\p{Katakana}ー]{1,6}\s*[：:]`)
	// Questions of an FAQ block, section headings, links to other articles or
	// list pages.
	otherPageRe = regexp.MustCompile(`[?？]$|\d{1,2}月(発売|開催)$|(の概要|の内容|のラインナップ|商品概要|が登場)$|商品一覧`)
	// "〇〇の詳細" heads the section about 〇〇.
	detailRe = regexp.MustCompile(`\s*の詳細$`)
)

// Words that name a kind of goods. A short line carrying one of them, near a
// price or an image, is read as an item name.
var goodsVocab = []string{
	"アクリル", "アクスタ", "アクキー", "缶バッジ", "バッジ", "クリアファイル", "ファイル", "タペストリー", "ポスター",
	"ブロマイド", "カード", "ぬいぐるみ", "ぬい", "マスコット", "ストラップ", "キーホルダー", "チャーム",
	"Tシャツ", "パーカー", "トート", "バッグ", "ポーチ", "マグ", "カップ", "タンブラー", "グラス", "ボトル",
	"色紙", "パンフレット", "ステッカー", "シール", "しおり", "ブックマーカー", "コースター", "マット",
	"ブランケット", "タオル", "クッション", "フィギュア", "スタンド", "ホルダー", "フレーム", "チェキ",
	"ポストカード", "ボード", "ペンライト", "うちわ", "ジオラマ", "プレート", "ミラー", "ノート", "ペン",
	"ハンカチ", "ラバー", "パスケース", "ケース", "パズル", "カレンダー", "複製原画", "キャンバス",
	"マウスパッド", "スリーブ", "ストッパー", "オブジェ", "ランプ", "ライト", "キャップ", "ソックス",
	"ピンズ", "バンダナ", "巾着", "サコッシュ", "ぷちっしゅ", "ふぁぶぬい", "ネックレス", "リング",
	"フレグランス", "香水", "ブレスレット", "時計", "ハンドタオル", "フェイスタオル", "メモ", "ペーパー",
	"CD", "Blu-ray", "DVD", "サウンドトラック", "Soundtrack", "画集", "設定資料", "ビジュアルブック",
	"スマホ", "ショッパー", "クリップ", "ネームプレート", "キーケース", "前売券",
}

func hasVocab(s string) bool {
	for _, v := range goodsVocab {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}

// norm folds width and drops spacing and punctuation so two spellings of one
// name compare equal.
func norm(s string) string {
	s = width.Fold.String(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == ' ' || r == '　' || r == '・' || r == '/' || r == '／' || r == '|' || r == '｜':
		case strings.ContainsRune("『』「」【】()（）[]［］<>＜＞", r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.ToLower(b.String())
}

// workPrefix builds a matcher for the work title that sources prefix item
// names with, e.g. 劇場アニメーション『魔法使いの夜』.
func workPrefix(keywords []string) *regexp.Regexp {
	if len(keywords) == 0 {
		return nil
	}
	alts := make([]string, len(keywords))
	for i, k := range keywords {
		alts[i] = regexp.QuoteMeta(k)
	}
	kw := `(` + strings.Join(alts, "|") + `)`
	// Bracketed anywhere ("ぷちっしゅ！ 劇場アニメーション『魔法使いの夜』",
	// "B2タペストリー / 劇場アニメーション『魔法使いの夜』"), bare only at the
	// start.
	return regexp.MustCompile(`(\s*[/／|｜]\s*)?(劇場アニメーション|劇場版|劇場アニメ|TVアニメ|アニメ|映画|ゲーム)?\s*[『「]` + kw + `[』」]\s*[×xX✕]?\s*` +
		`|^(劇場アニメーション|劇場版|劇場アニメ|TVアニメ|アニメ|映画|ゲーム)?\s*` + kw + `\s*[×xX✕]?\s+`)
}

func stripWork(name string, pre *regexp.Regexp) string {
	if pre == nil {
		return name
	}
	s := clean(pre.ReplaceAllString(name, " "))
	if utf8.RuneCountInString(s) < 2 {
		return name
	}
	return s
}

// headerName returns the item name if line looks like one, and whether the
// line carries an explicit marker (■, ◆, 【商品名】) that needs no further
// evidence.
func headerName(line string) (name string, strong, ok bool) {
	if loc := nameTagRe.FindStringIndex(line); loc != nil {
		return strings.TrimSpace(line[loc[1]:]), true, true
	}
	s := line
	marked := false
	if loc := markerRe.FindStringIndex(s); loc != nil {
		s = strings.TrimSpace(s[loc[1]:])
		marked = true
	}
	s = detailRe.ReplaceAllString(s, "")
	n := utf8.RuneCountInString(s)
	if n < 2 || n > 90 {
		return "", false, false
	}
	if fieldRe.MatchString(s) || sentenceRe.MatchString(s) || stopRe.MatchString(s) ||
		notItemRe.MatchString(s) || labelColonRe.MatchString(s) || otherPageRe.MatchString(s) {
		return "", false, false
	}
	if priceRe.MatchString(s) && !marked {
		return "", false, false
	}
	if !hasVocab(s) {
		return "", false, false
	}
	return s, marked, true
}

func isField(line string) bool {
	return priceRe.MatchString(line) || fieldRe.MatchString(line) || variantsRe.MatchString(line)
}

// priceLine reports whether a line states the item's price, as opposed to a
// sentence that mentions an amount ("500円一括投入ごとに…").
func priceLine(s string) bool {
	if !priceRe.MatchString(s) || priceNoiseRe.MatchString(s) {
		return false
	}
	return priceLabelRe.MatchString(s) || strings.Contains(s, "税込") || strings.Contains(s, "税抜") ||
		strings.Contains(s, "税別") || utf8.RuneCountInString(s) <= 30
}

var priceNoiseRe = regexp.MustCompile(`送料|合計|以上お買い上げ|ポイント|一括投入|ごとに|毎に|につき`)

var priceLabelRe = regexp.MustCompile(`^[【\[［<＜(（■・]?\s*(価格|販売価格|頒布価格|参考価格|金額)\s*[】\]］>＞)）]?\s*[：:]?\s*`)

func cleanPrice(line string) string {
	s := strings.TrimSpace(priceLabelRe.ReplaceAllString(line, ""))
	if utf8.RuneCountInString(s) <= 40 {
		return s
	}
	// A long line: keep just the amount and a tax note if one follows.
	loc := priceRe.FindStringIndex(s)
	out := s[loc[0]:loc[1]]
	rest := s[loc[1]:]
	if strings.HasPrefix(rest, "（税込）") || strings.HasPrefix(rest, "(税込)") {
		out += "（税込）"
	}
	if i := strings.LastIndex(s[:loc[0]], "各"); i >= 0 && loc[0]-i <= 3 {
		out = "各" + out
	}
	return out
}

// ExtractItems reads items from reading-order tokens.
func ExtractItems(toks []Token, pre *regexp.Regexp) []RawItem {
	type head struct {
		idx  int
		name string
	}
	var heads []head
	for i, t := range toks {
		if t.Text == "" {
			continue
		}
		name, strong, ok := headerName(t.Text)
		if !ok {
			continue
		}
		if name == "" { // 【商品名】 on its own line: the name is the next line.
			if i+1 >= len(toks) || toks[i+1].Text == "" {
				continue
			}
			next := toks[i+1].Text
			if isField(next) || sentenceRe.MatchString(next) || utf8.RuneCountInString(next) > 90 {
				continue // a table header row: 商品名 | 価格 | …
			}
			name = next
		}
		if !strong {
			confirmed := i > 0 && toks[i-1].Img != ""
			for j, seen := i+1, 0; j < len(toks) && seen < 4 && !confirmed; j++ {
				if toks[j].Text == "" {
					continue
				}
				if _, _, ok := headerName(toks[j].Text); ok {
					break
				}
				if isField(toks[j].Text) {
					confirmed = true
				}
				seen++
			}
			if !confirmed {
				continue
			}
		}
		// The same product named twice in a row (a heading, then a spec
		// table's 商品名 row) is one item.
		if len(heads) > 0 && norm(stripWork(heads[len(heads)-1].name, pre)) == norm(stripWork(name, pre)) {
			continue
		}
		heads = append(heads, head{i, name})
	}
	if len(heads) == 0 {
		return nil
	}

	// Pages put a product's picture either just above its name or below
	// its details. Most items preceded by a picture means the former.
	before := 0
	for _, h := range heads {
		if h.idx > 0 && toks[h.idx-1].Img != "" {
			before++
		}
	}
	imageAbove := toks[max(heads[0].idx-1, 0)].Img != "" && before*10 >= len(heads)*6

	var out []RawItem
	seen := map[string]bool{}
	for k, h := range heads {
		end := len(toks)
		if k+1 < len(heads) {
			end = heads[k+1].idx
		}
		it := RawItem{Name: stripWork(h.name, pre)}
		if m := variantsRe.FindString(h.name); m != "" {
			it.Variants = width.Fold.String(strings.ReplaceAll(m, " ", ""))
		}
		var specs []string
		stopped := false
		for j := h.idx + 1; j < end; j++ {
			t := toks[j]
			if t.Text != "" {
				if stopRe.MatchString(t.Text) || (t.Heading && !isField(t.Text)) {
					stopped = true
				}
				if stopped {
					continue
				}
				if it.Price == "" && priceLine(t.Text) {
					it.Price = cleanPrice(t.Text)
				}
				if it.Variants == "" && !noteRe.MatchString(t.Text) && (isField(t.Text) || utf8.RuneCountInString(t.Text) <= 30) {
					if m := variantsRe.FindString(t.Text); m != "" {
						it.Variants = width.Fold.String(strings.ReplaceAll(m, " ", ""))
					}
				}
				if m := specRe.FindStringSubmatch(t.Text); m != nil && len(specs) < 4 {
					v := strings.TrimSpace(m[2])
					if v == "" && j+1 < end && toks[j+1].Text != "" && !isField(toks[j+1].Text) {
						v = toks[j+1].Text // 【サイズ】 on one line, A5 on the next
					}
					if v == "" {
						continue
					}
					if m[1] == "種類" && variantsRe.MatchString(v) {
						continue
					}
					if utf8.RuneCountInString(v) <= 60 {
						specs = append(specs, m[1]+"："+v)
					}
				}
				continue
			}
			if !imageAbove && !stopped && len(it.Images) < 12 {
				it.Images = appendUniq(it.Images, t.Img)
			}
		}
		if imageAbove {
			var imgs []string
			for j := h.idx - 1; j >= 0 && toks[j].Img != "" && len(imgs) < 8; j-- {
				imgs = append([]string{toks[j].Img}, imgs...)
			}
			it.Images = imgs
		}
		it.Spec = strings.Join(specs, " / ")
		key := norm(rankRe.ReplaceAllString(it.Name, ""))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, it)
	}
	return dropShortDupes(out)
}

// rankRe matches a lottery prize rank ("A賞:", "ラストワン賞："), so a
// prize listed with and without its rank is one item.
var rankRe = regexp.MustCompile(`^\s*([A-ZＡ-Ｚ]|ラストワン|ダブルチャンス)賞\s*[:：]?\s*`)

// dropShortDupes removes a priceless item whose name is the start of another
// item's name: the same product repeated in a shop widget with less detail.
func dropShortDupes(items []RawItem) []RawItem {
	var out []RawItem
	for i, a := range items {
		na := norm(a.Name)
		dup := false
		for j, b := range items {
			if i != j && a.Price == "" && len(na) >= 6 && norm(b.Name) != na && strings.HasPrefix(norm(b.Name), na) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, a)
		}
	}
	return out
}

func appendUniq(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// signals counts the item evidence in a text: prices, 商品名 tags and marked
// goods lines.
func signals(s string) int {
	n := len(priceRe.FindAllStringIndex(s, -1)) + strings.Count(s, "商品名")
	if markerRe.MatchString(strings.TrimSpace(s)) && hasVocab(s) {
		n++
	}
	return n
}

// contentRoot finds the smallest element holding most of the page's item
// evidence, which leaves out navigation, rankings and related articles.
func contentRoot(doc *html.Node) *html.Node {
	counts := map[*html.Node]int{}
	var count func(*html.Node) int
	count = func(n *html.Node) int {
		if n.Type == html.ElementNode && (skipTags[n.DataAtom] || isFurniture(n)) {
			return 0
		}
		c := 0
		if n.Type == html.TextNode {
			c = signals(n.Data)
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			c += count(ch)
		}
		counts[n] = c
		return c
	}
	root := body(doc)
	total := count(root)
	// A teaser with a stray amount ("1,100円毎に…") is not a line-up; take
	// the whole article body so its pictures come along.
	if total < 3 {
		return textRoot(root)
	}
	for {
		var next *html.Node
		for ch := root.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type == html.ElementNode && counts[ch]*20 >= total*19 {
				next = ch
				break
			}
		}
		if next == nil {
			return root
		}
		root = next
	}
}

var contentClassRe = regexp.MustCompile(`(?i)(entry|article|post|news|detail|content|body|text|single|main)`)

// textRoot finds the article body of a page with no item evidence (a teaser
// announcement): the deepest content-classed element holding most of the
// text of the largest one.
func textRoot(root *html.Node) *html.Node {
	size := func(n *html.Node) int { return utf8.RuneCountInString(textOf(n)) }
	var best *html.Node
	bestN := 0
	for _, n := range findAll(root, func(n *html.Node) bool {
		return n.DataAtom == atom.Article || n.DataAtom == atom.Main ||
			((n.DataAtom == atom.Div || n.DataAtom == atom.Section) && !isFurniture(n) &&
				(contentClassRe.MatchString(attr(n, "class")) || contentClassRe.MatchString(attr(n, "id"))))
	}) {
		if inFurniture(n) {
			continue
		}
		if k := size(n); k > bestN {
			best, bestN = n, k
		}
	}
	if best == nil || bestN < 40 {
		return root
	}
	for {
		var next *html.Node
		for _, n := range findAll(best, func(n *html.Node) bool {
			return n != best && (n.DataAtom == atom.Div || n.DataAtom == atom.Section || n.DataAtom == atom.Article) &&
				(contentClassRe.MatchString(attr(n, "class")) || contentClassRe.MatchString(attr(n, "id")))
		}) {
			if size(n)*10 >= bestN*8 {
				next = n
				break
			}
		}
		if next == nil {
			return best
		}
		best = next
	}
}

func inTable(n *html.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p.DataAtom == atom.Table {
			return true
		}
	}
	return false
}

func inFurniture(n *html.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && (skipTags[p.DataAtom] || isFurniture(p)) {
			return true
		}
	}
	return false
}

var (
	// The label must end at a bracket, a separator, a space or the line end,
	// so "期間は地域によって…" is not read as a 期間 label.
	periodRe = regexp.MustCompile(`^[■◆●◇【\[［<＜✧・]*\s*(開催期間|販売期間|開催日時|開催日程|開催日|実施期間|展開期間|キャンペーン期間|受付期間|予約受付期間|予約期間|販売日|発売日|発売時期|登場時期|配布期間|期間)\s*(?:[】\]］>＞]\s*[：:｜|]?|[：:｜|]|\s|$)\s*(.*)$`)
	venueRe  = regexp.MustCompile(`^[■◆●◇【\[［<＜✧・]*\s*(開催場所|開催店舗|実施店舗|展開店舗|取扱店舗|取扱い店舗|取り扱い店舗|販売場所|販売店舗|対象店舗|会場|場所)\s*(?:[】\]］>＞]\s*[：:｜|]?|[：:｜|]|\s|$)\s*(.*)$`)
	noteRe   = regexp.MustCompile(`^(※|＊|\*|は|が|を|に|の|も|へ)`)
	// Section titles that follow a label when the real value is a table.
	sectionRe = regexp.MustCompile(`^\S{0,8}(詳細|情報|一覧|概要|ラインナップ|について)$`)
)

func labelled(toks []Token, re *regexp.Regexp) string {
	for i, t := range toks {
		m := re.FindStringSubmatch(t.Text)
		if m == nil {
			continue
		}
		v := strings.TrimSpace(m[2])
		if v == "" {
			// Skip notes under the label; a heading means the value is a
			// table or list this reader does not follow.
			for j := i + 1; j < len(toks) && j <= i+4; j++ {
				tx := toks[j].Text
				if tx == "" || noteRe.MatchString(tx) {
					continue
				}
				if !toks[j].Heading && !sectionRe.MatchString(tx) {
					v = tx
				}
				break
			}
		}
		if v == "" || noteRe.MatchString(v) || sectionRe.MatchString(v) || markerRe.MatchString(v) ||
			periodRe.MatchString(v) || venueRe.MatchString(v) {
			continue
		}
		if _, _, isItem := headerName(v); isItem {
			continue
		}
		if utf8.RuneCountInString(v) > 120 {
			v = string([]rune(v)[:120]) + "…"
		}
		return v
	}
	return ""
}

// Meta reads the campaign period and venue from labelled lines.
func Meta(toks []Token) (period, venue string) {
	return labelled(toks, periodRe), labelled(toks, venueRe)
}

// Summary returns the first sentences of the text, up to about 160 runes.
func Summary(toks []Token) string {
	var b strings.Builder
	for _, t := range toks {
		if t.Text == "" || t.Heading {
			continue
		}
		if !strings.ContainsAny(t.Text, "。！!") {
			if b.Len() > 0 {
				break
			}
			continue
		}
		b.WriteString(t.Text)
		if utf8.RuneCountInString(b.String()) >= 120 {
			break
		}
	}
	s := b.String()
	if utf8.RuneCountInString(s) > 200 {
		s = string([]rune(s)[:200]) + "…"
	}
	return s
}

// links returns outbound http(s) links inside n.
func links(n *html.Node, base *url.URL) []string {
	var out []string
	for _, a := range findAll(n, byTag(atom.A)) {
		if u := resolve(base, attr(a, "href")); u != "" {
			out = appendUniq(out, u)
		}
	}
	return out
}

// ExtractPage runs the generic extractor over a whole page.
func ExtractPage(doc *html.Node, base *url.URL, pre *regexp.Regexp) Page {
	p := Page{URL: base.String()}
	p.Title = meta(doc, "og:title")
	if p.Title == "" {
		if t := find(doc, byTag(atom.Title)); t != nil {
			p.Title = textOf(t)
		}
	}
	p.Cover = resolve(base, meta(doc, "og:image"))
	root := contentRoot(doc)
	toks := Linearize(root, base)
	p.Items = ExtractItems(toks, pre)
	if len(p.Items) == 0 && inTable(root) {
		// The prices were those of a café menu; read the article around it.
		root = textRoot(body(doc))
		toks = Linearize(root, base)
		p.Items = ExtractItems(toks, pre)
	}
	for _, t := range toks {
		if t.Img != "" {
			p.Images = appendUniq(p.Images, t.Img)
		}
	}
	all := Linearize(body(doc), base)
	p.Period, p.Venue = Meta(toks)
	if p.Period == "" || p.Venue == "" {
		ap, av := Meta(all)
		if p.Period == "" {
			p.Period = ap
		}
		if p.Venue == "" {
			p.Venue = av
		}
	}
	// The lead paragraph often sits above the line-up, outside root.
	sumRoot := root
	for n := root; n != nil; n = n.Parent {
		if n.DataAtom == atom.Article || n.DataAtom == atom.Main {
			sumRoot = n
			break
		}
	}
	if sumRoot == root {
		p.Summary = Summary(all)
	} else {
		p.Summary = Summary(Linearize(sumRoot, base))
	}
	if p.Summary == "" {
		p.Summary = Summary(toks)
	}
	p.Links = links(root, base)
	return p
}
