//go:build !windows

package main

import "errors"

// readPassword はネットワーク上のパス（Windows のみ）のためのもので、ほかの OS では使わない。
func readPassword() (string, error) {
	return "", errors.New("パスワードの入力は Windows でだけ使えます")
}
