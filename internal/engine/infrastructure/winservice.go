package infrastructure

import (
	"errors"
	"syscall"

	"github.com/perorin0418/koya/internal/engine/domain"
)

// SCM は Windows のサービス管理の API（advapi32 の OpenSCManagerW・OpenServiceW・QueryServiceStatus・StartServiceW・ControlService）。
// 検査では差し替える（どの OS でも動かせる）。
type SCM interface {
	OpenSCManager() (uintptr, error)
	OpenService(manager uintptr, name string, access uint32) (uintptr, error)
	QueryServiceStatus(service uintptr) (uint32, error)
	StartService(service uintptr) error
	ControlStop(service uintptr) error
	CloseServiceHandle(h uintptr)
}

// サービスの権限と、扱う Windows のエラーの番号。
const (
	serviceQueryStatus = 0x0004
	serviceStart       = 0x0010
	serviceStop        = 0x0020

	ErrServiceDoesNotExist = syscall.Errno(1060)
	ErrServiceRunning      = syscall.Errno(1056)
	ErrServiceNotActive    = syscall.Errno(1062)
)

// Services は SCM の上で、サービスの状態を調べ・起動し・止める（REQ-0011-04・REQ-0011-12・REQ-0011-13）。
type Services struct {
	API SCM
}

func (s Services) open(name string, access uint32) (uintptr, func(), error) {
	m, err := s.API.OpenSCManager()
	if err != nil {
		return 0, nil, domain.ConnectSCMError(err)
	}
	h, err := s.API.OpenService(m, name, access)
	if err != nil {
		s.API.CloseServiceHandle(m)
		return 0, nil, err
	}
	return h, func() { s.API.CloseServiceHandle(h); s.API.CloseServiceHandle(m) }, nil
}

// State はサービスの状態を返す。サービスが無ければ exists=false（エラー 1060 はエラーにしない）。
func (s Services) State(name string) (state uint32, exists bool, err error) {
	h, done, err := s.open(name, serviceQueryStatus)
	if errors.Is(err, ErrServiceDoesNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	defer done()
	st, err := s.API.QueryServiceStatus(h)
	if err != nil {
		return 0, true, err
	}
	return st, true, nil
}

// Start はサービスを起動する。すでに起動中（エラー 1056）は成功とする。
func (s Services) Start(name string) error {
	h, done, err := s.open(name, serviceStart)
	if err != nil {
		return err
	}
	defer done()
	if err := s.API.StartService(h); err != nil && !errors.Is(err, ErrServiceRunning) {
		return err
	}
	return nil
}

// Stop はサービスに停止を頼む。動いていない（エラー 1062）は成功とする。
func (s Services) Stop(name string) error {
	h, done, err := s.open(name, serviceStop)
	if err != nil {
		return err
	}
	defer done()
	if err := s.API.ControlStop(h); err != nil && !errors.Is(err, ErrServiceNotActive) {
		return err
	}
	return nil
}

// ServiceControl はサービスの状態を調べ・起動し・止める操作。
type ServiceControl interface {
	State(name string) (state uint32, exists bool, err error)
	Start(name string) error
	Stop(name string) error
}
