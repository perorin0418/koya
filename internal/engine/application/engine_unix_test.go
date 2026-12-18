//go:build !windows

package application

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/engine/infrastructure"
)

// fakeEngine は dir に偽のエンジン name（シェルのスクリプト）を置く。
// 呼ばれるたびに引数を dir/name.log に記録し、body（シェルの処理。"$*" は引数を空白でつないだもの）で応答する。
func fakeEngine(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	log := p + ".log"
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\037' \"$a\" >> '" + log + "'; done; printf '\\036' >> '" + log + "'\n" +
		body + "\nexit 0\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// calls は偽のエンジンに渡された引数を、呼ばれた順に返す。
func calls(t *testing.T, bin string) [][]string {
	t.Helper()
	b, err := os.ReadFile(bin + ".log")
	if os.IsNotExist(err) {
		return nil
	}
	var out [][]string
	for _, rec := range strings.Split(strings.TrimSuffix(string(b), "\x1e"), "\x1e") {
		out = append(out, strings.Split(strings.TrimSuffix(rec, "\x1f"), "\x1f"))
	}
	return out
}

func joinedCalls(t *testing.T, bin string) []string {
	var out []string
	for _, c := range calls(t, bin) {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// linuxEngine は偽のエンジンを使う Linux の koya のエンジン。
func linuxEngine(t *testing.T, bin string, kind domain.EngineKind, rootless bool) (*Engine, *strings.Builder) {
	e := NewEngine(&infrastructure.Runner{Bin: bin}, kind, rootless, false)
	e.GOOS = "linux"
	var stderr strings.Builder
	e.Stderr = &stderr
	return e, &stderr
}

var me = domain.ContainerUser{Name: "me", UID: 1000, GID: 1000, Home: "/home/me"}

// AC-0001-24・AC-0001-25・AC-0001-26（単体で確かめられる部分）: エンジンを探す。koya ls の全体は cmd/koya で確かめる。
func TestAC_0001_24_25_26_DetectEngine(t *testing.T) {
	dir := t.TempDir()
	docker := fakeEngine(t, dir, "docker", "")
	fakeEngine(t, dir, "nerdctl", "")
	t.Setenv("PATH", dir)
	e, err := DetectEngine(env(nil))
	if e != nil {
		t.Logf("実際: AC-0001-24 のエンジンの種類=%s エラー=%v", e.Kind, err)
	} else {
		t.Logf("実際: AC-0001-24 のエンジン=nil エラー=%v", err)
	}
	t.Logf("実際: AC-0001-24 で docker に渡した引数=%s", actualQ(calls(t, docker)))
	if err != nil || e.Kind != domain.Docker || len(calls(t, docker)) != 1 {
		t.Errorf("AC-0001-24: %+v %v", e, err)
	}

	dir2 := t.TempDir()
	podman := fakeEngine(t, dir2, "podman", "")
	t.Setenv("PATH", dir2)
	_, err25 := DetectEngine(env(map[string]string{"KOYA_RUNTIME": "nerdctl"}))
	t.Logf("実際: AC-0001-25 のエラー=%v", err25)
	t.Logf("実際: AC-0001-25 で podman に渡した引数=%s", actualQ(calls(t, podman)))
	if err := err25; err == nil || err.Error() != "KOYA_RUNTIME=nerdctl が見つかりません" || len(calls(t, podman)) != 0 {
		t.Errorf("AC-0001-25: %v", err)
	}

	t.Setenv("PATH", t.TempDir())
	_, err26 := DetectEngine(env(nil))
	t.Logf("実際: AC-0001-26 のエラー=%v", err26)
	if err := err26; err == nil || err.Error() != "podman・docker・nerdctl のどれも見つかりません。どれかをインストールしてください" {
		t.Errorf("AC-0001-26: %v", err)
	}
}

// AC-0001-29（単体で確かめられる部分）: KOYA_RUNTIME にパスを書けば、PATH を探さずに使い、rootless の判定を 1 回だけ詳細ログに出す。
func TestAC_0001_29_DetectByPath(t *testing.T) {
	dir := t.TempDir()
	bin := fakeEngine(t, dir, "podman-remote", `[ "$1" = info ] && echo true`)
	t.Setenv("PATH", t.TempDir())
	var buf strings.Builder
	oldV, oldOut := infrastructure.Verbose, infrastructure.VerboseOut
	infrastructure.Verbose, infrastructure.VerboseOut = true, &buf
	defer func() { infrastructure.Verbose, infrastructure.VerboseOut = oldV, oldOut }()
	e, err := DetectEngine(env(map[string]string{"KOYA_RUNTIME": bin}))
	if e != nil {
		t.Logf("実際: エンジンの種類=%s rootless=%v エラー=%v", e.Kind, e.Rootless, err)
	} else {
		t.Logf("実際: エンジン=nil エラー=%v", err)
	}
	t.Logf("実際: 詳細ログ=%s", actualQ(buf.String()))
	if err != nil || e.Kind != domain.Podman || !e.Rootless {
		t.Fatalf("%+v %v", e, err)
	}
	if strings.Count(buf.String(), "koya: [詳細] 実行: podman-remote info --format {{.Host.Security.Rootless}}\n") != 1 {
		t.Errorf("詳細ログ: %s", buf.String())
	}
}

// AC-0003-14（単体で確かめられる部分）: ビルドの引数と一時ディレクトリ。表示・内容のハッシュはプロファイル（あとの段）。
func TestAC_0003_14_BuildImage(t *testing.T) {
	dir := t.TempDir()
	bin := fakeEngine(t, dir, "podman", `for a; do last=$a; done; [ "$1" = build ] && cat "$last/Dockerfile" > '`+dir+`/df' && cat "$last/sub/f" >> '`+dir+`/df'`)
	e, _ := linuxEngine(t, bin, domain.Podman, false)
	prepared := false
	err := e.BuildImage(domain.BuildSpec{Image: "localhost/koya/a:latest", Profile: "a", Hash: "eb15c63a9a2c9ad0",
		Files: map[string][]byte{"Dockerfile": []byte("FROM x\n"), "sub/f": []byte("y")}}, func() error { prepared = true; return nil })
	t.Logf("実際: エラー=%v 用意の処理を呼んだか=%v", err, prepared)
	if err != nil || !prepared {
		t.Fatal(err)
	}
	c := calls(t, bin)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(c))
	df, _ := os.ReadFile(filepath.Join(dir, "df"))
	t.Logf("実際: ビルドに渡した Dockerfile と sub/f=%s", actualQ(df))
	if len(c) == 1 && len(c[0]) == 10 {
		_, statErr := os.Stat(c[0][9])
		t.Logf("実際: ビルドの後の一時ディレクトリの有無のエラー=%v", statErr)
	}
	if len(c) != 1 || len(c[0]) != 10 || strings.Join(c[0][:9], " ") != "build -t localhost/koya/a:latest --label koya.managed=true --label koya.profile=a --label koya.hash=eb15c63a9a2c9ad0" ||
		!strings.HasPrefix(filepath.Base(c[0][9]), "koya-build-") {
		t.Errorf("引数: %q", c)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "df")); string(b) != "FROM x\ny" {
		t.Errorf("Dockerfile: %q", b)
	}
	if _, err := os.Stat(c[0][9]); !os.IsNotExist(err) {
		t.Errorf("一時ディレクトリが残っています")
	}
}

// AC-0003-15（単体で確かめられる部分）: build が失敗したときの文と、一時ディレクトリを消すこと。「イメージのビルドに失敗しました: 」はプロファイルが付ける。
func TestAC_0003_15_BuildImageFails(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "podman", `[ "$1" = build ] && exit 1`)
	e, _ := linuxEngine(t, bin, domain.Podman, false)
	err := e.BuildImage(domain.BuildSpec{Image: "localhost/koya/a:latest", Profile: "a", Hash: "h", Files: map[string][]byte{"Dockerfile": nil}}, nil)
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(calls(t, bin)))
	if err == nil || err.Error() != "podman build に失敗しました: exit status 1" {
		t.Errorf("%v", err)
	}
	tmp := calls(t, bin)[0][9]
	_, statErr := os.Stat(tmp)
	t.Logf("実際: 一時ディレクトリの有無のエラー=%v", statErr)
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Errorf("一時ディレクトリが残っています")
	}
}

