package main

import "github.com/rei/guzi/internal/store"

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
		Characters: []store.Character{
			{ID: "alice", NameZh: "久远寺有珠", Names: []string{"有珠", "久遠寺"}, Voice: "花澤香菜"},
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
	{
		ID:       "madoka",
		Name:     "魔法少女まどか☆マギカ",
		NameZh:   "魔法少女小圆",
		Keywords: []string{"魔法少女まどか☆マギカ", "まどか☆マギカ", "まどか★マギカ", "まどマギ", "マギアレコード", "MAGIA EXEDRA", "Magia Exedra", "まどドラ"},
		Sources: []store.Source{
			{Type: "site", URL: "https://www.madoka-magica.com/goods/"},
			{Type: "prtimes", Keyword: "まどか☆マギカ"},
			{Type: "news", Keyword: "まどか☆マギカ"},
		},
	},
	{
		ID:       "shingeki",
		Name:     "進撃の巨人",
		NameZh:   "进击的巨人",
		Keywords: []string{"進撃の巨人", "Attack on Titan"},
		Sources: []store.Source{
			{Type: "site", URL: "https://shingeki.tv/news/"},
			{Type: "prtimes", Keyword: "進撃の巨人"},
			{Type: "news", Keyword: "進撃の巨人"},
		},
	},
	{
		ID:       "jojo",
		Name:     "ジョジョの奇妙な冒険",
		NameZh:   "JOJO的奇妙冒险",
		Keywords: []string{"ジョジョの奇妙な冒険", "ジョジョ", "スティール・ボール・ラン"},
		Sources: []store.Source{
			{Type: "site", URL: "https://jojo-portal.com/news/"},
			{Type: "prtimes", Keyword: "ジョジョの奇妙な冒険"},
			{Type: "news", Keyword: "ジョジョの奇妙な冒険"},
		},
	},
	{
		ID:       "ngnl",
		Name:     "ノーゲーム・ノーライフ",
		NameZh:   "游戏人生",
		Keywords: []string{"ノーゲーム・ノーライフ", "ノーゲームノーライフ", "ノゲノラ"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "ノーゲーム・ノーライフ"},
			{Type: "news", Keyword: "ノーゲーム・ノーライフ,ノゲノラ", URL: "https://collabo-cafe.com/events/category/nogame-nolife/"},
		},
		Characters: []store.Character{
			{ID: "jibril", NameZh: "吉普莉尔", Names: []string{"ジブリール", "Jibril", "JIBRIL"}, Voice: "田村ゆかり"},
		},
	},
	{
		ID:       "frieren",
		Name:     "葬送のフリーレン",
		NameZh:   "葬送的芙莉莲",
		Keywords: []string{"葬送のフリーレン", "フリーレン"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "葬送のフリーレン"},
			{Type: "news", Keyword: "葬送のフリーレン"},
		},
	},
	{
		ID:       "jujutsu",
		Name:     "呪術廻戦",
		NameZh:   "咒术回战",
		Keywords: []string{"呪術廻戦"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "呪術廻戦"},
			{Type: "news", Keyword: "呪術廻戦"},
		},
	},
	{
		ID:       "mushoku",
		Name:     "無職転生",
		NameZh:   "无职转生",
		Keywords: []string{"無職転生"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "無職転生"},
			{Type: "news", Keyword: "無職転生"},
		},
	},
	{
		ID:       "gridman",
		Name:     "グリッドマン",
		NameZh:   "古立特",
		Keywords: []string{"グリッドマン ユニバース", "グリッドマンユニバース", "SSSS.GRIDMAN", "SSSS.DYNAZENON", "グリッドマン", "GRIDMAN", "ダイナゼノン", "DYNAZENON"},
		Sources: []store.Source{
			{Type: "site", URL: "https://gridman.net/news/"},
			{Type: "prtimes", Keyword: "グリッドマン"},
			{Type: "news", Keyword: "グリッドマン"},
		},
	},
	{
		ID:     "haruhi",
		Name:   "涼宮ハルヒの憂鬱",
		NameZh: "凉宫春日",
		// Bare ハルヒ also names 藤岡ハルヒ of 桜蘭高校ホスト部.
		Keywords: []string{"涼宮ハルヒの憂鬱", "涼宮ハルヒ", "長門有希"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "涼宮ハルヒ"},
			{Type: "news", Keyword: "涼宮ハルヒ"},
		},
	},
	{
		ID:       "steinsgate",
		Name:     "STEINS;GATE",
		NameZh:   "命运石之门",
		Keywords: []string{"STEINS;GATE", "STEINS；GATE", "Steins;Gate", "シュタインズ・ゲート", "シュタインズゲート", "シュタゲ"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "STEINS;GATE"},
			{Type: "news", Keyword: "STEINS;GATE,シュタインズ・ゲート"},
		},
		Characters: []store.Character{
			{ID: "kurisu", NameZh: "牧濑红莉栖", Names: []string{"紅莉栖", "牧瀬", "クリスティーナ", "Kurisu", "KURISU"}, Voice: "今井麻美"},
		},
	},
	{
		ID:       "konosuba",
		Name:     "この素晴らしい世界に祝福を！",
		NameZh:   "为美好的世界献上祝福",
		Keywords: []string{"この素晴らしい世界に祝福を！", "この素晴らしい世界に祝福を!", "この素晴らしい世界に", "このすば"},
		Sources: []store.Source{
			{Type: "site", URL: "https://konosuba.com/news/"},
			{Type: "prtimes", Keyword: "この素晴らしい世界に祝福を"},
			{Type: "news", Keyword: "この素晴らしい世界に祝福を,このすば"},
		},
	},
	{
		ID:       "kaguya",
		Name:     "超かぐや姫！",
		NameZh:   "超辉夜姬",
		Keywords: []string{"超かぐや姫！", "超かぐや姫!", "超かぐや姫"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "超かぐや姫"},
			{Type: "news", Keyword: "超かぐや姫"},
		},
	},
	{
		ID:       "rezero",
		Name:     "Re:ゼロから始める異世界生活",
		NameZh:   "Re:从零开始的异世界生活",
		Keywords: []string{"Re:ゼロから始める異世界生活", "Re：ゼロから始める異世界生活", "ゼロから始める異世界生活", "リゼロ"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "Re:ゼロから始める異世界生活"},
			{Type: "news", Keyword: "Re:ゼロから始める異世界生活,リゼロ"},
		},
	},
	{
		ID:       "bleach",
		Name:     "BLEACH",
		NameZh:   "死神",
		Keywords: []string{"BLEACH", "千年血戦篇"},
		Sources: []store.Source{
			{Type: "site", URL: "https://bleach-anime.com/news/"},
			{Type: "prtimes", Keyword: "BLEACH"},
			{Type: "news", Keyword: "BLEACH"},
		},
	},
	{
		ID:       "makeine",
		Name:     "負けヒロインが多すぎる！",
		NameZh:   "败犬女主太多了！",
		Keywords: []string{"負けヒロインが多すぎる！", "負けヒロインが多すぎる!", "負けヒロインが多すぎる", "マケイン"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "負けヒロインが多すぎる"},
			{Type: "news", Keyword: "負けヒロインが多すぎる,マケイン"},
		},
	},
	{
		ID:     "sao",
		Name:   "ソードアート・オンライン",
		NameZh: "刀剑神域",
		// Bare SAO also matches names spelled in capitals (MISAO, ISAO).
		Keywords: []string{"ソードアート・オンライン", "ソードアートオンライン", "ガンゲイル・オンライン",
			"『SAO』", "「SAO」", "【SAO】", "SAO×", "SAO ×"},
		Sources: []store.Source{
			{Type: "site", URL: "https://www.swordart-online.net/news/"},
			{Type: "prtimes", Keyword: "ソードアート・オンライン"},
			{Type: "news", Keyword: "ソードアート・オンライン"},
		},
	},
	{
		ID:       "overlord",
		Name:     "オーバーロード",
		NameZh:   "OVERLORD",
		Keywords: []string{"オーバーロード"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "オーバーロード"},
			{Type: "news", Keyword: "オーバーロード アニメ"},
		},
	},
	{
		ID:     "psg",
		Name:   "パンティ＆ストッキングwithガーターベルト",
		NameZh: "吊带袜天使",
		// Bare パンスト is the everyday word for tights.
		Keywords: []string{"New PANTY & STOCKING with GARTERBELT", "New PANTY ＆ STOCKING with GARTERBELT",
			"PANTY & STOCKING", "PANTY ＆ STOCKING", "PANTY&STOCKING", "PANTY＆STOCKING",
			"Panty & Stocking", "Panty ＆ Stocking", "Panty&Stocking", "Panty＆Stocking",
			"パンティ&ストッキング", "パンティ＆ストッキング", "パンティ & ストッキング",
			"Newパンスト", "NEWパンスト", "「パンスト」", "『パンスト』"},
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "PANTY & STOCKING with GARTERBELT,パンティ＆ストッキング"},
			{Type: "news", Keyword: "PANTY & STOCKING,Newパンスト", URL: "https://collabo-cafe.com/events/category/panty-and-stocking/,https://collabo-cafe.com/events/category/new-panty-stocking-with-garterbelt/"},
		},
	},
	{
		ID:       "haibara",
		Name:     "灰原哀",
		NameZh:   "灰原哀",
		Keywords: []string{"名探偵コナン", "コナン"},
		// Headlines mostly name the work alone.
		Characters:     []store.Character{{ID: "haibara", NameZh: "灰原哀", Names: []string{"灰原", "哀ちゃん"}, Voice: "林原めぐみ"}},
		CharactersOnly: true,
		Sources: []store.Source{
			{Type: "prtimes", Keyword: "名探偵コナン,名探偵コナン グッズ,灰原哀,名探偵コナン 灰原哀 グッズ"},
			{Type: "news", Keyword: "名探偵コナン,灰原哀", URL: "https://collabo-cafe.com/events/category/detective-conan/,https://collabo-cafe.com/events/category/detective-conan/page/2/,https://collabo-cafe.com/events/category/detective-conan/page/3/"},
		},
	},
}
