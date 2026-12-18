package infrastructure

import "os/exec"

// LookPath は候補の名前（コマンド名かパス）を PATH から探す（Go の exec.LookPath の規則。/ を含めば PATH を探さない）。
func LookPath(name string) (string, bool) {
	p, err := exec.LookPath(name)
	return p, err == nil
}
