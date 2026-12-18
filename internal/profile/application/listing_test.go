package application

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	enginfra "github.com/perorin0418/koya/internal/engine/infrastructure"
	"github.com/perorin0418/koya/internal/profile/domain"
)

func cells(rows []ProfileRow) [][]string {
	var out [][]string
	for _, r := range rows {
		out = append(out, r.Cells())
	}
	return out
}

func host(build int) Host {
	return Host{HostBuild: func() (int, error) { return build, nil }, Getenv: func(string) string { return "" }}
}

func noEngine() (*engapp.Engine, error) {
	return nil, errors.New("podman・docker・nerdctl のどれも見つかりません")
}

// labelHandle は image inspect --format {{index .Config.Labels "koya.hash"}} <イメージ> に labels の値を返す（無ければ終了コード 1）。
func labelHandle(labels map[string]string) func([]string) reply {
	return func(args []string) reply {
		if v, ok := labels[args[len(args)-1]]; ok && args[0] == "image" {
			return reply{out: v + "\n"}
		}
		return reply{code: 1}
	}
}

// AC-0003-21：--win は Windows 以外の koya ではエラー（一覧を出さない）。エンジンが無くても一覧は出し、IMAGE は -。
func TestAC_0003_21_ProfilesWithoutEngine(t *testing.T) {
	if runtime.GOOS != "windows" {
		h := Host{HostBuild: enginfra.HostBuild, Getenv: func(string) string { return "" }}
		rows, _, err := ProfilesListing(domain.WindowsTarget, cfgDir(t, nil), h, noEngine)
		t.Logf("実際: --win のエラー=%v 行=%d 件", err, len(rows))
		if err == nil || err.Error() != "--win（Windows コンテナ）は Windows 版の koya でだけ使えます（WSL の中の koya からは使えません）" || rows != nil {
			t.Errorf("got %v, %v", rows, err)
		}
	}
	rows, _, err := ProfilesListing(domain.LinuxTarget, cfgDir(t, nil), host(0), noEngine)
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: 一覧の行=%s", actualQ(cells(rows)))
	if err != nil || len(rows) != 5 {
		t.Fatalf("got %v, %v", rows, err)
	}
	for _, r := range rows {
		if c := r.Cells(); c[3] != "-" {
			t.Errorf("IMAGE は - のはず: %q", c)
		}
	}
}

// AC-0003-22：Windows コンテナ用のデーモンが登録されていなければ、エラーにせず IMAGE は -。
func TestAC_0003_22_ProfilesWinDaemonMissing(t *testing.T) {
	d := &engapp.DaemonService{Services: missingServices{}, Engine: func(engdomain.DaemonPaths) *engapp.Engine {
		t.Error("デーモンにつながないはず")
		return nil
	}}
	rows, _, err := ProfilesListing(domain.WindowsTarget, cfgDir(t, nil), host(26100), d.Attach)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 一覧の行=%s", actualQ(cells(rows)))
	var names []string
	for _, r := range rows {
		c := r.Cells()
		names = append(names, c[0])
		if c[1] != "builtin" || c[3] != "-" {
			t.Errorf("row %q", c)
		}
	}
	if want := []string{"base", "claude", "dotnet", "node", "python"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names %q", names)
	}
}

// missingServices はどのサービスも登録されていない偽のサービスの操作。
type missingServices struct{}

func (missingServices) State(string) (uint32, bool, error) { return 0, false, nil }
func (missingServices) Start(string) error                 { return nil }
func (missingServices) Stop(string) error                  { return nil }

var _ enginfra.ServiceControl = missingServices{}

