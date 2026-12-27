package scrape

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/rei/guzi/internal/notify"
	"github.com/rei/guzi/internal/period"
	"github.com/rei/guzi/internal/store"
	"github.com/rei/guzi/internal/translate"
)

// Runner refreshes every watch.
type Runner struct {
	Store *store.Store
	F     *Fetcher
	Img   *Images
	Tr    *translate.Translator
	// Done, if set, is called after every finished refresh.
	Done func(context.Context)

	mu      sync.Mutex
	running bool
	last    Status
}

// Status describes the latest run.
type Status struct {
	Running    bool   `json:"running"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt"`
	NewThemes  int    `json:"newThemes"`
	Themes     int    `json:"themes"`
	Error      string `json:"error,omitempty"`
}

func (r *Runner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.last
	s.Running = r.running
	return s
}

// Run refreshes all watches. A run already in progress makes it a no-op. An
// interrupted run is not recorded, so the next start picks it up again.
func (r *Runner) Run(ctx context.Context) error {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return nil
	}
	r.running = true
	r.last = Status{StartedAt: time.Now().Unix()}
	r.mu.Unlock()

	st, err := r.run(ctx)
	st.FinishedAt = time.Now().Unix()
	if err != nil {
		st.Error = err.Error()
	}
	r.mu.Lock()
	r.running = false
	r.last = st
	r.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	_ = r.Store.SetMeta(ctx, "last_run", fmt.Sprint(st.FinishedAt))
	if err == nil {
		r.markSeeded(ctx)
	}
	if r.Done != nil {
		r.Done(ctx)
	}
	return err
}

func (r *Runner) run(ctx context.Context) (Status, error) {
	st := Status{StartedAt: time.Now().Unix()}
	watches, err := r.Store.FollowedWatches(ctx)
	if err != nil {
		return st, err
	}
	for _, w := range watches {
		rules := "rules:" + w.ID
		e := &env{s: r.Store, f: r.F, pre: workPrefix(w.Keywords), reread: r.Store.Meta(ctx, rules) != rulesOf(w), log: func(f string, a ...any) {
			log.Printf("[%s] "+f, append([]any{w.ID}, a...)...)
		}}
		if w.CharactersOnly {
			e.only = w.ID
			// A headline may name the character without the work. Item names
			// keep the character: they say which product is meant.
			for _, c := range w.Characters {
				w.Keywords = append(w.Keywords, c.Names...)
			}
		}
		if err := r.retouch(ctx, e, w); err != nil {
			return st, err
		}
		var cands []Candidate
		for _, src := range w.Sources {
			var cs []Candidate
			var err error
			switch src.Type {
			case "aniplex":
				cs, err = e.aniplex(ctx, w, src)
			case "prtimes":
				cs, err = e.prtimes(ctx, w, src)
			case "site":
				cs, err = e.site(ctx, w, src)
			case "news":
				cs, err = e.news(ctx, w, src, cands)
			default:
				err = fmt.Errorf("unknown source type %q", src.Type)
			}
			if err != nil {
				e.log("%s: %v", src.Type, err)
			}
			cands = append(cands, cs...)
		}
		cands = e.naming(ctx, w, cands)
		if e.reread {
			cs, err := r.readStored(ctx, e, w, cands)
			if err != nil {
				return st, err
			}
			cands = append(cands, cs...)
		}
		if err := r.completeTitles(ctx, e, w, cands); err != nil {
			return st, err
		}
		if cands, err = r.withStored(ctx, w, cands); err != nil {
			return st, err
		}
		groups := cluster(cands, w.Keywords)
		groupOf := map[string]int{}
		for i, group := range groups {
			for _, c := range group {
				groupOf[c.Key] = i
			}
		}
		for i, group := range groups {
			if ctx.Err() != nil {
				return st, ctx.Err()
			}
			var live []Candidate
			var held []*store.Theme
			for _, c := range group {
				if !c.Stub {
					live = append(live, c)
				}
				if c.Stored != nil {
					held = append(held, c.Stored)
				}
			}
			if len(live) == 0 && len(held) < 2 {
				continue // nothing re-read: the stored theme stays as it is
			}
			var t *store.Theme
			var items []store.Item
			if len(held) > 0 && len(live) < len(group) {
				t, items = r.combine(ctx, w, group, live, held, func(u string) bool {
					g, ok := groupOf[u]
					return ok && g != i
				})
			} else {
				t, items = r.build(ctx, w, live)
				if len(held) > 0 {
					t.Key = held[0].Key
				}
			}
			var absorbed []int64
			for _, h := range held {
				if h.Key != t.Key {
					absorbed = append(absorbed, h.ID)
					e.log("merged %q into %q", h.Title, t.Title)
				}
			}
			if e.reread {
				items = keepLineUp(items, held)
			}
			t.Characters = charactersIn(w, t, items, group, held)
			isNew, added, err := r.Store.SaveTheme(ctx, t, items, absorbed...)
			if err != nil {
				e.log("save %s: %v", t.Key, err)
				continue
			}
			st.Themes++
			if isNew {
				st.NewThemes++
			}
			e.log("%s %q: %d items (+%d)", map[bool]string{true: "new", false: "updated"}[isNew], t.Title, len(items), added)
			if e.reread {
				added = 0 // read better, not announced now
			}
			if added > 0 && !isNew {
				if err := r.Store.SetSeen(ctx, t.ID, false); err != nil {
					e.log("unmark %s: %v", t.Key, err)
				}
			}
			r.announce(ctx, w, t, len(items), isNew, added)
		}
		if ctx.Err() == nil && e.reread {
			_ = r.Store.SetMeta(ctx, rules, rulesOf(w))
		}
	}
	return st, nil
}

