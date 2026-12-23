package main

import (
	"net/url"
	"testing"
)

func TestDefaultWatches(t *testing.T) {
	seen := map[string]bool{}
	for _, w := range defaultWatches {
		if w.ID == "" || w.Name == "" || w.NameZh == "" || len(w.Keywords) == 0 || len(w.Sources) == 0 {
			t.Errorf("watch %q is incomplete", w.ID)
		}
		if seen[w.ID] {
			t.Errorf("watch ID %q is used twice", w.ID)
		}
		seen[w.ID] = true
		if w.CharactersOnly && len(w.Characters) == 0 {
			t.Errorf("%s: no characters to follow alone", w.ID)
		}
		ids := map[string]bool{}
		for _, c := range w.Characters {
			if c.ID == "" || c.NameZh == "" || len(c.Names) == 0 || ids[c.ID] {
				t.Errorf("%s: character %+v is incomplete or listed twice", w.ID, c)
			}
			ids[c.ID] = true
		}
		for _, s := range w.Sources {
			switch s.Type {
			case "aniplex", "site":
				if u, err := url.Parse(s.URL + s.Goods); err != nil || u.Host == "" {
					t.Errorf("%s: %s source has no usable URL", w.ID, s.Type)
				}
			case "prtimes", "news":
				if s.Keyword == "" {
					t.Errorf("%s: %s source has no keyword", w.ID, s.Type)
				}
			default:
				t.Errorf("%s: unknown source type %q", w.ID, s.Type)
			}
		}
	}
}
