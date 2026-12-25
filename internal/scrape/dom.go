package scrape

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, cls string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == cls {
			return true
		}
	}
	return false
}

// find returns the first element in document order matching pred.
func find(n *html.Node, pred func(*html.Node) bool) *html.Node {
	if n.Type == html.ElementNode && pred(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if r := find(c, pred); r != nil {
			return r
		}
	}
	return nil
}

func findAll(n *html.Node, pred func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && pred(n) {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

func byClass(cls string) func(*html.Node) bool {
	return func(n *html.Node) bool { return hasClass(n, cls) }
}

func byTag(a atom.Atom) func(*html.Node) bool {
	return func(n *html.Node) bool { return n.DataAtom == a }
}

var spaceRe = regexp.MustCompile(`[\s\x{3000}\x{00A0}\x{200B}]+`)

func clean(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

// textOf returns the collapsed text content of n.
func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		if n.Type == html.ElementNode && (n.DataAtom == atom.Script || n.DataAtom == atom.Style) {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return clean(b.String())
}

// meta returns <meta property|name=key content=…>.
func meta(doc *html.Node, key string) string {
	n := find(doc, func(n *html.Node) bool {
		return n.DataAtom == atom.Meta && (attr(n, "property") == key || attr(n, "name") == key)
	})
	if n == nil {
		return ""
	}
	return strings.TrimSpace(attr(n, "content"))
}

func resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "javascript:") {
		return ""
	}
	u, err := base.Parse(ref)
	if err != nil {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	u.Fragment = ""
	return u.String()
}

// Token is one unit of a page in reading order: a line of text or an image.
type Token struct {
	Text    string
	Img     string
	Heading bool
	Card    int // numbers the list entry (<li>) it stands in; 0 outside of any
}

var blockTags = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Li: true, atom.Ul: true, atom.Ol: true, atom.Dl: true,
	atom.Dt: true, atom.Dd: true, atom.Tr: true, atom.Td: true, atom.Th: true, atom.Table: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Section: true, atom.Article: true, atom.Figure: true, atom.Figcaption: true,
	atom.Blockquote: true, atom.Header: true, atom.Main: true, atom.Hr: true, atom.Pre: true,
	atom.Caption: true, atom.Address: true,
}

var skipTags = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Svg: true, atom.Nav: true,
	atom.Footer: true, atom.Aside: true, atom.Form: true, atom.Iframe: true,
	atom.Select: true, atom.Template: true, atom.Head: true,
}

// Class or id fragments of page furniture: share bars, related-article
// lists, rankings. Their images and headlines would otherwise read as goods.
var (
	furnitureRe = regexp.MustCompile(`(?i)(^|[-_ ])(related|relation|adjacent|kanren|ranking|share|sns|breadcrumb|sidebar|side-?nav|recommend|osusume|popular|pickup|recent|latest|widget|more-?posts|other-?posts|by-category|global-?nav|gnav|banner-?area|pager|pagination|paging|tag-?list|author|comment|ads?|adsense|gpt|amazon|rakuten|affiliate|moshimo|sponsor(ed)?|extend-area|topics-5line|main-feature|feature-list|giga-list)s?($|[-_ ])`)
	// A footer is furniture only as a block of its own ("footer",
	// "l-footer"), not as a part of a content block ("p-goods__footer").
	footerRe = regexp.MustCompile(`(?i)^(l-|site-|global-|common-|page-|g-)?footer([-_].*)?$`)
)

func isFurniture(n *html.Node) bool {
	if n.DataAtom == atom.A && isTeaser(n) {
		return true
	}
	if furnitureRe.MatchString(attr(n, "class")) || furnitureRe.MatchString(attr(n, "id")) {
		return true
	}
	for _, c := range append(strings.Fields(attr(n, "class")), attr(n, "id")) {
		if footerRe.MatchString(c) {
			return true
		}
	}
	return false
}

// isTeaser reports whether a link is a card for another article: its picture,
// headline and an excerpt.
func isTeaser(a *html.Node) bool {
	return find(a, func(n *html.Node) bool { return strings.Contains(strings.ToLower(attr(n, "class")), "excerpt") }) != nil
}

