package application

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/perorin0418/koya/internal/update/domain"
	"github.com/perorin0418/koya/internal/update/infrastructure"
)

const newerLine = "新しい版があります: v0.3.0 → v0.4.0（koya self-update で更新できます）\n"

func skipOnWindows(t *testing.T) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("Linux の koya での受入基準（Windows では .old に退避する）")
	}
}

// AC-0012-18: 項目名の大文字小文字を区別せずに tag_name を読み、最新のリリースへの GET を 1 回だけ出す。
// 本番の <API の基点> と取得先は単体で確かめる。
func TestAC_0012_18_LatestReleaseCaseInsensitive(t *testing.T) {
	api := newFakeServer(t)
	api.body(latestPath, `{"Tag_Name":"v0.4.0","name":"x","assets":[]}`)
	r := runSelfUpdate(t, "v0.3.0", api.apiBase(), "/nonexistent/koya", true, false)
	if r.code != 0 || r.stdout != newerLine || r.stderr != "" {
		t.Fatalf("結果 %+v", r)
	}
	reqs := api.reqs()
	t.Logf("実際: 要求の回数=%d", len(reqs))
	for _, q := range reqs {
		t.Logf("実際: 要求=%s %s", q.Method, q.URL.Path)
	}
	if len(reqs) != 1 || reqs[0].Method != http.MethodGet || reqs[0].URL.Path != latestPath {
		t.Fatalf("要求 %v", api.paths())
	}
	t.Logf("実際: 本番の <API の基点>=%s", actualQ(domain.DefaultAPIBase))
	if domain.DefaultAPIBase != "https://api.github.com/" {
		t.Errorf("本番の <API の基点> %q", domain.DefaultAPIBase)
	}
	if got := actual(t, "本番の取得先", domain.LatestReleaseURL(domain.DefaultAPIBase)); got != "https://api.github.com/repos/perorin0418/koya/releases/latest" {
		t.Errorf("本番の取得先 %q", got)
	}
}

// AC-0012-19: 取得の失敗・本文を読めない・tag_name なし・型の不一致。
func TestAC_0012_19_LatestReleaseErrors(t *testing.T) {
	t.Run("a_404", func(t *testing.T) {
		api := newFakeServer(t)
		r := runSelfUpdate(t, "v0.3.0", api.apiBase(), "/nonexistent/koya", true, false)
		want := "koya: 最新リリースを調べられません: " + api.URL + latestPath + ": 404 Not Found\n"
		if r.code != 1 || r.stderr != want || r.stdout != "" {
			t.Fatalf("結果 %+v\nwant %q", r, want)
		}
	})
	t.Run("b_syntax", func(t *testing.T) {
		api := newFakeServer(t)
		api.body(latestPath, "xyz")
		r := runSelfUpdate(t, "v0.3.0", api.apiBase(), "/nonexistent/koya", true, false)
		if want := "koya: 最新リリースの情報を読めません: invalid character 'x' looking for beginning of value\n"; r.code != 1 || r.stderr != want {
			t.Fatalf("結果 %+v", r)
		}
	})
	t.Run("c_no_tag", func(t *testing.T) {
		api := newFakeServer(t)
		api.body(latestPath, `{"assets":[]}`)
		r := runSelfUpdate(t, "v0.3.0", api.apiBase(), "/nonexistent/koya", true, false)
		if want := "今の版: v0.3.0（開発版のため比べられません）、最新版: \n"; r.code != 0 || r.stdout != want || r.stderr != "" {
			t.Fatalf("結果 %+v", r)
		}
	})
	t.Run("d_type", func(t *testing.T) {
		api := newFakeServer(t)
		api.body(latestPath, `{"tag_name":1}`)
		r := runSelfUpdate(t, "v0.3.0", api.apiBase(), "/nonexistent/koya", true, false)
		if r.code != 1 || !strings.HasPrefix(r.stderr, "koya: 最新リリースの情報を読めません: ") || strings.Count(r.stderr, "\n") != 1 {
			t.Fatalf("結果 %+v", r)
		}
	})
}

