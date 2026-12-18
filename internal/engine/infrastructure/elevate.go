package infrastructure

import (
	"io"
	"os"
	"os/exec"

	"github.com/perorin0418/koya/internal/engine/domain"
)

// Elevator は、自分の実行ファイルを管理者として実行する（REQ-0011-08）。検査では Run を差し替える。
type Elevator struct {
	// Run は powershell.exe を実行する。標準出力と標準エラーは koya の標準エラーにつなぐ。
	Run func(name string, args []string, stdout, stderr io.Writer) error
	// Executable は自分の実行ファイルのパスを返す（Go の os.Executable）。
	Executable func() (string, error)
	Stderr     io.Writer
}

// DefaultElevator は本物の powershell.exe を使う Elevator を返す。
func DefaultElevator() Elevator {
	return Elevator{
		Run: func(name string, args []string, stdout, stderr io.Writer) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = stdout, stderr
			return cmd.Run()
		},
		Executable: os.Executable,
		Stderr:     os.Stderr,
	}
}

// Elevate は koya win <args...> --log <ログ> を管理者として実行し、ログの中身を標準エラーに書いてから、ログを消す。
func (e Elevator) Elevate(args ...string) error {
	exe, err := e.Executable()
	if err != nil {
		return err
	}
	log, err := os.CreateTemp("", "koya-win-*.log")
	if err != nil {
		return err
	}
	logPath := log.Name()
	log.Close()
	defer os.Remove(logPath)

	full := append([]string{"win"}, args...)
	full = append(full, "--log", logPath)
	runErr := e.Run("powershell.exe", domain.ElevateCommand(exe, full), e.Stderr, e.Stderr)
	if b, err := os.ReadFile(logPath); err == nil && len(b) > 0 {
		e.Stderr.Write(b)
	}
	if runErr != nil {
		return domain.ElevateError(runErr)
	}
	return nil
}
