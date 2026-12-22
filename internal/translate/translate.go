// Package translate renders Japanese goods names in Chinese.
//
// Collector vocabulary comes from a glossary; only the Japanese left over
// after it (product-line names, odd phrasing) goes to Google Translate's
// keyless endpoint. Each such piece is cached, so it is translated once.
package translate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rei/guzi/internal/store"
)

// sep fences glossary output so a run of Japanese sent to the machine
// translator never swallows a term the glossary already rendered.
const sep = ''

type Translator struct {
	S    *store.Store
	HTTP *http.Client

	keys []string
	mu   sync.Mutex
	last time.Time
	down time.Time // no requests before this: the last one was refused
}

// pause is how long the translation service is left alone after a failure.
// Names met meanwhile keep their Japanese parts until the next refresh.
const pause = 5 * time.Minute

func New(s *store.Store) *Translator {
	keys := make([]string, 0, len(glossary))
	for k := range glossary {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	return &Translator{S: s, HTTP: &http.Client{Timeout: 15 * time.Second}, keys: keys}
}

func isKana(r rune) bool {
	return unicode.In(r, unicode.Hiragana, unicode.Katakana) || r == 'ー'
}

func isJapanese(r rune) bool {
	return isKana(r) || unicode.Is(unicode.Han, r) || r == '々' || r == '〆'
}

// gloss replaces glossary terms, fencing each replacement with sep.
func (t *Translator) gloss(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		matched := false
		for _, k := range t.keys {
			if strings.HasPrefix(s[i:], k) && !(wholeWords[k] && insideWord(s, i, i+len(k))) {
				b.WriteRune(sep)
				b.WriteString(glossary[k])
				b.WriteRune(sep)
				i += len(k)
				matched = true
				break
			}
		}
		if !matched {
			r := []rune(s[i:])[0]
			b.WriteRune(r)
			i += len(string(r))
		}
	}
	return b.String()
}

// insideWord reports whether s[i:j] is part of a longer katakana word.
func insideWord(s string, i, j int) bool {
	kata := func(r rune) bool { return unicode.Is(unicode.Katakana, r) || r == 'ー' }
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	after, _ := utf8.DecodeRuneInString(s[j:])
	return kata(before) || kata(after)
}

// ZH returns the Chinese rendering of ja. The glossary is applied afresh every
// time, so a term added to it reaches names already stored; what it leaves
// over is translated by machine once and remembered.
func (t *Translator) ZH(ctx context.Context, ja string) string {
	runes := []rune(t.gloss(strings.TrimSpace(ja)))
	var out strings.Builder
	inGloss := false
	for i := 0; i < len(runes); {
		r := runes[i]
		if r == sep {
			inGloss = !inGloss
			i++
			continue
		}
		if inGloss || !isJapanese(r) {
			out.WriteRune(r)
			i++
			continue
		}
		j := i
		hasKana := false
		for j < len(runes) && runes[j] != sep && (isJapanese(runes[j]) || (j > i && strings.ContainsRune("！？・〜～", runes[j]))) {
			hasKana = hasKana || isKana(runes[j])
			j++
		}
		run := string(runes[i:j])
		if hasKana {
			run = t.machine(ctx, run)
		}
		out.WriteString(run)
		i = j
	}
	return strings.TrimSpace(out.String())
}

// machine translates a piece of Japanese, or returns it as it is when no
// translation can be had.
func (t *Translator) machine(ctx context.Context, ja string) string {
	if zh, ok := particles[ja]; ok {
		return zh
	}
	if zh, via, ok := t.S.Translation(ctx, ja); ok && via == "google" {
		return zh
	}
	t.mu.Lock()
	down := time.Now().Before(t.down)
	t.mu.Unlock()
	if down {
		return ja
	}
	zh, err := t.google(ctx, ja)
	if err != nil {
		log.Printf("translate: %v", err)
		t.mu.Lock()
		t.down = time.Now().Add(pause)
		t.mu.Unlock()
	}
	if err != nil || zh == "" {
		return ja // asked again next time
	}
	_ = t.S.PutTranslation(ctx, ja, zh, "google")
	return zh
}

func (t *Translator) google(ctx context.Context, text string) (string, error) {
	t.mu.Lock()
	if d := time.Until(t.last.Add(300 * time.Millisecond)); d > 0 {
		time.Sleep(d)
	}
	t.last = time.Now()
	t.mu.Unlock()

	q := url.Values{"client": {"gtx"}, "sl": {"ja"}, "tl": {"zh-CN"}, "dt": {"t"}, "q": {text}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://translate.googleapis.com/translate_a/single?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := t.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("translate HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	// [[["译文","原文",…],…],…]
	var raw []any
	if err := json.Unmarshal(body, &raw); err != nil || len(raw) == 0 {
		return "", fmt.Errorf("translate: unexpected response")
	}
	parts, _ := raw[0].([]any)
	var b strings.Builder
	for _, p := range parts {
		if seg, ok := p.([]any); ok && len(seg) > 0 {
			if s, ok := seg[0].(string); ok {
				b.WriteString(s)
			}
		}
	}
	return strings.TrimSpace(b.String()), nil
}
