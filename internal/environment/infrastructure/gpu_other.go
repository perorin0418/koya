//go:build !linux

package infrastructure

import "github.com/perorin0418/koya/internal/environment/domain"

// DetectGPU は Linux 以外では /dev を見ずに、常にエラーにする（REQ-0008-06）。
func DetectGPU() (*domain.GpuDetection, error) { return nil, domain.ErrGpuNotLinux }