// AC-0012-20: すべての要求に User-Agent、<API の基点> で始まる要求にだけ Accept と Authorization。
func TestAC_0012_20_RequestHeaders(t *testing.T) {
	skipOnWindows(t)
	rel := newRelease(t, "v0.4.0")
	_, exe := placeKoya(t)

	t.Setenv("GITHUB_TOKEN", "abc")
	if r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false); r.code != 0 {
		t.Fatalf("結果 %+v", r)
	}
	for _, q := range append(rel.api.reqs(), rel.dist.reqs()...) {
		if ua := actual(t, q.URL.Path+" の User-Agent", q.Header.Get("User-Agent")); ua != "koya-self-update" {
			t.Errorf("%s の User-Agent %q", q.URL.Path, ua)
		}
	}
	for _, q := range rel.api.reqs() {
		t.Logf("実際: API の %s の Accept=%s Authorization=%s", q.URL.Path, actualQ(q.Header.Get("Accept")), actualQ(q.Header.Get("Authorization")))
		if q.Header.Get("Accept") != "application/vnd.github+json" || q.Header.Get("Authorization") != "Bearer abc" {
			t.Errorf("API の見出し %v", q.Header)
		}
	}
	if len(actual(t, "配布のサーバーへの要求", rel.dist.paths())) != 2 {
		t.Fatalf("配布のサーバーへの要求 %v", rel.dist.paths())
	}
	for _, q := range rel.dist.reqs() {
		_, hasAccept := q.Header["Accept"]
		_, hasAuth := q.Header["Authorization"]
		t.Logf("実際: 配布のサーバーへの %s に Accept あり=%v Authorization あり=%v", q.URL.Path, hasAccept, hasAuth)
		if _, ok := q.Header["Accept"]; ok {
			t.Errorf("配布のサーバーへの %s に Accept が付いた", q.URL.Path)
		}
		if _, ok := q.Header["Authorization"]; ok {
			t.Errorf("配布のサーバーへの %s に Authorization が付いた", q.URL.Path)
		}
	}

	// 元の実行ファイルに戻し、GITHUB_TOKEN を空にする
	if err := os.WriteFile(exe, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	n := len(rel.api.reqs())
	t.Setenv("GITHUB_TOKEN", "")
	if r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false); r.code != 0 {
		t.Fatalf("結果 %+v", r)
	}
	for _, q := range rel.api.reqs()[n:] {
		_, hasAuth := q.Header["Authorization"]
		t.Logf("実際: API の %s の Accept=%s Authorization あり=%v", q.URL.Path, actualQ(q.Header.Get("Accept")), hasAuth)
		if q.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("API の Accept %v", q.Header)
		}
		if _, ok := q.Header["Authorization"]; ok {
			t.Errorf("GITHUB_TOKEN が空なのに Authorization が付いた")
		}
	}
	for _, q := range append(rel.api.reqs(), rel.dist.reqs()...) {
		if ua := actual(t, q.URL.Path+" の User-Agent", q.Header.Get("User-Agent")); ua != "koya-self-update" {
			t.Errorf("%s の User-Agent %q", q.URL.Path, ua)
		}
	}
}

// AC-0012-21: self-update の取得は 3 秒で打ち切られない（タイムアウトは 2 分）。版の確認の問い合わせは 3 秒。
func TestAC_0012_21_Timeouts(t *testing.T) {
	api := newFakeServer(t)
	api.handle(latestPath, func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * time.Second)
		fmt.Fprint(w, `{"tag_name":"v0.4.0","assets":[]}`)
	})
	r := runSelfUpdate(t, "v0.3.0", api.apiBase(), "/nonexistent/koya", true, false)
	if r.code != 0 || r.stdout != newerLine {
		t.Fatalf("結果 %+v", r)
	}
	t.Logf("実際: 本体の更新のタイムアウト=%v 版の確認のタイムアウト=%v", domain.SelfUpdateTimeout, domain.CheckTimeout)
	if domain.SelfUpdateTimeout != 2*time.Minute || domain.CheckTimeout != 3*time.Second {
		t.Errorf("タイムアウト %v・%v", domain.SelfUpdateTimeout, domain.CheckTimeout)
	}
	s := NewSelfUpdateService("v0.3.0", domain.DefaultAPIBase)
	if g, ok := s.Source.(*infrastructure.Getter); ok {
		t.Logf("実際: 本体の更新の取得のタイムアウト=%v <API の基点>=%s", g.Client.Timeout, actualQ(g.APIBase))
	} else {
		t.Logf("実際: 本体の更新の取得=%T", s.Source)
	}
	if g, ok := s.Source.(*infrastructure.Getter); !ok || g.Client.Timeout != 2*time.Minute || g.APIBase != domain.DefaultAPIBase {
		t.Errorf("本体の更新の取得 %#v", s.Source)
	}
}

