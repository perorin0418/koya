//go:build !windows

package main

// FEAT-0003（プロファイルとイメージ）の、ビルドした koya を動かして確かめる受入基準。

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const notWindows = "koya: --win（Windows コンテナ）は Windows 版の koya でだけ使えます（WSL の中の koya からは使えません）\n"

// seed は偽のエンジン name に、イメージ image（localhost/koya/<名前>:latest）の koya.hash の目印 hash を覚えさせる。
func (c *cli) seed(name, image, hash string) {
	c.t.Helper()
	p := filepath.Join(c.path, name+".state", "localhost", "koya", image+":latest")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(hash+"\n"), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

// buildTags は build の呼び出しの -t の値を順に返す。
func buildTags(calls [][]string) []string {
	var out []string
	for _, c := range calls {
		if len(c) > 2 && c[0] == "build" && c[1] == "-t" {
			out = append(out, c[2])
		}
	}
	return out
}

func noneOf(t *testing.T, calls [][]string, names ...string) {
	t.Helper()
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(lines(calls)))
	for _, n := range names {
		if i := hasCall(calls, strings.Fields(n)...); i >= 0 {
			t.Errorf("%s を出しました: %q", n, calls[i])
		}
	}
}

// AC-0003-01: 規則に合わない名前は、ビルドもイメージの確認もせずにエラー。
func TestAC_0003_01_InvalidBuildName(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("build", "Base").expectErr(t, "koya: プロファイル名 \"Base\" は使えません（英小文字・数字・_ . - のみ）\n")
	c.run("build", "a b").expectErr(t, "koya: プロファイル名 \"a b\" は使えません（英小文字・数字・_ . - のみ）\n")
	noneOf(t, c.calls("podman"), "build", "image inspect")
}

// AC-0003-02: profiles-linux を、旧名の profiles と同梱より優先する。旧名の置き場所からも読む。
func TestAC_0003_02_UserProfileDirs(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"build*", `/bin/cp "$last/Dockerfile" "$ST/df"`})
	c.write("cfg/koya/profiles-linux/base/Dockerfile", "FROM scratch\n")
	c.write("cfg/koya/profiles/base/Dockerfile", "FROM busybox\n")
	c.write("cfg/koya/profiles/old/Dockerfile", "FROM scratch\n")
	r := c.run("build", "base")
	r.log(t)
	if r.code != 0 || !strings.Contains(r.stderr, "koya: イメージ localhost/koya/base:latest をビルドします（user）\n") {
		t.Errorf("%+v", r)
	}
	df, _ := os.ReadFile(filepath.Join(c.path, "podman.state", "df"))
	t.Logf("実際: ビルドに渡した Dockerfile=%s", actualQ(df))
	if b, _ := os.ReadFile(filepath.Join(c.path, "podman.state", "df")); string(b) != "FROM scratch\n" {
		t.Errorf("Dockerfile %q", b)
	}
	r2 := c.run("build", "old")
	t.Logf("実際: 標準エラー=%s", actualQ(r2.stderr))
	if r := r2; !strings.Contains(r.stderr, "koya: イメージ localhost/koya/old:latest をビルドします（user）\n") {
		t.Errorf("%+v", r)
	}
}

// AC-0003-03: 無いプロファイルは使えるものの一覧を添えたエラー。
func TestAC_0003_03_ProfileNotFound(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("build", "nosuch").expectErr(t, "koya: プロファイル \"nosuch\" がありません（使えるもの: base, claude, go, node, python）\n")
}

// AC-0003-08: 親の循環と、親の名前の規則の誤りは、ビルドせずにエラー。
func TestAC_0003_08_ParentErrors(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.write("cfg/koya/profiles-linux/c1/Dockerfile", "FROM koya/c2\n")
	c.write("cfg/koya/profiles-linux/c2/Dockerfile", "FROM koya/c1\n")
	c.write("cfg/koya/profiles-linux/d/Dockerfile", "FROM Koya/Base\n")
	c.run("build", "c1").expectErr(t, "koya: プロファイル \"c1\" の FROM koya/... が循環しています\n")
	c.run("build", "d").expectErr(t, "koya: プロファイル名 \"Base\" は使えません（英小文字・数字・_ . - のみ）\n")
	noneOf(t, c.calls("podman"), "build")
}

