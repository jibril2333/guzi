package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestFavorites(t *testing.T) {
	_, h, _ := settingsServer(t)
	if rec := send(h, "PUT", "/api/favorites", `{"themeId":2,"on":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if rec := send(h, "PUT", "/api/favorites", `{"themeId":99,"on":true}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown theme: status %d", rec.Code)
	}
	var list []card
	_ = json.Unmarshal(get(t, h, "/api/themes").Body.Bytes(), &list)
	for _, c := range list {
		if c.Favorite != (c.ID == 2) {
			t.Errorf("theme %d: favorite = %v", c.ID, c.Favorite)
		}
	}
	var one struct {
		Favorite      bool
		FavoriteItems []string
	}
	_ = json.Unmarshal(get(t, h, "/api/themes/2").Body.Bytes(), &one)
	if !one.Favorite || one.FavoriteItems == nil {
		t.Errorf("theme = %+v", one)
	}

	// The favorites stay when the work is no longer followed.
	send(h, "PUT", "/api/settings", `{"followed":{"b":false}}`)
	var v favoritesView
	_ = json.Unmarshal(get(t, h, "/api/favorites").Body.Bytes(), &v)
	if len(v.Themes) != 1 || v.Themes[0].ID != 2 || !v.Themes[0].Favorite || v.Items == nil || v.Works["b"] != "b" {
		t.Errorf("favorites = %+v", v)
	}
}
