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
	"github.com/perorin0418/koya/internal/environment/domain"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

// koya run の受入基準（FEAT-0004）。共通の前提は newHarness（AC-0004-01）。

func noGPU(o RunOptions) RunOptions { o.NoGPU = true; o.OptsGiven = true; return o }
func noPkg(o RunOptions) RunOptions { o.NoPkgCache = true; o.OptsGiven = true; return o }
func eqs(t *testing.T, got, want []string) {
	t.Helper()
	eqv(t, strings.Join(got, "\n"), strings.Join(want, "\n"))
}
func eqv(t *testing.T, got, want string) {
	t.Helper()
	t.Logf("実際: %s", actualText(got))
	if got != want {
		t.Fatalf("\n got:\n%s\n want:\n%s", got, want)
	}
}

func TestAC_0004_01_CommandAfterFirstDoubleDash(t *testing.T) {
	h := newHarness(t)
	h.mustRun(noGPU(opts("base", "echo", "--", "a")))
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, h.name("base"), "echo", "--", "a"})
}

func TestAC_0004_02_TwoProfiles(t *testing.T) {
	h := newHarness(t)
	o := opts("", "x", "y")
	o.Profiles = []string{"base", "web"}
	o.ReadOnly = true
	expectErr(t, h.run(o), "プロファイルは1つだけ指定できます（コマンドは -- の後ろに書きます）: base web")
	logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
	if len(h.fe.calls) != 0 {
		t.Fatal(h.fe.joined())
	}
}

// AC-0004-04 の 2 つ目（-ro=false は読み取り専用でない）。オプションの読み方は cmd/koya の検査。
func TestAC_0004_04_ReadOnlyFalse(t *testing.T) {
	h := newHarness(t)
	o := noPkg(noGPU(opts("base", "true")))
	h.mustRun(o)
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if !contains(h.fe.runArgs(), "-v", h.wd+":"+h.wd+":z") {
		t.Fatal(h.fe.runArgs())
	}
}

func TestAC_0004_05_ConflictsBeforeWorkDir(t *testing.T) {
	cases := []struct {
		f    domain.RunFlags
		want string
	}{
		{domain.RunFlags{Profiles: []string{"a", "b"}, Session: domain.SessionFlag{Enabled: true, Given: true}, NoSession: true}, "プロファイルは1つだけ指定できます（コマンドは -- の後ろに書きます）: a b"},
		{domain.RunFlags{Session: domain.SessionFlag{Enabled: true, Given: true}, NoSession: true, Home: true, NoHome: true}, "--session と --no-session は同時に指定できません"},
		{domain.RunFlags{Home: true, NoHome: true, GPU: true, NoGPU: true}, "--home と --no-home は同時に指定できません"},
		{domain.RunFlags{GPU: true, NoGPU: true, Win: true}, "--gpu と --no-gpu は同時に指定できません"},
		{domain.RunFlags{GPU: true, Win: true, Dood: true}, "--gpu は --win（Windows コンテナ）では使えません"},
		{domain.RunFlags{Dood: true, Win: true, PkgCache: true, NoPkgCache: true}, "--dood は --win（Windows コンテナ）では使えません"},
		{domain.RunFlags{PkgCache: true, NoPkgCache: true, Win: true}, "--pkg-cache と --no-pkg-cache は同時に指定できません"},
		{domain.RunFlags{PkgCache: true, Win: true, HomeScope: "x"}, "--pkg-cache は --win（Windows コンテナ）では使えません"},
		{domain.RunFlags{HomeScope: "x"}, "--home-scope は shared か project です"},
	}
	for _, c := range cases {
		h := newHarness(t)
		h.wd = "/"
		expectErr(t, h.run(RunOptions{RunFlags: c.f}), c.want)
		logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
		if len(h.fe.calls) != 0 {
			t.Fatal(h.fe.joined())
		}
	}
}

const rootErr = "/（ドライブやファイルシステムの最上位）はマウントできません。プロジェクトのディレクトリで実行してください"

func TestAC_0004_06_AllowedCombinations(t *testing.T) {
	for _, f := range []domain.RunFlags{{NoGPU: true, Win: true}, {NoPkgCache: true, Win: true, Home: true}, {NoHome: true}, {NoHome: true, Win: true}} {
		h := newHarness(t)
		h.wd = "/"
		expectErr(t, h.run(RunOptions{RunFlags: f}), rootErr)
	}
}

func TestAC_0004_07_WinLinuxCheckedAfterWorkDir(t *testing.T) {
	h := newHarness(t)
	h.wd = "/"
	expectErr(t, h.run(RunOptions{RunFlags: domain.RunFlags{Win: true, Linux: true}}), rootErr)
}

func TestAC_0004_08_SymlinkWorkDir(t *testing.T) {
	h := newHarness(t)
	link := filepath.Join(h.home, "link")
	if err := os.Symlink(h.wd, link); err != nil {
		t.Fatal(err)
	}
	h.wd = link
	h.mustRun(noPkg(noGPU(opts("base", "true"))))
	run := h.fe.runArgs()
	logActual(t, "エンジンに渡した引数", run)
	logActual(t, "コンテナ名", h.name("base"))
	if !contains(run, "--label", "koya.workdir="+link) || !contains(run, "--name", h.name("base")) || !strings.Contains(h.name("base"), "-link-") {
		t.Fatal(run)
	}
}

