//go:build unix

package application

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/perorin0418/koya/internal/update/infrastructure"
)

// withUmask は umask を mask にして f を動かし、元に戻す。
func withUmask(mask int, f func()) {
	old := syscall.Umask(mask)
	defer syscall.Umask(old)
	f()
}

// AC-0012-34: Linux で入れ替えると、権限は元の権限に 0111 を足したものになり、一時ファイルは残らない。無いファイルは stat のエラー。
func TestAC_0012_34_ReplaceModes(t *testing.T) {
	withUmask(0o022, func() {
		d := t.TempDir()
		koya, koya2 := filepath.Join(d, "koya"), filepath.Join(d, "koya2")
		if err := os.WriteFile(koya, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(koya2, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		fs := infrastructure.OSFileSystem{}
		if err := Replace(fs, "linux", koya, []byte("new")); err != nil {
			t.Fatal(err)
		}
		if err := Replace(fs, "linux", koya2, []byte("new2")); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			p, content string
			mode       os.FileMode
		}{{koya, "new", 0o755}, {koya2, "new2", 0o711}} {
			if got := readFile(t, c.p); got != c.content {
				t.Errorf("%s の中身 %q", c.p, got)
			}
			logStat(t, c.p)
			if st, err := os.Stat(c.p); err != nil || st.Mode().Perm() != c.mode {
				t.Errorf("%s の権限 %v %v", c.p, st.Mode(), err)
			}
		}
		noTempLeft(t, d)

		none := filepath.Join(d, "none")
		err := Replace(fs, "linux", none, []byte("x"))
		t.Logf("実際: エラー=%v", err)
		if err == nil || err.Error() != "stat "+none+": no such file or directory" {
			t.Errorf("エラー %v", err)
		}
		noTempLeft(t, d)
	})
}