func abProfiles(c *cli) {
	c.write("cfg/koya/profiles-linux/a/Dockerfile", "FROM scratch\n")
	c.write("cfg/koya/profiles-linux/b/Dockerfile", "FROM koya/a\n")
}

// AC-0003-13: koya build b は親 a を目印で確かめ（ビルドしない）、b は確かめずに強制でビルドする。
func TestAC_0003_13_BuildNamedForced(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	abProfiles(c)
	c.seed("podman", "a", "eb15c63a9a2c9ad0")
	c.seed("podman", "b", "d1e7f3deaa7bd67e")
	r := c.run("build", "b")
	calls := c.calls("podman")
	r.log(t)
	logCalls(t, "podman", calls)
	if r.code != 0 || r.stdout != "" {
		t.Errorf("%+v", r)
	}
	if hasCall(calls, "image", "inspect", "--format", `{{index .Config.Labels "koya.hash"}}`, "localhost/koya/a:latest") < 0 ||
		hasCall(calls, "image", "inspect", "--format", `{{index .Config.Labels "koya.hash"}}`, "localhost/koya/b:latest") >= 0 {
		t.Errorf("image inspect %q", lines(calls))
	}
	if got := strings.Join(buildTags(calls), " "); got != "localhost/koya/b:latest" {
		t.Errorf("build %q", got)
	}
}

// AC-0003-14: koya build a の知らせと build の引数。
func TestAC_0003_14_BuildCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	abProfiles(c)
	r := c.run("build", "a")
	r.log(t)
	logCalls(t, "podman", c.calls("podman"))
	if r.code != 0 || !strings.Contains(r.stderr, "koya: イメージ localhost/koya/a:latest をビルドします（user）\n") {
		t.Errorf("%+v", r)
	}
	calls := c.calls("podman")
	i := hasCall(calls, "build")
	if i < 0 {
		t.Fatalf("build がありません: %q", lines(calls))
	}
	b := calls[i]
	want := "build -t localhost/koya/a:latest --label koya.managed=true --label koya.profile=a --label koya.hash=eb15c63a9a2c9ad0"
	if strings.Join(b[:len(b)-1], " ") != want || !strings.HasPrefix(filepath.Base(b[len(b)-1]), "koya-build-") {
		t.Errorf("build %q", b)
	}
}

// AC-0003-15: build が失敗したら文を付けてエラーにし、一時ディレクトリを消す。
func TestAC_0003_15_BuildFailureCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"build*", `printf '%s' "$last" > "$ST/dir"; exit 1`})
	abProfiles(c)
	r := c.run("build", "a")
	r.log(t)
	if r.code != 1 || !strings.HasSuffix(r.stderr, "koya: イメージのビルドに失敗しました: podman build に失敗しました: exit status 1\n") {
		t.Errorf("%+v", r)
	}
	dir, _ := os.ReadFile(filepath.Join(c.path, "podman.state", "dir"))
	_, dirErr := os.Stat(string(dir))
	t.Logf("実際: 一時ディレクトリ=%s", actualQ(dir))
	t.Logf("実際: 一時ディレクトリが残っているか=%s", actualQ(fmt.Sprint(dirErr == nil)))
	if _, err := os.Stat(string(dir)); len(dir) == 0 || err == nil {
		t.Errorf("一時ディレクトリ %q が残っています", dir)
	}
}

// AC-0003-19: --no-cache で外部のイメージを取り直し、失敗したらビルドしない。
func TestAC_0003_19_PullFailure(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"pull*", "exit 1"})
	r := c.run("build", "--no-cache", "base")
	r.log(t)
	if r.code != 1 || !strings.Contains(r.stderr, "koya: イメージ registry.fedoraproject.org/fedora:latest を取り直します\nkoya: イメージの取得に失敗しました: podman pull に失敗しました: exit status 1\n") {
		t.Errorf("%+v", r)
	}
	noneOf(t, c.calls("podman"), "build")
}

