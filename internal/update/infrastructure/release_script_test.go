package infrastructure

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"testing"
)

// リリースのスクリプト scripts/build-release.sh の受入基準（FEAT-0013）。
// スクリプトを一時ディレクトリ <R> に写し、PATH の先頭に置いた偽の go で動かす（python3・tar・sha256sum は本物）。

const scriptSHA256 = "cf2888cb51e12f45c449464d91c11b3b217137786ad104bcf261cb966840289e"

// fakeGo は、呼ばれるたびに「CGO_ENABLED=<値> GOOS=<値> GOARCH=<値> <引数を空白でつないだもの>」をログに足し、
// -ldflags の値（1 つの引数）と今のディレクトリを別のファイルに記録し、-o の次のパスに「bin」と改行を書く。
// FAKEGO_FAIL_WINDOWS が空でなく GOOS が windows なら、-o のファイルは書かずに終了コード 3 で終わる。
const fakeGo = `#!/usr/bin/env bash
echo "CGO_ENABLED=$CGO_ENABLED GOOS=$GOOS GOARCH=$GOARCH $*" >> "$FAKEGO_LOG"
prev= out=
for a in "$@"; do
  [ "$prev" = -ldflags ] && printf '%s\n' "$a" >> "$FAKEGO_LDFLAGS"
  [ "$prev" = -o ] && out=$a
  prev=$a
done
pwd -P >> "$FAKEGO_PWD"
if [ -n "${FAKEGO_FAIL_WINDOWS:-}" ] && [ "$GOOS" = windows ]; then exit 3; fi
printf 'bin\n' > "$out"
`

// repoRoot は、このリポジトリの最上位（go.mod のあるディレクトリ）。
func repoRoot(t *testing.T) string {
	t.Helper()
	d, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			t.Fatal("go.mod が見つからない")
		}
		d = parent
	}
}

type scriptEnv struct {
	root, bin            string
	log, ldflags, pwdLog string
}

// newScriptEnv は、<R> にスクリプト（実行の権限を保ったまま）と README.md（readme と改行）と dist/old を置き、偽の go を用意する。
func newScriptEnv(t *testing.T) *scriptEnv {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("リリースのスクリプトは bash・python3・tar・sha256sum で動かす（Linux で確かめる）")
	}
	for _, c := range []string{"bash", "python3", "tar", "sha256sum"} {
		if _, err := exec.LookPath(c); err != nil {
			t.Fatalf("%s がない: %v", c, err)
		}
	}
	tmp := t.TempDir()
	e := &scriptEnv{root: filepath.Join(tmp, "R"), bin: filepath.Join(tmp, "bin")}
	e.log, e.ldflags, e.pwdLog = filepath.Join(tmp, "go.log"), filepath.Join(tmp, "ldflags.log"), filepath.Join(tmp, "pwd.log")
	src := filepath.Join(repoRoot(t), "scripts", "build-release.sh")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Join(e.root, "scripts"), filepath.Join(e.root, "dist", "old"), e.bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(e.root, "scripts", "build-release.sh"), data, st.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, "README.md"), []byte("readme\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.bin, "go"), []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}
	return e
}

type scriptResult struct {
	stdout, stderr string
	code           int
}

