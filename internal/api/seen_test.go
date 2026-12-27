package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestSeen(t *testing.T) {
	_, h, _ := settingsServer(t)
	if rec := send(h, "PUT", "/api/seen", `{"themeId":2,"on":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if rec := send(h, "PUT", "/api/seen", `{"themeId":99,"on":true}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown theme: status %d", rec.Code)
	}
	send(h, "PUT", "/api/favorites", `{"themeId":2,"on":true}`)
	seen := func() (list, page, favorite bool) {
		var cards []card
		_ = json.Unmarshal(get(t, h, "/api/themes").Body.Bytes(), &cards)
		for _, c := range cards {
			if c.ID == 2 {
				list = c.Seen
			} else if c.Seen {
				t.Errorf("theme %d is seen", c.ID)
			}
		}
		var one struct{ Seen bool }
		_ = json.Unmarshal(get(t, h, "/api/themes/2").Body.Bytes(), &one)
		var v favoritesView
		_ = json.Unmarshal(get(t, h, "/api/favorites").Body.Bytes(), &v)
		return list, one.Seen, v.Themes[0].Seen
	}
	if a, b, c := seen(); !a || !b || !c {
		t.Errorf("marked: list %v, page %v, favorites %v", a, b, c)
	}
	send(h, "PUT", "/api/seen", `{"themeId":2,"on":false}`)
	if a, b, c := seen(); a || b || c {
		t.Errorf("unmarked: list %v, page %v, favorites %v", a, b, c)
	}
}
