package application

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/perorin0418/koya/internal/profile/domain"
)

const fromScratch = "FROM scratch\n"

// AC-0003-01：名前の規則に合わなければ、build も image inspect も出さずにエラー。
func TestAC_0003_01_EnsureRejectsInvalidName(t *testing.T) {
	cfg := cfgDir(t, nil)
	for _, c := range []struct{ name, want string }{
		{"Base", `プロファイル名 "Base" は使えません（英小文字・数字・_ . - のみ）`},
		{"a b", `プロファイル名 "a b" は使えません（英小文字・数字・_ . - のみ）`},
	} {
		f := &fakeEngine{}
		s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
		err := s.BuildAll([]string{c.name})
		t.Logf("実際: %s のエラー=%v", actualQ(c.name), err)
		t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
		if err == nil || err.Error() != c.want {
			t.Errorf("got %v, want %q", err, c.want)
		}
		if len(f.calls) != 0 {
			t.Errorf("エンジンに何も出さないはず: %q", f.joined())
		}
	}
}

// AC-0003-02：profiles-linux を、旧名の profiles と同梱より優先する。旧名の置き場所からも読む。
func TestAC_0003_02_UserProfileOrder(t *testing.T) {
	cfg := cfgDir(t, map[string]string{
		"profiles-linux/base/Dockerfile": fromScratch,
		"profiles/base/Dockerfile":       "FROM busybox\n",
		"profiles/old/Dockerfile":        fromScratch,
	})
	f := &fakeEngine{handle: inspectFails}
	var dockerfile string
	f.onBuild = func(dir string) { dockerfile = readTree(t, dir)["Dockerfile"] }
	s, buf := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err := s.BuildAll([]string{"base"})
	t.Logf("実際: base のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	t.Logf("実際: ビルドに使った Dockerfile=%s", actualQ(dockerfile))
	if want := "koya: イメージ localhost/koya/base:latest をビルドします（user）\n"; buf.String() != want {
		t.Errorf("stderr %q", buf.String())
	}
	if dockerfile != fromScratch {
		t.Errorf("Dockerfile %q", dockerfile)
	}

	s, buf = newService(t, linuxStore(cfg), newLinuxEngine(&fakeEngine{handle: inspectFails}), false)
	err = s.BuildAll([]string{"old"})
	t.Logf("実際: old のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	if want := "koya: イメージ localhost/koya/old:latest をビルドします（user）\n"; buf.String() != want {
		t.Errorf("stderr %q", buf.String())
	}
}

// AC-0003-03：どちらにも無ければ、使えるものの一覧を添えたエラー。
func TestAC_0003_03_NotFound(t *testing.T) {
	_, err := linuxStore(cfgDir(t, nil)).Get("nosuch")
	t.Logf("実際: エラー=%v", err)
	if want := `プロファイル "nosuch" がありません（使えるもの: base, claude, go, node, python）`; err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
}

// AC-0003-05：一覧（名前の規則・Dockerfile の有無・シンボリックリンクのフォルダー・重複）。
func TestAC_0003_05_Names(t *testing.T) {
	cfg := cfgDir(t, map[string]string{
		"profiles-linux/zz/Dockerfile": fromScratch,
		"profiles-linux/Up/Dockerfile": fromScratch,
		"profiles/old/Dockerfile":      fromScratch,
		"profiles/base/Dockerfile":     fromScratch,
	})
	if err := os.MkdirAll(filepath.Join(cfg, "profiles-linux", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	real := t.TempDir()
	writeFile(t, filepath.Join(real, "Dockerfile"), fromScratch)
	if err := os.Symlink(real, filepath.Join(cfg, "profiles-linux", "ln")); err != nil {
		t.Skip("シンボリックリンクを作れない:", err)
	}
	got := linuxStore(cfg).Names()
	t.Logf("実際: 一覧=%s", actualQ(got))
	if want := []string{"base", "claude", "go", "node", "old", "python", "zz"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// AC-0003-08：循環と、親の名前が規則に合わないときは、build を出さずにエラー。
func TestAC_0003_08_CycleAndInvalidParent(t *testing.T) {
	cfg := cfgDir(t, map[string]string{
		"profiles-linux/c1/Dockerfile": "FROM koya/c2\n",
		"profiles-linux/c2/Dockerfile": "FROM koya/c1\n",
		"profiles-linux/d/Dockerfile":  "FROM Koya/Base\n",
	})
	for _, c := range []struct{ name, want string }{
		{"c1", `プロファイル "c1" の FROM koya/... が循環しています`},
		{"d", `プロファイル名 "Base" は使えません（英小文字・数字・_ . - のみ）`},
	} {
		f := &fakeEngine{}
		s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
		err := s.BuildAll([]string{c.name})
		t.Logf("実際: %s のエラー=%v", c.name, err)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v", c.name, err)
		}
		t.Logf("実際: エンジンに渡した build=%s", actualQ(f.named("build")))
		if b := f.named("build"); len(b) != 0 {
			t.Errorf("build を出さないはず: %q", b)
		}
	}
}

// AC-0003-09：内容のハッシュ（親を含む）と、先頭の . を取った名前でハッシュに入ること。
func TestAC_0003_09_Hashes(t *testing.T) {
	cfg := cfgDir(t, map[string]string{
		"profiles-linux/a/Dockerfile": fromScratch,
		"profiles-linux/b/Dockerfile": "FROM koya/a\n",
	})
	f := &fakeEngine{handle: inspectFails}
	s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err := s.BuildAll([]string{"b"})
	t.Logf("実際: b のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	builds := f.named("build")
	t.Logf("実際: エンジンに渡した build=%s", actualQ(builds))
	if len(builds) != 2 || !strings.Contains(builds[0], "-t localhost/koya/a:latest") || !strings.Contains(builds[0], "--label koya.hash=eb15c63a9a2c9ad0 ") ||
		!strings.Contains(builds[1], "--label koya.hash=d1e7f3deaa7bd67e ") {
		t.Errorf("builds %q", builds)
	}

	writeFile(t, filepath.Join(cfg, "profiles-linux", "a", ".dockerignore"), "x\n")
	f = &fakeEngine{handle: inspectFails}
	s, _ = newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err = s.BuildAll([]string{"a"})
	t.Logf("実際: .dockerignore を足した a のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した build=%s", actualQ(f.named("build")))
	if b := f.named("build"); len(b) != 1 || !strings.Contains(b[0], "--label koya.hash=5f7c379b6402a7f7 ") {
		t.Errorf("builds %q", b)
	}
}

// AC-0003-11：目印 koya.hash の読み方（前後の空白・<no value>・失敗）。
func TestAC_0003_11_ImageHash(t *testing.T) {
	f := &fakeEngine{handle: func(args []string) reply {
		switch args[len(args)-1] {
		case "localhost/koya/a:latest":
			return reply{out: "  abc  \n"}
		case "localhost/koya/b:latest":
			return reply{out: "<no value>\n"}
		}
		return reply{code: 1}
	}}
	e := newLinuxEngine(f)
	for name, want := range map[string]domain.ContentHash{"a": "abc", "b": "", "c": ""} {
		got := ImageHash(e, name)
		t.Logf("実際: %s の目印=%s", name, actualQ(got))
		if got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	if got, want := f.joined()[0][:len(`image inspect --format {{index .Config.Labels "koya.hash"}} `)], `image inspect --format {{index .Config.Labels "koya.hash"}} `; got != want {
		t.Errorf("args %q", f.joined()[0])
	}
}

func abFiles() map[string]string {
	return map[string]string{
		"profiles-linux/a/Dockerfile": fromScratch,
		"profiles-linux/b/Dockerfile": "FROM koya/a\n",
	}
}

// AC-0003-12：強制なしでは、目印が内容のハッシュと同じならビルドしない（koya run が使う形）。
func TestAC_0003_12_EnsureWithoutForce(t *testing.T) {
	cfg := cfgDir(t, abFiles())
	f := &fakeEngine{labels: map[string]string{"localhost/koya/a:latest": "eb15c63a9a2c9ad0"}}
	s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err := s.Ensure("b", false)
	t.Logf("実際: 1 回目のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	inspect := `image inspect --format {{index .Config.Labels "koya.hash"}} `
	got := f.joined()
	t.Logf("実際: 1 回目にエンジンに渡した引数=%s", actualQ(got))
	if len(got) != 3 || got[0] != inspect+"localhost/koya/a:latest" || got[1] != inspect+"localhost/koya/b:latest" ||
		!strings.HasPrefix(got[2], "build -t localhost/koya/b:latest ") || !strings.Contains(got[2], "--label koya.hash=d1e7f3deaa7bd67e ") {
		t.Errorf("1 回目 %q", got)
	}
	f.calls = nil
	err = s.Ensure("b", false)
	t.Logf("実際: 2 回目のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 2 回目にエンジンに渡した引数=%s", actualQ(f.joined()))
	if got, want := f.joined(), []string{inspect + "localhost/koya/a:latest", inspect + "localhost/koya/b:latest"}; !reflect.DeepEqual(got, want) {
		t.Errorf("2 回目 %q", got)
	}
}

// AC-0003-13：koya build で名前を挙げたものは、目印を読まずに強制でビルドし直す。親は強制しない。
func TestAC_0003_13_BuildForcesNamed(t *testing.T) {
	cfg := cfgDir(t, abFiles())
	f := &fakeEngine{labels: map[string]string{"localhost/koya/a:latest": "eb15c63a9a2c9ad0", "localhost/koya/b:latest": "d1e7f3deaa7bd67e"}}
	s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err := s.BuildAll([]string{"b"})
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	got := f.joined()
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(got))
	if len(got) != 2 || got[0] != `image inspect --format {{index .Config.Labels "koya.hash"}} localhost/koya/a:latest` ||
		!strings.HasPrefix(got[1], "build -t localhost/koya/b:latest ") {
		t.Errorf("calls %q", got)
	}
}

// AC-0003-14：build の引数。
func TestAC_0003_14_BuildArgs(t *testing.T) {
	cfg := cfgDir(t, abFiles())
	f := &fakeEngine{handle: inspectFails}
	s, buf := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err := s.BuildAll([]string{"a"})
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	if want := "koya: イメージ localhost/koya/a:latest をビルドします（user）\n"; buf.String() != want {
		t.Errorf("stderr %q", buf.String())
	}
	c := f.calls[0]
	want := []string{"build", "-t", "localhost/koya/a:latest", "--label", "koya.managed=true", "--label", "koya.profile=a", "--label", "koya.hash=eb15c63a9a2c9ad0"}
	if len(c) != len(want)+1 || !reflect.DeepEqual(c[:len(want)], want) || !strings.HasPrefix(filepath.Base(c[len(c)-1]), "koya-build-") {
		t.Errorf("build %q", c)
	}
}

// AC-0003-15：build が失敗したときのエラーの文と、一時ディレクトリの片付け。
func TestAC_0003_15_BuildFailure(t *testing.T) {
	cfg := cfgDir(t, abFiles())
	f := &fakeEngine{handle: func(args []string) reply {
		if args[0] == "build" {
			return reply{code: 1}
		}
		return inspectFails(args)
	}}
	s, _ := newService(t, linuxStore(cfg), newLinuxEngine(f), false)
	err := s.BuildAll([]string{"a"})
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: 残った一時ディレクトリ=%s", actualQ(tmpLeft(t)))
	if want := "イメージのビルドに失敗しました: podman build に失敗しました: exit status 1"; err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
	if left := tmpLeft(t); len(left) != 0 {
		t.Errorf("一時ディレクトリが残っている: %q", left)
	}
}

// AC-0003-18：--no-cache では、外部のイメージを取り直してから、親も含めてキャッシュなしでビルドする。
func TestAC_0003_18_NoCachePullsExternalImages(t *testing.T) {
	f := &fakeEngine{handle: inspectFails}
	s, buf := newService(t, linuxStore(cfgDir(t, nil)), newLinuxEngine(f), true)
	err := s.BuildAll([]string{"python"})
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	var got []string
	for _, c := range f.joined() {
		if strings.HasPrefix(c, "build ") {
			c = c[:strings.LastIndex(c, " ")]
		}
		got = append(got, c)
	}
	if len(got) != 4 || got[0] != "pull registry.fedoraproject.org/fedora:latest" || got[2] != "pull ghcr.io/astral-sh/uv:latest" ||
		!strings.HasPrefix(got[1], "build -t localhost/koya/base:latest --label koya.managed=true --label koya.profile=base --label koya.hash=") || !strings.HasSuffix(got[1], " --no-cache") ||
		!strings.HasPrefix(got[3], "build -t localhost/koya/python:latest --label koya.managed=true --label koya.profile=python --label koya.hash=") || !strings.HasSuffix(got[3], " --no-cache") {
		t.Errorf("calls %q", got)
	}
	want := "koya: イメージ localhost/koya/base:latest をビルドします（builtin）\n" +
		"koya: イメージ registry.fedoraproject.org/fedora:latest を取り直します\n" +
		"koya: イメージ localhost/koya/python:latest をビルドします（builtin）\n" +
		"koya: イメージ ghcr.io/astral-sh/uv:latest を取り直します\n"
	if buf.String() != want {
		t.Errorf("stderr %q", buf.String())
	}
}

// AC-0003-19：取り直しに失敗したら、build を出さずにエラー。
func TestAC_0003_19_PullFailure(t *testing.T) {
	f := &fakeEngine{handle: func(args []string) reply {
		if args[0] == "pull" {
			return reply{code: 1}
		}
		return reply{}
	}}
	s, buf := newService(t, linuxStore(cfgDir(t, nil)), newLinuxEngine(f), true)
	err := s.BuildAll([]string{"base"})
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	t.Logf("実際: エンジンに渡した build=%s", actualQ(f.named("build")))
	if want := "イメージの取得に失敗しました: podman pull に失敗しました: exit status 1"; err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
	if !strings.Contains(buf.String(), "koya: イメージ registry.fedoraproject.org/fedora:latest を取り直します\n") {
		t.Errorf("stderr %q", buf.String())
	}
	if b := f.named("build"); len(b) != 0 {
		t.Errorf("build を出さないはず: %q", b)
	}
}

// AC-0003-27：名前を書かなければ一覧の全部を強制してビルドする（親として用意したものは数えない）。
func TestAC_0003_27_BuildAll(t *testing.T) {
	f := &fakeEngine{labels: map[string]string{}}
	s, _ := newService(t, linuxStore(cfgDir(t, nil)), newLinuxEngine(f), false)
	err := s.BuildAll(nil)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: ビルドしたイメージ=%s", actualQ(f.buildTags()))
	want := []string{"localhost/koya/base:latest", "localhost/koya/node:latest", "localhost/koya/claude:latest",
		"localhost/koya/go:latest", "localhost/koya/node:latest", "localhost/koya/python:latest"}
	if got := f.buildTags(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

// AC-0003-28：--no-cache では各プロファイルを 1 回ずつ。同じ名前の 2 回目は飛ばす。
func TestAC_0003_28_BuildAllNoCacheAndDuplicates(t *testing.T) {
	f := &fakeEngine{labels: map[string]string{}}
	s, _ := newService(t, linuxStore(cfgDir(t, nil)), newLinuxEngine(f), true)
	err := s.BuildAll(nil)
	t.Logf("実際: --no-cache のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range f.calls {
		switch c[0] {
		case "pull":
			got = append(got, "pull "+c[1])
		case "build":
			got = append(got, "build -t "+c[2])
			if c[len(c)-2] != "--no-cache" {
				t.Errorf("--no-cache が無い: %q", c)
			}
		case "image":
			t.Errorf("image inspect は出ないはず: %q", c)
		}
	}
	want := []string{
		"pull registry.fedoraproject.org/fedora:latest", "build -t localhost/koya/base:latest",
		"pull docker.io/library/node:lts-slim", "build -t localhost/koya/node:latest",
		"build -t localhost/koya/claude:latest",
		"pull docker.io/library/golang:latest", "build -t localhost/koya/go:latest",
		"pull ghcr.io/astral-sh/uv:latest", "build -t localhost/koya/python:latest",
	}
	t.Logf("実際: エンジンに渡した pull と build=%s", actualQ(got))
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}

	f = &fakeEngine{labels: map[string]string{"localhost/koya/base:latest": "x"}}
	s, _ = newService(t, linuxStore(cfgDir(t, nil)), newLinuxEngine(f), false)
	err = s.BuildAll([]string{"go", "go"})
	t.Logf("実際: go go のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: ビルドしたイメージ=%s", actualQ(f.buildTags()))
	n := 0
	for _, tag := range f.buildTags() {
		if tag == "localhost/koya/go:latest" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("go の build は 1 回のはず: %q", f.buildTags())
	}
}

// AC-0003-30：Windows コンテナ用の系統（BASE_TAG は宣言した base にだけ渡り、--isolation はすべてに渡る）。
func TestAC_0003_30_WindowsSettings(t *testing.T) {
	settings := domain.WindowsSettings(domain.WindowsBase{Tag: "ltsc2025", Isolation: "process"})
	store := NewStoreWith(settings, defaultBuiltin(), nil)
	f := &fakeEngine{handle: inspectFails}
	s, _ := newService(t, store, newWindowsEngine(f), true)
	err := s.Ensure("node", false)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	got := f.joined()
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(got))
	if len(got) != 3 || got[0] != "pull mcr.microsoft.com/windows/server:ltsc2025" {
		t.Fatalf("calls %q", got)
	}
	h1, _ := store.Hash("base")
	h2, _ := store.Hash("node")
	trim := func(s string) string { return s[:strings.LastIndex(s, " ")] }
	if want := "build -t localhost/koya/base:latest --label koya.managed=true --label koya.profile=base --label koya.hash=" + string(h1) + " --build-arg BASE_TAG=ltsc2025 --no-cache --isolation process"; trim(got[1]) != want {
		t.Errorf("base %q", got[1])
	}
	if want := "build -t localhost/koya/node:latest --label koya.managed=true --label koya.profile=node --label koya.hash=" + string(h2) + " --no-cache --isolation process"; trim(got[2]) != want {
		t.Errorf("node %q", got[2])
	}
	other := NewStoreWith(domain.WindowsSettings(domain.WindowsBase{Tag: "ltsc2022", Isolation: "process"}), defaultBuiltin(), nil)
	h3, _ := other.Hash("base")
	t.Logf("実際: base のハッシュ ltsc2025=%s ltsc2022=%s", actualQ(h1), actualQ(h3))
	if h := h3; h == h1 {
		t.Errorf("BASE_TAG が違えばハッシュも違うはず: %s", h)
	}
}

// AC-0003-59：読み込めたものは覚えて探し直さず、読み込めなかったものは覚えない。
func TestAC_0003_59_StoreCache(t *testing.T) {
	cfg := cfgDir(t, map[string]string{"profiles-linux/a/Dockerfile": fromScratch})
	store := linuxStore(cfg)
	_, err0 := store.Get("a")
	t.Logf("実際: a の 1 回目のエラー=%v", err0)
	if err := err0; err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(cfg, "profiles-linux", "a")); err != nil {
		t.Fatal(err)
	}
	p, err := store.Get("a")
	if p != nil {
		t.Logf("実際: a の 2 回目 出どころ=%v Dockerfile=%s エラー=%v", p.Source, actualQ(p.Dockerfile()), err)
	} else {
		t.Logf("実際: a の 2 回目 プロファイル=nil エラー=%v", err)
	}
	if err != nil || p.Source != domain.User || string(p.Dockerfile()) != fromScratch {
		t.Errorf("2 回目: %+v, %v", p, err)
	}
	_, errB := store.Get("b")
	t.Logf("実際: b の 1 回目のエラー=%v", errB)
	if err := errB; err == nil || !strings.HasPrefix(err.Error(), `プロファイル "b" がありません（使えるもの: `) {
		t.Errorf("b の 1 回目: %v", err)
	}
	writeFile(t, filepath.Join(cfg, "profiles-linux", "b", "Dockerfile"), fromScratch)
	pB, errB2 := store.Get("b")
	if pB != nil {
		t.Logf("実際: b の 2 回目 出どころ=%v エラー=%v", pB.Source, errB2)
	} else {
		t.Logf("実際: b の 2 回目 プロファイル=nil エラー=%v", errB2)
	}
	if p, err := pB, errB2; err != nil || p.Source != domain.User {
		t.Errorf("b の 2 回目: %+v, %v", p, err)
	}
}
