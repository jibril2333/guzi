package api

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/rei/guzi/internal/scrape"
	"github.com/rei/guzi/internal/store"
)

type searchView struct {
	Themes []card      `json:"themes"`
	Items  []foundItem `json:"items"`
	// Works holds the names of the watches by ID.
	Works map[string]string `json:"works"`
}

type foundItem struct {
	pricedItem
	ThemeID    int64  `json:"themeId"`
	ThemeTitle string `json:"themeTitle"`
	Favorite   bool   `json:"favorite"`
}

// search finds the themes and items that hold every word asked for. The words
// of an item may be shared out between the item and its theme, so that a work
// and a kind of goods can be asked for together.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := searchView{Themes: []card{}, Items: []foundItem{}, Works: map[string]string{}}
	words := strings.Fields(norm.NFKC.String(strings.ToLower(r.URL.Query().Get("q"))))
	if len(words) == 0 {
		writeJSON(w, out)
		return
	}
	ws, err := s.Store.FollowedWatches(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	themes, err := s.Store.ListThemes(ctx, "")
	if err != nil {
		httpError(w, err)
		return
	}
	items, err := s.Store.AllItems(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	marked, err := s.Store.FavoriteThemes(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	seen, err := s.Store.SeenThemes(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	favorites, err := s.Store.FavoriteItems(ctx, 0)
	if err != nil {
		httpError(w, err)
		return
	}
	type key struct {
		theme int64
		name  string
	}
	isFavorite := map[key]bool{}
	for _, f := range favorites {
		isFavorite[key{f.ThemeID, f.Name}] = true
	}
	watches := map[string]store.Watch{}
	for _, x := range ws {
		watches[x.ID] = x
		out.Works[x.ID] = cmp.Or(x.NameZh, x.Name)
	}
	for _, t := range themes {
		x, ok := watches[t.WatchID]
		if !ok {
			continue
		}
		theme := haystack(append([]string{t.Title, t.Venue, scrape.KindLabel(t.Kind)}, names(x, t.Characters)...)...)
		rest := lacking(theme, words)
		if len(rest) == 0 {
			out.Themes = append(out.Themes, cardOf(t, slices.Contains(marked, t.ID), seen[t.ID]))
		}
		for _, it := range items[t.ID] {
			item := haystack(it.Name, it.NameZh, it.Variants)
			// An item that adds nothing to its theme is found with it.
			if len(lacking(item, rest)) > 0 || len(lacking(item, words)) == len(words) {
				continue
			}
			out.Items = append(out.Items, foundItem{priced([]store.Item{it})[0], t.ID, t.Title, isFavorite[key{t.ID, it.Name}]})
		}
	}
	writeJSON(w, out)
}

// names returns what a watch goes by, and the characters of it given by ID.
func names(x store.Watch, characters []string) []string {
	out := append([]string{x.Name, x.NameZh}, x.Keywords...)
	for _, c := range x.Characters {
		if slices.Contains(characters, c.ID) {
			out = append(append(out, c.NameZh), c.Names...)
		}
	}
	return out
}

// haystack puts texts in the form words are looked for in: "ＰＯＰ ＵＰ" is
// found as "popup".
func haystack(texts ...string) string {
	for i, t := range texts {
		texts[i] = strings.Join(strings.Fields(norm.NFKC.String(strings.ToLower(t))), "")
	}
	return strings.Join(texts, "\n")
}

func lacking(text string, words []string) []string {
	var out []string
	for _, w := range words {
		if !strings.Contains(text, w) {
			out = append(out, w)
		}
	}
	return out
}
