//go:build !windows

package application

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
	"github.com/perorin0418/koya/internal/environment/infrastructure"
	profapp "github.com/perorin0418/koya/internal/profile/application"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

// reply は偽のエンジンの応答。
type reply struct {
	out    string
	stderr string
	code   int
}

// fakeEngine はプロセスの中で動く偽のエンジン（渡された引数を記録し、handle の応答を返す）。
// 失敗の文は本物（engine の infrastructure.Runner）と同じ「<ファイル名> <最初の引数>: <標準エラー>」にする。
type fakeEngine struct {
	bin    string
	prefix []string
	calls  [][]string
	handle func(args []string) (reply, bool)
	// command は使い捨てのコンテナに入る exec の子プロセス（nil なら true を動かす）。
	command func(args []string) *exec.Cmd
	execErr error
}

func (f *fakeEngine) record(args []string) {
	f.calls = append(f.calls, append(append([]string(nil), f.prefix...), args...))
}

func (f *fakeEngine) Output(args ...string) (string, error) {
	f.record(args)
	rep := reply{}
	if f.handle != nil {
		rep, _ = f.handle(args)
	}
	if rep.code != 0 {
		msg := strings.TrimSpace(rep.stderr)
		if msg == "" {
			msg = fmt.Sprintf("exit status %d", rep.code)
		}
		return rep.out, fmt.Errorf("%s %s: %s", f.bin, args[0], msg)
	}
	return rep.out, nil
}
func (f *fakeEngine) Quiet(args ...string) error { _, err := f.Output(args...); return err }
func (f *fakeEngine) Run(args ...string) error {
	if _, err := f.Output(args...); err != nil {
		return fmt.Errorf("%s %s に失敗しました: %w", f.bin, args[0], err)
	}
	return nil
}
func (f *fakeEngine) Command(args ...string) *exec.Cmd {
	f.record(args)
	if f.command != nil {
		return f.command(args)
	}
	return exec.Command("true")
}

// Exec は常駐のコンテナに入る exec を記録する（本物はプロセスを置き換えて戻らない）。
func (f *fakeEngine) Exec(args ...string) error {
	f.record(args)
	return f.execErr
}

// joined は記録した呼び出しを、引数を空白でつないだ行にする。
func (f *fakeEngine) joined() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

// find は、先頭が prefix の呼び出しを返す（無ければ nil）。
func (f *fakeEngine) find(prefix ...string) [][]string {
	var out [][]string
	for _, c := range f.calls {
		if len(c) >= len(prefix) && strings.Join(c[:len(prefix)], "\x00") == strings.Join(prefix, "\x00") {
			out = append(out, c)
		}
	}
	return out
}

// has は、引数を空白でつないだ行が s で始まる呼び出しがあるかを返す。
func (f *fakeEngine) has(s string) bool {
	for _, l := range f.joined() {
		if strings.HasPrefix(l, s) {
			return true
		}
	}
	return false
}

// last は最後の呼び出し。
func (f *fakeEngine) last() []string {
	if len(f.calls) == 0 {
		return nil
	}
	return f.calls[len(f.calls)-1]
}

// runArgs は作成の run の引数（無ければ nil）。
func (f *fakeEngine) runArgs() []string {
	r := f.find("run")
	if len(r) == 0 {
		return nil
	}
	return r[len(r)-1]
}

