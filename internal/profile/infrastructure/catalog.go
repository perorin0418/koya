// Package infrastructure は、プロファイルのファイル（同梱のものと利用者の置き場所のもの）を読む。
package infrastructure

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/perorin0418/koya/internal/profile/domain"
	"github.com/perorin0418/koya/profiles"
)

// Builtin は koya の実行ファイルに埋め込んだ同梱のプロファイル（INV-0102）。
// FS は <系統のフォルダー>/<名前>/... を持つ（本物は profiles.FS で、系統のフォルダーは linux と win）。
type Builtin struct {
	FS fs.FS
}

// DefaultBuiltin は koya の実行ファイルに埋め込んだ同梱のプロファイルを返す。
func DefaultBuiltin() Builtin { return Builtin{FS: profiles.FS} }

// builtinDir は系統の同梱のフォルダー（旧版の profiles-linux・profiles-win に当たる）。
func builtinDir(t domain.ContainerTarget) string {
	if t == domain.WindowsTarget {
		return "win"
	}
	return "linux"
}

// Names は同梱の系統のフォルダーの直下のフォルダーのうち、名前の規則に合うもの（Dockerfile の有無は見ない。INV-0106）。
func (b Builtin) Names(t domain.ContainerTarget) []string {
	var out []string
	ents, err := fs.ReadDir(b.FS, builtinDir(t))
	if err != nil {
		return nil
	}
	for _, e := range ents {
		if e.IsDir() && domain.ValidName(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Has は同梱の <名前>/Dockerfile があるかを返す（REQ-0003-02 の (2)）。
func (b Builtin) Has(t domain.ContainerTarget, name string) bool {
	_, err := fs.Stat(b.FS, path.Join(builtinDir(t), name, "Dockerfile"))
	return err == nil
}

// Files は同梱のプロファイルの内容を読む（. で始まる名前もそのまま。INV-0104）。
func (b Builtin) Files(t domain.ContainerTarget, name string) (map[string][]byte, error) {
	root := path.Join(builtinDir(t), name)
	return readFiles(b.FS, root, func(rel string) string { return rel })
}

// UserPath は利用者の置き場所を順に見て、<置き場所>/<名前>/Dockerfile が（os.Stat で）ある最初のフォルダーを返す（無ければ空。INV-0103）。
func UserPath(dirs []string, name string) string {
	for _, d := range dirs {
		p := filepath.Join(d, name)
		if _, err := os.Stat(filepath.Join(p, "Dockerfile")); err == nil {
			return p
		}
	}
	return ""
}

// UserNames は利用者の置き場所の直下のフォルダー（シンボリックリンクはたどらない）のうち、
// 名前の規則に合い Dockerfile が（os.Stat で）あるもの（INV-0106）。置き場所が無い・読めなければ、そこからは何も入れない。
func UserNames(dirs []string) []string {
	var out []string
	for _, d := range dirs {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() || !domain.ValidName(e.Name()) {
				continue
			}
			if _, err := os.Stat(filepath.Join(d, e.Name(), "Dockerfile")); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	return out
}

// UserFiles は利用者のプロファイルの内容を読む（相対パスの先頭の . を 1 つ取る。INV-0104）。
// エラーの文の中のパスは、プロファイルのフォルダーからの / で区切った相対パスになる。
func UserFiles(dir string) (map[string][]byte, error) {
	return readFiles(os.DirFS(dir), ".", domain.UserFileName)
}

// readFiles は root の下を名前の順にたどり、通常のファイルだけを読む（REQ-0003-04）。
// 名前が同じになったときは、遅く読んだものの中身を残す。
func readFiles(fsys fs.FS, root string, rename func(rel string) string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		rel := p
		if root != "." {
			rel = strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		}
		files[rename(rel)] = b
		return nil
	})
	return files, err
}
