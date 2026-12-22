//go:build !windows

package main

// FEAT-0004〜0010（隔離環境）の、ビルドした koya を動かして確かめる受入基準。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runCalls は、偽のエンジンの呼び出しのうち、最初の引数が run・rm・exec のもの。
func runCalls(calls [][]string) []string {
	var out []string
	for _, c := range calls {
		if len(c) > 0 && (c[0] == "run" || c[0] == "rm" || c[0] == "exec") {
			out = append(out, strings.Join(c, " "))
		}
	}
	return out
}

// createRun は作成の run（run --init -d か run -d）の引数。
func createRun(calls [][]string) []string {
	for _, c := range calls {
		if len(c) > 1 && c[0] == "run" && (c[1] == "-d" || (c[1] == "--init" && len(c) > 2 && c[2] == "-d")) {
			return c
		}
	}
	return nil
}

// leftOfImage は作成の run の引数のうち、イメージの名前のすぐ左の n 個。
func leftOfImage(run []string, image string, n int) string {
	for i, a := range run {
		if a == image && i >= n {
			return strings.Join(run[i-n:i], " ")
		}
	}
	return ""
}

// running は偽のエンジンに、作業ディレクトリのプロファイル profile のコンテナを状態 status で返させる決まり。
func (c *cli) running(profile, status string) rule {
	name := containerName(profile, c.wd)
	return rule{`"container inspect"*` + name, "printf '/" + name + "\\t" + profile + "\\t" + c.wd + "\\t" + status + "\\t" + c.hash(profile) + "\\t\\n'; exit 0"}
}

// AC-0004-03: koya run の読めないオプションとヘルプ。
func TestAC_0004_03_RunFlags(t *testing.T) {
	c := newCLI(t)
	usage := specBlock(t, "AC-0001-06")
	c.run("run", "-x").expectErr(t, "koya: flag provided but not defined: -x\n\n"+usage+"\n")
	c.run("run", "-h").expect(t, 0, usage, "")
}

// AC-0004-04: オプションと位置引数を混ぜて読む（--session は値を取らない）。-ro=false は偽。
func TestAC_0004_04_InterspersedRun(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.built("podman", "base")
	c.run("run", "base", "--no-gpu", "--no-pkg-cache", "-e", "A=1", "-e", "B=2", "--session", "web", "--", "true").
		expectErr(t, "koya: プロファイルは1つだけ指定できます（コマンドは -- の後ろに書きます）: base web\n")
	c.clearCalls("podman")
	r := c.run("run", "--no-gpu", "--no-pkg-cache", "-ro=false", "base", "--", "true")
	r.log(t)
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	t.Logf("実際: 作成の run に渡した引数=%s", actualQ(strings.Join(createRun(c.calls("podman")), " ")))
	if run := createRun(c.calls("podman")); !strings.Contains(strings.Join(run, " "), " -v "+c.wd+":"+c.wd+":z ") {
		t.Errorf("作成の run %q", run)
	}
}

// AC-0004-43: nerdctl で tini が無ければ、警告を出して --init なしで作り直し、ユーザーを登録して入る。
func TestAC_0004_43_NerdctlWithoutTini(t *testing.T) {
	c := newCLI(t)
	bin := c.fake("nerdctl",
		rule{`"info --format {{json .SecurityOptions}}"`, "echo '[]'; exit 0"},
		rule{"run*--init*", `echo 'exec: "tini": executable file not found' >&2; exit 1`})
	c.built("nerdctl", "base")
	c.env["KOYA_RUNTIME"] = bin
	r := c.run("run", "--no-gpu", "--no-pkg-cache", "base", "--", "true")
	r.log(t)
	if r.code != 0 || !strings.Contains(r.stderr, "koya: 警告: nerdctl の --init に使う tini が見つからないため、--init なしでコンテナを作ります（tini をランタイムが動くマシンの PATH に入れると、コンテナを止めるのが速くなります）: nerdctl run: exec: \"tini\": executable file not found\n") {
		t.Errorf("%+v", r)
	}
	name := containerName("base", c.wd)
	got := runCalls(c.calls("nerdctl"))
	t.Logf("実際: エンジン nerdctl に渡した引数（run・rm・exec）=%s", actualQ(got))
	if len(got) != 5 || !strings.HasPrefix(got[0], "run --init -d --name "+name+" ") || got[1] != "rm -f "+name ||
		got[2] != strings.Replace(got[0], "run --init -d", "run -d", 1) || !strings.HasPrefix(got[3], "exec -u 0 "+name+" ") || got[4] != "exec -i -w "+c.wd+" "+name+" true" {
		t.Errorf("%q", got)
	}
}