func simpleSpec() domain.ContainerSpec {
	return domain.ContainerSpec{Name: "C", Image: "localhost/koya/base:latest",
		Labels: domain.Labels{Profile: "base", WorkDir: "/w", Hash: "h"}, User: me, ContainerWorkDir: "/w"}
}

// AC-0004-43（単体で確かめられる部分）: nerdctl で tini が無いときは、警告を出し、rm -f をして --init なしで作り直す。
// ユーザーの登録の exec と、コンテナに入る exec は隔離環境（あとの段）。
func TestAC_0004_43_NerdctlInitFallback(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "nerdctl", `if [ "$1" = run ] && [ "$2" = --init ]; then echo 'exec: "tini": executable file not found' >&2; exit 1; fi`)
	e, stderr := linuxEngine(t, bin, domain.Nerdctl, false)
	err := e.CreateContainer(simpleSpec())
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 標準エラー=%s", actualQ(stderr.String()))
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if stderr.String() != `koya: 警告: nerdctl の --init に使う tini が見つからないため、--init なしでコンテナを作ります（tini をランタイムが動くマシンの PATH に入れると、コンテナを止めるのが速くなります）: nerdctl run: exec: "tini": executable file not found`+"\n" {
		t.Errorf("標準エラー: %q", stderr.String())
	}
	c := calls(t, bin)
	if len(c) != 3 || strings.Join(c[0][:3], " ") != "run --init -d" || strings.Join(c[1], " ") != "rm -f C" ||
		!reflect.DeepEqual(c[2], append([]string{"run"}, c[0][2:]...)) {
		t.Errorf("呼び出し: %q", c)
	}
}

