//go:build !linux

package infrastructure

import "testing"

// AC-0008-11：Linux 以外では /dev を見ずに、常にエラー。
func TestAC_0008_11_DetectGpuNotLinux(t *testing.T) {
	_, err := DetectGPU()
	logActual(t, "エラー", err)
	if err == nil || err.Error() != "--gpu は Linux でだけ使えます" {
		t.Fatal(err)
	}
}