// AC-0003-20: koya profiles の位置引数・ヘルプ・--win と --linux。
func TestAC_0003_20_ProfilesArgs(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.run("profiles", "extra").expectErr(t, "koya: 使い方: koya profiles [--linux | --win]\n\n")
	c.run("profiles", "-h").expect(t, 0, "使い方: koya profiles [--linux | --win]\n", "")
	c.run("profiles", "--win", "--linux").expectErr(t, "koya: --win と --linux は同時に指定できません\n")
}

// AC-0003-21: Linux の koya の --win はエラーで一覧を出さない。エンジンが無くても一覧は出し、IMAGE は -。
func TestAC_0003_21_ProfilesNoEngine(t *testing.T) {
	c := newCLI(t)
	c.run("profiles", "--win").expectErr(t, notWindows)
	r := c.run("profiles")
	r.log(t)
	ls := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
	if r.code != 0 || len(ls) < 2 {
		t.Fatalf("%+v", r)
	}
	for _, l := range ls[1:] {
		if f := strings.Fields(l); f[len(f)-1] != "-" {
			t.Errorf("IMAGE の列 %q", l)
		}
	}
}

// AC-0003-23: koya profiles の表と、置き場所の知らせ。
func TestAC_0003_23_ProfilesTable(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.write("cfg/koya/profiles-linux/base/Dockerfile", "FROM scratch\n")
	c.write("cfg/koya/profiles/zz/Dockerfile", "FROM koya/missing\n")
	c.seed("podman", "base", "eb15c63a9a2c9ad0")
	c.seed("podman", "zz", "abc")
	c.run("profiles").expect(t, 0, specBlock(t, "AC-0003-23"), "\nユーザー定義プロファイルの置き場所: "+c.cfg()+"/koya/profiles-linux/<名前>/Dockerfile\n")
}

// AC-0003-24: 読めないプロファイルの行はエラーの文と空のセル。
func TestAC_0003_24_UnreadableRow(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root では読めないファイルを作れない")
	}
	c := newCLI(t)
	c.write("cfg/koya/profiles-linux/bad/Dockerfile", "FROM scratch\n")
	s := c.write("cfg/koya/profiles-linux/bad/secret", "x")
	os.Chmod(s, 0)
	r := c.run("profiles")
	r.log(t)
	if r.code != 0 || !matchLine(r.stdout, `^bad {5}\(エラー: open secret: permission denied\) {2} {6}$`) || !strings.Contains(r.stdout, "\npython ") {
		t.Errorf("%q", r.stdout)
	}
}

// AC-0003-25: 設定ディレクトリが決まらなければ、置き場所の知らせは /<名前>/Dockerfile。
func TestAC_0003_25_NoConfigDirCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.env["XDG_CONFIG_HOME"], c.env["HOME"] = "", ""
	r := c.run("profiles")
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
	if !strings.HasSuffix(r.stderr, "\nユーザー定義プロファイルの置き場所: /<名前>/Dockerfile\n") {
		t.Errorf("%q", r.stderr)
	}
}

// AC-0003-26: koya build -h。
func TestAC_0003_26_BuildHelp(t *testing.T) {
	newCLI(t).run("build", "-h").expect(t, 0, specBlock(t, "AC-0003-26"), "")
}

// AC-0003-27: 名前を書かなければ一覧の全部を、親を用意しながら強制でビルドする。
func TestAC_0003_27_BuildAllCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	r := c.run("build")
	r.log(t)
	t.Logf("実際: build の -t=%s", actualQ(buildTags(c.calls("podman"))))
	want := "localhost/koya/base:latest localhost/koya/node:latest localhost/koya/claude:latest localhost/koya/go:latest localhost/koya/node:latest localhost/koya/python:latest"
	if got := strings.Join(buildTags(c.calls("podman")), " "); got != want || r.code != 0 || r.stdout != "" {
		t.Errorf("build %q・%+v", got, r)
	}
}

