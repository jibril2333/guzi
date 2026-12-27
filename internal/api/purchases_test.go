package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/rei/guzi/internal/store"
)

// addItem gives a theme one item and returns its name.
func addItem(t *testing.T, st *store.Store, theme int64, name, nameZh, price string) string {
	t.Helper()
	if err := st.SetItems(t.Context(), theme, []store.Item{{Name: name, NameZh: nameZh, Price: price}}); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestPurchases(t *testing.T) {
	s, h, _ := settingsServer(t)
	item := addItem(t, s, 2, "缶バッジ", "徽章", "各550円(税込)")
	list := func() (v purchasesView) {
		t.Helper()
		if err := json.Unmarshal(get(t, h, "/api/purchases").Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	put := func(want int, rest string) {
		t.Helper()
		if rec := send(h, "PUT", "/api/purchases", fmt.Sprintf(`{"themeId":2,"item":%q,%s}`, item, rest)); rec.Code != want {
			t.Fatalf("%s: status %d: %s", rest, rec.Code, rec.Body)
		}
	}
	if v := list(); v.Items == nil || v.Months == nil || len(v.Items)+len(v.Months) != 0 {
		t.Errorf("empty: %+v", v)
	}

	put(http.StatusNoContent, `"state":"want","count":1,"day":"2026-12-01"`)
	v := list()
	if len(v.Items) != 1 || v.Items[0].Name != item || v.Items[0].Yen != nil || v.Items[0].Day != "" || len(v.Months) != 0 {
		t.Errorf("wanted: %+v", v)
	}
	put(http.StatusNoContent, `"state":"ordered","yen":550,"count":3,"day":"2026-12-28"`)
	v = list()
	if len(v.Items) != 1 || v.Items[0].State != "ordered" || len(v.Months) != 1 || v.Months[0] != (month{"2026-12", 3, 1650}) {
		t.Errorf("ordered: %+v", v)
	}
	for _, bad := range []string{
		`"state":"lost","count":1,"day":"2026-12-28"`,
		`"state":"ordered","count":0,"day":"2026-12-28"`,
		`"state":"ordered","count":1,"day":""`,
		`"state":"ordered","count":1,"day":"2026-13-01"`,
		`"state":"want","count":1,"yen":-1`,
	} {
		put(http.StatusBadRequest, bad)
	}
	if rec := send(h, "PUT", "/api/purchases", `{"themeId":2,"item":"無い","state":"want","count":1}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown item: status %d", rec.Code)
	}
	put(http.StatusNoContent, `"state":""`)
	if v := list(); len(v.Items) != 0 {
		t.Errorf("forgotten: %+v", v)
	}
}

func TestThemeGivesAmounts(t *testing.T) {
	s, h, _ := settingsServer(t)
	addItem(t, s, 2, "缶バッジ", "徽章", "各550円(税込)")
	var v struct{ Items []pricedItem }
	_ = json.Unmarshal(get(t, h, "/api/themes/2").Body.Bytes(), &v)
	if len(v.Items) != 1 || v.Items[0].Yen != 550 || v.Items[0].Name != "缶バッジ" {
		t.Errorf("items = %+v", v.Items)
	}
}

func TestAllSeen(t *testing.T) {
	_, h, _ := settingsServer(t)
	count := func() (n int) {
		var cards []card
		_ = json.Unmarshal(get(t, h, "/api/themes").Body.Bytes(), &cards)
		for _, c := range cards {
			if c.Seen {
				n++
			}
		}
		return n
	}
	for _, step := range []struct {
		body string
		want int
	}{
		{`{"themeIds":[1,2,99],"on":true}`, 2},
		{`{"themeIds":[],"on":false}`, 2},
		{`{"themeIds":[2],"on":false}`, 1},
	} {
		if rec := send(h, "PUT", "/api/seen", step.body); rec.Code != http.StatusNoContent {
			t.Fatalf("%s: status %d: %s", step.body, rec.Code, rec.Body)
		}
		if n := count(); n != step.want {
			t.Errorf("%s: %d seen, want %d", step.body, n, step.want)
		}
	}
}

func TestSearch(t *testing.T) {
	s, h, _ := settingsServer(t)
	addItem(t, s, 2, "ＢＩＧ アクリルスタンド", "BIG 亚克力立牌", "")
	find := func(q string) (themes, items int) {
		t.Helper()
		var v searchView
		if err := json.Unmarshal(get(t, h, "/api/search?q="+url.QueryEscape(q)).Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		if v.Themes == nil || v.Items == nil {
			t.Errorf("%s: null instead of a list", q)
		}
		return len(v.Themes), len(v.Items)
	}
	for q, want := range map[string][2]int{
		"":          {0, 0},
		"bigアクリル":   {0, 1}, // whatever the width and the spaces
		"big 亚克力":   {0, 1},
		"big stand": {0, 0},
		"b":         {1, 1}, // theme 2 of work b, and what holds a b of its own
		"b 亚克力":     {0, 1}, // one word from the work, one from the item
		"a 亚克力":     {0, 0},
		"%":         {0, 0},
	} {
		if themes, items := find(q); themes != want[0] || items != want[1] {
			t.Errorf("%q: %d themes, %d items; want %v", q, themes, items, want)
		}
	}
}