// redirectChain は、/sums を /r1 へ、/r<i> を /r<i+1> へ 302 で送り、/r<n> で checksums.txt の中身を返す。
func redirectChain(rel *release, n int, sums string) {
	rel.dist.handle("/sums", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, rel.dist.URL+"/r1", http.StatusFound)
	})
	for i := 1; i <= n; i++ {
		i := i
		if i == n {
			rel.dist.body(fmt.Sprintf("/r%d", i), sums)
			continue
		}
		rel.dist.handle(fmt.Sprintf("/r%d", i), func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, fmt.Sprintf("%s/r%d", rel.dist.URL, i+1), http.StatusFound)
		})
	}
}

// AC-0012-22: リダイレクトは 9 回までたどり、10 回目では要求を出さずに止める。
func TestAC_0012_22_Redirects(t *testing.T) {
	skipOnWindows(t)
	t.Run("a_9", func(t *testing.T) {
		rel := newRelease(t, "v0.4.0")
		redirectChain(rel, 9, sha256hex(rel.archive)+"  "+assetName()+"\n")
		_, exe := placeKoya(t)
		r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false)
		if want := "koya を更新しました: v0.3.0 → v0.4.0（" + exe + "）\n"; r.code != 0 || r.stdout != want {
			t.Fatalf("結果 %+v", r)
		}
	})
	t.Run("b_10", func(t *testing.T) {
		rel := newRelease(t, "v0.4.0")
		redirectChain(rel, 10, sha256hex(rel.archive)+"  "+assetName()+"\n")
		_, exe := placeKoya(t)
		r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false)
		lines := strings.Split(r.stderr, "\n")
		want := `koya: checksums.txt を取ってこられません: Get "` + rel.dist.URL + `/r10": stopped after 10 redirects`
		if r.code != 1 || len(lines) < 2 || lines[1] != want {
			t.Fatalf("結果 %+v\nwant %q", r, want)
		}
		for _, p := range actual(t, "配布のサーバーへの要求", rel.dist.paths()) {
			if p == "/r10" {
				t.Errorf("/r10 への要求を受けた")
			}
		}
		if got := readFile(t, exe); got != "OLD" {
			t.Errorf("実行ファイル %q", got)
		}
	})
}

// AC-0012-41: 200 以外のエラーの <URL> は、リダイレクト先でなく最初に要求した URL。
func TestAC_0012_41_StatusErrorUsesFirstURL(t *testing.T) {
	skipOnWindows(t)
	rel := newRelease(t, "v0.4.0")
	rel.dist.handle("/sums", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, rel.dist.URL+"/gone", http.StatusFound)
	})
	rel.dist.status("/gone", http.StatusNotFound)
	_, exe := placeKoya(t)
	r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false)
	lines := strings.Split(r.stderr, "\n")
	want := "koya: checksums.txt を取ってこられません: " + rel.dist.URL + "/sums: 404 Not Found"
	if r.code != 1 || len(lines) < 2 || lines[1] != want {
		t.Fatalf("結果 %+v", r)
	}
}

// AC-0012-24: --check（--force があっても）は知らせるだけで入れ替えない。
func TestAC_0012_24_CheckOnly(t *testing.T) {
	cases := []struct {
		name, cur, tag string
		force          bool
		want           string
	}{
		{"a", "v0.3.0", "v0.4.0", false, "新しい版があります: v0.3.0 → v0.4.0（koya self-update で更新できます）"},
		{"b", "v0.4.0", "v0.4.0", false, "最新です（v0.4.0）"},
		{"c", "v0.5.0", "v0.4.0", false, "最新です（v0.5.0）"},
		{"d", "dev", "v0.4.0", false, "今の版: dev（開発版のため比べられません）、最新版: v0.4.0"},
		{"e", "v0.3.0", "nightly", false, "今の版: v0.3.0（開発版のため比べられません）、最新版: nightly"},
		{"f", "v0.3.0", "v0.4.0", true, "新しい版があります: v0.3.0 → v0.4.0（koya self-update で更新できます）"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rel := newRelease(t, c.tag)
			_, exe := placeKoya(t)
			r := runSelfUpdate(t, c.cur, rel.api.apiBase(), exe, true, c.force)
			if r.code != 0 || r.stdout != c.want+"\n" || r.stderr != "" {
				t.Fatalf("結果 %+v", r)
			}
			if got := readFile(t, exe); got != "OLD" {
				t.Errorf("実行ファイル %q", got)
			}
			if p := actual(t, "配布のサーバーへの要求", rel.dist.paths()); len(p) != 0 {
				t.Errorf("配布のサーバーへの要求 %v", p)
			}
		})
	}
}

