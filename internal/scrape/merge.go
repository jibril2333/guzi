package scrape

import (
	"context"
	"maps"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	unorm "golang.org/x/text/unicode/norm"

	days "github.com/rei/guzi/internal/period"
	"github.com/rei/guzi/internal/store"
)

// Merging announcements of one campaign.
//
// A campaign is announced more than once: the official notice, the partner's
// press release, news write-ups, and weeks later the full line-up or "on sale
// today". Two kinds of evidence put announcements together:
//
//   - The same event: the same lottery by name, the same kind of event opening
//     on the same day, the same line-up, the same new artwork. This holds
//     between any two announcements, whoever published them, and may be months
//     old.
//   - A shared partner or place name in the titles. This is weaker, so it only
//     joins different publishers within a few weeks, and only through the
//     main announcement of a group.

// Goods first sold at a pop-up shop and offered again online a month later are
// a new chance to buy them and stay a theme of their own.
const (
	sameEventDays = 120 // same kind of event, by opening day or place
	nearDays      = 21  // same goods, shared words
	sameNewsDays  = 7   // same place, same brand
	openedDays    = 14  // an announcement comes at most this long after the opening
)

// facts are what an announcement is compared by.
type facts struct {
	toks   map[string]bool
	brands map[string]bool // the Latin names among them: "GARRACK"
	kind   string
	topic  string
	// cafeShop marks a headline that names both a café and a shop.
	cafeShop bool
	start    string   // YYYY-MM-DD the event opens or the goods go on sale
	end      string   // YYYY-MM-DD it closes
	lineup   []string // item names, a news site's own product box left out
	names    []string // the same as written on the page
	box      int      // items in that box
	venue    string
	places   map[string]bool // place names in the venue
	title    string          // folded
	kuji     map[string]bool // names of the lotteries it is about
	vers     map[string]bool // names of new artwork: "月と太陽ver."
}

// datedKinds are kinds of events of which a work has only one opening on a
// given day.
var datedKinds = map[string]bool{"popup": true, "kuji": true, "prize": true, "cafe": true, "novelty": true, "music": true}

var (
	kujiNameRe = regexp.MustCompile(`[「『“]([^「」『』“”]*くじ[^「」『』“”]*)[」』”]`)
	verRe      = regexp.MustCompile(`([^\s「」『』【】（）()!！、。・/]{2,20})\s*[vV][eE][rR]`)
	brandRe    = regexp.MustCompile(`^[A-Z][A-Z0-9.&'-]{4,}$`)
	plainVerRe = regexp.MustCompile(`着彩|線画|通常|限定|復刻`)

	titleDateRe   = regexp.MustCompile(`(?:(\d{4})年)?(\d{1,2})月(\d{1,2})日|(?:(\d{4})/)?\b(\d{1,2})/(\d{1,2})\([日月火水木金土]|本日\((?:(\d{4})/)?(\d{1,2})/(\d{1,2})\)`)
	summaryDateRe = regexp.MustCompile(`(\d{4})年(\d{1,2})月(\d{1,2})日 ?(?:\([^()]{1,5}\))? ?(?:に|より|から)?(?:発売|開催|オープン|スタート)`)
	periodDateRe  = regexp.MustCompile(`^(?:【[^】]*】|[^\d~〜-]{0,12})?(?:(\d{4})[年/.])?(\d{1,2})[月/.](\d{1,2})(?:[^\d週]|$)`)

	shopRe = regexp.MustCompile(`(?i)POP ?UP ?(SHOP|STORE|in)|ポップアップ|ショップ|ストア`)
	cafeRe = regexp.MustCompile(`(?i)カフェ|CAFE`)

	topicRules = []struct {
		topic string
		re    *regexp.Regexp
	}{
		{"kuji", regexp.MustCompile(`くじ`)},
		{"event", shopRe},
		{"cafe", cafeRe},
		{"novelty", regexp.MustCompile(`入場者特典|来場者特典|入場特典|週目特典`)},
		{"figure", regexp.MustCompile(`フィギュア`)},
	}
)

// topicOf names what a headline is about when it says so outright. A figure
// and a pop-up shop that share a word are still two announcements.
func topicOf(title string) string {
	for _, r := range topicRules {
		if r.re.MatchString(title) {
			return r.topic
		}
	}
	return ""
}