func TestAC_0004_09_RootAndHome(t *testing.T) {
	h := newHarness(t)
	h.wd = "/"
	expectErr(t, h.run(RunOptions{}), rootErr)
	homeErr := "ホームディレクトリそのものはマウントできません（隔離にならないため）。プロジェクトのディレクトリで実行してください"
	h.wd = h.home
	expectErr(t, h.run(RunOptions{}), homeErr)
	h.env["HOME"] = h.home + "/"
	expectErr(t, h.run(RunOptions{}), homeErr)
	logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
	if len(h.fe.calls) != 0 {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0004_10_WindowsWorkDirCheck(t *testing.T) {
	h := newHarness(t)
	h.svc.GOOS = "windows"
	ops := h.svc.ops()
	check := func(wd string, win bool) string {
		if err := domain.CheckWorkDir(domain.WorkDir(wd), win, `C:\Users\me`, ops); err != nil {
			return err.Error()
		}
		return ""
	}
	top := "（ドライブやファイルシステムの最上位）はマウントできません。プロジェクトのディレクトリで実行してください"
	wsl := `WSL のディストリビューションのパス（\\wsl$\... など）はマウントできません。WSL の中で Linux 版の koya を使ってください`
	eqv(t, check(`C:\`, false), `C:\`+top)
	eqv(t, check(`\\server\share\`, false), `\\server\share\`+top)
	eqv(t, check(`\\?\C:\x`, false), `\\?\C:\x はマウントできません。ローカルのドライブかネットワーク上のパス（\\server\share\...）で実行してください`)
	eqv(t, check(`\\wsl$\Ubuntu\home`, false), wsl)
	// AC どおり（共有の下のパスが無いので最上位に先に当たる）。
	eqv(t, check(`\\WSL.LOCALHOST\Ubuntu`, false), `\\WSL.LOCALHOST\Ubuntu`+top)
	eqv(t, check(`\\WSL.LOCALHOST\Ubuntu\home`, false), wsl)
	eqv(t, check(`\\srv\share\proj`, true), `ネットワーク上のパス（\\server\share）は --win（Windows コンテナ）では使えません。ローカルのドライブで実行するか、Linux コンテナで使ってください`)
	eqv(t, check(`\\srv\share\proj`, false), "")
	eqv(t, check(`C:\Users\me`, false), "ホームディレクトリそのものはマウントできません（隔離にならないため）。プロジェクトのディレクトリで実行してください")
	eqv(t, check(`C:\Users\me\src`, false), "")
}

func TestAC_0004_11_TargetSelection(t *testing.T) {
	h := newHarness(t)
	o := opts("base")
	o.Win, o.Linux = true, true
	expectErr(t, h.run(o), "--win と --linux は同時に指定できません")
	logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
	if len(h.fe.calls) != 0 {
		t.Fatal(h.fe.joined())
	}
	h.mustRun(opts("base", "true"))
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if h.fe.runArgs() == nil {
		t.Fatal("run が出ない")
	}
}

func TestAC_0004_12_DotKoyaThenEnvThenBase(t *testing.T) {
	h := newHarness(t)
	h.userProfile("web")
	dot := filepath.Join(h.home, ".koya")
	if err := os.WriteFile(dot, []byte("# comment\r\n\r\n  web  \r\npython\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.env["KOYA_PROFILE"] = "python"
	profileOf := func() string {
		for i, a := range h.fe.runArgs() {
			if strings.HasPrefix(a, "koya.profile=") && h.fe.runArgs()[i-1] == "--label" {
				return strings.TrimPrefix(a, "koya.profile=")
			}
		}
		return ""
	}
	h.mustRun(noGPU(opts("", "true")))
	eqv(t, profileOf(), "web")
	os.Remove(dot)
	h.reset()
	h.mustRun(noGPU(opts("", "true")))
	eqv(t, profileOf(), "python")
	h.env["KOYA_PROFILE"] = ""
	h.reset()
	h.mustRun(noGPU(opts("", "true")))
	eqv(t, profileOf(), "base")
}

func TestAC_0004_13_DotKoyaWithoutNameGoesToParent(t *testing.T) {
	h := newHarness(t)
	h.userProfile("web")
	os.WriteFile(filepath.Join(h.wd, ".koya"), []byte("#only\n\n"), 0o644)
	os.WriteFile(filepath.Join(h.home, ".koya"), []byte("web\n"), 0o644)
	h.mustRun(noGPU(opts("", "true")))
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if !contains(h.fe.runArgs(), "--label", "koya.profile=web") {
		t.Fatal(h.fe.runArgs())
	}
}

func TestAC_0004_14_RunOrder(t *testing.T) {
	h := newHarness(t)
	h.mustRun(noGPU(opts("base", "true")))
	c := h.name("base")
	calls := h.fe.calls
	logActual(t, "エンジンの呼び出しの数", len(calls))
	if len(calls) != 8 {
		t.Fatalf("%d 個: %q", len(calls), h.fe.joined())
	}
	eqs(t, calls[0], []string{"info", "--format", "{{.Host.Security.Rootless}}"})
	eqs(t, calls[1], []string{"image", "inspect", "--format", `{{index .Config.Labels "koya.hash"}}`, "localhost/koya/base:latest"})
	eqs(t, calls[2], []string{"image", "inspect", "--format", `{{index .Config.Labels "koya.home"}}`, "localhost/koya/base:latest"})
	eqs(t, calls[3], []string{"container", "inspect", "--format", engdomain.InspectFormat, c})
	eqs(t, calls[4][:7], []string{"run", "--init", "-d", "--name", c, "--entrypoint", "sleep"})
	eqs(t, calls[5], []string{"exec", "-u", "0", c, "sh", "-c", domain.UserSetupScript, "koya-setup", "me", "1000", "1000", h.home})
	eqs(t, calls[6], []string{"exec", "-u", "0", c, "sh", "-c", domain.DnfCacheScript, "koya-dnf-cache", "/etc/dnf/libdnf5.conf.d", "/var/cache/koya/dnf"})
	eqs(t, calls[7], []string{"exec", "-i", "-w", h.wd, c, "true"})
	logActual(t, "パッケージのキャッシュの置き場所を調べたエラー", statErr(filepath.Join(h.cache, "koya", "pkg-cache", "base")))
	if _, err := os.Stat(filepath.Join(h.cache, "koya", "pkg-cache", "base")); err != nil {
		t.Fatal(err)
	}
}

func TestAC_0004_15_ConfigBeforeEngine(t *testing.T) {
	h := newHarness(t)
	h.config("gpu = maybe")
	expectErr(t, h.run(opts("base", "true")), filepath.Join(h.cfgHome, "koya", "config")+":1: gpu は auto・on・off のどれかです")
	logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
	if len(h.fe.calls) != 0 {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0004_17_UserInRunAndSetup(t *testing.T) {
	h := newHarness(t)
	h.mustRun(noPkg(noGPU(opts("base", "true"))))
	run := h.fe.runArgs()
	logActual(t, "エンジンに渡した引数", run)
	for _, seq := range [][]string{{"-e", "HOME=" + h.home}, {"-e", "USER=me"}, {"-e", "LOGNAME=me"}, {"--user", "1000:1000"}} {
		if !contains(run, seq...) {
			t.Fatal(seq, run)
		}
	}
	setup := h.fe.find("exec", "-u", "0")[0]
	eqs(t, setup[len(setup)-4:], []string{"me", "1000", "1000", h.home})
}

func TestAC_0004_18_HomeLabel(t *testing.T) {
	h := newHarness(t)
	h.onPrefix(`image inspect --format {{index .Config.Labels "koya.home"}}`, reply{out: " true \n"})
	h.mustRun(noPkg(noGPU(opts("base", "true"))))
	mount := filepath.Join(h.data, "koya", "home", "base") + ":" + h.home + ":z"
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if !contains(h.fe.runArgs(), "-v", mount) {
		t.Fatal(h.fe.runArgs())
	}
	h.reset()
	o := noPkg(noGPU(opts("base", "true")))
	o.NoHome = true
	h.mustRun(o)
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if !h.fe.has(`image inspect --format {{index .Config.Labels "koya.home"}}`) || contains(h.fe.runArgs(), "-v", mount) {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0004_19_HomeEnableSkipsLabel(t *testing.T) {
	h := newHarness(t)
	h.config("home.enable = python, all")
	h.mustRun(noPkg(noGPU(opts("base", "true"))))
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has(`image inspect --format {{index .Config.Labels "koya.home"}}`) {
		t.Fatal(h.fe.joined())
	}
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if !contains(h.fe.runArgs(), "-v", filepath.Join(h.data, "koya", "home", "base")+":"+h.home+":z") {
		t.Fatal(h.fe.runArgs())
	}
}

// statErr は、パスを調べたときのエラー（あれば nil 以外）。
func statErr(p string) error { _, err := os.Stat(p); return err }

func mode(t *testing.T, p string) os.FileMode {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func TestAC_0004_20_HomeScope(t *testing.T) {
	h := newHarness(t)
	o := noPkg(noGPU(opts("base", "true")))
	o.Home, o.HomeScope = true, "project"
	h.mustRun(o)
	dir := filepath.Join(h.data, "koya", "home", h.name("base"))
	logActual(t, "権限", mode(t, dir).String())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if mode(t, dir) != 0o700 || !contains(h.fe.runArgs(), "--label", "koya.opts=home="+dir) {
		t.Fatal(mode(t, dir), h.fe.runArgs())
	}
	h.reset()
	o.HomeScope = ""
	h.mustRun(o)
	dir = filepath.Join(h.data, "koya", "home", "base")
	logActual(t, "権限", mode(t, dir).String())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if mode(t, dir) != 0o700 || !contains(h.fe.runArgs(), "--label", "koya.opts=home="+dir) {
		t.Fatal(h.fe.runArgs())
	}
}

func TestAC_0004_21_HomeRootErrors(t *testing.T) {
	h := newHarness(t)
	h.config("home.linux.dir =")
	o := noPkg(noGPU(opts("base", "true")))
	o.Home = true
	expectErr(t, h.run(o), "永続ホームの置き場所が決められません（設定ファイルに home.linux.dir を書いてください）")
	h = newHarness(t)
	os.WriteFile(h.data, []byte("x"), 0o644)
	expectErr(t, h.run(o), "永続ホーム "+filepath.Join(h.data, "koya", "home", "base")+" を作れません: mkdir "+h.data+": not a directory")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("container inspect") || h.fe.runArgs() != nil {
		t.Fatal(h.fe.joined())
	}
}

// mkdirRecorder は作ったディレクトリを記録する（Windows のパスを Linux の機械で扱う）。
type mkdirRecorder struct {
	made []string
	fail map[string]error
}

func (m *mkdirRecorder) MkdirAll(p string, _ os.FileMode) error {
	if err := m.fail[p]; err != nil {
		return err
	}
	m.made = append(m.made, p)
	return nil
}

func TestAC_0004_22_WindowsHomeSubdirs(t *testing.T) {
	h := newHarness(t)
	h.svc.GOOS = "windows"
	m := &mkdirRecorder{}
	h.svc.MkdirAll = m.MkdirAll
	user := domain.ContainerUser{Name: "me", Home: `C:\Users\me`}
	dir, err := h.svc.makeHome(true, `C:\h`, "shared", "base", "c", user, `C:\Users\ME\src\app`)
	logActual(t, "エラー", err)
	logActual(t, "永続ホーム", dir)
	if err != nil || dir != `C:\h\base` {
		t.Fatal(dir, err)
	}
	eqs(t, m.made, []string{`C:\h\base`, `C:\h\base\AppData\Roaming`, `C:\h\base\AppData\Local`, `C:\h\base\Documents`, `C:\h\base\src\app`})
	m.made = nil
	_, err = h.svc.makeHome(true, `C:\h`, "shared", "base", "c", user, `D:\work`)
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	eqs(t, m.made, []string{`C:\h\base`, `C:\h\base\AppData\Roaming`, `C:\h\base\AppData\Local`, `C:\h\base\Documents`})
}

func TestAC_0004_57_WindowsHomeSubdirError(t *testing.T) {
	h := newHarness(t)
	h.svc.GOOS = "windows"
	m := &mkdirRecorder{fail: map[string]error{`C:\h\base\Documents`: errors.New(`mkdir C:\h\base\Documents: not a directory`)}}
	h.svc.MkdirAll = m.MkdirAll
	_, err := h.svc.makeHome(true, `C:\h`, "shared", "base", "c", domain.ContainerUser{Home: `C:\Users\me`}, `D:\work`)
	expectErr(t, err, `永続ホーム C:\h\base を作れません: mkdir C:\h\base\Documents: not a directory`)
}

func TestAC_0004_23_PkgCache(t *testing.T) {
	h := newHarness(t)
	h.mustRun(noGPU(opts("base", "true")))
	dir := filepath.Join(h.cache, "koya", "pkg-cache", "base")
	run := h.fe.runArgs()
	logActual(t, "権限", mode(t, dir).String())
	logActual(t, "エンジンに渡した引数", run)
	if mode(t, dir) != 0o700 || !contains(run, "-v", dir+":/var/cache/koya:z", "-e", "XDG_CACHE_HOME=/var/cache/koya", "-e", "npm_config_cache=/var/cache/koya/npm",
		"-e", "GOMODCACHE=/var/cache/koya/go-mod", "-e", "UV_LINK_MODE=copy") || !contains(run, "--label", "koya.opts=pkg-cache="+dir) {
		t.Fatal(run)
	}
}

func TestAC_0004_24_PkgCacheConfig(t *testing.T) {
	h := newHarness(t)
	h.config("pkg-cache = off")
	h.mustRun(noGPU(opts("base", "true")))
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if strings.Contains(strings.Join(h.fe.runArgs(), " "), "/var/cache/koya") || h.fe.has("exec -u 0 "+h.name("base")+" sh -c "+domain.DnfCacheScript) {
		t.Fatal(h.fe.joined())
	}
	h.reset()
	o := noGPU(opts("base", "true"))
	o.PkgCache = true
	h.mustRun(o)
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if !strings.Contains(strings.Join(h.fe.runArgs(), " "), "/var/cache/koya") {
		t.Fatal(h.fe.runArgs())
	}
	h = newHarness(t)
	h.config("pkg-cache.linux.dir =")
	expectErr(t, h.run(noGPU(opts("base", "true"))), "パッケージのキャッシュの置き場所が決められません（設定ファイルに pkg-cache.linux.dir を書くか、--no-pkg-cache を付けてください）")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("container inspect") || h.fe.runArgs() != nil {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0004_26_ShortInspectLine(t *testing.T) {
	h := newHarness(t)
	h.container = "/" + h.name("base") + "\tbase\t" + h.wd + "\tpaused\r\n"
	h.mustRun(opts("base", "true"))
	c := h.name("base")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "標準エラー", h.stderr.String())
	if h.fe.runArgs() != nil || !h.fe.has("start "+c) || strings.Contains(h.stderr.String(), "イメージが更新") {
		t.Fatal(h.fe.joined(), h.stderr.String())
	}
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, c, "true"})
}

func TestAC_0004_27_ExistingGpuNotDetected(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "gpu")
	h.mustRun(opts("base", "true"))
	logActual(t, "GPU を探した回数", h.gpuCalls)
	logActual(t, "標準エラー", h.stderr.String())
	if h.gpuCalls != 0 || h.stderr.String() != "" {
		t.Fatal(h.gpuCalls, h.stderr.String())
	}
	h.reset()
	h.mustRun(noGPU(opts("base", "true")))
	logActual(t, "GPU を探した回数", h.gpuCalls)
	logActual(t, "標準エラー", h.stderr.String())
	if h.gpuCalls != 0 || strings.Contains(h.stderr.String(), "koya: GPU（") {
		t.Fatal(h.stderr.String())
	}
	eqv(t, h.stderr.String(), domain.OptionsWarning("gpu", "base")+"\n")
}

func TestAC_0004_28_LinuxShell(t *testing.T) {
	h := newHarness(t)
	h.mustRun(noGPU(opts("base")))
	script := `if [ ! -t 0 ]; then if command -v bash >/dev/null 2>&1; then exec bash -s; else exec sh -s; fi; fi; if [ -f /etc/koya/bashrc ] && command -v bash >/dev/null 2>&1; then exec bash --rcfile /etc/koya/bashrc -i; elif command -v bash >/dev/null 2>&1; then exec bash -i; else exec sh -i; fi`
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, h.name("base"), "sh", "-c", script})
	logActual(t, "標準エラー", h.stderr.String())
	if strings.Contains(h.stderr.String(), "警告: 標準入力") {
		t.Fatal(h.stderr.String())
	}
}

const shellWarning = `koya: 警告: 標準入力は端末ですが、標準出力が端末ではありません（パイプかファイルに向いています）。
      シェルはプロンプトを出さずに動き、出力も画面に出ないため、止まったように見えます。
      ls -l /proc/$$/fd/1 >&2 で、今のシェルの標準出力の向き先を確かめてください
      （ssh でつなぐときのコマンドに exec ` + "`$SHELL -l`" + ` のようなバッククォートがあると、こうなります）。
`

func TestAC_0004_30_ShellWarning(t *testing.T) {
	h := newHarness(t)
	h.svc.StdinTTY = func() bool { return true }
	h.mustRun(noGPU(opts("base")))
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.Contains(h.stderr.String(), shellWarning) {
		t.Fatal(h.stderr.String())
	}
	eqs(t, h.fe.last()[:5], []string{"exec", "-i", "-w", h.wd, h.name("base")})
	h.reset()
	h.mustRun(noGPU(opts("base", "true")))
	logActual(t, "標準エラー", h.stderr.String())
	if strings.Contains(h.stderr.String(), "警告: 標準入力") {
		t.Fatal(h.stderr.String())
	}
}

func TestAC_0004_31_CreationLinesBeforeRun(t *testing.T) {
	h := newHarness(t)
	var atRun string
	h.on(func(args []string) (reply, bool) {
		if args[0] == "run" {
			atRun = h.stderr.String()
		}
		return reply{}, false
	})
	o := noGPU(opts("base", "true"))
	o.Home = true
	h.mustRun(o)
	eqv(t, atRun, "koya: コンテナ "+h.name("base")+" を作成します\n"+
		"koya: 永続ホーム "+filepath.Join(h.data, "koya", "home", "base")+" を "+h.home+" にマウントします\n"+
		"koya: パッケージのキャッシュ "+filepath.Join(h.cache, "koya", "pkg-cache", "base")+" を /var/cache/koya にマウントします\n")
}

// AC-0004-34：Windows の koya の作業ディレクトリのコンテナの中のパスと、作成の引数への渡し方（引数はエンジンが組む）。
func TestAC_0004_34_WindowsWorkDirMount(t *testing.T) {
	spec := domain.ContainerSpec{Name: "c", Labels: domain.Labels{Profile: "base", WorkDir: `C:\Users\me\src\`},
		ContainerWorkDir: domain.ContainerWorkDir(domain.LinuxTarget, "windows", `C:\Users\me\src\`), ReadOnly: true,
		Volumes: []domain.VolumeMount{{Value: `C:\x:/x`}}}
	args := engdomain.LinuxCreateArgs(engineSpec(spec, nil), engdomain.NewEngineTraits(engdomain.Docker, false, false, 1000), "windows")
	logActual(t, "エンジンに渡した引数", args)
	if !contains(args, "-v", `C:\Users\me\src\:/c/Users/me/src:ro`, "-w", "/c/Users/me/src") || !contains(args, "-v", `C:\x:/x`) {
		t.Fatal(args)
	}
	spec = domain.ContainerSpec{Name: "c", Labels: domain.Labels{Profile: "base", WorkDir: "/Users/me/src"},
		ContainerWorkDir: domain.ContainerWorkDir(domain.LinuxTarget, "darwin", "/Users/me/src")}
	args = engdomain.LinuxCreateArgs(engineSpec(spec, nil), engdomain.NewEngineTraits(engdomain.Docker, false, false, 1000), "darwin")
	logActual(t, "エンジンに渡した引数", args)
	if !contains(args, "-v", "/Users/me/src:/Users/me/src", "-w", "/Users/me/src") {
		t.Fatal(args)
	}
}

func TestAC_0004_35_OptionsWarning(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "net=none")
	o := opts("base", "true")
	o.Net, o.OptsGiven = "none", true
	h.mustRun(o)
	eqv(t, h.stderr.String(), "koya: 警告: 既存のコンテナは別のオプションで作られているため、今回のオプションは効きません（作成時: net=none）。\n"+
		"      反映するには koya rm -f base で削除してから作り直してください。\n")
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, h.name("base"), "true"})
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if h.fe.runArgs() != nil {
		t.Fatal("run")
	}
	h.reset()
	h.mustRun(noPkg(o))
	eqv(t, h.stderr.String(), "")
	h.reset()
	h.mustRun(opts("base", "true"))
	eqv(t, h.stderr.String(), "")
}

func TestAC_0004_36_HomeDiffersWithoutOptions(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "home=/old/base")
	h.mustRun(opts("base", "true"))
	eqv(t, h.stderr.String(), domain.OptionsWarning("home=/old/base", "base")+"\n")
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.Contains(h.stderr.String(), "（作成時: home=/old/base）") {
		t.Fatal(h.stderr.String())
	}
	h.reset()
	h.existing("base", "running", h.hashOf("base"), "")
	o := noGPU(opts("base", "true"))
	o.ReadOnly = true
	h.mustRun(o)
	eqv(t, h.stderr.String(), "koya: 警告: 既存のコンテナは別のオプションで作られているため、今回のオプションは効きません（作成時: オプションなし）。\n"+
		"      反映するには koya rm -f base で削除してから作り直してください。\n")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.runArgs() != nil || h.fe.last()[0] != "exec" {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0004_37_StaleNotice(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", "0000000000000000", "home=/old/base")
	h.mustRun(opts("base", "true"))
	eqv(t, h.stderr.String(), domain.OptionsWarning("home=/old/base", "base")+"\n"+
		"koya: イメージが更新されています。反映するには koya rm -f base で削除してから作り直してください。\n")
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, h.name("base"), "true"})
}

func TestAC_0004_38_ExistingNotReapplied(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "exited", h.hashOf("base"), "dood")
	o := noPkg(opts("base", "true"))
	o.Dood = true
	h.mustRun(o)
	c := h.name("base")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.runArgs() != nil || len(h.fe.find("exec", "-u", "0")) != 0 || h.fe.has("info --format {{.Host.RemoteSocket") || !h.fe.has("start "+c) {
		t.Fatal(h.fe.joined())
	}
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, c, "true"})
	logActual(t, "標準エラー", h.stderr.String())
	if h.stderr.String() != "" {
		t.Fatal(h.stderr.String())
	}
}

func TestAC_0004_39_RunningNotStarted(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "")
	h.mustRun(opts("base", "true"))
	j := h.fe.joined()
	logActual(t, "エンジンの呼び出し", j)
	if h.fe.has("start") || !strings.HasPrefix(j[len(j)-2], "container inspect") {
		t.Fatal(j)
	}
}

func TestAC_0004_40_StartFailure(t *testing.T) {
	for _, c := range []struct{ opts, want string }{
		{"", "podman start: boom"},
		{`v=\\fs\share:/mnt`, "podman start: boom\nネットワーク上のパスにつなげない可能性があります（パスワードを変えた場合など）。koya rm -f base で削除してから作り直してください"},
	} {
		h := newHarness(t)
		h.existing("base", "exited", h.hashOf("base"), c.opts)
		h.onPrefix("start", reply{stderr: "boom", code: 125})
		expectErr(t, h.run(opts("base", "true")), c.want)
		logActual(t, "エンジンの呼び出し", h.fe.joined())
		if len(h.fe.find("exec", "-i")) != 0 {
			t.Fatal(h.fe.joined())
		}
	}
}

func TestAC_0004_45_UserSetupFailure(t *testing.T) {
	h := newHarness(t)
	h.onArg("koya-setup", reply{stderr: "no sh", code: 1})
	expectErr(t, h.run(noGPU(opts("base", "true"))), "コンテナ内のユーザーの設定に失敗しました: podman exec: no sh")
	c := h.name("base")
	j := h.fe.joined()
	n := len(j)
	logActual(t, "エンジンの呼び出し", j)
	if !strings.HasPrefix(j[n-4], "run --init") || !strings.HasPrefix(j[n-3], "exec -u 0 "+c+" sh -c") || j[n-2] != "rm -f "+c || j[n-1] != "volume ls -q --filter name="+c+"-unc" {
		t.Fatal(j)
	}
}

func TestAC_0004_46_SetupUidForRootless(t *testing.T) {
	for _, c := range []struct {
		kind     engdomain.EngineKind
		uid, gid string
	}{{engdomain.Podman, "1000", "1000"}, {engdomain.Docker, "0", "0"}} {
		h := newHarness(t)
		h.kind, h.rootless = c.kind, true
		h.fe.bin = string(c.kind)
		h.mustRun(noPkg(noGPU(opts("base", "true"))))
		eqs(t, h.fe.find("exec", "-u", "0")[0], []string{"exec", "-u", "0", h.name("base"), "sh", "-c", domain.UserSetupScript, "koya-setup", "me", c.uid, c.gid, h.home})
	}
}

func TestAC_0004_48_DnfCacheFailureWarns(t *testing.T) {
	h := newHarness(t)
	h.onArg("koya-dnf-cache", reply{stderr: "denied", code: 1})
	h.mustRun(noGPU(opts("base", "true")))
	c := h.name("base")
	dnf := h.fe.find("exec", "-u", "0", c, "sh", "-c", domain.DnfCacheScript)
	logActual(t, "dnf のキャッシュの設定の呼び出しの数", len(dnf))
	if len(dnf) != 1 {
		t.Fatal(h.fe.joined())
	}
	eqs(t, dnf[0][7:], []string{"koya-dnf-cache", "/etc/dnf/libdnf5.conf.d", "/var/cache/koya/dnf"})
	eqv(t, h.stderr.String(), "koya: コンテナ "+c+" を作成します\nkoya: パッケージのキャッシュ "+filepath.Join(h.cache, "koya", "pkg-cache", "base")+
		" を /var/cache/koya にマウントします\nkoya: 警告: dnf のキャッシュの設定に失敗しました: podman exec: denied\n")
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, c, "true"})
}

func TestAC_0004_49_CleanupRemovesUncVolumes(t *testing.T) {
	h := newHarness(t)
	c := h.name("base")
	h.onArg("koya-setup", reply{code: 1})
	h.onPrefix("volume ls", reply{out: c + "-unc\n" + c + "-unc-1\n" + c + "-uncx\n" + c + "-unc-2\n"})
	expectErr(t, h.run(noPkg(noGPU(opts("base", "true")))), "コンテナ内のユーザーの設定に失敗しました: podman exec: exit status 1")
	j := h.fe.joined()
	eqs(t, j[len(j)-5:], []string{"rm -f " + c, "volume ls -q --filter name=" + c + "-unc", "volume rm -f " + c + "-unc", "volume rm -f " + c + "-unc-1", "volume rm -f " + c + "-unc-2"})
}

func TestAC_0004_50_CleanupRmFailureKeepsError(t *testing.T) {
	h := newHarness(t)
	h.onArg("koya-setup", reply{code: 1})
	h.onPrefix("rm -f", reply{code: 1})
	expectErr(t, h.run(noPkg(noGPU(opts("base", "true")))), "コンテナ内のユーザーの設定に失敗しました: podman exec: exit status 1")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("volume ls") {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0004_51_WindowsCreate(t *testing.T) {
	fe := &fakeEngine{bin: "docker.exe", prefix: engdomain.WindowsEnginePrefix()}
	e := engapp.NewEngine(fe, engdomain.Docker, false, true)
	h := newHarness(t)
	user := domain.WindowsContainerUser("me")
	r := &runState{engine: e, user: user, wd: `C:\work\proj`, spec: domain.ContainerSpec{Name: "c", Image: "localhost/koya/base:latest", Target: domain.WindowsTarget,
		Labels: domain.Labels{Profile: "base", WorkDir: `C:\work\proj`}, User: user, ContainerWorkDir: `C:\work\proj`, Home: `C:\h\base`}}
	err := h.svc.create(r)
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	j := fe.joined()
	logActual(t, "エンジンの呼び出し", j)
	if len(j) != 4 || !strings.HasPrefix(j[0], "-H npipe:////./pipe/koya_docker run -d --name c --entrypoint powershell.exe") {
		t.Fatal(j)
	}
	for _, l := range j[1:] {
		if !strings.HasPrefix(l, "-H npipe:////./pipe/koya_docker exec c reg.exe add") {
			t.Fatal(j)
		}
	}
}

func TestAC_0004_55_GetwdFailure(t *testing.T) {
	h := newHarness(t)
	h.svc.Getwd = func() (string, error) { return "", errors.New("getwd: no such file or directory") }
	expectErr(t, h.run(noGPU(opts("base", "true"))), "getwd: no such file or directory")
	logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
	if len(h.fe.calls) != 0 {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0004_58_PkgCacheMkdirFailure(t *testing.T) {
	h := newHarness(t)
	os.WriteFile(h.cache, []byte("x"), 0o644)
	expectErr(t, h.run(noGPU(opts("base", "true"))), "パッケージのキャッシュの置き場所 "+filepath.Join(h.cache, "koya", "pkg-cache", "base")+" を作れません: mkdir "+h.cache+": not a directory")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("container inspect") || h.fe.runArgs() != nil {
		t.Fatal(h.fe.joined())
	}
}

// windowsHarness は Windows の koya の koya run を、Linux の機械のプロセスの中で動かす（AC-0004-59・AC-0004-63）。
func windowsHarness(t *testing.T, wd string) (*harness, *mkdirRecorder) {
	h := newHarness(t)
	h.svc.GOOS = "windows"
	h.wd = wd
	h.fe.bin = "docker.exe"
	h.kind = engdomain.Docker
	m := &mkdirRecorder{}
	h.svc.MkdirAll = m.MkdirAll
	h.env = map[string]string{"APPDATA": filepath.Join(h.root, "appdata"), "LOCALAPPDATA": filepath.Join(h.root, "local"), "USERPROFILE": `C:\Users\me`}
	inner := h.svc.LinuxEngine
	h.svc.LinuxEngine = func() (*engapp.Engine, error) {
		e, err := inner()
		if e != nil {
			e.GOOS = "windows"
		}
		return e, err
	}
	return h, m
}

func TestAC_0004_59_WindowsUncWithWinBeforeTarget(t *testing.T) {
	h, _ := windowsHarness(t, `\\fs\share\proj`)
	o := RunOptions{}
	o.Win, o.Linux = true, true
	expectErr(t, h.run(o), `ネットワーク上のパス（\\server\share）は --win（Windows コンテナ）では使えません。ローカルのドライブで実行するか、Linux コンテナで使ってください`)
}

func TestAC_0004_60_NoValueLabels(t *testing.T) {
	h := newHarness(t)
	h.container = strings.Join([]string{"/" + h.name("base"), "base", h.wd, "running", "<no value>", "<no value>"}, "\t") + "\n"
	h.mustRun(opts("base", "true"))
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.stderr.String() != "" || h.fe.runArgs() != nil || h.fe.has("start") {
		t.Fatal(h.stderr.String(), h.fe.joined())
	}
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, h.name("base"), "true"})
}

func TestAC_0004_61_ExistingGpuOnWarns(t *testing.T) {
	h := newHarness(t)
	h.existing("base", "running", h.hashOf("base"), "")
	o := opts("base", "true")
	o.GPU, o.OptsGiven = true, true
	h.mustRun(o)
	logActual(t, "GPU を探した回数", h.gpuCalls)
	if h.gpuCalls != 0 {
		t.Fatal("探した")
	}
	eqv(t, h.stderr.String(), "koya: 警告: 既存のコンテナは別のオプションで作られているため、今回のオプションは効きません（作成時: オプションなし）。\n"+
		"      反映するには koya rm -f base で削除してから作り直してください。\n")
	eqs(t, h.fe.last(), []string{"exec", "-i", "-w", h.wd, h.name("base"), "true"})
}

func TestAC_0004_63_WindowsStartFailureOnShare(t *testing.T) {
	h, _ := windowsHarness(t, `\\fs\share\proj`)
	h.existing("base", "exited", h.hashOf("base"), "")
	h.onPrefix("start", reply{stderr: "boom", code: 1})
	h.svc.ReadPassword = func() (string, error) { t.Fatal("パスワードをたずねた"); return "", nil }
	expectErr(t, h.run(opts("base", "cmd")), "docker.exe start: boom\nネットワーク上のパスにつなげない可能性があります（パスワードを変えた場合など）。koya rm -f base で削除してから作り直してください")
}

func TestAC_0004_65_PkgCacheNotUsedForWin(t *testing.T) {
	cfg := &domain.Config{PkgCache: true}
	logActual(t, "--win でパッケージのキャッシュを使うか", domain.UsePkgCache(cfg.PkgCache, false, false, true))
	if domain.UsePkgCache(cfg.PkgCache, false, false, true) {
		t.Fatal("--win で使う")
	}
	logActual(t, "--win なしでパッケージのキャッシュを使うか", domain.UsePkgCache(cfg.PkgCache, false, false, false))
	logActual(t, "パッケージのキャッシュの置き場所", cfg.PkgCacheDir)
	if !domain.UsePkgCache(cfg.PkgCache, false, false, false) || cfg.PkgCacheDir != "" {
		t.Fatal("--win なしで使わない")
	}
	// --win なしでは、置き場所が空なので koya run は REQ-0002-06 のエラーになる（AC-0004-24 の 2 つ目と同じ）
	h := newHarness(t)
	h.config("pkg-cache.linux.dir =")
	expectErr(t, h.run(noGPU(opts("base", "true"))), domain.ErrNoPkgCacheRoot.Error())
}

// AC-0004-33: koya run --no-gpu --home -e B=2 -e A=1 -p 8080:80 -v /data:/data --net none --ro base -- true の作成の run の並び。
func TestAC_0004_33_RunArgsOrder(t *testing.T) {
	h := newHarness(t)
	o := noGPU(opts("base", "true"))
	o.Home = true
	o.Env = []string{"B=2", "A=1"}
	o.Ports = []string{"8080:80"}
	o.Volumes = []string{"/data:/data"}
	o.Net = "none"
	o.ReadOnly = true
	h.mustRun(o)
	home := h.data + "/koya/home/base"
	cache := h.cache + "/koya/pkg-cache/base"
	eqs(t, h.fe.runArgs(), []string{
		"run", "--init", "-d", "--name", h.name("base"), "--entrypoint", "sleep",
		"--label", "koya.managed=true",
		"--label", "koya.profile=base",
		"--label", "koya.workdir=" + h.wd,
		"--label", "koya.hash=" + h.hashOf("base"),
		"--label", "koya.opts=net=none;ro;e=A=1;e=B=2;p=8080:80;v=/data:/data;home=" + home + ";pkg-cache=" + cache,
		"--hostname", "koya-base",
		"-e", "KOYA_PROFILE=base",
		"-e", "HOME=" + h.home,
		"-e", "USER=me",
		"-e", "LOGNAME=me",
		"-v", home + ":" + h.home + ":z",
		"-v", h.wd + ":" + h.wd + ":ro,z",
		"-w", h.wd,
		"-v", cache + ":/var/cache/koya:z",
		"-e", "XDG_CACHE_HOME=/var/cache/koya",
		"-e", "npm_config_cache=/var/cache/koya/npm",
		"-e", "GOMODCACHE=/var/cache/koya/go-mod",
		"-e", "UV_LINK_MODE=copy",
		"--user", "1000:1000",
		"--network", "none",
		"-e", "B=2",
		"-e", "A=1",
		"-p", "8080:80",
		"-v", "/data:/data",
		"localhost/koya/base:latest", "infinity",
	})
}

// REQ-0004-09: --win のコンテナの中のユーザーは、今のユーザーをもう一度問い合わせたユーザー名から作り、得られないときだけ環境変数 USERNAME を使う。
func TestREQ_0004_09_WinUserName(t *testing.T) {
	for _, c := range []struct {
		second error
		want   string
	}{
		{nil, `DOM\Second`},
		{errors.New("user: unknown userid"), "EnvUser"},
	} {
		h, _ := windowsHarness(t, `C:\work\proj`)
		h.env["USERNAME"] = "EnvUser"
		calls := 0
		h.svc.Account = func() (domain.HostAccount, error) {
			calls++
			if calls == 1 {
				return domain.HostAccount{Username: `DOM\first`, Uid: "S-1", Gid: "S-2", HomeDir: `C:\Users\first`}, nil
			}
			if c.second != nil {
				return domain.HostAccount{}, c.second
			}
			return domain.HostAccount{Username: `DOM\Second`}, nil
		}
		fe := winTargetEngine(h)
		o := opts("base", "true")
		o.Win, o.Home, o.OptsGiven = true, true, true
		h.mustRun(o)
		run := fe.find("-H", "npipe:////./pipe/koya_docker", "run")
		if calls != 2 || len(run) != 1 {
			t.Fatalf("calls=%d %q", calls, fe.joined())
		}
		if want := domain.WindowsContainerUser(c.want); !contains(fe.joined(), "-H npipe:////./pipe/koya_docker exec "+run[0][5]+` reg.exe add HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders /v AppData /t REG_EXPAND_SZ /d `+want.Home+`\AppData\Roaming /f`) {
			t.Errorf("ユーザー %s のホームではありません: %q", want.Home, fe.joined())
		}
	}
}

// AC-0004-66-DEFAULT-MOUNTS: オプションを付けない koya run の、作成の引数の全体。ホストのものをつなぐのは、作業ディレクトリとパッケージのキャッシュだけ
// （environment の INV-0003 の、約束の内でつなぐもの）。GPU が見つかれば、デバイスと SELinux のラベルの無効化だけが増える。
func TestAC_0004_66_DefaultMounts(t *testing.T) {
	want := func(h *harness, opts string, home, gpu []string) []string {
		out := []string{
			"run", "--init", "-d", "--name", h.name("base"), "--entrypoint", "sleep",
			"--label", "koya.managed=true",
			"--label", "koya.profile=base",
			"--label", "koya.workdir=" + h.wd,
			"--label", "koya.hash=" + h.hashOf("base"),
			"--label", "koya.opts=" + opts,
			"--hostname", "koya-base",
			"-e", "KOYA_PROFILE=base",
			"-e", "HOME=" + h.home,
			"-e", "USER=me",
			"-e", "LOGNAME=me",
		}
		out = append(out, home...)
		out = append(out,
			"-v", h.wd+":"+h.wd+":z",
			"-w", h.wd,
			"-v", h.cache+"/koya/pkg-cache/base:/var/cache/koya:z",
			"-e", "XDG_CACHE_HOME=/var/cache/koya",
			"-e", "npm_config_cache=/var/cache/koya/npm",
			"-e", "GOMODCACHE=/var/cache/koya/go-mod",
			"-e", "UV_LINK_MODE=copy",
			"--user", "1000:1000",
		)
		out = append(out, gpu...)
		return append(out, "localhost/koya/base:latest", "infinity")
	}
	h := newHarness(t)
	pkg := "pkg-cache=" + h.cache + "/koya/pkg-cache/base"
	h.mustRun(opts("base", "true"))
	logActual(t, "(a) GPU が無いときの run の引数", h.fe.runArgs())
	eqs(t, h.fe.runArgs(), want(h, pkg, nil, nil))

	h = newHarness(t)
	pkg = "pkg-cache=" + h.cache + "/koya/pkg-cache/base"
	h.gpu = func() (*domain.GpuDetection, error) {
		return &domain.GpuDetection{Devices: []string{"/dev/dri"}, GIDs: []int{105}}, nil
	}
	h.mustRun(opts("base", "true"))
	logActual(t, "(b) GPU があるときの run の引数", h.fe.runArgs())
	eqs(t, h.fe.runArgs(), want(h, pkg+";gpu", nil, []string{"--device", "/dev/dri", "--group-add", "105", "--security-opt", "label=disable"}))

	// 受入基準のほかに確かめるもの：プロファイルの既定で永続ホームを使うとき（同梱の claude がこれに当たる）は、永続ホームの -v が 1 つ増えるだけ。
	h = newHarness(t)
	pkg = "pkg-cache=" + h.cache + "/koya/pkg-cache/base"
	h.onArg(`{{index .Config.Labels "koya.home"}}`, reply{out: "true\n"})
	h.mustRun(opts("base", "true"))
	home := h.data + "/koya/home/base"
	logActual(t, "プロファイルの既定で永続ホームを使うときの run の引数", h.fe.runArgs())
	eqs(t, h.fe.runArgs(), want(h, "home="+home+";"+pkg, []string{"-v", home + ":" + h.home + ":z"}, nil))
}

// AC-0011-42-SAME-ISOLATION: koya run --win で、イメージのビルドとコンテナの作成に、決めた分離方式とタグが変わらずに届く（FLOW-0007 の E2E-0021）。
func TestAC_0011_42_SameIsolation(t *testing.T) {
	for _, base := range []profdomain.WindowsBase{{Tag: "ltsc2022", Isolation: "process"}, {Tag: "ltsc2019", Isolation: "hyperv"}} {
		h, _ := windowsHarness(t, `C:\work\proj`)
		fe := winTargetEngineFor(h, base, false)
		o := opts("base", "true")
		o.Win = true
		h.mustRun(o)
		pipe := engdomain.WindowsEnginePrefix()
		build := fe.find(append(append([]string(nil), pipe...), "build")...)
		run := fe.find(append(append([]string(nil), pipe...), "run")...)
		if len(build) != 1 || len(run) != 1 {
			t.Fatalf("build %d 回、run %d 回: %q", len(build), len(run), fe.joined())
		}
		logActual(t, "build の引数", build[0])
		logActual(t, "run の引数", run[0])
		if !contains(build[0], "--isolation", base.Isolation) || !contains(build[0], "--build-arg", "BASE_TAG="+base.Tag) {
			t.Errorf("ビルドに %+v が届いていない: %q", base, build[0])
		}
		if !contains(run[0], "--isolation", base.Isolation) {
			t.Errorf("作成に %s が届いていない: %q", base.Isolation, run[0])
		}
	}
}

// AC-0004-44（koya run の処理の全体）: podman の run の失敗では、作り直さず、共有フォルダーを使わないので後始末もしない。
func TestAC_0004_44_NoCleanupWithoutShare(t *testing.T) {
	h := newHarness(t)
	h.onPrefix("run", reply{stderr: "tini missing", code: 1})
	expectErr(t, h.run(noGPU(opts("base", "true"))), "podman run: tini missing")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if len(h.fe.find("run")) != 1 || h.fe.has("rm") || h.fe.has("volume") || h.fe.has("exec") {
		t.Errorf("%q", h.fe.joined())
	}
}

// AC-0004-65（koya run --win の処理の全体）: 置き場所が空でもエラーにならず、キャッシュのディレクトリを作らず、koya.opts に pkg-cache= が入らない。
func TestAC_0004_65_WinRunWithoutPkgCache(t *testing.T) {
	h, m := windowsHarness(t, `C:\work\proj`)
	if err := os.MkdirAll(filepath.Join(h.env["APPDATA"], "koya"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.env["APPDATA"], "koya", "config"), []byte("pkg-cache.linux.dir =\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fe := winTargetEngine(h)
	o := opts("base", "true")
	o.Win = true
	h.mustRun(o)
	run := fe.find(append(append([]string(nil), engdomain.WindowsEnginePrefix()...), "run")...)
	if len(run) != 1 {
		t.Fatalf("%q", fe.joined())
	}
	logActual(t, "run の引数", run[0])
	logActual(t, "作ったディレクトリ", m.made)
	if strings.Contains(strings.Join(run[0], " "), "pkg-cache") || strings.Contains(strings.Join(m.made, " "), "pkg-cache") {
		t.Errorf("キャッシュを使っている: %q %q", run[0], m.made)
	}
}

// AC-0004-56 の 4 つ目（koya run の処理の全体）: 今のユーザーを得られないときのエラー。
func TestAC_0004_56_AccountError(t *testing.T) {
	h := newHarness(t)
	h.svc.Account = func() (domain.HostAccount, error) { return domain.HostAccount{}, errors.New("boom") }
	expectErr(t, h.run(noGPU(opts("base", "true"))), "ユーザー情報を取得できません: boom")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
}
