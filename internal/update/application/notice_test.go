package application

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/perorin0418/koya/internal/update/domain"
	"github.com/perorin0418/koya/internal/update/infrastructure"
)

// 新しい版のお知らせの受入基準のうち、本体の更新が受け持つ部分（REQ-0012-03〜05）を、入口が問い合わせたときの単体の検査で確かめる。
// 入口が問い合わせるかを決める部分（疑似端末・KOYA_NO_UPDATE_CHECK・サブコマンド）と、標準エラーの行・終了コードは、CLI 全体の検査で確かめる。

// noticeAPI は、/repos/perorin0418/koya/releases/latest に tag を返す偽の API のサーバー。
func noticeAPI(t *testing.T, tag string) *fakeServer {
	t.Helper()
	api := newFakeServer(t)
	api.body(latestPath, fmt.Sprintf(`{"tag_name":%q,"assets":[]}`, tag))
	return api
}

// askNotice は、キャッシュの置き場所を cache にして、今の版 cur でお知らせを問い合わせる（入口が「koya: 」を付けて出す文を返す）。
func askNotice(apiBase, cache, cur string) string {
	n := NewNoticeService(apiBase)
	n.CacheDir = func() (string, error) { return cache, nil }
	msg, ok := n.Notice(domain.Version(cur))
	if !ok {
		return ""
	}
	return string(msg)
}

func notice(cur, latest string) string {
	return "新しい版があります: " + cur + " → " + latest + "（koya self-update で更新できます）"
}

func recordPath(cache string) string { return filepath.Join(cache, "koya", "update-check.json") }

func putRecord(t *testing.T, cache, content string) {
	t.Helper()
	p := recordPath(cache)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func recordAt(at time.Time, latest string) string {
	return fmt.Sprintf(`{"checked_at":%q,"latest":%q}`, at.Format(time.RFC3339), latest)
}

func noRecord(t *testing.T, cache string) {
	t.Helper()
	logStat(t, recordPath(cache))
	if _, err := os.Stat(recordPath(cache)); !os.IsNotExist(err) {
		t.Errorf("update-check.json ができた: %v", err)
	}
}

// AC-0012-03: 新しい版があれば、問い合わせて（1 回）お知らせの文を返す。
func TestAC_0012_03_NoticeNewerVersion(t *testing.T) {
	api := noticeAPI(t, "v0.4.0")
	cache := t.TempDir()
	if got := actual(t, "お知らせ", askNotice(api.apiBase(), cache, "v0.3.0")); got != notice("v0.3.0", "v0.4.0") {
		t.Fatalf("お知らせ %q", got)
	}
	if n := actual(t, "要求の回数", len(api.reqs())); n != 1 {
		t.Errorf("要求 %d 回", n)
	}
}

// AC-0012-06: 今の版が読めない・キャッシュの置き場所が決まらないときは、問い合わせず、記録も作らない。
func TestAC_0012_06_NoticeNotApplicable(t *testing.T) {
	t.Run("a_dev", func(t *testing.T) {
		api := noticeAPI(t, "v0.4.0")
		cache := t.TempDir()
		if got := actual(t, "お知らせ", askNotice(api.apiBase(), cache, string(CurrentVersion("")))); got != "" {
			t.Errorf("お知らせ %q", got)
		}
		if n := actual(t, "要求の回数", len(api.reqs())); n != 0 {
			t.Errorf("要求 %d 回", n)
		}
		noRecord(t, cache)
	})
	if goruntime.GOOS == "windows" || goruntime.GOOS == "darwin" {
		t.Skip("XDG_CACHE_HOME・HOME でキャッシュの置き場所が決まるのは Windows・macOS 以外")
	}
	for _, c := range []struct{ name, xdg, home string }{
		{"b_relative", "cache", t.TempDir()},
		{"c_empty", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := noticeAPI(t, "v0.4.0")
			wd := t.TempDir()
			t.Chdir(wd)
			t.Setenv("XDG_CACHE_HOME", c.xdg)
			t.Setenv("HOME", c.home)
			n := NewNoticeService(api.apiBase())
			msg, ok := n.Notice("v0.3.0")
			t.Logf("実際: お知らせ=%s あり=%v", actualQ(msg), ok)
			if ok || msg != "" {
				t.Errorf("お知らせ %q", msg)
			}
			if n := actual(t, "要求の回数", len(api.reqs())); n != 0 {
				t.Errorf("要求 %d 回", n)
			}
			noRecord(t, filepath.Join(wd, "cache"))
			if c.home != "" {
				noRecord(t, filepath.Join(c.home, ".cache"))
			}
		})
	}
}

