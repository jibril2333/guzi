package scrape

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Pages without a line-up still name the goods: in a sentence, or, for a
// single product, in the headline. What follows reads those; it is only used
// when ExtractItems finds nothing.

var (
	quotedPriceRe = regexp.MustCompile(`「([^「」]{2,50})」\s*(` + yen + `(?:\s*[（(]税込[）)])?)(分)?`)
	segPriceRe    = regexp.MustCompile(`^(.+?)[（(]((?:各|単品)?\s*(?:税込)?\s*` + yen + `(?:税込)?)[）)]`)
	// What leads into a list ("各賞の商品として、", "グッズは、") and out of it.
	listLeadRe = regexp.MustCompile(`^.*(として|は|には|では|[：:])`)
	listTailRe = regexp.MustCompile(`(など|をはじめ|といった|の全|[をがに]).*$`)
	clauseRe   = regexp.MustCompile(`[をがには]`)
)

// listMin is how many goods in a row make a list rather than a sentence that
// happens to mention some.
const listMin = 3

// proseItems reads goods named in running text: "「IGGY TOTE」23,100円", or
// "商品は、アクリルボード、マフラータオル、缶バッジなど".
func proseItems(toks []Token) []RawItem {
	var priced, best []RawItem
	seen := map[string]bool{}
	for _, t := range toks {
		if t.Text == "" {
			continue
		}
		for _, m := range quotedPriceRe.FindAllStringSubmatch(t.Text, -1) {
			if m[3] == "" && !seen[m[1]] {
				seen[m[1]] = true
				priced = append(priced, RawItem{Name: clean(m[1]), Price: clean(m[2])})
			}
		}
		for _, s := range strings.Split(t.Text, "。") {
			if l := listIn(s); len(l) > len(best) {
				best = l
			}
		}
	}
	if len(priced) >= 2 || len(priced) == 1 && hasVocab(priced[0].Name) {
		return priced
	}
	return best
}

// listIn returns the longest run of goods names separated by 、 in a sentence.
func listIn(s string) []RawItem {
	var run, best []RawItem
	for _, seg := range strings.Split(s, "、") {
		seg = strings.TrimSpace(seg)
		var it RawItem
		if m := segPriceRe.FindStringSubmatch(seg); m != nil {
			seg, it.Price = m[1], m[2]
		}
		last := false
		if len(run) == 0 {
			seg = listLeadRe.ReplaceAllString(seg, "")
		} else if cut := listTailRe.ReplaceAllString(seg, ""); cut != seg {
			seg, last = cut, true
		}
		it.Name = strings.TrimSpace(seg)
		if n := utf8.RuneCountInString(it.Name); n < 2 || n > 30 || !hasVocab(it.Name) || clauseRe.MatchString(it.Name) {
			run = nil
			continue
		}
		run = append(run, it)
		if len(run) >= listMin && len(run) > len(best) {
			best = append([]RawItem{}, run...)
		}
		if last {
			run = nil
		}
	}
	return best
}

// onlyPrice returns the price a page states when it states just one.
func onlyPrice(toks []Token) string {
	price := ""
	for _, t := range toks {
		if t.Text == "" || !priceLine(t.Text) {
			continue
		}
		p := cleanPrice(t.Text)
		if price != "" && p != price {
			return ""
		}
		price = p
	}
	return price
}

var (
	launchRe   = regexp.MustCompile(`登場|発売|販売|受注|予約|デビュー|応募者全員サービス`)
	manyRe     = regexp.MustCompile(`(?i)グッズ|コラボ|アイテム|商品|POP ?UP|くじ|開催|フェア|キャンペーン|カフェ|ショップ|ストア|など|ラインナップ|シリーズ|続々|作品`)
	titleTagRe = regexp.MustCompile(`^(【[^】]*】)+|(【[^】]*】)+$`)
	fromRe     = regexp.MustCompile(`^.*(から|より|にて)、?`)
	launchedRe = regexp.MustCompile(`\s*(が[^が]{0,12}(登場|発売|デビュー)|の(発売|販売|受注|予約)|(\d{4}年)?\d{1,2}月\d{1,2}日|本日|新?(登場|発売|販売|受注|予約)).*$`)
	quotedRe   = regexp.MustCompile(`[「『]([^「」『』]+)[」』]`)
)

// headlineProduct returns the product a headline announces when it is about a
// single one: "『〇〇』からソウルジェムリングが登場！".
func headlineProduct(title string, keywords []string) string {
	pre := workPrefix(keywords)
	t := clean(titleTagRe.ReplaceAllString(title, ""))
	if !launchRe.MatchString(t) || manyRe.MatchString(t) {
		return ""
	}
	fits := func(s string) bool {
		n := utf8.RuneCountInString(s)
		return n >= 4 && n <= 50 && hasVocab(s)
	}
	for _, m := range quotedRe.FindAllStringSubmatch(t, -1) {
		if s := stripWork(clean(m[1]), pre); fits(s) {
			return s
		}
	}
	s := launchedRe.ReplaceAllString(stripWork(t, pre), "")
	s = fromRe.ReplaceAllString(s, "")
	if pre != nil {
		s = leadRe(keywords).ReplaceAllString(s, "")
	}
	s = strings.Trim(s, " 　!！、,")
	if !fits(s) || strings.ContainsAny(s, "『』「」。") {
		return ""
	}
	return s
}

// leadRe matches a work's title at the start of a headline with what is
// attached to it: 劇場版 〇〇〈subtitle〉, 〇〇!.
func leadRe(keywords []string) *regexp.Regexp {
	alts := make([]string, len(keywords))
	for i, k := range keywords {
		alts[i] = regexp.QuoteMeta(k)
	}
	return regexp.MustCompile(`^(劇場アニメーション|劇場版|劇場アニメ|TVアニメ|アニメ|映画|ゲーム)?\s*(` + strings.Join(alts, "|") + `)[!！]?\s*(〈[^〉]*〉)?\s*`)
}

// lists reports whether any of the items is of the kind of goods that name is.
func lists(items []RawItem, name string) bool {
	for _, v := range goodsVocab {
		if !strings.Contains(name, v) {
			continue
		}
		for _, it := range items {
			if strings.Contains(it.Name, v) {
				return true
			}
		}
	}
	return false
}