// AC-0003-23：各行のセル（同梱の上書き・親・ビルドの状況）と、置き場所の案内。
func TestAC_0003_23_ProfilesRows(t *testing.T) {
	cfg := cfgDir(t, map[string]string{
		"profiles-linux/base/Dockerfile": fromScratch,
		"profiles/zz/Dockerfile":         "FROM koya/missing\n",
	})
	f := &fakeEngine{handle: labelHandle(map[string]string{"localhost/koya/base:latest": "eb15c63a9a2c9ad0", "localhost/koya/zz:latest": "abc"})}
	e := newLinuxEngine(f)
	rows, userDir, err := ProfilesListing(domain.LinuxTarget, cfg, host(0), func() (*engapp.Engine, error) { return e, nil })
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 一覧の行=%s", actualQ(cells(rows)))
	t.Logf("実際: 置き場所の案内=%s", actualQ(domain.UserProfileLocation(userDir)))
	want := [][]string{
		{"base", "user（同梱を上書き）", "-", "ビルド済み"},
		{"claude", "builtin", "node", "未ビルド"},
		{"go", "builtin", "base", "未ビルド"},
		{"node", "builtin", "base", "未ビルド"},
		{"python", "builtin", "base", "未ビルド"},
		{"zz", "user", "missing", "要再ビルド"},
	}
	if got := cells(rows); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	if got, want := domain.UserProfileLocation(userDir), "ユーザー定義プロファイルの置き場所: "+filepath.Join(cfg, "profiles-linux")+"/<名前>/Dockerfile"; got != want {
		t.Errorf("got %q", got)
	}
}

// AC-0003-25：設定ディレクトリが無ければ、置き場所の案内は /<名前>/Dockerfile になる。
func TestAC_0003_25_NoConfigDir(t *testing.T) {
	_, userDir, err := ProfilesListing(domain.LinuxTarget, "", host(0), noEngine)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 置き場所の案内=%s", actualQ(domain.UserProfileLocation(userDir)))
	if got := domain.UserProfileLocation(userDir); got != "ユーザー定義プロファイルの置き場所: /<名前>/Dockerfile" {
		t.Errorf("got %q", got)
	}
}

// AC-0003-50：循環してハッシュを求められなくても、行はエラーにせず空と比べる。
func TestAC_0003_50_ProfilesCycle(t *testing.T) {
	cfg := cfgDir(t, map[string]string{
		"profiles-linux/c1/Dockerfile": "FROM koya/c2\n",
		"profiles-linux/c2/Dockerfile": "FROM koya/c1\n",
	})
	e := newLinuxEngine(&fakeEngine{handle: labelHandle(map[string]string{"localhost/koya/c2:latest": "x"})})
	rows := ListProfiles(linuxStore(cfg), e)
	got := map[string][]string{}
	for _, c := range cells(rows) {
		got[c[0]] = c
	}
	t.Logf("実際: c1 の行=%s c2 の行=%s", actualQ(got["c1"]), actualQ(got["c2"]))
	if c := got["c1"]; c[2] != "c2" || c[3] != "未ビルド" {
		t.Errorf("c1 %q", c)
	}
	if c := got["c2"]; c[2] != "c1" || c[3] != "要再ビルド" {
		t.Errorf("c2 %q", c)
	}
}

// AC-0003-51：Windows コンテナ用の base を BASE_TAG=ltsc2025 で求めたハッシュと目印が同じなら、ビルド済み。
func TestAC_0003_51_ProfilesWinBuilt(t *testing.T) {
	f := &fakeEngine{handle: labelHandle(map[string]string{"localhost/koya/base:latest": "ecb442821527b463"})}
	e := newWindowsEngine(f)
	d := &engapp.DaemonService{Services: runningServices{}, Engine: func(engdomain.DaemonPaths) *engapp.Engine { return e }}
	rows, _, err := ProfilesListing(domain.WindowsTarget, cfgDir(t, nil), host(26100), d.Attach)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 一覧の行=%s", actualQ(cells(rows)))
	for _, c := range cells(rows) {
		want := "未ビルド"
		if c[0] == "base" {
			want = "ビルド済み"
		}
		if c[3] != want {
			t.Errorf("row %q", c)
		}
	}
}

// runningServices はどのサービスも登録されていて起動中（状態の値 4）の偽のサービスの操作。
type runningServices struct{}

func (runningServices) State(string) (uint32, bool, error) {
	return engdomain.ServiceRunning, true, nil
}
func (runningServices) Start(string) error { return nil }
func (runningServices) Stop(string) error  { return nil }

