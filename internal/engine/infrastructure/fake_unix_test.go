//go:build !windows

package infrastructure

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeEngine は dir に偽のエンジン name（シェルのスクリプト）を置く。
// 呼ばれるたびに引数を dir/name.log に記録し、body（シェルの処理。"$@" が引数）で応答する。
func fakeEngine(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	log := p + ".log"
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\037' \"$a\" >> '" + log + "'; done; printf '\\036' >> '" + log + "'\n" +
		body + "\nexit 0\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// calls は偽のエンジンに渡された引数を、呼ばれた順に返す。
func calls(t *testing.T, bin string) [][]string {
	t.Helper()
	b, err := os.ReadFile(bin + ".log")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, rec := range strings.Split(strings.TrimSuffix(string(b), "\x1e"), "\x1e") {
		args := strings.Split(strings.TrimSuffix(rec, "\x1f"), "\x1f")
		if rec == "" {
			args = nil
		}
		out = append(out, args)
	}
	return out
}

// setVerbose は検査の間だけ詳細ログを有効・無効にし、出力先を buf にする。
func setVerbose(t *testing.T, on bool, buf *strings.Builder) {
	t.Helper()
	oldV, oldOut := Verbose, VerboseOut
	Verbose, VerboseOut = on, buf
	t.Cleanup(func() { Verbose, VerboseOut = oldV, oldOut })
}
