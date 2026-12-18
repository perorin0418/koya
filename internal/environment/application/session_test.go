//go:build !windows

package application

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
)

// セッションの受入基準（FEAT-0006）。

func tty(h *harness) {
	h.svc.StdinTTY = func() bool { return true }
	h.svc.StdoutTTY = func() bool { return true }
}

func session(o RunOptions, name string) RunOptions {
	o.Session = domain.SessionFlag{Enabled: true, Name: name, Given: true}
	return o
}

const sessionLabel = `image inspect --format {{index .Config.Labels "koya.session"}} localhost/koya/base:latest`

func TestAC_0006_02_SessionDoesNotTakeValue(t *testing.T) {
	h := newHarness(t)
	tty(h)
	h.mustRun(session(noPkg(noGPU(opts("claude"))), ""))
	run := h.fe.runArgs()
	logActual(t, "エンジンに渡した引数", run)
	if run[len(run)-2] != "localhost/koya/claude:latest" {
		t.Fatal(run)
	}
	c := h.fe.last()
	eqs(t, c[len(c)-5:], []string{"sh", "-c", domain.SessionNewScript, "koya-session", "shell"})
}

func TestAC_0006_03_SessionAndNoSession(t *testing.T) {
	for _, name := range []string{"", "work"} {
		h := newHarness(t)
		o := session(RunOptions{}, name)
		o.NoSession = true
		expectErr(t, h.run(o), "--session と --no-session は同時に指定できません")
		logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
		if len(h.fe.calls) != 0 {
			t.Fatal(h.fe.joined())
		}
	}
}

func TestAC_0006_04_SessionFalseAndNoSession(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "")
	o := noPkg(noGPU(opts("base", "true")))
	o.Session = domain.SessionFlag{Given: true}
	o.NoSession = true
	h.mustRun(o)
	eqs(t, h.fe.last()[len(h.fe.last())-1:], []string{"true"})
}

func sessionHarness(t *testing.T, label string) *harness {
	h := newHarness(t)
	tty(h)
	h.onPrefix(sessionLabel, reply{out: label})
	h.existing("base", "running", "", "")
	return h
}

func TestAC_0006_05_SessionFromProfileDefault(t *testing.T) {
	h := sessionHarness(t, "true\n")
	h.mustRun(noPkg(noGPU(opts("base"))))
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has(sessionLabel) {
		t.Fatal(h.fe.joined())
	}
	c := h.fe.last()
	eqs(t, c[len(c)-5:], []string{"sh", "-c", domain.SessionNewScript, "koya-session", "shell"})
}

func isShell(c []string) bool { return contains(c, domain.DefaultShell...) }

func TestAC_0006_06_DefaultNotUsed(t *testing.T) {
	for i := 1; i <= 4; i++ {
		h := sessionHarness(t, "true\n")
		o := noPkg(noGPU(opts("base")))
		switch i {
		case 1:
			o.NoSession = true
		case 2:
			o.Session = domain.SessionFlag{Given: true}
		case 3:
			h.svc.StdoutTTY = func() bool { return false }
		case 4:
			h.existing("base", "running", "old", "")
		}
		h.mustRun(o)
		logActual(t, "エンジンの呼び出し", h.fe.joined())
		logActual(t, "最後に渡した引数", h.fe.last())
		if h.fe.has(sessionLabel) || !isShell(h.fe.last()) {
			t.Fatal(i, h.fe.joined())
		}
		logActual(t, "標準エラー", h.stderr.String())
		if i == 4 && !strings.Contains(h.stderr.String(), "イメージが更新されています") {
			t.Fatal(h.stderr.String())
		}
	}
}

func TestAC_0006_07_LabelMustBeExactlyTrue(t *testing.T) {
	for _, rep := range []reply{{out: "True\n"}, {out: "<no value>\n"}, {code: 1}} {
		h := newHarness(t)
		tty(h)
		h.onPrefix(sessionLabel, rep)
		h.existing("base", "running", "", "")
		h.mustRun(noPkg(noGPU(opts("base"))))
		logActual(t, "最後に渡した引数", h.fe.last())
		if !isShell(h.fe.last()) {
			t.Fatal(h.fe.joined())
		}
	}
}

