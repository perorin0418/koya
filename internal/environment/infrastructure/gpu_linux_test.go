//go:build linux

package infrastructure

import (
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"

	"github.com/perorin0418/koya/internal/environment/domain"
)

func TestAC_0008_09_DetectGpuDevices(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root は権限 0000 でも開ける")
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "kfd"), nil, 0o666)
	os.MkdirAll(filepath.Join(d, "dri"), 0o755)
	os.WriteFile(filepath.Join(d, "dri", "renderD129"), nil, 0o666)
	os.WriteFile(filepath.Join(d, "dri", "renderD128"), nil, 0)
	os.WriteFile(filepath.Join(d, "dri", "card0"), nil, 0)
	g, err := DetectGPUIn(d)
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	var st syscall.Stat_t
	syscall.Stat(filepath.Join(d, "kfd"), &st)
	want := &domain.GpuDetection{Devices: []string{filepath.Join(d, "kfd"), filepath.Join(d, "dri")},
		Denied: []string{filepath.Join(d, "dri", "renderD128")}, GIDs: []int{int(st.Gid)}}
	logActual(t, "見つけた GPU", g)
	if !reflect.DeepEqual(g, want) {
		t.Fatalf("%#v", g)
	}
}

func TestAC_0008_10_NoGpuDevices(t *testing.T) {
	mk := func(f func(d string)) string { d := t.TempDir(); f(d); return d }
	for _, d := range []string{
		mk(func(d string) {
			os.MkdirAll(filepath.Join(d, "dri"), 0o755)
			os.WriteFile(filepath.Join(d, "dri", "card0"), nil, 0o666)
		}),
		mk(func(string) {}),
		mk(func(d string) { os.WriteFile(filepath.Join(d, "dri"), nil, 0o666) }),
	} {
		_, err := DetectGPUIn(d)
		logActual(t, "エラー", err)
		if err == nil || err.Error() != "GPU のデバイス（/dev/kfd、/dev/dri）が見つかりません。ドライバ（amdgpu など）が読み込まれているか確かめてください" {
			t.Fatal(err)
		}
	}
	d := mk(func(d string) {
		os.MkdirAll(filepath.Join(d, "dri"), 0o755)
		os.WriteFile(filepath.Join(d, "dri", "renderD128"), nil, 0o666)
	})
	g, err := DetectGPUIn(d)
	logActual(t, "エラー", err)
	if g != nil {
		logActual(t, "見つけたデバイス", g.Devices)
	}
	if err != nil || !reflect.DeepEqual(g.Devices, []string{filepath.Join(d, "dri")}) {
		t.Fatal(g, err)
	}
}