// AC-0004-53: 常駐のコンテナに入ると、koya のプロセスが偽の podman に置き換わり、その終了コードで終わる。
func TestAC_0004_53_ExecReplacesKoya(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", c.running("base", "running"), rule{`"exec -i"*`, `echo $$ > "$ST/pid"; exit 7`})
	c.built("podman", "base")
	cmd := c.command("run", "base", "--", "true")
	r := runCmd(t, cmd)
	pid, _ := os.ReadFile(filepath.Join(c.path, "podman.state", "pid"))
	r.log(t)
	t.Logf("実際: 偽の podman の PID=%s（koya の PID=%d）", actualQ(strings.TrimSpace(string(pid))), cmd.Process.Pid)
	if r.code != 7 || matchLine(r.stderr, "^koya: ") || strings.TrimSpace(string(pid)) != strconv.Itoa(cmd.Process.Pid) {
		t.Errorf("%+v pid %q（koya %d）", r, pid, cmd.Process.Pid)
	}
}

// oneshot は使い捨ての隔離環境の検査の偽の podman を置く（AC-0005-01 と同じ）。
func oneshot(t *testing.T, rules ...rule) *cli {
	c := newCLI(t)
	c.fake("podman", rules...)
	c.built("podman", "base")
	return c
}

// AC-0005-11: シグナルで終わった exec の終了コードは 255。使い捨ては消す。
func TestAC_0005_11_Exit255(t *testing.T) {
	c := oneshot(t, rule{`"exec -i"*`, "kill -9 $$"})
	r := c.run("run", "--rm", "--no-gpu", "--no-pkg-cache", "base", "--", "true")
	r.log(t)
	if r.code != 255 || matchLine(r.stderr, "^koya: ") {
		t.Errorf("%+v %q", r, lines(c.calls("podman")))
	}
	removedAfterExec(t, c)
}

// removedAfterExec は、コンテナに入る exec（koya run --rm … base -- true）の名前が使い捨ての名前
// （containerName("base", wd)+"-tmp" で始まる）で、その名前の rm -f が exec より後に出たことを確かめる。
func removedAfterExec(t *testing.T, c *cli) {
	t.Helper()
	calls := c.calls("podman")
	logCalls(t, "podman", calls)
	i := hasCall(calls, "exec", "-i")
	if i < 0 {
		t.Fatalf("コンテナに入る exec がありません: %q", lines(calls))
	}
	ex := calls[i]
	name := ex[len(ex)-2]
	// -t（と -e TERM=…）は、検査を動かす端末の有無で付くことがあるので、-w から後ろを比べる
	if len(ex) < 5 || strings.Join(ex[len(ex)-4:], " ") != "-w "+c.wd+" "+name+" true" || !strings.HasPrefix(name, containerName("base", c.wd)+"-tmp") {
		t.Errorf("exec %q", ex)
	}
	if hasCall(calls[i:], "rm", "-f", name) < 0 {
		t.Errorf("rm -f %s が exec より後にありません: %q", name, lines(calls))
	}
}

// AC-0005-13: コンテナに入る exec を起動できなければ「koya: 」と Go の文で終了コード 1。
func TestAC_0005_13_ExecNotStartable(t *testing.T) {
	c := oneshot(t, rule{`"exec -u 0"*`, `/bin/chmod -x "$0"`})
	r := c.run("run", "--rm", "--no-gpu", "--no-pkg-cache", "base", "--", "true")
	r.log(t)
	if r.code != 1 || !matchLine(r.stderr, `^koya: .*permission denied`) {
		t.Errorf("%+v", r)
	}
}

// startOneshot は koya run --rm を始め、偽の podman が印のファイルを作るのを待つ。
func startOneshot(t *testing.T, c *cli) *exec.Cmd {
	t.Helper()
	cmd := c.command("run", "--rm", "--no-gpu", "--no-pkg-cache", "base", "--", "true")
	// 標準エラーはパイプにしない（孫の偽の podman がパイプを持ったままだと、Wait が koya の終わりを待てない）
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFile(t, filepath.Join(c.path, "podman.state", "mark"), 10*time.Second)
	return cmd
}

const markThenSleep = `: > "$ST/mark"; /bin/sleep 2; exit 0`

// AC-0005-18: 使い捨てのコンテナの中にいるあいだ、koya は SIGINT で終わらず、終わったら消す。
func TestAC_0005_18_IgnoreSigint(t *testing.T) {
	c := oneshot(t, rule{`"exec -i"*`, markThenSleep})
	cmd := startOneshot(t, c)
	cmd.Process.Signal(syscall.SIGINT)
	err := cmd.Wait()
	t.Logf("実際: koya の終わり方=%s", actualQ(fmt.Sprint(err)))
	if err != nil {
		t.Errorf("%v %q", err, lines(c.calls("podman")))
	}
	removedAfterExec(t, c)
}