// AC-0004-44（単体で確かめられる部分）: podman では作り直さず、エラーのまま。rm・volume・exec は出ない。
func TestAC_0004_44_NoFallbackForPodman(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "podman", `[ "$1" = run ] && { echo 'tini missing' >&2; exit 1; }`)
	e, _ := linuxEngine(t, bin, domain.Podman, false)
	err := e.CreateContainer(simpleSpec())
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if err == nil || err.Error() != "podman run: tini missing" || len(calls(t, bin)) != 1 {
		t.Errorf("%v %q", err, joinedCalls(t, bin))
	}
}

// AC-0007-04（単体で確かめられる部分）: 一覧の取り方と読み方。表の出し方は隔離環境（あとの段）。
func TestAC_0007_04_ListContainers(t *testing.T) {
	const w = "/src/w"
	bin := fakeEngine(t, t.TempDir(), "podman", `case "$1" in
ps) printf 'aaa\nbbb\n' ;;
container) printf '/koya-web-x-11111111\tweb\t`+w+`\texited\t<no value>\t\nkoya-broken\tx\n/koya-base-x-11111111\tbase\t`+w+`\tcreated\n' ;;
esac`)
	e, _ := linuxEngine(t, bin, domain.Podman, false)
	list, err := e.ListContainers(w, "")
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(calls(t, bin)))
	t.Logf("実際: 一覧=%+v", list)
	want := [][]string{
		{"ps", "-a", "-q", "--filter", "label=koya.managed=true", "--filter", "label=koya.workdir=" + w},
		{"container", "inspect", "--format", `{{.Name}}	{{index .Config.Labels "koya.profile"}}	{{index .Config.Labels "koya.workdir"}}	{{.State.Status}}	{{index .Config.Labels "koya.hash"}}	{{index .Config.Labels "koya.opts"}}`, "aaa", "bbb"},
	}
	if c := calls(t, bin); !reflect.DeepEqual(c, want) {
		t.Errorf("呼び出し: %q", c)
	}
	if len(list) != 2 || list[0].Profile != "base" || list[0].Status != "created" || list[0].Name != "koya-base-x-11111111" ||
		list[1].Profile != "web" || list[1].Status != "exited" || list[1].Hash != "" || list[0].Running() {
		t.Errorf("一覧: %+v", list)
	}
}

// AC-0007-05: ps が失敗したら、container inspect を出さずにエラー。
func TestAC_0007_05_ListPsFails(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "podman", `[ "$1" = ps ] && { echo 'cannot connect' >&2; exit 125; }`)
	e, _ := linuxEngine(t, bin, domain.Podman, false)
	_, errList := e.ListContainers("/w", "")
	t.Logf("実際: エラー=%v", errList)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if err := errList; err == nil || err.Error() != "podman ps: cannot connect" || len(calls(t, bin)) != 1 {
		t.Errorf("%v", err)
	}
}

// AC-0007-28: inspect が失敗したら一覧全体がエラー（koya stop も stop を出さない。止めるかは隔離環境）。
func TestAC_0007_28_ListInspectFails(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "podman", `case "$1" in
ps) echo c1 ;;
container) echo 'no such object: c1' >&2; exit 125 ;;
esac`)
	e, _ := linuxEngine(t, bin, domain.Podman, false)
	_, errList := e.ListContainers("/w", "")
	t.Logf("実際: エラー=%v", errList)
	if err := errList; err == nil || err.Error() != "podman container: no such object: c1" {
		t.Errorf("%v", err)
	}
}

// AC-0010-14（単体で確かめられる部分）: コンテナと共有フォルダーのボリュームを消す。
func TestAC_0010_14_RemoveContainer(t *testing.T) {
	const name = "koya-base-proj-12345678"
	ls := `[ "$1" = volume ] && [ "$2" = ls ] && printf '` + name + `-unc-1\n` + name + `-uncx\n` + name + `-unc\n'`
	run := func(extra string) ([]string, error) {
		bin := fakeEngine(t, t.TempDir(), "podman", extra+"\n"+ls)
		e, _ := linuxEngine(t, bin, domain.Podman, false)
		err := e.RemoveContainer(name)
		got := joinedCalls(t, bin)
		t.Logf("実際: エラー=%v", err)
		t.Logf("実際: エンジンに渡した引数=%s", actualQ(got))
		return got, err
	}
	got, err := run("")
	want := []string{"rm -f " + name, "volume ls -q --filter name=" + name + "-unc", "volume rm -f " + name + "-unc-1", "volume rm -f " + name + "-unc"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("1 つ目: %v %q", err, got)
	}
	got, err = run(`[ "$*" = "volume rm -f ` + name + `-unc-1" ] && { echo 'in use' >&2; exit 1; }`)
	if err == nil || err.Error() != "ボリューム "+name+"-unc-1 を消せません: podman volume: in use" || len(got) != 3 {
		t.Errorf("2 つ目: %v %q", err, got)
	}
	got, err = run(`[ "$1" = rm ] && exit 1`)
	if err == nil || len(got) != 1 {
		t.Errorf("3 つ目: %v %q", err, got)
	}
	got, err = run(`[ "$1" = volume ] && [ "$2" = ls ] && exit 1`)
	if err != nil || len(got) != 2 {
		t.Errorf("4 つ目: %v %q", err, got)
	}
}

