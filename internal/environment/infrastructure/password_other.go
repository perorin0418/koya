//go:build !windows

package infrastructure

import "os"

// ReadPassword は標準入力から 1 行読む。共有フォルダーは Windows の koya でだけ扱うので、ほかの OS では呼ばれない。
func ReadPassword() (string, error) { return ReadPasswordLine(os.Stdin, nil) }
