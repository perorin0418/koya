//go:build linux

package main

// FEAT-0012 の、新しい版のお知らせ（標準エラーを疑似端末につなぐもの）を、ビルドした koya で確かめる受入基準。

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

const noticeLine = "koya: 新しい版があります: v0.3.0 → v0.4.0（koya self-update で更新できます）"
const fooLine = "koya: \"foo\" というコマンドはありません（koya help で一覧を表示）"

// runTTY は、標準エラーを疑似端末につないで koya を動かす（標準出力はパイプ）。
func (c *cli) runTTY(args ...string) result {
	c.t.Helper()
	p := openPTY(c.t)
	cmd := c.command(args...)
	var so bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, p.slave
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	p.started()
	err := cmd.Wait()
	r := result{stdout: so.String(), stderr: p.output()}
	if err != nil {
		r.code = cmd.ProcessState.ExitCode()
	}
	return r
}

func (c *cli) record() string {
	return filepath.Join(c.env["XDG_CACHE_HOME"], "koya", "update-check.json")
}

func (c *cli) putRecord(content string) {
	c.t.Helper()
	c.write(c.record(), content)
}

func recordAt(at time.Time, latest string) string {
	return fmt.Sprintf(`{"checked_at":%q,"latest":%q}`, at.Format(time.RFC3339Nano), latest)
}

// freshCache は XDG_CACHE_HOME を空の一時フォルダーにし直す。
func (c *cli) freshCache() {
	d, err := os.MkdirTemp(c.root, "cache")
	if err != nil {
		c.t.Fatal(err)
	}
	c.env["XDG_CACHE_HOME"] = d
}

func firstLine(s string) string { return strings.SplitN(s, "\n", 2)[0] }

// readRecord は記録を読み、checked_at の時刻と latest を返す。
func readRecord(t *testing.T, path string) (time.Time, string, string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 記録のファイル=%s", actualQ(b))
	m := regexp.MustCompile(`^\{"checked_at":"([^"]*)","latest":"([^"]*)"\}$`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatalf("記録の形 %q", b)
	}
	at, err := time.Parse(time.RFC3339Nano, m[1])
	if err != nil {
		t.Fatal(err)
	}
	return at, m[2], string(b)
}

func checkedDuring(t *testing.T, path string, from, to time.Time, latest string) {
	t.Helper()
	at, got, raw := readRecord(t, path)
	if at.Before(from.Truncate(time.Second)) || at.After(to) || got != latest {
		t.Errorf("記録 %s（%v〜%v の間・latest %s のはず）", raw, from, to, latest)
	}
}

// AC-0012-03: 新しい版があれば、問い合わせて（1 回）お知らせを出し、続けて振り分ける。
func TestAC_0012_03_NoticeCLI(t *testing.T) {
	setAPI(t, latestTag("v0.4.0"))
	c := newCLI(t)
	r := c.runTTY("foo")
	r.log(t)
	logAPI(t)
	if r.code != 1 || r.stderr != noticeLine+"\n"+fooLine+"\n" || len(apiRequests()) != 1 {
		t.Errorf("%+v 要求 %d 回", r, len(apiRequests()))
	}
}

// AC-0012-04: 引数なし・self-update・version・help・win _ では問い合わせない。
func TestAC_0012_04_NoticeSkipped(t *testing.T) {
	setAPI(t, latestTag("v0.4.0"))
	c := newCLI(t)
	for _, args := range [][]string{{}, {"--verbose"}, {"self-update", "-h"}, {"version"}, {"--version"}, {"help"}, {"-h"}, {"--help"}, {"--verbose", "help"}, {"win", "_x"}} {
		c.freshCache()
		resetAPIHits()
		r := c.runTTY(args...)
		r.log(t)
		logAPI(t)
		_, recErr := os.Stat(c.record())
		t.Logf("実際: 記録があるか=%s", actualQ(fmt.Sprint(recErr == nil)))
		if len(apiRequests()) != 0 || strings.Contains(r.stderr, "koya: 新しい版があります") {
			t.Errorf("%v: %+v", args, r)
		}
		if _, err := os.Stat(c.record()); err == nil {
			t.Errorf("%v: 記録ができました", args)
		}
		if len(args) > 0 && args[0] == "win" && (r.code != 1 || r.stderr != "koya: koya win _x というコマンドはありません（koya help win）\n") {
			t.Errorf("win _x: %+v", r)
		}
	}
}