// --- DooD（FEAT-0009） ---

const podmanSocketInfo = `info --format {{.Host.RemoteSocket.Path}}	{{.Host.RemoteSocket.Exists}}`

// AC-0009-04（単体で確かめられる部分）: podman の API のソケットが無いときのエラー（rootless・rootful で案内が違う）。
func TestAC_0009_04_PodmanSocketMissing(t *testing.T) {
	for _, rootless := range []bool{true, false} {
		bin := fakeEngine(t, t.TempDir(), "podman", `[ "$*" = "`+podmanSocketInfo+`" ] && printf 'unix:///run/user/1000/podman/podman.sock\tfalse'`)
		e, _ := linuxEngine(t, bin, domain.Podman, rootless)
		_, err := e.DetectDood(me, "localhost/koya/base:latest", env(nil))
		t.Logf("実際: rootless=%v のエラー=%v", rootless, err)
		cmd := "systemctl --user enable --now podman.socket"
		if !rootless {
			cmd = "sudo systemctl enable --now podman.socket"
		}
		if err == nil || err.Error() != "podman の API のソケット（/run/user/1000/podman/podman.sock）がありません。"+cmd+" で有効にしてください" {
			t.Errorf("rootless=%v: %v", rootless, err)
		}
	}
}

// AC-0009-05（単体で確かめられる部分）: info の失敗・出力の読み方。
func TestAC_0009_05_PodmanSocketErrors(t *testing.T) {
	cases := []struct{ body, want string }{
		{`echo boom >&2; exit 125`, "podman の API のソケットの場所を調べられません: podman info: boom"},
		{`printf '\ttrue\n'`, "podman の API のソケット（true）がありません。systemctl --user enable --now podman.socket で有効にしてください"},
		{`printf 'unix://\ttrue'`, "podman の API のソケットの場所が分かりません"},
	}
	for i, c := range cases {
		bin := fakeEngine(t, t.TempDir(), "podman", `[ "$*" = "`+podmanSocketInfo+`" ] && { `+c.body+`; }`)
		e, _ := linuxEngine(t, bin, domain.Podman, true)
		_, errDood := e.DetectDood(me, "img", env(nil))
		t.Logf("実際: (%c) エラー=%v", 'a'+i, errDood)
		if err := errDood; err == nil || err.Error() != c.want {
			t.Errorf("(%c) %v", 'a'+i, err)
		}
	}
}

// AC-0009-07（単体で確かめられる部分）: docker のつなぎ先（DOCKER_HOST、context inspect）。案内の表示は隔離環境（あとの段）。
func TestAC_0009_07_DockerSocket(t *testing.T) {
	run := func(body string, getenv func(string) string) (*domain.DoodResult, []string) {
		bin := fakeEngine(t, t.TempDir(), "docker", body+"\n"+`[ "$1" = run ] && echo 988`)
		e, _ := linuxEngine(t, bin, domain.Docker, false)
		d, err := e.DetectDood(me, "localhost/koya/base:latest", getenv)
		t.Logf("実際: エラー=%v", err)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("実際: ソケット=%s つなぐ先=%s", actualQ(d.Socket), actualQ(d.Target()))
		t.Logf("実際: エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
		return d, joinedCalls(t, bin)
	}
	d, c := run("", env(map[string]string{"DOCKER_HOST": "  unix:///srv/docker.sock  "}))
	if d.Socket != "/srv/docker.sock" || d.Target() != "/var/run/docker.sock" || strings.Contains(strings.Join(c, "\n"), "context") {
		t.Errorf("1 つ目: %+v %q", d, c)
	}
	d, _ = run(`[ "$1" = context ] && echo unix:///run/user/1000/docker.sock`, env(nil))
	if d.Socket != "/run/user/1000/docker.sock" {
		t.Errorf("2 つ目: %+v", d)
	}
	d, _ = run(`[ "$1" = context ] && exit 1`, env(nil))
	if d.Socket != "/var/run/docker.sock" {
		t.Errorf("3 つ目: %+v", d)
	}
}

// AC-0009-08（単体で確かめられる部分）: rootful の docker で所有グループを調べ、DooD の引数に --group-add を付ける。
func TestAC_0009_08_DockerSocketGroup(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "docker", `[ "$1" = context ] && echo unix:///run/user/1000/docker.sock
[ "$1" = run ] && echo 988`)
	e, _ := linuxEngine(t, bin, domain.Docker, false)
	d, err := e.DetectDood(me, "localhost/koya/base:latest", env(nil))
	if d != nil {
		t.Logf("実際: エラー=%v 警告=%s", err, actualQ(d.Warning))
	} else {
		t.Logf("実際: 結果=nil エラー=%v", err)
	}
	if err != nil || d.Warning != "" {
		t.Fatalf("%v %q", err, d.Warning)
	}
	c := joinedCalls(t, bin)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(c))
	t.Logf("実際: DooD の引数=%s", actualQ(d.Args()))
	if c[len(c)-1] != "run --rm --security-opt label=disable -v /run/user/1000/docker.sock:/koya-probe.sock --entrypoint stat localhost/koya/base:latest -c %g /koya-probe.sock" {
		t.Errorf("調べる run: %q", c)
	}
	if got := strings.Join(d.Args(), " "); got != "-v /run/user/1000/docker.sock:/var/run/docker.sock -e DOCKER_HOST=unix:///var/run/docker.sock --group-add 988 --security-opt label=disable" {
		t.Errorf("引数: %s", got)
	}
}

