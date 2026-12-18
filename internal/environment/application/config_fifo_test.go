//go:build !windows

package application

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAC_0002_22_ConfigOpenedOnce(t *testing.T) {
	h := newHarness(t)
	os.MkdirAll(filepath.Dir(h.cfgPath()), 0o755)
	if err := syscall.Mkfifo(h.cfgPath(), 0o644); err != nil {
		t.Skip("FIFO を作れない:", err)
	}
	go func() {
		f, err := os.OpenFile(h.cfgPath(), os.O_WRONLY, 0)
		if err != nil {
			return
		}
		f.WriteString("pkg-cache = off\n")
		f.Close()
	}()
	done := make(chan error, 1)
	go func() { done <- h.svc.Run(noGPU(opts("base", "true"))) }()
	select {
	case err := <-done:
		logActual(t, "エラー", err)
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("時間切れ")
	}
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if strings.Contains(strings.Join(h.fe.runArgs(), " "), "/var/cache/koya") {
		t.Fatal(h.fe.runArgs())
	}
}
