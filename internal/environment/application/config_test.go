//go:build !windows

package application

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/perorin0418/koya/internal/environment/domain"
)

// 設定ファイルの受入基準（FEAT-0002）。

func (h *harness) cfgPath() string { return filepath.Join(h.cfgHome, "koya", "config") }

func TestAC_0002_01_ConfigReadBeforeEngine(t *testing.T) {
	h := newHarness(t)
	h.config("gpu = maybe")
	expectErr(t, h.run(noGPU(opts("base", "true"))), h.cfgPath()+":1: gpu は auto・on・off のどれかです")
	logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
	if len(h.fe.calls) != 0 {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0002_02_ConfigDirFromHome(t *testing.T) {
	h := newHarness(t)
	h.env["XDG_CONFIG_HOME"] = ""
	os.MkdirAll(filepath.Join(h.home, ".config", "koya"), 0o755)
	os.WriteFile(filepath.Join(h.home, ".config", "koya", "config"), []byte("gpu = maybe\n"), 0o644)
	expectErr(t, h.run(noGPU(opts("base", "true"))), filepath.Join(h.home, ".config", "koya", "config")+":1: gpu は auto・on・off のどれかです")

	h = newHarness(t)
	h.env["XDG_CONFIG_HOME"], h.env["HOME"] = "", ""
	os.WriteFile(filepath.Join(h.wd, "config"), []byte("gpu = maybe\n"), 0o644)
	t.Chdir(h.wd)
	expectErr(t, h.run(noGPU(opts("base", "true"))), "config:1: gpu は auto・on・off のどれかです")
}

func TestAC_0002_03_WindowsConfigPath(t *testing.T) {
	h := newHarness(t)
	h.svc.GOOS = "windows"
	path := func(env map[string]string) string {
		h.env = env
		return h.svc.osEnv().ConfigPath()
	}
	eqv(t, path(map[string]string{"APPDATA": `C:\Users\me\AppData\Roaming`}), `C:\Users\me\AppData\Roaming\koya\config`)
	eqv(t, path(map[string]string{"USERPROFILE": `C:\Users\me`}), `C:\Users\me\.config\koya\config`)
	eqv(t, path(map[string]string{}), "config")
	eqv(t, path(map[string]string{"XDG_CONFIG_HOME": `D:\cfg`, "APPDATA": `C:\x`}), `D:\cfg\koya\config`)
}

// AC-0002-04 のうち koya ls（隔離環境の手順）が設定ファイルを読まないこと。ほかのサブコマンドは cmd/koya の検査。
func TestAC_0002_04_LsDoesNotReadConfig(t *testing.T) {
	h := newHarness(t)
	h.config("foo")
	err := h.svc.List(ListOptions{})
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	logActual(t, "標準エラー", h.stderr.String())
	if strings.Contains(h.stderr.String(), h.cfgPath()) {
		t.Fatal(h.stderr.String())
	}
}

func TestAC_0002_05_OpenAndReadErrors(t *testing.T) {
	long := strings.Repeat("a", 70000)
	cases := []struct {
		setup func(h *harness)
		want  func(h *harness) string
	}{
		{func(h *harness) { h.config("gpu = on"); os.Chmod(h.cfgPath(), 0) },
			func(h *harness) string { return "open " + h.cfgPath() + ": permission denied" }},
		{func(h *harness) { os.MkdirAll(h.cfgPath(), 0o755) },
			func(h *harness) string { return "read " + h.cfgPath() + ": is a directory" }},
		{func(h *harness) {
			f := filepath.Join(h.root, "file")
			os.WriteFile(f, nil, 0o644)
			h.env["XDG_CONFIG_HOME"] = f
		}, func(h *harness) string {
			return "open " + filepath.Join(h.root, "file", "koya", "config") + ": not a directory"
		}},
		{func(h *harness) { h.config(long) }, func(*harness) string { return "bufio.Scanner: token too long" }},
		{func(h *harness) { h.config("foo", long) }, func(h *harness) string { return h.cfgPath() + ":1: 「キー = 値」の形で書いてください" }},
	}
	for i, c := range cases {
		if i == 0 && os.Geteuid() == 0 {
			continue // root はモード 000 でも読める
		}
		h := newHarness(t)
		c.setup(h)
		expectErr(t, h.run(noGPU(opts("base", "true"))), c.want(h))
	}
	h := newHarness(t)
	h.mustRun(noGPU(opts("base", "true")))
	logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
	if len(h.fe.calls) == 0 {
		t.Fatal("podman が呼ばれない")
	}
}

func TestAC_0002_06_LineParsing(t *testing.T) {
	h := newHarness(t)
	d := filepath.Join(h.root, "D")
	os.MkdirAll(d, 0o755)
	os.MkdirAll(filepath.Dir(h.cfgPath()), 0o755)
	os.WriteFile(h.cfgPath(), []byte("# 設定\r\n\r\n   home.linux.dir   =   "+d+"/a=b   # 置き場所\r\nhome.enable=base\r\npkg-cache = off\r\n"), 0o644)
	h.mustRun(noGPU(opts("base", "true")))
	_, err := os.Stat(filepath.Join(d, "a=b", "base"))
	logActual(t, "永続ホームを調べたエラー", err)
	if err != nil {
		t.Fatal(err)
	}
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if strings.Contains(strings.Join(h.fe.runArgs(), " "), "/var/cache/koya") {
		t.Fatal(h.fe.runArgs())
	}
}

func TestAC_0002_07_LineNumberCountsBlankAndComment(t *testing.T) {
	h := newHarness(t)
	h.config("# コメント", "", "home.scope shared")
	expectErr(t, h.run(noGPU(opts("base", "true"))), h.cfgPath()+":3: 「キー = 値」の形で書いてください")
}

func TestAC_0002_08_KeyErrors(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  string
	}{
		{[]string{"home.dirr = /tmp/x"}, `1: 不明なキー "home.dirr"`},
		{[]string{"= x"}, `1: 不明なキー ""`},
		{[]string{"\ufeffgpu = off"}, `1: 不明なキー "\ufeffgpu"`},
		{[]string{"home.scope = Shared"}, "1: home.scope は shared か project です"},
		{[]string{"gpu = yes"}, "1: gpu は auto・on・off のどれかです"},
		{[]string{"pkg-cache = true"}, "1: pkg-cache は on か off です"},
		{[]string{"gpu = yes", "pkg-cache = true"}, "1: gpu は auto・on・off のどれかです"},
		{[]string{`gpu = "off"`}, "1: gpu は auto・on・off のどれかです"},
	} {
		h := newHarness(t)
		h.config(c.lines...)
		expectErr(t, h.run(noGPU(opts("base", "true"))), h.cfgPath()+":"+c.want)
	}
}

func TestAC_0002_09_LegacyHomeDirConflict(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  string
	}{
		{[]string{"home.dir = /tmp/a", "home.dir = /tmp/b", "home.linux.dir = /tmp/c"}, "3: home.dir と home.linux.dir は同じ設定です。home.linux.dir だけを書いてください"},
		{[]string{"home.linux.dir = /tmp/a", "home.dir = /tmp/b"}, "2: home.linux.dir と home.dir は同じ設定です。home.linux.dir だけを書いてください"},
		{[]string{"home.dir = /tmp/a", "home.dir =", "home.linux.dir ="}, "3: home.dir と home.linux.dir は同じ設定です。home.linux.dir だけを書いてください"},
	} {
		h := newHarness(t)
		h.config(c.lines...)
		expectErr(t, h.run(noGPU(opts("base", "true"))), h.cfgPath()+":"+c.want)
	}
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestAC_0002_10_HomeKeys(t *testing.T) {
	run := func(label bool, lines ...string) (*harness, string) {
		h := newHarness(t)
		d := filepath.Join(h.root, "D")
		os.MkdirAll(d, 0o755)
		for i := range lines {
			lines[i] = strings.ReplaceAll(lines[i], "<D>", d)
		}
		h.config(lines...)
		if label {
			h.onPrefix(`image inspect --format {{index .Config.Labels "koya.home"}} localhost/koya/base:latest`, reply{out: "true\n"})
		}
		h.mustRun(noGPU(opts("base", "true")))
		return h, d
	}
	_, d := run(false, "home.linux.dir = <D>/first", "home.linux.dir = <D>/second", "home.enable = base")
	eqs(t, entries(t, d), []string{"second"})
	eqs(t, entries(t, filepath.Join(d, "second")), []string{"base"})
	_, d = run(false, "home.linux.dir = <D>", "home.enable = base", "home.enable = python")
	eqs(t, entries(t, d), nil)
	_, d = run(false, "home.linux.dir = <D>", "home.enable = python, all")
	eqs(t, entries(t, d), []string{"base"})
	_, d = run(false, "home.linux.dir = <D>", "home.enable = Base")
	eqs(t, entries(t, d), nil)
	h, d := run(false, "home.linux.dir = <D>", "home.enable = base", "home.scope = project")
	eqs(t, entries(t, d), []string{h.name("base")})
	_, d = run(true, "home.linux.dir = <D>", "home.enable = python")
	eqs(t, entries(t, d), []string{"base"})
}

func TestAC_0002_11_GpuOffInConfig(t *testing.T) {
	h := newHarness(t)
	h.gpu = func() (*domain.GpuDetection, error) {
		return &domain.GpuDetection{Devices: []string{"/dev/dri"}}, nil
	}
	h.config("gpu = off")
	h.mustRun(opts("base", "true"))
	logActual(t, "GPU を探した回数", h.gpuCalls)
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if h.gpuCalls != 0 || strings.Contains(h.stderr.String(), "koya: GPU（") || contains(h.fe.runArgs(), "--device") {
		t.Fatal(h.stderr.String(), h.fe.runArgs())
	}
}

func TestAC_0002_12_TildeExpansion(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  func(h *harness, w string) []string
	}{
		{[]string{"home.linux.dir = ~/kh/", "home.enable = all", "pkg-cache.linux.dir = ~"},
			func(h *harness, _ string) []string {
				return []string{filepath.Join(h.home, "kh", "base"), filepath.Join(h.home, "base")}
			}},
		{[]string{"home.linux.dir = ~foo/x", "home.enable = base", "pkg-cache = off"},
			func(_ *harness, w string) []string { return []string{filepath.Join(w, "~foo", "x", "base")} }},
		{[]string{"home.linux.dir = rel", "home.enable = base", "pkg-cache = off"},
			func(_ *harness, w string) []string { return []string{filepath.Join(w, "rel", "base")} }},
	} {
		h := newHarness(t)
		w := filepath.Join(h.root, "W")
		os.MkdirAll(w, 0o755)
		h.wd = w
		t.Chdir(w)
		h.config(c.lines...)
		h.mustRun(noGPU(opts("base", "true")))
		for _, p := range c.want(h, w) {
			_, err := os.Stat(p)
			logActual(t, "ディレクトリ "+p+" を調べたエラー", err)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAC_0002_15_EmptyRoots(t *testing.T) {
	h := newHarness(t)
	h.config("home.linux.dir =")
	o := noPkg(noGPU(opts("base", "true")))
	o.Home = true
	expectErr(t, h.run(o), "永続ホームの置き場所が決められません（設定ファイルに home.linux.dir を書いてください）")
	h = newHarness(t)
	h.config("pkg-cache.linux.dir =")
	expectErr(t, h.run(noGPU(opts("base", "true"))), "パッケージのキャッシュの置き場所が決められません（設定ファイルに pkg-cache.linux.dir を書くか、--no-pkg-cache を付けてください）")
	h.reset()
	h.mustRun(noPkg(noGPU(opts("base", "true"))))
}

func TestAC_0002_16_DefaultsFromHome(t *testing.T) {
	h := newHarness(t)
	h.env = map[string]string{"HOME": h.home}
	h.wd = filepath.Join(h.home, "w")
	os.MkdirAll(h.wd, 0o755)
	h.mustRun(noGPU(opts("base", "true")))
	_, err := os.Stat(filepath.Join(h.home, ".cache", "koya", "pkg-cache", "base"))
	logActual(t, "パッケージのキャッシュを調べたエラー", err)
	if err != nil {
		t.Fatal(err)
	}
	_, err = os.Stat(filepath.Join(h.home, ".local"))
	logActual(t, ".local を調べたエラー", err)
	if err == nil {
		t.Fatal(".local が作られた")
	}
	os.RemoveAll(filepath.Join(h.home, ".cache"))
	h.reset()
	o := noGPU(opts("base", "true"))
	o.Home = true
	h.mustRun(o)
	for _, p := range []string{filepath.Join(h.home, ".local", "share", "koya", "home", "base"), filepath.Join(h.home, ".cache", "koya", "pkg-cache", "base")} {
		_, err := os.Stat(p)
		logActual(t, "ディレクトリ "+p+" を調べたエラー", err)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestAC_0002_17_XdgDefaults(t *testing.T) {
	h := newHarness(t)
	o := noGPU(opts("base", "true"))
	o.Home = true
	h.mustRun(o)
	for _, p := range []string{filepath.Join(h.data, "koya", "home", "base"), filepath.Join(h.cache, "koya", "pkg-cache", "base")} {
		_, err := os.Stat(p)
		logActual(t, "ディレクトリ "+p+" を調べたエラー", err)
		if err != nil {
			t.Fatal(err)
		}
	}
	h.env["XDG_CACHE_HOME"] = "cache"
	expectErr(t, h.run(noGPU(opts("base", "true"))), domain.ErrNoPkgCacheRoot.Error())
	h.mustRun(noPkg(noGPU(opts("base", "true"))))
}

func TestAC_0002_18_DefaultsPerOS(t *testing.T) {
	h := newHarness(t)
	def := func(goos string, env map[string]string) []string {
		h.svc.GOOS = goos
		h.env = env
		e := h.svc.osEnv()
		return []string{e.DefaultHomeDir(), e.DefaultPkgCacheDir()}
	}
	eqv(t, strings.Join(def("windows", map[string]string{"LOCALAPPDATA": `C:\Users\me\AppData\Local`}), "|"),
		`C:\Users\me\AppData\Local\koya\home|C:\Users\me\AppData\Local\koya\pkg-cache`)
	eqv(t, strings.Join(def("windows", map[string]string{"USERPROFILE": `C:\Users\me`}), "|"), `C:\Users\me\.local\share\koya\home|`)
	eqv(t, strings.Join(def("windows", map[string]string{}), "|"), "|")
	eqv(t, strings.Join(def("darwin", map[string]string{"HOME": "/Users/me"}), "|"), "/Users/me/.local/share/koya/home|/Users/me/Library/Caches/koya/pkg-cache")
	eqv(t, strings.Join(def("linux", map[string]string{}), "|"), "|")
}

func TestAC_0002_19_EmptyHomeEnable(t *testing.T) {
	h := newHarness(t)
	d := filepath.Join(h.root, "D")
	os.MkdirAll(d, 0o755)
	h.config("home.linux.dir = "+d, "home.enable = base", "home.enable =")
	h.mustRun(noGPU(opts("base", "true")))
	eqs(t, entries(t, d), nil)
}

func TestAC_0002_21_EmptyValuesAreErrors(t *testing.T) {
	for line, want := range map[string]string{
		"home.scope =": "1: home.scope は shared か project です",
		"gpu =":        "1: gpu は auto・on・off のどれかです",
		"pkg-cache =":  "1: pkg-cache は on か off です",
	} {
		h := newHarness(t)
		h.config(line)
		expectErr(t, h.run(noGPU(opts("base", "true"))), h.cfgPath()+":"+want)
	}
}
