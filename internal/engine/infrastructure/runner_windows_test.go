//go:build windows

package infrastructure

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/perorin0418/koya/internal/engine/domain"
)

// TestMain は、環境変数 KOYA_FAKE_ENGINE があれば、この検査のプログラムを偽のエンジンとして動かす。
//   - exit3：すぐ終了コード 3 で終わる
//   - wait60：KOYA_FAKE_MARK のファイルを作ってから 60 秒待つ
//
// KOYA_TEST_EXEC_BIN があれば、koya の代わりに Exec を呼ぶ（常駐のコンテナに入る exec の検査の子）。
func TestMain(m *testing.M) {
	switch os.Getenv("KOYA_FAKE_ENGINE") {
	case "exit3":
		os.Exit(3)
	case "wait60":
		os.WriteFile(os.Getenv("KOYA_FAKE_MARK"), []byte("x"), 0o644)
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
	if bin := os.Getenv("KOYA_TEST_EXEC_BIN"); bin != "" {
		os.Setenv("KOYA_FAKE_ENGINE", os.Getenv("KOYA_FAKE_ENGINE_NEXT"))
		err := (&Runner{Bin: bin}).Exec("exec", "-i", "C", "true")
		os.Stderr.WriteString("koya: " + err.Error() + "\n")
		os.Exit(99)
	}
	os.Exit(m.Run())
}

// AC-0001-20: Windows コンテナ用のエンジンのコマンドライン（実行ファイルのファイル名と、先頭に付ける引数）。
func TestAC_0001_20_WindowsCommandLine(t *testing.T) {
	p := domain.DaemonPathsFor("", "")
	r := &Runner{Bin: p.DockerCLI(), Prefix: domain.WindowsEnginePrefix()}
	line := r.CommandLine([]string{"ps", "-a"})
	t.Logf("実際: コマンドライン=%s", actualQ(line))
	if got := line; got != "docker.exe -H npipe:////./pipe/koya_docker ps -a" {
		t.Errorf("got %s", got)
	}
}

// AC-0011-01・AC-0011-02 と同じ置き場所を、Go の filepath.Join で作ったものと比べる（Windows のパスのつなぎ方が同じであること）。
func TestAC_0011_01_PathsMatchFilepathJoin(t *testing.T) {
	for _, c := range [][2]string{{`D:\PF`, `D:\PD`}, {`C:\Program Files`, `C:\ProgramData`}, {`C:\Program Files\`, `C:/ProgramData`}} {
		p := domain.DaemonPathsFor(c[0], c[1])
		t.Logf("実際: %v の置き場所 BinDir=%s Config=%s", c, actualQ(p.BinDir), actualQ(p.Config))
		if p.BinDir != filepath.Join(c[0], "koya", "docker-29.9.3") || p.Config != filepath.Join(c[1], "koya", "daemon.json") {
			t.Errorf("%v: %+v", c, p)
		}
	}
}

// fakeEngineCmd は、koya の代わりの子（この検査のプログラム）を作る。子は、この検査のプログラムを偽のエンジンとして Exec で起動する。
// 偽のエンジンの動き（mode）は KOYA_FAKE_ENGINE_NEXT で子に渡し、子が Exec の前に KOYA_FAKE_ENGINE にする（偽のエンジンが受け継ぐ）。
func fakeEngineCmd(mode, mark string) (*exec.Cmd, *strings.Builder) {
	c := exec.Command(os.Args[0])
	c.Env = append(os.Environ(), "KOYA_TEST_EXEC_BIN="+os.Args[0], "KOYA_FAKE_ENGINE_NEXT="+mode, "KOYA_FAKE_MARK="+mark)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	var b strings.Builder
	c.Stderr = &b
	return c, &b
}

// AC-0004-64 の 1 つ目: 子が終了コード 3 で終わると、koya も終了コード 3 で終わり、「koya: 」で始まる行は出ない。
func TestAC_0004_64_WindowsExecExitCode(t *testing.T) {
	c, se := fakeEngineCmd("exit3", filepath.Join(t.TempDir(), "mark"))
	err := c.Run()
	t.Logf("実際: 終了=%v", err)
	t.Logf("実際: 標準エラー=%s", actualQ(se.String()))
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 3 {
		t.Errorf("終了コード: %v", err)
	}
	if strings.Contains(se.String(), "koya: ") {
		t.Errorf("koya: で始まる行が出ています: %s", se.String())
	}
}

var procGenerateConsoleCtrlEvent = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

// AC-0004-64 の 2 つ目: signal.Ignore(os.Interrupt) を呼んでいても、Ctrl-Break で koya は偽のエンジンの 60 秒を待たずに終わる。
func TestAC_0004_64_WindowsExecCtrlBreak(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "mark")
	c, _ := fakeEngineCmd("wait60", mark)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(mark); err == nil {
			break
		}
		if time.Now().After(deadline) {
			c.Process.Kill()
			t.Fatal("偽のエンジンが印のファイルを作りません")
		}
		time.Sleep(100 * time.Millisecond)
	}
	start := time.Now()
	const ctrlBreak = 1
	if r, _, e := procGenerateConsoleCtrlEvent.Call(ctrlBreak, uintptr(c.Process.Pid)); r == 0 {
		c.Process.Kill()
		c.Wait()
		t.Skipf("GenerateConsoleCtrlEvent を使えません（コンソールが無い環境）: %v", e)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case <-done:
		t.Logf("実際: Ctrl-Break から終わるまで=%s", time.Since(start))
		if time.Since(start) >= 60*time.Second {
			t.Errorf("60 秒待っています")
		}
	case <-time.After(30 * time.Second):
		t.Logf("実際: 30 秒たっても終わらない")
		c.Process.Kill()
		t.Errorf("Ctrl-Break で koya が終わりません")
	}
}
