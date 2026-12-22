//go:build !windows

package application

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"testing"

	"github.com/perorin0418/koya/internal/profile/domain"
)

// AC-0003-06：一時ディレクトリに書き出すファイル・フォルダーと権限（先頭の . を取る、シンボリックリンクは入れない）。
func TestAC_0003_06_BuildContextFiles(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	cfg := cfgDir(t, map[string]string{
		"profiles-linux/p/Dockerfile":    fromScratch,
		"profiles-linux/p/.dockerignore": "x\n",
		"profiles-linux/p/sub/run.sh":    "echo\n",
		"profiles-linux/p/sub/.keep":     "",
	})
	p := filepath.Join(cfg, "profiles-linux", "p")
	if err := os.Chmod(filepath.Join(p, "sub", "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	writeFile(t, outside, "o\n")
	if err := os.Symlink(outside, filepath.Join(p, "link")); err != nil {
		t.Fatal(err)
	}
	var seen []string
	var dir, dirMode string
	f := &fakeEngine{handle: inspectFails, onBuild: func(d string) {
		dir = d
		if info, err := os.Stat(d); err == nil {
			dirMode = info.Mode().String()
		}
		_ = filepath.WalkDir(d, func(path string, e os.DirEntry, err error) error {
			if err != nil || path == d {
				return err
			}
			info, _ := e.Info()
			rel, _ := filepath.Rel(d, path)
			seen = append(seen, rel+" "+info.Mode().String())
			return nil
		})
	}}
	s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err := s.BuildAll([]string{"p"})
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(seen)
	t.Logf("実際: 書き出したファイルと権限=%s", actualQ(seen))
	t.Logf("実際: 一時ディレクトリ=%s", actualQ(filepath.Base(dir)))
	_, statErr := os.Stat(dir)
	t.Logf("実際: ビルドの後の一時ディレクトリの有無のエラー=%v", statErr)
	want := []string{"Dockerfile -rw-r--r--", "dockerignore -rw-r--r--", "sub drwxr-xr-x", "sub/.keep -rw-r--r--", "sub/run.sh -rw-r--r--"}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("got %q", seen)
	}
	if !strings.HasPrefix(filepath.Base(dir), "koya-build-") {
		t.Errorf("dir %q", dir)
	}
	t.Logf("実際: 一時ディレクトリそのものの権限=%s", dirMode)
	if dirMode != "drwx------" {
		t.Errorf("一時ディレクトリの権限 %q", dirMode)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("一時ディレクトリが残っている: %v", err)
	}
}

// AC-0003-46：先頭の . を取った結果、名前が同じになったら、遅く読んだものの中身を残す。
func TestAC_0003_46_DotCollision(t *testing.T) {
	cfg := cfgDir(t, map[string]string{
		"profiles-linux/p/Dockerfile": fromScratch,
		"profiles-linux/p/x":          "1\n",
		"profiles-linux/p/.x":         "2\n",
		"profiles-linux/p/-a":         "3\n",
		"profiles-linux/p/.-a":        "4\n",
	})
	var got map[string]string
	f := &fakeEngine{handle: inspectFails, onBuild: func(d string) { got = readTree(t, d) }}
	s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err := s.BuildAll([]string{"p"})
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 書き出したファイルと中身=%s", actualQ(got))
	if want := map[string]string{"Dockerfile": fromScratch, "x": "1\n", "-a": "4\n"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

// AC-0003-47：読めないフォルダーはそのエラー。Dockerfile がシンボリックリンクなら、内容に Dockerfile が無いままビルドする。
func TestAC_0003_47_UnreadableAndSymlinkDockerfile(t *testing.T) {
	if isRoot() {
		t.Skip("ルートでは権限 0000 でも読める")
	}
	cfg := cfgDir(t, map[string]string{"profiles-linux/p/Dockerfile": fromScratch, "profiles-linux/p/sub/f": "f\n"})
	sub := filepath.Join(cfg, "profiles-linux", "p", "sub")
	if err := os.Chmod(sub, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o755) })
	f := &fakeEngine{handle: inspectFails}
	s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	errP := s.BuildAll([]string{"p"})
	t.Logf("実際: p のエラー=%v", errP)
	t.Logf("実際: エンジンに渡した build=%s", actualQ(f.named("build")))
	if err := errP; err == nil || err.Error() != "open sub: permission denied" {
		t.Errorf("got %v", err)
	}
	if b := f.named("build"); len(b) != 0 {
		t.Errorf("build を出さないはず: %q", b)
	}

	outside := filepath.Join(t.TempDir(), "Dockerfile")
	writeFile(t, outside, fromScratch)
	q := filepath.Join(cfg, "profiles-linux", "q")
	if err := os.MkdirAll(q, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(q, "Dockerfile")); err != nil {
		t.Fatal(err)
	}
	var files map[string]string
	f = &fakeEngine{handle: inspectFails, onBuild: func(d string) { files = readTree(t, d) }}
	s, buf := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	errQ := s.BuildAll([]string{"q"})
	t.Logf("実際: q のエラー=%v", errQ)
	if err := errQ; err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	t.Logf("実際: 書き出したファイルと中身=%s", actualQ(files))
	if buf.String() != "koya: イメージ localhost/koya/q:latest をビルドします（user）\n" || len(f.named("build")) != 1 {
		t.Errorf("stderr %q, calls %q", buf.String(), f.joined())
	}
	if _, ok := files["Dockerfile"]; ok {
		t.Errorf("Dockerfile は無いはず: %q", files)
	}
}

// AC-0003-24：読めないプロファイルの行（エラーの文と空のセル）。ほかの行は出る。
func TestAC_0003_24_UnreadableProfileRow(t *testing.T) {
	if isRoot() {
		t.Skip("ルートでは権限 0000 でも読める")
	}
	cfg := cfgDir(t, map[string]string{"profiles-linux/bad/Dockerfile": fromScratch, "profiles-linux/bad/secret": "s\n"})
	if err := os.Chmod(filepath.Join(cfg, "profiles-linux", "bad", "secret"), 0); err != nil {
		t.Fatal(err)
	}
	rows, _, err := ProfilesListing(domain.LinuxTarget, cfg, host(0), noEngine)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	got := cells(rows)
	t.Logf("実際: 一覧の行=%s", actualQ(got))
	if len(got) != 6 || !reflect.DeepEqual(got[0], []string{"bad", "(エラー: open secret: permission denied)", "", ""}) {
		t.Errorf("got %q", got)
	}
	// 表示の形（text/tabwriter で列をそろえた行）は cmd/koya の段で確かめる。ここでは正規表現の元になるセルだけを見る。
	if !regexp.MustCompile(`^\(エラー: open secret: permission denied\)$`).MatchString(got[0][1]) {
		t.Errorf("cell %q", got[0][1])
	}
}

// AC-0003-55 の 2 つ目：利用者の Windows コンテナ用の base が読めなければ、image prune -f のあとそのエラー。
func TestAC_0003_55_PruneWindowsUnreadableBase(t *testing.T) {
	if isRoot() {
		t.Skip("ルートでは権限 0000 でも読める")
	}
	cfg := cfgDir(t, map[string]string{"profiles-win/base/Dockerfile": fromScratch, "profiles-win/base/secret": "s\n"})
	if err := os.Chmod(filepath.Join(cfg, "profiles-win", "base", "secret"), 0); err != nil {
		t.Fatal(err)
	}
	f := &fakeEngine{}
	err := Prune(newWindowsEngine(f), host(26100), winStoreFor(cfg), &bytes.Buffer{})
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	if err == nil || err.Error() != "open secret: permission denied" {
		t.Errorf("got %v", err)
	}
	if got := f.joined(); !reflect.DeepEqual(got, []string{"image prune -f"}) {
		t.Errorf("calls %q", got)
	}
}
