//go:build !windows

package main

// FEAT-0012 の、koya self-update をビルドした koya で確かめる受入基準。

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	updpres "github.com/perorin0418/koya/internal/update/presentation"
)

var archiveName = fmt.Sprintf("koya_0.4.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)

// newBinArchive は、フォルダー koya_0.4.0_<GOOS>_<GOARCH>/ と、その中の通常のファイル koya（中身 NEWBIN）を入れた tar.gz。
func newBinArchive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	dir := strings.TrimSuffix(archiveName, ".tar.gz") + "/"
	tw.WriteHeader(&tar.Header{Name: dir, Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: dir + "koya", Typeflag: tar.TypeReg, Mode: 0o755, Size: 6})
	tw.Write([]byte("NEWBIN"))
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// dist は偽の配布のサーバー（受けた要求のパスと見出しを記録する）。
type dist struct {
	srv     *httptest.Server
	mu      sync.Mutex
	paths   []string
	headers []http.Header
	routes  map[string]http.HandlerFunc
}

func newDist(t *testing.T) *dist {
	d := &dist{routes: map[string]http.HandlerFunc{}}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		d.paths = append(d.paths, r.URL.Path)
		d.headers = append(d.headers, r.Header.Clone())
		h := d.routes[r.URL.Path]
		d.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(d.srv.Close)
	return d
}

func (d *dist) requests() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.paths...)
}

// release は、正しい配布物と checksums.txt を置いた配布のサーバーと、それを assets に載せた最新のリリースの応答を用意する。
func release(t *testing.T, tag string) (*dist, []byte) {
	t.Helper()
	d := newDist(t)
	arc := newBinArchive(t)
	sum := sha256.Sum256(arc)
	d.routes["/"+archiveName] = func(w http.ResponseWriter, r *http.Request) { w.Write(arc) }
	d.routes["/checksums.txt"] = func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), archiveName)
	}
	setAPI(t, releaseJSON(fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":"checksums.txt","browser_download_url":"%s/checksums.txt"},{"name":%q,"browser_download_url":"%s/%s"}]}`,
		tag, d.srv.URL, archiveName, d.srv.URL, archiveName)))
	return d, arc
}

// placeKoya は、版 version の koya を書き込める一時フォルダー <D> に <D>/koya（権限 0755）として置く。
func (c *cli) placeKoya(version string) string {
	c.t.Helper()
	d := filepath.Join(c.root, "D")
	os.MkdirAll(d, 0o755)
	exe := filepath.Join(d, "koya")
	b, err := os.ReadFile(koyaBin(c.t, version))
	if err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		c.t.Fatal(err)
	}
	os.Chmod(exe, 0o755)
	c.bin = exe
	return exe
}

func noTempFiles(t *testing.T, dir string) {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	t.Logf("実際: %s のファイル=%s", dir, actualQ(names))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".koya-update-") {
			t.Errorf("一時ファイル %s が残っています", e.Name())
		}
	}
}

// logContent は判定に使うファイル p の中身を出す。1 KB を超えるもの（koya の実行ファイルなど）は長さと SHA-256 だけを出す。
func logContent(t *testing.T, label, p string) {
	t.Helper()
	s := content(t, p)
	if len(s) <= 1024 {
		t.Logf("実際: %s=%s", label, actualQ(s))
		return
	}
	sum := sha256.Sum256([]byte(s))
	t.Logf("実際: %s=%s", label, actualQ(fmt.Sprintf("%d バイト・SHA-256 %s", len(s), hex.EncodeToString(sum[:]))))
}

func content(t *testing.T, p string) string {
	t.Helper()
	b, _ := os.ReadFile(p)
	return string(b)
}

