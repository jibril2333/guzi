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
	"github.com/rei/guzi/internal/translate"
)

var version = "dev"

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// defaultWatches are seeded on every start; editing one here updates it.
var defaultWatches = []store.Watch{
	{
		ID:       "mahoyo",
		Name:     "魔法使いの夜",
		NameZh:   "魔法使之夜",
		Keywords: []string{"魔法使いの夜", "まほよ", "Witch on the Holy Night"},
		Sources: []store.Source{
			{Type: "aniplex", URL: "https://mahoyo-movie.com/"},
			{Type: "prtimes", Keyword: "魔法使いの夜"},
			{Type: "news", Keyword: "魔法使いの夜"},
		},
	},
	{
		ID:     "eva",
		Name:   "エヴァンゲリオン",
		NameZh: "新世纪福音战士",
		// Bare エヴァ also matches ヴァイオレット・エヴァーガーデン, so the
		// short name only counts in brackets or next to ×.
		Keywords: []string{"エヴァンゲリオン", "ヱヴァンゲリヲン", "EVANGELION", "Evangelion",
			"『エヴァ』", "「エヴァ」", "【エヴァ】", "シン・エヴァ", "エヴァ×", "×エヴァ", "エヴァ ×", "× エヴァ"},
		Sources: []store.Source{
			{Type: "site", URL: "https://www.evangelion.jp/news/"},
			{Type: "prtimes", Keyword: "エヴァンゲリオン"},
			{Type: "news", Keyword: "エヴァンゲリオン,エヴァ"},
		},
	},
	{
		ID:       "fate",
		Name:     "Fate シリーズ",
		NameZh:   "Fate 系列",
		Keywords: []string{"Fate/", "Fate／", "FGO", "ロード・エルメロイ"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "Fate,FGO"},
			{Type: "news", Keyword: "Fate,FGO", URL: "https://collabo-cafe.com/events/category/fategrand-order/,https://collabo-cafe.com/events/category/fate-strange-fake/,https://collabo-cafe.com/events/category/fate-stay-night/,https://collabo-cafe.com/events/category/fate-zero/"},
		},
	},
	{
		ID:       "aobuta",
		Name:     "青春ブタ野郎",
		NameZh:   "青春猪头少年",
		Keywords: []string{"青春ブタ野郎", "青ブタ"},
		Sources: []store.Source{
			{Type: "site", URL: "https://ao-buta.com/news/"},
			{Type: "site", Goods: "https://ao-buta.com/dearfriend/goods/", Title: "劇場アニメ「ディアフレンド」劇場グッズ"},
			{Type: "site", Goods: "https://ao-buta.com/dearfriend/novelty/", Title: "劇場アニメ「ディアフレンド」来場者特典", Kind: "novelty"},
			{Type: "prtimes", Keyword: "青春ブタ野郎"},
			{Type: "news", Keyword: "青春ブタ野郎,青ブタ"},
		},
	},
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
		runner.MarkSeeded(ctx)
		return
	}

	web, err := fs.Sub(guzi.WebFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	if dir := os.Getenv("GUZI_WEB_DIR"); dir != "" {
		web = os.DirFS(dir) // development: serve the SPA from disk
	}
	srv := &http.Server{
		Addr:    addr,
		Handler: (&api.Server{Store: st, Runner: runner, ImgDir: imgDir, Web: web, Version: version}).Handler(),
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

// schedule refreshes every interval, counted from the last run recorded in
// the database so restarts do not reset the clock.
func schedule(ctx context.Context, st *store.Store, r *scrape.Runner, interval time.Duration) {
	for {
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
		r.MarkSeeded(ctx)
	}
}
