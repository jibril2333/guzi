package translate

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rei/guzi/internal/store"
)

// Names fully covered by the glossary never reach the network.
func TestGlossaryOnly(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tr := New(s)
	tr.HTTP = nil // any machine-translation call would panic
	for ja, want := range map[string]string{
		"トレーディング缶バッジ After hanging out ver.": "盲抽吧唧 After hanging out ver.",
		"アクリルスタンド キャラクタービジュアル(戦闘ver.)蒼崎青子":   "亚克力立牌 角色视觉图(战斗ver.)苍崎青子",
		"みにきゃらイラスト ランダム57mmメタリック缶バッジ":        "Q版插图 随机57mm金属质感吧唧",
		"特典｜クリアしおり（第1弾 / 全3種）":               "特典｜透明书签（第1弹 / 全3种）",
		"ぷちっしゅ！": "大眼玩偶 ぷちっしゅ！",
		"トレーディング ちびキャラ グリッター缶バッジ":      "盲抽 Q版角色 闪粉吧唧",
		"フェルト パーツ付きBIGアクリルスタンド":        "菲鲁特 附配件大号亚克力立牌",
		"アインズ アクリルスタンド":                "安兹 亚克力立牌",
		"虎杖悠仁 アクセサリー (リング + ネックレス)":    "虎杖悠仁 饰品 (戒指 + 项链)",
		"アクリルスタンドと缶バッジ":                "亚克力立牌和吧唧",
		"ボウリングバッグ":                     "保龄球包",
		"ラム ホログラム缶バッジ":                 "拉姆 镭射吧唧",
		"シンク・ニルヴァレン 場面写缶バッジ3個セット":      "辛克·尼尔巴连 剧照吧唧3个套装",
		"アクリルスタンド レム&ラム":               "亚克力立牌 雷姆&拉姆",
		"描き下ろしイラスト ジオラマアクリルスタンド 久遠寺有珠": "新绘插图 场景亚克力立牌 久远寺有珠",
	} {
		if got := tr.ZH(context.Background(), ja); got != want {
			t.Errorf("ZH(%q) = %q, want %q", ja, got, want)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Only the piece the glossary leaves over is sent, once; a refusal leaves the
// Japanese in place and stops further requests for a while.
func TestMachine(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	// Whole names cached by earlier versions no longer count.
	if err := s.PutTranslation(ctx, "ほげほげ 缶バッジ", "ほげほげ 罐徽章", "partial"); err != nil {
		t.Fatal(err)
	}
	var asked []string
	status := http.StatusOK
	tr := New(s)
	tr.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query().Get("q")
		asked = append(asked, q)
		return &http.Response{StatusCode: status, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`[[["某某","%s"]]]`, q)))}, nil
	})}
	for _, ja := range []string{"ほげほげ 缶バッジ", "ほげほげ 缶バッジ", "ほげほげ アクリルスタンド"} {
		if got := tr.ZH(ctx, ja); !strings.HasPrefix(got, "某某 ") {
			t.Errorf("ZH(%q) = %q", ja, got)
		}
	}
	if len(asked) != 1 || asked[0] != "ほげほげ" {
		t.Errorf("asked %q", asked)
	}

	asked, status = nil, http.StatusTooManyRequests
	for _, ja := range []string{"ふがふが 缶バッジ", "ぴよぴよ 缶バッジ"} {
		if got, want := tr.ZH(ctx, ja), strings.Fields(ja)[0]+" 吧唧"; got != want {
			t.Errorf("ZH(%q) = %q, want %q", ja, got, want)
		}
	}
	if len(asked) != 1 {
		t.Errorf("asked %q after a refusal", asked)
	}
}
