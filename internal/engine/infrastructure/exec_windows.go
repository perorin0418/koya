//go:build windows

package infrastructure

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// Exec は、常駐のコンテナに入るコマンドを子のプロセスとして動かし、その終了コードで koya を終える（POL-0316）。
// Windows にはプロセスを置き換える仕組みが無いため。成功すると戻らない。
// signal.Ignore(os.Interrupt) を呼ぶが、Windows の Go のランタイムは無視した Ctrl-C・Ctrl-Break を Windows の既定の処理に任せるので、
// koya はそれらで終わる（子にも同じ Ctrl のイベントが届く。この振る舞いは変えない）。
func (r *Runner) Exec(args ...string) error {
	if Verbose {
		logf("実行（ここからはコンテナの中）: %s", r.CommandLine(args))
	}
	cmd := exec.Command(r.Bin, r.argv(args)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	signal.Ignore(os.Interrupt)
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		os.Exit(0)
	case errors.As(err, &ee):
		os.Exit(ee.ExitCode())
	}
	return err
}
