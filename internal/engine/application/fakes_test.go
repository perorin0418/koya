package application

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/perorin0418/koya/internal/engine/domain"
)

// reply は偽のエンジンの応答。
type reply struct {
	out    string
	stderr string
	code   int
}

// recorder はプロセスの中で動く偽のエンジン（渡された引数を記録し、handle の応答を返す）。
// 失敗の文は本物と同じ「<ファイル名> <先頭に付ける引数を除いた最初の引数>: <標準エラー>」にする。
type recorder struct {
	bin    string   // 実行ファイルのファイル名（docker.exe など）
	prefix []string // 先頭に付ける引数
	calls  [][]string
	handle func(args []string) reply
}

func (r *recorder) Output(args ...string) (string, error) {
	r.calls = append(r.calls, append(append([]string(nil), r.prefix...), args...))
	rep := reply{}
	if r.handle != nil {
		rep = r.handle(args)
	}
	if rep.code != 0 {
		msg := strings.TrimSpace(rep.stderr)
		if msg == "" {
			msg = fmt.Sprintf("exit status %d", rep.code)
		}
		return rep.out, fmt.Errorf("%s %s: %s", r.bin, args[0], msg)
	}
	return rep.out, nil
}
func (r *recorder) Quiet(args ...string) error { _, err := r.Output(args...); return err }
func (r *recorder) Run(args ...string) error {
	if _, err := r.Output(args...); err != nil {
		return fmt.Errorf("%s %s に失敗しました: %w", r.bin, args[0], err)
	}
	return nil
}
func (r *recorder) Command(args ...string) *exec.Cmd { return nil }
func (r *recorder) Exec(args ...string) error        { return errors.New("exec") }