// AC-0012-25: オプションなしで、版が分からない・最新のときは入れ替えない。
func TestAC_0012_25_NoOptionsNoReplace(t *testing.T) {
	cases := []struct {
		name, cur              string
		code                   int
		wantStdout, wantStderr string
	}{
		{"a", "dev", 1, "", "koya: 今の koya の版（dev）が分からないため、更新するか判断できません。最新版 v0.4.0 に入れ替えるなら --force を付けてください\n"},
		{"b", "v0.4.0", 0, "最新です（v0.4.0）\n", ""},
		{"c", "v0.5.0", 0, "最新です（v0.5.0）\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rel := newRelease(t, "v0.4.0")
			_, exe := placeKoya(t)
			r := runSelfUpdate(t, c.cur, rel.api.apiBase(), exe, false, false)
			if r.code != c.code || r.stdout != c.wantStdout || r.stderr != c.wantStderr {
				t.Fatalf("結果 %+v", r)
			}
			if strings.Contains(r.stderr, "koya: v0.4.0 を取ってきます") {
				t.Errorf("取ってきますが出た")
			}
			if got := readFile(t, exe); got != "OLD" {
				t.Errorf("実行ファイル %q", got)
			}
			if p := actual(t, "配布のサーバーへの要求", rel.dist.paths()); len(p) != 0 {
				t.Errorf("配布のサーバーへの要求 %v", p)
			}
		})
	}
}

// AC-0012-26: 新しい版に入れ替える（Linux の koya）。
func TestAC_0012_26_Replace(t *testing.T) {
	skipOnWindows(t)
	rel := newRelease(t, "v0.4.0")
	d, exe := placeKoya(t)
	r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false)
	if r.code != 0 || r.stderr != "koya: v0.4.0 を取ってきます\n" || r.stdout != "koya を更新しました: v0.3.0 → v0.4.0（"+d+"/koya）\n" {
		t.Fatalf("結果 %+v", r)
	}
	if got := readFile(t, exe); got != "NEWBIN" {
		t.Errorf("中身 %q", got)
	}
	logStat(t, exe)
	if st, err := os.Stat(exe); err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("権限 %v %v", st, err)
	}
	noTempLeft(t, d)
	logStat(t, exe+".old")
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Errorf("koya.old ができた: %v", err)
	}
	if p := actual(t, "配布のサーバーへの要求", rel.dist.paths()); len(p) != 2 || p[0] != "/sums" || p[1] != "/asset" {
		t.Errorf("配布のサーバーへの要求 %v", p)
	}
}

// AC-0012-27: --force は版に関係なく入れ替える。
func TestAC_0012_27_ForceReplaces(t *testing.T) {
	skipOnWindows(t)
	for _, cur := range []string{"v0.4.0", "v0.5.0", "dev"} {
		t.Run(cur, func(t *testing.T) {
			rel := newRelease(t, "v0.4.0")
			d, exe := placeKoya(t)
			r := runSelfUpdate(t, cur, rel.api.apiBase(), exe, false, true)
			if want := "koya を更新しました: " + cur + " → v0.4.0（" + d + "/koya）\n"; r.code != 0 || r.stdout != want {
				t.Fatalf("結果 %+v", r)
			}
			if got := readFile(t, exe); got != "NEWBIN" {
				t.Errorf("中身 %q", got)
			}
		})
	}
}

