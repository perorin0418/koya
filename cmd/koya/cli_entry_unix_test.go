//go:build !windows

package main

// FEAT-0001（入口）と FEAT-0002 の、ビルドした koya を動かして確かめる受入基準。

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	"github.com/perorin0418/koya/internal/engine/infrastructure"
)

// AC-0001-01: 引数なしと --verbose だけは、全体の使い方を標準出力に出して 0。
func TestAC_0001_01_UsageWithoutArgs(t *testing.T) {
	c := newCLI(t)
	want := specBlock(t, "AC-0001-01")
	c.run().expect(t, 0, want, "")
	c.run("--verbose").expect(t, 0, want, "")
}

// AC-0001-02: --verbose を取り除いて振り分け、詳細ログを有効にする。-- の後ろの --verbose は残る。
func TestAC_0001_02_StripVerbose(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.built("podman", "base")
	r := c.run("--verbose", "profiles", "--verbose")
	r.log(t)
	if r.code != 0 || !strings.Contains(r.stderr, "koya: [詳細] ") || !strings.HasPrefix(r.stdout, "NAME") {
		t.Errorf("profiles: %+v", r)
	}
	c.clearCalls("podman")
	r = c.run("run", "--verbose", "base", "--", "echo", "--verbose")
	r.log(t)
	if !strings.Contains(r.stderr, "koya: [詳細] ") {
		t.Errorf("run: 詳細ログが出ません: %+v", r)
	}
	calls := c.calls("podman")
	logCalls(t, "podman", calls)
	last := calls[len(calls)-1]
	if got := strings.Join(last[len(last)-2:], " "); last[0] != "exec" || got != "echo --verbose" {
		t.Errorf("コンテナの中のコマンド %q", last)
	}
}

// AC-0001-03: KOYA_VERBOSE が空でなければ（0 でも）詳細ログが有効。
func TestAC_0001_03_VerboseEnv(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.env["KOYA_VERBOSE"] = "0"
	r := c.run("profiles")
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
	if !matchLine(r.stderr, `^koya: \[詳細\] 実行: `) {
		t.Errorf("詳細ログが出ません: %q", r.stderr)
	}
}

// AC-0001-04: 知らないサブコマンドは strconv.Quote で囲んだエラー。
func TestAC_0001_04_UnknownCommand(t *testing.T) {
	c := newCLI(t)
	c.run("foo").expectErr(t, "koya: \"foo\" というコマンドはありません（koya help で一覧を表示）\n")
	c.run("a b").expectErr(t, "koya: \"a b\" というコマンドはありません（koya help で一覧を表示）\n")
}

// AC-0001-05: 埋め込んだ版と、埋め込まずに -buildvcs=false でビルドしたときの dev。
func TestAC_0001_05_Version(t *testing.T) {
	c := newCLI(t)
	for _, v := range []struct{ embed, want string }{{"v1.2.3", "koya v1.2.3\n"}, {"", "koya dev\n"}} {
		c.bin = koyaBin(t, v.embed)
		c.run("version").expect(t, 0, v.want, "")
		c.run("--version").expect(t, 0, v.want, "")
	}
}

// AC-0001-06: koya help run・-h run・--help run は koya run の使い方。
func TestAC_0001_06_HelpRun(t *testing.T) {
	c := newCLI(t)
	want := specBlock(t, "AC-0001-06")
	for _, h := range []string{"help", "-h", "--help"} {
		c.run(h, "run").expect(t, 0, want, "")
	}
}

// AC-0001-07: koya help config は設定ファイルの説明。
func TestAC_0001_07_HelpConfig(t *testing.T) {
	newCLI(t).run("help", "config").expect(t, 0, specBlock(t, "AC-0001-07"), "")
}

// AC-0001-08: koya help win は Windows コンテナの説明。
func TestAC_0001_08_HelpWin(t *testing.T) {
	newCLI(t).run("help", "win").expect(t, 0, specBlock(t, "AC-0001-08"), "")
}

// AC-0001-09: koya help container は koya container の使い方。
func TestAC_0001_09_HelpContainer(t *testing.T) {
	newCLI(t).run("help", "container").expect(t, 0, specBlock(t, "AC-0001-09"), "")
}

// AC-0001-10: koya help image は koya image の使い方。
func TestAC_0001_10_HelpImage(t *testing.T) {
	newCLI(t).run("help", "image").expect(t, 0, specBlock(t, "AC-0001-10"), "")
}

