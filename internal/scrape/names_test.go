package scrape

import (
	"testing"

	"github.com/rei/guzi/internal/store"
)

var haibara = &store.Character{Names: []string{"灰原", "哀ちゃん"}, Voice: "林原めぐみ"}

func TestMentions(t *testing.T) {
	const head = `<html><body><article><h1>名探偵コナンの新商品が発売!</h1>`
	for name, c := range map[string]struct {
		title, body string
		want        bool
	}{
		"headline":      {"『名探偵コナン』灰原哀のフィギュアが登場", "", true},
		"line-up":       {"名探偵コナンの新商品が発売!", `<p>江戸川コナン・灰原哀・安室透の全8種</p>`, true},
		"product":       {"名探偵コナンの新商品が発売!", `<h3>コナン&amp;灰原セット(メンズ)</h3><p>3,300円(税込)</p>`, true},
		"nowhere":       {"名探偵コナンの新商品が発売!", `<p>江戸川コナン・安室透の全2種</p>`, false},
		"cast":          {"名探偵コナンの新刊が発売!", `<table><tr><th>灰原哀</th><td>林原めぐみ</td></tr></table>`, false},
		"cast line":     {"名探偵コナンの新刊が発売!", `<p>灰原哀役 林原めぐみ</p>`, false},
		"other article": {"名探偵コナン くじ発売!", `<a href="/x"><h3>名探偵コナン × しまむら</h3><div class="card-excerpt">「コナンと灰原」のセットです。</div></a>`, false},
	} {
		p := page(t, head+c.body+`</article></body></html>`)
		if got := mentions(Candidate{Title: c.title, Pages: []Page{p}}, haibara); got != c.want {
			t.Errorf("%s: mentions = %v, want %v\n%s", name, got, c.want, p.Text)
		}
	}
}