// signalKills は、印のあとに sig を送ると koya がすぐ sig で終わり、rm -f を出さないことを確かめる。
func signalKills(t *testing.T, sig syscall.Signal, onRun bool) {
	t.Helper()
	r := rule{`"exec -i"*`, markThenSleep}
	if onRun {
		r = rule{`"run --init -d"*`, markThenSleep}
	}
	c := oneshot(t, r)
	cmd := startOneshot(t, c)
	start := time.Now()
	cmd.Process.Signal(sig)
	err := cmd.Wait()
	elapsed := time.Since(start)
	t.Logf("実際: koya を終わらせたシグナル=%s", actualQ(signalOf(err).String()))
	t.Logf("実際: シグナルから終わるまで=%s", actualQ(elapsed.String()))
	if signalOf(err) != sig || time.Since(start) > 1500*time.Millisecond {
		t.Errorf("%v（%v）", err, time.Since(start))
	}
	time.Sleep(2500 * time.Millisecond) // 偽の podman が終わるのを待つ
	calls := c.calls("podman")
	logCalls(t, "podman", calls)
	if hasCall(calls, "rm", "-f") >= 0 || (onRun && hasCall(calls, "exec") >= 0) {
		t.Errorf("%q", lines(calls))
	}
}

// AC-0005-19: SIGTERM ではすぐ終わり、使い捨ては消さない。
func TestAC_0005_19_Sigterm(t *testing.T) { signalKills(t, syscall.SIGTERM, false) }

// AC-0005-24: 作成の run のあいだの SIGINT では、すぐ終わる。
func TestAC_0005_24_SigintDuringRun(t *testing.T) { signalKills(t, syscall.SIGINT, true) }

// AC-0005-25: SIGHUP ではすぐ終わり、使い捨ては消さない。
func TestAC_0005_25_Sighup(t *testing.T) { signalKills(t, syscall.SIGHUP, false) }

// AC-0006-17: koya attach のヘルプ。
func TestAC_0006_17_AttachHelp(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	want := specBlock(t, "AC-0006-17")
	c.run("attach", "-h").expect(t, 0, want, "")
	c.run("attach", "--help").expect(t, 0, want, "")
	c.noCalls("podman")
}

// AC-0006-18: koya attach の読めないオプションと、3 個以上の位置引数。
func TestAC_0006_18_AttachArgs(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("attach", "-x").expectErr(t, specBlock(t, "AC-0006-18")+"\n")
	c.run("attach", "a", "b", "c").expectErr(t, "koya: "+specBlock(t, "AC-0006-17")+"\n")
	c.noCalls("podman")
}

// AC-0007-01: koya ls の位置引数は読み捨てる。list は ls。
func TestAC_0007_01_LsArgsCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("ls", "web").expect(t, 0, "", "このディレクトリのコンテナはありません（koya ls -a で全ディレクトリ）\n")
	c.run("list").expect(t, 0, "", "このディレクトリのコンテナはありません（koya ls -a で全ディレクトリ）\n")
}

// AC-0007-04: koya ls の一覧の取り方と表。
func TestAC_0007_04_LsTable(t *testing.T) {
	c := newCLI(t)
	w := c.wd
	c.fake("podman",
		rule{`"ps -a -q"*`, "echo aaa; echo bbb; exit 0"},
		rule{`"container inspect"*`, `printf '/koya-web-x-11111111\tweb\t` + w + `\texited\t<no value>\t\nkoya-broken\tx\n/koya-base-x-11111111\tbase\t` + w + `\tcreated\n'; exit 0`})
	c.run("ls").expect(t, 0, "PROFILE  STATUS   SESSIONS  NAME\nbase     created  -         koya-base-x-11111111\nweb      exited   -         koya-web-x-11111111\n", "")
	calls := c.calls("podman")
	logCalls(t, "podman", calls)
	got := lines(calls[1:])
	want := []string{"ps -a -q --filter label=koya.managed=true --filter label=koya.workdir=" + w,
		"container inspect --format {{.Name}}\t{{index .Config.Labels \"koya.profile\"}}\t{{index .Config.Labels \"koya.workdir\"}}\t{{.State.Status}}\t{{index .Config.Labels \"koya.hash\"}}\t{{index .Config.Labels \"koya.opts\"}} aaa bbb"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%q", got)
	}
}

