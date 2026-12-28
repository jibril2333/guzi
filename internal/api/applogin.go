package api

import (
	"net/http"
	"net/url"
	"regexp"
	"time"
)

// appScheme is the URL scheme the iOS app waits for while it shows the login.
const appScheme = "io.github.jibril2333.guzi"

var (
	appState = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
	jwtForm  = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)
)

// appLogin gives the iOS app the login of whoever opens it. With Cloudflare
// Access in front of the site only a browser can log in, so the app opens this
// address in one and takes the token from the redirect. The token is the one
// the request came with: nobody gets in here who was not in already.
func (s *Server) appLogin(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if !appState.MatchString(state) {
		http.Error(w, "bad state", http.StatusBadRequest)
		return
	}
	token := r.Header.Get("Cf-Access-Jwt-Assertion")
	if !jwtForm.MatchString(token) {
		http.Error(w, "no login in front of this address", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Location", appScheme+"://login?"+url.Values{"state": {state}, "token": {token}}.Encode())
	w.WriteHeader(http.StatusFound)
}

// appInstalled notes that the app is on a phone, and until when it can be opened
// there: that is until its signature expires. Notifications lead into it until then.
func (s *Server) appInstalled(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Until int64 `json:"until"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	until := time.Unix(in.Until, 0)
	if until.After(time.Now().AddDate(2, 0, 0)) {
		badRequest(w, "until is too far ahead")
		return
	}
	if err := s.Store.SetAppUntil(r.Context(), until); err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