func TestAC_0006_08_ExplicitSessionErrors(t *testing.T) {
	h := newHarness(t)
	expectErr(t, h.run(session(noPkg(noGPU(opts("base"))), "")), "--session は端末から実行してください（ssh なら -t を付けてください）")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has("image inspect") || h.fe.runArgs() != nil || len(h.fe.find("exec")) != 0 {
		t.Fatal(h.fe.joined())
	}
	h = newHarness(t)
	expectErr(t, h.run(rm(session(noPkg(noGPU(opts("base"))), ""))), "--session と --rm は同時に指定できません")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has("image inspect") || h.fe.runArgs() != nil || len(h.fe.find("exec")) != 0 {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0006_09_DefaultNotUsedWithoutTTY(t *testing.T) {
	h := newHarness(t)
	h.onPrefix(sessionLabel, reply{out: "true\n"})
	h.existing("base", "running", "", "")
	h.mustRun(noPkg(noGPU(opts("base", "true"))))
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has(sessionLabel) {
		t.Fatal(h.fe.joined())
	}
	eqs(t, h.fe.last()[len(h.fe.last())-1:], []string{"true"})
}

func TestAC_0006_11_SessionWithCommand(t *testing.T) {
	h := newHarness(t)
	tty(h)
	h.wd = filepath.Join(h.root, "x", "proj")
	os.MkdirAll(h.wd, 0o755)
	h.env["TERM"] = "xterm"
	h.mustRun(session(noPkg(noGPU(opts("base", "npm", "run", "dev"))), "dev"))
	c := h.name("base")
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if !strings.Contains(h.stderr.String(), "koya: コンテナ "+c+" を作成します") || h.fe.runArgs()[4] != c {
		t.Fatal(h.stderr.String())
	}
	eqs(t, h.fe.last(), []string{"exec", "-i", "-t", "-e", "TERM=xterm", "-w", h.wd, c, "sh", "-c", domain.SessionNewScript, "koya-session", "dev", "npm", "run", "dev"})
	// 作成の run はセッションを使わないときと同じ形
	h2 := newHarness(t)
	h2.wd, h2.home = h.wd, h.home
	h2.mustRun(noPkg(noGPU(opts("base", "true"))))
	eqs(t, h.fe.runArgs(), h2.fe.runArgs())
}

// fakeBin は PATH に置く偽のコマンドを作る。
func fakeBin(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// hideKoyaConf は、テストを動かす機械（koya のコンテナの中など）に /etc/koya/tmux.conf があるとき、
// スクリプトを別のマウント名前空間で動かし、/etc/koya を空の tmpfs で隠す。隠せなければ飛ばす。
func hideKoyaConf(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("/etc/koya/tmux.conf"); err != nil {
		return
	}
	if err := exec.Command("/usr/bin/unshare", "-rm", "/bin/sh", "-c", "/usr/bin/mount -t tmpfs none /etc/koya").Run(); err != nil {
		t.Skip("/etc/koya/tmux.conf があり、unshare で隠せない")
	}
	hideEtcKoya = true
	t.Cleanup(func() { hideEtcKoya = false })
}

var hideEtcKoya bool

func runScript(t *testing.T, path string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("/bin/sh", args...)
	if hideEtcKoya {
		cmd = exec.Command("/usr/bin/unshare", append([]string{"-rm", "/bin/sh", "-c", `/usr/bin/mount -t tmpfs none /etc/koya && exec /bin/sh "$@"`, "sh"}, args...)...)
	}
	cmd.Env = []string{"PATH=" + path, "TERM=dumb"}
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

func TestAC_0006_13_NewScriptRunsTmux(t *testing.T) {
	hideKoyaConf(t)
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	fakeBin(t, dir, "tmux", `echo "$* TERM=$TERM" >> `+log+"\n")
	fakeBin(t, dir, "tput", "exit 1\n")
	runScript(t, dir, "-c", domain.SessionNewScript, "koya-session", "work")
	runScript(t, dir, "-c", domain.SessionNewScript, "koya-session", "work", "vim", "a.txt")
	b, _ := os.ReadFile(log)
	eqv(t, string(b), "new-session -A -D -s work TERM=xterm-256color\nnew-session -A -D -s work -- vim a.txt TERM=xterm-256color\n")
}

func TestAC_0006_14_NoTmux(t *testing.T) {
	out, code := runScript(t, t.TempDir(), "-c", domain.SessionNewScript, "koya-session", "work")
	logActual(t, "終了コード", code)
	logActual(t, "出力", out)
	if code != 127 || out != "koya: このイメージには tmux がないため、セッション機能を使えません（プロファイルに tmux を入れてください）\n" {
		t.Fatal(code, out)
	}
}

func TestAC_0006_27_AttachScript(t *testing.T) {
	hideKoyaConf(t)
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	fakeBin(t, dir, "tput", "exit 0\n")
	fakeBin(t, dir, "tmux", `echo "$*" >> `+log+"\n"+`[ "$1" = has-session ] && exit 1; exit 0`+"\n")
	out, code := runScript(t, dir, "-c", domain.SessionAttachScript, "koya-session", "work")
	logActual(t, "終了コード", code)
	logActual(t, "出力", out)
	if code != 1 || out != "koya: セッション work はありません\n" {
		t.Fatal(code, out)
	}
	fakeBin(t, dir, "tmux", `echo "$*" >> `+log+"\n")
	os.Remove(log)
	runScript(t, dir, "-c", domain.SessionAttachScript, "koya-session", "work")
	b, _ := os.ReadFile(log)
	eqv(t, string(b), "has-session -t =work\nattach-session -d -t =work\n")
}

// --- koya attach ---

func attachHarness(t *testing.T) *harness {
	h := newHarness(t)
	tty(h)
	h.wd = filepath.Join(h.root, "x", "proj")
	os.MkdirAll(h.wd, 0o755)
	h.env["TERM"] = "xterm"
	h.existing("base", "running", "", "")
	return h
}

func (h *harness) listArgs(profile string) string {
	return "exec " + h.name(profile) + " sh -c command -v tmux >/dev/null 2>&1 && tmux ls -F '#{session_name}\t#{session_attached}' 2>/dev/null"
}

func TestAC_0006_19_AttachNamed(t *testing.T) {
	h := attachHarness(t)
	err := h.svc.Attach(AttachOptions{Args: []string{"base", "work"}})
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has(h.listArgs("base")) {
		t.Fatal(h.fe.joined())
	}
	eqs(t, h.fe.last(), []string{"exec", "-i", "-t", "-e", "TERM=xterm", "-w", h.wd, h.name("base"), "sh", "-c", domain.SessionAttachScript, "koya-session", "work"})
}

func TestAC_0006_22_AttachChoosesSession(t *testing.T) {
	h := attachHarness(t)
	h.onPrefix(h.listArgs("base"), reply{out: "  main\t1  \n\nbad\n"})
	err := h.svc.Attach(AttachOptions{Args: []string{"base"}})
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	c := h.fe.last()
	eqs(t, c[len(c)-5:], []string{"sh", "-c", domain.SessionAttachScript, "koya-session", "main"})
	eqs(t, h.fe.find("exec", h.name("base"))[0], []string{"exec", h.name("base"), "sh", "-c", "command -v tmux >/dev/null 2>&1 && tmux ls -F '#{session_name}\t#{session_attached}' 2>/dev/null"})

	h = attachHarness(t)
	h.onPrefix(h.listArgs("base"), reply{out: "a\t0\nb\t1\n"})
	expectErr(t, h.svc.Attach(AttachOptions{Args: []string{"base"}}), "セッションが複数あります。名前を指定してください: a, b")
	h = attachHarness(t)
	h.onPrefix(h.listArgs("base"), reply{code: 1})
	expectErr(t, h.svc.Attach(AttachOptions{Args: []string{"base"}}), "base のコンテナにセッションはありません")
}

func TestAC_0006_23_AttachNeedsRunning(t *testing.T) {
	for _, st := range []string{"", "exited"} {
		h := newHarness(t)
		if st != "" {
			h.existing("base", st, "", "")
		}
		expectErr(t, h.svc.Attach(AttachOptions{Args: []string{"base"}}), "このディレクトリに起動中の base のコンテナはありません（koya ls で確認できます）")
	}
}

func TestAC_0006_24_AttachNeedsTerminal(t *testing.T) {
	h := attachHarness(t)
	h.svc.StdinTTY = func() bool { return false }
	expectErr(t, h.svc.Attach(AttachOptions{Args: []string{"base"}}), "koya attach は端末から実行してください（ssh なら -t を付けてください）")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has(h.listArgs("base")) {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0006_25_AttachDefaultProfile(t *testing.T) {
	h := newHarness(t)
	h.userProfile("web")
	os.WriteFile(filepath.Join(h.wd, ".koya"), []byte("# comment\n  web  \n"), 0o644)
	h.env["KOYA_PROFILE"] = "python"
	expectErr(t, h.svc.Attach(AttachOptions{}), "このディレクトリに起動中の web のコンテナはありません（koya ls で確認できます）")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has("container inspect --format " + engdomain.InspectFormat + " " + h.name("web")) {
		t.Fatal(h.fe.joined())
	}
	expectErr(t, h.svc.Attach(AttachOptions{Args: []string{"node"}}), "このディレクトリに起動中の node のコンテナはありません（koya ls で確認できます）")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has("container inspect --format " + engdomain.InspectFormat + " " + h.name("node")) {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0006_26_AttachNoWorkDirCheck(t *testing.T) {
	h := newHarness(t)
	h.wd = h.home
	expectErr(t, h.svc.Attach(AttachOptions{Args: []string{"base"}}), "このディレクトリに起動中の base のコンテナはありません（koya ls で確認できます）")
	h = newHarness(t)
	expectErr(t, h.svc.Attach(AttachOptions{Win: true, Linux: true}), "--win と --linux は同時に指定できません")
	logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
	if len(h.fe.calls) != 0 {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0006_29_AttachWinProfile(t *testing.T) {
	h := newHarness(t)
	h.wd = filepath.Join(h.root, "x", "proj")
	os.MkdirAll(h.wd, 0o755)
	os.WriteFile(filepath.Join(h.wd, ".koya"), []byte("web\n"), 0o644)
	h.env["KOYA_WIN_PROFILE"], h.env["KOYA_PROFILE"] = "winp", "python"
	fe := &fakeEngine{bin: "docker.exe", prefix: engdomain.WindowsEnginePrefix(), handle: func([]string) (reply, bool) { return reply{code: 1}, true }}
	h.svc.AttachWindowsEngine = func() (*engapp.Engine, error) { return engapp.NewEngine(fe, engdomain.Docker, false, true), nil }
	expectErr(t, h.svc.Attach(AttachOptions{Win: true}), "このディレクトリに起動中の winp のコンテナはありません（koya ls で確認できます）")
	logActual(t, "エンジンの呼び出し", fe.joined())
	logActual(t, "コンテナ名", h.name("winp"))
	if !strings.HasSuffix(fe.joined()[0], " "+h.name("winp")) || !strings.Contains(h.name("winp"), "koya-winp-proj-") {
		t.Fatal(fe.joined())
	}
	fe.calls = nil
	h.svc.Attach(AttachOptions{Win: true, Args: []string{"other"}})
	logActual(t, "エンジンの呼び出し", fe.joined())
	if !strings.HasSuffix(fe.joined()[0], " "+h.name("other")) {
		t.Fatal(fe.joined())
	}
}

func TestAC_0006_30_AttachLinuxFlag(t *testing.T) {
	h := attachHarness(t)
	h.onPrefix(h.listArgs("base"), reply{out: "main\t0\n"})
	err := h.svc.Attach(AttachOptions{Linux: true, Args: []string{"base"}})
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	c := h.fe.last()
	eqs(t, c[len(c)-6:], []string{h.name("base"), "sh", "-c", domain.SessionAttachScript, "koya-session", "main"})
}

func TestAC_0006_31_EmptyListOutput(t *testing.T) {
	h := attachHarness(t)
	h.onPrefix(h.listArgs("base"), reply{out: "  \n\n"})
	expectErr(t, h.svc.Attach(AttachOptions{Args: []string{"base"}}), "base のコンテナにセッションはありません")
}

func TestAC_0006_32_GivenNameUsedAsIs(t *testing.T) {
	h := attachHarness(t)
	err := h.svc.Attach(AttachOptions{Args: []string{"base", "my.sess"}})
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has(h.listArgs("base")) {
		t.Fatal(h.fe.joined())
	}
	c := h.fe.last()
	eqs(t, c[len(c)-1:], []string{"my.sess"})
}

func TestAC_0011_38_WindowsSessionList(t *testing.T) {
	fe := &fakeEngine{bin: "docker.exe", prefix: engdomain.WindowsEnginePrefix(), handle: func([]string) (reply, bool) { return reply{out: "main\t1\nwork\t0\n"}, true }}
	e := engapp.NewEngine(fe, engdomain.Docker, false, true)
	h := newHarness(t)
	ss := h.svc.sessions(e, targetOf(e), "koya-base-app-0123abcd")
	logActual(t, "セッションの一覧", ss)
	if len(ss) != 2 || ss[0] != (domain.Session{Name: "main", Attached: true}) || ss[1] != (domain.Session{Name: "work"}) {
		t.Fatal(ss)
	}
	c := fe.calls[0]
	eqs(t, c[:4], []string{"-H", "npipe:////./pipe/koya_docker", "exec", "koya-base-app-0123abcd"})
	eqs(t, c[4:], domain.Pwsh(domain.WinSessionListScript))
}
