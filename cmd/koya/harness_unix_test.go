//go:build !windows

package main

// CLI 全体を動かす受入基準の検査の道具。
// go build した koya を一時ディレクトリで動かし、PATH には偽のエンジン（引数を記録するシェルのスクリプト）だけを置く。

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	envdomain "github.com/perorin0418/koya/internal/environment/domain"
	profapp "github.com/perorin0418/koya/internal/profile/application"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

var (
	buildDir  string
	buildMu   sync.Mutex
	builds    = map[string]string{}
	apiServer *httptest.Server
	apiMu     sync.Mutex
	apiHandle http.HandlerFunc
	apiHits   []string
)

func TestMain(m *testing.M) {
	d, err := os.MkdirTemp("", "koya-cli-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	buildDir = d
	// 偽の API のサーバーは 1 つだけ立て、検査ごとに応答を差し替える（<API の基点> は -X main.apiBase で koya に埋め込むため）
	apiServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiMu.Lock()
		apiHits = append(apiHits, r.URL.Path)
		h := apiHandle
		apiMu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	code := m.Run()
	apiServer.Close()
	os.RemoveAll(d)
	os.Exit(code)
}

// setAPI は偽の API のサーバーの応答を決め、受けた要求の記録を空にする。
func setAPI(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	apiMu.Lock()
	apiHandle, apiHits = h, nil
	apiMu.Unlock()
	t.Cleanup(func() {
		apiMu.Lock()
		apiHandle, apiHits = nil, nil
		apiMu.Unlock()
	})
}

// apiRequests は偽の API のサーバーが受けた要求のパス。
func apiRequests() []string {
	apiMu.Lock()
	defer apiMu.Unlock()
	return append([]string(nil), apiHits...)
}

// logAPI は判定に使う、偽の API のサーバーが受けた要求のパス（受けた順）を出す。
func logAPI(t *testing.T) {
	t.Helper()
	t.Logf("実際: API への要求=%s", actualQ(apiRequests()))
}

func resetAPIHits() {
	apiMu.Lock()
	apiHits = nil
	apiMu.Unlock()
}

// releaseJSON は最新のリリースとして tag と assets を返す応答。
func releaseJSON(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/perorin0418/koya/releases/latest" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	}
}

func latestTag(tag string) http.HandlerFunc {
	return releaseJSON(`{"tag_name":"` + tag + `","assets":[]}`)
}

// koyaBin は、version を -X main.version で埋め込み（空なら埋め込まない）、<API の基点> を偽の API のサーバーにした koya を返す。
// どれも -buildvcs=false でビルドする（埋め込まなければ版は dev）。
func koyaBin(t *testing.T, version string) string {
	t.Helper()
	buildMu.Lock()
	defer buildMu.Unlock()
	if p, ok := builds[version]; ok {
		return p
	}
	name := "koya-" + strings.NewReplacer("+", "_", "/", "_").Replace(version)
	if version == "" {
		name = "koya-dev"
	}
	out := filepath.Join(buildDir, name, "koya")
	ld := "-X main.apiBase=" + apiServer.URL + "/"
	if version != "" {
		ld += " -X main.version=" + version
	}
	cmd := exec.Command("go", "build", "-buildvcs=false", "-ldflags", ld, "-o", out, ".")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	builds[version] = out
	return out
}

// cli は 1 つの検査の一時ディレクトリ（ホーム・設定・作業ディレクトリ・偽のエンジンの置き場所）。
type cli struct {
	t    *testing.T
	bin  string // koya の実行ファイル
	root string
	home string
	wd   string
	path string // PATH（偽のエンジンの置き場所だけ）
	env  map[string]string
}

// newCLI は、版 v0.3.0 を埋め込んだ koya と、空の設定・データ・キャッシュ、ホームの下の作業ディレクトリ proj を用意する。
func newCLI(t *testing.T) *cli {
	t.Helper()
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	c := &cli{t: t, bin: koyaBin(t, "v0.3.0"), root: root}
	c.home = filepath.Join(root, "home")
	c.wd = filepath.Join(c.home, "proj")
	c.path = filepath.Join(root, "bin")
	for _, d := range []string{c.wd, c.path, c.cfg(), c.data(), c.cache()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c.env = map[string]string{
		"HOME":            c.home,
		"PATH":            c.path,
		"XDG_CONFIG_HOME": c.cfg(),
		"XDG_DATA_HOME":   c.data(),
		"XDG_CACHE_HOME":  c.cache(),
	}
	return c
}

func (c *cli) cfg() string   { return filepath.Join(c.root, "cfg") }
func (c *cli) data() string  { return filepath.Join(c.root, "data") }
func (c *cli) cache() string { return filepath.Join(c.root, "cache") }

// write は root からの相対パス rel にファイルを書く（フォルダーも作る）。
func (c *cli) write(rel, content string) string {
	c.t.Helper()
	p := rel
	if !filepath.IsAbs(rel) {
		p = filepath.Join(c.root, rel)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		c.t.Fatal(err)
	}
	return p
}

func (c *cli) environ() []string {
	var env []string
	for k, v := range c.env {
		env = append(env, k+"="+v)
	}
	return env
}

// command は koya を作業ディレクトリで動かすコマンドを作る。
func (c *cli) command(args ...string) *exec.Cmd {
	cmd := exec.Command(c.bin, args...)
	cmd.Dir = c.wd
	cmd.Env = c.environ()
	return cmd
}

type result struct {
	stdout, stderr string
	code           int
}

// run は koya を動かし、標準出力・標準エラー・終了コードを返す（標準入力は空）。
func (c *cli) run(args ...string) result {
	c.t.Helper()
	return runCmd(c.t, c.command(args...))
}

func runCmd(t *testing.T, cmd *exec.Cmd) result {
	t.Helper()
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	r := result{stdout: so.String(), stderr: se.String()}
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("%v: %v", cmd.Args, err)
	}
	return r
}

// log は判定に使う実際の終了コード・標準出力・標準エラーを、受入基準の根拠としてテストの出力に出す。
func (r result) log(t *testing.T) {
	t.Helper()
	t.Logf("実際: 終了コード=%d", r.code)
	t.Logf("実際: 標準出力=%s", actualQ(r.stdout))
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
}

// logCalls は判定に使う、偽のエンジン name に渡された引数（呼ばれた順）を出す。
func logCalls(t *testing.T, name string, calls [][]string) {
	t.Helper()
	t.Logf("実際: エンジン %s に渡した引数=%s", name, actualQ(lines(calls)))
}

// expect は終了コード・標準出力・標準エラーをちょうどの値と比べる。
func (r result) expect(t *testing.T, code int, stdout, stderr string) {
	t.Helper()
	r.log(t)
	if r.code != code || r.stdout != stdout || r.stderr != stderr {
		t.Errorf("終了コード %d・標準出力 %q・標準エラー %q\nほしいのは 終了コード %d・標準出力 %q・標準エラー %q", r.code, r.stdout, r.stderr, code, stdout, stderr)
	}
}

func (r result) expectErr(t *testing.T, stderr string) {
	t.Helper()
	r.expect(t, 1, "", stderr)
}

// --- 偽のエンジン ---

// rule は偽のエンジンの応答の決まり。pattern は "$*"（引数を空白でつないだもの）に当てる sh の case のパターン、
// body は当たったときに動かす sh の処理（exit しなければ、続けて既定の応答をする）。
type rule struct{ pattern, body string }

// fake は PATH に偽のエンジン name を置く。呼ばれるたびに引数を記録し、rules、続けて既定の応答で答える。
// 既定の応答：info は false、build は -t のイメージの koya.hash の目印を覚える、image inspect の koya.hash の書式は覚えた値（無ければ終了コード 1）、
// 書式の無い image inspect は覚えたイメージなら成功（無ければ終了コード 1）、container inspect は終了コード 1（コンテナが無い）、ほかは何も出さずに成功。
func (c *cli) fake(name string, rules ...rule) string {
	return c.fakeAt(c.path, name, rules...)
}

func (c *cli) fakeAt(dir, name string, rules ...rule) string {
	c.t.Helper()
	p := filepath.Join(dir, name)
	st := p + ".state"
	if err := os.MkdirAll(st, 0o755); err != nil {
		c.t.Fatal(err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#!/bin/sh\nLOG='%s.log'\nST='%s'\n", p, st)
	b.WriteString("for a in \"$@\"; do printf '%s\\037' \"$a\" >> \"$LOG\"; done; printf '\\036' >> \"$LOG\"\n")
	b.WriteString("eval \"last=\\${$#}\"\n")
	b.WriteString("case \"$*\" in\n")
	for _, r := range rules {
		fmt.Fprintf(&b, "%s)\n%s\n;;\n", r.pattern, r.body)
	}
	b.WriteString("esac\n")
	b.WriteString(`case "$1" in
info) echo false ;;
build)
  img=; hash=; prev=
  for a in "$@"; do
    case "$prev" in -t) img=$a ;; esac
    case "$a" in koya.hash=*) hash=${a#koya.hash=} ;; esac
    prev=$a
  done
  if [ -n "$img" ]; then /bin/mkdir -p "$ST/${img%/*}"; printf '%s\n' "$hash" > "$ST/$img"; fi ;;
image)
  if [ "$2" = inspect ]; then
    case "$*" in
    *koya.hash*) if [ -f "$ST/$last" ]; then read -r h < "$ST/$last"; printf '%s\n' "$h"; exit 0; fi; exit 1 ;;
    *--format*) exit 0 ;;
    esac
    if [ -f "$ST/$last" ]; then exit 0; fi
    exit 1
  fi ;;
container) if [ "$2" = inspect ]; then exit 1; fi ;;
esac
exit 0
`)
	if err := os.WriteFile(p, []byte(b.String()), 0o755); err != nil {
		c.t.Fatal(err)
	}
	return p
}

// built は偽のエンジン name に、プロファイル profile のイメージが今の内容のハッシュでビルド済みだと覚えさせ、そのハッシュを返す。
func (c *cli) built(name, profile string) string {
	c.t.Helper()
	h := c.hash(profile)
	p := filepath.Join(c.path, name+".state", "localhost", "koya", profile+":latest")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(h+"\n"), 0o644); err != nil {
		c.t.Fatal(err)
	}
	return h
}

// hash は Linux コンテナ用のプロファイル profile の今の内容のハッシュ（設定ディレクトリの利用者のプロファイルも見る）。
func (c *cli) hash(profile string) string {
	c.t.Helper()
	h, err := profapp.NewStore(profdomain.LinuxSettings(), filepath.Join(c.env["XDG_CONFIG_HOME"], "koya")).Hash(profile)
	if err != nil {
		c.t.Fatal(err)
	}
	return string(h)
}

// calls は偽のエンジン name に渡された引数を、呼ばれた順に返す。
func (c *cli) calls(name string) [][]string {
	c.t.Helper()
	return readCalls(c.t, filepath.Join(c.path, name))
}

func readCalls(t *testing.T, bin string) [][]string {
	t.Helper()
	b, err := os.ReadFile(bin + ".log")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, rec := range strings.Split(strings.TrimSuffix(string(b), "\x1e"), "\x1e") {
		var args []string
		if rec != "" {
			args = strings.Split(strings.TrimSuffix(rec, "\x1f"), "\x1f")
		}
		out = append(out, args)
	}
	return out
}

// lines は呼ばれた引数を、空白でつないだ行にする。
func lines(calls [][]string) []string {
	var out []string
	for _, c := range calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

// clearCalls は記録を消す。
func (c *cli) clearCalls(name string) {
	_ = os.Remove(filepath.Join(c.path, name) + ".log")
}

// noCalls は偽のエンジンに何も出していないことを確かめる。
func (c *cli) noCalls(name string) {
	c.t.Helper()
	got := c.calls(name)
	c.t.Logf("実際: 偽の %s に出したコマンド=%s", name, actualQ(lines(got)))
	if len(got) != 0 {
		c.t.Errorf("偽の %s に出したコマンド %q（何も出さないはず）", name, lines(got))
	}
}

// hasCall は、prefix で始まる呼び出しがあればその位置を返す（無ければ -1）。
func hasCall(calls [][]string, prefix ...string) int {
	for i, c := range calls {
		if len(c) >= len(prefix) && strings.Join(c[:len(prefix)], "\x00") == strings.Join(prefix, "\x00") {
			return i
		}
	}
	return -1
}

// countCalls は prefix で始まる呼び出しの数。
func countCalls(calls [][]string, prefix ...string) int {
	n := 0
	for _, c := range calls {
		if len(c) >= len(prefix) && strings.Join(c[:len(prefix)], "\x00") == strings.Join(prefix, "\x00") {
			n++
		}
	}
	return n
}

// containerName は作業ディレクトリ wd とプロファイルのコンテナの名前（E2E-0012）を、koya ls の出力から求めずに計算する。
func containerName(profile, wd string) string {
	return string(envdomain.NewContainerName(profile, envdomain.WorkDir(wd)))
}

// waitFile はファイルができるまで待つ。
func waitFile(t *testing.T, p string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(p); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s ができません", p)
}

// matchLine は s のどれかの行が正規表現 re に合うかを返す。
func matchLine(s, re string) bool {
	r := regexp.MustCompile(re)
	for _, l := range strings.Split(s, "\n") {
		if r.MatchString(l) {
			return true
		}
	}
	return false
}

// signalOf は終了したプロセスを終わらせたシグナル（無ければ 0）。
func signalOf(err error) syscall.Signal {
	if ee, ok := err.(*exec.ExitError); ok {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return ws.Signal()
		}
	}
	return 0
}