// otherTopic reports whether two headlines say outright that they are about
// different things. A café that also sells goods goes with either.
func otherTopic(a, b facts) bool {
	if a.topic == "" || b.topic == "" || a.topic == b.topic {
		return false
	}
	event := func(f facts) bool { return f.topic == "event" || f.topic == "cafe" }
	return !(event(a) && event(b) && (a.cafeShop || b.cafeShop))
}

// startDate reads the opening day from the headline, or else from the period.
// Dates without a year take the one that fits the announcement.
func startDate(title, period, announced string) string {
	title = unorm.NFKC.String(title)
	if m := titleDateRe.FindStringSubmatch(title); m != nil {
		for i := 1; i < len(m); i += 3 {
			if m[i+1] != "" {
				return withYear(m[i], m[i+1], m[i+2], announced)
			}
		}
	}
	period = strings.ReplaceAll(unorm.NFKC.String(period), " ", "")
	if m := periodDateRe.FindStringSubmatch(period); m != nil {
		return withYear(m[1], m[2], m[3], announced)
	}
	return ""
}

// summaryDate reads the day a summary says the goods go on sale or the event
// opens, when it names just one.
func summaryDate(summary string) string {
	day := ""
	for _, m := range summaryDateRe.FindAllStringSubmatch(unorm.NFKC.String(summary), -1) {
		d := validDate(m[1], pad(m[2]), pad(m[3]))
		if day != "" && d != day {
			return ""
		}
		day = d
	}
	return day
}

func withYear(y, m, d, announced string) string {
	if y != "" {
		return validDate(y, pad(m), pad(d))
	}
	a, err := time.Parse("2006-01-02", announced)
	if err != nil {
		return ""
	}
	for _, year := range []int{a.Year() - 1, a.Year(), a.Year() + 1} {
		s := validDate(strconv.Itoa(year), pad(m), pad(d))
		if t, err := time.Parse("2006-01-02", s); err == nil && !t.Before(a.AddDate(0, 0, -45)) {
			return s
		}
	}
	return ""
}

// itemKey folds an item name for comparing line-ups: counts and packaging
// notes differ between a press release and its write-ups.
func itemKey(s string) string {
	s = bracketRe.ReplaceAllString(unorm.NFKC.String(s), "")
	return norm(detailRe.ReplaceAllString(s, ""))
}

var bracketRe = regexp.MustCompile(`\([^()]*\)|【[^】]*】|\[[^\]]*\]`)

func factsOf(c Candidate, keywords []string) facts {
	var summary, period, venue string
	var names []string
	longest := 0
	for _, p := range c.Pages {
		if summary == "" {
			summary = p.Summary
		}
		if period == "" {
			period = p.Period
		}
		if venue == "" {
			venue = p.Venue
		}
		if len(p.Items) > longest {
			longest, names = len(p.Items), names[:0]
			for _, it := range p.Items {
				names = append(names, it.Name)
			}
		}
	}
	if s := c.Stored; s != nil && len(c.Pages) == 0 {
		summary, period, venue = s.Summary, s.Period, s.Venue
		for _, it := range s.Items {
			names = append(names, it.Name)
		}
	}
	f := facts{
		toks: tokens(c.Title, keywords), topic: topicOf(c.Title), cafeShop: shopRe.MatchString(c.Title) && cafeRe.MatchString(c.Title), start: startDate(c.Title, period, c.Date),
		kind: c.Kind, venue: norm(venue), places: tokens(venue, nil), title: norm(c.Title), kuji: map[string]bool{}, vers: map[string]bool{},
	}
	f.brands = map[string]bool{}
	for t := range f.toks {
		if brandRe.MatchString(t) {
			f.brands[t] = true
		}
	}
	if f.start == "" {
		f.start = summaryDate(summary)
	}
	if f.start != "" && f.start < c.Date && daysApart(f.start, c.Date) > openedDays {
		f.start = "" // the date of something else on the page
	}
	if first, last := days.Parse(period, c.Date); first != "" && first == f.start {
		f.end = last
	}
	if f.kind == "" {
		f.kind = classify(c.Title, summary)
	}
	for _, m := range kujiNameRe.FindAllStringSubmatch(c.Title+"\n"+summary, -1) {
		if n := norm(m[1]); utf8.RuneCountInString(n) >= 8 && !strings.Contains(n, "online") && !strings.Contains(n, "オンライン") {
			f.kuji[n] = true
		}
	}
	for _, m := range verRe.FindAllStringSubmatch(unorm.NFKC.String(c.Title), -1) {
		f.addVer(m[1])
	}
	for _, n := range names {
		f.lineup, f.names = append(f.lineup, itemKey(n)), append(f.names, n)
	}
	return f
}

