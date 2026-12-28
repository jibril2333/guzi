package api

import (
	"context"
	"encoding/json"
	"log"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rei/guzi/internal/notify"
	"github.com/rei/guzi/internal/store"
)

// settingsView is what the settings page shows. The token itself never leaves
// the server.
type settingsView struct {
	IntervalHours int         `json:"intervalHours"`
	Ntfy          ntfyView    `json:"ntfy"`
	Watches       []watchView `json:"watches"`
}

type ntfyView struct {
	Server   string `json:"server"`
	Topic    string `json:"topic"`
	HasToken bool   `json:"hasToken"`
	SiteURL  string `json:"siteUrl"`
	// RemindDays is not ntfy's, but of use only with it.
	RemindDays int `json:"remindDays"`
}

type watchView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	NameZh   string `json:"nameZh"`
	Followed bool   `json:"followed"`
}

// settingsChange holds the settings to change; those left out stay.
type settingsChange struct {
	IntervalHours *int            `json:"intervalHours"`
	Ntfy          *ntfyChange     `json:"ntfy"`
	Followed      map[string]bool `json:"followed"`
}

type ntfyChange struct {
	Server  string  `json:"server"`
	Topic   string  `json:"topic"`
	Token   *string `json:"token"` // left out: the stored one stays
	SiteURL string  `json:"siteUrl"`
	// RemindDays left out stays as it is, as with the token.
	RemindDays *int `json:"remindDays"`
}

var topicRe = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	s.writeSettings(w, r.Context())
}

func (s *Server) writeSettings(w http.ResponseWriter, ctx context.Context) {
	ws, err := s.Store.ListWatches(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	v := s.Store.Settings(ctx)
	paused := v.PausedSet()
	out := settingsView{
		IntervalHours: v.IntervalHours,
		Ntfy:          ntfyView{Server: v.Ntfy.Server, Topic: v.Ntfy.Topic, HasToken: v.Ntfy.Token != "", SiteURL: v.SiteURL, RemindDays: v.RemindDays},
		Watches:       make([]watchView, 0, len(ws)),
	}
	for _, x := range ws {
		out.Watches = append(out.Watches, watchView{ID: x.ID, Name: x.Name, NameZh: x.NameZh, Followed: !paused[x.ID]})
	}
	writeJSON(w, out)
}

func (s *Server) changeSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsChange
	if !readJSON(w, r, &in) {
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	ctx := r.Context()
	v := s.Store.Settings(ctx)
	if in.IntervalHours != nil {
		if *in.IntervalHours < 1 || *in.IntervalHours > 168 {
			badRequest(w, "抓取间隔应为 1–168 小时")
			return
		}
		v.IntervalHours = *in.IntervalHours
	}
	if in.Ntfy != nil {
		if msg := in.Ntfy.apply(&v); msg != "" {
			badRequest(w, msg)
			return
		}
	}
	resumed := false
	if len(in.Followed) > 0 {
		ws, err := s.Store.ListWatches(ctx)
		if err != nil {
			httpError(w, err)
			return
		}
		paused := v.PausedSet()
		v.Paused = []string{}
		for _, x := range ws {
			on, given := in.Followed[x.ID]
			if !given {
				on = !paused[x.ID]
			}
			if !on {
				v.Paused = append(v.Paused, x.ID)
			}
			resumed = resumed || on && paused[x.ID]
		}
	}
	if err := s.Store.SaveSettings(ctx, v); err != nil {
		httpError(w, err)
		return
	}
	if s.Changed != nil {
		s.Changed()
	}
	if resumed && s.Runner != nil {
		go func() {
			if err := s.Runner.Run(context.Background()); err != nil {
				log.Printf("refresh: %v", err)
			}
		}()
	}
	s.writeSettings(w, ctx)
}

// testNotification sends one message with the values given, saved or not.
func (s *Server) testNotification(w http.ResponseWriter, r *http.Request) {
	var in ntfyChange
	if !readJSON(w, r, &in) {
		return
	}
	v := s.Store.Settings(r.Context())
	msg := in.apply(&v)
	if msg == "" && v.Ntfy.Topic == "" {
		msg = "主题不能为空"
	}
	if msg != "" {
		badRequest(w, msg)
		return
	}
	n := notify.New(v.Ntfy.Server, v.Ntfy.Topic, v.Ntfy.Token)
	m := notify.Message{Event: "测试通知", Lines: []string{"ntfy 通知已接通"}}
	m.URL, m.Web = s.Store.LinksFrom(r.Context(), time.Now(), v.SiteURL, "")
	if err := n.Send(r.Context(), m); err != nil {
		log.Printf("ntfy: %v", err)
		writeError(w, http.StatusBadGateway, "发送失败："+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// apply puts the change into v, or says what is wrong with it.
func (c ntfyChange) apply(v *store.Settings) string {
	server, ok := webAddress(c.Server)
	if !ok {
		return "服务器地址应以 http:// 或 https:// 开头"
	}
	if server == "" {
		server = "https://ntfy.sh"
	}
	site, ok := webAddress(c.SiteURL)
	if !ok {
		return "跳转网址应以 http:// 或 https:// 开头"
	}
	topic := strings.TrimSpace(c.Topic)
	if topic != "" && !topicRe.MatchString(topic) {
		return "主题只能包含字母、数字、- 和 _"
	}
	if c.RemindDays != nil && (*c.RemindDays < 0 || *c.RemindDays > 30) {
		return "截止提醒应为 0–30 天"
	}
	if c.Token != nil {
		v.Ntfy.Token = strings.TrimSpace(*c.Token)
	} else if v.Ntfy.Token != "" && server != v.Ntfy.Server {
		return "更换服务器时需重新填写令牌" // never hand the stored one to another server
	}
	v.Ntfy.Server, v.Ntfy.Topic, v.SiteURL = server, topic, site
	if c.RemindDays != nil {
		v.RemindDays = *c.RemindDays
	}
	return ""
}

// webAddress tidies an http(s) address. Empty is allowed.
func webAddress(s string) (string, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s == "" {
		return "", true
	}
	u, err := url.Parse(s)
	return s, err == nil && slices.Contains([]string{"http", "https"}, u.Scheme) && u.Host != "" && u.User == nil
}

// readJSON takes JSON only, which other sites cannot send from a browser.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); t != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		badRequest(w, "invalid JSON")
		return false
	}
	return true
}

func badRequest(w http.ResponseWriter, msg string) { writeError(w, http.StatusBadRequest, msg) }

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