// harness は koya run などをプロセスの中で動かす検査の道具（FEAT-0004 の AC-0004-01 の共通の前提）。
type harness struct {
	t        *testing.T
	root     string
	home     string
	wd       string
	cfgHome  string
	data     string
	cache    string
	env      map[string]string
	fe       *fakeEngine
	svc      *Service
	stdout   bytes.Buffer
	stderr   bytes.Buffer
	kind     engdomain.EngineKind
	rootless bool
	// container は container inspect に返す行（空なら失敗する）。
	container string
	// handlers は、前から順に当てはまるものの応答を返す（当てはまらなければ既定の応答）。
	handlers []func(args []string) (reply, bool)
	gpuCalls int
	gpu      func() (*domain.GpuDetection, error)
	hashes   map[string]string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	h := &harness{t: t, root: root, home: filepath.Join(root, "home", "me"), kind: engdomain.Podman, hashes: map[string]string{}}
	h.wd = filepath.Join(h.home, "proj")
	h.cfgHome = filepath.Join(root, "cfg")
	h.data = filepath.Join(root, "data")
	h.cache = filepath.Join(root, "cache")
	for _, d := range []string{h.wd, h.cfgHome} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h.env = map[string]string{"HOME": h.home, "XDG_CONFIG_HOME": h.cfgHome, "XDG_DATA_HOME": h.data, "XDG_CACHE_HOME": h.cache}
	h.fe = &fakeEngine{bin: "podman"}
	h.fe.handle = h.respond
	h.gpu = func() (*domain.GpuDetection, error) { return nil, domain.ErrNoGpuDevice }
	h.svc = &Service{
		GOOS:   goruntime.GOOS,
		Getenv: func(k string) string { return h.env[k] },
		Getwd:  func() (string, error) { return h.wd, nil },
		Account: func() (domain.HostAccount, error) {
			return domain.HostAccount{Username: "me", Uid: "1000", Gid: "1000", HomeDir: h.home}, nil
		},
		Stdin:           strings.NewReader(""),
		Stdout:          &h.stdout,
		Stderr:          &h.stderr,
		StdinTTY:        func() bool { return false },
		StdoutTTY:       func() bool { return false },
		MkdirAll:        os.MkdirAll,
		ReadProfileName: infrastructure.ReadProfileName,
		LoadConfig:      infrastructure.LoadConfig,
		DetectGPU:       func() (*domain.GpuDetection, error) { h.gpuCalls++; return h.gpu() },
		LookupIP:        func(string) ([]net.IP, error) { return nil, errors.New("no lookup") },
		ReadPassword:    func() (string, error) { return "", errors.New("no password") },
		Pid:             func() int { return 4242 },
		IgnoreInterrupt: func() {},
		LinuxEngine: func() (*engapp.Engine, error) {
			e := engapp.NewDetectedEngine(h.fe, h.kind)
			e.Stderr = &h.stderr
			return e, nil
		},
		EnsureWindowsEngine: func(func() (engdomain.WindowsBase, error)) (*engapp.Engine, error) {
			return nil, engdomain.ErrNotWindows
		},
		AttachWindowsEngine: func() (*engapp.Engine, error) { return nil, engdomain.ErrNotWindows },
		WindowsBase:         func() (profdomain.WindowsBase, error) { return profdomain.WindowsBase{}, engdomain.ErrNotWindows },
		NewStore:            profapp.NewStore,
	}
	return h
}

// on は応答を足す（先に足したものが優先）。
func (h *harness) on(f func(args []string) (reply, bool)) { h.handlers = append(h.handlers, f) }

// onPrefix は、引数を空白でつないだ行が prefix で始まる呼び出しに rep を返す。
func (h *harness) onPrefix(prefix string, rep reply) {
	h.on(func(args []string) (reply, bool) {
		return rep, strings.HasPrefix(strings.Join(args, " "), prefix)
	})
}

// onContains は、引数のどれかが s と等しい呼び出しに rep を返す。
func (h *harness) onArg(s string, rep reply) {
	h.on(func(args []string) (reply, bool) {
		for _, a := range args {
			if a == s {
				return rep, true
			}
		}
		return reply{}, false
	})
}

// hashOf はプロファイルの今の内容のハッシュ。
func (h *harness) hashOf(profile string) string {
	if v, ok := h.hashes[profile]; ok {
		return v
	}
	env := h.svc.osEnv()
	hs, err := profapp.NewStore(profdomain.LinuxSettings(), env.ConfigDir()).Hash(profile)
	if err != nil {
		h.t.Fatalf("ハッシュ %s: %v", profile, err)
	}
	h.hashes[profile] = string(hs)
	return string(hs)
}