// AC-0012-15: self-update のヘルプ（位置引数より右でも）。問い合わせない。
func TestAC_0012_15_SelfUpdateHelp(t *testing.T) {
	setAPI(t, latestTag("v0.4.0"))
	c := newCLI(t)
	want := specBlock(t, "AC-0012-17")
	want = strings.TrimPrefix(want, "koya: ")
	for _, args := range [][]string{{"-h"}, {"-help"}, {"--h"}, {"--help"}, {"foo", "-h"}} {
		c.run(append([]string{"self-update"}, args...)...).expect(t, 0, want, "")
	}
	t.Logf("実際: 使い方の文=%s", actualQ(updpres.SelfUpdateUsage))
	logAPI(t)
	if want != updpres.SelfUpdateUsage {
		t.Errorf("使い方の文 %q", updpres.SelfUpdateUsage)
	}
	if n := len(apiRequests()); n != 0 {
		t.Errorf("要求 %d 回", n)
	}
}

// AC-0012-16: 読めないオプションは「flag のエラー」、空行、使い方。
func TestAC_0012_16_SelfUpdateFlagError(t *testing.T) {
	setAPI(t, latestTag("v0.4.0"))
	c := newCLI(t)
	want := specBlock(t, "AC-0012-16") + "\n"
	c.run("self-update", "-x").expectErr(t, want)
	c.run("self-update", "foo", "-x").expectErr(t, want)
	logAPI(t)
	if n := len(apiRequests()); n != 0 {
		t.Errorf("要求 %d 回", n)
	}
}

// AC-0012-17: 位置引数があれば使い方の文そのものをエラーにする。
func TestAC_0012_17_SelfUpdatePositional(t *testing.T) {
	setAPI(t, latestTag("v0.4.0"))
	c := newCLI(t)
	want := specBlock(t, "AC-0012-17") + "\n"
	c.run("self-update", "foo").expectErr(t, want)
	c.run("self-update", "--check", "foo").expectErr(t, want)
	logAPI(t)
	if n := len(apiRequests()); n != 0 {
		t.Errorf("要求 %d 回", n)
	}
}

// AC-0012-18: 最新のリリースの GET は 1 回で、項目名の大文字小文字を区別しない。
func TestAC_0012_18_CheckCLI(t *testing.T) {
	setAPI(t, releaseJSON(`{"Tag_Name":"v0.4.0","name":"x","assets":[]}`))
	c := newCLI(t)
	c.run("self-update", "--check").expect(t, 0, "新しい版があります: v0.3.0 → v0.4.0（koya self-update で更新できます）\n", "")
	logAPI(t)
	t.Logf("実際: 本番の <API の基点>=%s", actualQ(apiBase))
	if got := apiRequests(); len(got) != 1 || got[0] != "/repos/perorin0418/koya/releases/latest" {
		t.Errorf("要求 %q", got)
	}
	if apiBase != "https://api.github.com/" {
		t.Errorf("本番の <API の基点> %q", apiBase)
	}
}

