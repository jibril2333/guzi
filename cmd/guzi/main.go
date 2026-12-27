// Command guzi tracks newly announced goods for the works, games and
// characters being watched, and serves them grouped by announcement.
package main

import (
	"context"
	"flag"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/rei/guzi"
	"github.com/rei/guzi/internal/api"
	"github.com/rei/guzi/internal/scrape"
	"github.com/rei/guzi/internal/store"
	"github.com/rei/guzi/internal/thumb"
	"github.com/rei/guzi/internal/translate"
)

var version = "dev"

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	once := flag.Bool("once", false, "refresh every watch, then exit")
	flag.Parse()

	addr := env("GUZI_ADDR", "127.0.0.1:3020")
	dataDir := env("GUZI_DATA", "data")

	imgDir := filepath.Join(dataDir, "img")
	if err := os.MkdirAll(imgDir, 0o755); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dataDir, "guzi.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	for _, w := range defaultWatches {
		if err := st.UpsertWatch(ctx, w); err != nil {
			log.Fatal(err)
		}
	}

	pageFetcher := scrape.NewFetcher()
	imgFetcher := scrape.NewFetcher()
	imgFetcher.Delay = 250 * time.Millisecond
	runner := &scrape.Runner{
		Store: st,
		F:     pageFetcher,
		Img:   &scrape.Images{Dir: imgDir, Store: st, F: imgFetcher},
		Tr:    translate.New(st),
	}

	if *once {
		if err := runner.Run(ctx); err != nil {
			log.Fatal(err)
		}
		return
	}

	thumbs := &thumb.Maker{Src: imgDir, Dir: filepath.Join(dataDir, "thumb")}
	runner.Done = func(ctx context.Context) { makeThumbs(ctx, st, thumbs) }
	go makeThumbs(ctx, st, thumbs)

	web, err := fs.Sub(guzi.WebFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	if dir := os.Getenv("GUZI_WEB_DIR"); dir != "" {
		web = os.DirFS(dir) // development: serve the SPA from disk
	}
	changed := make(chan struct{}, 1)
	srv := &http.Server{
		Addr: addr,
		Handler: (&api.Server{Store: st, Runner: runner, ImgDir: imgDir, Thumbs: thumbs, Web: web, Version: version, Changed: func() {
			select {
			case changed <- struct{}{}:
			default: // one is waiting already
			}
		}}).Handler(),
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("%v (is another guzi already running?)", err)
	}
	log.Printf("guzi %s listening on http://%s", version, addr)
	go schedule(ctx, st, runner, changed)
	go runner.KeepReminding(ctx)
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// makeThumbs scales the pictures of the front page and the covers of theme
// pages ahead of the first visit. The rest are made when asked for.
func makeThumbs(ctx context.Context, st *store.Store, m *thumb.Maker) {
	ts, err := st.ListThemes(ctx, "")
	if err != nil {
		log.Printf("thumbs: %v", err)
		return
	}
	for _, t := range ts {
		if t.Cover != "" {
			_, _ = m.File(ctx, "cover", t.Cover)
			_, _ = m.File(ctx, "hero", t.Cover)
		}
		for _, f := range t.Thumbs {
			_, _ = m.File(ctx, "mini", f)
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// schedule refreshes at the interval set on the settings page, counted from
// the last run recorded in the database so restarts do not reset the clock.
func schedule(ctx context.Context, st *store.Store, r *scrape.Runner, changed <-chan struct{}) {
	for ctx.Err() == nil {
		last, _ := strconv.ParseInt(st.Meta(ctx, "last_run"), 10, 64)
		wait := time.Until(time.Unix(last, 0).Add(time.Duration(st.Settings(ctx).IntervalHours) * time.Hour))
		if wait < 0 {
			wait = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
			continue
		case <-time.After(wait):
		}
		if err := r.Run(ctx); err != nil {
			log.Printf("refresh: %v", err)
		}
	}
}