// readStored reads the pages of stored themes that no source lists any more.
// One that has lost most of its line-up is left out, so the theme stays.
func (r *Runner) readStored(ctx context.Context, e *env, w store.Watch, cands []Candidate) ([]Candidate, error) {
	themes, err := r.Store.WatchThemes(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for _, c := range cands {
		listed[c.Key] = true
	}
	var out []Candidate
	for _, t := range themes {
		label := ""
		for _, l := range t.Sources {
			if l.URL == t.Key {
				label = l.Label
			}
		}
		// Official sites are read by rules of their own.
		if listed[t.Key] || label == "" || label == "官网" || t.Kind == "official" {
			continue
		}
		doc, final, err := e.f.HTML(ctx, t.Key)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			e.log("stored %s: %v", t.Key, err)
			continue
		}
		p := ExtractPage(doc, final, e.pre)
		if len(p.Items) == 0 || len(p.Items)*2 < len(t.Items) {
			continue
		}
		p.URL, p.Title = t.Key, t.Title
		out = append(out, Candidate{Key: t.Key, Label: label, Rank: rankOf(label), Title: t.Title, Date: t.Announced, Pages: []Page{p}})
	}
	return out, nil
}

// keepLineUp prefers the stored line-up of an older announcement when its page
// has since lost most of it.
func keepLineUp(items []store.Item, held []*store.Theme) []store.Item {
	for _, h := range held {
		if pastRefresh(h.Announced) && len(items)*2 < len(h.Items) {
			items = h.Items
		}
	}
	return items
}

