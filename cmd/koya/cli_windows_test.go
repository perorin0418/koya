//go:build windows

package main

// Windows の CI でだけ動かす、ビルドした koya.exe の受入基準（AC-0001-39・AC-0005-23）。
// 偽のエンジン（podman.exe・docker.exe）は、この検査のプログラムを写したもので、環境変数 KOYA_FAKE_LOG があれば偽のエンジンとして振る舞う。

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	envdomain "github.com/perorin0418/koya/internal/environment/domain"
	profapp "github.com/perorin0418/koya/internal/profile/application"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

func TestMain(m *testing.M) {
	if log := os.Getenv("KOYA_FAKE_LOG"); log != "" {
		os.Exit(fakeEngineMain(log, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeEngineMain は偽のエンジン。1 回の呼び出しの引数を 1 行に記録し（引数の中の改行は \n と書く。
// ユーザーの登録のスクリプトの行「rm -f "$tmp"」などが、別の呼び出しの行に見えないように）、次のように答える。
// info は KOYA_FAKE_INFO、image inspect の koya.hash は KOYA_FAKE_HASH、container inspect は KOYA_FAKE_INSPECT（空なら終了コード 1）。
// コンテナに入る exec -i は、最後の引数が exit3 なら 3、exit0 なら 0 で終わり、KOYA_FAKE_MARK があれば印を作って 10 秒待つ。
// 待つあいだは、本物のエンジン（コンテナの中へ Ctrl のイベントを渡し、自分は終わらない）と同じく、Ctrl-C・Ctrl-Break では終わらない。
// 終わると、koya が自身の終わる前に exec の終わりを見て使い捨てを消す（rm -f）ことがあり、AC-0005-23 の前提（10 秒待って 0 で終わる）と合わなくなる。
func fakeEngineMain(log string, args []string) int {
	if f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, strings.ReplaceAll(strings.Join(args, "\x1f"), "\n", `\n`))
		f.Close()
	}
	j := strings.Join(args, " ")
	switch {
	case len(args) > 0 && args[0] == "info":
		fmt.Println(os.Getenv("KOYA_FAKE_INFO"))
	case strings.HasPrefix(j, "image inspect --format") && strings.Contains(j, "koya.hash"):
		fmt.Println(os.Getenv("KOYA_FAKE_HASH"))
	case strings.HasPrefix(j, "container inspect"):
		v := os.Getenv("KOYA_FAKE_INSPECT")
		if v == "" {
			return 1
		}
		fmt.Println(v)
	case len(args) > 1 && args[0] == "exec" && args[1] == "-i":
		switch args[len(args)-1] {
		case "exit3":
			return 3
		case "exit0":
			return 0
		}
		if m := os.Getenv("KOYA_FAKE_MARK"); m != "" {
			signal.Notify(make(chan os.Signal, 1), os.Interrupt)
			os.WriteFile(m, []byte("x"), 0o644)
			time.Sleep(10 * time.Second)
		}
	}
	return 0
}

type winCLI struct {
	t                *testing.T
	root, wd, binDir string
	koya, log        string
	env              []string
}

func newWinCLI(t *testing.T, engine string) *winCLI {
	t.Helper()
	root := t.TempDir()
	c := &winCLI{t: t, root: root, binDir: filepath.Join(root, "bin"), log: filepath.Join(root, "engine.log")}
	home := filepath.Join(root, "home")
	c.wd = filepath.Join(home, "proj")
	for _, d := range []string{c.wd, c.binDir, filepath.Join(root, "cfg")} {
		os.MkdirAll(d, 0o755)
	}
	c.koya = filepath.Join(root, "koya.exe")
	if b, err := exec.Command("go", "build", "-buildvcs=false", "-o", c.koya, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	self, _ := os.Open(os.Args[0])
	dst, _ := os.Create(filepath.Join(c.binDir, engine+".exe"))
	io.Copy(dst, self)
	self.Close()
	dst.Close()
	hash, err := profapp.NewStore(profdomain.LinuxSettings(), filepath.Join(root, "cfg", "koya")).Hash("base")
	if err != nil {
		t.Fatal(err)
	}
	c.env = []string{
		"PATH=" + c.binDir, "SystemRoot=" + os.Getenv("SystemRoot"), "USERPROFILE=" + home, "HOME=" + home,
		"APPDATA=" + filepath.Join(root, "appdata"), "LOCALAPPDATA=" + filepath.Join(root, "local"),
		"XDG_CONFIG_HOME=" + filepath.Join(root, "cfg"), "XDG_DATA_HOME=" + filepath.Join(root, "data"), "XDG_CACHE_HOME=" + filepath.Join(root, "cache"),
		"KOYA_NO_UPDATE_CHECK=1", "KOYA_FAKE_LOG=" + c.log, "KOYA_FAKE_HASH=" + string(hash),
	}
	return c
}

func (c *winCLI) command(extra []string, args ...string) *exec.Cmd {
	cmd := exec.Command(c.koya, args...)
	cmd.Dir = c.wd
	cmd.Env = append(append([]string(nil), c.env...), extra...)
	return cmd
}

func (c *winCLI) calls() []string {
	b, _ := os.ReadFile(c.log)
	return strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\x1f", " ")), "\n")
}

// AC-0001-39: Windows の koya で常駐のコンテナに入ったコマンドの終了コード（0 を含む）で終わり、「koya: 」の行を出さない。
func TestAC_0001_39_WindowsResidentExitCode(t *testing.T) {
	c := newWinCLI(t, "podman")
	name := string(envdomain.NewContainerName("base", envdomain.WorkDir(c.wd)))
	hash := strings.TrimPrefix(c.env[len(c.env)-1], "KOYA_FAKE_HASH=")
	// コンテナは今回と同じオプションで作られたもの（koya.opts は、既定で使うパッケージのキャッシュ <LOCALAPPDATA>\koya\pkg-cache\base だけ）。
	// 違うと、作成時の設定の違いの警告（koya: 警告: …）が出る（INV-0019）。
	opts := "pkg-cache=" + filepath.Join(c.root, "local", "koya", "pkg-cache", "base")
	inspect := "KOYA_FAKE_INSPECT=/" + name + "\tbase\t" + c.wd + "\trunning\t" + hash + "\t" + opts
	for _, x := range []struct {
		cmd  string
		code int
	}{{"exit3", 3}, {"exit0", 0}} {
		cmd := c.command([]string{inspect, "KOYA_FAKE_INFO=false"}, "run", "--no-gpu", "base", "--", x.cmd)
		var se bytes.Buffer
		cmd.Stderr = &se
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		t.Logf("実際: %s: 終了コード=%d", x.cmd, code)
		t.Logf("実際: %s: 標準エラー=%s", x.cmd, actualQ(se.String()))
		if code != x.code || strings.Contains(se.String(), "koya: ") {
			t.Errorf("%s: 終了コード %d・標準エラー %q", x.cmd, code, se.String())
		}
	}
}

var procGenerateConsoleCtrlEvent = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

// AC-0005-23: Windows の koya の使い捨てのコンテナの中にいるあいだに CTRL_BREAK_EVENT を送ると、koya は exec の終わりを待たずに終わり、使い捨てを消さない。
func TestAC_0005_23_WindowsCtrlBreak(t *testing.T) {
	c := newWinCLI(t, "docker")
	mark := filepath.Join(c.root, "mark")
	cmd := c.command([]string{"KOYA_FAKE_INFO=[]", "KOYA_FAKE_MARK=" + mark}, "run", "--rm", "--no-gpu", "base", "--", "true")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(mark); err == nil {
			break
		}
		if time.Now().After(deadline) {
			cmd.Process.Kill()
			t.Fatalf("偽のエンジンが印のファイルを作りません: %q", c.calls())
		}
		time.Sleep(100 * time.Millisecond)
	}
	start := time.Now()
	const ctrlBreak = 1
	if r, _, e := procGenerateConsoleCtrlEvent.Call(ctrlBreak, uintptr(cmd.Process.Pid)); r == 0 {
		cmd.Process.Kill()
		cmd.Wait()
		t.Skipf("GenerateConsoleCtrlEvent を使えません（コンソールが無い環境）: %v", e)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
		t.Logf("実際: CTRL_BREAK_EVENT から終わるまで=%s", actualQ(time.Since(start).String()))
		if time.Since(start) >= 10*time.Second {
			t.Errorf("exec の終わりを待っています")
		}
	case <-time.After(30 * time.Second):
		cmd.Process.Kill()
		t.Fatal("CTRL_BREAK_EVENT で koya が終わりません")
	}
	time.Sleep(11 * time.Second) // 偽のエンジンが終わるのを待つ
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(c.calls()))
	for _, l := range c.calls() {
		if strings.HasPrefix(l, "rm -f ") {
			t.Errorf("使い捨てを消しました: %q", l)
		}
	}
}