// AC-0012-28: シンボリックリンクをたどった先を入れ替える。
func TestAC_0012_28_ReplaceSymlinkTarget(t *testing.T) {
	skipUnlessUnixNonRoot(t)
	rel := newRelease(t, "v0.4.0")
	d := t.TempDir()
	real, bin := filepath.Join(d, "real"), filepath.Join(d, "bin")
	for _, p := range []string{real, bin} {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(real, "koya"), []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(real, "koya"), filepath.Join(bin, "koya")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(bin, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(bin, 0o755) })

	r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), filepath.Join(bin, "koya"), false, false)
	if want := "koya を更新しました: v0.3.0 → v0.4.0（" + real + "/koya）\n"; r.code != 0 || r.stdout != want {
		t.Fatalf("結果 %+v", r)
	}
	if got := readFile(t, filepath.Join(real, "koya")); got != "NEWBIN" {
		t.Errorf("中身 %q", got)
	}
	if to, err := os.Readlink(filepath.Join(bin, "koya")); actual(t, "リンクのエラー", err) != nil || actual(t, "リンク先", to) != filepath.Join(real, "koya") {
		t.Errorf("リンク %q %v", to, err)
	}
	noTempLeft(t, real)
}

// AC-0012-30: 配布物か checksums.txt がリリースに無ければ、何も取得しない。
func TestAC_0012_30_MissingAssets(t *testing.T) {
	name := assetName()
	missingArchive := fmt.Sprintf("koya: v0.4.0 には %s/%s 向けのファイル（%s）がありません", goruntime.GOOS, goruntime.GOARCH, name)
	cases := []struct {
		name   string
		assets func(r *release) string
		want   string
	}{
		{"a", func(r *release) string {
			return fmt.Sprintf(`[{"name":"checksums.txt","browser_download_url":%q}]`, r.sumsURL)
		}, missingArchive},
		{"b", func(r *release) string {
			return fmt.Sprintf(`[{"name":%q,"browser_download_url":%q}]`, name, r.assetURL)
		}, "koya: v0.4.0 に checksums.txt がないため、中身を確かめられません"},
		{"c", func(*release) string { return `[]` }, missingArchive},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rel := newRelease(t, "v0.4.0")
			rel.setAssets("v0.4.0", c.assets(rel))
			_, exe := placeKoya(t)
			r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false)
			if want := "koya: v0.4.0 を取ってきます\n" + c.want + "\n"; r.code != 1 || r.stderr != want {
				t.Fatalf("結果 %+v\nwant %q", r, want)
			}
			if p := actual(t, "配布のサーバーへの要求", rel.dist.paths()); len(p) != 0 {
				t.Errorf("配布のサーバーへの要求 %v", p)
			}
			if got := readFile(t, exe); got != "OLD" {
				t.Errorf("実行ファイル %q", got)
			}
		})
	}
}

// AC-0012-31: checksums.txt・配布物の取得と照合の失敗では、実行ファイルに触れない。
func TestAC_0012_31_ChecksumFailures(t *testing.T) {
	name := assetName()
	cases := []struct {
		name      string
		setup     func(r *release)
		want      func(r *release) string
		wantPaths []string
	}{
		{"a", func(r *release) { r.dist.status("/sums", http.StatusNotFound) },
			func(r *release) string {
				return "koya: checksums.txt を取ってこられません: " + r.sumsURL + ": 404 Not Found"
			},
			[]string{"/sums"}},
		{"b", func(r *release) {
			h := sha256hex(r.archive)
			r.dist.body("/sums", h+"  koya_0.4.0_other.tar.gz\n"+h+" x "+name+"\n")
		}, func(*release) string { return "koya: checksums.txt に " + name + " がありません" }, []string{"/sums"}},
		{"c", func(r *release) { r.dist.status("/asset", http.StatusNotFound) },
			func(r *release) string {
				return "koya: " + name + " を取ってこられません: " + r.assetURL + ": 404 Not Found"
			},
			[]string{"/sums", "/asset"}},
		{"d", func(r *release) { r.dist.body("/sums", strings.Repeat("0", 64)+"  "+name+"\n") },
			func(r *release) string {
				return "koya: " + name + " のチェックサムが合いません（期待: " + strings.Repeat("0", 64) + "、実際: " + sha256hex(r.archive) + "）"
			}, []string{"/sums", "/asset"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rel := newRelease(t, "v0.4.0")
			c.setup(rel)
			d, exe := placeKoya(t)
			r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false)
			if want := "koya: v0.4.0 を取ってきます\n" + c.want(rel) + "\n"; r.code != 1 || r.stderr != want {
				t.Fatalf("結果 %+v\nwant %q", r, want)
			}
			if got := readFile(t, exe); got != "OLD" {
				t.Errorf("実行ファイル %q", got)
			}
			noTempLeft(t, d)
			if p := actual(t, "配布のサーバーへの要求", rel.dist.paths()); strings.Join(p, ",") != strings.Join(c.wantPaths, ",") {
				t.Errorf("配布のサーバーへの要求 %v", p)
			}
		})
	}
}

