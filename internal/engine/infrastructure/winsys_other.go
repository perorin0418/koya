//go:build !windows

package infrastructure

import "github.com/perorin0418/koya/internal/engine/domain"

// HostBuild は Windows 以外では使えない（INV-0315）。
func HostBuild() (int, error) { return 0, domain.ErrNotWindows }

// IsAdmin は Windows 以外では常に偽（koya win _install などは「管理者として実行してください」になる）。
func IsAdmin() bool { return false }

// notWindowsServices は Windows 以外のサービスの操作。どれも ErrNotWindows を返す。
type notWindowsServices struct{}

// DefaultServices は Windows 以外では、どの操作も ErrNotWindows を返すものを返す。
func DefaultServices() ServiceControl { return notWindowsServices{} }

func (notWindowsServices) State(string) (uint32, bool, error) { return 0, false, domain.ErrNotWindows }
func (notWindowsServices) Start(string) error                 { return domain.ErrNotWindows }
func (notWindowsServices) Stop(string) error                  { return domain.ErrNotWindows }