// AC-0007-11: koya ls・stop・rm のヘルプと読めないオプション。
func TestAC_0007_11_ContainerCommandFlags(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	for _, x := range []struct{ cmd, usage string }{{"ls", lsUsage}, {"stop", stopUsage}, {"rm", rmUsage}} {
		c.run(x.cmd, "-h").expect(t, 0, x.usage, "")
		c.run(x.cmd, "-x").expectErr(t, "koya: flag provided but not defined: -x\n\n"+x.usage+"\n")
	}
	t.Logf("実際: 使い方の文=%s", actualQ(lsUsage+"\x00"+stopUsage+"\x00"+rmUsage))
	if specBlockN(t, "AC-0007-11", 0) != lsUsage || specBlockN(t, "AC-0007-11", 1) != stopUsage || specBlockN(t, "AC-0007-11", 2) != rmUsage {
		t.Error("使い方の文が仕様と違います")
	}
	c.noCalls("podman")
}

// AC-0007-18: Linux の koya の --win は、偽の podman に何も出さずにエラー。
func TestAC_0007_18_WinOnLinux(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	for _, args := range [][]string{{"ls", "--win"}, {"stop", "--win"}, {"rm", "-f", "--win", "base"}} {
		c.run(args...).expectErr(t, notWindows)
	}
	c.noCalls("podman")
}

// AC-0008-02: --gpu=false は付けないのと同じ。
func TestAC_0008_02_GpuFalseCLI(t *testing.T) {
	c := oneshot(t)
	r := c.run("run", "--gpu=false", "--no-gpu", "base", "--", "true")
	r.log(t)
	t.Logf("実際: 作成の run に渡した引数=%s", actualQ(strings.Join(createRun(c.calls("podman")), " ")))
	if r.code != 0 || matchLine(r.stderr, "^koya: GPU") || strings.Contains(strings.Join(createRun(c.calls("podman")), " "), "--device") {
		t.Errorf("%+v", r)
	}
}

func dockerCLI(t *testing.T, rules ...rule) *cli {
	c := newCLI(t)
	rules = append(rules, rule{`"info --format {{json .SecurityOptions}}"`, `echo '["name=seccomp,profile=builtin"]'; exit 0`})
	bin := c.fake("docker", rules...)
	c.built("docker", "base")
	c.env["KOYA_RUNTIME"] = "docker"
	_ = bin
	return c
}

const ctxSock = "unix:///run/user/1000/docker.sock"

// AC-0009-07: docker のソケットは DOCKER_HOST、context inspect、/var/run/docker.sock の順。
func TestAC_0009_07_DockerSocketCLI(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("UID 0 でない利用者で動かす")
	}
	for _, x := range []struct {
		host, ctx, sock string
	}{
		{"  unix:///srv/docker.sock  ", "", "/srv/docker.sock"},
		{"", "echo " + ctxSock + "; exit 0", "/run/user/1000/docker.sock"},
		{"", "exit 1", "/var/run/docker.sock"},
	} {
		var rules []rule
		if x.ctx != "" {
			rules = append(rules, rule{`"context inspect"*`, x.ctx})
		}
		c := dockerCLI(t, rules...)
		c.env["DOCKER_HOST"] = x.host
		r := c.run("run", "--dood", "--no-gpu", "base", "--", "true")
		t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
		logCalls(t, "docker", c.calls("docker"))
		if !strings.Contains(r.stderr, "koya: ホストの docker（"+x.sock+"）をコンテナ内から使えるようにします（/var/run/docker.sock）\n") {
			t.Errorf("%q: %+v", x.host, r)
		}
		if x.host != "" && hasCall(c.calls("docker"), "context", "inspect") >= 0 {
			t.Error("context inspect を出しました")
		}
	}
}

const probe = "run --rm --security-opt label=disable -v /run/user/1000/docker.sock:/koya-probe.sock --entrypoint stat localhost/koya/base:latest -c %g /koya-probe.sock"

// AC-0009-08: 所有グループを調べて --group-add を付ける。
func TestAC_0009_08_GroupAddCLI(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("UID 0 でない利用者で動かす")
	}
	c := dockerCLI(t, rule{`"context inspect"*`, "echo " + ctxSock + "; exit 0"}, rule{`"` + probe + `"`, "echo 988; exit 0"})
	r := c.run("run", "--dood", "--no-gpu", "base", "--", "true")
	calls := c.calls("docker")
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
	logCalls(t, "docker", calls)
	if hasCall(calls, strings.Fields(probe)...) < 0 || matchLine(r.stderr, "^koya: 警告:") {
		t.Errorf("%+v %q", r, lines(calls))
	}
	if got := leftOfImage(createRun(calls), "localhost/koya/base:latest", 8); got != "-v /run/user/1000/docker.sock:/var/run/docker.sock -e DOCKER_HOST=unix:///var/run/docker.sock --group-add 988 --security-opt label=disable" {
		t.Errorf("作成の run %q", got)
	}
}