// AC-0003-29: koya build でエンジンが無いとき・Linux の --win。
func TestAC_0003_29_BuildNoEngine(t *testing.T) {
	c := newCLI(t)
	c.run("build", "base").expectErr(t, "koya: podman・docker・nerdctl のどれも見つかりません。どれかをインストールしてください\n")
	c.run("build", "--win", "base").expectErr(t, notWindows)
}

// AC-0003-32: koya image ls の空の一覧と、余計な引数。
func TestAC_0003_32_ImageLsCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"images*", "echo; echo; exit 0"})
	c.run("image", "list").expect(t, 0, "", "koya のイメージはありません\n")
	c.clearCalls("podman")
	usage := specBlock(t, "AC-0001-10")
	for _, a := range []string{"-a", "-f", "x"} {
		c.run("image", "ls", a).expectErr(t, "koya: "+usage+"\n")
	}
	c.noCalls("podman")
}

// AC-0003-34: koya image rm は、名前と -a のどちらか 1 つ。エンジンを探す前に確かめる。
func TestAC_0003_34_ImageRmArgs(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	want := "koya: 消すプロファイルを指定するか、-a を付けてください\n\n" + specBlock(t, "AC-0001-10") + "\n"
	c.run("image", "rm").expectErr(t, want)
	c.run("image", "rm", "-a", "base").expectErr(t, want)
	c.noCalls("podman")
}

// AC-0003-35: koya image rm の名前の規則とイメージの有無。
func TestAC_0003_35_ImageRmNames(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	c.seed("podman", "web", "h")
	c.run("image", "rm", "web", "Base").expectErr(t, "koya: プロファイル名 \"Base\" は使えません\n")
	c.run("image", "rm", "web", "nosuch").expectErr(t, "koya: nosuch のイメージはありません\n")
	noneOf(t, c.calls("podman"), "ps", "rm", "rmi")
}

// AC-0003-37: そのイメージのコンテナがあれば止める。-f ならコンテナごと消す。
func TestAC_0003_37_ImageRmContainers(t *testing.T) {
	c := newCLI(t)
	c.fake("podman",
		rule{`"ps -a -q"*`, "echo c1; echo c2; exit 0"},
		rule{`"container inspect"*`, `printf '/koya-x\tweb\t/home/u/p2\trunning\th\t\n/koya-y\tweb\t/home/u/p1\texited\th\t\n'; exit 0`})
	c.seed("podman", "web", "h")
	c.run("image", "rm", "web").expectErr(t, "koya: このイメージのコンテナがあります: web（/home/u/p1）, web（/home/u/p2）\nkoya rm で消すか、-f を付けてコンテナごと消してください\n")
	noneOf(t, c.calls("podman"), "rm", "rmi")
	c.clearCalls("podman")
	c.run("image", "rm", "-f", "web").expect(t, 0, "", "コンテナを削除しました: web (/home/u/p1)\nコンテナを削除しました: web (/home/u/p2)\nイメージを削除しました: web\n")
	var got []string
	for _, l := range lines(c.calls("podman")) {
		if strings.HasPrefix(l, "rm ") || strings.HasPrefix(l, "rmi ") || strings.HasPrefix(l, "volume ") {
			got = append(got, l)
		}
	}
	t.Logf("実際: エンジン podman に渡した引数（rm・rmi・volume）=%s", actualQ(got))
	want := []string{"rm -f koya-y", "volume ls -q --filter name=koya-y-unc", "rm -f koya-x", "volume ls -q --filter name=koya-x-unc", "rmi localhost/koya/web:latest"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%q", got)
	}
}

const rmiCounter = `n=0; [ -f "$ST/rmi" ] && read -r n < "$ST/rmi"; n=$((n+1)); echo $n > "$ST/rmi"; `