// AC-0003-31：koya image ls の一覧の引数と行。
func TestAC_0003_31_ListImages(t *testing.T) {
	f := &fakeEngine{handle: func([]string) reply {
		return reply{out: "localhost/koya/base:latest\tabc123\t1.2GB\t2 days ago\nlocalhost/koya/python:latest\tdef4567890\t1.5GB\t3 hours ago\n\n"}
	}}
	lines, err := ListImageLines(newLinuxEngine(f))
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	t.Logf("実際: 一覧の行=%s", actualQ(lines))
	if want := "images --format {{.Repository}}:{{.Tag}}\t{{.ID}}\t{{.Size}}\t{{.CreatedSince}} --filter label=koya.managed=true"; f.joined()[0] != want {
		t.Errorf("args %q", f.joined()[0])
	}
	if want := []string{"localhost/koya/base:latest\tabc123\t1.2GB\t2 days ago", "localhost/koya/python:latest\tdef4567890\t1.5GB\t3 hours ago"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("lines %q", lines)
	}
}

// AC-0003-32：空行だけなら行は無い（呼び出す側が「koya のイメージはありません」を出す）。
func TestAC_0003_32_ListImagesEmpty(t *testing.T) {
	lines, err := ListImageLines(newLinuxEngine(&fakeEngine{handle: func([]string) reply { return reply{out: "\n"} }}))
	t.Logf("実際: 一覧の行=%s エラー=%v", actualQ(lines), err)
	t.Logf("実際: 案内の文=%s", actualQ(domain.NoImagesMessage))
	if err != nil || len(lines) != 0 {
		t.Errorf("got %q, %v", lines, err)
	}
	if domain.NoImagesMessage != "koya のイメージはありません" {
		t.Errorf("message %q", domain.NoImagesMessage)
	}
}

// AC-0003-33：Windows コンテナ用のエンジンでは images に --filter が付かない。
func TestAC_0003_33_ListImagesWindows(t *testing.T) {
	f := &fakeEngine{}
	_, err := ListImageLines(newWindowsEngine(f))
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	if want := "images --format {{.Repository}}:{{.Tag}}\t{{.ID}}\t{{.Size}}\t{{.CreatedSince}}"; f.joined()[0] != want {
		t.Errorf("args %q", f.joined()[0])
	}
}

// AC-0003-52：images の失敗はその文のまま。
func TestAC_0003_52_ListImagesFailure(t *testing.T) {
	_, err := ListImageLines(newLinuxEngine(&fakeEngine{handle: func([]string) reply { return reply{stderr: "boom", code: 1} }}))
	t.Logf("実際: エラー=%v", err)
	if err == nil || err.Error() != "podman images: boom" {
		t.Errorf("got %v", err)
	}
}

// AC-0003-35：名前を書いたときは、規則とイメージの有無を確かめる（何も消さない）。
func TestAC_0003_35_RemovalTargetsByName(t *testing.T) {
	f := &fakeEngine{handle: func(args []string) reply {
		if args[len(args)-1] == "localhost/koya/nosuch:latest" {
			return reply{code: 1}
		}
		return reply{}
	}}
	e := newLinuxEngine(f)
	_, errBase := RemovalTargets(e, []string{"web", "Base"}, false)
	t.Logf("実際: web Base のエラー=%v", errBase)
	if err := errBase; err == nil || err.Error() != `プロファイル名 "Base" は使えません` {
		t.Errorf("got %v", err)
	}
	_, errNo := RemovalTargets(e, []string{"web", "nosuch"}, false)
	t.Logf("実際: web nosuch のエラー=%v", errNo)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	if err := errNo; err == nil || err.Error() != "nosuch のイメージはありません" {
		t.Errorf("got %v", err)
	}
	for _, c := range f.calls {
		if c[0] != "image" {
			t.Errorf("image inspect だけのはず: %q", c)
		}
	}
	got, err := RemovalTargets(e, []string{"web", "web"}, false)
	t.Logf("実際: web web の消すもの=%s エラー=%v", actualQ(got), err)
	if err != nil || !reflect.DeepEqual(got, []string{"web", "web"}) {
		t.Errorf("重複を除かないはず: %q, %v", got, err)
	}
}

