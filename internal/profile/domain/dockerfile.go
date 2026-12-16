package domain

import (
	"bufio"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	argRe    = regexp.MustCompile(`(?im)^\s*ARG\s+([A-Za-z_][A-Za-z0-9_]*)`)
	escapeRe = regexp.MustCompile("(?m)\\A(?:#.*\\n)*?#\\s*escape\\s*=\\s*([\\\\`])")
)

// UsedBuildArgs は、ビルドの引数（KEY=VALUE）のうち Dockerfile が ARG で宣言しているものだけを、元の順で返す（POL-0102）。
// 宣言は物理行で探し、KEY との照合は大文字・小文字を区別する。
func UsedBuildArgs(dockerfile []byte, buildArgs []string) []string {
	declared := map[string]bool{}
	for _, m := range argRe.FindAllStringSubmatch(string(dockerfile), -1) {
		declared[m[1]] = true
	}
	var out []string
	for _, a := range buildArgs {
		k, _, _ := strings.Cut(a, "=")
		if declared[k] {
			out = append(out, a)
		}
	}
	return out
}

// ExternalImages は、Dockerfile が使う外部のイメージ（FROM と COPY --from=）を、出てきた順に重複なく返す（POL-0102・REQ-0003-10）。
// buildArgs はビルドに渡す引数（UsedBuildArgs の結果）で、最初の FROM で変数を上書きする。
func ExternalImages(dockerfile []byte, buildArgs []string) []string {
	vars := map[string]string{}
	stages := map[string]bool{}
	seen := map[string]bool{}
	var out []string
	add := func(img string) {
		img = expand(img, vars)
		l := strings.ToLower(img)
		switch {
		case img == "", strings.Contains(img, "$"), stages[l], l == "scratch",
			strings.HasPrefix(l, "localhost/koya/"), strings.HasPrefix(l, "koya/"), seen[img]:
			return
		}
		if _, err := strconv.Atoi(img); err == nil {
			return
		}
		seen[img] = true
		out = append(out, img)
	}
	sawFrom := false
	for _, line := range logicalLines(dockerfile) {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		switch strings.ToUpper(f[0]) {
		case "ARG":
			if sawFrom || len(f) < 2 {
				continue
			}
			if k, v, ok := strings.Cut(f[1], "="); ok {
				vars[k] = strings.Trim(v, `"'`)
			}
		case "FROM":
			if !sawFrom {
				sawFrom = true
				for _, a := range buildArgs {
					if k, v, ok := strings.Cut(a, "="); ok {
						vars[k] = v
					}
				}
			}
			rest := f[1:]
			for len(rest) > 0 && strings.HasPrefix(rest[0], "--") {
				rest = rest[1:]
			}
			if len(rest) == 0 {
				continue
			}
			add(rest[0])
			if len(rest) >= 3 && strings.EqualFold(rest[1], "AS") {
				stages[strings.ToLower(rest[2])] = true
			}
		case "COPY":
			for _, x := range f[1:] {
				if !strings.HasPrefix(x, "--") {
					break
				}
				if v, ok := strings.CutPrefix(x, "--from="); ok {
					add(v)
				}
			}
		}
	}
	return out
}

// expand はイメージの中の ${KEY} と $KEY を変数の値に置き換える。
// 変数は名前の長い順（同じ長さなら名前の文字列の順）に、変数ごとに ${KEY}、$KEY の順で置き換える（POL-0102 の (4)。人が決めた順）。
func expand(img string, vars map[string]string) string {
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		img = strings.ReplaceAll(img, "${"+k+"}", vars[k])
		img = strings.ReplaceAll(img, "$"+k, vars[k])
	}
	return img
}

// logicalLines は Dockerfile を、継続の文字（既定は \、# escape=` なら `）でつないだ論理行に分ける（POL-0102 の (1)）。
func logicalLines(dockerfile []byte) []string {
	text := strings.ReplaceAll(string(dockerfile), "\r\n", "\n")
	esc := "\\"
	if m := escapeRe.FindStringSubmatch(text); m != nil {
		esc = m[1]
	}
	var out []string
	var cur strings.Builder
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimRight(l, " \t")
		if strings.HasPrefix(strings.TrimSpace(t), "#") {
			continue // コメントは継続の途中でも飛ばす
		}
		if strings.HasSuffix(t, esc) {
			cur.WriteString(strings.TrimSuffix(t, esc))
			cur.WriteString(" ")
			continue
		}
		cur.WriteString(t)
		out = append(out, cur.String())
		cur.Reset()
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// KeepBaseImage は、Windows コンテナ用の base の Dockerfile から、今のホストのベースイメージ（残すイメージ）を求める（POL-0105 の (2)）。
// 物理行を上から見て、語が 2 つ以上で 1 つ目が FROM の最初の行の、-- で始まらない最初の語の ${KEY}・$KEY をビルドの引数の値に置き換える。
// 論理行・ARG の既定は使わない。行は bufio.Scanner で読む（長すぎる行があればそこで黙ってやめる）。
func KeepBaseImage(dockerfile []byte, buildArgs []string) string {
	sc := bufio.NewScanner(strings.NewReader(string(dockerfile)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 || !strings.EqualFold(f[0], "FROM") {
			continue
		}
		img := ""
		for _, x := range f[1:] {
			if !strings.HasPrefix(x, "--") {
				img = x
				break
			}
		}
		for _, a := range buildArgs {
			if k, v, ok := strings.Cut(a, "="); ok {
				img = strings.ReplaceAll(img, "${"+k+"}", v)
				img = strings.ReplaceAll(img, "$"+k, v)
			}
		}
		return img
	}
	return ""
}