// AC-0009-09: 所有グループを調べられないときの警告。
func TestAC_0009_09_GroupWarningCLI(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("UID 0 でない利用者で動かす")
	}
	for _, x := range []struct{ body, warn string }{
		{`echo "no such image" >&2; exit 125`, "koya: 警告: ソケット /run/user/1000/docker.sock の所有グループを調べられませんでした（docker run: no such image）。コンテナ内では sudo が必要になるかもしれません\n"},
		{"echo abc; exit 0", "koya: 警告: ソケット /run/user/1000/docker.sock の所有グループを調べられませんでした（strconv.Atoi: parsing \"abc\": invalid syntax）。コンテナ内では sudo が必要になるかもしれません\n"},
		{"echo -5; exit 0", ""},
	} {
		c := dockerCLI(t, rule{`"context inspect"*`, "echo " + ctxSock + "; exit 0"}, rule{`"` + probe + `"`, x.body})
		r := c.run("run", "--dood", "--no-gpu", "base", "--", "true")
		t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
		t.Logf("実際: 作成の run に渡した引数=%s", actualQ(strings.Join(createRun(c.calls("docker")), " ")))
		hint := "koya: ホストの docker（/run/user/1000/docker.sock）をコンテナ内から使えるようにします（/var/run/docker.sock）\n"
		if x.warn != "" && !strings.Contains(r.stderr, hint+x.warn) || x.warn == "" && matchLine(r.stderr, "^koya: 警告:") {
			t.Errorf("%q", r.stderr)
		}
		run := createRun(c.calls("docker"))
		if run == nil || strings.Contains(strings.Join(run, " "), "--group-add") {
			t.Errorf("作成の run %q", run)
		}
	}
}

const sixDefaults = `      --address string   containerd address (default "/run/containerd/containerd.sock")
  -n, --namespace string   ns (default "default")
      --snapshotter string   s (default "overlayfs")
      --data-root string   d (default "/var/lib/nerdctl")
      --cni-path string   c (default "CNIPATH")
      --cni-netconfpath string   n (default "/etc/cni/net.d")`

const pluginsA = `{"plugins":[{"type":"io.containerd.snapshotter.v1","id":"overlayfs","exports":{"root":"/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs"}}]}`

// nerdctlCLI は AC-0009-16 の偽の nerdctl（rootful。6 つの既定値・overlayfs・フックの nerdctl）を置く。
func nerdctlCLI(t *testing.T, cniPath, hook string, rules ...rule) *cli {
	c := newCLI(t)
	rules = append(rules,
		rule{`"info --format {{json .SecurityOptions}}"`, "echo '[]'; exit 0"},
		rule{`"--help"`, "/bin/cat <<'EOF'\n" + strings.Replace(sixDefaults, "CNIPATH", cniPath, 1) + "\nEOF\nexit 0"},
		rule{`"info --mode"*`, "echo '" + pluginsA + "'; exit 0"},
		rule{`"create --net"*`, "echo abc123; exit 0"},
		rule{`"inspect --mode"*`, `echo '{"createRuntime":[{"path":"` + hook + `"}]}'; exit 0`})
	bin := c.fake("nerdctl", rules...)
	c.built("nerdctl", "base")
	c.env["KOYA_RUNTIME"] = bin
	return c
}

// AC-0009-16: nerdctl の DooD の案内と作成の引数。調べるコンテナは消す。
func TestAC_0009_16_NerdctlDoodCLI(t *testing.T) {
	c := nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl")
	r := c.run("run", "--dood", "--no-gpu", "base", "--", "true")
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
	if !strings.Contains(r.stderr, "koya: ホストの nerdctl（/run/containerd/containerd.sock）をコンテナ内から使えるようにします（/run/containerd/containerd.sock）\n") || matchLine(r.stderr, "^koya: 警告:") {
		t.Errorf("%q", r.stderr)
	}
	calls := c.calls("nerdctl")
	logCalls(t, "nerdctl", calls)
	want := "-v /run/containerd:/run/containerd -v /var/lib/containerd/io.containerd.snapshotter.v1.overlayfs:/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs -v /var/lib/nerdctl:/var/lib/nerdctl -v /etc/cni/net.d:/etc/cni/net.d -v /opt/cni/bin:/opt/cni/bin:ro -v /usr/bin/nerdctl:/usr/bin/nerdctl:ro --privileged -e CONTAINERD_ADDRESS=/run/containerd/containerd.sock -e CONTAINERD_NAMESPACE=default -e CONTAINERD_SNAPSHOTTER=overlayfs -e CNI_PATH=/opt/cni/bin -e NETCONFPATH=/etc/cni/net.d"
	if hasCall(calls, "rm", "-f", "abc123") < 0 || leftOfImage(createRun(calls), "localhost/koya/base:latest", len(strings.Fields(want))) != want {
		t.Errorf("%q", lines(calls))
	}
}