// AC-0009-09（単体で確かめられる部分）: 所有グループを調べられないときの警告（「koya: 警告: 」の表示は隔離環境）。
func TestAC_0009_09_SocketGroupWarning(t *testing.T) {
	cases := []struct{ body, warn string }{
		{`echo 'no such image' >&2; exit 125`, "ソケット /run/user/1000/docker.sock の所有グループを調べられませんでした（docker run: no such image）。コンテナ内では sudo が必要になるかもしれません"},
		{`echo abc`, `ソケット /run/user/1000/docker.sock の所有グループを調べられませんでした（strconv.Atoi: parsing "abc": invalid syntax）。コンテナ内では sudo が必要になるかもしれません`},
		{`echo -5`, ""},
	}
	for i, c := range cases {
		bin := fakeEngine(t, t.TempDir(), "docker", `[ "$1" = context ] && echo unix:///run/user/1000/docker.sock
[ "$1" = run ] && { `+c.body+`; }`)
		e, _ := linuxEngine(t, bin, domain.Docker, false)
		d, err := e.DetectDood(me, "localhost/koya/base:latest", env(nil))
		if d != nil {
			t.Logf("実際: (%c) エラー=%v 警告=%s DooD の引数=%s", 'a'+i, err, actualQ(d.Warning), actualQ(d.Args()))
		} else {
			t.Logf("実際: (%c) 結果=nil エラー=%v", 'a'+i, err)
		}
		if err != nil || d.Warning != c.warn || strings.Contains(strings.Join(d.Args(), " "), "--group-add") {
			t.Errorf("(%c) %v %q %q", 'a'+i, err, d.Warning, d.Args())
		}
	}
}

// AC-0009-10（単体で確かめられる部分）: rootless の docker は調べない。rootful の podman は調べて GID 0 も付ける。
func TestAC_0009_10_SocketGroupNeeded(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "docker", `[ "$1" = run ] && echo 988`)
	e, _ := linuxEngine(t, bin, domain.Docker, true)
	d, err := e.DetectDood(me, "localhost/koya/base:latest", env(map[string]string{"DOCKER_HOST": "unix:///run/user/1000/docker.sock"}))
	t.Logf("実際: docker のエラー=%v 結果=%+v", err, d)
	t.Logf("実際: docker に渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if err != nil || strings.Contains(strings.Join(joinedCalls(t, bin), "\n"), "--entrypoint stat") || d.GID >= 0 {
		t.Errorf("docker: %v %+v", err, d)
	}
	bin = fakeEngine(t, t.TempDir(), "podman", `[ "$*" = "`+podmanSocketInfo+`" ] && printf 'unix:///run/user/1000/podman/podman.sock\ttrue'
[ "$1" = run ] && echo 0`)
	e, _ = linuxEngine(t, bin, domain.Podman, false)
	d, err = e.DetectDood(me, "localhost/koya/base:latest", env(nil))
	t.Logf("実際: podman のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: podman の DooD の引数=%s", actualQ(d.Args()))
	if got := strings.Join(d.Args(), " "); got != "-v /run/user/1000/podman/podman.sock:/run/podman/podman.sock -e DOCKER_HOST=unix:///run/podman/podman.sock -e CONTAINER_HOST=unix:///run/podman/podman.sock --group-add 0 --security-opt label=disable" {
		t.Errorf("podman: %s", got)
	}
}