// AC-0012-19: 最新のリリースを調べられない・読めない・タグが無い。
func TestAC_0012_19_LatestErrorsCLI(t *testing.T) {
	c := newCLI(t)
	setAPI(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	c.run("self-update", "--check").expectErr(t, "koya: 最新リリースを調べられません: "+apiServer.URL+"/repos/perorin0418/koya/releases/latest: 404 Not Found\n")
	setAPI(t, releaseJSON("xyz"))
	c.run("self-update", "--check").expectErr(t, "koya: 最新リリースの情報を読めません: invalid character 'x' looking for beginning of value\n")
	setAPI(t, releaseJSON(`{"assets":[]}`))
	c.run("self-update", "--check").expect(t, 0, "今の版: v0.3.0（開発版のため比べられません）、最新版: \n", "")
	setAPI(t, releaseJSON(`{"tag_name":1}`))
	r := c.run("self-update", "--check")
	r.log(t)
	if r.code != 1 || !strings.HasPrefix(r.stderr, "koya: 最新リリースの情報を読めません: ") || strings.Count(r.stderr, "\n") != 1 {
		t.Errorf("%+v", r)
	}
}

// AC-0012-20: 見出し（User-Agent・Accept・Authorization）。
func TestAC_0012_20_HeadersCLI(t *testing.T) {
	d, _ := release(t, "v0.4.0")
	var apiHeaders []http.Header
	var mu sync.Mutex
	h := apiHandle
	setAPI(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		apiHeaders = append(apiHeaders, r.Header.Clone())
		mu.Unlock()
		h(w, r)
	})
	c := newCLI(t)
	for _, token := range []string{"abc", ""} {
		apiHeaders, d.headers = nil, nil
		c.placeKoya("v0.3.0")
		c.env["GITHUB_TOKEN"] = token
		r := c.run("self-update")
		r.log(t)
		if r.code != 0 {
			t.Fatalf("%+v", r)
		}
		for i, hd := range apiHeaders {
			t.Logf("実際: API への要求 %d の見出し=%s", i+1, actualQ(fmt.Sprintf("User-Agent: %s / Accept: %s / Authorization: %s", hd.Get("User-Agent"), hd.Get("Accept"), hd.Get("Authorization"))))
		}
		for i, hd := range d.headers {
			t.Logf("実際: 配布への要求 %d の見出し=%s", i+1, actualQ(fmt.Sprintf("User-Agent: %s / Accept: %s / Authorization: %s", hd.Get("User-Agent"), hd.Get("Accept"), hd.Get("Authorization"))))
		}
		for _, hd := range append(append([]http.Header(nil), apiHeaders...), d.headers...) {
			if hd.Get("User-Agent") != "koya-self-update" {
				t.Errorf("User-Agent %q", hd.Get("User-Agent"))
			}
		}
		wantAuth := ""
		if token != "" {
			wantAuth = "Bearer " + token
		}
		for _, hd := range apiHeaders {
			if hd.Get("Accept") != "application/vnd.github+json" || hd.Get("Authorization") != wantAuth {
				t.Errorf("API の見出し %v", hd)
			}
		}
		for _, hd := range d.headers {
			if hd.Get("Accept") != "" && hd.Get("Accept") == "application/vnd.github+json" || hd.Get("Authorization") != "" {
				t.Errorf("配布の見出し %v", hd)
			}
		}
		if len(apiHeaders) == 0 || len(d.headers) != 2 {
			t.Errorf("要求 API %d 回・配布 %d 回", len(apiHeaders), len(d.headers))
		}
	}
}

// AC-0012-21: self-update の取得は 3 秒で打ち切らない。
func TestAC_0012_21_SelfUpdateTimeoutCLI(t *testing.T) {
	setAPI(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Second)
		fmt.Fprint(w, `{"tag_name":"v0.4.0","assets":[]}`)
	})
	newCLI(t).run("self-update", "--check").expect(t, 0, "新しい版があります: v0.3.0 → v0.4.0（koya self-update で更新できます）\n", "")
}

// AC-0012-22: リダイレクトは 9 回までたどり、10 回目で止める。
func TestAC_0012_22_RedirectsCLI(t *testing.T) {
	for _, n := range []int{9, 10} {
		d, _ := release(t, "v0.4.0")
		sums := d.routes["/checksums.txt"]
		d.routes["/checksums.txt"] = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, d.srv.URL+"/r1", http.StatusFound) }
		for i := 1; i < n; i++ {
			next := fmt.Sprintf("%s/r%d", d.srv.URL, i+1)
			d.routes[fmt.Sprintf("/r%d", i)] = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, next, http.StatusFound) }
		}
		d.routes[fmt.Sprintf("/r%d", n)] = sums
		c := newCLI(t)
		exe := c.placeKoya("v0.3.0")
		r := c.run("self-update")
		if n == 9 {
			r.expect(t, 0, "koya を更新しました: v0.3.0 → v0.4.0（"+exe+"）\n", "koya: v0.4.0 を取ってきます\n")
			continue
		}
		r.expectErr(t, "koya: v0.4.0 を取ってきます\nkoya: checksums.txt を取ってこられません: Get \""+d.srv.URL+"/r10\": stopped after 10 redirects\n")
		t.Logf("実際: 配布への要求=%s", actualQ(d.requests()))
		logContent(t, "koya のファイル", exe)
		for _, p := range d.requests() {
			if p == "/r10" {
				t.Error("/r10 を要求しました")
			}
		}
		if content(t, exe) == "NEWBIN" {
			t.Error("入れ替わりました")
		}
	}
}

