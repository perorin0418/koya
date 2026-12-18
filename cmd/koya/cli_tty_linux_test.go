//go:build linux

package main

// 標準入力・標準出力を疑似端末につないで、ビルドした koya を動かす受入基準（FEAT-0005・FEAT-0006）。

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// runInTTY は、標準入力と標準出力を疑似端末につないで koya を動かし、koya の PID を返す。
func (c *cli) runInTTY(args ...string) (result, int) {
	c.t.Helper()
	p := openPTY(c.t)
	cmd := c.command(args...)
	var se bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = p.slave, p.slave, &se
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	p.started()
	err := cmd.Wait()
	r := result{stdout: p.output(), stderr: se.String()}
	if err != nil {
		r.code = cmd.ProcessState.ExitCode()
	}
	return r, cmd.Process.Pid
}

// AC-0005-08: 端末のときは -t と TERM を付け、exec は koya の子として動き（$PPID が koya）、終わったら消す。
func TestAC_0005_08_ChildWithTTYCLI(t *testing.T) {
	c := oneshot(t, rule{`"exec -i -t"*`, `echo "$$ $PPID" > "$ST/pids"; exit 0`})
	c.env["TERM"] = "xterm-kitty"
	r, pid := c.runInTTY("run", "--rm", "--no-gpu", "--no-pkg-cache", "base", "--", "echo", "hi")
	calls := c.calls("podman")
	r.log(t)
	logCalls(t, "podman", calls)
	i := hasCall(calls, "exec", "-i", "-t")
	if r.code != 0 || i < 0 {
		t.Fatalf("%+v %q", r, lines(calls))
	}
	ex := calls[i]
	name := ex[len(ex)-3]
	if strings.Join(ex, " ") != "exec -i -t -e TERM=xterm-kitty -w "+c.wd+" "+name+" echo hi" || !strings.HasPrefix(name, containerName("base", c.wd)+"-tmp") {
		t.Errorf("exec %q", ex)
	}
	if hasCall(calls[i:], "rm", "-f", name) < 0 {
		t.Errorf("rm -f が後にありません: %q", lines(calls))
	}
	b, _ := os.ReadFile(filepath.Join(c.path, "podman.state", "pids"))
	f := strings.Fields(string(b))
	t.Logf("実際: 偽の podman の $$ $PPID=%s（koya の PID=%d）", actualQ(strings.TrimSpace(string(b))), pid)
	if len(f) != 2 || f[1] != strconv.Itoa(pid) || f[0] == strconv.Itoa(pid) {
		t.Errorf("$$ $PPID = %q（koya %d）", b, pid)
	}
}

// AC-0006-19: koya attach は、koya のプロセスを置き換えて、名前を書いたセッションにつなぐ。
func TestAC_0006_19_AttachReplacesKoya(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", c.running("base", "running"), rule{`"exec -i -t"*`, `echo $$ > "$ST/pid"; exit 0`})
	c.env["TERM"] = "xterm"
	r, pid := c.runInTTY("attach", "base", "work")
	calls := c.calls("podman")
	r.log(t)
	logCalls(t, "podman", calls)
	name := containerName("base", c.wd)
	last := calls[len(calls)-1]
	if r.code != 0 || len(last) != 13 || strings.Join(last[:10], " ") != "exec -i -t -e TERM=xterm -w "+c.wd+" "+name+" sh -c" ||
		last[11] != "koya-session" || last[12] != "work" || !strings.HasPrefix(last[10], "\n") ||
		!strings.HasSuffix(last[10], "if ! tmux has-session -t \"=$name\" 2>/dev/null; then\n  echo \"koya: セッション $name はありません\" >&2\n  exit 1\nfi\nexec tmux $conf attach-session -d -t \"=$name\"\n") {
		t.Errorf("%+v %q", r, last)
	}
	if countCalls(calls, "exec") != 1 || hasCall(calls, "container", "inspect") < 0 {
		t.Errorf("%q", lines(calls))
	}
	b, _ := os.ReadFile(filepath.Join(c.path, "podman.state", "pid"))
	t.Logf("実際: 偽の podman の PID=%s（koya の PID=%d）", actualQ(strings.TrimSpace(string(b))), pid)
	if strings.TrimSpace(string(b)) != strconv.Itoa(pid) {
		t.Errorf("$$ = %q（koya %d）", b, pid)
	}
}

// AC-0005-09: 端末でないときは -t も TERM も付けず、標準入力・標準出力をつなぐ。
func TestAC_0005_09_PipeCLI(t *testing.T) {
	c := oneshot(t, rule{`"exec -i "*`, "while IFS= read -r l; do printf '%s\\n' \"$l\"; done; exit 0"})
	cmd := c.command("run", "--rm", "--no-gpu", "--no-pkg-cache", "base")
	cmd.Stdin = strings.NewReader("data\n")
	r := runCmd(t, cmd)
	calls := c.calls("podman")
	r.log(t)
	logCalls(t, "podman", calls)
	i := hasCall(calls, "exec", "-i", "-w", c.wd)
	if r.code != 0 || r.stdout != "data\n" || i < 0 || calls[i][5] != "sh" || calls[i][6] != "-c" {
		t.Errorf("%+v %q", r, lines(calls))
	}
}