// AC-0009-17: nerdctl のスクリプトを置く exec。失敗は警告だけ。フックが /usr/local/bin/nerdctl なら置かない。
func TestAC_0009_17_NerdctlWrapperCLI(t *testing.T) {
	script := `#!/bin/sh
# koya --dood: ホストの containerd を、ランタイムが動くマシンの nerdctl で使う
[ "$(id -u)" = 0 ] || exec sudo "$0" "$@"
export CONTAINERD_ADDRESS='/run/containerd/containerd.sock'
export CONTAINERD_NAMESPACE='default'
export CONTAINERD_SNAPSHOTTER='overlayfs'
export CNI_PATH='/opt/it'\''s/bin'
export NETCONFPATH='/etc/cni/net.d'
exec '/usr/bin/nerdctl' --data-root='/var/lib/nerdctl' "$@"
`
	c := nerdctlCLI(t, "/opt/it's/bin", "/usr/bin/nerdctl")
	c.run("run", "--dood", "--no-gpu", "base", "--", "true")
	name := containerName("base", c.wd)
	calls := c.calls("nerdctl")
	logCalls(t, "nerdctl", calls)
	setup := -1
	for i, cl := range calls {
		if len(cl) == 10 && strings.Join(cl[:5], " ") == "exec -u 0 "+name+" sh" && cl[7] == "koya-nerdctl" {
			setup = i
			if cl[5] != "-c" || cl[6] != `mkdir -p "$(dirname "$2")" && printf '%s' "$1" > "$2" && chmod 0755 "$2"` || cl[8] != script || cl[9] != "/usr/local/bin/nerdctl" {
				t.Errorf("%q", cl)
			}
		}
	}
	reg := hasCall(calls, "exec", "-u", "0", name, "sh", "-c")
	if setup < 0 || reg < 0 || reg > setup {
		t.Errorf("スクリプトを置く exec %d・ユーザーの登録 %d: %q", setup, reg, lines(calls))
	}

	c2 := nerdctlCLI(t, "/opt/it's/bin", "/usr/bin/nerdctl", rule{"exec*koya-nerdctl*", "echo denied >&2; exit 1"})
	r := c2.run("run", "--dood", "--no-gpu", "base", "--", "true")
	r.log(t)
	logCalls(t, "nerdctl", c2.calls("nerdctl"))
	if r.code != 0 || !strings.Contains(r.stderr, "koya: 警告: コンテナに nerdctl のスクリプトを置けませんでした: nerdctl exec: denied\n") || hasCall(c2.calls("nerdctl"), "exec", "-i") < 0 {
		t.Errorf("%+v", r)
	}

	c3 := nerdctlCLI(t, "/opt/it's/bin", "/usr/local/bin/nerdctl")
	c3.run("run", "--dood", "--no-gpu", "base", "--", "true")
	logCalls(t, "nerdctl", c3.calls("nerdctl"))
	for _, l := range lines(c3.calls("nerdctl")) {
		if strings.Contains(l, "koya-nerdctl") {
			t.Errorf("スクリプトを置きました: %q", l)
		}
	}
}

// AC-0009-18: nerdctl では iptables を確かめ、無ければ案内する（クライアントは確かめない）。
func TestAC_0009_18_IptablesHintCLI(t *testing.T) {
	c := nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl", rule{`"exec "*" sh -c command -v iptables"`, "exit 1"})
	r := c.run("run", "--dood", "--no-gpu", "base", "--", "true")
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
	hint := "koya: コンテナ内の nerdctl で -p（ポートの公開）を使うには iptables が要ります。sudo dnf install -y iptables-nft などで入れてください（プロファイルの Dockerfile に書いておくと、作り直しても残ります）\n"
	if !strings.Contains(r.stderr, hint) {
		t.Errorf("%q", r.stderr)
	}
	calls := lines(c.calls("nerdctl"))
	t.Logf("実際: エンジン nerdctl に渡した引数=%s", actualQ(calls))
	ipt, enter := -1, -1
	for i, l := range calls {
		if strings.HasSuffix(l, "sh -c command -v iptables") {
			ipt = i
		}
		if strings.HasPrefix(l, "exec -i ") {
			enter = i
		}
		if strings.Contains(l, "command -v docker || command -v podman") {
			t.Errorf("クライアントを確かめました: %q", l)
		}
	}
	if ipt < 0 || enter < ipt {
		t.Errorf("%q", calls)
	}
}

