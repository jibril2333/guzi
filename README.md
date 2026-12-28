# 谷子

Tracks newly announced goods for followed works, games and characters, and
lists them by announcement. Goods are published in batches around an
occasion — a collab, a pop-up shop, a prize line-up, the theatre release — so
the front page shows one card per announcement (a *theme*) with its cover and
product thumbnails; a theme page lists every product with its picture,
Japanese name, Chinese translation, price and specs.

The front page is divided by the announced period: 未结束 (the default, which
includes announcements without a readable closing day), 进行中, 即将截止
(closing within 14 days, soonest first) and 已结束. Days are counted in Japan
time.

Themes and single products can be marked as favorites; the favorites page lists
them all, whether or not their work is still followed. Marks are kept in the
database, so every device shows the same. They survive refreshes: a merged
theme takes them along, a renamed product is shown as it was when marked, and
the clean-up rules leave marked themes alone.

Themes can also be marked as seen, which hides them from the front page while
隐藏看过 is on. A seen theme that gains products, or that is merged with one not
seen, is unmarked. 全部标为看过 marks everything listed under the chosen work,
period and kind, and can be undone for ten seconds.

The search looks through the titles, works and characters of themes and the
Japanese and Chinese names of products. Every word has to match; one may name
the theme and another the product. It is limited to the work chosen in the top
bar.

The calendar counts, for each day, the themes that start and those that end, and
lists the themes of the chosen day and the days after it. It leaves out themes
without a readable date.

A product can be recorded as 想买, 已下单 or 已到货 with a price, a number and the
day it was ordered. The price is read out of the announcement (the first one
given, tax included) and can be changed. The purchases page sums up what was
ordered by month; what is only wanted does not count. Like favorites, purchases
survive refreshes.

Single Go binary with an embedded SPA, SQLite, and a local image store.

## Watches

A watch is one followed title with keywords and sources. Watches are defined
in `defaultWatches` (`cmd/guzi/watches.go`) and upserted on every start.

| Source type | Fields | Reads |
|-------------|--------|-------|
| `news`      | `keyword` (comma-separated for several searches), optional `url` | News sites by keyword, with no per-title setup: Bing News RSS queried with the keyword plus グッズ / コラボ / くじ / プライズ / POP UP / 発売, and the title's list pages on collabo-cafe.com. A list page is found from each collabo-cafe article Bing returns ("〇〇の記事一覧") and remembered, so a franchise split into several series there (Fate/Grand Order, Fate/strange Fake…) gets all of them; `url` (comma-separated) pins them instead. |
| `prtimes`   | `keyword` (comma-separated) | PR TIMES keyword search. Only releases whose title contains one of the watch's keywords are read. The search page cuts headlines short; one that shows no goods word before the cut is judged by the full headline. |
| `site`      | `url` and/or `goods`, optional `title`, `kind` | Any official site: `url` is its news list; articles are the links under that list's path (three list pages deep), dated by the list or by the article URL; dated articles older than a year are skipped. `goods` is a goods or bonus page read with the generic extractor and kept as one theme named `title`, of kind `kind` (`official` by default, `novelty` for theatre bonuses). |
| `aniplex`   | `url` | An Aniplex-built official site (`news/?article_id=`, `goods/?item_id=`): news articles, `goods/` by category with per-product prices, and `novelty/` (theatre bonuses). |

Adding a title takes a name and keywords; `news` and `prtimes` then work as
they are. An official site adds the announcements made only there:

```go
{
	ID:       "konosuba",
	Name:     "この素晴らしい世界に祝福を！",
	NameZh:   "为美好的世界献上祝福",
	Keywords: []string{"この素晴らしい世界に", "このすば"},
	Sources: []store.Source{
		{Type: "site", URL: "https://konosuba.com/news/"},
		{Type: "prtimes", Keyword: "この素晴らしい世界に祝福を"},
		{Type: "news", Keyword: "この素晴らしい世界に祝福を,このすば"},
	},
},
```

Some official sites (`frieren-anime.jp`, `jujutsukaisen.jp`, `mushokutensei.jp`)
only answer browsers that pass a bot check. They are not read; their watches
rely on `prtimes` and `news`.

A watch can tell the characters of its work apart. `Characters` holds, for each,
the spellings of the name and the voice actor; choosing the work on the front page
then offers a row of its characters. Headlines mostly name the work alone, so a
theme belongs to a character if its headline, article or line-up names them. A name
in a cast list, beside the voice actor, does not count, nor does one inside a longer
word (レム in ハーレム). Goods that show a character only in the picture cannot be
told. Adding a character has the watch read its older pages once more.

```go
Characters: []store.Character{
	{ID: "aoko", NameZh: "苍崎青子", Names: []string{"青子"}, Voice: "戸松遥"},
	{ID: "alice", NameZh: "久远寺有珠", Names: []string{"有珠"}, Voice: "花澤香菜"},
},
```

With `CharactersOnly` the rest of the work is left out: only announcements that name
one of the characters are kept. Pages without a name are read again for 14 days, in
case the line-up is added later. Taking the flag away brings the whole work in.

One announcement can belong to several watches — a crossover lottery shows
under both works — because a theme's key is unique per watch.

Keyword sources (`news`, `prtimes`) only take announcements from the last 180
days; shop and flea-market listings, advertising blocks and affiliate product
lists on article pages are left out.

Republishing outlets (portal copies of press releases) and personal blogs are
skipped, and a headline that repeats one already found from another source is
not fetched again.

## How a theme is built

