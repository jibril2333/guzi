// Package period reads the first and last day out of the free-text dates an
// announcement gives: "2026年12月18日(金)～2027年1月5日(火)", "～1/10 23:59まで".
package period

import (
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

const layout = "2006-01-02"

// day matches 2026年12月18日, 12月18日, 2026/12/18, 12/18 and 2026.12.18, with
// the weekday and time that may follow.
const day = `(?:(\d{4})[年/.])?(\d{1,2})[月/.](\d{1,2})日?` + tail

const tail = `(?:\([^()]{1,6}\))?(?:,?(?:\d{1,2}[:時](?:\d{1,2}分?)?|朝|昼|正午|深夜)?(?:頃|ごろ)?)`

var (
	dayRe = regexp.MustCompile(day)
	// A dash also joins the parts of other things, so it needs a day on both
	// sides; a tilde alone means "until".
	untilRe = regexp.MustCompile(`(?:[~〜∼]|` + `(?:日|\)|\d[:時]\d{0,2}分?)[-–—−ー])` + day)
	// "12月4日～25日": the month is the one of the first day.
	untilDayRe = regexp.MustCompile(`[~〜∼](\d{1,2})日`)
	monthEndRe = regexp.MustCompile(`[~〜∼](\d{4})年(\d{1,2})月末日?`)
	noteRe     = regexp.MustCompile(`※.*$`)
	weekRe     = regexp.MustCompile(`\d{1,2}月第?\d週`)
	spaceRe    = regexp.MustCompile(`[\s　]+`)
)

// Parse returns the first and the last day of a period, each "" when the text
// does not give it. Days without a year take the one that fits announced, the
// day the announcement was made. A single day ("12月25日発売") has no end:
// goods stay on sale after it.
func Parse(text, announced string) (start, end string) {
	cut := strings.HasSuffix(text, "…")
	s := norm.NFKC.String(text)
	s = noteRe.ReplaceAllString(s, "")
	s = spaceRe.ReplaceAllString(s, "")
	s = weekRe.ReplaceAllString(s, "")
	s = monthEndRe.ReplaceAllStringFunc(s, func(m string) string {
		p := monthEndRe.FindStringSubmatch(m)
		t, err := time.Parse("2006-1", p[1]+"-"+p[2])
		if err != nil {
			return m
		}
		return t.AddDate(0, 1, -1).Format("~2006年1月2日")
	})
	base, err := time.Parse(layout, announced)
	if err != nil {
		return "", ""
	}

	first := dayRe.FindStringSubmatchIndex(s)
	if first == nil {
		return "", ""
	}
	untils := untilRe.FindAllStringSubmatchIndex(s, -1)
	opens := len(untils) == 0 || first[0] < untils[0][0]
	if opens {
		// Announcements come before the opening, or at most weeks after it.
		start = date(sub(s, first, 1), sub(s, first, 2), sub(s, first, 3), base.AddDate(0, 0, -45))
	}
	from := base.AddDate(0, 0, -45)
	if t, err := time.Parse(layout, start); err == nil {
		from = t
	}
	if cut {
		return start, "" // the last of several dates may be missing
	}
	for _, m := range untils {
		d := date(sub(s, m, 1), sub(s, m, 2), sub(s, m, 3), from)
		if d < start { // "2026年10月10日～2025年11月9日": last year's year left in
			d = date("", sub(s, m, 2), sub(s, m, 3), from)
		}
		end = max(end, d)
	}
	if end == "" && start != "" {
		if m := untilDayRe.FindStringSubmatch(s[first[1]:]); m != nil {
			end = date("", start[5:7], m[1], from)
		}
	}
	// An event on listed days ("11月21日10:00～19:00 / 11月22日10:00～17:00")
	// ends with the last of them.
	if end == "" && hoursRe.MatchString(s) {
		for _, m := range dayRe.FindAllStringSubmatchIndex(s, -1) {
			end = max(end, date(sub(s, m, 1), sub(s, m, 2), sub(s, m, 3), from))
		}
	}
	if end != "" && end < start {
		return start, ""
	}
	return start, end
}

var hoursRe = regexp.MustCompile(`\d{1,2}[:時]\d{0,2}分?[~〜∼]\d{1,2}[:時]`)

func sub(s string, m []int, i int) string {
	if m[2*i] < 0 {
		return ""
	}
	return s[m[2*i]:m[2*i+1]]
}

// date builds a day; without a year it is the first such day not before from.
func date(y, m, d string, from time.Time) string {
	if y != "" {
		return valid(y, m, d)
	}
	for i := range 2 {
		s := valid(from.AddDate(i, 0, 0).Format("2006"), m, d)
		if s >= from.Format(layout) {
			return s
		}
	}
	return ""
}

func valid(y, m, d string) string {
	t, err := time.Parse("2006-1-2", y+"-"+strings.TrimPrefix(m, "0")+"-"+strings.TrimPrefix(d, "0"))
	if err != nil {
		return ""
	}
	return t.Format(layout)
}
