package scrape

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/rei/guzi/internal/store"
)

// site reads any official site, given the URL of its news list and,
// optionally, of its goods page. Articles are told apart from navigation by
// living under the list's path.

var (
	pagingRe   = regexp.MustCompile(`(?i)/page/\d+|[?&](p|page|paged|pg)=\d+|/(category|categories|tag|tags|author)/|/archives?/(\D|$)`)
	nextTextRe = regexp.MustCompile(`(?i)^(次へ|次のページ|次|next|older|›|»|>|>>|→)$`)
)

func (e *env) site(ctx context.Context, w store.Watch, src store.Source) ([]Candidate, error) {
	var out []Candidate
	if src.URL != "" {
		news, err := e.siteNews(ctx, src.URL)
		if err != nil {
			e.log("site %s: %v", src.URL, err)
		}
		out = append(out, news...)
	}
	if src.Goods != "" {
		doc, final, err := e.f.HTML(ctx, src.Goods)
		if err != nil {
			e.log("site goods %s: %v", src.Goods, err)
		} else if p := ExtractPage(doc, final, e.pre); len(p.Items) > 0 {
			title, kind := src.Title, src.Kind
			if title == "" {
				title = "公式グッズ"
			}
			if kind == "" {
				kind = "official"
			}
			p.URL, p.Title = src.Goods, title
			p.Images = nil // the line-up is the items; the rest is page furniture
			out = append(out, Candidate{Key: src.Goods, Label: "官网", Rank: 0, Title: title, Kind: kind, Pages: []Page{p}})
		}
	}
	return out, nil
}

func (e *env) siteNews(ctx context.Context, listURL string) ([]Candidate, error) {
	refs, err := e.siteNewsRefs(ctx, listURL, 3)
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for _, r := range refs {
		if !isGoodsTitle(r.title) || olderThan(r.date, siteMaxAgeDays) {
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
			e.log("site article %s: %v", r.url, err)
			continue
		}
		root := contentRoot(doc)
		if !surelyGoodsRe.MatchString(r.title) && !goodsBodyRe.MatchString(textOf(root)) {
			_ = e.s.SetPage(ctx, r.url, "skip")
			continue
		}
		if r.date == "" {
			r.date = firstRecentDate(textOf(root))
		}
		p := ExtractPage(doc, final, e.pre)
		p.URL, p.Title = r.url, r.title
		c := Candidate{Key: r.url, Label: "官网", Rank: 1, Title: r.title, Date: r.date, Pages: []Page{p}}
		c.Pages = append(c.Pages, e.partnerPages(ctx, final, p.Links, 2)...)
		_ = e.s.SetPage(ctx, r.url, "theme")
		out = append(out, c)
	}
	return out, nil
}

// siteNewsRefs lists the articles linked from a news list, following "next"
// links up to pages pages.
func (e *env) siteNewsRefs(ctx context.Context, listURL string, pages int) ([]newsRef, error) {
	list, err := url.Parse(listURL)
	if err != nil {
		return nil, err
	}
	base := strings.TrimSuffix(list.Path, "/")
	base = strings.TrimSuffix(base, path.Ext(base))

	var refs []newsRef
	seen := map[string]bool{listURL: true}
	next := listURL
	for page := 0; next != "" && page < pages; page++ {
		doc, final, err := e.f.HTML(ctx, next)
		if err != nil {
			if page == 0 {
				return nil, err
			}
			break
		}
		next = ""
		for _, a := range findAll(doc, byTag(atom.A)) {
			u := resolve(final, attr(a, "href"))
			pu, err := url.Parse(u)
			if u == "" || err != nil || pu.Host != list.Host {
				continue
			}
			if next == "" && (attr(a, "rel") == "next" || nextTextRe.MatchString(textOf(a))) && !seen[u] {
				next = u
				continue
			}
			if seen[u] || pagingRe.MatchString(u) {
				continue
			}
			p := strings.TrimSuffix(pu.Path, "/")
			article := (base != "" && strings.HasPrefix(p, base+"/")) || (p == strings.TrimSuffix(list.Path, "/") && pu.RawQuery != "")
			if !article {
				continue
			}
			title, date := linkTitle(a)
			if date == "" {
				date = urlDate(pu.Path)
			}
			if utf8.RuneCountInString(title) < 6 {
				continue
			}
			seen[u] = true
			refs = append(refs, newsRef{url: u, title: title, date: date})
		}
	}
	return refs, nil
}

// linkTitle reads a list entry's headline and date. The date is taken from a
// <time> or date-classed element, or from the start or end of the entry's
// text: a date inside a headline ("…2月24日発売") is part of the headline.
func linkTitle(a *html.Node) (title, date string) {
	isDate := func(n *html.Node) bool {
		return n.DataAtom == atom.Time || strings.Contains(strings.ToLower(attr(n, "class")), "date")
	}
	isTitle := func(n *html.Node) bool {
		c := strings.ToLower(attr(n, "class"))
		return n.DataAtom == atom.H2 || n.DataAtom == atom.H3 || n.DataAtom == atom.H4 ||
			strings.Contains(c, "title") || strings.Contains(c, "ttl")
	}
	txt := textOf(a)
	if h := find(a, isTitle); h != nil && textOf(h) != "" {
		title = textOf(h)
	} else {
		title = strings.TrimSpace(edgeDateRe.ReplaceAllString(txt, ""))
	}
	// The entry's date element: inside the link, or beside it in the list
	// item.
	for n, i := a, 0; date == "" && n != nil && i < 3; n, i = n.Parent, i+1 {
		if n.DataAtom == atom.Body {
			break
		}
		if d := find(n, isDate); d != nil {
			date = isoDate(textOf(d))
		}
	}
	if date == "" {
		if m := edgeDateRe.FindString(txt); m != "" {
			date = isoDate(m)
		}
	}
	return clean(title), date
}

var (
	urlYMDRe    = regexp.MustCompile(`/(20\d{2})/?(\d{2})/?(\d{2})(?:[/_-]|$)`)
	urlYYMMDDRe = regexp.MustCompile(`/(\d{2})(\d{2})(\d{2})(?:-\d+)?/?$`)
)

// urlDate reads a publication date from an article path: /2026/12/11/,
// /20261211, or /261211-1/.
func urlDate(p string) string {
	if m := urlYMDRe.FindStringSubmatch(p); m != nil {
		return validDate(m[1], m[2], m[3])
	}
	if m := urlYYMMDDRe.FindStringSubmatch(p); m != nil {
		return validDate("20"+m[1], m[2], m[3])
	}
	return ""
}

func validDate(y, m, d string) string {
	s := y + "-" + m + "-" + d
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return ""
	}
	return s
}

// edgeDateRe matches a date at the start or end of a list entry's text.
var edgeDateRe = regexp.MustCompile(`^\s*\d{4}(?:[./年-]\s*\d{1,2}[./月-]\s*\d{1,2}日?|\s+\d{2}\.\d{2})(\s*[(（][^)）]{1,3}[)）])?\s*|\s*\d{4}(?:[./年-]\s*\d{1,2}[./月-]\s*\d{1,2}日?|\s+\d{2}\.\d{2})(\s*[(（][^)）]{1,3}[)）])?\s*$`)