// AC-0012-41: リダイレクトの先が 404 なら、最初に要求した URL の文。
func TestAC_0012_41_RedirectNotFoundCLI(t *testing.T) {
	d, _ := release(t, "v0.4.0")
	d.routes["/checksums.txt"] = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/gone", http.StatusFound) }
	c := newCLI(t)
	c.placeKoya("v0.3.0")
	c.run("self-update").expectErr(t, "koya: v0.4.0 を取ってきます\nkoya: checksums.txt を取ってこられません: "+d.srv.URL+"/checksums.txt: 404 Not Found\n")
}

// AC-0012-24: --check は入れ替えず、配布のサーバーに要求しない。
func TestAC_0012_24_CheckOnlyCLI(t *testing.T) {
	for _, x := range []struct {
		cur, tag, opt, want string
	}{
		{"v0.3.0", "v0.4.0", "--check", "新しい版があります: v0.3.0 → v0.4.0（koya self-update で更新できます）"},
		{"v0.4.0", "v0.4.0", "--check", "最新です（v0.4.0）"},
		{"v0.5.0", "v0.4.0", "--check", "最新です（v0.5.0）"},
		{"", "v0.4.0", "--check", "今の版: dev（開発版のため比べられません）、最新版: v0.4.0"},
		{"v0.3.0", "nightly", "--check", "今の版: v0.3.0（開発版のため比べられません）、最新版: nightly"},
		{"v0.3.0", "v0.4.0", "--force", "新しい版があります: v0.3.0 → v0.4.0（koya self-update で更新できます）"},
	} {
		d, _ := release(t, x.tag)
		c := newCLI(t)
		exe := c.placeKoya(x.cur)
		args := []string{"self-update", "--check"}
		if x.opt == "--force" {
			args = append(args, "--force")
		}
		c.run(args...).expect(t, 0, x.want+"\n", "")
		t.Logf("実際: 配布への要求=%s", actualQ(d.requests()))
		logContent(t, "koya のファイル", exe)
		if len(d.requests()) != 0 || content(t, exe) == "NEWBIN" {
			t.Errorf("(%s, %s): 配布 %q", x.cur, x.tag, d.requests())
		}
	}
}

// AC-0012-25: オプションなしで、比べられない・同じ・新しいときは入れ替えない。
func TestAC_0012_25_NoReplaceCLI(t *testing.T) {
	for _, x := range []struct {
		cur    string
		code   int
		out    string
		stderr string
	}{
		{"", 1, "", "koya: 今の koya の版（dev）が分からないため、更新するか判断できません。最新版 v0.4.0 に入れ替えるなら --force を付けてください\n"},
		{"v0.4.0", 0, "最新です（v0.4.0）\n", ""},
		{"v0.5.0", 0, "最新です（v0.5.0）\n", ""},
	} {
		d, _ := release(t, "v0.4.0")
		c := newCLI(t)
		exe := c.placeKoya(x.cur)
		c.run("self-update").expect(t, x.code, x.out, x.stderr)
		t.Logf("実際: 配布への要求=%s", actualQ(d.requests()))
		logContent(t, "koya のファイル", exe)
		if len(d.requests()) != 0 || content(t, exe) == "NEWBIN" {
			t.Errorf("%s: 配布 %q", x.cur, d.requests())
		}
	}
}

// AC-0012-26: 入れ替えの成功。
func TestAC_0012_26_ReplaceCLI(t *testing.T) {
	d, _ := release(t, "v0.4.0")
	c := newCLI(t)
	exe := c.placeKoya("v0.3.0")
	c.run("self-update").expect(t, 0, "koya を更新しました: v0.3.0 → v0.4.0（"+exe+"）\n", "koya: v0.4.0 を取ってきます\n")
	st, _ := os.Stat(exe)
	logContent(t, "koya のファイル", exe)
	if st != nil {
		t.Logf("実際: koya のファイルの権限=%s", actualQ(st.Mode().Perm().String()))
	}
	if content(t, exe) != "NEWBIN" || st.Mode().Perm() != 0o755 {
		t.Errorf("中身 %q・権限 %v", content(t, exe), st.Mode())
	}
	noTempFiles(t, filepath.Dir(exe))
	_, oldErr := os.Stat(exe + ".old")
	t.Logf("実際: .old があるか=%s", actualQ(fmt.Sprint(oldErr == nil)))
	if _, err := os.Stat(exe + ".old"); err == nil {
		t.Error(".old ができました")
	}
	t.Logf("実際: 配布への要求=%s", actualQ(d.requests()))
	if got := strings.Join(d.requests(), " "); got != "/checksums.txt /"+archiveName {
		t.Errorf("配布の要求 %q", got)
	}
}