// AC-0003-39: 消せたものがある限りやり直し、最後のエラーをまとめる。
func TestAC_0003_39_RemoveRepeatedly(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"rmi*", rmiCounter + `if [ $n -ge 2 ]; then echo "image not known" >&2; exit 1; fi; exit 0`})
	c.seed("podman", "web", "h")
	c.run("image", "rm", "web", "web").expectErr(t, "イメージを削除しました: web\nkoya: podman rmi: image not known\n")
	logCalls(t, "podman", c.calls("podman"))
	if n := countCalls(c.calls("podman"), "rmi", "localhost/koya/web:latest"); n != 3 {
		t.Errorf("rmi %d 回", n)
	}

	c2 := newCLI(t)
	c2.fake("podman", rule{"rmi*", `echo "image is in use" >&2; exit 1`})
	c2.seed("podman", "a", "h")
	c2.seed("podman", "b", "h")
	c2.run("image", "rm", "a", "b").expectErr(t, "koya: podman rmi: image is in use\npodman rmi: image is in use\n")
	var rmi []string
	for _, l := range lines(c2.calls("podman")) {
		if strings.HasPrefix(l, "rmi ") {
			rmi = append(rmi, l)
		}
	}
	t.Logf("実際: エンジン podman に渡した rmi=%s", actualQ(rmi))
	if strings.Join(rmi, ",") != "rmi localhost/koya/a:latest,rmi localhost/koya/b:latest" {
		t.Errorf("%q", rmi)
	}
}

// AC-0003-40: koya image prune は目印で絞り、エンジンの出力は標準エラーへ。余計な引数はエラー。
func TestAC_0003_40_PruneCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"*", "echo 'Deleted: x'"})
	c.run("image", "prune").expect(t, 0, "", "Deleted: x\n")
	calls := c.calls("podman")
	logCalls(t, "podman", calls)
	if hasCall(calls, "image", "prune", "-f", "--filter", "label=koya.managed=true") < 0 {
		t.Errorf("%q", lines(calls))
	}
	noneOf(t, calls, "images", "rmi")
	c.clearCalls("podman")
	c.run("image", "prune", "-a").expectErr(t, "koya: "+specBlock(t, "AC-0001-10")+"\n")
	c.noCalls("podman")
}

// AC-0003-41: image prune の失敗。
func TestAC_0003_41_PruneFailure(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{`"image prune"*`, "exit 1"})
	c.run("image", "prune").expectErr(t, "koya: podman image に失敗しました: exit status 1\n")
}

// AC-0003-47: 読めないフォルダーはエラー。プロファイルの外を指すリンクの Dockerfile は書き出さない。
func TestAC_0003_47_ProfileFiles(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root では読めないフォルダーを作れない")
	}
	c := newCLI(t)
	c.fake("podman", rule{"build*", `for f in "$last"/* "$last"/.*; do printf '%s\n' "${f##*/}" >> "$ST/files"; done`})
	c.write("cfg/koya/profiles-linux/p/Dockerfile", "FROM scratch\n")
	sub := filepath.Join(c.cfg(), "koya", "profiles-linux", "p", "sub")
	os.MkdirAll(sub, 0o755)
	os.Chmod(sub, 0)
	t.Cleanup(func() { os.Chmod(sub, 0o755) })
	c.run("build", "p").expectErr(t, "koya: open sub: permission denied\n")
	noneOf(t, c.calls("podman"), "build")

	out := c.write("outside/Dockerfile", "FROM scratch\n")
	q := filepath.Join(c.cfg(), "koya", "profiles-linux", "q")
	os.MkdirAll(q, 0o755)
	os.Symlink(out, filepath.Join(q, "Dockerfile"))
	r := c.run("build", "q")
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
	logCalls(t, "podman", c.calls("podman"))
	if !strings.Contains(r.stderr, "koya: イメージ localhost/koya/q:latest をビルドします（user）\n") || hasCall(c.calls("podman"), "build") < 0 {
		t.Errorf("%+v", r)
	}
	files, _ := os.ReadFile(filepath.Join(c.path, "podman.state", "files"))
	t.Logf("実際: 一時ディレクトリのファイル=%s", actualQ(files))
	if regexp.MustCompile(`(?m)^Dockerfile$`).Match(files) {
		t.Errorf("一時ディレクトリに Dockerfile があります: %q", files)
	}
}

