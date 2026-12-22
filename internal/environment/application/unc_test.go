//go:build !windows

package application

import (
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
	"github.com/perorin0418/koya/internal/environment/infrastructure"
	profapp "github.com/perorin0418/koya/internal/profile/application"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

// 共有フォルダーの受入基準（FEAT-0010）のうち、隔離環境の分。Windows の koya を、Linux の機械のプロセスの中で動かす。

type uncHarness struct {
	*harness
	lookups   []string
	passwords int
	password  func() (string, error)
}

func newUncHarness(t *testing.T, wd string) *uncHarness {
	h, _ := windowsHarness(t, wd)
	u := &uncHarness{harness: h, password: func() (string, error) { return "s3cret", nil }}
	h.env["USERNAME"], h.env["USERDOMAIN"], h.env["COMPUTERNAME"] = "taro", "CORP", "PC01"
	h.svc.StdinTTY = func() bool { return true }
	h.svc.LookupIP = func(host string) ([]net.IP, error) {
		u.lookups = append(u.lookups, host)
		switch host {
		case "fs01":
			return []net.IP{net.ParseIP("10.0.0.5")}, nil
		case "fs02":
			return []net.IP{net.ParseIP("10.0.0.6")}, nil
		}
		return nil, errors.New("no such host")
	}
	h.svc.ReadPassword = func() (string, error) { u.passwords++; return u.password() }
	return u
}

// volumeOpts は volume create の o= の値を、作った順に返す。
func (h *harness) volumeOpts() []string {
	var out []string
	for _, c := range h.fe.find("volume", "create") {
		for _, a := range c {
			if strings.HasPrefix(a, "o=") {
				out = append(out, a)
			}
		}
	}
	return out
}

// winTargetEngine は --win の Windows コンテナ用のエンジン（偽物）を差す。
func winTargetEngine(h *harness) *fakeEngine {
	return winTargetEngineFor(h, profdomain.WindowsBase{Tag: "ltsc2022", Isolation: "process"}, true)
}

// winTargetEngineFor は、ベースイメージを選べる winTargetEngine。built が偽なら、イメージはまだ無い（image inspect が失敗する）。
func winTargetEngineFor(h *harness, base profdomain.WindowsBase, built bool) *fakeEngine {
	e, fe := winEngine()
	fe.handle = func(args []string) (reply, bool) {
		switch {
		case args[0] == "image" && !built:
			return reply{code: 1, stderr: "no such image"}, true
		case len(args) == 5 && args[0] == "image" && args[3] == `{{index .Config.Labels "koya.hash"}}`:
			hs, _ := profapp.NewStore(profdomain.WindowsSettings(base), "").Hash(strings.TrimSuffix(strings.TrimPrefix(args[4], "localhost/koya/"), ":latest"))
			return reply{out: string(hs) + "\n"}, true
		case args[0] == "container":
			return reply{code: 1}, true
		}
		return reply{}, true
	}
	h.svc.WindowsBase = func() (profdomain.WindowsBase, error) { return base, nil }
	h.svc.EnsureWindowsEngine = func(b func() (engdomain.WindowsBase, error)) (*engapp.Engine, error) {
		if _, err := b(); err != nil {
			return nil, err
		}
		return e, nil
	}
	return fe
}

func TestAC_0010_03_NotConnectedAsShare(t *testing.T) {
	h := newUncHarness(t, `C:\work\proj`)
	o := noGPU(opts("base", "true"))
	o.Volumes = []string{`\\wsl$\Ubuntu\home:/h`}
	h.mustRun(o)
	logActual(t, "名前解決したサーバー", h.lookups)
	logActual(t, "パスワードをたずねた回数", h.passwords)
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if len(h.lookups) != 0 || h.passwords != 0 || h.fe.has("volume") || !contains(h.fe.runArgs(), "-v", `\\wsl$\Ubuntu\home:/h`) {
		t.Fatal(h.fe.joined())
	}
	h = newUncHarness(t, `C:\work\proj`)
	fe := winTargetEngine(h.harness)
	o = opts("base", "true")
	o.Win, o.Volumes = true, []string{`\\fs01\share:C:\s`}
	h.mustRun(o)
	run := fe.find("-H", "npipe:////./pipe/koya_docker", "run")
	logActual(t, "名前解決したサーバー", h.lookups)
	logActual(t, "パスワードをたずねた回数", h.passwords)
	logActual(t, "エンジンの呼び出し", fe.joined())
	if len(h.lookups) != 0 || h.passwords != 0 || len(fe.find("-H", "npipe:////./pipe/koya_docker", "volume")) != 0 || len(run) != 1 || !contains(run[0], "-v", `\\fs01\share:C:\s`) {
		t.Fatal(fe.joined())
	}
}

func TestAC_0010_06_Account(t *testing.T) {
	h := newUncHarness(t, `\\10.0.0.5\share\proj`)
	h.env["USERNAME"] = ""
	expectErr(t, h.run(noGPU(opts("base", "true"))), "ユーザー名が分かりません（環境変数 USERNAME がありません）")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("volume create") {
		t.Fatal(h.fe.joined())
	}
	h = newUncHarness(t, `\\10.0.0.5\share\proj`)
	h.env["USERNAME"] = ""
	h.existing("base", "running", h.hashOf("base"), "")
	h.mustRun(noGPU(opts("base", "true")))
	logActual(t, "パスワードをたずねた回数", h.passwords)
	if h.passwords != 0 {
		t.Fatal("パスワードをたずねた")
	}
	h = newUncHarness(t, `\\10.0.0.5\share\proj`)
	h.env["USERDOMAIN"] = "pc01"
	h.mustRun(noGPU(opts("base", "true")))
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "ボリュームの o=", h.volumeOpts())
	if !strings.Contains(h.stderr.String(), `koya: \\10.0.0.5\share につなぐ taro のパスワード: `+"\n") || strings.Contains(strings.Join(h.volumeOpts(), " "), "domain=") {
		t.Fatal(h.stderr.String(), h.volumeOpts())
	}
}