1. **Discovery.** Each source yields announcements. Official news is kept when
   its title names goods (グッズ, POP UP, タイアップ, プライズ, ムビチケ …) and
   is not about screenings, broadcasts or discounts; titles that do not settle it are
   checked against the article body.
2. **Partner pages.** An official tie-up notice usually only links to the
   partner's page, which carries the line-up. Up to two outbound links per
   article are followed (social networks and app stores are not).
3. **Item extraction.** One generic extractor reads every page: it finds the
   element holding most of the price / 商品名 evidence, flattens it into lines
   and pictures, and reads a short line naming a kind of goods (アクリル,
   缶バッジ, タペストリー …) as a product when a price, spec line or picture is
   next to it. Whether pictures sit above or below their product name is
   decided per page. A page without a line-up is searched for goods named in
   its sentences ("「IGGY TOTE」23,100円", "グッズは、A、B、C など"); failing that,
   a headline announcing a single product supplies it, with the page's price
   when it states only one.
4. **Merging.** Announcements of one campaign become one theme, however many
   sources carry it (`internal/scrape/merge.go`). Two are taken to be about the
   same event when they name the same lottery, announce the same kind of event
   for the same opening day, list the same goods, or show the same new artwork
   ("月と太陽ver."); this joins any two, even an October notice and the line-up
   in December. Otherwise the official notice, a press release and news
   write-ups are joined when their titles share a distinctive word — a partner
   or place name in katakana, kanji or Latin letters (GiGO, 出前館, 新宿) — and
   they were published within three weeks of each other. That weaker match goes
   through a group's main announcement only (official site, then PR TIMES, then
   news), so a character name shared by two write-ups cannot chain separate
   campaigns together. Goods sold at a pop-up shop and offered again online a
   month later stay a theme of their own.
   Items come from the page listing the most products; a missing price, variant
   count or picture is filled from the same product on another page of the
   theme.
   Stored themes take part in the grouping as stubs, so a late write-up joins
   the existing theme, and themes found to be one campaign are merged: sources
   and pictures add up and the longest line-up stays.
5. **Images** are downloaded once and kept under `data/img/`; announcement
   pages are taken down after a campaign, the archive is not. Lists and tables
   show copies scaled to their frame, made after each refresh and kept under
   `data/thumb/`; that directory can be deleted at any time. The cover on a
   theme page is scaled down when the file is large; the full-screen view uses
   the original.
6. **Translation.** Item names are rendered in Chinese with a collector
   glossary (`internal/translate/glossary.go`: 缶バッジ → 吧唧, アクリルスタンド
   → 亚克力立牌, トレーディング → 盲抽 …); only the Japanese
   left over goes to Google Translate's keyless endpoint, and that piece is
   cached in the database. The glossary is applied anew each time, so an
   addition reaches every stored name.
7. **Period.** The announced period is kept as written, and its first and last
   day are read from it when served (`internal/period`): omitted years follow
   the announcement date, and a tour with several stops ends with its last one.

Article pages are re-read for 60 days after their announcement, then frozen.
Every refresh still applies the current rules for product names and the
glossary to the items of older themes, and raising `rulesVersion`
(`internal/scrape/sources.go`) has each watch read its older pages once
more, those no list leads to any longer included.

## Running

```bash
go run ./cmd/guzi            # http://127.0.0.1:3020
go run ./cmd/guzi -once      # refresh every watch, then exit
```

| Variable | Default | |
|----------|---------|-|
| `GUZI_ADDR` | `127.0.0.1:3020` | listen address |
| `GUZI_DATA` | `data` | database and image directory |
| `GUZI_WEB_DIR` | — | development: serve the SPA from this directory instead of the embedded copy |

Everything else is set on the settings page and stored in the database:

- the time between two refreshes, 6 hours by default, counted from the last run;
- [ntfy](https://ntfy.sh) notifications: server, topic, access token, and the
  address of the site that a tapped notification opens. None are sent without a
  topic. The token is not sent back to the browser;
- how many days before its end a theme is announced once more, 3 by default;
- which watches are followed. One that is switched off is neither refreshed nor
  shown; its themes are kept.

The first run of a watch records its history without notifying, as does the
first one after it was switched off. Later runs notify new themes and themes
whose line-up grew. A notification is titled `谷子 · <work> 新周边 N 件` or
`谷子 · <work> 新增品项 N 件`; the text gives the theme, its kind and its dates,
and a tap opens the theme.

It opens in the iOS app as long as there is one: at each start the app reports
with `PUT /api/app` until when its signature is valid. The link is then
`guzi://t/<id>`, with a button for the page on the site next to it. Without the
app, or once its signature has expired, the link is the page.

A reminder, titled `谷子 · <work> 剩余 N 天`, is sent once for each theme that is
a favorite, or that holds a favorite or wanted product not yet ordered, between
9:00 and 21:00 Japan time. If the last day is put off, it is sent again for the
new one.

## Docker

`ghcr.io/jibril2333/guzi:latest` is built for amd64 and arm64 on every push to
`main`. It runs without configuration; the database and pictures live in
`/data`.

```bash
docker run -d --name guzi -p 3020:3020 -v guzi-data:/data ghcr.io/jibril2333/guzi:latest
```

A bind-mounted `/data` has to be writable by the user the container runs as.
`GET /api/health` reports the commit the image was built from.

The site has no login of its own. Put one in front of it before opening it to
the internet. Behind [Cloudflare Access](https://developers.cloudflare.com/cloudflare-one/access-controls/),
the iOS app logs in through the browser: it opens `GET /api/app-login`, which
hands the token of that login over to the app.

## Tests

```bash
go test ./...
```
