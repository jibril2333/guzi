package scrape

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rei/guzi/internal/store"
)

// lineUpDays is how long after its announcement a page may still gain the
// line-up that names a character. Until then it is read again.
const lineUpDays = 14

// rulesOf is the version of the rules a watch was last read by. It changes
// with the characters too: an older page has to be read again to see whether
// it names one that was added.
func rulesOf(w store.Watch) string {
	if len(w.Characters) == 0 {
		return rulesVersion
	}
	b, _ := json.Marshal([]any{w.Characters, w.CharactersOnly})
	return fmt.Sprintf("%s:%x", rulesVersion, sha256.Sum256(b))[:16]
}

// naming keeps the announcements that name a character of the watch, if it is
// followed for those alone.
func (e *env) naming(ctx context.Context, w store.Watch, cands []Candidate) []Candidate {
	if !w.CharactersOnly {
		return cands
	}
	var out []Candidate
	for _, c := range cands {
		if c.Stub || slices.ContainsFunc(w.Characters, func(who store.Character) bool { return mentions(c, who) }) {
			out = append(out, c)
			continue
		}
		e.log("left out, names no character: %q", c.Title)
		if c.Date == "" || olderThan(c.Date, lineUpDays) {
			_ = e.s.SetPage(ctx, unnamedKey(w.ID, c.Key), "unnamed")
		}
	}
	return out
}

// unnamedKey marks a page for one watch: another may well want it.
func unnamedKey(watchID, u string) string { return watchID + " " + u }

// charactersIn returns the IDs of the characters a theme names, from the pages
// read in this run and the line-up made of them. What is known of a page that
// was not read again stays.
func charactersIn(w store.Watch, t *store.Theme, items []store.Item, group []Candidate, held []*store.Theme) []string {
	partly := slices.ContainsFunc(group, func(c Candidate) bool { return c.Stub })
	out := []string{}
	for _, who := range w.Characters {
		if mentionsStored(t, items, who) ||
			slices.ContainsFunc(group, func(c Candidate) bool { return mentions(c, who) }) ||
			partly && slices.ContainsFunc(held, func(h *store.Theme) bool { return slices.Contains(h.Characters, who.ID) }) {
			out = append(out, who.ID)
		}
	}
	return out
}

func mentions(c Candidate, who store.Character) bool {
	if named(c.Title, who.Names) {
		return true
	}
	for _, p := range c.Pages {
		for _, it := range p.Items {
			if named(it.Name+"\n"+it.Variants+"\n"+it.Spec, who.Names) {
				return true
			}
		}
		if inText(p.Text, who) {
			return true
		}
	}
	return false
}

// mentionsStored does the same for what is kept of a theme.
func mentionsStored(t *store.Theme, items []store.Item, who store.Character) bool {
	return named(t.Title, who.Names) || inText(t.Summary, who) || slices.ContainsFunc(items, func(it store.Item) bool {
		return named(it.Name+"\n"+it.Variants+"\n"+it.Spec, who.Names)
	})
}

// inText looks for a character in running text, the cast left out.
func inText(text string, who store.Character) bool {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if !named(l, who.Names) {
			continue
		}
		if v := who.Voice; v != "" && (strings.Contains(l, v) || i+1 < len(lines) && strings.Contains(lines[i+1], v)) {
			continue
		}
		return true
	}
	return false
}

// named reports whether text holds one of the names as a word of its own:
// レム is not named by ハーレム, nor Emi by Emilia.
func named(text string, names []string) bool {
	for _, name := range names {
		first, size := utf8.DecodeRuneInString(name)
		last, _ := utf8.DecodeLastRuneInString(name)
		for from := 0; name != ""; {
			i := strings.Index(text[from:], name)
			if i < 0 {
				break
			}
			i += from
			before, _ := utf8.DecodeLastRuneInString(text[:i])
			after, _ := utf8.DecodeRuneInString(text[i+len(name):])
			if !sameWord(before, first) && !sameWord(last, after) {
				return true
			}
			from = i + size
		}
	}
	return false
}

// sameWord reports whether two neighbouring letters belong to one word, in the
// scripts where that can be told.
func sameWord(a, b rune) bool {
	katakana := func(r rune) bool { return r >= 'ァ' && r <= 'ヺ' || r == 'ー' }
	latin := func(r rune) bool { return unicode.Is(unicode.Latin, r) || unicode.IsDigit(r) }
	return katakana(a) && katakana(b) || latin(a) && latin(b)
}