func TestAC_0010_07_LookupBeforeStdinCheck(t *testing.T) {
	h := newUncHarness(t, `\\no-such-host.invalid\share\proj`)
	h.svc.StdinTTY = func() bool { return false }
	err := h.run(noGPU(opts("base", "true")))
	logActual(t, "エラー", err)
	if err == nil || !strings.HasPrefix(err.Error(), "サーバー no-such-host.invalid の IP アドレスが分かりません: ") {
		t.Fatal(err)
	}
}

func TestAC_0010_08_NeedsTerminal(t *testing.T) {
	h := newUncHarness(t, `\\10.0.0.5\share\proj`)
	h.svc.StdinTTY = func() bool { return false }
	expectErr(t, h.run(noGPU(opts("base", "true"))), "ネットワーク上のパスでは、コンテナを作るときにパスワードをたずねます。端末から実行してください")
	logActual(t, "パスワードをたずねた回数", h.passwords)
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.passwords != 0 || strings.Contains(h.stderr.String(), "パスワード:") || h.fe.has("volume create") {
		t.Fatal(h.stderr.String())
	}
}

func TestAC_0010_09_PasswordOnce(t *testing.T) {
	prompt := `koya: \\10.0.0.5\share・\\10.0.0.6\pub につなぐ CORP\taro のパスワード: ` + "\n"
	for _, c := range []struct {
		pw   func() (string, error)
		want string
	}{
		{func() (string, error) { return "s3cret", nil }, ""},
		{func() (string, error) { return "", nil }, "パスワードが空です"},
		{func() (string, error) { return "", io.EOF }, "パスワードを読めません: EOF"},
	} {
		h := newUncHarness(t, `\\10.0.0.5\share\proj`)
		h.password = c.pw
		o := noGPU(opts("base", "true"))
		o.Volumes = []string{`\\10.0.0.5\share\data:/d`, `\\10.0.0.6\pub:/p`}
		err := h.run(o)
		logActual(t, "パスワードをたずねた回数", h.passwords)
		logActual(t, "標準エラー", h.stderr.String())
		if h.passwords != 1 || !strings.HasPrefix(h.stderr.String(), prompt) {
			t.Fatal(h.passwords, h.stderr.String())
		}
		if c.want != "" {
			expectErr(t, err, c.want)
			logActual(t, "エンジンの呼び出し", h.fe.joined())
			if h.fe.has("volume create") {
				t.Fatal(h.fe.joined())
			}
			continue
		}
		logActual(t, "エラー", err)
		if err != nil {
			t.Fatal(err)
		}
		vo := h.volumeOpts()
		logActual(t, "ボリュームの o=", vo)
		if len(vo) != 3 {
			t.Fatal(vo)
		}
		for _, o := range vo {
			if !strings.HasSuffix(o, "password=s3cret") {
				t.Fatal(vo)
			}
		}
	}
}

