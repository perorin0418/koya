package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func noEnv(string) string { return "" }

// AC-0003-01：名前の規則と、そのエラーの文（「koya: 」は入口が付ける）。
func TestAC_0003_01_InvalidName(t *testing.T) {
	for _, n := range []string{"base", "a_b.c-1", "0x"} {
		t.Logf("実際: %s を使えるか=%v", actualQ(n), ValidName(n))
		if !ValidName(n) {
			t.Errorf("%q は使えるはず", n)
		}
	}
	for _, c := range []struct{ name, want string }{
		{"Base", `プロファイル名 "Base" は使えません（英小文字・数字・_ . - のみ）`},
		{"a b", `プロファイル名 "a b" は使えません（英小文字・数字・_ . - のみ）`},
	} {
		t.Logf("実際: %s を使えるか=%v", actualQ(c.name), ValidName(c.name))
		if ValidName(c.name) {
			t.Errorf("%q は使えないはず", c.name)
		}
		got := InvalidNameError(c.name).Error()
		t.Logf("実際: エラーの文=%s", actualQ(got))
		if got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// AC-0003-04：Windows の koya での利用者の置き場所を、設定ディレクトリから求める部分。
// 設定ディレクトリを環境変数（XDG_CONFIG_HOME・APPDATA）から求めるところまでつないだ検査は cmd/koya の TestAC_0003_04_UserDirsFromEnvOnWindows。
func TestAC_0003_04_UserDirsOnWindows(t *testing.T) {
	winJoin := func(elem ...string) string { return strings.Join(elem, `\`) }
	cfg := `C:\Users\u\AppData\Roaming\koya`
	gotWin := UserProfileDirs(cfg, WindowsTarget, winJoin)
	t.Logf("実際: Windows 用の置き場所=%s", actualQ(gotWin))
	if got, want := gotWin, []string{`C:\Users\u\AppData\Roaming\koya\profiles-win`}; !reflect.DeepEqual(got, want) {
		t.Errorf("win: got %q, want %q", got, want)
	}
	want := []string{`C:\Users\u\AppData\Roaming\koya\profiles-linux`, `C:\Users\u\AppData\Roaming\koya\profiles`}
	gotLinux := UserProfileDirs(cfg, LinuxTarget, winJoin)
	t.Logf("実際: Linux 用の置き場所=%s", actualQ(gotLinux))
	if got := gotLinux; !reflect.DeepEqual(got, want) {
		t.Errorf("linux: got %q, want %q", got, want)
	}
	gotEmpty := UserProfileDirs("", LinuxTarget, winJoin)
	t.Logf("実際: 設定ディレクトリが空のときの置き場所=%s", actualQ(gotEmpty))
	if got := gotEmpty; got != nil {
		t.Errorf("設定ディレクトリが無ければ置き場所も無い: %q", got)
	}
}

// AC-0003-07：親を求める処理。
func TestAC_0003_07_ParentOf(t *testing.T) {
	cases := []struct{ name, df, want string }{
		{"a", "FROM koya/base", "base"},
		{"b", "  from --platform=linux/amd64 localhost/koya/node:latest AS x", "node"},
		{"c", "FROM koya/base:v1", ""},
		{"d", "FROM Koya/Base", "Base"},
		{"e", "FROM docker.io/library/golang:latest AS golang\nFROM localhost/koya/base", "base"},
		{"f", "FROM \\\n  koya/base", ""},
		{"g", "# FROM koya/base", ""},
		{"h", "FROM koya/base\r\n", "base"},
	}
	for _, c := range cases {
		got := ParentOf([]byte(c.df))
		t.Logf("実際: (%s) 親=%s", c.name, actualQ(got))
		if got != c.want {
			t.Errorf("(%s) got %q, want %q", c.name, got, c.want)
		}
	}
}

// AC-0003-08（REQ-0003-05 の文）：循環のエラーの文。
func TestAC_0003_08_CycleErrorText(t *testing.T) {
	gotText := CycleError("c1").Error()
	t.Logf("実際: エラーの文=%s", actualQ(gotText))
	if got, want := gotText, `プロファイル "c1" の FROM koya/... が循環しています`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// AC-0003-10：ビルドの引数はハッシュに入る（Dockerfile が宣言していなくても）。
func TestAC_0003_10_HashIncludesBuildArgs(t *testing.T) {
	files := map[string][]byte{"Dockerfile": []byte("FROM scratch\n")}
	withArgs := ComputeHash(files, []string{"BASE_TAG=ltsc2022"}, "")
	t.Logf("実際: 引数ありのハッシュ=%s", actualQ(withArgs))
	if got := withArgs; got != "37e17f1ea1b5f829" {
		t.Errorf("got %s", got)
	}
	noArgs := ComputeHash(files, nil, "")
	t.Logf("実際: 引数なしのハッシュ=%s", actualQ(noArgs))
	if got := noArgs; got != "eb15c63a9a2c9ad0" {
		t.Errorf("got %s", got)
	}
}

// AC-0003-16：ビルドに渡す引数（宣言したものだけ、元の順）。
func TestAC_0003_16_UsedBuildArgs(t *testing.T) {
	df := []byte("  arg BASE_TAG=ltsc2022\nARG lower\nFROM x\n")
	got := UsedBuildArgs(df, []string{"BASE_TAG=ltsc2025", "OTHER=1", "lower=2"})
	t.Logf("実際: ビルドに渡す引数=%s", actualQ(got))
	if want := []string{"BASE_TAG=ltsc2025", "lower=2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// AC-0003-17：外部のイメージ（escape・ステージ名・番号・scratch・koya/・重複・$ の残り・COPY の -- の外）。
func TestAC_0003_17_ExternalImages(t *testing.T) {
	df := "# escape=`\n" +
		"ARG V=3.20\n" +
		"FROM --platform=linux/amd64 docker.io/library/alpine:${V} AS build\n" +
		"FROM scratch\n" +
		"COPY --from=build /a /a\n" +
		"COPY --chown=0:0 --from=ghcr.io/astral-sh/uv:$V `\n" +
		"# comment\n" +
		"  /uv /uv\n" +
		"COPY --from=0 /b /b\n" +
		"COPY --from=docker.io/library/alpine:3.20 /c /c\n" +
		"FROM koya/base\n" +
		"FROM ${UNKNOWN}/x\n" +
		"COPY /d --from=quay.io/x/y /d\n"
	got := ExternalImages([]byte(df), nil)
	t.Logf("実際: 外部のイメージ=%s", actualQ(got))
	if want := []string{"docker.io/library/alpine:3.20", "ghcr.io/astral-sh/uv:3.20"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// AC-0003-49：引用符の取り方・ステージ名を覚える位置・部分文字列の置き換え・+1。
func TestAC_0003_49_ExternalImagesEdgeCases(t *testing.T) {
	df := "ARG V=\"'3.20'\n" +
		"ARG W=1\n" +
		"FROM docker.io/library/alpine:${V}\n" +
		"COPY --from=later /x /x\n" +
		"FROM docker.io/library/busybox:$W AS later\n" +
		"COPY --from=later /y /y\n" +
		"FROM ghcr.io/x/y:$VERSION\n" +
		"COPY --from=+1 /z /z\n"
	got := ExternalImages([]byte(df), nil)
	t.Logf("実際: 外部のイメージ=%s", actualQ(got))
	want := []string{"docker.io/library/alpine:3.20", "later", "docker.io/library/busybox:1", "ghcr.io/x/y:3.20ERSION"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// AC-0003-56：変数は名前の長い順に置き換える（20 回とも同じ）。
func TestAC_0003_56_ExternalImagesDeterministic(t *testing.T) {
	df := []byte("ARG V=1\nARG VERSION=2\nFROM ghcr.io/x/y:$VERSION\nFROM ghcr.io/x/z:${V}-$V\n")
	want := []string{"ghcr.io/x/y:2", "ghcr.io/x/z:1-1"}
	for i := 0; i < 20; i++ {
		got := ExternalImages(df, nil)
		t.Logf("実際: %d 回目の外部のイメージ=%s", i+1, actualQ(got))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%d 回目: got %q, want %q", i+1, got, want)
		}
	}
}

// AC-0003-42：残すイメージと、消すベースイメージの選び方（同梱の base は infrastructure の検査で見る）。
func TestAC_0003_42_KeepAndStaleBases(t *testing.T) {
	keep := KeepBaseImage([]byte("FROM --platform=x mcr.microsoft.com/windows/servercore:$BASE_TAG\n"), []string{"BASE_TAG=ltsc2025"})
	t.Logf("実際: 残すイメージ=%s", actualQ(keep))
	if got := keep; got != "mcr.microsoft.com/windows/servercore:ltsc2025" {
		t.Errorf("got %q", got)
	}
	refs := []string{
		"mcr.microsoft.com/windows/server:ltsc2025", "mcr.microsoft.com/windows/servercore:ltsc2022",
		"mcr.microsoft.com/windows/server:<none>", "localhost/koya/base:latest", "mcr.microsoft.com/windows/server:ltsc2022",
	}
	got := StaleWindowsBases(refs, "mcr.microsoft.com/windows/server:ltsc2025")
	t.Logf("実際: 消すベースイメージ=%s", actualQ(got))
	if want := []string{"mcr.microsoft.com/windows/server:ltsc2022", "mcr.microsoft.com/windows/servercore:ltsc2022"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// AC-0003-48：長すぎる行があると、そこで黙って読むのをやめる。
func TestAC_0003_48_LongLineStopsScanning(t *testing.T) {
	long := "#" + strings.Repeat("a", 65535)
	parent := ParentOf([]byte(long + "\nFROM koya/base\n"))
	t.Logf("実際: 親=%s", actualQ(parent))
	if got := parent; got != "" {
		t.Errorf("親は無いはず: %q", got)
	}
	df := []byte(long + "\nFROM mcr.microsoft.com/windows/server:${BASE_TAG}\n")
	keep := KeepBaseImage(df, []string{"BASE_TAG=ltsc2025"})
	t.Logf("実際: 残すイメージ=%s", actualQ(keep))
	if got := keep; got != "" {
		t.Errorf("残すイメージは空のはず: %q", got)
	}
}

// AC-0003-36（REQ-0003-16 の -a）：リポジトリの一覧から消すプロファイルを決める。
func TestAC_0003_36_ProfilesOfRepositories(t *testing.T) {
	got := ProfilesOfRepositories([]string{"localhost/koya/python", "koya/python", "localhost/koya/base", "docker.io/library/alpine", "localhost/koya/Bad"})
	t.Logf("実際: 消すプロファイル=%s", actualQ(got))
	if want := []string{"base", "python"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// AC-0003-38：消せたものがある限りやり直す。
func TestAC_0003_38_RemoveRepeatedly(t *testing.T) {
	pythonGone := false
	var calls, removed []string
	err := RemoveRepeatedly([]string{"base", "python"}, func(n string) error {
		calls = append(calls, n)
		if n == "base" && !pythonGone {
			return errors.New("image has dependent children")
		}
		if n == "python" {
			pythonGone = true
		}
		return nil
	}, func(n string) { removed = append(removed, n) })
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: 消そうとした順=%s", actualQ(calls))
	t.Logf("実際: 消せた順=%s", actualQ(removed))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"base", "python", "base"}; !reflect.DeepEqual(calls, want) {
		t.Errorf("calls %q", calls)
	}
	if want := []string{"python", "base"}; !reflect.DeepEqual(removed, want) {
		t.Errorf("removed %q", removed)
	}
}

// INV-0115（FLOW-0006 の E2E-0020）：既定は目印がちょうど true のときだけ「使う」。
func TestImageStateDefaults(t *testing.T) {
	for _, c := range []struct {
		home, session string
		want          ProfileDefaults
	}{
		{"true", "true", ProfileDefaults{true, true}},
		{"True", "TRUE", ProfileDefaults{}},
		{"", "yes", ProfileDefaults{}},
		{"1", "true", ProfileDefaults{false, true}},
	} {
		if got := (ImageState{Home: c.home, Session: c.session}).Defaults(); got != c.want {
			t.Errorf("%q/%q: got %+v", c.home, c.session, got)
		}
	}
}

// REQ-0011-03（profile の INV-0112）：ビルド番号からのタグと分離方式。
func TestBaseFor(t *testing.T) {
	cases := []struct {
		build int
		want  WindowsBase
	}{
		{26100, WindowsBase{"ltsc2025", "process"}},
		{22631, WindowsBase{"ltsc2022", "process"}},
		{20348, WindowsBase{"ltsc2022", "process"}},
		{17763, WindowsBase{"ltsc2019", "process"}},
		{19045, WindowsBase{"ltsc2019", "hyperv"}},
	}
	for _, c := range cases {
		got, err := BaseFor(c.build, noEnv)
		if err != nil || got != c.want {
			t.Errorf("%d: got %+v, %v", c.build, got, err)
		}
	}
	if _, err := BaseFor(17134, noEnv); err == nil || err.Error() != "この Windows（ビルド 17134）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください" {
		t.Errorf("got %v", err)
	}
	env := map[string]string{"KOYA_WIN_BASE_TAG": "x", "KOYA_WIN_ISOLATION": "hyperv"}
	if got, err := BaseFor(17134, func(k string) string { return env[k] }); err != nil || got != (WindowsBase{"x", "hyperv"}) {
		t.Errorf("got %+v, %v", got, err)
	}
	env["KOYA_WIN_ISOLATION"] = "bad"
	if _, err := BaseFor(26100, func(k string) string { return env[k] }); err == nil || err.Error() != `KOYA_WIN_ISOLATION は process か hyperv です（"bad"）` {
		t.Errorf("got %v", err)
	}
}