// AC-0012-05: KOYA_NO_UPDATE_CHECK・標準エラーが端末でないときは問い合わせない。/dev/null は端末なので問い合わせる。
func TestAC_0012_05_NoticeConditions(t *testing.T) {
	setAPI(t, latestTag("v0.4.0"))
	c := newCLI(t)
	check := func(name string, r result, reqs int, record bool) {
		t.Helper()
		logAPI(t)
		_, recErr := os.Stat(c.record())
		t.Logf("実際: %s: 記録があるか=%s", name, actualQ(fmt.Sprint(recErr == nil)))
		if n := len(apiRequests()); n != reqs {
			t.Errorf("%s: 要求 %d 回", name, n)
		}
		if _, err := os.Stat(c.record()); (err == nil) != record {
			t.Errorf("%s: 記録の有無 %v", name, err == nil)
		}
	}
	// (a)
	c.freshCache()
	resetAPIHits()
	c.env["KOYA_NO_UPDATE_CHECK"] = "0"
	r := c.runTTY("foo")
	check("a", r, 0, false)
	r.expect(t, 1, "", fooLine+"\n")
	delete(c.env, "KOYA_NO_UPDATE_CHECK")
	// (b) パイプ
	c.freshCache()
	resetAPIHits()
	r = c.run("foo")
	check("b", r, 0, false)
	r.expectErr(t, fooLine+"\n")
	// (c) 通常のファイル
	c.freshCache()
	resetAPIHits()
	f, _ := os.Create(filepath.Join(c.root, "stderr.txt"))
	cmd := c.command("foo")
	cmd.Stderr = f
	cmd.Run()
	f.Close()
	b, _ := os.ReadFile(f.Name())
	check("c", r, 0, false)
	t.Logf("実際: 標準エラー（通常のファイル）=%s", actualQ(b))
	if string(b) != fooLine+"\n" {
		t.Errorf("c: %q", b)
	}
	// (d) /dev/null
	c.freshCache()
	resetAPIHits()
	null, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	cmd = c.command("foo")
	cmd.Stderr = null
	cmd.Run()
	null.Close()
	check("d", result{}, 1, true)
	// (e)(f)
	for _, x := range []struct {
		args []string
		out  string
	}{{[]string{"win"}, specBlock(t, "AC-0001-08")}, {[]string{"ls", "-h"}, specBlockN(t, "AC-0007-11", 0)}} {
		c.freshCache()
		resetAPIHits()
		r := c.runTTY(x.args...)
		check(strings.Join(x.args, " "), r, 1, true)
		r.expect(t, 0, x.out, noticeLine+"\n")
	}
}

// AC-0012-06: 版が読めない・記録の場所が決まらないときは問い合わせない。
func TestAC_0012_06_NoticeNotApplicableCLI(t *testing.T) {
	setAPI(t, latestTag("v0.4.0"))
	c := newCLI(t)
	c.bin = koyaBin(t, "")
	c.runTTY("foo").expect(t, 1, "", fooLine+"\n")
	c.bin = koyaBin(t, "v0.3.0")
	c.env["XDG_CACHE_HOME"] = "cache"
	c.runTTY("foo").expect(t, 1, "", fooLine+"\n")
	c.env["XDG_CACHE_HOME"], c.env["HOME"] = "", ""
	c.runTTY("foo").expect(t, 1, "", fooLine+"\n")
	logAPI(t)
	if n := len(apiRequests()); n != 0 {
		t.Errorf("要求 %d 回", n)
	}
	// 作業ディレクトリ・HOME・XDG_CACHE_HOME を含む一時フォルダーの全体を走査し、どこにも記録が無いことを確かめる
	filepath.WalkDir(c.root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "update-check.json" {
			t.Logf("実際: 見つかった記録=%s", actualQ(p))
			t.Errorf("記録ができました: %s", p)
		}
		return nil
	})
}