func (f *facts) addVer(s string) {
	if v := norm(s); utf8.RuneCountInString(v) >= 3 && !plainVerRe.MatchString(v) {
		f.vers[v] = true
	}
}

// lineupVers adds the artwork named by two or more of the goods.
func (f *facts) lineupVers() {
	n := map[string]int{}
	for _, it := range f.names[:len(f.lineup)] {
		for _, m := range verRe.FindAllStringSubmatch(unorm.NFKC.String(it), -1) {
			if n[m[1]]++; n[m[1]] == 2 {
				f.addVer(m[1])
			}
		}
	}
}

// dropBoxes removes a news site's own product box, which closes every article
// about a title, from the line-ups: items that end three or more line-ups of
// one site in the same order.
func dropBoxes(cands []Candidate, fs []facts) {
	seen := map[string]int{}
	tail := func(i, n int) string {
		l := fs[i].lineup
		return cands[i].Label + "\n" + strings.Join(l[len(l)-n:], "\n")
	}
	const longestBox = 12
	for i := range fs {
		for n := 2; n <= len(fs[i].lineup) && n <= longestBox; n++ {
			seen[tail(i, n)]++
		}
	}
	cut := make([]int, len(fs))
	for i := range fs {
		for n := 2; n <= len(fs[i].lineup) && n <= longestBox; n++ {
			if seen[tail(i, n)] >= 3 {
				cut[i] = n
			}
		}
	}
	for i := range fs {
		fs[i].lineup, fs[i].box = fs[i].lineup[:len(fs[i].lineup)-cut[i]], cut[i]
		fs[i].lineupVers()
	}
}

// shared counts the names two line-ups have in common, and the length of the
// shorter one.
func shared(a, b []string) (n, shorter int) {
	in := map[string]bool{}
	for _, x := range a {
		in[x] = true
	}
	other := map[string]bool{}
	for _, x := range b {
		if x != "" && in[x] && !other[x] {
			n++
		}
		other[x] = true
	}
	return n, min(len(in), len(other))
}

// sameArt reports whether two announcements carry the same new artwork, by
// its "ver." name or by that name in the other's headline.
func sameArt(a, b facts) bool {
	if intersects(a.vers, b.vers) {
		return true
	}
	for v := range a.vers {
		if utf8.RuneCountInString(v) >= 4 && strings.Contains(b.title, v) {
			return true
		}
	}
	for v := range b.vers {
		if utf8.RuneCountInString(v) >= 4 && strings.Contains(a.title, v) {
			return true
		}
	}
	return false
}