// retouch brings the stored themes of a watch in line with the current rules:
// those made from a shop's listing go, as do item names that are not goods,
// Chinese names follow the glossary, and characters are looked for.
// Announcements past their refresh window are not read again, so corrections
// reach them here.
func (r *Runner) retouch(ctx context.Context, e *env, w store.Watch) error {
	themes, err := r.Store.WatchThemes(ctx, w.ID)
	if err != nil {
		return err
	}
	for _, t := range themes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if listingRe.MatchString(t.Title) {
			gone, err := r.Store.DropTheme(ctx, t.ID)
			if err != nil {
				return err
			}
			if gone {
				_ = r.Store.SetPage(ctx, t.Key, "skip")
				e.log("removed %q: a shop's listing", t.Title)
				continue
			}
		}
		var items []store.Item
		changed := false
		for _, it := range t.Items {
			if notNameRe.MatchString(it.Name) {
				e.log("dropped item %q from %q", it.Name, t.Title)
				changed = true
				continue
			}
			if zh := r.Tr.ZH(ctx, it.Name); zh != it.NameZh {
				it.NameZh, changed = zh, true
			}
			items = append(items, it)
		}
		cast := []string{}
		for _, who := range w.Characters {
			if slices.Contains(t.Characters, who.ID) || mentionsStored(&t, t.Items, who) {
				cast = append(cast, who.ID)
			}
		}
		if !slices.Equal(cast, t.Characters) {
			if err := r.Store.SetCharacters(ctx, t.ID, cast); err != nil {
				return err
			}
		}
		if !changed {
			continue
		}
		if err := r.Store.SetItems(ctx, t.ID, items); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) announce(ctx context.Context, w store.Watch, t *store.Theme, n int, isNew bool, added int) {
	set := r.Store.Settings(ctx)
	ntfy := notify.New(set.Ntfy.Server, set.Ntfy.Topic, set.Ntfy.Token)
	if !ntfy.Enabled() {
		return
	}
	// The first run of a watch would announce its whole history.
	if r.Store.Meta(ctx, "seeded:"+w.ID) == "" {
		return
	}
	m, ok := announcement(w, t, n, isNew, added)
	if !ok {
		return
	}
	if set.SiteURL != "" {
		m.URL = fmt.Sprintf("%s/#/t/%d", set.SiteURL, t.ID)
	}
	if err := ntfy.Send(ctx, m); err != nil {
		log.Printf("ntfy: %v", err)
	}
}

// announcement words the notification of a theme that is new or has grown by
// added items. Anything else is not worth one.
func announcement(w store.Watch, t *store.Theme, n int, isNew bool, added int) (notify.Message, bool) {
	var m notify.Message
	name := cmp.Or(w.NameZh, w.Name)
	switch {
	case isNew:
		m.Event = fmt.Sprintf("%s 新周边 %d 件", name, n)
	case added > 0:
		m.Event = fmt.Sprintf("%s 新增品项 %d 件", name, added)
	default:
		return m, false
	}
	m.Lines = []string{t.Title, kindLabels[t.Kind]}
	if when := dates(t); when != "" {
		m.Lines = append(m.Lines, when)
	}
	return m, true
}

// dates words the period of a theme in brief, in the format of the site.
func dates(t *store.Theme) string {
	starts, ends := period.Parse(t.Period, cmp.Or(t.Announced, time.Now().Format("2006-01-02")))
	starts, ends = strings.ReplaceAll(starts, "-", "."), strings.ReplaceAll(ends, "-", ".")
	switch {
	case starts != "" && ends != "" && starts != ends:
		return starts + " – " + ends
	case starts != "" && ends != "":
		return starts
	case starts != "":
		return starts + " 开始"
	case ends != "":
		return ends + " 结束"
	}
	return ""
}

// markSeeded records that a watch's history is in, so later finds are news.
func (r *Runner) markSeeded(ctx context.Context) {
	ws, _ := r.Store.FollowedWatches(ctx)
	for _, w := range ws {
		if r.Store.Meta(ctx, "seeded:"+w.ID) == "" {
			_ = r.Store.SetMeta(ctx, "seeded:"+w.ID, fmt.Sprint(time.Now().Unix()))
		}
	}
}

// KindLabel names a kind of theme as the site does.
func KindLabel(kind string) string { return cmp.Or(kindLabels[kind], kindLabels["goods"]) }

var kindLabels = map[string]string{
	"official": "官方周边",
	"popup":    "快闪店",
	"collab":   "联动",
	"prize":    "景品",
	"kuji":     "抽赏",
	"cafe":     "餐饮联动",
	"ticket":   "预售特典",
	"novelty":  "入场特典",
	"music":    "音像",
	"shop":     "发售",
	"goods":    "周边",
}

var kindRules = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"novelty", regexp.MustCompile(`入場者特典|来場者特典|入場特典|入プレ`)},
	{"popup", regexp.MustCompile(`(?i)POP ?UP|ポップアップ|期間限定ショップ|期間限定ストア`)},
	{"prize", regexp.MustCompile(`(^|[^サ])プライズ|景品|クレーンゲーム`)},
	{"kuji", regexp.MustCompile(`くじ`)},
	{"cafe", regexp.MustCompile(`(?i)カフェ|CAFE|飲食|フード|コラボドリンク|ドリンク特典|焼き|夜食|メニュー|出前`)},
	{"ticket", regexp.MustCompile(`ムビチケ|前売券|入場者特典`)},
	{"music", regexp.MustCompile(`(?i)Soundtrack|サウンドトラック|主題歌|Blu-ray|DVD`)},
	{"collab", regexp.MustCompile(`タイアップ|コラボ|×|✕`)},
	{"shop", regexp.MustCompile(`発売|販売|受注|予約|通販`)},
}