// AC-0012-07: 記録のフォルダーとファイルの権限と、中身の形。
func TestAC_0012_07_RecordFile(t *testing.T) {
	setAPI(t, latestTag("v0.4.0"))
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	c := newCLI(t)
	c.freshCache()
	from := time.Now()
	c.runTTY("foo")
	to := time.Now()
	dir, _ := os.Stat(filepath.Dir(c.record()))
	f, err := os.Stat(c.record())
	if dir != nil {
		t.Logf("実際: 記録のフォルダーの権限=%s", actualQ(dir.Mode().Perm().String()))
	}
	if f != nil {
		t.Logf("実際: 記録のファイルの権限=%s", actualQ(f.Mode().Perm().String()))
	}
	t.Logf("実際: 記録の Stat のエラー=%s", actualQ(fmt.Sprint(err)))
	if err != nil || dir.Mode().Perm() != 0o755 || f.Mode().Perm() != 0o644 {
		t.Fatalf("権限 %v %v %v", dir, f, err)
	}
	b, _ := os.ReadFile(c.record())
	t.Logf("実際: 記録のファイル=%s", actualQ(b))
	if !regexp.MustCompile(`^\{"checked_at":"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d*[1-9])?(Z|[+-]\d{2}:\d{2})","latest":"v0\.4\.0"\}$`).Match(b) {
		t.Errorf("中身 %q", b)
	}
	checkedDuring(t, c.record(), from, to, "v0.4.0")
}

// AC-0012-08: 6 時間たっていなければ問い合わせず、記録の latest を使う。
func TestAC_0012_08_RecentRecordCLI(t *testing.T) {
	setAPI(t, latestTag("v0.9.0"))
	c := newCLI(t)
	content := recordAt(time.Now().Add(-time.Hour), "v0.4.0")
	c.putRecord(content)
	r := c.runTTY("foo")
	b, _ := os.ReadFile(c.record())
	r.log(t)
	logAPI(t)
	t.Logf("実際: 記録のファイル=%s", actualQ(b))
	if len(apiRequests()) != 0 || firstLine(r.stderr) != noticeLine || string(b) != content {
		t.Errorf("%+v 記録 %q", r, b)
	}
}

// AC-0012-09: 古い・未来の・読めない記録なら問い合わせて書き換える。
func TestAC_0012_09_QueryAndRewriteCLI(t *testing.T) {
	setAPI(t, latestTag("v0.9.0"))
	now := time.Now()
	for name, content := range map[string]string{
		"a": recordAt(now.Add(-6*time.Hour-time.Minute), "v0.4.0"),
		"b": recordAt(now.Add(time.Hour), "v0.4.0"),
		"c": "not json",
		"d": `{"latest":"v0.4.0"}`,
		"e": `{"latest":"v0.4.0","checked_at":123}`,
	} {
		c := newCLI(t)
		c.putRecord(content)
		resetAPIHits()
		from := time.Now()
		r := c.runTTY("foo")
		t.Logf("実際: %s: 標準エラー=%s", name, actualQ(r.stderr))
		logAPI(t)
		if len(apiRequests()) != 1 || firstLine(r.stderr) != "koya: 新しい版があります: v0.3.0 → v0.9.0（koya self-update で更新できます）" {
			t.Errorf("%s: %+v", name, r)
		}
		checkedDuring(t, c.record(), from, time.Now(), "v0.9.0")
	}
}

// AC-0012-10: 問い合わせが失敗しても時刻は書き換え、latest は残す。続けての実行では問い合わせない。
func TestAC_0012_10_QueryFailureCLI(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"a": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) },
		"b": releaseJSON(`{"tag_name":1}`),
	} {
		setAPI(t, h)
		c := newCLI(t)
		c.putRecord(recordAt(time.Now().Add(-7*time.Hour), "v0.4.0"))
		from := time.Now()
		r := c.runTTY("foo")
		t.Logf("実際: %s 1 回目: 標準エラー=%s", name, actualQ(r.stderr))
		logAPI(t)
		if len(apiRequests()) != 1 || r.stderr != noticeLine+"\n"+fooLine+"\n" {
			t.Errorf("%s 1 回目: %+v", name, r)
		}
		checkedDuring(t, c.record(), from, time.Now(), "v0.4.0")
		r = c.runTTY("foo")
		t.Logf("実際: %s 2 回目: 標準エラー=%s", name, actualQ(r.stderr))
		logAPI(t)
		if len(apiRequests()) != 1 || firstLine(r.stderr) != noticeLine {
			t.Errorf("%s 2 回目: %+v", name, r)
		}
	}
}