// AC-0003-36：-a では koya のイメージの一覧から決め、rmi を順に出す。無ければ空。
func TestAC_0003_36_RemoveAll(t *testing.T) {
	f := &fakeEngine{handle: func(args []string) reply {
		if args[0] == "images" {
			return reply{out: "localhost/koya/python\nkoya/python\nlocalhost/koya/base\ndocker.io/library/alpine\nlocalhost/koya/Bad\n"}
		}
		return reply{}
	}}
	e := newLinuxEngine(f)
	names, err := RemovalTargets(e, nil, true)
	t.Logf("実際: 消すもの=%s エラー=%v", actualQ(names), err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	if f.joined()[0] != "images --format {{.Repository}} --filter label=koya.managed=true" {
		t.Errorf("args %q", f.joined()[0])
	}
	var buf bytes.Buffer
	err = RemoveImages(e, names, &buf)
	t.Logf("実際: 削除のエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した rmi=%s", actualQ(f.named("rmi")))
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	if got, want := f.named("rmi"), []string{"rmi localhost/koya/base:latest", "rmi localhost/koya/python:latest"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rmi %q", got)
	}
	if want := "イメージを削除しました: base\nイメージを削除しました: python\n"; buf.String() != want {
		t.Errorf("stderr %q", buf.String())
	}
	names, err = RemovalTargets(newLinuxEngine(&fakeEngine{handle: func([]string) reply { return reply{out: "\n"} }}), nil, true)
	t.Logf("実際: 空の一覧のときの消すもの=%s エラー=%v", actualQ(names), err)
	if err != nil || len(names) != 0 {
		t.Errorf("got %q, %v", names, err)
	}
}

// AC-0003-53：-a で images が失敗したら、その文のまま。
func TestAC_0003_53_RemoveAllFailure(t *testing.T) {
	_, err := RemovalTargets(newLinuxEngine(&fakeEngine{handle: func([]string) reply { return reply{stderr: "boom", code: 1} }}), nil, true)
	t.Logf("実際: エラー=%v", err)
	if err == nil || err.Error() != "podman images: boom" {
		t.Errorf("got %v", err)
	}
}

// AC-0003-38：親が子より先に並んでいても、消せたものがある限りやり直す。
func TestAC_0003_38_RemoveImagesRetry(t *testing.T) {
	pythonGone := false
	f := &fakeEngine{handle: func(args []string) reply {
		switch args[len(args)-1] {
		case "localhost/koya/base:latest":
			if !pythonGone {
				return reply{stderr: "image has dependent children", code: 1}
			}
		case "localhost/koya/python:latest":
			pythonGone = true
		}
		return reply{}
	}}
	var buf bytes.Buffer
	err := RemoveImages(newLinuxEngine(f), []string{"base", "python"}, &buf)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した rmi=%s", actualQ(f.named("rmi")))
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	if got, want := f.named("rmi"), []string{"rmi localhost/koya/base:latest", "rmi localhost/koya/python:latest", "rmi localhost/koya/base:latest"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rmi %q", got)
	}
	if want := "イメージを削除しました: python\nイメージを削除しました: base\n"; buf.String() != want {
		t.Errorf("stderr %q", buf.String())
	}
}

// AC-0003-39：同じ名前を 2 回書いたとき、1 つも消せない回でやめたときのエラー。
func TestAC_0003_39_RemoveImagesErrors(t *testing.T) {
	removed := map[string]bool{}
	f := &fakeEngine{handle: func(args []string) reply {
		if removed[args[1]] {
			return reply{stderr: "image not known", code: 1}
		}
		removed[args[1]] = true
		return reply{}
	}}
	var buf bytes.Buffer
	err := RemoveImages(newLinuxEngine(f), []string{"web", "web"}, &buf)
	t.Logf("実際: web web のエラー=%v", err)
	t.Logf("実際: エンジンに渡した rmi=%s", actualQ(f.named("rmi")))
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	if err == nil || err.Error() != "podman rmi: image not known" {
		t.Errorf("got %v", err)
	}
	if n := len(f.named("rmi")); n != 3 || buf.String() != "イメージを削除しました: web\n" {
		t.Errorf("rmi %d 回, stderr %q", n, buf.String())
	}

	f = &fakeEngine{handle: func([]string) reply { return reply{stderr: "image is in use", code: 1} }}
	err = RemoveImages(newLinuxEngine(f), []string{"a", "b"}, &buf)
	t.Logf("実際: a b のエラー=%v", err)
	t.Logf("実際: エンジンに渡した rmi=%s", actualQ(f.named("rmi")))
	if err == nil || err.Error() != "podman rmi: image is in use\npodman rmi: image is in use" {
		t.Errorf("got %v", err)
	}
	if got := f.named("rmi"); !reflect.DeepEqual(got, []string{"rmi localhost/koya/a:latest", "rmi localhost/koya/b:latest"}) {
		t.Errorf("rmi %q", got)
	}
}

// AC-0003-40：Linux コンテナでは image prune -f --filter label=koya.managed=true だけを出す。
func TestAC_0003_40_PruneLinux(t *testing.T) {
	f := &fakeEngine{}
	var buf bytes.Buffer
	err := Prune(newLinuxEngine(f), host(0), nil, &buf)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	if got := f.joined(); !reflect.DeepEqual(got, []string{"image prune -f --filter label=koya.managed=true"}) {
		t.Errorf("calls %q", got)
	}
}

// AC-0003-41：image prune の失敗はその文のまま。
func TestAC_0003_41_PruneFailure(t *testing.T) {
	f := &fakeEngine{handle: func([]string) reply { return reply{code: 1} }}
	errP := Prune(newLinuxEngine(f), host(0), nil, &bytes.Buffer{})
	t.Logf("実際: エラー=%v", errP)
	if err := errP; err == nil || err.Error() != "podman image に失敗しました: exit status 1" {
		t.Errorf("got %v", err)
	}
}

func winStoreFor(cfg string) func(domain.TargetSettings) *Store {
	return func(s domain.TargetSettings) *Store { return NewStore(s, cfg) }
}

// AC-0003-43：Windows コンテナでは、今のホストで使わないベースイメージも消す（消せなければ残して続ける）。
func TestAC_0003_43_PruneWindows(t *testing.T) {
	f := &fakeEngine{handle: func(args []string) reply {
		switch {
		case args[0] == "images":
			return reply{out: "mcr.microsoft.com/windows/server:ltsc2022\nmcr.microsoft.com/windows/server:ltsc2019\nmcr.microsoft.com/windows/server:ltsc2025\n"}
		case args[0] == "rmi" && args[1] == "mcr.microsoft.com/windows/server:ltsc2019":
			return reply{code: 1}
		}
		return reply{}
	}}
	var buf bytes.Buffer
	err := Prune(newWindowsEngine(f), host(26100), winStoreFor(cfgDir(t, nil)), &buf)
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	t.Logf("実際: 標準エラー=%s", actualQ(buf.String()))
	want := []string{"image prune -f", "images --format {{.Repository}}:{{.Tag}}",
		"rmi mcr.microsoft.com/windows/server:ltsc2019", "rmi mcr.microsoft.com/windows/server:ltsc2022"}
	if got := f.joined(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls %q", got)
	}
	if want := "残しました: mcr.microsoft.com/windows/server:ltsc2019（使っているイメージがあります。koya build --win でビルドし直すと消せます）\n" +
		"ベースイメージを削除しました: mcr.microsoft.com/windows/server:ltsc2022\n"; buf.String() != want {
		t.Errorf("stderr %q", buf.String())
	}
}

// AC-0003-55 の 1 つ目：ベースイメージが決まらなければ、image prune -f のあとエラー。
func TestAC_0003_55_PruneWindowsUnknownBase(t *testing.T) {
	f := &fakeEngine{}
	err := Prune(newWindowsEngine(f), host(17134), winStoreFor(cfgDir(t, nil)), &bytes.Buffer{})
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.joined()))
	if want := "この Windows（ビルド 17134）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください"; err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
	if got := f.joined(); !reflect.DeepEqual(got, []string{"image prune -f"}) {
		t.Errorf("calls %q", got)
	}
}

// INV-0115・REL-0003：プロファイルが決める既定をイメージの目印から作る。
func TestDefaultsFromImage(t *testing.T) {
	f := &fakeEngine{handle: func(args []string) reply {
		switch args[3] {
		case `{{index .Config.Labels "koya.home"}}`:
			return reply{out: "true\n"}
		case `{{index .Config.Labels "koya.session"}}`:
			return reply{out: "True\n"}
		}
		return reply{code: 1}
	}}
	if got := Defaults(newLinuxEngine(f), "claude"); got != (domain.ProfileDefaults{Home: true}) {
		t.Errorf("got %+v", got)
	}
}
