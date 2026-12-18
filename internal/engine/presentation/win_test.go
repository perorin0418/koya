package presentation

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	"github.com/perorin0418/koya/internal/engine/domain"
)

// fakeDaemon はデーモンの操作を差し替えたもの。
type fakeDaemon struct {
	ensureErr error
	ensured   int
}

func (f *fakeDaemon) Status(func(int) (domain.WindowsBase, error)) string { return "" }
func (f *fakeDaemon) Ensure(base func() (domain.WindowsBase, error)) (*engapp.Engine, error) {
	f.ensured++
	return nil, f.ensureErr
}
func (f *fakeDaemon) RequestUninstall() error { return nil }
func (f *fakeDaemon) Install(string) error    { return nil }
func (f *fakeDaemon) Start() error            { return nil }
func (f *fakeDaemon) Uninstall() error        { return nil }
func (f *fakeDaemon) HostBuild() (int, error) { return 26100, nil }

// AC-0011-18: koya win setup は、使える状態にできたら「koya: Windows コンテナ用のデーモンを使えます」を出す。失敗したらそのエラー。
func TestAC_0011_18_WinSetup(t *testing.T) {
	var out, errOut bytes.Buffer
	d := &fakeDaemon{}
	errA := Win(d, "setup", "", func(string) string { return "" }, &out, &errOut)
	t.Logf("実際: (a) エラー=%v 用意した回数=%d", errA, d.ensured)
	t.Logf("実際: (a) 標準エラー=%s", actualQ(errOut.String()))
	if err := errA; err != nil || d.ensured != 1 {
		t.Fatalf("(a) %v", err)
	}
	ls := strings.Split(strings.TrimSuffix(errOut.String(), "\n"), "\n")
	if ls[len(ls)-1] != "koya: Windows コンテナ用のデーモンを使えます" {
		t.Errorf("(a) %q", errOut.String())
	}
	errOut.Reset()
	d = &fakeDaemon{ensureErr: errors.New("Windows コンテナ用のデーモンが応答しません: x")}
	err := Win(d, "setup", "", func(string) string { return "" }, &out, &errOut)
	t.Logf("実際: (b) エラー=%v", err)
	t.Logf("実際: (b) 標準エラー=%s", actualQ(errOut.String()))
	if err == nil || err.Error() != "Windows コンテナ用のデーモンが応答しません: x" || strings.Contains(errOut.String(), "使えます") {
		t.Errorf("(b) %v %q", err, errOut.String())
	}
}