// AC-0001-11: koya help・help foo・-h・--help は全体の使い方。
func TestAC_0001_11_HelpOthers(t *testing.T) {
	c := newCLI(t)
	want := specBlock(t, "AC-0001-01")
	for _, args := range [][]string{{"help"}, {"help", "foo"}, {"-h"}, {"--help"}} {
		c.run(args...).expect(t, 0, want, "")
	}
}

// AC-0001-12: 使い捨てのコンテナの中のコマンドの終了コードを引き継ぐ。各サブコマンドの -h は 0。
func TestAC_0001_12_ExitCodes(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{`exec*" false"`, "exit 3"})
	c.built("podman", "base")
	r := c.run("run", "--rm", "--no-gpu", "base", "--", "false")
	r.log(t)
	if r.code != 3 || matchLine(r.stderr, `^koya: `) {
		t.Errorf("koya run --rm: %+v", r)
	}
	c.run("stop", "-h").expect(t, 0, specBlockN(t, "AC-0007-11", 1), "")
}

// AC-0001-13: 読めないオプションは「flag のエラー」、空行、使い方。
func TestAC_0001_13_FlagError(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("ls", "-x").expectErr(t, specBlock(t, "AC-0001-13")+"\n")
	c.noCalls("podman")
}

// AC-0001-14: -h・-help・--h・--help は使い方を標準出力に出して 0。
func TestAC_0001_14_HelpFlags(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	want := strings.SplitN(specBlock(t, "AC-0001-13"), "\n", 3)[2]
	for _, h := range []string{"-h", "-help", "--h", "--help"} {
		c.run("ls", h).expect(t, 0, want, "")
	}
}

// AC-0001-27: --verbose=true は取り除かれず、知らないオプションになる。
func TestAC_0001_27_VerboseWithValue(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("ls", "--verbose=true").expectErr(t, "koya: flag provided but not defined: -verbose\n\n"+specBlockN(t, "AC-0007-11", 0)+"\n")
}

// AC-0001-15: オプションは位置引数の後ろでも読む。-- の直後は位置引数。
func TestAC_0001_15_Interspersed(t *testing.T) {
	c := newCLI(t)
	name := containerName("web", c.wd)
	c.fake("podman",
		rule{`"ps -a -q"*`, "echo c1; exit 0"},
		rule{`"container inspect"*`, "printf '/" + name + "\\tweb\\t" + c.wd + "\\texited\\t\\t\\n'; exit 0"})
	for _, args := range [][]string{{"rm", "web", "-f"}, {"rm", "-f", "web"}} {
		c.clearCalls("podman")
		r := c.run(args...)
		r.log(t)
		logCalls(t, "podman", c.calls("podman"))
		if r.code != 0 || hasCall(c.calls("podman"), "rm", "-f", name) < 0 {
			t.Errorf("%v: %+v %q", args, r, lines(c.calls("podman")))
		}
	}
	c.clearCalls("podman")
	c.run("rm", "--", "-f", "web").expectErr(t, "koya: このディレクトリに -f のコンテナはありません\n")
	logCalls(t, "podman", c.calls("podman"))
	if hasCall(c.calls("podman"), "rm") >= 0 {
		t.Errorf("rm を出しました: %q", lines(c.calls("podman")))
	}
}

// AC-0001-17: 常駐のコンテナに入る exec は「実行（ここからはコンテナの中）」だけ、使い捨ての exec は「実行」だけ。
func TestAC_0001_17_VerboseExec(t *testing.T) {
	c := newCLI(t)
	name := containerName("base", c.wd)
	h := c.hash("base")
	c.fake("podman", rule{`"container inspect"*` + name, "printf '/" + name + "\\tbase\\t" + c.wd + "\\trunning\\t" + h + "\\t\\n'; exit 0"})
	c.built("podman", "base")
	c.env["KOYA_VERBOSE"] = "1"
	r := c.run("run", "--no-gpu", "base")
	r.log(t)
	ls := strings.Split(strings.TrimRight(r.stderr, "\n"), "\n")
	last := ls[len(ls)-1]
	if !strings.HasPrefix(last, "koya: [詳細] 実行（ここからはコンテナの中）: podman exec ") {
		t.Errorf("最後の行 %q", last)
	}

	c2 := newCLI(t)
	c2.fake("podman")
	c2.built("podman", "base")
	c2.env["KOYA_VERBOSE"] = "1"
	r = c2.run("run", "--rm", "--no-gpu", "base", "--", "true")
	r.log(t)
	ls = strings.Split(r.stderr, "\n")
	found := false
	for i, l := range ls {
		if strings.HasPrefix(l, "koya: [詳細] 実行: podman exec -i ") && strings.HasSuffix(l, " true") {
			found = true
			if next := ls[i+1]; !strings.HasPrefix(next, "koya: [詳細] 実行: podman rm -f ") {
				t.Errorf("使い捨ての exec の次の行 %q", next)
			}
		}
	}
	if !found || r.code != 0 {
		t.Errorf("使い捨ての exec の行がありません: %+v", r)
	}
}

