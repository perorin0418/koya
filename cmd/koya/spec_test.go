package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// specBlock は機能仕様の受入基準 id の then に、字下げして書いた文（「次の文がそのまま出て」の文）を返す。
// 文の行は 8 文字の空白で字下げされている。空行も含め、最初の字下げの塊を、字下げを除き、各行の末尾に改行を付けて返す。
// n 番目（0 から）の塊を取るときは specBlockN を使う。
func specBlock(t *testing.T, id string) string { return specBlockN(t, id, 0) }

func specBlockN(t *testing.T, id string, n int) string {
	t.Helper()
	feat := "FEAT-" + strings.Split(id, "-")[1]
	b, err := os.ReadFile(filepath.Join("..", "..", "spec", "features", feat+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	ls := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	start := -1
	for i, l := range ls {
		if l == "  - id: "+id {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("%s が仕様にありません", id)
	}
	// then: の位置
	i := start + 1
	for ; i < len(ls) && !strings.HasPrefix(ls[i], "  - id: "); i++ {
		if strings.HasPrefix(ls[i], "    then:") {
			break
		}
	}
	var blocks [][]string
	var cur []string
	flush := func() {
		for len(cur) > 0 && cur[len(cur)-1] == "" {
			cur = cur[:len(cur)-1]
		}
		if len(cur) > 0 {
			blocks = append(blocks, cur)
		}
		cur = nil
	}
	for i++; i < len(ls) && (ls[i] == "" || strings.HasPrefix(ls[i], "      ")); i++ {
		l := ls[i]
		switch {
		case strings.HasPrefix(l, "        "):
			cur = append(cur, strings.TrimPrefix(l, "        "))
		case l == "" && len(cur) > 0:
			cur = append(cur, "")
		case l == "":
		default:
			flush()
		}
	}
	flush()
	if n >= len(blocks) {
		t.Fatalf("%s の then に %d 番目の字下げの文がありません", id, n)
	}
	return strings.Join(blocks[n], "\n") + "\n"
}

func TestSpecBlockReadsUsage(t *testing.T) {
	if got := specBlock(t, "AC-0001-09"); got != containerUsage {
		t.Errorf("specBlock = %q", got)
	}
}