// AC-0010-14: koya rm はコンテナと共有フォルダーのボリュームを消す。
func TestAC_0010_14_RmVolumesCLI(t *testing.T) {
	setup := func(rules ...rule) (*cli, string) {
		c := newCLI(t)
		name := containerName("base", c.wd)
		rules = append(rules,
			rule{`"ps -a -q"*`, "echo c1; exit 0"},
			rule{`"container inspect"*`, "printf '/" + name + "\\tbase\\t" + c.wd + "\\texited\\t\\t\\n'; exit 0"},
			rule{`"volume ls"*`, "printf '" + name + "-unc-1\\n" + name + "-uncx\\n" + name + "-unc\\n'; exit 0"})
		c.fake("podman", rules...)
		return c, name
	}
	pick := func(c *cli) []string {
		var out []string
		for _, l := range lines(c.calls("podman")) {
			if strings.HasPrefix(l, "rm ") || strings.HasPrefix(l, "volume ") {
				out = append(out, l)
			}
		}
		return out
	}
	c, name := setup()
	c.run("rm", "base").expect(t, 0, "", "削除しました: base ("+name+")\n")
	t.Logf("実際: エンジン podman に渡した引数（rm・volume）=%s", actualQ(pick(c)))
	if got := pick(c); strings.Join(got, "\n") != strings.Join([]string{"rm -f " + name, "volume ls -q --filter name=" + name + "-unc", "volume rm -f " + name + "-unc-1", "volume rm -f " + name + "-unc"}, "\n") {
		t.Errorf("1: %q", got)
	}
	c, name = setup(rule{`"volume rm -f "*"-unc-1"`, "echo 'in use' >&2; exit 1"})
	c.run("rm", "base").expectErr(t, "koya: ボリューム "+name+"-unc-1 を消せません: podman volume: in use\n")
	logCalls(t, "podman", c.calls("podman"))
	if hasCall(c.calls("podman"), "volume", "rm", "-f", name+"-unc") >= 0 {
		t.Error("2: 続きのボリュームを消しました")
	}
	c, _ = setup(rule{`"rm -f "*`, "echo boom >&2; exit 1"})
	r := c.run("rm", "base")
	r.log(t)
	logCalls(t, "podman", c.calls("podman"))
	if r.code != 1 || hasCall(c.calls("podman"), "volume", "ls") >= 0 {
		t.Errorf("3: %+v", r)
	}
	c, name = setup(rule{`"volume ls"*`, "exit 1"})
	c.run("rm", "base").expect(t, 0, "", "削除しました: base ("+name+")\n")
	logCalls(t, "podman", c.calls("podman"))
	if hasCall(c.calls("podman"), "volume", "rm") >= 0 {
		t.Error("4: volume rm を出しました")
	}
}

// 次の 6 つは、DooD のソケットや nerdctl の設定を調べられないとき、koya run --dood がそのエラーで終わり、作成の run を出さないこと。
func expectDoodError(t *testing.T, c *cli, bin, name, want string) [][]string {
	t.Helper()
	r := c.run("run", "--dood", "--no-gpu", "base", "--", "true")
	calls := c.calls(bin)
	t.Logf("実際: %s: 終了コード=%d、標準エラー=%s", name, r.code, actualQ(r.stderr))
	logCalls(t, bin, calls)
	if r.code != 1 || !strings.HasSuffix(r.stderr, "koya: "+want+"\n") || createRun(calls) != nil {
		t.Errorf("%s: %+v %q", name, r, lines(calls))
	}
	return calls
}

func podmanDoodCLI(t *testing.T, rootless bool, socket string) *cli {
	c := newCLI(t)
	c.fake("podman",
		rule{`"info --format {{.Host.RemoteSocket.Path}}	{{.Host.RemoteSocket.Exists}}"`, socket},
		rule{`"info --format {{.Host.Security.Rootless}}"`, "echo " + strconv.FormatBool(rootless) + "; exit 0"})
	c.built("podman", "base")
	c.env["KOYA_RUNTIME"] = "podman"
	return c
}