// AC-0009-20（単体で確かめられる部分）: macOS の koya では DOCKER_HOST も context inspect も見ない。
func TestAC_0009_20_DockerSocketOnMac(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "docker", "")
	e, _ := linuxEngine(t, bin, domain.Docker, true)
	e.GOOS = "darwin"
	d, err := e.DetectDood(me, "img", env(map[string]string{"DOCKER_HOST": "unix:///Users/me/.docker/run/docker.sock"}))
	if d != nil {
		t.Logf("実際: エラー=%v ソケット=%s つなぐ先=%s", err, actualQ(d.Socket), actualQ(d.Target()))
	} else {
		t.Logf("実際: 結果=nil エラー=%v", err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if err != nil || d.Socket != "/var/run/docker.sock" || d.Target() != "/var/run/docker.sock" || len(calls(t, bin)) != 0 {
		t.Errorf("%v %+v %q", err, d, joinedCalls(t, bin))
	}
}

const sixDefaults = `      --address string   containerd address (default "/run/containerd/containerd.sock")
  -n, --namespace string   ns (default "default")
      --snapshotter string   s (default "overlayfs")
      --data-root string   d (default "/var/lib/nerdctl")
      --cni-path string   c (default "CNIPATH")
      --cni-netconfpath string   n (default "/etc/cni/net.d")`

const pluginsA = `{"plugins":[{"type":"io.containerd.snapshotter.v1","id":"overlayfs","exports":{"root":"/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs"}}]}`

func nerdctlBody(cniPath, extra string) string {
	return extra + "\n" + `case "$1 $2" in
"--help ") cat <<'EOF'
` + strings.Replace(sixDefaults, "CNIPATH", cniPath, 1) + `
EOF
;;
"info --mode") echo '` + pluginsA + `' ;;
"create --net") echo abc123 ;;
"inspect --mode") echo '{"createRuntime":[{"path":"/usr/bin/nerdctl"}]}' ;;
esac`
}

// AC-0009-11（単体で確かめられる部分）: nerdctl の DooD のエラー（rootless・既定値が無い・ソケットでない・--help の失敗）。
func TestAC_0009_11_NerdctlErrors(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "nerdctl", "")
	e, _ := linuxEngine(t, bin, domain.Nerdctl, true)
	_, errA := e.DetectDood(me, "img", env(nil))
	t.Logf("実際: (a) エラー=%v", errA)
	t.Logf("実際: (a) エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if err := errA; err == nil || err.Error() != "--dood は rootless の nerdctl では使えません" || len(calls(t, bin)) != 0 {
		t.Errorf("(a) %v", err)
	}
	five := strings.Join(strings.Split(sixDefaults, "\n")[:5], "\n")
	bin = fakeEngine(t, t.TempDir(), "nerdctl", "[ \"$1\" = --help ] && cat <<'EOF'\n"+strings.Replace(five, "CNIPATH", "/opt/cni/bin", 1)+"\nEOF")
	e, _ = linuxEngine(t, bin, domain.Nerdctl, false)
	_, errB := e.DetectDood(me, "img", env(nil))
	t.Logf("実際: (b) エラー=%v", errB)
	if err := errB; err == nil || err.Error() != "nerdctl の --cni-netconfpath の値が分かりません（nerdctl --help に既定値がありません）" {
		t.Errorf("(b) %v", err)
	}
	tcp := strings.Replace(strings.Replace(sixDefaults, "CNIPATH", "/opt/cni/bin", 1), `(default "/run/containerd/containerd.sock")`, `(default "tcp://10.0.0.1:1234")`, 1)
	bin = fakeEngine(t, t.TempDir(), "nerdctl", "[ \"$1\" = --help ] && cat <<'EOF'\n"+tcp+"\nEOF")
	e, _ = linuxEngine(t, bin, domain.Nerdctl, false)
	_, errC := e.DetectDood(me, "img", env(nil))
	t.Logf("実際: (c) エラー=%v", errC)
	t.Logf("実際: (c) エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if err := errC; err == nil || err.Error() != "--dood はソケットでつなぐ containerd でだけ使えます（今のつなぎ先: tcp://10.0.0.1:1234）" || len(calls(t, bin)) != 1 {
		t.Errorf("(c) %v", err)
	}
	bin = fakeEngine(t, t.TempDir(), "nerdctl", `[ "$1" = --help ] && { echo bad >&2; exit 1; }`)
	e, _ = linuxEngine(t, bin, domain.Nerdctl, false)
	_, errD := e.DetectDood(me, "img", env(nil))
	t.Logf("実際: (d) エラー=%v", errD)
	if err := errD; err == nil || err.Error() != "nerdctl の設定を調べられません: nerdctl --help: bad" {
		t.Errorf("(d) %v", err)
	}
}

// AC-0009-15: フックの設定を読めないときは、rm -f をしてエラー。
func TestAC_0009_15_NerdctlInspectFails(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "nerdctl", nerdctlBody("/opt/cni/bin", `[ "$1 $2" = "inspect --mode" ] && { echo gone >&2; exit 1; }`))
	e, _ := linuxEngine(t, bin, domain.Nerdctl, false)
	_, err := e.DetectDood(me, "localhost/koya/base:latest", env(nil))
	c := joinedCalls(t, bin)
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(c))
	if err == nil || err.Error() != "nerdctl の本体の場所を調べられません: nerdctl inspect: gone" || c[len(c)-1] != "rm -f abc123" {
		t.Errorf("%v %q", err, c)
	}
}

