package domain

// AC-0006-34（REQ-0006-09）：Windows コンテナのセッションの新規のスクリプトを、PowerShell 7 で実際に動かして確かめる。

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

const fakePsmuxSrc = `package main

import (
	"os"
	"strings"
)

func main() {
	os.WriteFile(os.Getenv("KOYA_TEST_PSMUX_LOG"), []byte(strings.Join(os.Args[1:], "\n")), 0o644)
	os.Exit(3)
}
`

// buildFakePsmux は、渡された引数を 1 行に 1 つずつ記録して終了コード 3 で終わる psmux.exe を、フォルダー <F> にビルドする。
func buildFakePsmux(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(fakePsmuxSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module fakepsmux\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cmd := exec.Command("go", "build", "-o", filepath.Join(dir, "psmux.exe"), ".")
	cmd.Dir = src
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("偽の psmux.exe をビルドできません: %v\n%s", err, b)
	}
	return dir
}

type pwshRun struct {
	code   int
	stderr string
	args   []string // 偽の psmux.exe に渡った引数（呼ばれなければ nil）
}

// runSession は、名前 name・コマンド command の新規のスクリプトを、PATH を path にして pwsh.exe で動かす。
func runSession(t *testing.T, pwsh, path, name string, command []string) pwshRun {
	t.Helper()
	args := SessionCommand(WindowsTarget, SessionName(name), command)
	log := filepath.Join(t.TempDir(), "psmux.log")
	cmd := exec.Command(pwsh, args[1:]...)
	env := []string{"PATH=" + path, "KOYA_TEST_PSMUX_LOG=" + log}
	for _, kv := range os.Environ() {
		k := strings.ToUpper(strings.SplitN(kv, "=", 2)[0])
		if k != "PATH" && k != "KOYA_TEST_PSMUX_LOG" {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	var se strings.Builder
	cmd.Stderr = &se
	err := cmd.Run()
	r := pwshRun{stderr: se.String()}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(log); err == nil {
		r.args = strings.Split(string(b), "\n")
	}
	logActual(t, "終了コード", r.code)
	logActual(t, "標準エラー", r.stderr)
	logActual(t, "psmux に渡った引数", r.args)
	return r
}

func TestAC_0006_34_WindowsSessionScriptRuns(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh.exe")
	if err != nil {
		t.Skip("PowerShell 7（pwsh.exe）がない")
	}
	const conf = `C:\ProgramData\koya\tmux.conf`
	if _, err := os.Stat(conf); err == nil {
		t.Skip("もとから " + conf + " があるので、利用者の設定を上書きしないよう動かさない")
	}
	sys := filepath.Join(os.Getenv("SystemRoot"), "System32")
	f := buildFakePsmux(t)
	withFake := f + ";" + sys
	base := []string{"new-session", "-A", "-D", "-s", "a'b", "--"}

	t.Run("a_exe", func(t *testing.T) {
		r := runSession(t, pwsh, withFake, "a'b", []string{"cmd.exe", "/c"})
		eq(t, r.args, append(append([]string{}, base...), "cmd.exe", "/c"))
		eq(t, r.code, 3)
	})
	t.Run("b_not_exe", func(t *testing.T) {
		r := runSession(t, pwsh, withFake, "a'b", []string{"claude", "x‘y"})
		if len(r.args) != 11 {
			t.Fatalf("引数の数 %d: %q", len(r.args), r.args)
		}
		eq(t, r.args[:10], append(append([]string{}, base...), "pwsh.exe", "-NoLogo", "-NoProfile", "-EncodedCommand"))
		raw, err := base64.StdEncoding.DecodeString(r.args[10])
		if err != nil || len(raw)%2 != 0 {
			t.Fatalf("Base64 %q: %v", r.args[10], err)
		}
		u := make([]uint16, len(raw)/2)
		for i := range u {
			u[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
		}
		eq(t, string(utf16.Decode(u)), "& 'claude' 'x‘‘y'; exit $LASTEXITCODE")
		eq(t, r.code, 3)
	})
	t.Run("c_no_psmux", func(t *testing.T) {
		r := runSession(t, pwsh, sys, "a'b", []string{"cmd.exe"})
		eq(t, r.stderr, "koya: このコンテナには psmux がないため、セッション機能を使えません（koya rm -f --win で作り直すか、プロファイルを localhost/koya/base から作ってください）\r\n") // Windows の改行は CRLF（[Console]::Error.WriteLine）
		eq(t, r.code, 127)
	})
	t.Run("d_conf", func(t *testing.T) {
		dir := filepath.Dir(conf)
		_, dirErr := os.Stat(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal("C:\\ProgramData\\koya を作れない: " + err.Error())
		}
		if err := os.WriteFile(conf, []byte("# test\n"), 0o644); err != nil {
			t.Fatal("tmux.conf を置けない: " + err.Error())
		}
		t.Cleanup(func() {
			os.Remove(conf)
			if os.IsNotExist(dirErr) {
				os.Remove(dir)
			}
		})
		r := runSession(t, pwsh, withFake, "a'b", []string{"cmd.exe", "/c"})
		eq(t, r.args, append(append([]string{"-f", conf}, base...), "cmd.exe", "/c"))
		eq(t, r.code, 3)
	})
}