var junkImgRe = regexp.MustCompile(`(?i)(icon|logo|btn|button|arrow|spacer|blank|loading|sprite|ico_|/share/|emoji|avatar|\.svg($|\?))`)

// imgURL picks the real source of an <img>, looking past lazy-load
// placeholders.
func imgURL(n *html.Node, base *url.URL) string {
	for _, k := range []string{"data-src", "data-original", "data-lazy-src", "data-lazy", "data-url"} {
		if v := resolve(base, attr(n, k)); v != "" {
			return v
		}
	}
	// Site builders invent their own lazy attributes (data-sd-img-src, …).
	for _, a := range n.Attr {
		if strings.HasPrefix(a.Key, "data-") && imgExtRe.MatchString(a.Val) {
			if v := resolve(base, a.Val); v != "" {
				return v
			}
		}
	}
	for _, k := range []string{"data-srcset", "srcset"} {
		if v := attr(n, k); v != "" {
			if u := resolve(base, largestSrcset(v)); u != "" {
				return u
			}
		}
	}
	return resolve(base, attr(n, "src"))
}

var imgExtRe = regexp.MustCompile(`(?i)^\S+\.(jpe?g|png|webp|gif|avif)(\?\S*)?$`)

func largestSrcset(v string) string {
	best, bestW := "", -1
	for _, part := range strings.Split(v, ",") {
		f := strings.Fields(strings.TrimSpace(part))
		if len(f) == 0 {
			continue
		}
		w := 0
		if len(f) > 1 {
			w, _ = strconv.Atoi(strings.TrimRight(f[1], "wx"))
		}
		if w > bestW {
			best, bestW = f[0], w
		}
	}
	return best
}

func tinyImg(n *html.Node) bool {
	w, _ := strconv.Atoi(attr(n, "width"))
	h, _ := strconv.Atoi(attr(n, "height"))
	return (w > 0 && w < 90) || (h > 0 && h < 90)
}

// Linearize flattens n into reading-order tokens.
func Linearize(n *html.Node, base *url.URL) []Token {
	var out []Token
	var line strings.Builder
	heading := false
	card, cards := 0, 0
	flush := func() {
		t := clean(line.String())
		if t != "" {
			out = append(out, Token{Text: t, Heading: heading, Card: card})
		}
		line.Reset()
	}
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, inHeading bool) {
		switch n.Type {
		case html.TextNode:
			if line.Len() == 0 {
				heading = inHeading
			}
			line.WriteString(n.Data)
			return
		case html.ElementNode:
			if skipTags[n.DataAtom] || isFurniture(n) {
				return
			}
			switch n.DataAtom {
			case atom.Br:
				flush()
				return
			case atom.Button:
				// A zoom button around a product picture: keep the
				// picture, drop the label ("拡大", "閉じる").
				for _, img := range findAll(n, byTag(atom.Img)) {
					if u := imgURL(img, base); u != "" && !junkImgRe.MatchString(u) && !tinyImg(img) {
						flush()
						out = append(out, Token{Img: u, Card: card})
					}
				}
				return
			case atom.Img:
				if u := imgURL(n, base); u != "" && !junkImgRe.MatchString(u) && !tinyImg(n) {
					flush()
					out = append(out, Token{Img: u, Card: card})
				}
				return
			case atom.Source:
				return
			}
		}
		isBlock := n.Type == html.ElementNode && blockTags[n.DataAtom]
		h := inHeading || (n.Type == html.ElementNode && (n.DataAtom == atom.H1 || n.DataAtom == atom.H2 ||
			n.DataAtom == atom.H3 || n.DataAtom == atom.H4 || n.DataAtom == atom.H5 || n.DataAtom == atom.H6))
		if isBlock {
			flush()
		}
		around := card
		if n.Type == html.ElementNode && n.DataAtom == atom.Li {
			cards++
			card = cards
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, h)
		}
		if isBlock {
			flush()
		}
		card = around
	}
	walk(n, false)
	flush()
	return out
}

// body returns the <body> element, or doc itself.
func body(doc *html.Node) *html.Node {
	if b := find(doc, byTag(atom.Body)); b != nil {
		return b
	}
	return doc
}
