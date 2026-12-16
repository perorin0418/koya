//go:build linux

package infrastructure

import (
	"os"
	"path/filepath"
	"syscall"

	"github.com/perorin0418/koya/internal/environment/domain"
)

// DetectGPU はホストの GPU のデバイスを探す（REQ-0008-05）。
func DetectGPU() (*domain.GpuDetection, error) { return DetectGPUIn("/dev") }

// DetectGPUIn は dev を /dev の代わりに見て GPU のデバイスを探す（検査で一時ディレクトリを見るための差し込み口）。
func DetectGPUIn(dev string) (*domain.GpuDetection, error) {
	g := &domain.GpuDetection{}
	gids := map[int]bool{}
	var order []int
	check := func(path string) {
		var st syscall.Stat_t
		if syscall.Stat(path, &st) != nil {
			return
		}
		if !gids[int(st.Gid)] {
			gids[int(st.Gid)] = true
			order = append(order, int(st.Gid))
		}
		if syscall.Access(path, 0x4|0x2) != nil { // R_OK|W_OK
			g.Denied = append(g.Denied, path)
		}
	}
	kfd := filepath.Join(dev, "kfd")
	if _, err := os.Stat(kfd); err == nil {
		g.Devices = append(g.Devices, kfd)
		check(kfd)
	}
	dri := filepath.Join(dev, "dri")
	if st, err := os.Stat(dri); err == nil && st.IsDir() {
		nodes, _ := filepath.Glob(filepath.Join(dri, "renderD*"))
		if len(nodes) > 0 {
			g.Devices = append(g.Devices, dri)
			for _, n := range nodes {
				check(n)
			}
		}
	}
	if len(g.Devices) == 0 {
		return nil, domain.ErrNoGpuDevice
	}
	g.GIDs = order
	return g, nil
}