// AC-0012-27: --force は比べた結果によらず入れ替える。
func TestAC_0012_27_ForceCLI(t *testing.T) {
	for _, cur := range []string{"v0.4.0", "v0.5.0", ""} {
		release(t, "v0.4.0")
		c := newCLI(t)
		exe := c.placeKoya(cur)
		name := cur
		if name == "" {
			name = "dev"
		}
		r := c.run("self-update", "--force")
		r.log(t)
		logContent(t, "koya のファイル", exe)
		if r.code != 0 || r.stdout != "koya を更新しました: "+name+" → v0.4.0（"+exe+"）\n" || content(t, exe) != "NEWBIN" {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

// AC-0012-28: シンボリックリンクをたどった先を入れ替える。
func TestAC_0012_28_SymlinkCLI(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root では書き込めないフォルダーを作れない")
	}
	release(t, "v0.4.0")
	c := newCLI(t)
	real := filepath.Join(c.root, "D", "real")
	bin := filepath.Join(c.root, "D", "bin")
	os.MkdirAll(real, 0o755)
	os.MkdirAll(bin, 0o755)
	b, _ := os.ReadFile(koyaBin(t, "v0.3.0"))
	os.WriteFile(filepath.Join(real, "koya"), b, 0o755)
	os.Symlink(filepath.Join(real, "koya"), filepath.Join(bin, "koya"))
	os.Chmod(bin, 0o555)
	t.Cleanup(func() { os.Chmod(bin, 0o755) })
	c.bin = filepath.Join(bin, "koya")
	c.run("self-update").expect(t, 0, "koya を更新しました: v0.3.0 → v0.4.0（"+filepath.Join(real, "koya")+"）\n", "koya: v0.4.0 を取ってきます\n")
	link, _ := os.Readlink(c.bin)
	t.Logf("実際: リンクの先=%s", actualQ(link))
	logContent(t, "リンクの先の koya のファイル", filepath.Join(real, "koya"))
	if l, _ := os.Readlink(c.bin); content(t, filepath.Join(real, "koya")) != "NEWBIN" || l != filepath.Join(real, "koya") {
		t.Errorf("リンク %q", l)
	}
	noTempFiles(t, real)
}

// AC-0012-30: 配布物か checksums.txt が無ければ、何も取得しない。
func TestAC_0012_30_MissingAssetsCLI(t *testing.T) {
	noArchive := fmt.Sprintf("koya: v0.4.0 には %s/%s 向けのファイル（%s）がありません\n", runtime.GOOS, runtime.GOARCH, archiveName)
	for _, x := range []struct {
		assets, want string
	}{
		{`[{"name":"checksums.txt","browser_download_url":"URL/checksums.txt"}]`, noArchive},
		{`[{"name":"` + archiveName + `","browser_download_url":"URL/` + archiveName + `"}]`, "koya: v0.4.0 に checksums.txt がないため、中身を確かめられません\n"},
		{`[]`, noArchive},
	} {
		d := newDist(t)
		setAPI(t, releaseJSON(`{"tag_name":"v0.4.0","assets":`+strings.ReplaceAll(x.assets, "URL", d.srv.URL)+`}`))
		c := newCLI(t)
		exe := c.placeKoya("v0.3.0")
		before := content(t, exe)
		c.run("self-update").expectErr(t, "koya: v0.4.0 を取ってきます\n"+x.want)
		t.Logf("実際: 配布への要求=%s", actualQ(d.requests()))
		logContent(t, "koya のファイル", exe)
		if len(d.requests()) != 0 || content(t, exe) != before {
			t.Errorf("配布 %q", d.requests())
		}
	}
}

// AC-0012-31: checksums.txt・配布物の取得と照合の失敗。
func TestAC_0012_31_VerifyFailuresCLI(t *testing.T) {
	for _, x := range []string{"a", "b", "c", "d"} {
		d, arc := release(t, "v0.4.0")
		sum := sha256.Sum256(arc)
		var want string
		switch x {
		case "a":
			delete(d.routes, "/checksums.txt")
			want = "koya: checksums.txt を取ってこられません: " + d.srv.URL + "/checksums.txt: 404 Not Found"
		case "b":
			d.routes["/checksums.txt"] = func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, "%s  koya_0.4.0_other.tar.gz\n%s x %s\n", hex.EncodeToString(sum[:]), hex.EncodeToString(sum[:]), archiveName)
			}
			want = "koya: checksums.txt に " + archiveName + " がありません"
		case "c":
			delete(d.routes, "/"+archiveName)
			want = "koya: " + archiveName + " を取ってこられません: " + d.srv.URL + "/" + archiveName + ": 404 Not Found"
		case "d":
			d.routes["/checksums.txt"] = func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, "%s  %s\n", strings.Repeat("0", 64), archiveName)
			}
			want = "koya: " + archiveName + " のチェックサムが合いません（期待: " + strings.Repeat("0", 64) + "、実際: " + hex.EncodeToString(sum[:]) + "）"
		}
		c := newCLI(t)
		exe := c.placeKoya("v0.3.0")
		before := content(t, exe)
		c.run("self-update").expectErr(t, "koya: v0.4.0 を取ってきます\n"+want+"\n")
		logContent(t, "koya のファイル", exe)
		t.Logf("実際: 配布への要求=%s", actualQ(d.requests()))
		if content(t, exe) != before {
			t.Errorf("%s: 入れ替わりました", x)
		}
		noTempFiles(t, filepath.Dir(exe))
		if (x == "a" || x == "b") && len(d.requests()) != 1 {
			t.Errorf("%s: 配布物を要求しました %q", x, d.requests())
		}
	}
}