func classify(texts ...string) string {
	for _, s := range texts {
		for _, rule := range kindRules {
			if rule.re.MatchString(s) {
				return rule.kind
			}
		}
	}
	return "goods"
}

// --- merging announcements of one campaign ---

var (
	asciiTokRe = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9.&'-]*[A-Za-z0-9]`)
	quoteRe    = regexp.MustCompile(`[「『]([^」』]{2,30})[」』]`)
)

var stopTokens = map[string]bool{
	"POP": true, "UP": true, "SHOP": true, "STORE": true, "CAFE": true, "THE": true, "AND": true,
	"IN": true, "OF": true, "ON": true, "AT": true, "BY": true, "FOR": true, "WITH": true, "TO": true, "FROM": true,
	"VER": true, "NEW": true, "POPUP": true, "POPUPSHOP": true, "POPUPSTORE": true, "TYPE-MOON": true, "UFOTABLE": true, "ANIPLEX": true, "VOL": true,
	"キャンペーン": true, "コラボ": true, "コラボレーション": true, "タイアップ": true, "アニメーション": true,
	"グッズ": true, "ショップ": true, "ストア": true, "ポップアップ": true, "プライズ": true, "フェア": true,
	"イベント": true, "オンライン": true, "ノベルティ": true, "イラスト": true, "ビジュアル": true,
	"スペシャル": true, "オリジナル": true, "カフェ": true, "メニュー": true, "プレゼント": true,
	"キャラクター": true, "シリーズ": true, "ラインナップ": true, "ムビチケ": true, "アクリル": true,
	"スタンド": true, "キーホルダー": true, "ドリンク": true, "フード": true, "バンドル": true,
	"アニメ": true, "ストアー": true, "オープン": true, "スタート": true, "セット": true, "ポップ": true,
	// kanji words every announcement uses
	"劇場": true, "劇場版": true, "公開": true, "記念": true, "開催": true, "決定": true, "発売": true,
	"販売": true, "予約": true, "限定": true, "新作": true, "最新": true, "本日": true, "全国": true,
	"店舗": true, "商品": true, "情報": true, "解禁": true, "登場": true, "実施": true, "期間": true,
	"映画": true, "作品": true, "新規": true, "公式": true, "原作": true, "特別": true, "連続": true,
	"順次": true, "発表": true, "受付": true, "開始": true, "予定": true, "対象": true, "購入": true,
	"先行": true, "一般": true, "上映": true, "描": true, "特典": true, "第": true, "弾": true,
	"大": true, "景品": true, "抽選": true, "応募": true, "配布": true, "注文": true, "回数": true,
	"アイテム": true, "多数": true, "受注": true, "中": true, "後": true, "通販": true, "先着": true,
	"応": true, "当": true, "公開記念": true, "公開直前": true, "大人気": true, "人気": true,
}

// tokens returns the distinctive words of a title: partner names, quoted
// names, katakana brand words. The work's own name is left out, since every
// title carries it.
func tokens(title string, keywords []string) map[string]bool {
	for _, k := range keywords {
		title = strings.ReplaceAll(title, k, " ")
	}
	// Parts of the work's title tell nothing apart: 巨人 in 進撃の巨人.
	work := strings.ToUpper(strings.Join(keywords, "\n"))
	out := map[string]bool{}
	add := func(s string) {
		s = strings.ToUpper(strings.TrimSpace(s))
		if s != "" && !plainWord(s) && !strings.Contains(work, s) {
			out[s] = true
		}
	}
	for _, m := range asciiTokRe.FindAllString(title, -1) {
		if len(m) >= 2 && !isDigits(m) {
			add(m)
		}
	}
	// Katakana words of three or more, kanji words of two or more
	// (出前館, 新宿, 入場者特典): partner and place names.
	var run []rune
	kanji := false
	flush := func() {
		if (!kanji && len(run) >= 3) || (kanji && len(run) >= 2) {
			add(string(run))
		}
		run = run[:0]
	}
	for _, r := range title {
		isKata := unicode.Is(unicode.Katakana, r) || r == 'ー'
		isHan := unicode.Is(unicode.Han, r) || r == '々'
		switch {
		case isKata && (kanji || len(run) == 0):
			flush()
			kanji = false
			run = append(run, r)
		case isKata:
			run = append(run, r)
		case isHan && (!kanji || len(run) == 0):
			flush()
			kanji = true
			run = append(run, r)
		case isHan:
			run = append(run, r)
		default:
			flush()
		}
	}
	flush()
	for _, m := range quoteRe.FindAllStringSubmatch(title, -1) {
		if q := strings.TrimSpace(m[1]); len([]rune(q)) >= 2 && !strings.ContainsAny(q, "『「") {
			add(q)
		}
	}
	return out
}