// run は、ディレクトリ dir で name args... を動かす。extraEnv は足す環境変数。
func (e *scriptEnv) run(t *testing.T, dir string, extraEnv []string, name string, args ...string) scriptResult {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"PATH="+e.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKEGO_LOG="+e.log, "FAKEGO_LDFLAGS="+e.ldflags, "FAKEGO_PWD="+e.pwdLog)
	cmd.Env = append(cmd.Env, extraEnv...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 終了コード=%d", code)
	t.Logf("実際: 標準出力=%s", actualQ(out.String()))
	t.Logf("実際: 標準エラー=%s", actualQ(errb.String()))
	return scriptResult{out.String(), errb.String(), code}
}

// resetLogs はログを空にする。
func (e *scriptEnv) resetLogs(t *testing.T) {
	t.Helper()
	for _, p := range []string{e.log, e.ldflags, e.pwdLog} {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
}

func lines(t *testing.T, p string) []string {
	t.Helper()
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		t.Logf("実際: %s=無い", filepath.Base(p))
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: %s の行=%s", filepath.Base(p), actualQ(strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")))
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// distEntries は dist の中の名前を並べて返す（フォルダーは末尾に /）。
func (e *scriptEnv) distEntries(t *testing.T) []string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(e.root, "dist"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range ents {
		n := x.Name()
		if x.IsDir() {
			n += "/"
		}
		out = append(out, n)
	}
	sort.Strings(out)
	t.Logf("実際: dist の中身=%s", actualQ(out))
	return out
}

var targets = []struct{ os, arch string }{
	{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}, {"windows", "arm64"},
}

func archiveName(ver, goos, goarch string) string {
	n := "koya_" + ver + "_" + goos + "_" + goarch
	if goos == "windows" {
		return n + ".zip"
	}
	return n + ".tar.gz"
}

// AC-0013-01: 版が無いか空なら、何も作らず消さずに、bash の ${1:?…} のエラーで終わる。
func TestAC_0013_01_MissingVersion(t *testing.T) {
	e := newScriptEnv(t)
	const want = "scripts/build-release.sh: line 6: 1: 使い方: scripts/build-release.sh <バージョン（例: v0.3.0）>\n"
	for _, c := range []struct {
		name string
		args []string
	}{
		{"bash", []string{"scripts/build-release.sh"}},
		{"bash", []string{"scripts/build-release.sh", ""}},
		{"scripts/build-release.sh", nil},
	} {
		r := e.run(t, e.root, []string{"LC_ALL=C"}, c.name, c.args...)
		if r.code != 1 || r.stderr != want || r.stdout != "" {
			t.Errorf("%s %q: %+v", c.name, c.args, r)
		}
		if got := e.distEntries(t); strings.Join(got, ",") != "old/" {
			t.Errorf("dist %v", got)
		}
		if l := lines(t, e.log); l != nil {
			t.Errorf("go が呼ばれた: %v", l)
		}
	}
}

// checkBuilt は、版 ver（v を 1 つ除いたもの vname）で 6 つの組を作った結果を確かめる。
func (e *scriptEnv) checkBuilt(t *testing.T, ver, vname string) {
	t.Helper()
	var want []string
	for _, tg := range targets {
		bin := "koya"
		if tg.os == "windows" {
			bin = "koya.exe"
		}
		want = append(want, "CGO_ENABLED=0 GOOS="+tg.os+" GOARCH="+tg.arch+" build -trimpath -ldflags -s -w -X main.version="+ver+
			" -o dist/koya_"+vname+"_"+tg.os+"_"+tg.arch+"/"+bin+" ./cmd/koya")
	}
	if got := lines(t, e.log); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("go の呼び出し\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	ld := lines(t, e.ldflags)
	if len(ld) != 6 {
		t.Errorf("-ldflags %v", ld)
	}
	for _, l := range ld {
		if l != "-s -w -X main.version="+ver {
			t.Errorf("-ldflags の値 %q", l)
		}
	}
	root, err := filepath.EvalSymlinks(e.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range lines(t, e.pwdLog) {
		if p != root {
			t.Errorf("go を呼んだディレクトリ %q", p)
		}
	}
	wantDist := []string{"checksums.txt"}
	for _, tg := range targets {
		wantDist = append(wantDist, archiveName(vname, tg.os, tg.arch))
	}
	sort.Strings(wantDist)
	if got := e.distEntries(t); strings.Join(got, ",") != strings.Join(wantDist, ",") {
		t.Errorf("dist %v", got)
	}
}

// tarEntries は tar.gz の項目の名前と中身を返す。
func tarEntries(t *testing.T, p string) map[string]string {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		out[h.Name] = string(b)
	}
}

func zipEntries(t *testing.T, p string) map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

// logEntries は、配布物 p の項目の名前と中身を「実際: 」の行で出力し、got をそのまま返す。
func logEntries(t *testing.T, p string, got map[string]string) map[string]string {
	t.Helper()
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var items []string
	for _, k := range keys {
		items = append(items, k+"="+got[k])
	}
	t.Logf("実際: %s の項目=%s", filepath.Base(p), actualQ(items))
	return got
}

func sameEntries(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			return false
		}
	}
	return true
}

