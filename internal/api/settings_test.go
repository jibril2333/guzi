package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/rei/guzi/internal/store"
)

func send(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func settingsServer(t *testing.T) (*store.Store, http.Handler, *int) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		if err := st.UpsertWatch(ctx, store.Watch{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := st.SaveTheme(ctx, &store.Theme{WatchID: id, Key: id, Title: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	changed := 0
	return st, (&Server{Store: st, Web: fstest.MapFS{}, Changed: func() { changed++ }}).Handler(), &changed
}

func TestSettings(t *testing.T) {
	st, h, changed := settingsServer(t)
	ctx := context.Background()

	var v settingsView
	if err := json.Unmarshal(get(t, h, "/api/settings").Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v.IntervalHours != 6 || v.Ntfy.Server != "https://ntfy.sh" || v.Ntfy.Topic != "" || len(v.Watches) != 2 || !v.Watches[0].Followed {
		t.Fatalf("defaults = %+v", v)
	}

	if rec := send(h, "PUT", "/api/settings", `{"intervalHours":12}`); rec.Code != http.StatusOK {
		t.Fatalf("interval: %d %s", rec.Code, rec.Body)
	}
	rec := send(h, "PUT", "/api/settings", `{"ntfy":{"server":"https://n.example.com/","topic":"goods","token":"tk_secret","siteUrl":"https://guzi.example.com/"}}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "tk_secret") {
		t.Fatalf("ntfy: %d %s", rec.Code, rec.Body)
	}
	// The token is kept when it is not given again.
	if v := st.Settings(ctx); v.RemindDays != 3 {
		t.Errorf("remind days = %d by default", v.RemindDays)
	}
	send(h, "PUT", "/api/settings", `{"ntfy":{"server":"https://n.example.com","topic":"goods","remindDays":0}}`)
	send(h, "PUT", "/api/settings", `{"ntfy":{"server":"https://n.example.com","topic":"other","siteUrl":""}}`)
	if v := st.Settings(ctx); v.RemindDays != 0 {
		t.Errorf("remind days = %d; a change without them does not touch them", v.RemindDays)
	}
	got := st.Settings(ctx)
	if got.IntervalHours != 12 || got.Ntfy != (store.Ntfy{Server: "https://n.example.com", Topic: "other", Token: "tk_secret"}) || got.SiteURL != "" {
		t.Errorf("stored = %+v", got)
	}
	if *changed != 4 {
		t.Errorf("changed %d times", *changed)
	}
	send(h, "PUT", "/api/settings", `{"ntfy":{"server":"https://n.example.com","topic":"other","token":""}}`)
	if got := st.Settings(ctx).Ntfy.Token; got != "" {
		t.Errorf("token = %q after clearing", got)
	}
}

func TestSettingsRefused(t *testing.T) {
	st, h, _ := settingsServer(t)
	send(h, "PUT", "/api/settings", `{"ntfy":{"server":"https://n.example.com","topic":"goods","token":"tk"}}`)
	before := st.Settings(context.Background())
	for _, body := range []string{
		`{"intervalHours":0}`,
		`{"ntfy":{"server":"n.example.com","topic":"goods"}}`,
		`{"ntfy":{"server":"https://n.example.com","topic":"a b"}}`,
		`{"ntfy":{"server":"https://n.example.com","topic":"goods","remindDays":31}}`,
		`{"ntfy":{"server":"https://n.example.com","topic":"goods","siteUrl":"javascript:alert(1)"}}`,
		`{"ntfy":{"server":"https://elsewhere.example.com","topic":"goods"}}`, // would hand over the token
		`not json`,
	} {
		if rec := send(h, "PUT", "/api/settings", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", body, rec.Code)
		}
	}
	// What a form on another site can send.
	req := httptest.NewRequest("POST", "/api/settings/test", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: status %d", rec.Code)
	}
	if after := st.Settings(context.Background()); after.Ntfy != before.Ntfy || after.IntervalHours != before.IntervalHours {
		t.Errorf("settings changed to %+v", after)
	}
}

func TestPausedWatch(t *testing.T) {
	st, h, _ := settingsServer(t)
	ctx := context.Background()
	_ = st.SetMeta(ctx, "seeded:b", "1")
	send(h, "PUT", "/api/settings", `{"followed":{"b":false}}`)

	var ws []store.Watch
	var ts []card
	_ = json.Unmarshal(get(t, h, "/api/watches").Body.Bytes(), &ws)
	_ = json.Unmarshal(get(t, h, "/api/themes").Body.Bytes(), &ts)
	if len(ws) != 1 || ws[0].ID != "a" || len(ts) != 1 || ts[0].WatchID != "a" {
		t.Errorf("watches %+v, themes %+v", ws, ts)
	}
	if st.Meta(ctx, "seeded:b") != "" {
		t.Error("a paused watch would announce its backlog when followed again")
	}

	send(h, "PUT", "/api/settings", `{"followed":{"b":true}}`)
	_ = json.Unmarshal(get(t, h, "/api/themes").Body.Bytes(), &ts)
	if len(ts) != 2 {
		t.Errorf("%d themes after following again, want 2: the data is kept", len(ts))
	}
}

func TestTestNotification(t *testing.T) {
	st, h, _ := settingsServer(t)
	var auth, body string
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		auth, body = r.Header.Get("Authorization"), string(b)
	}))
	defer ntfy.Close()
	rec := send(h, "POST", "/api/settings/test", `{"server":"`+ntfy.URL+`","topic":"goods","token":"tk","siteUrl":"https://guzi.example.com"}`)
	if rec.Code != http.StatusNoContent || auth != "Bearer tk" || !strings.Contains(body, `"title":"谷子 · 测试通知"`) || !strings.Contains(body, `"click":"https://guzi.example.com"`) {
		t.Errorf("status %d, auth %q, body %q", rec.Code, auth, body)
	}
	for _, c := range []struct {
		name, body string
		code       int
	}{
		{"no JSON", "", http.StatusBadRequest},
		{"far ahead", `{"until":99999999999}`, http.StatusBadRequest},
		{"good", fmt.Sprintf(`{"until":%d}`, time.Now().Add(time.Hour).Unix()), http.StatusNoContent},
	} {
		if rec := send(h, "PUT", "/api/app", c.body); rec.Code != c.code {
			t.Errorf("app, %s: status %d, want %d", c.name, rec.Code, c.code)
		}
	}
	if link, web := st.Links(t.Context(), time.Now(), "t/7"); link != "guzi://t/7" || web != "" {
		t.Errorf("with the app: %q, %q", link, web)
	}
	send(h, "POST", "/api/settings/test", `{"server":"`+ntfy.URL+`","topic":"goods","siteUrl":"https://guzi.example.com"}`)
	if !strings.Contains(body, `"click":"guzi://"`) || !strings.Contains(body, `"url":"https://guzi.example.com"`) {
		t.Errorf("with the app: %q", body)
	}
	if rec := send(h, "POST", "/api/settings/test", `{"server":"`+ntfy.URL+`"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("without a topic: status %d", rec.Code)
	}
}
