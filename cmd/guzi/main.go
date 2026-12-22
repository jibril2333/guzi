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
	"github.com/rei/guzi/internal/notify"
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
	interval, err := time.ParseDuration(env("GUZI_SCRAPE_INTERVAL", "6h"))
	if err != nil {
		log.Fatalf("GUZI_SCRAPE_INTERVAL: %v", err)
	}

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
		Store:     st,
		F:         pageFetcher,
		Img:       &scrape.Images{Dir: imgDir, Store: st, F: imgFetcher},
		Tr:        translate.New(st),
		Ntfy:      notify.New(os.Getenv("GUZI_NTFY_SERVER"), os.Getenv("GUZI_NTFY_TOPIC"), os.Getenv("GUZI_NTFY_TOKEN")),
		PublicURL: os.Getenv("GUZI_PUBLIC_URL"),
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
	srv := &http.Server{
		Addr:    addr,
		Handler: (&api.Server{Store: st, Runner: runner, ImgDir: imgDir, Thumbs: thumbs, Web: web, Version: version}).Handler(),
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
	go schedule(ctx, st, runner, interval)
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// makeThumbs scales the pictures of the front page ahead of the first visit.
// Those of theme pages are made when asked for.
func makeThumbs(ctx context.Context, st *store.Store, m *thumb.Maker) {
	ts, err := st.ListThemes(ctx, "")
	if err != nil {
		log.Printf("thumbs: %v", err)
		return
	}
	for _, t := range ts {
		if t.Cover != "" {
			_, _ = m.File(ctx, "cover", t.Cover)
		}
		for _, f := range t.Thumbs {
			_, _ = m.File(ctx, "mini", f)
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// schedule refreshes every interval, counted from the last run recorded in
// the database so restarts do not reset the clock.
func schedule(ctx context.Context, st *store.Store, r *scrape.Runner, interval time.Duration) {
	for ctx.Err() == nil {
		last, _ := strconv.ParseInt(st.Meta(ctx, "last_run"), 10, 64)
		wait := time.Until(time.Unix(last, 0).Add(interval))
		if wait < 0 {
			wait = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := r.Run(ctx); err != nil {
			log.Printf("refresh: %v", err)
		}
	}
}
