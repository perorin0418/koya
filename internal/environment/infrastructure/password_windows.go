//go:build windows

package infrastructure

import (
	"os"
	"syscall"
)

var procSetConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

type winConsole struct{ h syscall.Handle }

func (c winConsole) Mode() (uint32, error) {
	var mode uint32
	err := syscall.GetConsoleMode(c.h, &mode)
	return mode, err
}

func (c winConsole) SetMode(mode uint32) error {
	if r, _, e := procSetConsoleMode.Call(uintptr(c.h), uintptr(mode)); r == 0 {
		return e
	}
	return nil
}

// ReadPassword は標準入力から、入力した文字を表示せずに 1 行読む（REQ-0010-07）。
func ReadPassword() (string, error) {
	return ReadPasswordLine(os.Stdin, winConsole{h: syscall.Handle(os.Stdin.Fd())})
}