// AC-0012-36: 書き込めないフォルダーの koya は、案内を付けたエラー。
func TestAC_0012_36_NotWritableCLI(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root では書き込めないフォルダーを作れない")
	}
	release(t, "v0.4.0")
	c := newCLI(t)
	exe := c.placeKoya("v0.3.0")
	dir := filepath.Dir(exe)
	before := content(t, exe)
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	r := c.run("self-update")
	r.log(t)
	logContent(t, "koya のファイル", exe)
	ls := strings.Split(r.stderr, "\n")
	re := "^koya: " + regexp.QuoteMeta(dir) + ` に書き込めません。管理者権限で実行するか（例: sudo koya self-update）、書き込める場所に置いた koya で実行してください: open ` + regexp.QuoteMeta(dir) + `/\.koya-update-\d+: permission denied$`
	if r.code != 1 || len(ls) < 2 || ls[0] != "koya: v0.4.0 を取ってきます" || !regexp.MustCompile(re).MatchString(ls[1]) || content(t, exe) != before {
		t.Errorf("%+v", r)
	}
}

// AC-0012-40: 同じ名前の添付が複数あれば、後ろの取得先を使う。
func TestAC_0012_40_DuplicateAssetCLI(t *testing.T) {
	d, _ := release(t, "v0.4.0")
	setAPI(t, releaseJSON(fmt.Sprintf(`{"tag_name":"v0.4.0","assets":[{"name":"checksums.txt","browser_download_url":"http://127.0.0.1:1/a"},{"name":"checksums.txt","browser_download_url":"%s/checksums.txt"},{"name":%q,"browser_download_url":"%s/%s"}]}`,
		d.srv.URL, archiveName, d.srv.URL, archiveName)))
	c := newCLI(t)
	exe := c.placeKoya("v0.3.0")
	c.run("self-update").expect(t, 0, "koya を更新しました: v0.3.0 → v0.4.0（"+exe+"）\n", "koya: v0.4.0 を取ってきます\n")
	logContent(t, "koya のファイル", exe)
	if content(t, exe) != "NEWBIN" {
		t.Error("入れ替わっていません")
	}
}
