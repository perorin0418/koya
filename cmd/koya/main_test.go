package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/perorin0418/koya/internal/engine/infrastructure"
)

// captureOutput は os.Stdout・os.Stderr をパイプにして f を動かし、出たものを返す。
func captureOutput(t *testing.T, f func()) (string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	ro, wo, _ := os.Pipe()
	re, we, _ := os.Pipe()
	os.Stdout, os.Stderr = wo, we
	outc, errc := make(chan string), make(chan string)
	go func() { var b bytes.Buffer; b.ReadFrom(ro); outc <- b.String() }()
	go func() { var b bytes.Buffer; b.ReadFrom(re); errc <- b.String() }()
	f()
	os.Stdout, os.Stderr = oldOut, oldErr
	wo.Close()
	we.Close()
	return <-outc, <-errc
}

// AC-0012-01: 片付けは、--verbose を取り除くことと振り分けより先に、ちょうど 1 回頼む。出力と終了コードは変わらない。
func TestAC_0012_01_CleanupFirst(t *testing.T) {
	oldClean, oldStep, oldV := cleanupOld, step, infrastructure.Verbose
	t.Cleanup(func() { cleanupOld, step, infrastructure.Verbose = oldClean, oldStep, oldV })
	t.Setenv("KOYA_NO_UPDATE_CHECK", "1")
	for _, args := range [][]string{{}, {"--verbose"}, {"version"}, {"help"}, {"foo"}, {"--verbose", "foo"}} {
		var events []string
		cleanupOld = func() { events = append(events, "cleanup") }
		step = func(s string) { events = append(events, s) }
		infrastructure.Verbose = false
		var code int
		out, errOut := captureOutput(t, func() { code = realMain(args) })
		if len(events) == 0 || events[0] != "cleanup" || count(events, "cleanup") != 1 || len(events) < 2 || events[1] != "strip" {
			t.Errorf("%v: 順 %q", args, events)
		}
		cleanupOld = func() {}
		step = func(string) {}
		infrastructure.Verbose = false
		var code2 int
		out2, errOut2 := captureOutput(t, func() { code2 = realMain(args) })
		if code != code2 || out != out2 || errOut != errOut2 {
			t.Errorf("%v: 片付けで出力が変わりました", args)
		}
	}
}

func count(ss []string, s string) int {
	n := 0
	for _, x := range ss {
		if x == s {
			n++
		}
	}
	return n
}