// AC-0012-11: 問い合わせは 3 秒で打ち切る。
func TestAC_0012_11_QueryTimeoutCLI(t *testing.T) {
	setAPI(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(10 * time.Second):
		case <-r.Context().Done():
		}
		fmt.Fprint(w, `{"tag_name":"v0.9.0"}`)
	})
	c := newCLI(t)
	c.putRecord(recordAt(time.Now().Add(-7*time.Hour), "v0.4.0"))
	start := time.Now()
	r := c.runTTY("foo")
	d := time.Since(start)
	t.Logf("実際: かかった時間=%s", actualQ(d.String()))
	r.log(t)
	if d < 3*time.Second || d >= 8*time.Second || firstLine(r.stderr) != noticeLine || r.code != 1 {
		t.Errorf("%v %+v", d, r)
	}
	checkedDuring(t, c.record(), start, time.Now(), "v0.4.0")
}

// AC-0012-12: tag_name が無ければ latest を空に書き換え、お知らせは出さない。
func TestAC_0012_12_EmptyTagCLI(t *testing.T) {
	setAPI(t, releaseJSON(`{"assets":[]}`))
	c := newCLI(t)
	c.putRecord(recordAt(time.Now().Add(-7*time.Hour), "v0.4.0"))
	r := c.runTTY("foo")
	t.Logf("実際: 標準エラー=%s", actualQ(r.stderr))
	if _, latest, _ := readRecord(t, c.record()); latest != "" || strings.Contains(r.stderr, "koya: 新しい版があります") {
		t.Errorf("%+v latest %q", r, latest)
	}
}

// AC-0012-13: 記録を書けなくても何も出さない。
func TestAC_0012_13_RecordNotWritable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root では書き込めないフォルダーを作れない")
	}
	setAPI(t, latestTag("v0.4.0"))
	c := newCLI(t)
	ro := filepath.Join(c.root, "ro")
	os.MkdirAll(ro, 0o555)
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	c.env["XDG_CACHE_HOME"] = ro
	c.runTTY("foo").expect(t, 1, "", noticeLine+"\n"+fooLine+"\n")
	logAPI(t)
	if len(apiRequests()) != 1 {
		t.Errorf("要求 %d 回", len(apiRequests()))
	}
	_, recErr := os.Stat(c.record())
	t.Logf("実際: 記録があるか=%s", actualQ(fmt.Sprint(recErr == nil)))
	if _, err := os.Stat(c.record()); err == nil {
		t.Error("記録が書かれました")
	}
}

// AC-0012-14: 今の版と latest の比べ方。元の文字列のまま出す。
func TestAC_0012_14_CompareCLI(t *testing.T) {
	setAPI(t, latestTag("v9.9.9"))
	for _, x := range []struct{ cur, latest, want string }{
		{"v0.3.0", "v0.3.0", ""},
		{"v0.5.0", "v0.4.0", ""},
		{"v0.3.0", "", ""},
		{"v0.3.0", "nightly", ""},
		{"v0.4.0-dev", "v0.4.0", ""},
		{"v0.3.0-rc1", "v0.4.0+meta", "koya: 新しい版があります: v0.3.0-rc1 → v0.4.0+meta（koya self-update で更新できます）"},
	} {
		c := newCLI(t)
		c.bin = koyaBin(t, x.cur)
		c.putRecord(recordAt(time.Now().Add(-time.Hour), x.latest))
		r := c.runTTY("foo")
		got := ""
		if strings.HasPrefix(r.stderr, "koya: 新しい版があります") {
			got = firstLine(r.stderr)
		}
		t.Logf("実際: (%s, %s): 標準エラー=%s", x.cur, x.latest, actualQ(r.stderr))
		if got != x.want {
			t.Errorf("(%s, %s): %q", x.cur, x.latest, r.stderr)
		}
	}
	logAPI(t)
	if n := len(apiRequests()); n != 0 {
		t.Errorf("要求 %d 回", n)
	}
}