// joined は記録した呼び出しを、引数を空白でつないだ行にする。
func (r *recorder) joined() []string {
	var out []string
	for _, c := range r.calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

// newWindowsRecorder は Windows コンテナ用のエンジンの偽物（docker.exe。先頭に -H npipe:////./pipe/koya_docker）。
func newWindowsRecorder(handle func([]string) reply) (*Engine, *recorder) {
	r := &recorder{bin: "docker.exe", prefix: domain.WindowsEnginePrefix(), handle: handle}
	return NewEngine(r, domain.Docker, false, true), r
}

// fakeServices はサービスの操作の偽物。
type fakeServices struct {
	states   map[string][]uint32 // 名前ごとに、State が呼ばれるたびに前から返す状態の値（最後の値はくり返す）
	missing  map[string]bool
	stateErr map[string]error
	startErr error
	stopErr  error
	stuck    bool // 止めるよう頼まれても状態を変えない
	log      []string
}

func (f *fakeServices) State(name string) (uint32, bool, error) {
	f.log = append(f.log, "state "+name)
	if err := f.stateErr[name]; err != nil {
		return 0, false, err
	}
	if f.missing[name] {
		return 0, false, nil
	}
	s := f.states[name]
	if len(s) == 0 {
		return 0, false, nil
	}
	v := s[0]
	if len(s) > 1 {
		f.states[name] = s[1:]
	}
	return v, true, nil
}
func (f *fakeServices) Start(name string) error {
	f.log = append(f.log, "start "+name)
	return f.startErr
}
func (f *fakeServices) Stop(name string) error {
	f.log = append(f.log, "stop "+name)
	if f.stopErr == nil && !f.stuck {
		f.states[name] = []uint32{domain.ServiceStopped}
	}
	return f.stopErr
}

// winFS は Windows のパスを一時ディレクトリの下に写して扱う偽のファイルの操作。
type winFS struct{ root string }

func (w winFS) local(p string) string {
	p = strings.ReplaceAll(p, ":", "")
	return filepath.Join(w.root, filepath.FromSlash(strings.ReplaceAll(p, `\`, "/")))
}
func (w winFS) Stat(n string) (os.FileInfo, error)      { return os.Stat(w.local(n)) }
func (w winFS) MkdirAll(n string, p os.FileMode) error  { return os.MkdirAll(w.local(n), p) }
func (w winFS) Create(n string) (io.WriteCloser, error) { return os.Create(w.local(n)) }
func (w winFS) WriteFile(n string, b []byte, p os.FileMode) error {
	return os.WriteFile(w.local(n), b, p)
}
func (w winFS) Rename(a, b string) error { return os.Rename(w.local(a), w.local(b)) }
func (w winFS) Remove(n string) error    { return os.Remove(w.local(n)) }
func (w winFS) RemoveAll(n string) error { return os.RemoveAll(w.local(n)) }
func (w winFS) Glob(pattern string) ([]string, error) {
	ms, err := filepath.Glob(w.local(pattern))
	var out []string
	for _, m := range ms {
		rel, _ := filepath.Rel(w.root, m)
		rel = strings.ReplaceAll(filepath.ToSlash(rel), "/", `\`)
		out = append(out, rel[:1]+":"+rel[1:])
	}
	return out, err
}
func (w winFS) exists(p string) bool {
	_, err := os.Stat(w.local(p))
	return !errors.Is(err, fs.ErrNotExist)
}
func (w winFS) write(t *testing.T, p, content string) {
	t.Helper()
	l := w.local(p)
	if err := os.MkdirAll(filepath.Dir(l), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
func (w winFS) read(p string) string {
	b, _ := os.ReadFile(w.local(p))
	return string(b)
}

// clock は差し替えた時計（Sleep で進む）。
type clock struct {
	now    time.Time
	sleeps []time.Duration
}

func (c *clock) Now() time.Time        { return c.now }
func (c *clock) Sleep(d time.Duration) { c.sleeps = append(c.sleeps, d); c.now = c.now.Add(d) }

// daemonFixture は OS の操作を差し替えた DaemonService（どの OS でも動く）。
type daemonFixture struct {
	d        *DaemonService
	svc      *fakeServices
	fs       winFS
	clock    *clock
	stderr   *strings.Builder
	elevated [][]string
	execs    [][]string
	engine   *recorder
	admin    bool
	fetched  []string // 取得元に頼んだ URL
}

// roundTrip は HTTP の取得元の差し替え。
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// serveZip は、取得元が z を返し、照合の期待値を z の SHA-256 にする差し替え。
func (f *daemonFixture) serveZip(z []byte) {
	f.d.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		f.fetched = append(f.fetched, r.URL.String())
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(z)), Request: r}, nil
	})}
	sum := sha256.Sum256(z)
	f.d.WantSHA256 = hex.EncodeToString(sum[:])
}

func newDaemonFixture(t *testing.T) *daemonFixture {
	f := &daemonFixture{
		svc:    &fakeServices{states: map[string][]uint32{"vmcompute": {4}}, missing: map[string]bool{}, stateErr: map[string]error{}},
		fs:     winFS{root: t.TempDir()},
		clock:  &clock{now: time.Unix(1000, 0)},
		stderr: &strings.Builder{},
		admin:  true,
	}
	env := map[string]string{"USERDOMAIN": "DOM", "USERNAME": "taro"}
	f.d = &DaemonService{
		Paths:     domain.DaemonPathsFor("", ""),
		Services:  f.svc,
		FS:        f.fs,
		HostBuild: func() (int, error) { return 26100, nil },
		IsAdmin:   func() bool { return f.admin },
		Elevate: func(args ...string) error {
			f.elevated = append(f.elevated, args)
			return nil
		},
		CombinedOutput: func(name string, args ...string) ([]byte, error) {
			f.execs = append(f.execs, append([]string{name}, args...))
			return nil, nil
		},
		HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			f.fetched = append(f.fetched, r.URL.String())
			return nil, errors.New("取得元は差し替えていません")
		})},
		Getenv: func(k string) string { return env[k] },
		Now:    f.clock.Now,
		Sleep:  f.clock.Sleep,
		Stderr: f.stderr,
	}
	f.engine = &recorder{bin: "docker.exe", prefix: domain.WindowsEnginePrefix(), handle: func([]string) reply { return reply{out: "windows\n"} }}
	f.d.Engine = func(p domain.DaemonPaths) *Engine { return NewEngine(f.engine, domain.Docker, false, true) }
	return f
}

func (f *daemonFixture) setEnv(k, v string) {
	old := f.d.Getenv
	f.d.Getenv = func(key string) string {
		if key == k {
			return v
		}
		return old(key)
	}
}

func baseOK() (domain.WindowsBase, error) {
	return domain.WindowsBase{Tag: "ltsc2025", Isolation: "process"}, nil
}
