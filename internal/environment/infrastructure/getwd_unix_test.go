//go:build !windows

package infrastructure

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// AC-0004-08：作業ディレクトリは、PWD が今のディレクトリを指していれば、その文字列（シンボリックリンクをたどらない）。
func TestAC_0004_08_GetwdKeepsSymlink(t *testing.T) {
	root := t.TempDir()
	wd := filepath.Join(root, "proj")
	link := filepath.Join(root, "link")
	os.MkdirAll(wd, 0o755)
	if err := os.Symlink(wd, link); err != nil {
		t.Skip(err)
	}
	t.Chdir(link)
	t.Setenv("PWD", link)
	got, err := Getwd()
	logActual(t, "作業ディレクトリ", got)
	logActual(t, "エラー", err)
	if err != nil || got != link {
		t.Fatal(got, err)
	}
}

// AC-0004-55：今のディレクトリが消されていれば、Go の os.Getwd のエラーの文。
func TestAC_0004_55_GetwdRemoved(t *testing.T) {
	root := t.TempDir()
	wd := filepath.Join(root, "gone")
	os.MkdirAll(wd, 0o755)
	t.Chdir(wd)
	t.Setenv("PWD", wd)
	os.Remove(wd)
	_, err := Getwd()
	logActual(t, "エラー", err)
	if err == nil || err.Error() != "getwd: no such file or directory" {
		if runtime.GOOS != "linux" {
			t.Skip("Linux のほかでは文が違う:", err)
		}
		t.Fatalf("エラー %v", err)
	}
}