func (h *harness) respond(args []string) (reply, bool) {
	for _, f := range h.handlers {
		if rep, ok := f(args); ok {
			return rep, true
		}
	}
	switch {
	case args[0] == "info":
		if h.kind == engdomain.Podman {
			return reply{out: fmt.Sprintf("%v\n", h.rootless)}, true
		}
		if h.rootless {
			return reply{out: "[\"name=rootless\"]\n"}, true
		}
		return reply{out: "[]\n"}, true
	case len(args) == 5 && args[0] == "image" && args[1] == "inspect" && args[3] == `{{index .Config.Labels "koya.hash"}}`:
		p := strings.TrimSuffix(strings.TrimPrefix(args[4], "localhost/koya/"), ":latest")
		return reply{out: h.hashOf(p) + "\n"}, true
	case args[0] == "container" && args[1] == "inspect" && len(args) == 5:
		if h.container == "" {
			return reply{code: 1, stderr: "no such container"}, true
		}
		return reply{out: h.container}, true
	}
	return reply{}, true
}

// name は作業ディレクトリとプロファイルから決まるコンテナの名前。
func (h *harness) name(profile string) string {
	return string(domain.NewContainerNameFor(h.svc.ops(), profile, domain.WorkDir(h.wd)))
}

// running は container inspect に返すコンテナの行を決める。
func (h *harness) existing(profile, status, hash, opts string) {
	h.container = strings.Join([]string{"/" + h.name(profile), profile, h.wd, status, hash, opts}, "\t") + "\n"
}

// config は設定ファイルを書く。
func (h *harness) config(lines ...string) {
	dir := filepath.Join(h.cfgHome, "koya")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// userProfile は利用者のプロファイルを置く（FROM scratch だけの Dockerfile）。
func (h *harness) userProfile(name string) {
	dir := filepath.Join(h.cfgHome, "koya", "profiles-linux", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// run は koya run を動かす（コマンドラインの代わりに RunOptions を渡す）。
func (h *harness) run(o RunOptions) error {
	h.t.Helper()
	return h.svc.Run(o)
}

// mustRun は koya run がエラーなく終わることを確かめる。
func (h *harness) mustRun(o RunOptions) {
	h.t.Helper()
	if err := h.svc.Run(o); err != nil {
		h.t.Fatalf("エラー: %v\n標準エラー:\n%s", err, h.stderr.String())
	}
}

// reset は記録と出力を消す。
func (h *harness) reset() {
	h.fe.calls = nil
	h.stdout.Reset()
	h.stderr.Reset()
	h.gpuCalls = 0
}

// opts は RunOptions を作る（profile が空なら位置引数なし）。
func opts(profile string, cmd ...string) RunOptions {
	o := RunOptions{Command: cmd}
	if profile != "" {
		o.Profiles = []string{profile}
	}
	return o
}

// logActual は、判定に使う実際の値を「実際: <項目>=<値>」の行で出す（sdh が受領証に合格の根拠として残す）。
// 改行を含む値は actualMulti で複数行に、それ以外の文字列は %q、それ以外は %#v で書く。長いときは、長さ・SHA-256・先頭だけにする。
func logActual(t *testing.T, label string, v any) {
	t.Helper()
	t.Logf("実際: %s=%s", label, actualText(v))
}

func actualText(v any) string {
	// 改行を含む値は複数行にする（長くても縮めない。受領証に残る長さは sdh が切る）
	if m, ok := actualMulti(v); ok {
		return m
	}
	var s string
	switch x := v.(type) {
	case string:
		s = fmt.Sprintf("%q", x)
	case error:
		if x == nil {
			s = "<nil>"
		} else {
			s = fmt.Sprintf("%q", x.Error())
		}
	case []string:
		s = fmt.Sprintf("%q", x)
	default:
		s = fmt.Sprintf("%#v", v)
	}
	if len(s) <= 600 {
		return s
	}
	sum := sha256.Sum256([]byte(s))
	head := []rune(s)
	if len(head) > 200 {
		head = head[:200]
	}
	return fmt.Sprintf("（長さ %d バイト、sha256 %x、先頭 %s…）", len(s), sum[:8], string(head))
}

func expectErr(t *testing.T, err error, want string) {
	t.Helper()
	logActual(t, "エラー", err)
	if err == nil {
		t.Fatalf("エラーにならない（期待: %q）", want)
	}
	if err.Error() != want {
		t.Fatalf("エラー:\n got  %q\n want %q", err.Error(), want)
	}
}

func contains(ss []string, seq ...string) bool {
	for i := 0; i+len(seq) <= len(ss); i++ {
		ok := true
		for j := range seq {
			if ss[i+j] != seq[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
