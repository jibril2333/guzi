package translate

import (
	"context"
	"path/filepath"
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
		"ラム ホログラム缶バッジ":                 "拉姆 镭射吧唧",
		"アクリルスタンド レム&ラム":               "亚克力立牌 雷姆&拉姆",
		"描き下ろしイラスト ジオラマアクリルスタンド 久遠寺有珠": "新绘插图 场景亚克力立牌 久远寺有珠",
	} {
		if got := tr.ZH(context.Background(), ja); got != want {
			t.Errorf("ZH(%q) = %q, want %q", ja, got, want)
		}
	}
}
