//go:build !windows

package application

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
)

// koya ls・koya stop・koya rm の受入基準（FEAT-0007）。

func (h *harness) psHere() string {
	return "ps -a -q --filter label=koya.managed=true --filter label=koya.workdir=" + h.wd
}

// containers は ps と container inspect の応答を決める（行は <名前>\t<プロファイル>\t<作業ディレクトリ>\t<状態>\t<ハッシュ>\t<作成時の設定>）。
func (h *harness) containers(lines ...string) {
	var ids []string
	for i := range lines {
		ids = append(ids, "c"+string(rune('1'+i)))
	}
	h.onPrefix("ps -a -q", reply{out: strings.Join(ids, "\n") + "\n"})
	h.onPrefix("container inspect --format "+engdomain.InspectFormat+" c1", reply{out: strings.Join(lines, "\n") + "\n"})
}

func row(name, profile, wd, status string) string {
	return strings.Join([]string{name, profile, wd, status, "h", ""}, "\t")
}

func TestAC_0007_01_LsNoContainers(t *testing.T) {
	h := newHarness(t)
	if err := h.svc.List(ListOptions{}); err != nil {
		t.Fatal(err)
	}
	eqv(t, h.stderr.String(), "このディレクトリのコンテナはありません（koya ls -a で全ディレクトリ）\n")
}

