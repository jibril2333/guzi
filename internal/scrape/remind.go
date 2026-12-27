package scrape

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/rei/guzi/internal/notify"
	"github.com/rei/guzi/internal/period"
	"github.com/rei/guzi/internal/store"
)

var tokyo = time.FixedZone("JST", 9*60*60)

// Remind sends a notification for every theme marked whose last day is near,
// once for each last day, and only at an hour fit for it.
func (r *Runner) Remind(ctx context.Context, now time.Time) error {
	set := r.Store.Settings(ctx)
	ntfy := notify.New(set.Ntfy.Server, set.Ntfy.Topic, set.Ntfy.Token)
	now = now.In(tokyo)
	if !ntfy.Enabled() || set.RemindDays == 0 || now.Hour() < 9 || now.Hour() >= 21 {
		return nil
	}
	themes, err := r.Store.AwaitedThemes(ctx)
	if err != nil {
		return err
	}
	ws, err := r.Store.ListWatches(ctx)
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, w := range ws {
		names[w.ID] = cmp.Or(w.NameZh, w.Name)
	}
	for _, t := range themes {
		_, ends := period.Parse(t.Period, cmp.Or(t.Announced, time.Unix(t.FirstSeen, 0).Format(time.DateOnly)))
		left, ok := daysLeft(ends, now)
		if !ok || left > set.RemindDays || r.Store.Reminded(ctx, t.ID) == ends {
			continue
		}
		m := reminder(names[t.WatchID], t, ends, left)
		if set.SiteURL != "" {
			m.URL = fmt.Sprintf("%s/#/t/%d", set.SiteURL, t.ID)
		}
		if err := ntfy.Send(ctx, m); err != nil {
			return err // tried again the next time
		}
		if err := r.Store.SetReminded(ctx, t.ID, ends); err != nil {
			return err
		}
	}
	return nil
}

// daysLeft counts the days to the last one. There are none after it.
func daysLeft(ends string, now time.Time) (int, bool) {
	last, err := time.Parse(time.DateOnly, ends)
	if err != nil {
		return 0, false
	}
	today, _ := time.Parse(time.DateOnly, now.Format(time.DateOnly))
	left := int(last.Sub(today).Hours() / 24)
	return left, left >= 0
}

func reminder(work string, t store.Theme, ends string, left int) notify.Message {
	return notify.Message{
		Event: fmt.Sprintf("%s 剩余 %d 天", work, left),
		Lines: []string{t.Title, kindLabels[t.Kind], strings.ReplaceAll(ends, "-", ".") + " 结束"},
	}
}

// KeepReminding calls Remind now and then until ctx is over.
func (r *Runner) KeepReminding(ctx context.Context) {
	for ctx.Err() == nil {
		if err := r.Remind(ctx, time.Now()); err != nil {
			log.Printf("remind: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Minute):
		}
	}
}