func TestAC_0010_12_VolumeCreateFailure(t *testing.T) {
	setup := func(fail int) *uncHarness {
		h := newUncHarness(t, `\\fs01\share\proj`)
		n := h.name("base")
		h.onPrefix("volume ls -q --filter name="+n+"-unc", reply{out: n + "-unc\n" + n + "-unc-2\n"})
		i := 0
		h.on(func(args []string) (reply, bool) {
			if args[0] == "volume" && args[1] == "create" {
				i++
				if i == fail {
					return reply{stderr: "mount error", code: 1}, true
				}
			}
			return reply{}, false
		})
		return h
	}
	o := noGPU(opts("base", "true"))
	o.Volumes = []string{`C:\src:/src`, `\\fs02\pub\a:/a:ro,z`}
	o.ReadOnly = true
	h := setup(2)
	n := h.name("base")
	expectErr(t, h.run(o), `ネットワーク上のパス \\fs02\pub のボリュームを作れません: docker.exe volume: mount error`)
	j := h.fe.joined()
	eqs(t, j[len(j)-3:], []string{"volume ls -q --filter name=" + n + "-unc", "volume rm -f " + n + "-unc", "volume rm -f " + n + "-unc-2"})
	logActual(t, "エンジンの呼び出し", j)
	if len(h.fe.find("rm")) != 0 || h.fe.runArgs() != nil {
		t.Fatal(j)
	}
	h = setup(1)
	expectErr(t, h.run(o), `ネットワーク上のパス \\fs01\share のボリュームを作れません: docker.exe volume: mount error`)
	j = h.fe.joined()
	logActual(t, "エンジンの呼び出し", j)
	if !strings.HasPrefix(j[len(j)-1], "volume create") || h.fe.runArgs() != nil {
		t.Fatal(j)
	}
}

func TestAC_0010_16_RemoveAlsoListsVolumes(t *testing.T) {
	h := newHarness(t)
	h.mustRun(rm(noGPU(opts("base", "true"))))
	n := h.oneshot("base")
	j := h.fe.joined()
	eqs(t, j[len(j)-2:], []string{"rm -f " + n, "volume ls -q --filter name=" + n + "-unc"})
	h = newHarness(t)
	h.onArg("koya-setup", reply{code: 1})
	err := h.run(noGPU(opts("base", "true")))
	logActual(t, "エラー", err)
	if err == nil {
		t.Fatal("エラーにならない")
	}
	j = h.fe.joined()
	eqs(t, j[len(j)-2:], []string{"rm -f " + h.name("base"), "volume ls -q --filter name=" + h.name("base") + "-unc"})
}

func TestAC_0010_18_CarriageReturnOnlyIsEmpty(t *testing.T) {
	h := newUncHarness(t, `\\10.0.0.5\share\proj`)
	h.svc.ReadPassword = func() (string, error) { return infrastructure.ReadPasswordLine(strings.NewReader("\r"), nil) }
	expectErr(t, h.run(noGPU(opts("base", "true"))), "パスワードが空です")
}

func TestAC_0010_19_LookupErrorsBeforeTerminal(t *testing.T) {
	for _, c := range []struct {
		lookup func(string) ([]net.IP, error)
		check  func(error) bool
	}{
		{func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("fe80::1"), net.ParseIP("::1")}, nil },
			func(err error) bool {
				return err != nil && err.Error() == "サーバー fs01 の IPv4 アドレスが分かりません"
			}},
		{func(string) ([]net.IP, error) { return nil, errors.New("no such host") },
			func(err error) bool {
				return err != nil && strings.HasPrefix(err.Error(), "サーバー fs01 の IP アドレスが分かりません: ") && strings.Contains(err.Error(), "no such host")
			}},
	} {
		h := newUncHarness(t, `\\fs01\share\proj`)
		h.svc.StdinTTY = func() bool { return false }
		h.svc.LookupIP = c.lookup
		err := h.run(noGPU(opts("base", "true")))
		logActual(t, "エラー", err)
		logActual(t, "パスワードをたずねた回数", h.passwords)
		if !c.check(err) || h.passwords != 0 {
			t.Fatal(err)
		}
	}
}