func TestAC_0009_04_PodmanSocketMissingCLI(t *testing.T) {
	const missing = "printf 'unix:///run/user/1000/podman/podman.sock\\tfalse\\n'; exit 0"
	const head = "podman の API のソケット（/run/user/1000/podman/podman.sock）がありません。"
	expectDoodError(t, podmanDoodCLI(t, true, missing), "podman", "rootless", head+"systemctl --user enable --now podman.socket で有効にしてください")
	expectDoodError(t, podmanDoodCLI(t, false, missing), "podman", "rootful", head+"sudo systemctl enable --now podman.socket で有効にしてください")
}

func TestAC_0009_05_PodmanSocketErrorsCLI(t *testing.T) {
	for _, x := range []struct{ name, body, want string }{
		{"(a)", "echo boom >&2; exit 125", "podman の API のソケットの場所を調べられません: podman info: boom"},
		{"(b)", "printf '\\ttrue\\n'; exit 0", "podman の API のソケット（true）がありません。systemctl --user enable --now podman.socket で有効にしてください"},
		{"(c)", "printf 'unix://\\ttrue'; exit 0", "podman の API のソケットの場所が分かりません"},
	} {
		expectDoodError(t, podmanDoodCLI(t, true, x.body), "podman", x.name, x.want)
	}
}

func TestAC_0009_11_NerdctlErrorsCLI(t *testing.T) {
	help := func(s string) rule { return rule{`"--help"`, "/bin/cat <<'EOF'\n" + s + "\nEOF\nexit 0"} }
	all := strings.Replace(sixDefaults, "CNIPATH", "/opt/cni/bin", 1)
	five := strings.Join(strings.Split(all, "\n")[:5], "\n")
	tcp := strings.Replace(all, "/run/containerd/containerd.sock", "tcp://10.0.0.1:1234", 1)
	c := nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl", rule{`"info --format {{json .SecurityOptions}}"`, `echo '["name=rootless"]'; exit 0`})
	calls := expectDoodError(t, c, "nerdctl", "(a)", "--dood は rootless の nerdctl では使えません")
	if hasCall(calls, "--help") >= 0 {
		t.Errorf("(a) --help が渡された")
	}
	expectDoodError(t, nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl", help(five)), "nerdctl", "(b)", "nerdctl の --cni-netconfpath の値が分かりません（nerdctl --help に既定値がありません）")
	calls = expectDoodError(t, nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl", help(tcp)), "nerdctl", "(c)", "--dood はソケットでつなぐ containerd でだけ使えます（今のつなぎ先: tcp://10.0.0.1:1234）")
	if hasCall(calls, "info", "--mode") >= 0 {
		t.Errorf("(c) info --mode native が渡された")
	}
	expectDoodError(t, nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl", rule{`"--help"`, "echo bad >&2; exit 1"}), "nerdctl", "(d)", "nerdctl の設定を調べられません: nerdctl --help: bad")
}

func TestAC_0009_15_NerdctlInspectFailsCLI(t *testing.T) {
	c := nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl", rule{`"inspect --mode"*`, "echo gone >&2; exit 1"})
	calls := expectDoodError(t, c, "nerdctl", "inspect の失敗", "nerdctl の本体の場所を調べられません: nerdctl inspect: gone")
	if hasCall(calls, "rm", "-f", "abc123") < 0 {
		t.Errorf("調べるコンテナが消されていない: %q", lines(calls))
	}
}

func TestAC_0009_21_NerdctlProbeFailsCLI(t *testing.T) {
	for _, x := range []struct{ name, body, want string }{
		{"(a)", "echo 'no image' >&2; exit 1", "nerdctl の本体の場所を調べるコンテナを作れません: nerdctl create: no image"},
		{"(b)", "exit 0", "nerdctl の本体の場所を調べるコンテナの ID が分かりません"},
	} {
		c := nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl", rule{`"create --net"*`, x.body})
		calls := expectDoodError(t, c, "nerdctl", x.name, x.want)
		if hasCall(calls, "rm") >= 0 || hasCall(calls, "inspect", "--mode") >= 0 {
			t.Errorf("%s: %q", x.name, lines(calls))
		}
	}
}

func TestAC_0009_22_NerdctlPluginsFailCLI(t *testing.T) {
	c := nerdctlCLI(t, "/opt/cni/bin", "/usr/bin/nerdctl", rule{`"info --mode"*`, "echo 'no plugins' >&2; exit 1"})
	calls := expectDoodError(t, c, "nerdctl", "プラグインの情報", "containerd のプラグインの情報を調べられません: nerdctl info: no plugins")
	if hasCall(calls, "create") >= 0 {
		t.Errorf("調べるコンテナを作っている: %q", lines(calls))
	}
}