// AC-0001-18: 詳細ログが無効なら「koya: [詳細] 」の行は出ない（CLI 全体）。
func TestAC_0001_18_NoVerboseCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	r := c.run("profiles")
	r.log(t)
	if r.code != 0 || strings.Contains(r.stderr, "[詳細]") {
		t.Errorf("%+v", r)
	}
}

// AC-0001-22: --win と --linux の両方はエラー。
func TestAC_0001_22_WinAndLinux(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("ls", "--win", "--linux").expectErr(t, "koya: --win と --linux は同時に指定できません\n")
	c.noCalls("podman")
}

// AC-0001-23: どちらも付けなければ Linux コンテナ用のエンジンを使う。
func TestAC_0001_23_DefaultLinux(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	r := c.run("ls")
	r.log(t)
	logCalls(t, "podman", c.calls("podman"))
	if r.code != 0 || hasCall(c.calls("podman"), "ps") < 0 {
		t.Errorf("%+v %q", r, lines(c.calls("podman")))
	}
}

// AC-0001-24: podman が無ければ docker、nerdctl の順。
func TestAC_0001_24_DetectOrder(t *testing.T) {
	c := newCLI(t)
	c.fake("docker")
	c.fake("nerdctl")
	r := c.run("ls")
	r.log(t)
	if r.code != 0 {
		t.Errorf("%+v", r)
	}
	logCalls(t, "docker", c.calls("docker"))
	if len(c.calls("docker")) == 0 {
		t.Error("docker に出していません")
	}
	c.noCalls("nerdctl")
}

// AC-0001-25: KOYA_RUNTIME の値が見つからなければエラーで、ほかのエンジンには出さない。
func TestAC_0001_25_RuntimeNotFound(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.env["KOYA_RUNTIME"] = "nerdctl"
	c.run("ls").expectErr(t, "koya: KOYA_RUNTIME=nerdctl が見つかりません\n")
	c.noCalls("podman")
}

// AC-0001-26: どのエンジンも無ければエラー。
func TestAC_0001_26_NoEngine(t *testing.T) {
	newCLI(t).run("ls").expectErr(t, "koya: podman・docker・nerdctl のどれも見つかりません。どれかをインストールしてください\n")
}

// AC-0001-29: KOYA_RUNTIME にパスを書けば PATH を探さずに使い、rootless の判定は一覧より先に 1 回だけ。
func TestAC_0001_29_RuntimePath(t *testing.T) {
	c := newCLI(t)
	dir := filepath.Join(c.root, "other")
	os.MkdirAll(dir, 0o755)
	bin := c.fakeAt(dir, "podman-remote", rule{`"info --format {{.Host.Security.Rootless}}"`, "echo true; exit 0"})
	c.env["KOYA_RUNTIME"] = bin
	c.env["KOYA_VERBOSE"] = "1"
	r := c.run("ls")
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
	info := "koya: [詳細] 実行: podman-remote info --format {{.Host.Security.Rootless}}"
	if strings.Count(r.stderr, info+"\n") != 1 || strings.Index(r.stderr, info) > strings.Index(r.stderr, "実行: podman-remote ps") {
		t.Errorf("%q", r.stderr)
	}
	logCalls(t, "podman-remote", readCalls(t, bin))
	if len(readCalls(t, bin)) < 2 {
		t.Errorf("podman-remote に出していません")
	}
}

// AC-0001-30: koya container・help・-h・--help は koya container の使い方。
func TestAC_0001_30_ContainerUsage(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	for _, args := range [][]string{{"container"}, {"container", "help"}, {"container", "-h"}, {"container", "--help"}} {
		c.run(args...).expect(t, 0, specBlock(t, "AC-0001-09"), "")
	}
}

