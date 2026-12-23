package scrape

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/rei/guzi/internal/store"
)

// Candidate is one announcement found by a source, before announcements of
// the same campaign from different sources are merged into a theme.
type Candidate struct {
	Key   string // canonical URL
	Label string // 官网 / PR TIMES
	Rank  int    // lower wins as the primary source of a merged theme
	Title string
	Date  string // YYYY-MM-DD
	Kind  string // set when the source alone decides it
	Pages []Page // the announcement first, then partner pages it links to
	// Stub marks an announcement that was not read in this run: past its
	// refresh window, or no longer listed. It is kept so a newly found copy
	// of it merges into its existing theme.
	Stub   bool
	Stored *store.Theme // the theme stored under this announcement's key
	With   string       // key of the stored theme a stub belongs to

	echo   bool // carries its theme's title: its own page is no longer listed
	lineup int  // items listed, a news site's own product box left out
	box    int  // items in that box
}

var (
	goodsTitleRe = regexp.MustCompile(`(?i)グッズ|物販|タイアップ|コラボ|POP ?UP|ポップアップ|(^|[^サ])プライズ|くじ|フェア|ショップ|SHOP|ストア|STORE|カフェ|CAFE|バンドル|ムビチケ|前売券|特典|ノベルティ|発売|販売|展開|商品|受注|予約|キャンペーン|Soundtrack|サウンドトラック|Blu-ray|DVD|フィギュア|ぬいぐるみ`)
	notGoodsRe   = regexp.MustCompile(`上映|舞台挨拶|放送|配信|ステージ|予告|キャスト|レポート|特番|番組|公開日|公開決定|バリアフリー|トークイベント|試写|小説|コミカライズ|連載|アプリ|スマホ版|スマートフォン版|コラボビジュアル|ビジュアルを?(公開|解禁)|特大号|\d月号|最終[0-9０-９]*巻|インタビュー|お詫び|訂正|誤表記|メンテナンス|事前登録|サービス開始|でイベント[『「]|デジタルファッション|DLC|DL予約|登壇|出展`)
	// Discounts on what is already on sale.
	saleRe      = regexp.MustCompile(`(?i)クーポン|最大\s?\d+\s?[%％]|\d+\s?[%％]\s?(OFF|オフ|引)`)
	goodsBodyRe = regexp.MustCompile(`円|グッズ|商品|販売|発売|プライズ|ノベルティ|特典|景品`)
	// Titles that announce goods on their own: a pop-up shop whose line-up
	// is "to be announced" is still news worth tracking.
	surelyGoodsRe = regexp.MustCompile(`(?i)POP ?UP|ポップアップ|グッズ|物販|(^|[^サ])プライズ|くじ|コラボカフェ|チャーム|アクリル|缶バッジ|ぬいぐるみ|フィギュア|タペストリー|付録|全員サービス`)
)

var listingRe = regexp.MustCompile(`最安値|価格比較|中古|買取|在庫あり|送料無料|箱無し|箱なし|未開封|開封済|美品|ジャンク|新品未使用`)

// maxAgeDays limits keyword sources (PR TIMES, news sites) to recent
// announcements: a search also returns write-ups from years ago.
const maxAgeDays = 180

// siteMaxAgeDays does the same for official sites, whose news lists can hold
// years of history on a single page.
const siteMaxAgeDays = 365

func tooOld(date string) bool { return olderThan(date, maxAgeDays) }

func olderThan(date string, days int) bool {
	t, err := time.Parse("2006-01-02", date)
	return err == nil && time.Since(t) > time.Duration(days)*24*time.Hour
}

// isGoodsTitle decides from a headline alone whether an announcement may be
// about goods. A title that names goods outright wins over one that also
// mentions a screening or a visual.
func isGoodsTitle(t string) bool {
	if listingRe.MatchString(t) {
		return false // a shop's product listing, not an announcement
	}
	return (goodsTitleRe.MatchString(t) || hasVocab(t) || figureRe.MatchString(t)) && (!(notGoodsRe.MatchString(t) || saleRe.MatchString(t)) || surelyGoodsRe.MatchString(t))
}

// isSale reports whether a headline is about a discount on what is already on
// sale. New goods with an early-order discount are still new goods.
func isSale(t string) bool {
	return saleRe.MatchString(t) && !surelyGoodsRe.MatchString(t) && !releaseRe.MatchString(t)
}

var releaseRe = regexp.MustCompile(`発売|受注|予約|登場`)

