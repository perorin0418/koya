package main

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"testing"

	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/engine/infrastructure"
	envdomain "github.com/perorin0418/koya/internal/environment/domain"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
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
		t.Logf("実際: %v: 片付けと振り分けの順=%s", args, actualQ(events))
		if len(events) == 0 || events[0] != "cleanup" || count(events, "cleanup") != 1 || len(events) < 2 || events[1] != "strip" {
			t.Errorf("%v: 順 %q", args, events)
		}
		cleanupOld = func() {}
		step = func(string) {}
		infrastructure.Verbose = false
		var code2 int
		out2, errOut2 := captureOutput(t, func() { code2 = realMain(args) })
		t.Logf("実際: %v: 終了コード=%s（片付けなし %s）", args, actualQ(fmt.Sprint(code)), actualQ(fmt.Sprint(code2)))
		t.Logf("実際: %v: 標準出力=%s（片付けなし %s）", args, actualQ(out), actualQ(out2))
		t.Logf("実際: %v: 標準エラー=%s（片付けなし %s）", args, actualQ(errOut), actualQ(errOut2))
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

// AC-0003-04: Windows の koya で XDG_CONFIG_HOME が空なら、設定ディレクトリは APPDATA の下の koya で、
// 利用者のプロファイルの置き場所はその下の profiles-win（Windows コンテナ用）、profiles-linux・profiles（Linux コンテナ用）。
// 設定ディレクトリは koya の入口と同じ処理（configDirFrom、environment の規則）で、環境変数から求める。
func TestAC_0003_04_UserDirsFromEnvOnWindows(t *testing.T) {
	env := map[string]string{"XDG_CONFIG_HOME": "", "APPDATA": `C:\Users\u\AppData\Roaming`, "USERPROFILE": `C:\Users\u`}
	ops := envdomain.PathOps{GOOS: "windows", Join: engdomain.WindowsJoin, Dir: engdomain.WindowsDir, Clean: engdomain.WindowsClean}
	cfg := configDirFrom(func(k string) string { return env[k] }, ops)
	t.Logf("実際: 設定ディレクトリ=%s", actualQ(cfg))
	t.Logf("実際: Windows コンテナ用の置き場所=%s", actualQ(profdomain.UserProfileDirs(cfg, profdomain.WindowsTarget, ops.Join)))
	t.Logf("実際: Linux コンテナ用の置き場所=%s", actualQ(profdomain.UserProfileDirs(cfg, profdomain.LinuxTarget, ops.Join)))
	if got, want := profdomain.UserProfileDirs(cfg, profdomain.WindowsTarget, ops.Join), []string{`C:\Users\u\AppData\Roaming\koya\profiles-win`}; !reflect.DeepEqual(got, want) {
		t.Errorf("win: got %q, want %q", got, want)
	}
	want := []string{`C:\Users\u\AppData\Roaming\koya\profiles-linux`, `C:\Users\u\AppData\Roaming\koya\profiles`}
	if got := profdomain.UserProfileDirs(cfg, profdomain.LinuxTarget, ops.Join); !reflect.DeepEqual(got, want) {
		t.Errorf("linux: got %q, want %q", got, want)
	}
}
