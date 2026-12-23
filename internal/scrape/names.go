package scrape

import (
	"context"
	"strings"

	"github.com/rei/guzi/internal/store"
)

// lineUpDays is how long after its announcement a page may still gain the
// line-up that names a character. Until then it is read again.
const lineUpDays = 14

// mentioning keeps the announcements that name the character, anywhere in the
// headline, the article or the line-up. Without a character every announcement
// is kept.
func (e *env) mentioning(ctx context.Context, who *store.Character, cands []Candidate) []Candidate {
	if who == nil {
		return cands
	}
	var out []Candidate
	for _, c := range cands {
		if c.Stub || mentions(c, who) {
			out = append(out, c)
			continue
		}
		e.log("left out, does not name the character: %q", c.Title)
		if c.Date == "" || olderThan(c.Date, lineUpDays) {
			_ = e.s.SetPage(ctx, c.Key, "skip")
		}
	}
	return out
}

func mentions(c Candidate, who *store.Character) bool {
	if containsAny(c.Title, who.Names) {
		return true
	}
	for _, p := range c.Pages {
		for _, it := range p.Items {
			if containsAny(it.Name+"\n"+it.Variants+"\n"+it.Spec, who.Names) {
				return true
			}
		}
		lines := strings.Split(p.Text, "\n")
		for i, l := range lines {
			if !containsAny(l, who.Names) {
				continue
			}
			if v := who.Voice; v != "" && (strings.Contains(l, v) || i+1 < len(lines) && strings.Contains(lines[i+1], v)) {
				continue // the cast
			}
			return true
		}
	}
	return false
}
