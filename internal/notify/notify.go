// Package notify pushes release alerts to a phone via ntfy.
//
// Publishing uses ntfy's JSON format rather than its header format. The header
// form carries the title in an HTTP header, which is latin-1 only, so a
// Japanese product name or a Chinese summary would arrive mangled — and titles
// here are both. A token is optional: ntfy.sh needs one only for reserved
// topics, self-hosted servers may require one for everything.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Ntfy struct {
	Server string
	Topic  string
	Token  string
	HTTP   *http.Client
}

func New(server, topic, token string) *Ntfy {
	if server == "" {
		server = "https://ntfy.sh"
	}
	return &Ntfy{
		Server: strings.TrimRight(server, "/"),
		Topic:  topic,
		Token:  token,
		HTTP:   &http.Client{Timeout: 15 * time.Second},
	}
}

// Enabled reports whether a topic is configured.
func (n *Ntfy) Enabled() bool { return n != nil && n.Topic != "" }

// Several projects of the same owner notify the same phone. The name and the
// icon open every message, so that its sender is recognised at a glance.
const (
	site = "谷子"
	icon = "package" // shown as 📦
)

// Message is one notification: the event in the title, one fact on each line.
type Message struct {
	Event string
	Lines []string
	// URL is opened when the notification is tapped. Empty for none.
	URL string
	// Web, if set, is the page of the site for a URL that leads into the app. A
	// button opens it: ntfy does nothing when it cannot open the URL.
	Web string
}

type payload struct {
	Topic   string   `json:"topic"`
	Title   string   `json:"title"`
	Message string   `json:"message"`
	Tags    []string `json:"tags"`
	Click   string   `json:"click,omitempty"`
	Actions []action `json:"actions,omitempty"`
}

type action struct {
	Action string `json:"action"`
	Label  string `json:"label"`
	URL    string `json:"url"`
}

// Send posts a notification. Its texts may be UTF-8.
func (n *Ntfy) Send(ctx context.Context, m Message) error {
	if !n.Enabled() {
		return nil
	}
	var actions []action
	if m.Web != "" {
		actions = []action{{Action: "view", Label: "打开网页", URL: m.Web}}
	}
	buf, err := json.Marshal(payload{
		Topic:   n.Topic,
		Title:   site + " · " + m.Event,
		Message: strings.Join(m.Lines, "\n"),
		Tags:    []string{icon},
		Click:   m.URL,
		Actions: actions,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.Server, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if n.Token != "" {
		req.Header.Set("Authorization", "Bearer "+n.Token)
	}
	resp, err := n.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// The previous version ignored the status, so a wrong token or a topic the
	// server rejects looked exactly like a delivered message.
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("ntfy HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}
