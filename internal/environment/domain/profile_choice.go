package domain

import (
	"bufio"
	"io"
	"strings"
)

// ProfileNameFrom は .koya ファイルの中身から名前を読む（POL-0001）。
// 前後の空白を取って空でなく # で始まらない最初の行（無い・読み進められなければ空）。
func ProfileNameFrom(r io.Reader) string {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}

// DefaultProfile は Linux コンテナの既定のプロファイルを決める（POL-0001）。
// 作業ディレクトリから最上位まで親へ、各ディレクトリの .koya を readName で読み、無ければ KOYA_PROFILE、無ければ base。
func DefaultProfile(wd WorkDir, getenv func(string) string, readName func(path string) string, ops PathOps) string {
	for dir := string(wd); ; dir = ops.Dir(dir) {
		if name := readName(ops.Join(dir, ".koya")); name != "" {
			return name
		}
		if parent := ops.Dir(dir); parent == dir {
			break
		}
	}
	if p := getenv("KOYA_PROFILE"); p != "" {
		return p
	}
	return "base"
}

// DefaultWinProfile は Windows コンテナの既定のプロファイル（KOYA_WIN_PROFILE、無ければ base。.koya は見ない）。
func DefaultWinProfile(getenv func(string) string) string {
	if p := getenv("KOYA_WIN_PROFILE"); p != "" {
		return p
	}
	return "base"
}