// AC-0012-36: 置き場所に書き込めないときは、管理者権限で実行するよう案内する。
func TestAC_0012_36_NotWritableDir(t *testing.T) {
	skipUnlessUnixNonRoot(t)
	rel := newRelease(t, "v0.4.0")
	d, exe := placeKoya(t)
	if err := os.Chmod(d, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(d, 0o755) })
	r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false)
	lines := strings.Split(r.stderr, "\n")
	re := regexp.MustCompile("^koya: " + regexp.QuoteMeta(d) + ` に書き込めません。管理者権限で実行するか（例: sudo koya self-update）、書き込める場所に置いた koya で実行してください: open ` + regexp.QuoteMeta(d) + `/\.koya-update-\d+: permission denied$`)
	if r.code != 1 || len(lines) < 2 || lines[0] != "koya: v0.4.0 を取ってきます" || !re.MatchString(lines[1]) {
		t.Fatalf("結果 %+v", r)
	}
	if got := readFile(t, exe); got != "OLD" {
		t.Errorf("実行ファイル %q", got)
	}
}

// AC-0012-40: 同じ name の添付が複数あれば、後ろの要素の取得先を使う。
func TestAC_0012_40_DuplicateAssetUsesLast(t *testing.T) {
	skipOnWindows(t)
	rel := newRelease(t, "v0.4.0")
	rel.setAssets("v0.4.0", fmt.Sprintf(`[{"name":"checksums.txt","browser_download_url":"http://127.0.0.1:1/a"},{"name":"checksums.txt","browser_download_url":%q},{"name":%q,"browser_download_url":%q}]`,
		rel.sumsURL, assetName(), rel.assetURL))
	d, exe := placeKoya(t)
	r := runSelfUpdate(t, "v0.3.0", rel.api.apiBase(), exe, false, false)
	if want := "koya を更新しました: v0.3.0 → v0.4.0（" + d + "/koya）\n"; r.code != 0 || r.stdout != want {
		t.Fatalf("結果 %+v", r)
	}
	if got := readFile(t, exe); got != "NEWBIN" {
		t.Errorf("中身 %q", got)
	}
}

// AC-0012-35: OS を windows にして入れ替えると、元のファイルは .old に退避され、前の .old は消える。続けて片付けると .old は無くなる。
func TestAC_0012_35_ReplaceWindowsKeepsOld(t *testing.T) {
	d := t.TempDir()
	exe := filepath.Join(d, "koya.exe")
	writeFile(t, exe, "OLDEXE")
	writeFile(t, exe+".old", "OLDOLD")
	if err := Replace(infrastructure.OSFileSystem{}, "windows", exe, []byte("NEWEXE")); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, exe); got != "NEWEXE" {
		t.Errorf("koya.exe %q", got)
	}
	if got := readFile(t, exe+".old"); got != "OLDEXE" {
		t.Errorf("koya.exe.old %q", got)
	}
	noTempLeft(t, d)
	CleanupOld(infrastructure.OSFileSystem{}, "windows", func() (string, error) { return exe, nil })
	logStat(t, exe+".old")
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Errorf("koya.exe.old が残った: %v", err)
	}
}

// failingRename は、決めた名前の変更だけを失敗させるファイルの操作。
type failingRename struct {
	infrastructure.OSFileSystem
	fail func(oldpath, newpath string) error
}

func (f failingRename) Rename(oldpath, newpath string) error {
	if err := f.fail(oldpath, newpath); err != nil {
		return err
	}
	return os.Rename(oldpath, newpath)
}

