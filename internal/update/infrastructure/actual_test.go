package infrastructure

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// actualQ は、テストが確かめた実際の値を「実際: <項目>=<値>」の <値> にする（sdh が受領証に合格の根拠として残す）。
// 改行を含む値は、%q で 1 行に詰めると読めないので、actualMulti で複数行にする。改行を含まない値は %q のまま。
func actualQ(v any) string {
	if s, ok := actualMulti(v); ok {
		return s
	}
	return fmt.Sprintf("%q", v)
}

// actualMulti は、改行を含む値（文字列・バイト列・error、それらのスライス・マップ）を複数行にする。改行を含まなければ ok は false。
// 文字列は、行数と末尾の改行の有無を書いてから、1 行ずつ「| 」に続けて出す。スライスは要素ごとに [番号]、マップはキーの順に「キー:」を前に置く。
func actualMulti(v any) (string, bool) {
	if !hasNewline(v) {
		return "", false
	}
	var b strings.Builder
	writeMulti(&b, v, "")
	return b.String(), true
}

func hasNewline(v any) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, "\n")
	case []byte:
		return strings.Contains(string(x), "\n")
	case error:
		return x != nil && strings.Contains(fmt.Sprint(x), "\n")
	case []string:
		for _, e := range x {
			if hasNewline(e) {
				return true
			}
		}
	case [][]string:
		for _, e := range x {
			if hasNewline(e) {
				return true
			}
		}
	case map[string]string:
		for _, e := range x {
			if hasNewline(e) {
				return true
			}
		}
	}
	return false
}

func writeMulti(b *strings.Builder, v any, indent string) {
	switch x := v.(type) {
	case string:
		writeText(b, x, indent)
	case []byte:
		writeText(b, string(x), indent)
	case error:
		writeText(b, fmt.Sprint(x), indent)
	case []string:
		fmt.Fprintf(b, "（%d 個）", len(x))
		for i, e := range x {
			fmt.Fprintf(b, "\n%s[%d] ", indent, i)
			writeItem(b, e, indent+"    ")
		}
	case [][]string:
		fmt.Fprintf(b, "（%d 個）", len(x))
		for i, e := range x {
			fmt.Fprintf(b, "\n%s[%d] ", indent, i)
			writeItem(b, e, indent+"    ")
		}
	case map[string]string:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintf(b, "（%d 個）", len(x))
		for _, k := range keys {
			fmt.Fprintf(b, "\n%s%q: ", indent, k)
			writeItem(b, x[k], indent+"    ")
		}
	}
}

// writeItem は、改行を含めば複数行に、含まなければ %q で書く。
func writeItem(b *strings.Builder, v any, indent string) {
	if hasNewline(v) {
		writeMulti(b, v, indent)
		return
	}
	fmt.Fprintf(b, "%q", v)
}

// writeText は、改行を含む文字列を「（N 行・末尾に改行あり）」と、1 行ずつの「| 」に続く行で書く。
// 改行がすべて CRLF なら注記にまとめる（LF と混ざっていれば、行の末尾の CR を \r と書く）。
// タブ・CR などの制御文字と、表示されない文字は \t・\r・\xNN・\uNNNN・\UNNNNNNNN と、UTF-8 として正しくないバイトは \xNN と書く。
// そう書いた文字があり、値に \ もあるときだけ、\ を \\ と書いて注記する（Windows のパスなど、\ だけの値はそのまま読めるように）。
func writeText(b *strings.Builder, s, indent string) {
	var notes []string
	if strings.Count(s, "\r\n") == strings.Count(s, "\n") {
		notes = append(notes, "改行は CRLF")
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	if strings.HasSuffix(s, "\n") {
		s = s[:len(s)-1]
		notes = append(notes, "末尾に改行あり")
	} else {
		notes = append(notes, "末尾に改行なし")
	}
	escBS := strings.Contains(s, `\`) && needsEscape(s)
	if escBS {
		notes = append(notes, `\ は \\ と書く`)
	}
	lines := strings.Split(s, "\n")
	fmt.Fprintf(b, "（%d 行・%s）", len(lines), strings.Join(notes, "・"))
	for _, l := range lines {
		b.WriteString("\n" + indent + "| ")
		for l != "" {
			r, n := utf8.DecodeRuneInString(l)
			switch {
			case r == utf8.RuneError && n == 1:
				fmt.Fprintf(b, `\x%02x`, l[0])
			case r == '\\' && escBS:
				b.WriteString(`\\`)
			case r == '\t':
				b.WriteString(`\t`)
			case r == '\r':
				b.WriteString(`\r`)
			case r < 0x20 || r == 0x7f:
				fmt.Fprintf(b, `\x%02x`, r)
			case r > 0xffff && !isShown(r):
				fmt.Fprintf(b, `\U%08x`, r)
			case !isShown(r):
				fmt.Fprintf(b, `\u%04x`, r)
			default:
				b.WriteRune(r)
			}
			l = l[n:]
		}
	}
}

// isShown は、文字をそのまま出してよいか（表示される文字か、半角・全角の空白）。
func isShown(r rune) bool {
	return unicode.IsPrint(r) || r == ' ' || r == '\u3000'
}

// needsEscape は、writeText が \ で始まる書き方に置き換える文字（改行を除く）を含むか。
func needsEscape(s string) bool {
	for s != "" {
		r, n := utf8.DecodeRuneInString(s)
		if r != '\n' && ((r == utf8.RuneError && n == 1) || r < 0x20 || r == 0x7f || !isShown(r)) {
			return true
		}
		s = s[n:]
	}
	return false
}