func intersects(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// sameCampaign reports whether two announcements are about the same event,
// and why.
func sameCampaign(a, b Candidate, fa, fb facts, common map[string]int) string {
	if a.Kind == "official" || b.Kind == "official" {
		return ""
	}
	apart := daysApart(a.Date, b.Date)
	words := 0
	for t := range fa.toks {
		if fb.toks[t] && common[t] <= 3 && !fa.vers[norm(t)] && !fb.vers[norm(t)] {
			words++
		}
	}
	sameKind := fa.kind == fb.kind && datedKinds[fa.kind]
	// Two shops, or two lotteries, may open on one day.
	elsewhere := len(fa.kuji) > 0 && len(fb.kuji) > 0 || len(fa.places) > 0 && len(fb.places) > 0 && !intersects(fa.places, fb.places)
	art := sameArt(fa, fb)
	switch {
	case intersects(fa.kuji, fb.kuji):
		return "lottery"
	case art && sameKind && words > 0 && apart <= sameEventDays:
		return "artwork and place"
	case fa.start != "" && fb.start != "" && fa.start != fb.start:
		return ""
	case otherTopic(fa, fb):
		return ""
	}
	same, shorter := shared(fa.lineup, fb.lineup)
	if a.Label == b.Label && shorter >= 3 && same*3 < shorter {
		return "" // a second release with goods of its own
	}
	if fa.start != "" && fa.start == fb.start && fa.end != "" && fa.end == fb.end && words > 0 && !elsewhere && apart <= sameEventDays {
		return "days"
	}
	switch {
	case fa.start != "" && fa.start == fb.start && (sameKind && !elsewhere || words >= 2) && apart <= sameEventDays:
		return "opening day"
	case same >= 3 && same*5 >= shorter*3 && apart <= nearDays:
		return "goods"
	case art && apart <= nearDays:
		return "artwork"
	case a.Label != b.Label && fa.venue != "" && fa.venue == fb.venue && utf8.RuneCountInString(fa.venue) >= 6 && apart <= sameNewsDays:
		return "place"
	case a.Label == b.Label && words >= 2 && len(fa.brands) > 0 && maps.Equal(fa.brands, fb.brands) && apart <= sameNewsDays:
		return "headline"
	}
	return ""
}

// completeTitles replaces the headlines PR TIMES cut short in its search
// results with the full ones. A full headline can show that the release was
// about a discount; its theme is removed.
func (r *Runner) completeTitles(ctx context.Context, e *env, w store.Watch, cands []Candidate) error {
	read := map[string]bool{}
	for _, c := range cands {
		if !c.Stub {
			read[c.Key] = true // rewritten with its full title in this run
		}
	}
	themes, err := r.Store.WatchThemes(ctx, w.ID)
	if err != nil {
		return err
	}
	for _, t := range themes {
		if !strings.HasSuffix(t.Title, "…") {
			continue
		}
		for _, l := range t.Sources {
			if l.Label != "PR TIMES" {
				continue
			}
			if read[l.URL] {
				break
			}
			doc, _, err := e.f.HTML(ctx, l.URL)
			if err != nil {
				e.log("title %s: %v", l.URL, err)
				break
			}
			full := fullTitle(t.Title, meta(doc, "og:title"))
			if isSale(full) {
				gone, err := r.Store.DropTheme(ctx, t.ID)
				if err != nil {
					return err
				}
				if gone {
					_ = r.Store.SetPage(ctx, l.URL, "skip")
					e.log("removed %q: a discount", full)
				}
			} else if full != t.Title {
				if err := r.Store.SetTitle(ctx, t.ID, full); err != nil {
					return err
				}
			}
			break
		}
	}
	return ctx.Err()
}

// fullTitle returns the headline a truncated one was cut from, if page is it.
func fullTitle(cut, page string) string {
	page = clean(page)
	if strings.HasSuffix(cut, "…") && strings.HasPrefix(norm(page), norm(strings.TrimSuffix(cut, "…"))) {
		return page
	}
	return cut
}

// rankOf is the rank of a stored source by its label.
func rankOf(label string) int {
	switch label {
	case "官网":
		return 1
	case "PR TIMES":
		return 2
	}
	return 3
}

// withStored adds what is already stored to the announcements found in a run,
// so new ones are compared with all of it: themes no source lists any more,
// and announcements merged into a theme that have dropped off their list.
func (r *Runner) withStored(ctx context.Context, w store.Watch, cands []Candidate) ([]Candidate, error) {
	themes, err := r.Store.WatchThemes(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	for i, c := range cands {
		if _, ok := at[c.Key]; !ok {
			at[c.Key] = i
		}
	}
	for i := range themes {
		t := &themes[i]
		if j, ok := at[t.Key]; ok {
			cands[j].Stored = t
			cands[j].Title = fullTitle(cands[j].Title, t.Title)
			continue
		}
		c := Candidate{Key: t.Key, Label: hostLabel(t.Key), Title: t.Title, Date: t.Announced, Stub: true, Stored: t}
		for _, l := range t.Sources {
			if l.URL == t.Key {
				c.Label = l.Label
			}
		}
		if t.Kind == "official" {
			c.Kind = t.Kind
		}
		c.Rank = rankOf(c.Label)
		at[t.Key] = len(cands)
		cands = append(cands, c)
	}
	for i := range themes {
		t := &themes[i]
		for _, l := range t.Sources {
			if l.URL == t.Key {
				continue
			}
			j, ok := at[l.URL]
			if !ok {
				if status, _, known := r.Store.PageStatus(ctx, l.URL); !known || status != "theme" {
					continue // a partner's page, not an announcement
				}
				j = len(cands)
				at[l.URL] = j
				cands = append(cands, Candidate{Key: l.URL, Label: l.Label, Rank: rankOf(l.Label), Title: t.Title, Date: t.Announced, Stub: true, echo: true})
			}
			// Two pages that were both read again are compared afresh. One
			// that was not stays where it is.
			if cands[j].Stub || cands[at[t.Key]].Stub {
				cands[j].With = t.Key
			}
		}
	}
	return cands, nil
}

// ownWords is the number of headlines a word may be in and still name one
// campaign. Beyond it, it is the work's own: the subtitle of its new film.
const ownWords = 8

// cluster groups announcements of one campaign. The first of each group is
// its main announcement: the official one if there is one, then the press
// release, then news.
func cluster(cands []Candidate, keywords []string) [][]Candidate {
	fs := make([]facts, len(cands))
	official := map[string]int{}
	common := map[string]int{}
	at := map[string]int{}
	for i, c := range cands {
		fs[i] = factsOf(c, keywords)
		at[c.Key] = i
		if c.echo {
			continue
		}
		for t := range fs[i].toks {
			common[t]++
			if c.Label == "官网" {
				official[t]++
			}
		}
	}
	dropBoxes(cands, fs)

	// Same event: joins any two.
	root := make([]int, len(cands))
	for i := range root {
		root[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if root[i] != i {
			root[i] = find(root[i])
		}
		return root[i]
	}
	for i := range cands {
		if j, ok := at[cands[i].With]; ok && cands[i].With != "" {
			root[find(i)] = find(j)
		}
		for j := 0; j < i; j++ {
			if canonicalURL(cands[i].Key) == canonicalURL(cands[j].Key) || sameCampaign(cands[i], cands[j], fs[i], fs[j], common) != "" {
				root[find(i)] = find(j)
			}
		}
	}

	// Best source first, and of one source the announcement with a line-up.
	order := make([]int, len(cands))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		i, j := order[a], order[b]
		if cands[i].Rank != cands[j].Rank {
			return cands[i].Rank < cands[j].Rank
		}
		return len(fs[i].lineup) > 0 && len(fs[j].lineup) == 0
	})
	var sets [][]int
	setOf := map[int]int{}
	for _, i := range order {
		k, ok := setOf[find(i)]
		if !ok {
			k = len(sets)
			setOf[find(i)] = k
			sets = append(sets, nil)
		}
		sets[k] = append(sets[k], i)
	}

	// Shared words: joins a set to a better-ranked one, or else to an earlier
	// one of its own rank, through the main announcement of each, so one
	// shared word (a character name in two write-ups) cannot chain unrelated
	// campaigns together. The best matches are made first, one announcement
	// per publisher. Words in two or more official titles, or in many
	// headlines, are the work's own vocabulary and do not count.
	score := func(i, p int) int {
		c, m := cands[i], cands[p]
		switch {
		case c.Kind == "official" || m.Kind == "official", daysApart(c.Date, m.Date) > nearDays:
			return 0
		case c.Stored != nil && m.Stored != nil:
			return 0 // already told apart
		case otherTopic(fs[i], fs[p]):
			return 0
		}
		n := 0
		if sharesLink(c, m) {
			n += 2
		}
		for t := range fs[i].toks {
			if hasWord(fs[p].toks, t) && official[t] < 2 && common[t] <= ownWords {
				n++
			}
		}
		return n
	}
	type match struct{ set, host, score int }
	joined := make([]int, len(sets)) // the set each one has joined, or itself
	labels := make([]map[string]bool, len(sets))
	hosts := make([]bool, len(sets))
	for k, set := range sets {
		joined[k] = k
		labels[k] = map[string]bool{}
		for _, m := range set {
			labels[k][cands[m].Label] = true
		}
	}
	rank := func(k int) int { return cands[sets[k][0]].Rank }
	for from := 0; from < len(sets); {
		to := from
		for to < len(sets) && rank(to) == rank(from) {
			to++
		}
		// A better-ranked set comes first unless one of the same rank matches
		// better; what is left then takes the better-ranked one after all.
		var better, waiting, equal []match
		for k := from; k < to; k++ {
			best := 0
			for h := from; h < to; h++ {
				if h == k {
					continue
				}
				n := score(sets[k][0], sets[h][0])
				best = max(best, n)
				if h < k && n > 0 {
					equal = append(equal, match{k, h, n})
				}
			}
			for h := 0; h < from; h++ {
				if n := score(sets[k][0], sets[h][0]); n >= max(best, 1) {
					better = append(better, match{k, h, n})
				} else if n > 0 {
					waiting = append(waiting, match{k, h, n})
				}
			}
		}
		for _, ms := range [][]match{better, equal, waiting} {
			sort.SliceStable(ms, func(a, b int) bool { return ms[a].score > ms[b].score })
			for _, m := range ms {
				if joined[m.set] != m.set || joined[m.host] != m.host || hosts[m.set] || labels[m.host][cands[sets[m.set][0]].Label] {
					continue
				}
				joined[m.set], hosts[m.host] = m.host, true
				for l := range labels[m.set] {
					labels[m.host][l] = true
				}
			}
		}
		from = to
	}
	groups := make([][]int, len(sets))
	for k, set := range sets {
		groups[joined[k]] = append(groups[joined[k]], set...)
	}

	out := make([][]Candidate, 0, len(groups))
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		var cs []Candidate
		for _, i := range g {
			c := cands[i]
			c.lineup, c.box = len(fs[i].lineup), fs[i].box
			cs = append(cs, c)
		}
		out = append(out, cs)
	}
	return out
}