// AC-0012-39: 記録の項目の型の違い・大文字小文字・重なり・読めない時刻。
func TestAC_0012_39_RecordDecodingCLI(t *testing.T) {
	ts := time.Now().Add(-time.Hour).Format(time.RFC3339)
	for _, x := range []struct {
		name, content string
		fail          bool
		reqs          int
		notice        string
		latest        string // 書き換わったときの latest（reqs が 1 のとき）
	}{
		{"a", `{"latest":1,"checked_at":"` + ts + `"}`, false, 0, "", ""},
		{"b", `{"Checked_At":"` + ts + `","LATEST":"v0.4.0"}`, false, 0, noticeLine, ""},
		{"c", `{"checked_at":"2000-01-01T00:00:00Z","latest":"v0.4.0","checked_at":"` + ts + `"}`, false, 0, noticeLine, ""},
		{"d", `{"checked_at":"bad","latest":"v0.4.0"}`, true, 1, "", ""},
	} {
		if x.fail {
			setAPI(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
		} else {
			setAPI(t, latestTag("v0.9.0"))
		}
		c := newCLI(t)
		c.putRecord(x.content)
		r := c.runTTY("foo")
		got := ""
		if strings.HasPrefix(r.stderr, "koya: 新しい版があります") {
			got = firstLine(r.stderr)
		}
		t.Logf("実際: %s: 終了コード=%d", x.name, r.code)
		t.Logf("実際: %s: 標準エラー=%s", x.name, actualQ(r.stderr))
		logAPI(t)
		if len(apiRequests()) != x.reqs || got != x.notice || r.code != 1 || r.stderr != noticeThen(x.notice) {
			t.Errorf("%s: %+v 要求 %d 回", x.name, r, len(apiRequests()))
		}
		if x.reqs == 1 {
			if _, latest, _ := readRecord(t, c.record()); latest != x.latest {
				t.Errorf("%s: latest %q", x.name, latest)
			}
		}
	}
}

// AC-0012-43: null と、一番外側がオブジェクトでない記録。
func TestAC_0012_43_RecordNullCLI(t *testing.T) {
	setAPI(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	ts := time.Now().Add(-time.Hour).Format(time.RFC3339)
	for _, x := range []struct {
		name, content string
		reqs          int
		notice        string
		latest        string
	}{
		{"a", `{"checked_at":null,"latest":"v0.4.0"}`, 1, noticeLine, "v0.4.0"},
		{"b", `[]`, 1, "", ""},
		{"c", `"x"`, 1, "", ""},
		{"d", `[{"checked_at":"` + ts + `","latest":"v0.4.0"}]`, 1, "", ""},
		{"e", `{"checked_at":"` + ts + `","latest":null}`, 0, "", ""},
	} {
		resetAPIHits()
		c := newCLI(t)
		c.putRecord(x.content)
		r := c.runTTY("foo")
		got := ""
		if strings.HasPrefix(r.stderr, "koya: 新しい版があります") {
			got = firstLine(r.stderr)
		}
		t.Logf("実際: %s: 終了コード=%d", x.name, r.code)
		t.Logf("実際: %s: 標準エラー=%s", x.name, actualQ(r.stderr))
		logAPI(t)
		if len(apiRequests()) != x.reqs || got != x.notice || r.code != 1 || r.stderr != noticeThen(x.notice) {
			t.Errorf("%s: %+v 要求 %d 回", x.name, r, len(apiRequests()))
		}
		if x.reqs == 1 {
			if _, latest, _ := readRecord(t, c.record()); latest != x.latest {
				t.Errorf("%s: latest %q", x.name, latest)
			}
		}
	}
}

// noticeThen は、お知らせ（無ければ空）のあとに fooLine だけが出る標準エラーの全体。ほかの行（記録を読めないというエラーなど）が混ざれば一致しない。
func noticeThen(notice string) string {
	if notice != "" {
		notice += "\n"
	}
	return notice + fooLine + "\n"
}
