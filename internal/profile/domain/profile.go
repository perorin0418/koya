package domain

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Source はプロファイルの出どころ。
type Source string

const (
	Builtin Source = "builtin" // koya の実行ファイルに同梱
	User    Source = "user"    // 利用者の置き場所
)

// Profile はプロファイル（集約）。読み込んだ時点の内容と親を持つ。
type Profile struct {
	Name     string
	Source   Source
	Path     string            // 利用者のプロファイルならフォルダーのパス
	Files    map[string][]byte // 内容（/ で区切った相対パス → 中身。INV-0104）
	Parent   string            // 親のプロファイルの名前（無ければ空。INV-0105）
	Overrode bool              // 同梱のものを上書きしたか（INV-0103）
}

var (
	nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)
	fromRe = regexp.MustCompile(`(?i)^\s*FROM\s+(?:--\S+\s+)*(?:localhost/)?koya/([a-z0-9][a-z0-9_.-]*)(?::latest)?(?:\s|$)`)
)

// ValidName はプロファイルの名前として使えるかを返す（INV-0101）。
func ValidName(name string) bool { return nameRe.MatchString(name) }

// InvalidNameError は名前の規則に合わないときのエラー（REQ-0003-01）。
func InvalidNameError(name string) error {
	return fmt.Errorf("プロファイル名 %q は使えません（英小文字・数字・_ . - のみ）", name)
}

// NotFoundError はプロファイルが同梱にも利用者の置き場所にも無いときのエラー（REQ-0003-02）。names はプロファイルの一覧。
func NotFoundError(name string, names []string) error {
	return fmt.Errorf("プロファイル %q がありません（使えるもの: %s）", name, strings.Join(names, ", "))
}

// CycleError は親をたどって同じプロファイルに戻ったときのエラー（INV-0105・REQ-0003-05）。
func CycleError(name string) error {
	return fmt.Errorf("プロファイル %q の FROM koya/... が循環しています", name)
}

// NewProfile は読み込んだ内容からプロファイルを作り、親を Dockerfile から決める（INV-0105）。
func NewProfile(name string, src Source, path string, files map[string][]byte, overrode bool) *Profile {
	return &Profile{Name: name, Source: src, Path: path, Files: files, Overrode: overrode, Parent: ParentOf(files["Dockerfile"])}
}

// Dockerfile は内容の Dockerfile の中身（無ければ nil）。
func (p *Profile) Dockerfile() []byte { return p.Files["Dockerfile"] }

// ParentOf は Dockerfile の物理行を上から見て、FROM [localhost/]koya/<名前>[:latest] に最初に当たった行の名前を返す（INV-0105）。
// 行は bufio.Scanner で読む（行末の \r は除き、長すぎる行があればそこで黙ってやめる）。
func ParentOf(dockerfile []byte) string {
	sc := bufio.NewScanner(strings.NewReader(string(dockerfile)))
	for sc.Scan() {
		if m := fromRe.FindStringSubmatch(sc.Text()); m != nil {
			return m[1]
		}
	}
	return ""
}

// UserFileName は利用者のプロファイルのファイルの名前（相対パスが . で始まれば、先頭の . を 1 つ取る。INV-0104）。
func UserFileName(rel string) string { return strings.TrimPrefix(rel, ".") }

// ComputeHash は内容のハッシュを求める（INV-0111）。parent は親の内容のハッシュ（親が無ければ空）。
func ComputeHash(files map[string][]byte, buildArgs []string, parent ContentHash) ContentHash {
	h := sha256.New()
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(h, "%s\x00%d\x00", k, len(files[k]))
		h.Write(files[k])
	}
	args := append([]string(nil), buildArgs...)
	sort.Strings(args)
	for _, a := range args {
		fmt.Fprintf(h, "arg\x00%s\x00", a)
	}
	if parent != "" {
		fmt.Fprintf(h, "parent\x00%s", parent)
	}
	return ContentHash(hex.EncodeToString(h.Sum(nil))[:16])
}

// SortedNames は名前の集まりを、重複を除いて文字列の順に並べる（INV-0106）。
func SortedNames(set map[string]bool) []string {
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