// AC-0003-52: images の失敗。
func TestAC_0003_52_ImagesFailure(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"images*", "echo boom >&2; exit 1"})
	c.run("image", "ls").expectErr(t, "koya: podman images: boom\n")
}

// AC-0003-53: koya image rm -a で images が失敗したら、ps・rm・rmi を出さない。
func TestAC_0003_53_RmAllImagesFailure(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"images*", "echo boom >&2; exit 1"})
	c.run("image", "rm", "-a").expectErr(t, "koya: podman images: boom\n")
	noneOf(t, c.calls("podman"), "ps", "rm", "rmi")
}

// AC-0003-54: コンテナの一覧の失敗は、そのエラーで終わる。
func TestAC_0003_54_ListFailureCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"ps*", "echo boom >&2; exit 1"})
	c.seed("podman", "web", "h")
	c.run("image", "rm", "-f", "web").expectErr(t, "koya: podman ps: boom\n")
	noneOf(t, c.calls("podman"), "rm", "rmi")

	c2 := newCLI(t)
	c2.fake("podman", rule{"ps*", "echo c1; exit 0"}, rule{`"container inspect"*`, "echo boom >&2; exit 1"})
	c2.seed("podman", "web", "h")
	c2.run("image", "rm", "-f", "web").expectErr(t, "koya: podman container: boom\n")
	noneOf(t, c2.calls("podman"), "rm", "rmi")
}

// AC-0003-57: 同じ名前を 2 回書くと、コンテナも 2 回数える。
func TestAC_0003_57_SameNameTwiceCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman",
		rule{`"ps -a -q"*`, "echo c1; exit 0"},
		rule{`"container inspect"*`, `printf '/koya-web-w-0123abcd\tweb\t/w\texited\t\t\n'; exit 0`},
		rule{`"rm -f koya-web-w-0123abcd"`, rmiCounter + `if [ $n -ge 2 ]; then echo "no such container" >&2; exit 1; fi; exit 0`})
	c.seed("podman", "web", "h")
	c.run("image", "rm", "web", "web").expectErr(t, "koya: このイメージのコンテナがあります: web（/w）, web（/w）\nkoya rm で消すか、-f を付けてコンテナごと消してください\n")
	noneOf(t, c.calls("podman"), "rm", "rmi")
	c.clearCalls("podman")
	c.run("image", "rm", "-f", "web", "web").expectErr(t, "コンテナを削除しました: web (/w)\nkoya: podman rm: no such container\n")
	calls := c.calls("podman")
	logCalls(t, "podman", calls)
	if n := countCalls(calls, "rm", "-f", "koya-web-w-0123abcd"); n != 2 {
		t.Errorf("rm -f %d 回", n)
	}
	noneOf(t, calls, "rmi")
}

// AC-0003-58: KOYA_PROFILE・.koya の名前も規則で確かめ、ビルドもコンテナの作成もしない。
func TestAC_0003_58_DefaultProfileName(t *testing.T) {
	c := newCLI(t)
	c.env["KOYA_NO_UPDATE_CHECK"] = "1"
	c.fake("podman")
	want := "koya: プロファイル名 \"Bad\" は使えません（英小文字・数字・_ . - のみ）\n"
	c.env["KOYA_PROFILE"] = "Bad"
	c.run("run", "--no-gpu", "--", "true").expectErr(t, want)
	c.env["KOYA_PROFILE"] = ""
	c.write(filepath.Join(c.wd, ".koya"), "Bad\n")
	c.run("run", "--no-gpu", "--", "true").expectErr(t, want)
	noneOf(t, c.calls("podman"), "build", "run", "exec")
}

