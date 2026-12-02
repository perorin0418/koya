//go:build windows

package main

import (
	"bufio"
	"os"
	"strings"
	"syscall"
)

var procSetConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

const enableEchoInput = 0x0004

// readPassword は端末から1行を、入力した文字を表示せずに読む。
func readPassword() (string, error) {
	h := syscall.Handle(os.Stdin.Fd())
	var mode uint32
	if err := syscall.GetConsoleMode(h, &mode); err == nil {
		if r, _, e := procSetConsoleMode.Call(uintptr(h), uintptr(mode&^enableEchoInput)); r == 0 {
			return "", e
		}
		defer procSetConsoleMode.Call(uintptr(h), uintptr(mode))
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