// AC-0012-42: Windows で一時ファイルの名前の変更に失敗したら .old を戻す（案内は付けない）。戻すのも失敗したら .old が残る。
func TestAC_0012_42_ReplaceWindowsRollback(t *testing.T) {
	denied := errors.New("rename tmp koya.exe: access is denied")
	for _, c := range []struct {
		name         string
		failRollback bool
	}{{"a", false}, {"b", true}} {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			exe := filepath.Join(d, "koya.exe")
			writeFile(t, exe, "OLDEXE")
			fs := failingRename{fail: func(oldpath, newpath string) error {
				if newpath == exe && strings.HasPrefix(filepath.Base(oldpath), ".koya-update-") {
					return denied
				}
				if c.failRollback && oldpath == exe+".old" && newpath == exe {
					return errors.New("rename koya.exe.old koya.exe: access is denied")
				}
				return nil
			}}
			err := Replace(fs, "windows", exe, []byte("NEWEXE"))
			t.Logf("実際: エラー=%v", err)
			if err == nil || err.Error() != "rename tmp koya.exe: access is denied" {
				t.Fatalf("エラー %v", err)
			}
			if !c.failRollback {
				if got := readFile(t, exe); got != "OLDEXE" {
					t.Errorf("koya.exe %q", got)
				}
				logStat(t, exe+".old")
				if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
					t.Errorf("koya.exe.old がある: %v", err)
				}
			} else {
				logStat(t, exe)
				if _, err := os.Stat(exe); !os.IsNotExist(err) {
					t.Errorf("koya.exe がある: %v", err)
				}
				if got := readFile(t, exe+".old"); got != "OLDEXE" {
					t.Errorf("koya.exe.old %q", got)
				}
			}
			noTempLeft(t, d)
		})
	}
}

// AC-0012-02: OS を windows にして片付けると、<D>/koya.exe.old は無くなり、<D>/koya.exe は残る。
func TestAC_0012_02_CleanupOldWindows(t *testing.T) {
	d := t.TempDir()
	exe := filepath.Join(d, "koya.exe")
	writeFile(t, exe, "x")
	writeFile(t, exe+".old", "y")
	CleanupOld(infrastructure.OSFileSystem{}, "windows", func() (string, error) { return exe, nil })
	logStat(t, exe+".old")
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Errorf("koya.exe.old が残った: %v", err)
	}
	logStat(t, exe)
	if _, err := os.Stat(exe); err != nil {
		t.Errorf("koya.exe が無い: %v", err)
	}
}

// AC-0012-38: .old が無い・消せない・パスが分からない・Windows 以外では、何もせずエラーも返さない。
func TestAC_0012_38_CleanupOldNoop(t *testing.T) {
	fs := infrastructure.OSFileSystem{}
	t.Run("a_no_old", func(t *testing.T) {
		d := t.TempDir()
		exe := filepath.Join(d, "koya.exe")
		writeFile(t, exe, "x")
		CleanupOld(fs, "windows", func() (string, error) { return exe, nil })
		logStat(t, exe)
		if _, err := os.Stat(exe); err != nil {
			t.Error(err)
		}
	})
	t.Run("b_dir", func(t *testing.T) {
		d := t.TempDir()
		exe := filepath.Join(d, "koya.exe")
		writeFile(t, exe, "x")
		if err := os.Mkdir(exe+".old", 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(exe+".old", "a.txt"), "a")
		CleanupOld(fs, "windows", func() (string, error) { return exe, nil })
		logStat(t, filepath.Join(exe+".old", "a.txt"))
		if _, err := os.Stat(filepath.Join(exe+".old", "a.txt")); err != nil {
			t.Errorf("a.txt が無い: %v", err)
		}
	})
	t.Run("c_no_path", func(t *testing.T) {
		CleanupOld(fs, "windows", func() (string, error) { return "", errors.New("unknown") })
		t.Logf("実際: 片付け=%s", actualQ("パニックせずに戻った"))
	})
	t.Run("d_linux", func(t *testing.T) {
		d := t.TempDir()
		exe := filepath.Join(d, "koya")
		writeFile(t, exe, "x")
		writeFile(t, exe+".old", "y")
		CleanupOld(fs, "linux", func() (string, error) { return exe, nil })
		logStat(t, exe+".old")
		if _, err := os.Stat(exe + ".old"); err != nil {
			t.Errorf("koya.old が消えた: %v", err)
		}
	})
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}