// hasWord reports whether a title has word t, alone or as part of a longer
// one: パルコグランバザール has グランバザール.
func hasWord(toks map[string]bool, t string) bool {
	if toks[t] {
		return true
	}
	for o := range toks {
		short, long := t, o
		if len(short) > len(long) {
			short, long = long, short
		}
		if utf8.RuneCountInString(short) >= 5 && strings.Contains(long, short) {
			return true
		}
	}
	return false
}

// openingDay is the day named in the headline of a group's main announcement.
func openingDay(group []Candidate) string {
	return startDate(group[0].Title, "", group[0].Date)
}

// pickPeriod returns the first period that starts on the opening day, or
// failing that the first one given: a page can carry the dates of something
// else as well.
func pickPeriod(opening string, periods ...string) string {
	first := ""
	for _, p := range periods {
		if p == "" {
			continue
		}
		if opening != "" && startDate("", p, opening) == opening {
			return p
		}
		if first == "" {
			first = p
		}
	}
	return first
}

// combine merges a group into the themes it already has when at least one of
// its announcements was not read again. Nothing known is dropped: sources and
// pictures add up, and the longest line-up stays. A source that has moved to
// another group is left out.
func (r *Runner) combine(ctx context.Context, w store.Watch, group, live []Candidate, held []*store.Theme, moved func(string) bool) (*store.Theme, []store.Item) {
	t := *held[0]
	items, longest := t.Items, -1
	for _, c := range group {
		if c.Stored != nil && len(c.Stored.Items) > 0 && c.lineup > longest {
			items, longest = c.Stored.Items, c.lineup
		}
	}
	opening := openingDay(group)
	add := func(o *store.Theme) {
		t.Sources = mergeLinks(t.Sources, o.Sources, moved)
		t.Gallery = mergeGallery(t.Gallery, o.Gallery, t.Cover)
		t.Period = pickPeriod(opening, t.Period, o.Period)
		fill(&t.Venue, o.Venue)
		fill(&t.Summary, o.Summary)
		fill(&t.Cover, o.Cover)
		t.Announced = earlier(t.Announced, o.Announced)
	}
	if len(live) > 0 {
		nt, nitems := r.build(ctx, w, live)
		if !group[0].Stub { // the main announcement itself was read again
			old := t
			t.Title, t.Kind, t.Cover, t.Gallery = nt.Title, nt.Kind, nt.Cover, nt.Gallery
			t.Period, t.Venue, t.Summary = nt.Period, nt.Venue, nt.Summary
			t.Announced = nt.Announced
			add(&old)
		}
		add(nt)
		n := 0
		for _, c := range live {
			n = max(n, c.lineup)
		}
		if len(nitems) > 0 && (n > longest || n == longest && len(nitems) >= len(items)) {
			items = nitems
		}
	}
	for _, h := range held[1:] {
		add(h)
	}
	t.Items = nil
	return &t, items
}

func fill(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}

// earlier returns the date a theme was announced given another announcement
// of it. One from weeks before does not count: the theme would sink down the
// page just when its line-up comes out.
func earlier(date, other string) string {
	if date == "" || (other != "" && other < date && daysApart(date, other) <= nearDays) {
		return other
	}
	return date
}

func mergeLinks(a, b []store.Link, moved func(string) bool) []store.Link {
	have := map[string]bool{}
	var out []store.Link
	for _, l := range append(append([]store.Link{}, a...), b...) {
		if u := canonicalURL(l.URL); !have[u] && !moved(l.URL) {
			have[u] = true
			out = append(out, l)
		}
	}
	return out
}

func mergeGallery(a, b []string, cover string) []string {
	have := map[string]bool{cover: true}
	var out []string
	for _, f := range append(append([]string{}, a...), b...) {
		if f != "" && !have[f] && len(out) < galleryMax {
			have[f] = true
			out = append(out, f)
		}
	}
	return out
}

// canonicalURL maps the addresses one page has had to its current one: PR
// TIMES moved from prtimes.jp to prtimes.com.
func canonicalURL(u string) string {
	return strings.Replace(u, "https://prtimes.jp/", "https://prtimes.com/", 1)
}