// plainWord reports whether a word is made up of words every announcement
// uses: 開催決定 is 開催 and 決定.
func plainWord(s string) bool {
	if stopTokens[s] {
		return true
	}
	for i := range s {
		if i > 0 && stopTokens[s[:i]] && plainWord(s[i:]) {
			return true
		}
	}
	return false
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func daysApart(a, b string) float64 {
	ta, err1 := time.Parse("2006-01-02", a)
	tb, err2 := time.Parse("2006-01-02", b)
	if err1 != nil || err2 != nil {
		return 0
	}
	return math.Abs(ta.Sub(tb).Hours() / 24)
}

func sharesLink(a, b Candidate) bool {
	urls := map[string]bool{}
	for _, p := range a.Pages {
		urls[p.URL] = true
	}
	for _, p := range b.Pages {
		if urls[p.URL] {
			return true
		}
	}
	return false
}

// enrich fills an item's missing price, variant count, specs and picture
// from the same product on another page of the theme: a news write-up may
// list more products, the press release their prices.
func enrich(best *Page, pages []Page) {
	items := best.Items
	for i := range items {
		a := norm(rankRe.ReplaceAllString(variantsRe.ReplaceAllString(items[i].Name, ""), ""))
		if len([]rune(a)) < 4 {
			continue
		}
		for _, p := range pages {
			if p.URL == best.URL {
				continue // siblings on one page are different products
			}
			for _, o := range p.Items {
				b := norm(rankRe.ReplaceAllString(variantsRe.ReplaceAllString(o.Name, ""), ""))
				if b == "" || !(strings.HasPrefix(a, b) || strings.HasPrefix(b, a)) {
					continue
				}
				if items[i].Price == "" {
					items[i].Price = o.Price
				}
				if items[i].Variants == "" {
					items[i].Variants = o.Variants
				}
				if items[i].Spec == "" {
					items[i].Spec = o.Spec
				}
				if len(items[i].Images) == 0 {
					items[i].Images = o.Images
				}
			}
		}
	}
}

var (
	adImgRe = regexp.MustCompile(`(?i)app-?banner|/bnr/|/banners?/|anisto|footer|sidebar|default|noimage|no_image|og1500|ogp?\.(png|jpe?g)`)
	// WordPress thumbnail sizes up to 320px wide: related-article cards.
	thumbImgRe = regexp.MustCompile(`-([0-9]{2,3})x[0-9]{2,3}\.(jpe?g|png|webp)`)
)

// usableImg reports whether a picture can stand for a theme: not an ad,
// not a related article's thumbnail.
func usableImg(u string) bool {
	if adImgRe.MatchString(u) {
		return false
	}
	if m := thumbImgRe.FindStringSubmatch(u); m != nil {
		if w, _ := strconv.Atoi(m[1]); w <= 320 {
			return false
		}
	}
	return true
}

func firstUsable(imgs []string) string {
	for _, u := range imgs {
		if usableImg(u) {
			return u
		}
	}
	return ""
}

func hostLabel(u string) string {
	pu, err := url.Parse(u)
	if err != nil {
		return u
	}
	return strings.TrimPrefix(pu.Hostname(), "www.")
}

// galleryMax caps the pictures kept for a theme besides those of its items.
const galleryMax = 30

// build turns a group of announcements into a theme with local images and
// translated item names.
func (r *Runner) build(ctx context.Context, w store.Watch, group []Candidate) (*store.Theme, []store.Item) {
	primary := group[0]
	t := &store.Theme{WatchID: w.ID, Key: primary.Key, Title: primary.Title, Announced: primary.Date}

	// Items come from the single page listing the most of them; merging lists
	// from different pages would duplicate products spelled two ways. A news
	// site's own product box does not count towards the length.
	var best *Page
	bestLen := -1
	var pages []Page
	ownSite := map[string]bool{} // pages of the work's own site
	for _, c := range group {
		for i := range c.Pages {
			if n := len(c.Pages[i].Items) - c.box; len(c.Pages[i].Items) > 0 && n > bestLen {
				best, bestLen = &c.Pages[i], n
			}
		}
		t.Sources = append(t.Sources, store.Link{Label: c.Label, URL: c.Key})
		for i, p := range c.Pages {
			pages = append(pages, p)
			if i == 0 && c.Label == "官网" {
				ownSite[p.URL] = true
			}
			if i > 0 {
				t.Sources = append(t.Sources, store.Link{Label: hostLabel(p.URL), URL: p.URL})
			}
		}
		t.Announced = earlier(t.Announced, c.Date)
	}

	var periods []string
	for _, p := range pages {
		periods = append(periods, p.Period)
		if t.Venue == "" {
			t.Venue = p.Venue
		}
		if t.Summary == "" {
			t.Summary = p.Summary
		}
	}
	t.Period = pickPeriod(openingDay(group), periods...)
	t.Kind = primary.Kind
	if t.Kind == "" {
		t.Kind = classify(primary.Title, t.Summary)
	}

	if len(pages) > 0 && len(pages[0].Items) == 0 {
		// The headline names a product that no page lists.
		if name := headlineProduct(primary.Title, w.Keywords); name != "" && (best == nil || !lists(best.Items, name)) {
			p := pages[0]
			it := RawItem{Name: name, Price: p.Price}
			if u := firstUsable(p.Images); u != "" {
				it.Images = []string{u}
			}
			if best != nil {
				p = *best
			}
			p.Items = append([]RawItem{it}, p.Items...)
			best = &p
		}
	}

	used := map[string]bool{}
	var items []store.Item
	if best != nil {
		enrich(best, pages)
		for _, ri := range best.Items {
			it := store.Item{Name: ri.Name, Price: ri.Price, Variants: ri.Variants, Spec: ri.Spec, Src: ri.Src}
			for _, u := range ri.Images {
				used[u] = true
				if f := r.Img.Local(ctx, u, best.URL); f != "" {
					it.Images = append(it.Images, f)
				}
			}
			it.NameZh = r.Tr.ZH(ctx, it.Name)
			items = append(items, it)
		}
	}

	// Cover. An official site's share image is the same for every page, so
	// its article's own first picture is used; elsewhere the share image is
	// the article's header picture, while the first picture on the page may
	// be the outlet's own banner.
	var coverURL, coverRef string
	for _, p := range pages {
		pick := ""
		if ownSite[p.URL] {
			pick = firstUsable(p.Images)
		} else if p.Cover != "" && !adImgRe.MatchString(p.Cover) {
			pick = p.Cover
		} else {
			pick = firstUsable(p.Images)
		}
		if pick != "" {
			coverURL, coverRef = pick, p.URL
			break
		}
	}
	if coverURL != "" {
		t.Cover = r.Img.Local(ctx, coverURL, coverRef)
	}
	if t.Cover == "" {
		for _, it := range items {
			if len(it.Images) > 0 {
				t.Cover = it.Images[0]
				break
			}
		}
	}

	// Gallery: every other picture on the announcement pages, less ads and
	// related-article thumbnails.
	seen := map[string]bool{t.Cover: true}
	for _, p := range pages {
		for _, u := range p.Images {
			if used[u] || len(t.Gallery) >= galleryMax || u == coverURL || !usableImg(u) {
				continue
			}
			if f := r.Img.Local(ctx, u, p.URL); f != "" && !seen[f] {
				seen[f] = true
				t.Gallery = append(t.Gallery, f)
			}
		}
	}
	return t, items
}
