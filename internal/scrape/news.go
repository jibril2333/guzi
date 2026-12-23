package scrape

import (
	"context"
	"encoding/xml"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/rei/guzi/internal/store"
)

// News coverage: goods that only appear on news sites (a cinema chain's
// drink-cup charm, a convenience-store ticket bundle) are found by keyword,
// with no per-title configuration.
//
//   - Bing News RSS, queried with the title plus a few goods words. Unlike
//     Google News, its RSS links carry the real article URL.
//   - collabo-cafe.com, which lists every collab, pop-up shop and lottery per
//     title. The title's list page is found from any of its articles that
//     Bing returns ("〇〇の記事一覧"), or set as the source URL.

var newsQueries = []string{"グッズ", "コラボ", "くじ", "プライズ", "POP UP", "発売"}

// Hosts that only republish other outlets' articles or press releases, and
// personal blogs. Republished copies would each become a candidate.
var newsSkipRe = regexp.MustCompile(`(?i)(^|\.)(msn\.com|news\.livedoor\.com|livedoor\.blog|blog\.livedoor\.jp|news\.infoseek\.co\.jp|news\.goo\.ne\.jp|news\.yahoo\.co\.jp|excite\.co\.jp|mainichi\.jp|jiji\.com|asahi\.com|afpbb\.com|newscast\.jp|dellows\.jp|keizai\.biz|note\.com|hatenablog\.com|hatenablog\.jp|hatenadiary\.jp|hatenadiary\.com|ameblo\.jp|fc2\.com|prtimes\.(jp|com)|shopping\.yahoo\.co\.jp|auctions\.yahoo\.co\.jp|paypayfleamarket\.yahoo\.co\.jp|fril\.jp|buyee\.jp|2ndstreet\.jp|jmty\.jp|amazon\.co\.jp|rakuten\.co\.jp|mercari\.com|suruga-ya\.jp|kakaku\.com|x\.com|twitter\.com|youtube\.com|smartnews\.com|auone\.jp|dmenu\.jp|nifty\.com|biglobe\.ne\.jp|sankei\.com|nikkei\.com|47news\.jp)$`)

// newsLimit caps article fetches per run so a busy week cannot turn one run
// into hundreds of requests.
const newsLimit = 30

type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	PubDate string `xml:"pubDate"`
}

type rssFeed struct {
	Items []rssItem `xml:"channel>item"`
}

var jst = time.FixedZone("JST", 9*3600)

func rssDate(s string) string {
	for _, layout := range []string{time.RFC1123, time.RFC1123Z, "Mon, 2 Jan 2006 15:04:05 MST", "Mon, 2 Jan 2006 15:04:05 -0700"} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t.In(jst).Format("2006-01-02")
		}
	}
	return ""
}

// bingURL returns the article URL a Bing News RSS link points at.
func bingURL(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return ""
	}
	if strings.HasSuffix(u.Hostname(), "bing.com") {
		return u.Query().Get("url")
	}
	return u.String()
}

// titleKey folds a headline for duplicate detection: Bing truncates titles
// with "...", and republished copies add the outlet name.
func titleKey(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), "...")
	s = strings.TrimSuffix(s, "…")
	if i := strings.LastIndex(s, " - "); i > 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "（PR TIMES）", "")
	s = strings.TrimPrefix(s, "HOME PR TIMES ")
	return norm(s)
}

// sameHeadline reports whether two headlines are the same text, one
// possibly truncated.
func sameHeadline(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if utf8.RuneCountInString(a) > utf8.RuneCountInString(b) {
		a, b = b, a
	}
	return utf8.RuneCountInString(a) >= 15 && strings.HasPrefix(b, a)
}

