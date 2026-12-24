package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestAppLogin(t *testing.T) {
	const state, token = "0123456789abcdef", "head.pay-load_1.sign"
	h := (&Server{}).Handler()
	for _, c := range []struct {
		name, state, token string
		code               int
	}{
		{"logged in", state, token, http.StatusFound},
		{"no login in front", state, "", http.StatusNotFound},
		{"not a token", state, "a b&c=d", http.StatusNotFound},
		{"no state", "", token, http.StatusBadRequest},
		{"bad state", "0123456789abcdef&x", token, http.StatusBadRequest},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/api/app-login?"+url.Values{"state": {c.state}}.Encode(), nil)
			if c.token != "" {
				r.Header.Set("Cf-Access-Jwt-Assertion", c.token)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != c.code {
				t.Fatalf("code %d, want %d", w.Code, c.code)
			}
			to, err := url.Parse(w.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			if c.code != http.StatusFound {
				if to.String() != "" {
					t.Errorf("redirects to %s", to)
				}
				return
			}
			if to.Scheme != appScheme || to.Host != "login" || to.Query().Get("state") != state || to.Query().Get("token") != token {
				t.Errorf("redirects to %s", to)
			}
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control %q", got)
			}
		})
	}
}
