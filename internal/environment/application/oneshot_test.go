//go:build !windows

package application

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
)

// 使い捨ての隔離環境（koya run --rm）の受入基準（FEAT-0005）。プロセス ID は 4242 に差し替える。

func rm(o RunOptions) RunOptions { o.Rm = true; return o }

func (h *harness) oneshot(profile string) string { return h.name(profile) + "-tmp4242" }

func TestAC_0005_01_OneshotCreateArgs(t *testing.T) {
	h := newHarness(t)
	h.wd = filepath.Join(h.root, "x", "proj")
	os.MkdirAll(h.wd, 0o755)
	o := noPkg(noGPU(opts("base", "true")))
	o.Env = []string{"A=1"}
	h.mustRun(rm(o))
	sum := sha256.Sum256([]byte(h.wd))
	name := "koya-base-proj-" + hex.EncodeToString(sum[:])[:8]
	eqv(t, h.name("base"), name)
	run := h.fe.runArgs()
	head := []string{"run", "--init", "-d", "--name", name + "-tmp4242", "--entrypoint", "sleep", "--label", "koya.oneshot=true",
		"--label", "koya.managed=true", "--label", "koya.profile=base", "--label", "koya.workdir=" + h.wd}
	eqs(t, run[:len(head)], head)
	logActual(t, "エンジンに渡した引数", run)
	if !contains(run, "--label", "koya.hash="+h.hashOf("base"), "--label", "koya.opts=e=A=1", "--hostname", "koya-base") ||
		strings.Join(run[len(run)-2:], " ") != "localhost/koya/base:latest infinity" {
		t.Fatal(run)
	}
	// 常駐の隔離環境を作るときの引数と同じ
	h2 := newHarness(t)
	h2.wd, h2.home = h.wd, h.home
	h2.mustRun(o)
	persistent := h2.fe.runArgs()
	eqs(t, run[9:], persistent[7:])
	setup := h.fe.find("exec", "-u", "0")
	logActual(t, "利用者を作る exec", setup)
	if len(setup) == 0 || setup[0][3] != name+"-tmp4242" {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0005_02_WindowsOneshotCreateArgs(t *testing.T) {
	fe := &fakeEngine{bin: "docker.exe", prefix: engdomain.WindowsEnginePrefix()}
	e := engapp.NewEngine(fe, engdomain.Docker, false, true)
	h, _ := windowsHarness(t, `C:\work\proj`)
	one := domain.NewOneShotEnvironment(h.svc.ops(), "base", `C:\work\proj`, 4242)
	user := domain.WindowsContainerUser("me")
	r := &runState{engine: e, user: user, wd: `C:\work\proj`, spec: domain.ContainerSpec{Name: one.Name, Image: "localhost/koya/base:latest", Target: domain.WindowsTarget,
		ExtraLabels: []string{domain.OneshotLabel}, Labels: domain.Labels{Profile: "base", WorkDir: `C:\work\proj`}, User: user,
		ContainerWorkDir: domain.WindowsContainerPath(`C:\work\proj`)}}
	if err := h.svc.create(r); err != nil {
		t.Fatal(err)
	}
	run := fe.calls[0][2:]
	eqs(t, run[:9], []string{"run", "-d", "--name", string(one.Name), "--entrypoint", "powershell.exe", "--label", "koya.oneshot=true", "--label"})
	eqv(t, run[9], "koya.managed=true")
	eqs(t, run[len(run)-5:], []string{"localhost/koya/base:latest", "-NoLogo", "-NoProfile", "-Command", "while ($true) { Start-Sleep -Seconds 3600 }"})
	logActual(t, "使い捨てのコンテナ名", string(one.Name))
	if one.Name != "koya-base-proj-7b11760b-tmp4242" {
		t.Fatal(one.Name)
	}
}

func TestAC_0005_03_OneshotCreateFailure(t *testing.T) {
	h := newHarness(t)
	h.onPrefix("run", reply{stderr: "boom", code: 125})
	expectErr(t, h.run(rm(noPkg(noGPU(opts("base", "true"))))), "podman run: boom")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("rm -f") || len(h.fe.find("exec", "-i")) != 0 {
		t.Fatal(h.fe.joined())
	}
}

func oneshotConfig(h *harness) (string, string) {
	home, pc := filepath.Join(h.root, "t", "home"), filepath.Join(h.root, "t", "pc")
	h.config("home.linux.dir = "+home, "pkg-cache.linux.dir = "+pc)
	return home, pc
}

func TestAC_0005_04_NoCreationLines(t *testing.T) {
	h := newHarness(t)
	home, pc := oneshotConfig(h)
	o := noGPU(opts("base", "true"))
	o.Home = true
	h.mustRun(rm(o))
	logActual(t, "標準エラー", h.stderr.String())
	for _, p := range []string{"koya: コンテナ", "koya: 永続ホーム", "koya: パッケージのキャッシュ"} {
		if strings.Contains(h.stderr.String(), p) {
			t.Fatal(h.stderr.String())
		}
	}
	run := h.fe.runArgs()
	logActual(t, "エンジンに渡した引数", run)
	if !contains(run, "-v", filepath.Join(home, "base")+":"+h.home+":z") || !contains(run, "-v", filepath.Join(pc, "base")+":/var/cache/koya:z") {
		t.Fatal(run)
	}
}

func TestAC_0005_05_PersistentUntouched(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "exited", "old", "")
	o := noPkg(noGPU(opts("base", "true")))
	o.Env = []string{"A=1"}
	h.mustRun(rm(o))
	c := h.name("base")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has("container inspect --format "+engdomain.InspectFormat+" "+c) || h.fe.has("start "+c) {
		t.Fatal(h.fe.joined())
	}
	for _, l := range h.fe.joined() {
		if l == "rm -f "+c || strings.HasPrefix(l, "exec") && strings.Contains(l, " "+c+" ") {
			t.Fatal(l)
		}
	}
	logActual(t, "作成したコンテナ名", h.fe.runArgs()[4])
	logActual(t, "標準エラー", h.stderr.String())
	if h.fe.runArgs()[4] != c+"-tmp4242" || strings.Contains(h.stderr.String(), "警告: 既存のコンテナ") || strings.Contains(h.stderr.String(), "イメージが更新") {
		t.Fatal(h.stderr.String())
	}
}

func TestAC_0005_06_GpuDetectedEvenIfPersistentExists(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "gpu")
	o := noPkg(opts("base", "true"))
	o.GPU = true
	expectErr(t, h.run(rm(o)), domain.ErrNoGpuDevice.Error())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if h.fe.runArgs() != nil {
		t.Fatal("run")
	}
	h.reset()
	h.mustRun(o)
	logActual(t, "GPU を探した回数", h.gpuCalls)
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.gpuCalls != 0 || h.fe.last()[0] != "exec" {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0005_07_ProjectHomeUsesPersistentName(t *testing.T) {
	h := newHarness(t)
	home, _ := oneshotConfig(h)
	o := noGPU(opts("base", "true"))
	o.Home, o.HomeScope = true, "project"
	h.mustRun(rm(o))
	dir := filepath.Join(home, h.name("base"))
	_, statErr := os.Stat(dir)
	logActual(t, "永続ホームの stat のエラー", statErr)
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if _, err := os.Stat(dir); err != nil || !contains(h.fe.runArgs(), "-v", dir+":"+h.home+":z") {
		t.Fatal(err, h.fe.runArgs())
	}
	_, statErr = os.Stat(filepath.Join(home, h.oneshot("base")))
	logActual(t, "使い捨ての名前のディレクトリの stat のエラー", statErr)
	if _, err := os.Stat(filepath.Join(home, h.oneshot("base"))); err == nil {
		t.Fatal("使い捨ての名前のディレクトリ")
	}
}

func TestAC_0005_08_ChildProcessWithTTY(t *testing.T) {
	h := newHarness(t)
	h.wd = filepath.Join(h.root, "x", "proj")
	os.MkdirAll(h.wd, 0o755)
	h.svc.StdinTTY = func() bool { return true }
	h.svc.StdoutTTY = func() bool { return true }
	h.env["TERM"] = "xterm-kitty"
	var execs int
	h.fe.execErr = errors.New("プロセスを置き換えた")
	h.fe.command = func(args []string) *exec.Cmd { execs++; return exec.Command("true") }
	h.mustRun(rm(noPkg(noGPU(opts("base", "echo", "hi")))))
	j := h.fe.joined()
	eqv(t, j[len(j)-3], "exec -i -t -e TERM=xterm-kitty -w "+h.wd+" "+h.oneshot("base")+" echo hi")
	eqv(t, j[len(j)-2], "rm -f "+h.oneshot("base"))
	logActual(t, "子プロセスとして動かした回数", execs)
	if execs != 1 {
		t.Fatal("子プロセスとして動かしていない")
	}
}

func TestAC_0005_09_StdinPassedThrough(t *testing.T) {
	h := newHarness(t)
	h.svc.Stdin = strings.NewReader("data\n")
	h.fe.command = func([]string) *exec.Cmd { return exec.Command("cat") }
	h.mustRun(rm(noPkg(noGPU(opts("base")))))
	c := h.fe.find("exec", "-i", "-w")
	logActual(t, "exec の呼び出し", c)
	if len(c) != 1 || !contains(c[0], "sh", "-c", domain.DefaultShell[2]) {
		t.Fatal(h.fe.joined())
	}
	eqv(t, h.stdout.String(), "data\n")
}

func exitWith(code string) func([]string) *exec.Cmd {
	return func([]string) *exec.Cmd { return exec.Command("sh", "-c", "exit "+code) }
}

func TestAC_0005_10_ExitCodeAndCleanup(t *testing.T) {
	h := newHarness(t)
	h.fe.command = exitWith("3")
	err := h.run(rm(noPkg(noGPU(opts("base", "false")))))
	var ee ExitError
	logActual(t, "エラー", err)
	if !errors.As(err, &ee) || ee != 3 {
		t.Fatal(err)
	}
	j := h.fe.joined()
	logActual(t, "エンジンの呼び出し", j)
	if !strings.HasPrefix(j[len(j)-3], "exec -i") || j[len(j)-2] != "rm -f "+h.oneshot("base") {
		t.Fatal(j)
	}
}

// AC-0005-11 のうち、シグナルで終わった子の終了コード（Go の ExitCode が -1）を返すこと。255 で終わるのは cmd/koya の検査。
func TestAC_0005_11_SignalExitCode(t *testing.T) {
	h := newHarness(t)
	h.fe.command = func([]string) *exec.Cmd { return exec.Command("sh", "-c", "kill -9 $$") }
	err := h.run(rm(noPkg(noGPU(opts("base", "true")))))
	var ee ExitError
	logActual(t, "エラー", err)
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !errors.As(err, &ee) || ee != -1 || !h.fe.has("rm -f "+h.oneshot("base")) {
		t.Fatal(err, h.fe.joined())
	}
}

func TestAC_0005_12_ZeroExit(t *testing.T) {
	h := newHarness(t)
	h.mustRun(rm(noPkg(noGPU(opts("base", "true")))))
	logActual(t, "標準エラー", h.stderr.String())
	if strings.Contains(h.stderr.String(), "koya: ") {
		t.Fatal(h.stderr.String())
	}
}

// AC-0005-13 のうち、exec を起動できなかったときに Go のエラーを返し、使い捨てを消すこと。
func TestAC_0005_13_ExecStartFailure(t *testing.T) {
	h := newHarness(t)
	f := filepath.Join(h.root, "noexec")
	os.WriteFile(f, []byte("#!/bin/sh\n"), 0o644)
	h.fe.command = func([]string) *exec.Cmd { return exec.Command(f) }
	err := h.run(rm(noPkg(noGPU(opts("base", "true")))))
	var ee ExitError
	logActual(t, "エラー", err)
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if err == nil || errors.As(err, &ee) || !strings.Contains(err.Error(), "permission denied") || !h.fe.has("rm -f "+h.oneshot("base")) {
		t.Fatal(err)
	}
}

func TestAC_0005_14_OneshotVolumesRemoved(t *testing.T) {
	h := newHarness(t)
	n := h.oneshot("base")
	h.onPrefix("volume ls", reply{out: n + "-unc\n" + n + "-unc-1\n" + n + "-uncx\nother\n"})
	h.mustRun(rm(noPkg(noGPU(opts("base", "true")))))
	j := h.fe.joined()
	eqs(t, j[len(j)-4:], []string{"rm -f " + n, "volume ls -q --filter name=" + n + "-unc", "volume rm -f " + n + "-unc", "volume rm -f " + n + "-unc-1"})
}

func TestAC_0005_15_RmFailureIgnored(t *testing.T) {
	h := newHarness(t)
	h.onPrefix("rm -f", reply{stderr: "no such container", code: 1})
	h.mustRun(rm(noPkg(noGPU(opts("base", "true")))))
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "標準エラー", h.stderr.String())
	if h.fe.has("volume ls") || strings.Contains(h.stderr.String(), "no such container") {
		t.Fatal(h.fe.joined(), h.stderr.String())
	}
}

func TestAC_0005_16_VolumeRmFailureIgnored(t *testing.T) {
	h := newHarness(t)
	n := h.oneshot("base")
	h.onPrefix("volume ls", reply{out: n + "-unc\n" + n + "-unc-1\n"})
	h.onPrefix("volume rm -f "+n+"-unc", reply{code: 1})
	h.fe.command = exitWith("4")
	err := h.run(rm(noPkg(noGPU(opts("base", "true")))))
	var ee ExitError
	logActual(t, "エラー", err)
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !errors.As(err, &ee) || ee != 4 || h.fe.has("volume rm -f "+n+"-unc-1") {
		t.Fatal(err, h.fe.joined())
	}
}

func TestAC_0005_17_DirectoriesKept(t *testing.T) {
	h := newHarness(t)
	home, pc := oneshotConfig(h)
	o := noGPU(opts("base", "true"))
	o.Home = true
	h.mustRun(rm(o))
	for _, p := range []string{filepath.Join(home, "base"), filepath.Join(pc, "base")} {
		_, statErr := os.Stat(p)
		logActual(t, "ディレクトリの stat のエラー（"+p+"）", statErr)
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAC_0005_20_OptionsApplyToOneshot(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "")
	o := noPkg(noGPU(opts("base", "true")))
	o.Net, o.Ports = "none", []string{"8080:80"}
	h.mustRun(rm(o))
	run := h.fe.runArgs()
	logActual(t, "エンジンに渡した引数", run)
	logActual(t, "標準エラー", h.stderr.String())
	if !contains(run, "--network", "none") || !contains(run, "-p", "8080:80") || !contains(run, "--label", "koya.opts=net=none;p=8080:80") ||
		strings.Contains(h.stderr.String(), "警告") {
		t.Fatal(run, h.stderr.String())
	}
}

func TestAC_0005_21_NoSessionForOneshot(t *testing.T) {
	h := newHarness(t)
	h.svc.StdinTTY = func() bool { return true }
	h.svc.StdoutTTY = func() bool { return true }
	h.onPrefix(`image inspect --format {{index .Config.Labels "koya.session"}}`, reply{out: "true\n"})
	h.mustRun(rm(noPkg(noGPU(opts("base")))))
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has(`image inspect --format {{index .Config.Labels "koya.session"}}`) {
		t.Fatal(h.fe.joined())
	}
	c := h.fe.find("exec", "-i", "-t")
	logActual(t, "exec の呼び出し", c)
	if len(c) != 1 || !contains(c[0], domain.DefaultShell...) {
		t.Fatal(h.fe.joined())
	}
	h = newHarness(t)
	h.svc.StdinTTY = func() bool { return true }
	h.svc.StdoutTTY = func() bool { return true }
	o := rm(noPkg(noGPU(opts("base"))))
	o.Session = domain.SessionFlag{Enabled: true, Given: true}
	expectErr(t, h.run(o), "--session と --rm は同時に指定できません")
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if h.fe.runArgs() != nil {
		t.Fatal("run")
	}
}

// AC-0005-22：使い捨ての隔離環境は koya ls に出て、koya attach はつながない。
func TestAC_0005_22_OneshotInLsNotAttach(t *testing.T) {
	h := newHarness(t)
	n := h.oneshot("base")
	h.onPrefix("ps -a -q --filter label=koya.managed=true --filter label=koya.workdir="+h.wd, reply{out: "id1\n"})
	h.onPrefix("container inspect --format "+engdomain.InspectFormat+" id1", reply{out: "/" + n + "\tbase\t" + h.wd + "\trunning\t\t\n"})
	if err := h.svc.List(ListOptions{}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "標準出力", h.stdout.String())
	if !strings.Contains(h.stdout.String(), "base     running  -         "+n) {
		t.Fatal(h.stdout.String())
	}
	expectErr(t, h.svc.Attach(AttachOptions{Args: []string{"base"}}), "このディレクトリに起動中の base のコンテナはありません（koya ls で確認できます）")
}

func TestAC_0005_26_DoodDetectedEvenIfPersistentExists(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "dood")
	h.onPrefix("info --format {{.Host.RemoteSocket.Path}}", reply{out: "/run/podman/podman.sock\ttrue\n"})
	h.onArg("stat", reply{out: "0\n"})
	o := noPkg(noGPU(opts("base", "true")))
	o.Dood = true
	h.mustRun(rm(o))
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.Contains(h.stderr.String(), "koya: ホストの podman（/run/podman/podman.sock）をコンテナ内から使えるようにします（/run/podman/podman.sock）\n") {
		t.Fatal(h.stderr.String())
	}
	run := h.fe.runArgs()
	logActual(t, "エンジンに渡した引数", run)
	if run[4] != h.oneshot("base") || !contains(run, "-v", "/run/podman/podman.sock:/run/podman/podman.sock") {
		t.Fatal(run)
	}
}

func TestAC_0005_27_ShellWarningBeforeCreateFailure(t *testing.T) {
	h := newHarness(t)
	h.svc.StdinTTY = func() bool { return true }
	h.onPrefix("run", reply{stderr: "boom", code: 125})
	expectErr(t, h.run(rm(noPkg(noGPU(opts("base"))))), "podman run: boom")
	eqv(t, h.stderr.String(), shellWarning)
}

func TestAC_0005_28_WinConflictsWithRm(t *testing.T) {
	for _, c := range []struct {
		f    domain.RunFlags
		want string
	}{
		{domain.RunFlags{Win: true, GPU: true}, "--gpu は --win（Windows コンテナ）では使えません"},
		{domain.RunFlags{Win: true, Dood: true}, "--dood は --win（Windows コンテナ）では使えません"},
		{domain.RunFlags{Win: true, PkgCache: true}, "--pkg-cache は --win（Windows コンテナ）では使えません"},
	} {
		h := newHarness(t)
		h.wd = "/"
		expectErr(t, h.run(RunOptions{RunFlags: c.f, Rm: true}), c.want)
		logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
		if len(h.fe.calls) != 0 {
			t.Fatal(h.fe.joined())
		}
	}
}

// AC-0010-22-KEEP-HOME: 使い捨てのコンテナを消しても、永続ホームとパッケージのキャッシュのディレクトリは残る。
func TestAC_0010_22_OneshotKeepsHome(t *testing.T) {
	h := newHarness(t)
	var keep []string
	for _, d := range []string{filepath.Join(h.data, "koya", "home", "base"), filepath.Join(h.cache, "koya", "pkg-cache", "base")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(d, "keep")
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		keep = append(keep, f)
	}
	o := noGPU(opts("base", "true"))
	o.Home = true
	h.mustRun(rm(o))
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has("rm -f " + h.oneshot("base")) {
		t.Fatalf("使い捨てが消されていない: %q", h.fe.joined())
	}
	for _, f := range keep {
		_, err := os.Stat(f)
		t.Logf("実際: %s の有無のエラー=%v", filepath.Base(filepath.Dir(filepath.Dir(f)))+"/base/keep", err)
		if err != nil {
			t.Errorf("消えている: %v", err)
		}
	}
}