// AC-0001-31: koya container list -a は koya ls -a。知らないものはエラーと使い方。
func TestAC_0001_31_ContainerDispatch(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("container", "list", "-a").expect(t, 0, "", "koya のコンテナはありません\n")
	c.run("container", "foo").expectErr(t, "koya: koya container foo というコマンドはありません\n\n"+specBlock(t, "AC-0001-09")+"\n")
}

// AC-0001-32: koya image の振り分け。--win と --linux は 2 つ目の引数を見る前に確かめる。
func TestAC_0001_32_ImageDispatch(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	usage := specBlock(t, "AC-0001-10")
	for _, args := range [][]string{{"image"}, {"image", "help"}, {"image", "-h"}} {
		c.run(args...).expect(t, 0, usage, "")
	}
	c.run("image", "foo", "--win", "--linux").expectErr(t, "koya: --win と --linux は同時に指定できません\n")
	c.run("image", "foo").expectErr(t, "koya: koya image foo というコマンドはありません\n\n"+usage+"\n")
}

// AC-0001-33: koya image のオプションの誤りとヘルプは koya image の使い方。
func TestAC_0001_33_ImageFlags(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	usage := specBlock(t, "AC-0001-10")
	c.run("image", "ls", "-x").expectErr(t, "koya: flag provided but not defined: -x\n\n"+usage+"\n")
	c.run("image", "ls", "-h").expect(t, 0, usage, "")
}

// AC-0001-34: koya win の 2 つ目の引数。help もエラー、位置引数は説明の文をエラーにする。
func TestAC_0001_34_WinDispatch(t *testing.T) {
	c := newCLI(t)
	usage := specBlock(t, "AC-0001-08")
	c.run("win").expect(t, 0, usage, "")
	c.run("win", "help").expectErr(t, "koya: koya win help というコマンドはありません（koya help win）\n")
	c.run("win", "foo").expectErr(t, "koya: koya win foo というコマンドはありません（koya help win）\n")
	c.run("win", "status", "extra").expectErr(t, "koya: "+usage+"\n")
}

// AC-0001-35: --log のファイルにエラーを書く。無ければ作らずにエラー。
func TestAC_0001_35_WinLog(t *testing.T) {
	c := newCLI(t)
	log := c.write("log", "")
	c.run("win", "foo", "--log", log).expect(t, 1, "", "")
	lb, _ := os.ReadFile(log)
	t.Logf("実際: ログのファイル=%s", actualQ(lb))
	if b, _ := os.ReadFile(log); string(b) != "koya: koya win foo というコマンドはありません（koya help win）\n" {
		t.Errorf("ログ %q", b)
	}
	none := filepath.Join(c.root, "none")
	c.run("win", "foo", "--log", none).expectErr(t, "koya: open "+none+": no such file or directory\n")
	_, statErr := os.Stat(none)
	t.Logf("実際: ログのファイルを作ったか=%s", actualQ(fmt.Sprint(statErr == nil)))
	if _, err := os.Stat(none); err == nil {
		t.Error("ログのファイルを作りました")
	}
}

// captureStderr は、os.Stderr をパイプにして f を動かし、そのパイプに出たもの（起動したときの標準エラー）を返す。
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	done := make(chan string)
	go func() {
		var b bytes.Buffer
		b.ReadFrom(r)
		done <- b.String()
	}()
	f()
	os.Stderr = old
	w.Close()
	return <-done
}

// AC-0001-36: --log で向け先を変えても、詳細ログの行は起動したときの標準エラーに出る。
func TestAC_0001_36_VerboseNotInLog(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	os.WriteFile(log, nil, 0o644)
	bin := filepath.Join(dir, "podman")
	os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	var term bytes.Buffer
	oldV, oldOut := infrastructure.Verbose, infrastructure.VerboseOut
	infrastructure.Verbose, infrastructure.VerboseOut = true, &term // 起動したときの標準エラー（入口が向け先を変える前に決まる）
	t.Cleanup(func() { infrastructure.Verbose, infrastructure.VerboseOut = oldV, oldOut })
	captureStderr(t, func() {
		finish, err := redirectToLog(log)
		if err != nil {
			t.Fatal(err)
		}
		e := engapp.NewEngine(&infrastructure.Runner{Bin: bin}, "podman", false, false)
		_, err = e.Output("ps", "-a")
		finish(err)
	})
	b, _ := os.ReadFile(log)
	t.Logf("実際: ログのファイル=%s", actualQ(b))
	t.Logf("実際: 起動したときの標準エラー=%s", actualQ(term.String()))
	if strings.Contains(string(b), "[詳細]") || !strings.Contains(term.String(), "koya: [詳細] 実行: podman ps -a\n") {
		t.Errorf("ログ %q・起動したときの標準エラー %q", b, term.String())
	}
}