// AC-0003-18: koya build --no-cache python は、info に続けて、外部のイメージを取り直してから親も含めてキャッシュなしでビルドする。
func TestAC_0003_18_NoCacheBuildCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	r := c.run("build", "--no-cache", "python")
	r.log(t)
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	calls := lines(c.calls("podman"))
	t.Logf("実際: エンジン podman に渡した引数=%s", actualQ(calls))
	i := 0
	for i < len(calls) && strings.HasPrefix(calls[i], "info ") {
		i++
	}
	if i == 0 {
		t.Errorf("エンジンを探す info がありません: %q", calls)
	}
	want := strings.Split(strings.TrimSuffix(specBlockN(t, "AC-0003-18", 0), "\n"), "\n")
	got := calls[i:]
	if len(got) != len(want) {
		t.Fatalf("info に続く呼び出し %q\nほしいのは %q", got, want)
	}
	hex16 := `[0-9a-f]{16}`
	tmp := `(\S*/koya-build-\S*)`
	for k, w := range want {
		pat := regexp.QuoteMeta(w)
		for _, ph := range []struct{ from, to string }{{"<h1>", hex16}, {"<h2>", hex16}, {"<tmp1>", tmp}, {"<tmp2>", tmp}} {
			pat = strings.ReplaceAll(pat, regexp.QuoteMeta(ph.from), ph.to)
		}
		m := regexp.MustCompile("^" + pat + "$").FindStringSubmatch(got[k])
		if m == nil {
			t.Errorf("%d 番目 %q、ほしいのは %q", k+1, got[k], w)
			continue
		}
		if len(m) > 1 && !strings.HasPrefix(filepath.Base(m[1]), "koya-build-") {
			t.Errorf("一時ディレクトリ %q", m[1])
		}
	}
	rest := r.stderr
	for _, l := range strings.Split(strings.TrimSuffix(specBlockN(t, "AC-0003-18", 1), "\n"), "\n") {
		j := strings.Index(rest, l+"\n")
		if j < 0 || (j > 0 && rest[j-1] != '\n') {
			t.Errorf("標準エラーに %q がこの順にありません: %q", l, r.stderr)
			break
		}
		rest = rest[j+len(l)+1:]
	}
}

// AC-0003-31: koya image ls は、images の行を見出し付きの表にして標準出力に出す。
func TestAC_0003_31_ImageLsTableCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{"images*", `printf 'localhost/koya/base:latest\tabc123\t1.2GB\t2 days ago\nlocalhost/koya/python:latest\tdef4567890\t1.5GB\t3 hours ago\n\n'; exit 0`})
	c.run("image", "ls").expect(t, 0, specBlock(t, "AC-0003-31"), "")
	logCalls(t, "podman", c.calls("podman"))
	want := "images --format {{.Repository}}:{{.Tag}}\t{{.ID}}\t{{.Size}}\t{{.CreatedSince}} --filter label=koya.managed=true"
	if i := hasCall(c.calls("podman"), "images"); i < 0 || lines(c.calls("podman"))[i] != want {
		t.Errorf("images %q", lines(c.calls("podman")))
	}
}

// AC-0003-36: koya image rm -a は、koya のイメージの一覧から消すプロファイルを決めて rmi を順に出す。無ければ知らせて 0。
func TestAC_0003_36_ImageRmAllCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman", rule{`"images --format {{.Repository}} --filter label=koya.managed=true"`,
		`printf 'localhost/koya/python\nkoya/python\nlocalhost/koya/base\ndocker.io/library/alpine\nlocalhost/koya/Bad\n'; exit 0`})
	c.run("image", "rm", "-a").expect(t, 0, "", "イメージを削除しました: base\nイメージを削除しました: python\n")
	var rmi []string
	for _, l := range lines(c.calls("podman")) {
		if strings.HasPrefix(l, "rmi ") {
			rmi = append(rmi, l)
		}
	}
	t.Logf("実際: エンジン podman に渡した rmi=%s", actualQ(rmi))
	if strings.Join(rmi, "|") != "rmi localhost/koya/base:latest|rmi localhost/koya/python:latest" {
		t.Errorf("rmi %q", rmi)
	}

	c2 := newCLI(t)
	c2.fake("podman", rule{"images*", "echo; exit 0"})
	c2.run("image", "rm", "-a").expect(t, 0, "", "koya のイメージはありません\n")
	noneOf(t, c2.calls("podman"), "rmi")
}