func TestAC_0010_20_LinuxDoesNotHandleShares(t *testing.T) {
	h := newHarness(t)
	h.svc.ReadPassword = func() (string, error) { t.Fatal("パスワードをたずねた"); return "", nil }
	o := noGPU(opts("base", "true"))
	o.Volumes = []string{"//fs01/share:/x"}
	h.mustRun(o)
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if h.fe.has("volume create") || !contains(h.fe.runArgs(), "-v", "//fs01/share:/x") {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0010_21_LookupPerMount(t *testing.T) {
	h := newUncHarness(t, `\\fs01\share\proj`)
	o := noGPU(opts("base", "true"))
	o.Volumes = []string{`\\fs01\share\data:/d`, `\\fs01\other:/o`}
	h.mustRun(o)
	eqs(t, h.lookups, []string{"fs01", "fs01", "fs01"})
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.Contains(h.stderr.String(), `koya: \\fs01\share・\\fs01\other につなぐ CORP\taro のパスワード: `) {
		t.Fatal(h.stderr.String())
	}
	vo := h.volumeOpts()
	logActual(t, "ボリュームの o=", vo)
	if len(vo) != 3 {
		t.Fatal(vo)
	}
	for _, o := range vo {
		if !strings.HasPrefix(o, "o=addr=10.0.0.5,") {
			t.Fatal(vo)
		}
	}
}

// AC-0004-32 の表示を、koya run の手順で確かめる（共有フォルダーの -v の番号は、すべての -v の中の番号）。
func TestAC_0004_32_CreationLinesInRun(t *testing.T) {
	h := newUncHarness(t, `\\fs01\share\proj`)
	o := noPkg(noGPU(opts("base", "true")))
	o.Volumes = []string{`C:\x:/x`, `\\fs02\data:/data`}
	h.mustRun(o)
	// 名前は Windows の規則で取ったディレクトリ名（proj）から決まる。
	const c = "koya-base-proj-41458fcd"
	logActual(t, "コンテナ名", h.name("base"))
	if h.name("base") != c {
		t.Fatalf("名前: %s", h.name("base"))
	}
	want := strings.Join(domain.CreationLines(domain.ContainerName(c), "", "", "", &domain.UncMount{Target: "/unc/fs01/share/proj", Addr: "10.0.0.5"},
		[]*domain.UncMount{nil, {UNC: domain.UNC{Server: "fs02", Share: "data"}, Index: 2, Target: "/data", Addr: "10.0.0.6"}}), "\n")
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.Contains(h.stderr.String(), want+"\n") {
		t.Fatal(h.stderr.String())
	}
}

// uncCreateRun は AC-0010-11・AC-0010-13 の条件で koya run を動かす（作業ディレクトリ \\fs01\share\proj、-v C:\src:/src と \\fs02\pub\a:/a:ro,z、--ro、
// ユーザー u,1・ドメイン D・パスワード p,w）。rootless は偽の docker の info の答え（["name=rootless"] か []）。
func uncCreateRun(t *testing.T, rootless bool) *uncHarness {
	t.Helper()
	h := newUncHarness(t, `\\fs01\share\proj`)
	h.rootless = rootless
	h.env["USERNAME"], h.env["USERDOMAIN"] = "u,1", "D"
	h.password = func() (string, error) { return "p,w", nil }
	o := noGPU(opts("base", "true"))
	o.Volumes = []string{`C:\src:/src`, `\\fs02\pub\a:/a:ro,z`}
	o.ReadOnly = true
	h.mustRun(o)
	return h
}

// AC-0010-11: koya run の手順で、ボリュームを 2 つ作ってから作成の run を出す。o= の uid・gid は偽の docker の info の答えで決まる。
func TestAC_0010_11_UncVolumesBeforeRun(t *testing.T) {
	for _, rootless := range []bool{false, true} {
		h := uncCreateRun(t, rootless)
		logActual(t, "エンジンの呼び出し", h.fe.joined())
		if !h.fe.has("info --format {{json .SecurityOptions}}") {
			t.Fatalf("rootless=%v: info を出していません: %q", rootless, h.fe.joined())
		}
		const c = "koya-base-proj-41458fcd"
		ids := "uid=1000,gid=1000"
		if rootless {
			ids = "uid=0,gid=0"
		}
		want := [][]string{
			{"volume", "rm", "-f", c + "-unc"},
			{"volume", "create", "--driver", "local", "--label", "koya.managed=true", "--label", `koya.workdir=\\fs01\share\proj`, "--opt", "type=cifs", "--opt", "device=//10.0.0.5/share/proj", "--opt", "o=addr=10.0.0.5,username=u,,1,domain=D," + ids + ",vers=3.0,ro,password=p,,w", c + "-unc"},
			{"volume", "rm", "-f", c + "-unc-2"},
			{"volume", "create", "--driver", "local", "--label", "koya.managed=true", "--label", `koya.workdir=\\fs01\share\proj`, "--opt", "type=cifs", "--opt", "device=//10.0.0.6/pub/a", "--opt", "o=addr=10.0.0.6,username=u,,1,domain=D," + ids + ",vers=3.0,ro,password=p,,w", c + "-unc-2"},
		}
		i := -1
		for k, call := range h.fe.calls {
			if strings.Join(call, "\x00") == strings.Join(want[0], "\x00") {
				i = k
				break
			}
		}
		logActual(t, "ボリュームを消す呼び出しの位置", i)
		if i < 0 || i+len(want) >= len(h.fe.calls) {
			t.Fatalf("rootless=%v: %q", rootless, h.fe.joined())
		}
		for k, w := range want {
			eqs(t, h.fe.calls[i+k], w)
		}
		next := h.fe.calls[i+len(want)]
		logActual(t, "ボリュームの次の呼び出し", next)
		if next[0] != "run" {
			t.Errorf("rootless=%v: ボリュームのあとが作成の run ではありません: %q", rootless, next)
		}
	}
}

// AC-0010-13: koya run の手順で作った、共有フォルダーのボリュームを使う Linux コンテナの作成の run の引数。
func TestAC_0010_13_UncCreateArgsInRun(t *testing.T) {
	h := uncCreateRun(t, false)
	const c = "koya-base-proj-41458fcd"
	run := h.fe.runArgs()
	logActual(t, "エンジンに渡した引数", run)
	if !contains(run, "-v", c+"-unc:/unc/fs01/share/proj:ro", "-w", "/unc/fs01/share/proj") ||
		!contains(run, "-v", `C:\src:/src`, "-v", c+"-unc-2:/a:ro,z") ||
		!contains(run, "--label", `koya.workdir=\\fs01\share\proj`) {
		t.Fatalf("%q", run)
	}
	var opts []string
	for _, a := range run {
		if v, ok := strings.CutPrefix(a, "koya.opts="); ok {
			opts = strings.Split(v, ";")
		}
	}
	logActual(t, "koya.opts", opts)
	if !contains(opts, `v=C:\src:/src`) || !contains(opts, `v=\\fs02\pub\a:/a:ro,z`) {
		t.Errorf("koya.opts: %q", opts)
	}
}

// AC-0010-23-RUN-FAILURE: 共有フォルダーを使うとき、作成の run が失敗したら、コンテナとボリュームを消し、run のエラーで終わる
// （パスワードの入ったボリュームを残さない。environment の INV-0009 の (2)）。
func TestAC_0010_23_RunFailureOnShare(t *testing.T) {
	h := newUncHarness(t, `\\fs01\share\proj`)
	n := h.name("base")
	h.onPrefix("volume ls -q --filter name="+n+"-unc", reply{out: n + "-unc\n"})
	h.onPrefix("run --init", reply{stderr: "boom", code: 1})
	expectErr(t, h.run(noGPU(opts("base", "true"))), "docker.exe run: boom")
	j := h.fe.joined()
	logActual(t, "エンジンの呼び出し", j)
	eqs(t, j[len(j)-3:], []string{"rm -f " + n, "volume ls -q --filter name=" + n + "-unc", "volume rm -f " + n + "-unc"})
	if h.fe.has("exec") {
		t.Errorf("作れなかったのに exec が出た: %q", j)
	}
}