// AC-0001-41: --log のあとの、標準入出力をつなぐエンジンのコマンドの出力とエラーはログに書かれる。
func TestAC_0001_41_RunOutputInLog(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	os.WriteFile(log, nil, 0o644)
	bin := filepath.Join(dir, "podman")
	os.WriteFile(bin, []byte("#!/bin/sh\necho out\necho err >&2\nexit 1\n"), 0o755)
	oldV := infrastructure.Verbose
	infrastructure.Verbose = false
	t.Cleanup(func() { infrastructure.Verbose = oldV })
	term := captureStderr(t, func() {
		finish, err := redirectToLog(log)
		if err != nil {
			t.Fatal(err)
		}
		e := engapp.NewEngine(&infrastructure.Runner{Bin: bin}, "podman", false, false)
		finish(e.Run("build", "."))
	})
	b, _ := os.ReadFile(log)
	t.Logf("実際: ログのファイル=%s", actualQ(b))
	t.Logf("実際: 起動したときの標準エラー=%s", actualQ(term))
	if string(b) != "out\nerr\nkoya: podman build に失敗しました: exit status 1\n" || term != "" {
		t.Errorf("ログ %q・起動したときの標準エラー %q", b, term)
	}
}

// AC-0001-37: 使い捨てのコンテナに入るコマンドを起動できなければ、「koya: <Go の文>」で終了コード 1。
func TestAC_0001_37_OneshotStartFailure(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "podman")
	e := engapp.NewEngine(&infrastructure.Runner{Bin: bin}, "podman", false, false)
	var code int
	out := captureStderr(t, func() {
		err := e.Command("exec", "x", "true").Run()
		t.Logf("実際: 起動のエラー=%s", actualQ(fmt.Sprintf("%T: %v", err, err)))
		if _, ok := err.(*exec.ExitError); ok {
			t.Fatal("起動できたことになっています")
		}
		code = exitCode(err)
	})
	t.Logf("実際: 終了コード=%d", code)
	t.Logf("実際: 標準エラー=%s", actualQ(out))
	if code != 1 || out != "koya: fork/exec "+bin+": no such file or directory\n" {
		t.Errorf("終了コード %d・標準エラー %q", code, out)
	}
}

// AC-0001-40: koya win のオプションの誤りとヘルプは Windows コンテナの説明。
func TestAC_0001_40_WinFlags(t *testing.T) {
	c := newCLI(t)
	usage := specBlock(t, "AC-0001-08")
	c.run("win", "status", "-x").expectErr(t, "koya: flag provided but not defined: -x\n\n"+usage+"\n")
	c.run("win", "status", "-h").expect(t, 0, usage, "")
}

// AC-0002-04: 設定ファイルを読まないサブコマンドは、設定ファイルの誤りでエラーにならない。
func TestAC_0002_04_CommandsWithoutConfig(t *testing.T) {
	c := newCLI(t)
	c.env["KOYA_NO_UPDATE_CHECK"] = "1"
	c.fake("podman")
	cfg := c.write("cfg/koya/config", "foo\n")
	for _, args := range [][]string{{"ls"}, {"profiles"}, {"version"}, {}, {"--help"}, {"foo"}} {
		r := c.run(args...)
		r.log(t)
		if strings.Contains(r.stderr, cfg) {
			t.Errorf("%v: 設定ファイルの誤り %q", args, r.stderr)
		}
		switch {
		case len(args) == 0 || args[0] == "--help":
			r.expect(t, 0, specBlock(t, "AC-0001-01"), "")
		case args[0] == "version":
			r.expect(t, 0, "koya v0.3.0\n", "")
		case args[0] == "foo":
			r.expectErr(t, "koya: \"foo\" というコマンドはありません（koya help で一覧を表示）\n")
		default:
			if r.code != 0 {
				t.Errorf("%v: %+v", args, r)
			}
		}
	}
}
