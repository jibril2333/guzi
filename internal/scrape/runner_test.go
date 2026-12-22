package scrape

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/rei/guzi/internal/store"
)

// A restart cancels the refresh in progress. It must not count as done, or the
// next one waits a full interval.
func TestInterruptedRunIsNotRecorded(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	interrupt := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if interrupt {
			cancel()
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body></body></html>"))
	}))
	defer srv.Close()

	bg := context.Background()
	w := store.Watch{ID: "w", Name: "w", Keywords: []string{"w"},
		Sources: []store.Source{{Type: "site", URL: srv.URL + "/news/"}}}
	if err := st.UpsertWatch(bg, w); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Store: st, F: NewFetcher()}

	if err := r.Run(ctx); err == nil {
		t.Error("interrupted run returned no error")
	}
	if got := st.Meta(bg, "last_run"); got != "" {
		t.Errorf("last_run = %q after an interrupted run, want none", got)
	}
	if got := st.Meta(bg, "seeded:w"); got != "" {
		t.Errorf("seeded = %q after an interrupted run, want none", got)
	}

	interrupt = false
	if err := r.Run(bg); err != nil {
		t.Fatal(err)
	}
	if st.Meta(bg, "last_run") == "" || st.Meta(bg, "seeded:w") == "" {
		t.Error("completed run was not recorded")
	}
}