// AC-0009-16（単体で確かめられる部分）: nerdctl の DooD の結果と引数。調べるコンテナは rm -f で消す。
func TestAC_0009_16_NerdctlDood(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "nerdctl", nerdctlBody("/opt/cni/bin", ""))
	e, _ := linuxEngine(t, bin, domain.Nerdctl, false)
	d, err := e.DetectDood(me, "localhost/koya/base:latest", env(nil))
	if d != nil {
		t.Logf("実際: エラー=%v 警告=%s ソケット=%s つなぐ先=%s", err, actualQ(d.Warning), actualQ(d.Socket), actualQ(d.Target()))
	} else {
		t.Logf("実際: 結果=nil エラー=%v", err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if err != nil || d.Warning != "" || d.Socket != "/run/containerd/containerd.sock" || d.Target() != "/run/containerd/containerd.sock" {
		t.Fatalf("%v %+v", err, d)
	}
	want := []string{"--help", "info --mode native --format {{json .Daemon.Plugins}}", "create --net none --entrypoint true localhost/koya/base:latest",
		"inspect --mode native --format {{json .Spec.hooks}} abc123", "rm -f abc123"}
	if c := joinedCalls(t, bin); !reflect.DeepEqual(c, want) {
		t.Errorf("呼び出し: %q", c)
	}
	s := simpleSpec()
	s.Dood = d
	got := strings.Join(domain.LinuxCreateArgs(s, e.Traits(me), "linux"), " ")
	t.Logf("実際: 作成の引数=%s", actualQ(got))
	if !strings.HasSuffix(got, "-v /run/containerd:/run/containerd -v /var/lib/containerd/io.containerd.snapshotter.v1.overlayfs:/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs -v /var/lib/nerdctl:/var/lib/nerdctl -v /etc/cni/net.d:/etc/cni/net.d -v /opt/cni/bin:/opt/cni/bin:ro -v /usr/bin/nerdctl:/usr/bin/nerdctl:ro --privileged -e CONTAINERD_ADDRESS=/run/containerd/containerd.sock -e CONTAINERD_NAMESPACE=default -e CONTAINERD_SNAPSHOTTER=overlayfs -e CNI_PATH=/opt/cni/bin -e NETCONFPATH=/etc/cni/net.d") {
		t.Errorf("作成の引数: %s", got)
	}
}

// AC-0009-17（単体で確かめられる部分）: スクリプトを置く exec と、その失敗の文（「koya: 警告: 」の表示は隔離環境）。
func TestAC_0009_17_SetupNerdctl(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "nerdctl", nerdctlBody("/opt/it's/bin", ""))
	e, _ := linuxEngine(t, bin, domain.Nerdctl, false)
	d, err := e.DetectDood(me, "localhost/koya/base:latest", env(nil))
	t.Logf("実際: DooD を調べたときのエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	errSetup := e.SetupNerdctl("C", d)
	t.Logf("実際: スクリプトを置くときのエラー=%v", errSetup)
	if err := errSetup; err != nil {
		t.Fatal(err)
	}
	c := calls(t, bin)
	last := c[len(c)-1]
	t.Logf("実際: 最後にエンジンに渡した引数=%s", actualQ(last))
	if strings.Join(last[:7], " ") != `exec -u 0 C sh -c mkdir -p "$(dirname "$2")" && printf '%s' "$1" > "$2" && chmod 0755 "$2"` ||
		last[7] != "koya-nerdctl" || !strings.Contains(last[8], `export CNI_PATH='/opt/it'\''s/bin'`) || last[9] != "/usr/local/bin/nerdctl" {
		t.Errorf("exec: %q", last)
	}
	bin = fakeEngine(t, t.TempDir(), "nerdctl", nerdctlBody("/opt/cni/bin", `[ "$1" = exec ] && { echo denied >&2; exit 1; }`))
	e, _ = linuxEngine(t, bin, domain.Nerdctl, false)
	d, _ = e.DetectDood(me, "localhost/koya/base:latest", env(nil))
	errFail := e.SetupNerdctl("C", d)
	t.Logf("実際: exec が失敗したときのエラー=%v", errFail)
	if err := errFail; err == nil || err.Error() != "コンテナに nerdctl のスクリプトを置けませんでした: nerdctl exec: denied" {
		t.Errorf("失敗: %v", err)
	}
	d.Nerdctl.Binary = "/usr/local/bin/nerdctl"
	n := len(calls(t, bin))
	errLocal := e.SetupNerdctl("C", d)
	t.Logf("実際: 本体が /usr/local/bin/nerdctl のときのエラー=%v 呼び出しの数=%d→%d", errLocal, n, len(calls(t, bin)))
	if err := errLocal; err != nil || len(calls(t, bin)) != n {
		t.Errorf("本体が /usr/local/bin/nerdctl なら exec を出さないはずです")
	}
}

// AC-0009-18（単体で確かめられる部分）: nerdctl では iptables を確かめる（クライアントは確かめない）。案内の表示は隔離環境。
func TestAC_0009_18_CheckIptables(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "nerdctl", `[ "$*" = "exec C sh -c command -v iptables" ] && exit 1`)
	e, _ := linuxEngine(t, bin, domain.Nerdctl, false)
	d := &domain.DoodResult{Kind: domain.Nerdctl}
	e.CheckDoodCommand("C", d)
	t.Logf("実際: 確かめたか=%v コマンドの有無=%v パッケージ=%s", d.Checked, d.HasCommand, actualQ(d.Package()))
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if !d.Checked || d.HasCommand || d.Package() != "iptables-nft" {
		t.Errorf("%+v", d)
	}
	if c := joinedCalls(t, bin); !reflect.DeepEqual(c, []string{"exec C sh -c command -v iptables"}) {
		t.Errorf("%q", c)
	}
}