func TestAC_0007_02_LsAtHome(t *testing.T) {
	h := newHarness(t)
	h.wd = h.home
	if err := h.svc.List(ListOptions{}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has(h.psHere()) {
		t.Fatal(h.fe.joined())
	}
	eqv(t, h.stderr.String(), "このディレクトリのコンテナはありません（koya ls -a で全ディレクトリ）\n")
}

func TestAC_0007_03_EngineBeforeWorkDir(t *testing.T) {
	h := newHarness(t)
	h.svc.Getwd = func() (string, error) { return "", errors.New("getwd: no such file or directory") }
	h.svc.LinuxEngine = func() (*engapp.Engine, error) {
		return nil, errors.New("podman・docker・nerdctl のどれも見つかりません。どれかをインストールしてください")
	}
	expectErr(t, h.svc.List(ListOptions{}), "podman・docker・nerdctl のどれも見つかりません。どれかをインストールしてください")
}

func TestAC_0007_06_LsAllEmpty(t *testing.T) {
	h := newHarness(t)
	if err := h.svc.List(ListOptions{All: true}); err != nil {
		t.Fatal(err)
	}
	j := h.fe.joined()
	eqs(t, j, []string{"info --format {{.Host.Security.Rootless}}", "ps -a -q --filter label=koya.managed=true"})
	eqv(t, h.stdout.String(), "")
	eqv(t, h.stderr.String(), "koya のコンテナはありません\n")
}

func TestAC_0007_07_LsTable(t *testing.T) {
	h := newHarness(t)
	h.containers("/koya-python-myapp-3fa2b91c\tpython\t"+h.wd+"\texited\th1\t", "/koya-node-myapp-3fa2b91c\tnode\t"+h.wd+"\trunning\th2\tgpu")
	h.onPrefix("exec koya-node-myapp-3fa2b91c sh -c", reply{out: "main\t1\nwork\t0\n"})
	if err := h.svc.List(ListOptions{}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if len(h.fe.find("exec")) != 1 {
		t.Fatal(h.fe.joined())
	}
	eqv(t, h.stdout.String(), "PROFILE  STATUS   SESSIONS    NAME\nnode     running  main*,work  koya-node-myapp-3fa2b91c\npython   exited   -           koya-python-myapp-3fa2b91c\n")
}

func TestAC_0007_08_LsAll(t *testing.T) {
	h := newHarness(t)
	h.containers("/koya-web-b-22222222\tweb\t/src/b\trunning\th\t", "/koya-node-a-11111111\tnode\t/src/a\texited\th\t", "/koya-base-a-11111111\tbase\t/src/a\tcreated\th\t")
	h.onPrefix("exec koya-web-b-22222222", reply{code: 1})
	if err := h.svc.List(ListOptions{All: true}); err != nil {
		t.Fatal(err)
	}
	eqv(t, h.stdout.String(), "PROFILE  STATUS   SESSIONS  WORKDIR  NAME\nbase     created  -         /src/a   koya-base-a-11111111\nnode     exited   -         /src/a   koya-node-a-11111111\nweb      running  -         /src/b   koya-web-b-22222222\n")
}

func TestAC_0007_09_LsSessionsParsing(t *testing.T) {
	h := newHarness(t)
	h.containers("koya-claude-w-12345678\tclaude\t" + h.wd + "\trunning\th\t")
	h.onPrefix("exec koya-claude-w-12345678 sh -c", reply{out: "  claude\t2  \nbroken-line\n\t1\nshell\t0\nx y\t0\n"})
	if err := h.svc.List(ListOptions{}); err != nil {
		t.Fatal(err)
	}
	eqs(t, h.fe.find("exec")[0], []string{"exec", "koya-claude-w-12345678", "sh", "-c", "command -v tmux >/dev/null 2>&1 && tmux ls -F '#{session_name}\t#{session_attached}' 2>/dev/null"})
	eqv(t, h.stdout.String(), "PROFILE  STATUS   SESSIONS           NAME\nclaude   running  claude*,shell,x y  koya-claude-w-12345678\n")
}

func TestAC_0007_12_RmAtHome(t *testing.T) {
	h := newHarness(t)
	h.wd = h.home
	h.containers(row("koya-web-h-aaaaaaaa", "web", h.home, "exited"))
	if err := h.svc.Remove(TargetOptions{}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has(h.psHere()) || !h.fe.has("rm -f koya-web-h-aaaaaaaa") {
		t.Fatal(h.fe.joined())
	}
	eqv(t, h.stderr.String(), "削除しました: web (koya-web-h-aaaaaaaa)\n")
}

func TestAC_0007_13_NoContainersHere(t *testing.T) {
	h := newHarness(t)
	expectErr(t, h.svc.Stop(TargetOptions{}), "このディレクトリのコンテナはありません")
	expectErr(t, h.svc.Remove(TargetOptions{Force: true}), "このディレクトリのコンテナはありません")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("stop") || h.fe.has("rm") {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0007_14_StopProfiles(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-web-w-11111111", "web", h.wd, "running"), row("koya-web-w-11111111-tmp4242", "web", h.wd, "running"))
	expectErr(t, h.svc.Stop(TargetOptions{Profiles: []string{"web", "db"}}), "このディレクトリに db のコンテナはありません")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("stop") {
		t.Fatal(h.fe.joined())
	}
	if err := h.svc.Stop(TargetOptions{Profiles: []string{"web"}}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if len(h.fe.find("stop", "-t", "2")) != 2 {
		t.Fatal(h.fe.joined())
	}
	got := strings.Split(strings.TrimSpace(h.stderr.String()), "\n")
	logActual(t, "標準エラー", h.stderr.String())
	if len(got) != 2 || !strings.Contains(h.stderr.String(), "停止しました: web (koya-web-w-11111111)\n") || !strings.Contains(h.stderr.String(), "停止しました: web (koya-web-w-11111111-tmp4242)\n") {
		t.Fatal(h.stderr.String())
	}
}

func TestAC_0007_15_RmTwice(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-web-w-11111111", "web", h.wd, "exited"))
	n := 0
	h.on(func(args []string) (reply, bool) {
		if args[0] == "rm" {
			n++
			if n == 2 {
				return reply{stderr: "no such container", code: 1}, true
			}
		}
		return reply{}, false
	})
	expectErr(t, h.svc.Remove(TargetOptions{Profiles: []string{"web", "web"}}), "podman rm: no such container")
	eqv(t, h.stderr.String(), "削除しました: web (koya-web-w-11111111)\n")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if len(h.fe.find("rm", "-f", "koya-web-w-11111111")) != 2 {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0007_16_StopStopsAtFailure(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-a-w-1", "a", h.wd, "exited"), row("koya-b-w-1", "b", h.wd, "running"), row("koya-c-w-1", "c", h.wd, "running"))
	h.onPrefix("stop -t 2 koya-b-w-1", reply{stderr: "timeout", code: 1})
	expectErr(t, h.svc.Stop(TargetOptions{}), "podman stop: timeout")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "標準エラー", h.stderr.String())
	if h.fe.has("stop -t 2 koya-a-w-1") || h.fe.has("stop -t 2 koya-c-w-1") || h.stderr.String() != "" {
		t.Fatal(h.fe.joined(), h.stderr.String())
	}
}

func TestAC_0007_17_StopNothingRunning(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-web-w-11111111", "web", h.wd, "exited"))
	if err := h.svc.Stop(TargetOptions{}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "標準出力", h.stdout.String())
	logActual(t, "標準エラー", h.stderr.String())
	if h.fe.has("stop") || h.stdout.String() != "" || h.stderr.String() != "" {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0007_20_RmRefusesRunning(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-a-w-1", "a", h.wd, "running"), row("koya-b-w-1", "b", h.wd, "exited"), row("koya-c-w-1", "c", h.wd, "running"))
	expectErr(t, h.svc.Remove(TargetOptions{}), "起動中のコンテナがあります: a, c（koya stop で止めるか、-f を付けてください）")
	expectErr(t, h.svc.Remove(TargetOptions{Profiles: []string{"a", "a"}}), "起動中のコンテナがあります: a, a（koya stop で止めるか、-f を付けてください）")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("rm") {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0007_21_RmForceRemovesVolumes(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-a-w-1", "a", h.wd, "running"), row("koya-b-w-1", "b", h.wd, "exited"))
	h.onPrefix("volume ls -q --filter name=koya-a-w-1-unc", reply{out: "koya-a-w-1-unc\nkoya-a-w-1-unc-0\nkoya-a-w-1-uncx\nkoya-a-w-1-unc-1\n"})
	h.onPrefix("volume ls -q --filter name=koya-b-w-1-unc", reply{code: 1})
	home := filepath.Join(h.home, ".local", "share", "koya", "home", "a")
	cache := filepath.Join(h.home, ".cache", "koya", "pkg-cache", "a")
	os.MkdirAll(home, 0o700)
	os.MkdirAll(cache, 0o700)
	if err := h.svc.Remove(TargetOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	j := h.fe.joined()
	eqs(t, j[3:], []string{"rm -f koya-a-w-1", "volume ls -q --filter name=koya-a-w-1-unc", "volume rm -f koya-a-w-1-unc", "volume rm -f koya-a-w-1-unc-0",
		"volume rm -f koya-a-w-1-unc-1", "rm -f koya-b-w-1", "volume ls -q --filter name=koya-b-w-1-unc"})
	eqv(t, h.stderr.String(), "削除しました: a (koya-a-w-1)\n削除しました: b (koya-b-w-1)\n")
	for _, p := range []string{home, cache} {
		_, statErr := os.Stat(p)
		logActual(t, "ディレクトリの stat のエラー（"+p+"）", statErr)
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAC_0007_22_VolumeRmFailureStops(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-a-w-1", "a", h.wd, "exited"), row("koya-b-w-1", "b", h.wd, "exited"))
	h.onPrefix("volume ls -q --filter name=koya-a-w-1-unc", reply{out: "koya-a-w-1-unc\n"})
	h.onPrefix("volume rm -f koya-a-w-1-unc", reply{stderr: "volume in use", code: 1})
	expectErr(t, h.svc.Remove(TargetOptions{}), "ボリューム koya-a-w-1-unc を消せません: podman volume: volume in use")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "標準エラー", h.stderr.String())
	if h.fe.has("rm -f koya-b-w-1") || h.stderr.String() != "" {
		t.Fatal(h.fe.joined())
	}
}

func winEngine() (*engapp.Engine, *fakeEngine) {
	fe := &fakeEngine{bin: "docker.exe", prefix: engdomain.WindowsEnginePrefix()}
	return engapp.NewEngine(fe, engdomain.Docker, false, true), fe
}

func TestAC_0007_23_WindowsRemoveNoVolumes(t *testing.T) {
	h := newHarness(t)
	e, fe := winEngine()
	fe.handle = func(args []string) (reply, bool) {
		if args[0] == "ps" {
			return reply{out: "c1\n"}, true
		}
		if args[0] == "container" {
			return reply{out: row("koya-base-myapp-0123abcd", "base", h.wd, "exited") + "\n"}, true
		}
		return reply{}, true
	}
	h.svc.AttachWindowsEngine = func() (*engapp.Engine, error) { return e, nil }
	if err := h.svc.Remove(TargetOptions{Win: true}); err != nil {
		t.Fatal(err)
	}
	j := fe.joined()
	eqs(t, j[2:], []string{"-H npipe:////./pipe/koya_docker rm -f koya-base-myapp-0123abcd"})
}

func TestAC_0007_24_StopTwiceWithoutReinspect(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-web-w-11111111", "web", h.wd, "running"))
	if err := h.svc.Stop(TargetOptions{Profiles: []string{"web", "web"}}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if len(h.fe.find("container", "inspect")) != 1 || len(h.fe.find("stop", "-t", "2", "koya-web-w-11111111")) != 2 {
		t.Fatal(h.fe.joined())
	}
	eqv(t, h.stderr.String(), "停止しました: web (koya-web-w-11111111)\n停止しました: web (koya-web-w-11111111)\n")
}

func TestAC_0007_25_LsGetwdFailure(t *testing.T) {
	h := newHarness(t)
	h.svc.Getwd = func() (string, error) { return "", errors.New("getwd: no such file or directory") }
	expectErr(t, h.svc.List(ListOptions{}), "getwd: no such file or directory")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("ps") {
		t.Fatal(h.fe.joined())
	}
	if err := h.svc.List(ListOptions{All: true}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has("ps -a -q --filter label=koya.managed=true") {
		t.Fatal(h.fe.joined())
	}
	eqv(t, h.stderr.String(), "koya のコンテナはありません\n")
}

func TestAC_0007_26_StopRmGetwdFailure(t *testing.T) {
	h := newHarness(t)
	h.svc.Getwd = func() (string, error) { return "", errors.New("getwd: no such file or directory") }
	expectErr(t, h.svc.Stop(TargetOptions{}), "getwd: no such file or directory")
	expectErr(t, h.svc.Remove(TargetOptions{Force: true, Profiles: []string{"web"}}), "getwd: no such file or directory")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("ps") || h.fe.has("stop") || h.fe.has("rm") {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0007_27_TargetConflictFirst(t *testing.T) {
	h := newHarness(t)
	h.svc.LinuxEngine = func() (*engapp.Engine, error) { return nil, errors.New("見つかりません") }
	want := "--win と --linux は同時に指定できません"
	expectErr(t, h.svc.List(ListOptions{Win: true, Linux: true}), want)
	expectErr(t, h.svc.Stop(TargetOptions{Win: true, Linux: true, Profiles: []string{"web"}}), want)
	expectErr(t, h.svc.Remove(TargetOptions{Win: true, Linux: true, Force: true, Profiles: []string{"web"}}), want)
}

func TestAC_0007_29_StopAtHome(t *testing.T) {
	h := newHarness(t)
	h.wd = h.home
	h.containers(row("koya-web-h-aaaaaaaa", "web", h.home, "running"))
	if err := h.svc.Stop(TargetOptions{}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has(h.psHere()) || !h.fe.has("stop -t 2 koya-web-h-aaaaaaaa") {
		t.Fatal(h.fe.joined())
	}
	eqv(t, h.stderr.String(), "停止しました: web (koya-web-h-aaaaaaaa)\n")
}

func TestAC_0007_30_FirstMissingProfile(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-web-w-11111111", "web", h.wd, "exited"))
	expectErr(t, h.svc.Remove(TargetOptions{Profiles: []string{"db1", "web", "db2"}}), "このディレクトリに db1 のコンテナはありません")
	expectErr(t, h.svc.Stop(TargetOptions{Profiles: []string{"db2", "db1"}}), "このディレクトリに db2 のコンテナはありません")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("rm") || h.fe.has("stop") {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0007_32_RmForceStopsAtRmFailure(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-a-w-1", "a", h.wd, "running"), row("koya-b-w-1", "b", h.wd, "exited"))
	h.onPrefix("rm -f koya-a-w-1", reply{stderr: "device busy", code: 1})
	expectErr(t, h.svc.Remove(TargetOptions{Force: true}), "podman rm: device busy")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "標準エラー", h.stderr.String())
	if h.fe.has("volume") || h.fe.has("rm -f koya-b-w-1") || h.stderr.String() != "" {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0007_33_AttachedMark(t *testing.T) {
	h := newHarness(t)
	h.containers("koya-claude-w-12345678\tclaude\t" + h.wd + "\trunning\th\t")
	h.onPrefix("exec koya-claude-w-12345678", reply{out: "a\t0\nb\t00\nc\t 0\nd\t1\n"})
	if err := h.svc.List(ListOptions{}); err != nil {
		t.Fatal(err)
	}
	eqv(t, h.stdout.String(), "PROFILE  STATUS   SESSIONS    NAME\nclaude   running  a,b*,c*,d*  koya-claude-w-12345678\n")
}

// AC-0007-34-ONLY-NAMED: koya rm <プロファイル> は、書かなかったプロファイルのコンテナに触れない。
func TestAC_0007_34_RmOnlyNamed(t *testing.T) {
	h := newHarness(t)
	h.containers(row("koya-a-w-1", "a", h.wd, "exited"), row("koya-b-w-1", "b", h.wd, "exited"))
	if err := h.svc.Remove(TargetOptions{Profiles: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !h.fe.has("rm -f koya-a-w-1") {
		t.Errorf("a が消されていない: %q", h.fe.joined())
	}
	for _, l := range h.fe.joined() {
		if strings.Contains(l, "koya-b-w-1") {
			t.Errorf("書いていない b に触れている: %q", l)
		}
	}
}
