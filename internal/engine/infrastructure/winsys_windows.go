//go:build windows

package infrastructure

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procRtlGetVersion      = ntdll.NewProc("RtlGetVersion")
	procOpenSCManagerW     = advapi32.NewProc("OpenSCManagerW")
	procOpenServiceW       = advapi32.NewProc("OpenServiceW")
	procQueryServiceStatus = advapi32.NewProc("QueryServiceStatus")
	procStartServiceW      = advapi32.NewProc("StartServiceW")
	procControlService     = advapi32.NewProc("ControlService")
	procCloseServiceHandle = advapi32.NewProc("CloseServiceHandle")
)

const (
	scManagerConnect   = 0x0001
	serviceControlStop = 0x00000001
	tokenElevation     = 20
)

type osVersionInfo struct {
	size, major, minor, build, platform uint32
	csd                                 [128]uint16
	spMajor, spMinor, suite             uint16
	productType, reserved               byte
}

// HostBuild はホストの OS のビルド番号を返す（互換モードの影響を受けない RtlGetVersion を使う）。
func HostBuild() (int, error) {
	var v osVersionInfo
	v.size = uint32(unsafe.Sizeof(v))
	if r, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&v))); r != 0 {
		return 0, fmt.Errorf("OS のバージョンを取得できません（0x%x）", r)
	}
	return int(v.build), nil
}

// IsAdmin は管理者として（昇格して）動いているかを返す。トークンを開けない・読めないときは管理者でない。
func IsAdmin() bool {
	p, err := syscall.GetCurrentProcess()
	if err != nil {
		return false
	}
	var t syscall.Token
	if err := syscall.OpenProcessToken(p, syscall.TOKEN_QUERY, &t); err != nil {
		return false
	}
	defer t.Close()
	var elevated uint32
	var n uint32
	if err := syscall.GetTokenInformation(t, tokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &n); err != nil {
		return false
	}
	return elevated != 0
}

// advapiSCM は本物の Windows のサービス管理の API。
type advapiSCM struct{}

// DefaultServices は本物のサービス管理の API を使う Services を返す。
func DefaultServices() ServiceControl { return Services{API: advapiSCM{}} }

func (advapiSCM) OpenSCManager() (uintptr, error) {
	m, _, e := procOpenSCManagerW.Call(0, 0, scManagerConnect)
	if m == 0 {
		return 0, e
	}
	return m, nil
}

func (advapiSCM) OpenService(m uintptr, name string, access uint32) (uintptr, error) {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	s, _, e := procOpenServiceW.Call(m, uintptr(unsafe.Pointer(n)), uintptr(access))
	if s == 0 {
		return 0, e
	}
	return s, nil
}

func (advapiSCM) QueryServiceStatus(s uintptr) (uint32, error) {
	var st [7]uint32 // SERVICE_STATUS
	if r, _, e := procQueryServiceStatus.Call(s, uintptr(unsafe.Pointer(&st[0]))); r == 0 {
		return 0, e
	}
	return st[1], nil
}

func (advapiSCM) StartService(s uintptr) error {
	if r, _, e := procStartServiceW.Call(s, 0, 0); r == 0 {
		return e
	}
	return nil
}

func (advapiSCM) ControlStop(s uintptr) error {
	var st [7]uint32
	if r, _, e := procControlService.Call(s, serviceControlStop, uintptr(unsafe.Pointer(&st[0]))); r == 0 {
		return e
	}
	return nil
}

func (advapiSCM) CloseServiceHandle(h uintptr) { procCloseServiceHandle.Call(h) }