// AC-0009-21: 調べるコンテナを作れない・ID が分からないときは、rm -f も inspect も出さない。
func TestAC_0009_21_NerdctlProbeFails(t *testing.T) {
	cases := []struct{ body, want string }{
		{`echo 'no image' >&2; exit 1`, "nerdctl の本体の場所を調べるコンテナを作れません: nerdctl create: no image"},
		{`printf ' \n'; exit 0`, "nerdctl の本体の場所を調べるコンテナの ID が分かりません"},
	}
	for i, c := range cases {
		bin := fakeEngine(t, t.TempDir(), "nerdctl", nerdctlBody("/opt/cni/bin", `[ "$1" = create ] && { `+c.body+`; }`))
		e, _ := linuxEngine(t, bin, domain.Nerdctl, false)
		_, err := e.DetectDood(me, "localhost/koya/base:latest", env(nil))
		all := strings.Join(joinedCalls(t, bin), "\n")
		t.Logf("実際: (%c) エラー=%v", 'a'+i, err)
		t.Logf("実際: (%c) エンジンに渡した引数=%s", 'a'+i, actualQ(joinedCalls(t, bin)))
		if err == nil || err.Error() != c.want || strings.Contains(all, "rm -f") || strings.Contains(all, "inspect") {
			t.Errorf("(%c) %v %q", 'a'+i, err, all)
		}
	}
}

// AC-0009-22: プラグインの情報を調べられないときは、調べるコンテナを作らない。
func TestAC_0009_22_NerdctlPluginsFail(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "nerdctl", nerdctlBody("/opt/cni/bin", `[ "$1" = info ] && { echo 'no plugins' >&2; exit 1; }`))
	e, _ := linuxEngine(t, bin, domain.Nerdctl, false)
	_, err := e.DetectDood(me, "localhost/koya/base:latest", env(nil))
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(joinedCalls(t, bin)))
	if err == nil || err.Error() != "containerd のプラグインの情報を調べられません: nerdctl info: no plugins" || strings.Contains(strings.Join(joinedCalls(t, bin), "\n"), "create") {
		t.Errorf("%v", err)
	}
}

// --- Windows 以外で動く koya（INV-0315） ---

// AC-0007-18・AC-0011-03（単体で確かめられる部分）: Linux の koya では、--win のエンジンを求めるとエラー。
// 入れも起動もしない経路はサービスの状態を問い合わせる段で、使える状態にする経路と koya win uninstall はビルド番号を取る段で失敗する。
// 各サブコマンドの全体（偽の podman に何も出さないこと）は cmd/koya で確かめる。
func TestAC_0011_03_NotWindows(t *testing.T) {
	d := NewDaemonService()
	want := "--win（Windows コンテナ）は Windows 版の koya でだけ使えます（WSL の中の koya からは使えません）"
	_, errAttach := d.Attach()
	t.Logf("実際: Attach のエラー=%v", errAttach)
	if err := errAttach; err == nil || err.Error() != want {
		t.Errorf("Attach: %v", err)
	}
	base := func() (domain.WindowsBase, error) { _, err := d.HostBuild(); return domain.WindowsBase{}, err }
	_, errEnsure := d.Ensure(base)
	t.Logf("実際: Ensure のエラー=%v", errEnsure)
	if err := errEnsure; err == nil || err.Error() != want {
		t.Errorf("Ensure: %v", err)
	}
	errUninstall := d.RequestUninstall()
	t.Logf("実際: RequestUninstall のエラー=%v", errUninstall)
	if err := errUninstall; err == nil || err.Error() != want {
		t.Errorf("RequestUninstall: %v", err)
	}
}

// AC-0011-05（単体で確かめられる部分）: Linux の koya では、_install・_start・_uninstall は「管理者として実行してください」。
func TestAC_0011_05_NotAdminOnLinux(t *testing.T) {
	d := NewDaemonService()
	for name, err := range map[string]error{"_install": d.Install("u"), "_start": d.Start(), "_uninstall": d.Uninstall()} {
		t.Logf("実際: %s のエラー=%v", name, err)
		if err == nil || err.Error() != "管理者として実行してください" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// AC-0011-06（単体で確かめられる部分）: Linux の koya の koya win status の 2 行。
func TestAC_0011_06_StatusOnLinux(t *testing.T) {
	got := NewDaemonService().Status(func(int) (domain.WindowsBase, error) { return domain.WindowsBase{}, nil })
	t.Logf("実際: 標準出力=%s", actualQ(got))
	want := "Docker の版（固定）: 29.9.3\nホスト: --win（Windows コンテナ）は Windows 版の koya でだけ使えます（WSL の中の koya からは使えません）\n"
	if got != want {
		t.Errorf("%q", got)
	}
}
