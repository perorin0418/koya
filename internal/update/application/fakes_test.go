package application

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/perorin0418/koya/internal/update/domain"
	"github.com/perorin0418/koya/internal/update/infrastructure"
)

const latestPath = "/repos/perorin0418/koya/releases/latest"

// fakeServer は、受けた要求（パスと見出し）を記録し、パスごとに決めた応答を返す偽のサーバー。
type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
	routes   map[string]http.HandlerFunc
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{routes: map[string]http.HandlerFunc{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.Clone(r.Context()))
		h, ok := f.routes[r.URL.Path]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeServer) handle(path string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routes[path] = h
}

// body は、path に 200 と本文 s を返すようにする。
func (f *fakeServer) body(path, s string) {
	f.handle(path, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, s) })
}

// status は、path に状態 code を返すようにする。
func (f *fakeServer) status(path string, code int) {
	f.handle(path, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) })
}

func (f *fakeServer) reqs() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*http.Request(nil), f.requests...)
}

func (f *fakeServer) paths() []string {
	var out []string
	for _, r := range f.reqs() {
		out = append(out, r.URL.Path)
	}
	return out
}

// apiBase は、偽の API のサーバーの URL に / を付けたもの（差し替えた <API の基点>）。
func (f *fakeServer) apiBase() string { return f.URL + "/" }

// assetName は、今動いている koya の OS・CPU 向けの配布物の名前（タグ v0.4.0）。
func assetName() string { return domain.AssetName("v0.4.0", goruntime.GOOS, goruntime.GOARCH) }

// makeTarGz は、フォルダー <dir>/ と、その中の通常のファイル koya（中身 content）を入れた tar.gz を作る。
func makeTarGz(t *testing.T, dir, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: dir + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: dir + "/koya", Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// makeZip は、項目 entry（中身 content）だけを入れた zip を作る。
func makeZip(t *testing.T, entry, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(entry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// release は、AC-0012-26 の偽の API のサーバーと偽の配布のサーバー（正しい配布物と checksums.txt）。
type release struct {
	api, dist *fakeServer
	archive   []byte
	sumsURL   string
	assetURL  string
}

// newRelease は、タグ tag のリリースを返す偽のサーバーを立てる。
// 配布物は koya_0.4.0_<GOOS>_<GOARCH>.tar.gz（中は koya_0.4.0_<GOOS>_<GOARCH>/koya、中身 NEWBIN）。
func newRelease(t *testing.T, tag string) *release {
	t.Helper()
	r := &release{api: newFakeServer(t), dist: newFakeServer(t)}
	name := assetName()
	if strings.HasSuffix(name, ".zip") {
		r.archive = makeZip(t, strings.TrimSuffix(name, ".zip")+"/koya.exe", "NEWBIN")
	} else {
		r.archive = makeTarGz(t, strings.TrimSuffix(name, ".tar.gz"), "NEWBIN")
	}
	r.sumsURL = r.dist.URL + "/sums"
	r.assetURL = r.dist.URL + "/asset"
	r.dist.body("/sums", sha256hex(r.archive)+"  "+name+"\n")
	r.dist.handle("/asset", func(w http.ResponseWriter, _ *http.Request) { w.Write(r.archive) })
	r.setAssets(tag, fmt.Sprintf(`[{"name":"checksums.txt","browser_download_url":%q},{"name":%q,"browser_download_url":%q}]`, r.sumsURL, name, r.assetURL))
	return r
}

func (r *release) setAssets(tag, assetsJSON string) {
	r.api.body(latestPath, fmt.Sprintf(`{"tag_name":%q,"assets":%s}`, tag, assetsJSON))
}

// placeKoya は、書き込める一時フォルダー <D> に、中身 OLD・権限 0755 の <D>/koya を置き、<D> と <D>/koya を返す。
func placeKoya(t *testing.T) (string, string) {
	t.Helper()
	d := t.TempDir()
	exe := filepath.Join(d, "koya")
	if err := os.WriteFile(exe, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	return d, exe
}

// result は、本体の更新を 1 回動かした結果。stderr には、入口と同じく、エラーを「koya: <エラーの文>」と改行で足す。
type result struct {
	stdout, stderr string
	code           int
}

// runSelfUpdate は、今の版 cur・<API の基点> apiBase・今の実行ファイル exe（シンボリックリンクはたどる）で
// オプションを読み終えた後の本体の更新を動かす。
func runSelfUpdate(t *testing.T, cur, apiBase, exe string, check, force bool) result {
	t.Helper()
	var out, errb bytes.Buffer
	s := &SelfUpdateService{
		Current:    domain.Version(cur),
		Source:     infrastructure.NewGetter(apiBase, os.Getenv("GITHUB_TOKEN"), domain.SelfUpdateTimeout),
		GOOS:       goruntime.GOOS,
		GOARCH:     goruntime.GOARCH,
		Executable: func() (string, error) { return filepath.EvalSymlinks(exe) },
		FS:         infrastructure.OSFileSystem{},
		Stdout:     &out,
		Stderr:     &errb,
	}
	code := 0
	if err := s.Run(check, force); err != nil {
		fmt.Fprintln(&errb, "koya:", err)
		code = 1
	}
	t.Logf("実際: 終了コード=%d", code)
	t.Logf("実際: 標準出力=%s", actualQ(out.String()))
	t.Logf("実際: 標準エラー=%s", actualQ(errb.String()))
	return result{out.String(), errb.String(), code}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: %s の中身=%s", filepath.Base(p), actualQ(b))
	return string(b)
}

// noTempLeft は、d に .koya-update- で始まるファイルが無いことを確かめる。
func noTempLeft(t *testing.T, d string) {
	t.Helper()
	ents, err := os.ReadDir(d)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".koya-update-") {
			left = append(left, e.Name())
		}
	}
	t.Logf("実際: 残った一時ファイル=%s", actualQ(left))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".koya-update-") {
			t.Errorf("一時ファイル %s が残っている", e.Name())
		}
	}
}

// skipUnlessUnixNonRoot は、権限 0555 のフォルダーに書き込めないことを前提にする検査を、Windows と root では飛ばす。
func skipUnlessUnixNonRoot(t *testing.T) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("権限 0555 のフォルダーで書き込めなくなるのは Unix だけ")
	}
	if os.Geteuid() == 0 {
		t.Skip("root では権限 0555 のフォルダーにも書き込める")
	}
}

// actual は、判定に使う実際の値 v を「実際: <項目>=<値>」の形で出力し、v をそのまま返す。
func actual[T any](t *testing.T, label string, v T) T {
	t.Helper()
	switch x := any(v).(type) {
	case string:
		t.Logf("実際: %s=%s", label, actualQ(x))
	case []string:
		t.Logf("実際: %s=%s", label, actualQ(x))
	default:
		t.Logf("実際: %s=%v", label, x)
	}
	return v
}

// logStat は、p の状態（有無・権限・stat のエラー）を「実際: 」の行で出力する。
func logStat(t *testing.T, p string) {
	t.Helper()
	st, err := os.Lstat(p)
	if err != nil {
		t.Logf("実際: %s の状態=無い・読めない（%v）", filepath.Base(p), err)
		return
	}
	t.Logf("実際: %s の状態=あり 権限=%v", filepath.Base(p), st.Mode())
}

// within は、t が [from, to] の間（秒の単位の丸めを許す）にあるかを返す。
func within(t, from, to time.Time) bool {
	return !t.Before(from.Add(-time.Second)) && !t.After(to.Add(time.Second))
}
