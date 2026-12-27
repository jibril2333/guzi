// Package price reads an amount out of the free-text prices announcements
// give: "各1,628円（税込）", "単品 ￥605（税込）、 BOX ￥7,260（税込）".
package price

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

const digits = `(\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?`

var (
	// "880円(税込968円)", "税込1,650円": the one with tax counts.
	taxedRe = regexp.MustCompile(`税込(?:価格)?[:：]?\s*[¥]?\s*` + digits + `\s*円?`)
	yenRe   = regexp.MustCompile(`[¥]\s*` + digits + `|` + digits + `\s*円`)
	netRe   = regexp.MustCompile(`税抜|税別|[+]\s*税|本体`)
	// "17,600円(本体16,000円+税)": the price before the brackets has the tax.
	aloneRe = regexp.MustCompile(`円\s*\(本体[^()]*\)`)
)

// Yen returns the price of one, tax included, or 0 when the text gives none.
// Of several prices it is the first, which is that of a single piece.
func Yen(text string) int {
	s := strings.ReplaceAll(norm.NFKC.String(text), "￥", "¥")
	if m := taxedRe.FindStringSubmatch(s); m != nil {
		return number(m[1])
	}
	s = aloneRe.ReplaceAllString(s, "円")
	m := yenRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n := number(m[1] + m[2])
	if netRe.MatchString(s) && !strings.Contains(s, "税込") {
		n += n / 10
	}
	return n
}

func number(s string) int {
	n, err := strconv.Atoi(strings.ReplaceAll(s, ",", ""))
	if err != nil || n > 10_000_000 {
		return 0
	}
	return n
}
