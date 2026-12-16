package application

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/profile/domain"
	"github.com/perorin0418/koya/internal/profile/infrastructure"
)

// reply は偽のエンジンの応答。
type reply struct {
	out    string
	stderr string
	code   int
}

// fakeEngine はプロセスの中で動く偽のエンジン（渡された引数を記録し、handle の応答を返す）。
// 失敗の文は本物（engine の infrastructure.Runner）と同じ形にする。
type fakeEngine struct {
	bin     string
	calls   [][]string
	handle  func(args []string) reply
	onBuild func(dir string) // build のときに、最後の引数（一時ディレクトリ）を渡して呼ぶ
	// labels は、nil でなければ build の --label koya.hash を -t のイメージごとに覚え、image inspect --format に返す。
	labels map[string]string
}

func (f *fakeEngine) respond(args []string) reply {
	if f.labels != nil {
		switch {
		case args[0] == "build":
			var img, hash string
			for i := 0; i+1 < len(args); i++ {
				if args[i] == "-t" {
					img = args[i+1]
				}
				if args[i] == "--label" && strings.HasPrefix(args[i+1], "koya.hash=") {
					hash = strings.TrimPrefix(args[i+1], "koya.hash=")
				}
			}
			f.labels[img] = hash
		case len(args) == 5 && args[0] == "image" && args[1] == "inspect" && args[2] == "--format":
			if v, ok := f.labels[args[4]]; ok {
				return reply{out: v + "\n"}
			}
			return reply{code: 1}
		}
	}
	if f.handle != nil {
		return f.handle(args)
	}
	return reply{}
}

func (f *fakeEngine) Output(args ...string) (string, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	if args[0] == "build" && f.onBuild != nil {
		f.onBuild(args[len(args)-1])
	}
	rep := f.respond(args)
	if rep.code != 0 {
		msg := strings.TrimSpace(rep.stderr)
		if msg == "" {
			msg = fmt.Sprintf("exit status %d", rep.code)
		}
		return rep.out, fmt.Errorf("%s %s: %s", f.bin, args[0], msg)
	}
	return rep.out, nil
}
func (f *fakeEngine) Quiet(args ...string) error { _, err := f.Output(args...); return err }
func (f *fakeEngine) Run(args ...string) error {
	f.calls = append(f.calls, append([]string(nil), args...))
	if args[0] == "build" && f.onBuild != nil {
		f.onBuild(args[len(args)-1])
	}
	if rep := f.respond(args); rep.code != 0 {
		return fmt.Errorf("%s %s に失敗しました: exit status %d", f.bin, args[0], rep.code)
	}
	return nil
}
func (f *fakeEngine) Command(args ...string) *exec.Cmd { return nil }
func (f *fakeEngine) Exec(args ...string) error        { return errors.New("exec") }

// joined は記録した呼び出しを、引数を空白でつないだ行にする。
func (f *fakeEngine) joined() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

// named は最初の引数が name の呼び出しだけを返す。
func (f *fakeEngine) named(name string) []string {
	var out []string
	for _, c := range f.calls {
		if c[0] == name {
			out = append(out, strings.Join(c, " "))
		}
	}
	return out
}

// buildTags は build の -t の値を順に返す。
func (f *fakeEngine) buildTags() []string {
	var out []string
	for _, c := range f.calls {
		if c[0] == "build" {
			out = append(out, c[2])
		}
	}
	return out
}

// newLinuxEngine は podman の偽物につなぐ Linux コンテナ用のエンジン。
func newLinuxEngine(f *fakeEngine) *engapp.Engine {
	f.bin = "podman"
	e := engapp.NewEngine(f, engdomain.Podman, false, false)
	e.Stderr = &bytes.Buffer{}
	return e
}

// newWindowsEngine は docker.exe の偽物につなぐ Windows コンテナ用のエンジン。
func newWindowsEngine(f *fakeEngine) *engapp.Engine {
	f.bin = "docker.exe"
	e := engapp.NewEngine(f, engdomain.Docker, false, true)
	e.Stderr = &bytes.Buffer{}
	return e
}

// inspectFails は image inspect を終了コード 1 で終わらせ、ほかは成功させる。
func inspectFails(args []string) reply {
	if args[0] == "image" && args[1] == "inspect" {
		return reply{code: 1}
	}
	return reply{}
}

// cfgDir は一時ディレクトリの設定ディレクトリ <cfg>/koya を作り、files（<cfg>/koya からの / 区切りのパス → 中身）を書く。
func cfgDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "koya")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range files {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(p)), body)
	}
	return dir
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// linuxStore は同梱のプロファイルと <cfg> の利用者の置き場所を使う、Linux コンテナ用の置き場。
func linuxStore(cfg string) *Store {
	return NewStoreWith(domain.LinuxSettings(), infrastructure.DefaultBuiltin(),
		domain.UserProfileDirs(cfg, domain.LinuxTarget, filepath.Join))
}

// newService はイメージの用意を作る（知らせは buf に出す）。一時ディレクトリの置き場所も一時ディレクトリにする。
func newService(t *testing.T, store *Store, e *engapp.Engine, noCache bool) (*ImageService, *bytes.Buffer) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	s := NewImageService(store, e, noCache)
	buf := &bytes.Buffer{}
	s.Stderr = buf
	return s, buf
}

// tmpLeft は TMPDIR の下に残っているものの名前を返す。
func tmpLeft(t *testing.T) []string {
	t.Helper()
	ents, err := os.ReadDir(os.Getenv("TMPDIR"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// readTree は dir の下のファイルを、/ 区切りの相対パス → 中身にする。
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	return out
}

func isRoot() bool { return os.Geteuid() == 0 }

func defaultBuiltin() infrastructure.Builtin { return infrastructure.DefaultBuiltin() }