// AC-0012-08: 前回の確認から 6 時間たっていなければ問い合わせず、記録の latest を使い、記録を書き換えない。
func TestAC_0012_08_NoticeUsesRecentRecord(t *testing.T) {
	api := noticeAPI(t, "v0.9.0")
	cache := t.TempDir()
	content := recordAt(time.Now().Add(-time.Hour), "v0.4.0")
	putRecord(t, cache, content)
	if got := actual(t, "お知らせ", askNotice(api.apiBase(), cache, "v0.3.0")); got != notice("v0.3.0", "v0.4.0") {
		t.Errorf("お知らせ %q", got)
	}
	if n := actual(t, "要求の回数", len(api.reqs())); n != 0 {
		t.Errorf("要求 %d 回", n)
	}
	if got := readFile(t, recordPath(cache)); got != content {
		t.Errorf("記録が変わった: %s", got)
	}
}

// AC-0012-09: 6 時間以上前・未来の時刻・読めない記録では問い合わせ、記録を書き換える。
func TestAC_0012_09_NoticeQueries(t *testing.T) {
	now := time.Now()
	cases := map[string]string{
		"a_6h1m":   recordAt(now.Add(-6*time.Hour-time.Minute), "v0.4.0"),
		"b_future": recordAt(now.Add(time.Hour), "v0.4.0"),
		"c_broken": "not json",
		"d_no_at":  `{"latest":"v0.4.0"}`,
		"e_number": `{"latest":"v0.4.0","checked_at":123}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			api := noticeAPI(t, "v0.9.0")
			cache := t.TempDir()
			putRecord(t, cache, content)
			from := time.Now()
			got := askNotice(api.apiBase(), cache, "v0.3.0")
			to := time.Now()
			t.Logf("実際: お知らせ=%s", actualQ(got))
			if got != notice("v0.3.0", "v0.9.0") {
				t.Errorf("お知らせ %q", got)
			}
			if n := actual(t, "要求の回数", len(api.reqs())); n != 1 {
				t.Errorf("要求 %d 回", n)
			}
			rec := infrastructure.LoadUpdateCheck(recordPath(cache))
			t.Logf("実際: 記録の checked_at=%v latest=%s", rec.CheckedAt, actualQ(rec.Latest))
			if !within(rec.CheckedAt, from, to) || rec.Latest != "v0.9.0" {
				t.Errorf("記録 %+v", rec)
			}
		})
	}
}

// AC-0012-39: 記録は Go 1.24 の encoding/json の Unmarshal のとおりに読む（型の違う latest は無視、項目名は大文字小文字を区別しない、同じ項目は後ろ、読めない checked_at で止まる）。
func TestAC_0012_39_NoticeRecordDecoding(t *testing.T) {
	ts := time.Now().Add(-time.Hour).Format(time.RFC3339)
	cases := []struct {
		name, content string
		status        int // 偽の API のサーバーが返す状態（0 なら v0.9.0 を返す）
		requests      int
		want          string
		wantRaw       string // 書かれた記録に含まれるはずの文字列
	}{
		{"a", `{"latest":1,"checked_at":"` + ts + `"}`, 0, 0, "", ""},
		{"b", `{"Checked_At":"` + ts + `","LATEST":"v0.4.0"}`, 0, 0, notice("v0.3.0", "v0.4.0"), ""},
		{"c", `{"checked_at":"2000-01-01T00:00:00Z","latest":"v0.4.0","checked_at":"` + ts + `"}`, 0, 0, notice("v0.3.0", "v0.4.0"), ""},
		{"d", `{"checked_at":"bad","latest":"v0.4.0"}`, http.StatusInternalServerError, 1, "", `"latest":""`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := noticeAPI(t, "v0.9.0")
			if c.status != 0 {
				api.status(latestPath, c.status)
			}
			cache := t.TempDir()
			putRecord(t, cache, c.content)
			if got := actual(t, "お知らせ", askNotice(api.apiBase(), cache, "v0.3.0")); got != c.want {
				t.Errorf("お知らせ %q", got)
			}
			if n := actual(t, "要求の回数", len(api.reqs())); n != c.requests {
				t.Errorf("要求 %d 回", n)
			}
			if c.wantRaw != "" && !strings.Contains(readFile(t, recordPath(cache)), c.wantRaw) {
				t.Errorf("記録 %s", readFile(t, recordPath(cache)))
			}
		})
	}
}

// AC-0012-43: null は付けないのと同じ。一番外側がオブジェクトでなければ、記録が無いものとする。
func TestAC_0012_43_NoticeRecordNullAndNonObject(t *testing.T) {
	ts := time.Now().Add(-time.Hour).Format(time.RFC3339)
	cases := []struct {
		name, content string
		requests      int
		want, wantRaw string
	}{
		{"a", `{"checked_at":null,"latest":"v0.4.0"}`, 1, notice("v0.3.0", "v0.4.0"), `"latest":"v0.4.0"`},
		{"b", `[]`, 1, "", `"latest":""`},
		{"c", `"x"`, 1, "", `"latest":""`},
		{"d", `[{"checked_at":"` + ts + `","latest":"v0.4.0"}]`, 1, "", `"latest":""`},
		{"e", `{"checked_at":"` + ts + `","latest":null}`, 0, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := newFakeServer(t)
			api.status(latestPath, http.StatusInternalServerError)
			cache := t.TempDir()
			putRecord(t, cache, c.content)
			if got := actual(t, "お知らせ", askNotice(api.apiBase(), cache, "v0.3.0")); got != c.want {
				t.Errorf("お知らせ %q", got)
			}
			if n := actual(t, "要求の回数", len(api.reqs())); n != c.requests {
				t.Errorf("要求 %d 回", n)
			}
			if c.wantRaw != "" && !strings.Contains(readFile(t, recordPath(cache)), c.wantRaw) {
				t.Errorf("記録 %s", readFile(t, recordPath(cache)))
			}
		})
	}
}

// AC-0012-10: 問い合わせに失敗しても確認した時刻は書き換え、latest は残す。続けての起動では問い合わせない。
func TestAC_0012_10_NoticeQueryFailureKeepsLatest(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
	}{{"a_500", http.StatusInternalServerError, ""}, {"b_type", 0, `{"tag_name":1}`}} {
		t.Run(c.name, func(t *testing.T) {
			api := newFakeServer(t)
			if c.status != 0 {
				api.status(latestPath, c.status)
			} else {
				api.body(latestPath, c.body)
			}
			cache := t.TempDir()
			putRecord(t, cache, recordAt(time.Now().Add(-7*time.Hour), "v0.4.0"))
			from := time.Now()
			got := askNotice(api.apiBase(), cache, "v0.3.0")
			to := time.Now()
			t.Logf("実際: 1 回目のお知らせ=%s", actualQ(got))
			t.Logf("実際: 要求の回数=%d", len(api.reqs()))
			if got != notice("v0.3.0", "v0.4.0") || len(api.reqs()) != 1 {
				t.Fatalf("1 回目 %q・要求 %d 回", got, len(api.reqs()))
			}
			rec := infrastructure.LoadUpdateCheck(recordPath(cache))
			t.Logf("実際: 記録の checked_at=%v latest=%s", rec.CheckedAt, actualQ(rec.Latest))
			if !within(rec.CheckedAt, from, to) || rec.Latest != "v0.4.0" {
				t.Errorf("記録 %+v", rec)
			}
			if got := actual(t, "2 回目のお知らせ", askNotice(api.apiBase(), cache, "v0.3.0")); got != notice("v0.3.0", "v0.4.0") || actual(t, "要求の回数", len(api.reqs())) != 1 {
				t.Errorf("2 回目 %q・要求 %d 回", got, len(api.reqs()))
			}
		})
	}
}

// AC-0012-11: 問い合わせは 3 秒で打ち切り、前の latest でお知らせする。
func TestAC_0012_11_NoticeTimeout(t *testing.T) {
	api := newFakeServer(t)
	api.handle(latestPath, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(10 * time.Second):
			fmt.Fprint(w, `{"tag_name":"v0.9.0","assets":[]}`)
		case <-r.Context().Done():
		}
	})
	cache := t.TempDir()
	before := recordAt(time.Now().Add(-7*time.Hour), "v0.4.0")
	putRecord(t, cache, before)
	start := time.Now()
	got := askNotice(api.apiBase(), cache, "v0.3.0")
	took := time.Since(start)
	t.Logf("実際: かかった時間=%v", took)
	t.Logf("実際: お知らせ=%s", actualQ(got))
	if took < 3*time.Second || took >= 8*time.Second {
		t.Errorf("かかった時間 %v", took)
	}
	if got != notice("v0.3.0", "v0.4.0") {
		t.Errorf("お知らせ %q", got)
	}
	rec := infrastructure.LoadUpdateCheck(recordPath(cache))
	t.Logf("実際: 記録の latest=%s", actualQ(rec.Latest))
	if readFile(t, recordPath(cache)) == before || rec.Latest != "v0.4.0" {
		t.Errorf("記録 %+v", rec)
	}
}

// AC-0012-12: tag_name が無ければ latest を空に書き換え、お知らせしない。
func TestAC_0012_12_NoticeEmptyTag(t *testing.T) {
	api := newFakeServer(t)
	api.body(latestPath, `{"assets":[]}`)
	cache := t.TempDir()
	putRecord(t, cache, recordAt(time.Now().Add(-7*time.Hour), "v0.4.0"))
	if got := actual(t, "お知らせ", askNotice(api.apiBase(), cache, "v0.3.0")); got != "" {
		t.Errorf("お知らせ %q", got)
	}
	if raw := readFile(t, recordPath(cache)); !strings.Contains(raw, `"latest":""`) {
		t.Errorf("記録 %s", raw)
	}
}

// AC-0012-13: 記録を書けなくても無視し、お知らせは出す。
func TestAC_0012_13_NoticeUnwritableCache(t *testing.T) {
	skipUnlessUnixNonRoot(t)
	api := noticeAPI(t, "v0.4.0")
	cache := t.TempDir()
	if err := os.Chmod(cache, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(cache, 0o755) })
	if got := actual(t, "お知らせ", askNotice(api.apiBase(), cache, "v0.3.0")); got != notice("v0.3.0", "v0.4.0") {
		t.Errorf("お知らせ %q", got)
	}
	if n := actual(t, "要求の回数", len(api.reqs())); n != 1 {
		t.Errorf("要求 %d 回", n)
	}
	noRecord(t, cache)
}

// AC-0012-14: 記録の latest が読めて今の版より新しいときだけお知らせし、版は元の文字列のまま出す。
func TestAC_0012_14_NoticeComparison(t *testing.T) {
	cases := []struct{ cur, latest, want string }{
		{"v0.3.0", "v0.3.0", ""},
		{"v0.5.0", "v0.4.0", ""},
		{"v0.3.0", "", ""},
		{"v0.3.0", "nightly", ""},
		{"v0.4.0-dev", "v0.4.0", ""},
		{"v0.3.0-rc1", "v0.4.0+meta", notice("v0.3.0-rc1", "v0.4.0+meta")},
	}
	for _, c := range cases {
		t.Run(c.cur+"_"+c.latest, func(t *testing.T) {
			api := newFakeServer(t)
			cache := t.TempDir()
			putRecord(t, cache, recordAt(time.Now().Add(-time.Hour), c.latest))
			if got := actual(t, "お知らせ", askNotice(api.apiBase(), cache, c.cur)); got != c.want {
				t.Errorf("お知らせ %q", got)
			}
			if n := actual(t, "要求の回数", len(api.reqs())); n != 0 {
				t.Errorf("要求 %d 回", n)
			}
		})
	}
}