// Pages on these hosts are never followed as partner pages.
var noFollowRe = regexp.MustCompile(`(?i)(^|\.)(x\.com|twitter\.com|youtube\.com|youtu\.be|instagram\.com|tiktok\.com|line\.me|facebook\.com|apps\.apple\.com|play\.google\.com|eigakan\.org|google\.com|zendesk\.com|lin\.ee|bit\.ly|lnk\.to|linkco\.re|spotify\.com|music\.apple\.com|amazon\.co\.jp|amzn\.to|supportform\.jp)$`)

// refreshDays is how long after its announcement a theme keeps being
// re-read. Campaign pages are amended while they run; after that they only
// disappear.
const refreshDays = 60

// rulesVersion numbers the extraction rules. Raise it when a change corrects
// what earlier versions read wrongly: each watch then reads its older pages
// once more.
const rulesVersion = "4"

type env struct {
	s      *store.Store
	f      *Fetcher
	pre    *regexp.Regexp
	reread bool   // the rules changed: read pages past their window too
	only   string // ID of a watch that wants its characters alone
	log    func(format string, a ...any)
}

// page states for an article URL
const (
	pageFetch = iota // read it
	pageStub         // a theme past its refresh window: keep as a stub
	pageSkip         // judged not to be about goods
)

// pageState decides what to do with an article page this run.
func (e *env) pageState(ctx context.Context, u, date string) int {
	if e.only != "" && !e.reread {
		if _, _, ok := e.s.PageStatus(ctx, unnamedKey(e.only, u)); ok {
			return pageSkip
		}
	}
	status, _, ok := e.s.PageStatus(ctx, u)
	if !ok {
		return pageFetch
	}
	if status == "skip" {
		return pageSkip
	}
	if pastRefresh(date) && !e.reread {
		return pageStub
	}
	return pageFetch
}

func pastRefresh(date string) bool {
	t, err := time.Parse("2006-01-02", date)
	return err == nil && time.Since(t) > refreshDays*24*time.Hour
}

// partnerPages follows outbound links of an announcement to the pages that
// carry the actual line-up.
func (e *env) partnerPages(ctx context.Context, from *url.URL, ls []string, limit int) []Page {
	var out []Page
	for _, l := range ls {
		if len(out) >= limit {
			break
		}
		u, err := url.Parse(l)
		if err != nil || u.Host == from.Host || noFollowRe.MatchString(u.Hostname()) {
			continue
		}
		if strings.HasSuffix(strings.ToLower(u.Path), ".pdf") {
			continue
		}
		if (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
			continue // a partner's front page, not the campaign page
		}
		doc, final, err := e.f.HTML(ctx, l)
		if err != nil {
			e.log("partner %s: %v", l, err)
			continue
		}
		p := ExtractPage(doc, final, e.pre)
		p.URL = l
		out = append(out, p)
	}
	return out
}

// pageFromNode extracts an announcement whose content element is known.
func pageFromNode(n *html.Node, base *url.URL, pre *regexp.Regexp) Page {
	toks := Linearize(n, base)
	p := Page{URL: base.String(), Items: ExtractItems(toks, pre), Summary: Summary(toks), Links: links(n, base), Text: joined(toks)}
	for _, t := range toks {
		if t.Img != "" {
			p.Images = appendUniq(p.Images, t.Img)
		}
	}
	p.Period, p.Venue = Meta(toks)
	return p
}

var (
	dotDateRe = regexp.MustCompile(`(\d{4})[./年-]\s*(\d{1,2})[./月-]\s*(\d{1,2})`)
	// "2026 12.04". Two digits and a dot only: "2026 1/7" is a figure scale.
	spaceDateRe = regexp.MustCompile(`\b(\d{4})\s+(\d{2})\.(\d{2})\b`)
)

func isoDate(s string) string {
	m := dotDateRe.FindStringSubmatch(s)
	if m == nil {
		m = spaceDateRe.FindStringSubmatch(s)
	}
	if m == nil {
		return ""
	}
	return m[1] + "-" + pad(m[2]) + "-" + pad(m[3])
}

// firstRecentDate estimates when an undated page was announced: the earliest
// date in its text, such as the start of orders, that falls within the past
// siteMaxAgeDays.
func firstRecentDate(s string) string {
	today, first := time.Now().Format("2006-01-02"), ""
	for _, m := range dotDateRe.FindAllString(s, -1) {
		d := isoDate(m)
		if _, err := time.Parse("2006-01-02", d); err != nil || d > today || olderThan(d, siteMaxAgeDays) {
			continue
		}
		if first == "" || d < first {
			first = d
		}
	}
	return first
}