func (e *env) news(ctx context.Context, w store.Watch, src store.Source, known []Candidate) ([]Candidate, error) {
	kws := splitList(src.Keyword)
	if len(kws) == 0 && len(w.Keywords) > 0 {
		kws = w.Keywords[:1]
	}
	var seenTitles []string
	seenURL := map[string]bool{}
	for _, c := range known {
		seenTitles = append(seenTitles, titleKey(c.Title))
		seenURL[c.Key] = true
		for _, p := range c.Pages {
			seenURL[p.URL] = true
		}
	}
	var refs []newsRef
	add := func(r newsRef) {
		u, err := url.Parse(r.url)
		if err != nil || r.url == "" || seenURL[r.url] || newsSkipRe.MatchString(u.Hostname()) {
			return
		}
		if strings.Contains(u.Path, "/gallery/") {
			return // one picture of an article
		}
		if !containsAny(r.title, w.Keywords) || !isGoodsTitle(r.title) || tooOld(r.date) {
			return
		}
		k := titleKey(r.title)
		for _, s := range seenTitles {
			if sameHeadline(k, s) {
				return
			}
		}
		seenURL[r.url] = true
		seenTitles = append(seenTitles, k)
		refs = append(refs, r)
	}

	var bing []newsRef
	for _, kw := range kws {
		for _, q := range newsQueries {
			body, _, _, err := e.f.Get(ctx, "https://www.bing.com/news/search?format=rss&setlang=ja&cc=JP&count=50&q="+url.QueryEscape(kw+" "+q), "")
			if err != nil {
				e.log("bing %q: %v", kw+" "+q, err)
				continue
			}
			var feed rssFeed
			if err := xml.Unmarshal(body, &feed); err != nil {
				e.log("bing %q: %v", kw+" "+q, err)
				continue
			}
			for _, it := range feed.Items {
				bing = append(bing, newsRef{url: bingURL(it.Link), title: clean(it.Title), date: rssDate(it.PubDate)})
			}
		}
	}

	// collabo-cafe title pages. A work with several series (Fate/Grand
	// Order, Fate/strange Fake…) has one page per series; each article Bing
	// returns from the site names its page, and every page found is kept.
	// Pages named in the source are always read; pages found through Bing
	// are added to them and remembered.
	found := splitList(strings.ReplaceAll(e.s.Meta(ctx, "collabo-cafe:"+w.ID), "\n", ","))
	have := map[string]bool{}
	var lists []string
	for _, l := range append(splitList(src.URL), found...) {
		if !have[l] {
			have[l] = true
			lists = append(lists, l)
		}
	}
	probes := 0
	for _, r := range bing {
		if probes >= 3 || len(found) >= 8 {
			break
		}
		if !strings.Contains(r.url, "collabo-cafe.com/events/collabo/") || !containsAny(r.title, w.Keywords) {
			continue
		}
		probes++
		if l := e.collaboCafeList(ctx, r.url, w.Keywords); l != "" && !have[l] {
			have[l] = true
			lists = append(lists, l)
			found = append(found, l)
		}
	}
	_ = e.s.SetMeta(ctx, "collabo-cafe:"+w.ID, strings.Join(found, "\n"))
	// collabo-cafe first: its pages are the most complete line-ups, so when
	// a headline appears both there and elsewhere, its copy is the one kept.
	for _, l := range lists {
		cc, err := e.collaboCafeRefs(ctx, l, w.Keywords)
		if err != nil {
			e.log("collabo-cafe %s: %v", l, err)
		}
		for _, r := range cc {
			add(r)
		}
	}
	for _, r := range bing {
		add(r)
	}

	var out []Candidate
	fetched := 0
	for _, r := range refs {
		if fetched >= newsLimit {
			break
		}
		switch e.pageState(ctx, r.url, r.date) {
		case pageSkip:
			continue
		case pageStub:
			out = append(out, Candidate{Key: r.url, Label: hostLabel(r.url), Rank: 3, Title: r.title, Date: r.date, Stub: true})
			continue
		}
		fetched++
		doc, final, err := e.f.HTML(ctx, r.url)
		if err != nil {
			e.log("news %s: %v", r.url, err)
			continue
		}
		p := ExtractPage(doc, final, e.pre)
		title := r.title
		if strings.HasSuffix(title, "...") || strings.HasSuffix(title, "…") {
			if full := siteTitle(p.Title); full != "" {
				title = full // Bing cuts long headlines short
			}
		}
		p.URL, p.Title = r.url, title
		// A news article is kept when its headline names goods or the page
		// lists at least two: articles about a collab visual or an app
		// release mention goods in passing.
		if !isGoodsTitle(title) || (!surelyGoodsRe.MatchString(title) && len(p.Items) < 2) {
			_ = e.s.SetPage(ctx, r.url, "skip")
			continue
		}
		_ = e.s.SetPage(ctx, r.url, "theme")
		out = append(out, Candidate{Key: r.url, Label: hostLabel(r.url), Rank: 3, Title: title, Date: r.date, Pages: []Page{p}})
	}
	return out, nil
}

var siteSuffixRe = regexp.MustCompile(`\s*([|｜]|\s[-–—]\s).{1,40}$`)

// siteTitle strips the outlet name from a page title ("… | 電撃オンライン").
func siteTitle(s string) string {
	return strings.TrimSpace(siteSuffixRe.ReplaceAllString(s, ""))
}

// splitList splits a comma-separated source field.
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

var ccListText = regexp.MustCompile(`^(.+)の記事一覧$`)

// collaboCafeList finds the title's list page from one of its articles.
func (e *env) collaboCafeList(ctx context.Context, article string, keywords []string) string {
	doc, final, err := e.f.HTML(ctx, article)
	if err != nil {
		return ""
	}
	for _, a := range findAll(doc, byTag(atom.A)) {
		m := ccListText.FindStringSubmatch(textOf(a))
		if m == nil || !containsAny(m[1], keywords) {
			continue
		}
		if u := resolve(final, attr(a, "href")); strings.Contains(u, "/events/category/") {
			return u
		}
	}
	return ""
}

// collaboCafeRefs lists the articles on a collabo-cafe title page.
func (e *env) collaboCafeRefs(ctx context.Context, list string, keywords []string) ([]newsRef, error) {
	doc, final, err := e.f.HTML(ctx, list)
	if err != nil {
		return nil, err
	}
	var out []newsRef
	seen := map[string]bool{}
	for _, a := range findAll(doc, byTag(atom.A)) {
		u := resolve(final, attr(a, "href"))
		if !strings.Contains(u, "/events/collabo/") || seen[u] {
			continue
		}
		title := clean(attr(a, "title"))
		if title == "" {
			if h := find(a, byClass("entry-title")); h != nil {
				title = textOf(h)
			}
		}
		if title == "" || !containsAny(title, keywords) {
			continue
		}
		seen[u] = true
		date := ""
		if d := find(a, func(n *html.Node) bool { return hasClass(n, "date") }); d != nil {
			date = isoDate(textOf(d))
		}
		out = append(out, newsRef{url: u, title: title, date: date})
	}
	return out, nil
}
