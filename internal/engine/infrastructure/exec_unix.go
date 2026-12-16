//go:build !windows

package infrastructure

import (
	"os"
	"syscall"
)

// Exec は、常駐のコンテナに入るコマンドで koya のプロセスを置き換える（環境変数はそのまま。POL-0316）。
// 成功すると戻らない。起動できなければ syscall.Exec のエラーをそのまま返す（REQ-0001-10 の (3)）。
func (r *Runner) Exec(args ...string) error {
	if Verbose {
		logf("実行（ここからはコンテナの中）: %s", r.CommandLine(args))
	}
	argv := append([]string{r.Bin}, r.argv(args)...)
	return syscall.Exec(r.Bin, argv, os.Environ())
}