func pad(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

// --- Aniplex official sites (news/?article_id=, goods/?item_id=) ---

func (e *env) aniplex(ctx context.Context, w store.Watch, src store.Source) ([]Candidate, error) {
	base, err := url.Parse(strings.TrimRight(src.URL, "/") + "/")
	if err != nil {
		return nil, err
	}
	var out []Candidate
	news, err := e.aniplexNews(ctx, base)
	if err != nil {
		e.log("%s news: %v", base.Host, err)
	}
	out = append(out, news...)
	goods, err := e.aniplexGoods(ctx, base)
	if err != nil {
		e.log("%s goods: %v", base.Host, err)
	}
	out = append(out, goods...)
	if c, err := e.aniplexNovelty(ctx, base); err == nil && c != nil {
		out = append(out, *c)
	}
	return out, nil
}

// aniplexNovelty reads the theatre-bonus page (入場者特典).
func (e *env) aniplexNovelty(ctx context.Context, base *url.URL) (*Candidate, error) {
	u := base.ResolveReference(&url.URL{Path: "novelty/"}).String()
	doc, final, err := e.f.HTML(ctx, u)
	if err != nil {
		return nil, err
	}
	n := find(doc, byTag(atom.Main))
	if n == nil {
		n = contentRoot(doc)
	}
	p := pageFromNode(n, final, e.pre)
	if len(p.Items) == 0 {
		return nil, nil
	}
	p.URL, p.Title = u, "入場者特典"
	return &Candidate{Key: u, Label: "官网", Rank: 0, Title: "入場者特典", Kind: "novelty", Pages: []Page{p}}, nil
}

type newsRef struct {
	url, title, date string
}

func (e *env) aniplexNews(ctx context.Context, base *url.URL) ([]Candidate, error) {
	listURL := base.ResolveReference(&url.URL{Path: "news/"})
	var refs []newsRef
	seen := map[string]bool{}
	next := listURL.String()
	for page := 0; next != "" && page < 10; page++ {
		doc, final, err := e.f.HTML(ctx, next)
		if err != nil {
			if page == 0 {
				return nil, err
			}
			break
		}
		next = ""
		for _, a := range findAll(doc, byTag(atom.A)) {
			href := attr(a, "href")
			switch {
			case strings.Contains(href, "article_id="):
				u := resolve(final, href)
				if u == "" || seen[u] {
					continue
				}
				seen[u] = true
				txt := textOf(a)
				date := isoDate(txt)
				title := strings.TrimSpace(dotDateRe.ReplaceAllString(txt, ""))
				if t := find(a, func(n *html.Node) bool { return n.DataAtom == atom.H2 || n.DataAtom == atom.H3 || n.DataAtom == atom.P }); t != nil && textOf(t) != "" && !dotDateRe.MatchString(textOf(t)) {
					title = textOf(t)
				}
				refs = append(refs, newsRef{u, title, date})
			case next == "" && strings.Contains(href, fmt.Sprintf("p=%d", page+2)):
				next = resolve(final, href)
			}
		}
	}

	var out []Candidate
	for _, r := range refs {
		if !isGoodsTitle(r.title) {
			continue
		}
		switch e.pageState(ctx, r.url, r.date) {
		case pageSkip:
			continue
		case pageStub:
			out = append(out, Candidate{Key: r.url, Label: "官网", Rank: 1, Title: r.title, Date: r.date, Stub: true})
			continue
		}
		doc, final, err := e.f.HTML(ctx, r.url)
		if err != nil {
			e.log("news %s: %v", r.url, err)
			continue
		}
		bodyNode := find(doc, byClass("news__single__body"))
		if bodyNode == nil {
			bodyNode = contentRoot(doc)
		}
		if h := find(doc, byClass("news__single__ttl")); h != nil {
			r.title = textOf(h)
		}
		if !surelyGoodsRe.MatchString(r.title) && !goodsBodyRe.MatchString(textOf(bodyNode)) {
			_ = e.s.SetPage(ctx, r.url, "skip")
			continue
		}
		main := pageFromNode(bodyNode, final, e.pre)
		main.Title = r.title
		c := Candidate{Key: r.url, Label: "官网", Rank: 1, Title: r.title, Date: r.date, Pages: []Page{main}}
		c.Pages = append(c.Pages, e.partnerPages(ctx, final, main.Links, 2)...)
		_ = e.s.SetPage(ctx, r.url, "theme")
		out = append(out, c)
	}
	return out, nil
}

func (e *env) aniplexGoods(ctx context.Context, base *url.URL) ([]Candidate, error) {
	goodsURL := base.ResolveReference(&url.URL{Path: "goods/"})
	doc, _, err := e.f.HTML(ctx, goodsURL.String())
	if err != nil {
		return nil, err
	}
	type cat struct{ code, label string }
	var cats []cat
	for _, a := range findAll(doc, byTag(atom.A)) {
		href := attr(a, "href")
		if i := strings.Index(href, "category="); i >= 0 && !strings.Contains(href, "item_id") {
			code := href[i+len("category="):]
			if j := strings.IndexAny(code, "&#"); j >= 0 {
				code = code[:j]
			}
			dup := false
			for _, c := range cats {
				dup = dup || c.code == code
			}
			if !dup && code != "" {
				cats = append(cats, cat{code, textOf(a)})
			}
		}
	}
	if len(cats) == 0 {
		cats = []cat{{"", ""}}
	}

	var out []Candidate
	for _, c := range cats {
		key := goodsURL.String()
		title := "公式グッズ"
		if c.code != "" {
			key += "?category=" + c.code
			title += "（" + c.label + "）"
		}
		cached, err := e.s.ItemsBySrc(ctx, key)
		if err != nil {
			return nil, err
		}
		var items []RawItem
		seen := map[string]bool{}
		next := key
		for page := 0; next != "" && page < 20; page++ {
			d, fu, err := e.f.HTML(ctx, next)
			if err != nil {
				break
			}
			next = ""
			for _, a := range findAll(d, byTag(atom.A)) {
				href := attr(a, "href")
				if hasClass(a, "goods-card") || (strings.Contains(href, "item_id=") && find(a, byTag(atom.Img)) != nil) {
					u := resolve(fu, href)
					id := ""
					if pu, err := url.Parse(u); err == nil {
						id = pu.Query().Get("item_id")
						u = goodsURL.String() + "?item_id=" + id
					}
					if id == "" || seen[u] {
						continue
					}
					seen[u] = true
					it := RawItem{Src: u}
					if img := find(a, byTag(atom.Img)); img != nil {
						if iu := imgURL(img, fu); iu != "" {
							it.Images = []string{iu}
						}
					}
					if n := find(a, func(n *html.Node) bool {
						return n.DataAtom == atom.H2 || n.DataAtom == atom.H3 || hasClass(n, "goods-card__name")
					}); n != nil {
						it.Name = textOf(n)
					} else {
						it.Name = textOf(a)
					}
					items = append(items, it)
				}
				if next == "" && strings.Contains(href, fmt.Sprintf("p=%d", page+2)) && !strings.Contains(href, "item_id") {
					next = resolve(fu, href)
				}
			}
		}
		if len(items) == 0 {
			continue
		}
		for i := range items {
			if old, ok := cached[items[i].Src]; ok && old.Name == items[i].Name {
				items[i].Price, items[i].Variants, items[i].Spec = old.Price, old.Variants, old.Spec
				continue
			}
			e.goodsDetail(ctx, &items[i])
		}
		p := Page{URL: key, Title: title, Items: items}
		out = append(out, Candidate{Key: key, Label: "官网", Rank: 0, Title: title, Kind: "official", Pages: []Page{p}})
	}
	return out, nil
}

// goodsDetail reads price and specs from an official goods detail page.
func (e *env) goodsDetail(ctx context.Context, it *RawItem) {
	doc, final, err := e.f.HTML(ctx, it.Src)
	if err != nil {
		e.log("goods %s: %v", it.Src, err)
		return
	}
	n := find(doc, byClass("goods-detail__description"))
	if n == nil {
		n = contentRoot(doc)
	}
	var specs []string
	for _, t := range Linearize(n, final) {
		switch {
		case t.Text == "":
		case it.Price == "" && priceLine(t.Text):
			it.Price = cleanPrice(t.Text)
		case specRe.MatchString(t.Text) && len(specs) < 4:
			m := specRe.FindStringSubmatch(t.Text)
			specs = append(specs, m[1]+"："+strings.TrimSpace(m[2]))
		}
		if it.Variants == "" {
			it.Variants = variantsRe.FindString(t.Text)
		}
	}
	it.Spec = strings.Join(specs, " / ")
	if img := find(doc, byClass("js-goods-image")); img != nil {
		if u := imgURL(img, final); u != "" {
			it.Images = []string{u}
		}
	}
}

// --- PR TIMES keyword search ---

func (e *env) prtimes(ctx context.Context, w store.Watch, src store.Source) ([]Candidate, error) {
	kws := splitList(src.Keyword)
	if len(kws) == 0 && len(w.Keywords) > 0 {
		kws = w.Keywords[:1]
	}
	var out []Candidate
	seen := map[string]bool{}
	for _, kw := range kws {
		cs, err := e.prtimesSearch(ctx, w, kw, seen)
		if err != nil {
			e.log("prtimes %q: %v", kw, err)
		}
		out = append(out, cs...)
	}
	return out, nil
}

func (e *env) prtimesSearch(ctx context.Context, w store.Watch, kw string, seen map[string]bool) ([]Candidate, error) {
	searchURL := "https://prtimes.jp/main/action.php?run=html&page=searchkey&search_word=" + url.QueryEscape(kw)
	doc, final, err := e.f.HTML(ctx, searchURL)
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for _, art := range findAll(doc, byTag(atom.Article)) {
		a := find(art, func(n *html.Node) bool {
			return n.DataAtom == atom.A && strings.Contains(attr(n, "href"), "/main/html/rd/p/")
		})
		if a == nil {
			continue
		}
		u := canonicalURL(resolve(final, attr(a, "href")))
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		title := ""
		if h := find(art, func(n *html.Node) bool { return n.DataAtom == atom.H2 || n.DataAtom == atom.H3 }); h != nil {
			title = textOf(h)
		}
		date := ""
		if t := find(art, byTag(atom.Time)); t != nil {
			date = isoDate(textOf(t))
			if date == "" {
				date = time.Now().Format("2006-01-02") // "40分前"
			}
		}
		// The list cuts headlines short. After a long work title nothing may
		// be left to tell goods by, so the full headline decides.
		cut := strings.HasSuffix(title, "…") && !isGoodsTitle(title)
		if !containsAny(title, w.Keywords) || (!isGoodsTitle(title) && !cut) || tooOld(date) {
			continue
		}
		switch e.pageState(ctx, u, date) {
		case pageSkip:
			continue
		case pageStub:
			out = append(out, Candidate{Key: u, Label: "PR TIMES", Rank: 2, Title: title, Date: date, Stub: true})
			continue
		}
		rdoc, rfinal, err := e.f.HTML(ctx, u)
		if err != nil {
			e.log("prtimes %s: %v", u, err)
			continue
		}
		title = fullTitle(title, meta(rdoc, "og:title"))
		if isSale(title) {
			_ = e.s.SetPage(ctx, u, "skip")
			continue
		}
		p := ExtractPage(rdoc, rfinal, e.pre)
		p.URL = u
		p.Title = title
		if !isGoodsTitle(title) && (cut || len(p.Items) == 0) {
			// Only the full headline shows that it is not about goods.
			_ = e.s.SetPage(ctx, u, "skip")
			if err := e.dropEmptyTheme(ctx, w.ID, u); err != nil {
				return nil, err
			}
			continue
		}
		if !surelyGoodsRe.MatchString(title) && len(p.Items) == 0 && !goodsBodyRe.MatchString(textOf(contentRoot(rdoc))) {
			_ = e.s.SetPage(ctx, u, "skip")
			continue
		}
		_ = e.s.SetPage(ctx, u, "theme")
		out = append(out, Candidate{Key: u, Label: "PR TIMES", Rank: 2, Title: title, Date: date, Pages: []Page{p}})
	}
	return out, nil
}

// dropEmptyTheme removes the theme that was made from the page u alone, if it
// lists no goods.
func (e *env) dropEmptyTheme(ctx context.Context, watchID, u string) error {
	themes, err := e.s.WatchThemes(ctx, watchID)
	if err != nil {
		return err
	}
	for _, t := range themes {
		if len(t.Sources) == 1 && t.Sources[0].URL == u && len(t.Items) == 0 {
			gone, err := e.s.DropTheme(ctx, t.ID)
			if gone {
				e.log("removed %q: not about goods", t.Title)
			}
			return err
		}
	}
	return nil
}

func containsAny(s string, kws []string) bool {
	for _, k := range kws {
		if k != "" && strings.Contains(s, k) {
			return true
		}
	}
	return false
}
