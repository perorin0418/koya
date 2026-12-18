// Package infrastructure は、エンジンのコマンドの実行と OS の操作（Windows のサービス・昇格・取得・展開）を持つ。
package infrastructure

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Verbose が true なら、エンジンのコマンドを実行するたびに、その内容と結果を標準エラーに出す（POL-0311）。
// 環境変数 KOYA_VERBOSE が空でなければ真。--verbose は入口が真にする。
var Verbose = os.Getenv("KOYA_VERBOSE") != ""

// VerboseOut は詳細ログの出力先（テストで差し替える）。
var VerboseOut io.Writer = os.Stderr

// Heartbeat は、終わらないコマンドについて「実行中」と出す間隔。
var Heartbeat = 10 * time.Second

// Runner はエンジンの実行ファイルと、すべてのコマンドの先頭に付ける引数。
type Runner struct {
	Bin    string   // 実行ファイルのパス
	Prefix []string // 先頭に付ける引数（Windows コンテナ用のエンジンの -H npipe:////./pipe/koya_docker）
}

func logf(format string, a ...any) {
	fmt.Fprintf(VerboseOut, "koya: [詳細] "+format+"\n", a...)
}

func (r *Runner) argv(args []string) []string {
	return append(append([]string(nil), r.Prefix...), args...)
}

// CommandLine は詳細ログに出すコマンドライン（REQ-0001-09）。
func (r *Runner) CommandLine(args []string) string {
	parts := []string{filepath.Base(r.Bin)}
	for _, a := range r.argv(args) {
		// CIFS のボリュームのパスワード（o=...,password=... の最後に置いている）は出さない
		if i := strings.Index(a, "password="); i >= 0 {
			a = a[:i] + "password=***"
		}
		switch {
		case strings.Contains(a, "\n") || len(a) > 200:
			a = fmt.Sprintf("<%d 文字の引数>", len(a))
		case a == "" || strings.ContainsAny(a, " \t\"'"):
			a = fmt.Sprintf("%q", a)
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// trace はコマンドを実行する前に呼ぶ。返した関数を実行後に呼ぶと、かかった時間と結果を出す（REQ-0001-08 の (1)）。
func (r *Runner) trace(args []string) func(error) {
	if !Verbose {
		return func(error) {}
	}
	line := r.CommandLine(args)
	logf("実行: %s", line)
	start := time.Now()
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		t := time.NewTicker(Heartbeat)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				logf("実行中（%s 経過）: %s", time.Since(start).Round(time.Second), line)
			}
		}
	}()
	return func(err error) {
		close(done)
		<-finished
		elapsed := time.Since(start).Round(time.Millisecond)
		if err != nil {
			logf("失敗（%s）: %v", elapsed, err)
			return
		}
		logf("完了（%s）", elapsed)
	}
}

// Output はコマンドを実行して標準出力を返す（出力を受け取る形）。
// 失敗したら「<ファイル名> <最初の引数>: <標準エラー>」のエラーにする（REQ-0001-10 の (1)）。
func (r *Runner) Output(args ...string) (string, error) {
	cmd := exec.Command(r.Bin, r.argv(args)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	end := r.trace(args)
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		err = fmt.Errorf("%s %s: %s", filepath.Base(r.Bin), args[0], msg)
	}
	end(err)
	return string(out), err
}

// Quiet はコマンドを出力なしで実行し、成否だけを返す（終わったかだけを見る形）。
func (r *Runner) Quiet(args ...string) error {
	_, err := r.Output(args...)
	return err
}

// Run はコマンドを標準入出力をつないで実行する。標準出力は koya の出力と混ぜないよう標準エラーへ流す（REQ-0001-10 の (2)）。
func (r *Runner) Run(args ...string) error {
	cmd := exec.Command(r.Bin, r.argv(args)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	end := r.trace(args)
	err := cmd.Run()
	end(err)
	if err != nil {
		return fmt.Errorf("%s %s に失敗しました: %w", filepath.Base(r.Bin), args[0], err)
	}
	return nil
}

// Command は、使い捨てのコンテナに入るコマンド（子のプロセス）を返す。標準入出力は呼び出す側がつなぐ。
// 詳細ログでは、作った時点でコマンドラインだけを出す（REQ-0001-08 の (2)）。
func (r *Runner) Command(args ...string) *exec.Cmd {
	if Verbose {
		logf("実行: %s", r.CommandLine(args))
	}
	return exec.Command(r.Bin, r.argv(args)...)
}