// AC-0013-02: 6 つの組を順に作り、dist にちょうど配布物 6 つと checksums.txt を残す（bash で動かしても、直接動かしても同じ）。
func TestAC_0013_02_BuildsAllTargets(t *testing.T) {
	e := newScriptEnv(t)
	other := t.TempDir()
	script := filepath.Join(e.root, "scripts", "build-release.sh")
	for i, inv := range []struct {
		name string
		args []string
	}{
		{"bash", []string{script, "v1.2.3", "extra"}},
		{script, []string{"v1.2.3"}},
	} {
		if i > 0 {
			e.resetLogs(t)
			if err := os.MkdirAll(filepath.Join(e.root, "dist", "old"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		r := e.run(t, other, nil, inv.name, inv.args...)
		if r.code != 0 {
			t.Fatalf("%s: %+v", inv.name, r)
		}
		e.checkBuilt(t, "v1.2.3", "1.2.3")
		for _, tg := range targets {
			dir := "koya_1.2.3_" + tg.os + "_" + tg.arch
			p := filepath.Join(e.root, "dist", archiveName("1.2.3", tg.os, tg.arch))
			if tg.os == "windows" {
				want := map[string]string{dir + "/": "", dir + "/README.md": "readme\n", dir + "/koya.exe": "bin\n"}
				if got := logEntries(t, p, zipEntries(t, p)); !sameEntries(got, want) {
					t.Errorf("%s の中身 %v", p, got)
				}
				continue
			}
			want := map[string]string{dir + "/": "", dir + "/koya": "bin\n", dir + "/README.md": "readme\n"}
			if got := logEntries(t, p, tarEntries(t, p)); !sameEntries(got, want) {
				t.Errorf("%s の中身 %v", p, got)
			}
		}
	}
}

// AC-0013-03: 版の形は確かめず、配布物の名前は先頭の v を 1 つだけ除き、埋め込む版はそのまま。
func TestAC_0013_03_VersionAsIs(t *testing.T) {
	e := newScriptEnv(t)
	script := filepath.Join(e.root, "scripts", "build-release.sh")
	for _, c := range []struct{ ver, vname string }{{"2.0.0", "2.0.0"}, {"vv3", "v3"}} {
		e.resetLogs(t)
		if r := e.run(t, t.TempDir(), nil, "bash", script, c.ver); r.code != 0 {
			t.Fatalf("%s: %+v", c.ver, r)
		}
		e.checkBuilt(t, c.ver, c.vname)
	}
}

// AC-0013-04: go build が失敗したら、そこで止まってその終了コードで終わる（できかけの dist は残る）。
func TestAC_0013_04_StopsOnFailure(t *testing.T) {
	e := newScriptEnv(t)
	r := e.run(t, t.TempDir(), []string{"FAKEGO_FAIL_WINDOWS=1"}, "bash", filepath.Join(e.root, "scripts", "build-release.sh"), "v1.2.3")
	if r.code != 3 {
		t.Fatalf("%+v", r)
	}
	if l := lines(t, e.log); len(l) != 5 || !strings.Contains(l[4], "GOOS=windows GOARCH=amd64") {
		t.Errorf("go の呼び出し %v", l)
	}
	want := []string{"koya_1.2.3_darwin_amd64.tar.gz", "koya_1.2.3_darwin_arm64.tar.gz", "koya_1.2.3_linux_amd64.tar.gz", "koya_1.2.3_linux_arm64.tar.gz", "koya_1.2.3_windows_amd64/"}
	if got := e.distEntries(t); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("dist %v", got)
	}
}

// AC-0013-05: checksums.txt は配布物ごとに「<SHA-256>  <名前>」の 6 行（koya_* の展開の順）。標準出力は ls -l dist。
func TestAC_0013_05_Checksums(t *testing.T) {
	e := newScriptEnv(t)
	r := e.run(t, t.TempDir(), []string{"LC_ALL=C"}, "bash", filepath.Join(e.root, "scripts", "build-release.sh"), "v1.2.3")
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	names := []string{"koya_1.2.3_darwin_amd64.tar.gz", "koya_1.2.3_darwin_arm64.tar.gz", "koya_1.2.3_linux_amd64.tar.gz", "koya_1.2.3_linux_arm64.tar.gz", "koya_1.2.3_windows_amd64.zip", "koya_1.2.3_windows_arm64.zip"}
	got := lines(t, filepath.Join(e.root, "dist", "checksums.txt"))
	if len(got) != len(names) {
		t.Fatalf("checksums.txt %v", got)
	}
	for i, n := range names {
		b, err := os.ReadFile(filepath.Join(e.root, "dist", n))
		if err != nil {
			t.Fatal(err)
		}
		s := sha256.Sum256(b)
		t.Logf("実際: checksums.txt の %d 行目=%s（%s の長さ=%d SHA-256=%s）", i+1, actualQ(got[i]), n, len(b), hex.EncodeToString(s[:]))
		if want := hex.EncodeToString(s[:]) + "  " + n; got[i] != want {
			t.Errorf("%d 行目 %q、want %q", i+1, got[i], want)
		}
	}
	out := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
	files := append([]string{"checksums.txt"}, names...)
	if len(out) != 1+len(files) || !strings.HasPrefix(out[0], "total ") {
		t.Fatalf("標準出力 %q", r.stdout)
	}
	for i, f := range files {
		if l := out[i+1]; !strings.HasPrefix(l, "-") || !strings.HasSuffix(l, " "+f) {
			t.Errorf("ls -l の %d 行目 %q", i+2, l)
		}
	}
}

// AC-0013-06: スクリプトは旧版とバイト単位で同じで、git のモードは 100755、6 行目は version=${1:?…}。
func TestAC_0013_06_ScriptIdentical(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("Windows の作業ツリーは改行を変えて取り出すことがあるので、Linux で確かめる")
	}
	root := repoRoot(t)
	p := filepath.Join(root, "scripts", "build-release.sh")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(b)
	t.Logf("実際: スクリプトの長さ=%d SHA-256=%s", len(b), hex.EncodeToString(s[:]))
	if got := hex.EncodeToString(s[:]); got != scriptSHA256 {
		t.Errorf("SHA-256 %s", got)
	}
	if l := strings.Split(string(b), "\n"); len(l) >= 6 {
		t.Logf("実際: 6 行目=%s", actualQ(l[5]))
	} else {
		t.Logf("実際: 行数=%d", len(l))
	}
	if l := strings.Split(string(b), "\n"); len(l) < 6 {
		t.Errorf("行数が %d で、6 行目が無い", len(l))
	} else if l[5] != "version=${1:?使い方: $0 <バージョン（例: v0.3.0）>}" {
		t.Errorf("6 行目 %q", l[5])
	}
	out, err := exec.Command("git", "-C", root, "ls-files", "-s", "scripts/build-release.sh").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	t.Logf("実際: git ls-files -s=%s", actualQ(out))
	if len(out) == 0 {
		t.Fatalf("scripts/build-release.sh が git に入っていないので、git のモードを確かめられない")
	}
	if !strings.HasPrefix(string(out), "100755 ") {
		t.Errorf("git のモード %q", out)
	}
}
