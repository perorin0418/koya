package application

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/perorin0418/koya/internal/engine/domain"
)

// AC-0007-19: Windows コンテナ用のエンジンで、作業ディレクトリ D:\src\my app で絞った一覧を取る（パスは変換せず 1 つの引数）。
func TestAC_0007_19_ListOnWindowsEngine(t *testing.T) {
	e, r := newWindowsRecorder(nil)
	list, err := e.ListContainers(`D:\src\my app`, "")
	t.Logf("実際: 一覧=%s エラー=%v", actualQ(list), err)
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(r.calls))
	if err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	want := [][]string{{"-H", "npipe:////./pipe/koya_docker", "ps", "-a", "-q", "--filter", "label=koya.managed=true", "--filter", `label=koya.workdir=D:\src\my app`}}
	if !reflect.DeepEqual(r.calls, want) {
		t.Errorf("got %q", r.calls)
	}
}

// AC-0007-31（単体で確かめられる部分）: Windows コンテナ用のエンジンで止める。「停止しました」の表示は隔離環境（あとの段）。
func TestAC_0007_31_StopOnWindowsEngine(t *testing.T) {
	e, r := newWindowsRecorder(nil)
	err := e.StopContainer("koya-base-myapp-0123abcd")
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(r.calls))
	want := [][]string{{"-H", "npipe:////./pipe/koya_docker", "stop", "-t", "2", "koya-base-myapp-0123abcd"}}
	if !reflect.DeepEqual(r.calls, want) {
		t.Errorf("got %q", r.calls)
	}
}

// AC-0010-15: Windows コンテナ用のエンジンでコンテナを消すときは rm -f だけ（volume ls・volume rm を出さない）。
func TestAC_0010_15_RemoveOnWindowsEngine(t *testing.T) {
	e, r := newWindowsRecorder(nil)
	err := e.RemoveContainer("koya-base-proj-12345678")
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(r.joined()))
	if got := r.joined(); !reflect.DeepEqual(got, []string{"-H npipe:////./pipe/koya_docker rm -f koya-base-proj-12345678"}) {
		t.Errorf("got %q", got)
	}
}

func windowsSpec() domain.ContainerSpec {
	return domain.ContainerSpec{
		Name:   "koya-node-app-0123abcd",
		Image:  "localhost/koya/node:latest",
		Target: domain.WindowsTarget,
		Labels: domain.Labels{Profile: "node", WorkDir: `D:\src\app`, Hash: "0123456789abcdef",
			Opts: `net=none;ro;e=A=1;e=B=2;p=8080:80;v=C:\data:C:\data;home=D:\koya\home-win\node`},
		User:             domain.ContainerUser{Name: "taro", Home: `C:\Users\taro`},
		ContainerWorkDir: `C:\mnt\d\src\app`,
		ReadOnly:         true,
		Home:             `D:\koya\home-win\node`,
		Net:              "none",
		Env:              []string{"B=2", "A=1"},
		Ports:            []string{"8080:80"},
		Volumes:          []domain.VolumeMount{{Value: `C:\data:C:\data`}},
		Isolation:        "process",
	}
}

const shellFolders = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`

// AC-0011-34: Windows コンテナを作る（作成の run と、ユーザーのフォルダーの設定の 3 つの exec）。
func TestAC_0011_34_CreateWindowsContainer(t *testing.T) {
	e, r := newWindowsRecorder(nil)
	err := e.CreateContainer(windowsSpec())
	t.Logf("実際: エラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(r.joined()))
	run := append([]string{"-H", "npipe:////./pipe/koya_docker"}, strings.Fields(`run -d --name koya-node-app-0123abcd --entrypoint powershell.exe --label koya.managed=true --label koya.profile=node --label koya.workdir=D:\src\app --label koya.hash=0123456789abcdef --label koya.opts=net=none;ro;e=A=1;e=B=2;p=8080:80;v=C:\data:C:\data;home=D:\koya\home-win\node --hostname koya-node -e KOYA_PROFILE=node -v D:\koya\home-win\node:C:\Users\taro -e USERPROFILE=C:\Users\taro -e HOME=C:\Users\taro -e APPDATA=C:\Users\taro\AppData\Roaming -e LOCALAPPDATA=C:\Users\taro\AppData\Local -v D:\src\app:C:\mnt\d\src\app:ro -w C:\mnt\d\src\app --isolation process --network none -e B=2 -e A=1 -p 8080:80 -v C:\data:C:\data localhost/koya/node:latest -NoLogo -NoProfile -Command`)...)
	run = append(run, "while ($true) { Start-Sleep -Seconds 3600 }")
	reg := func(name, value string) []string {
		return []string{"-H", "npipe:////./pipe/koya_docker", "exec", "koya-node-app-0123abcd", "reg.exe", "add", shellFolders, "/v", name, "/t", "REG_EXPAND_SZ", "/d", value, "/f"}
	}
	want := [][]string{run,
		reg("AppData", `C:\Users\taro\AppData\Roaming`),
		reg("Local AppData", `C:\Users\taro\AppData\Local`),
		reg("Personal", `C:\Users\taro\Documents`)}
	if !reflect.DeepEqual(r.calls, want) {
		t.Errorf("got:\n%q\nwant:\n%q", r.calls, want)
	}
	for _, c := range r.calls {
		for _, a := range c {
			if a == "--init" || a == "--user" {
				t.Errorf("%s が出ています", a)
			}
		}
	}
}

// AC-0011-35: Windows コンテナの作り方の変形（目印の追加・ユーザーのフォルダーの設定の失敗・run の失敗）。
func TestAC_0011_35_CreateWindowsContainerVariants(t *testing.T) {
	// (a) 永続ホームなし・オプションなし・分離方式は空・追加の目印 koya.oneshot=true
	e, r := newWindowsRecorder(nil)
	s := domain.ContainerSpec{Name: "N", Image: "I", Target: domain.WindowsTarget,
		Labels: domain.Labels{Profile: "P", WorkDir: "W", Hash: "H"}, ContainerWorkDir: "CW",
		ExtraLabels: []string{"koya.oneshot=true"}}
	errA := e.CreateContainer(s)
	t.Logf("実際: (a) エラー=%v", errA)
	if err := errA; err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: (a) エンジンに渡した引数=%s", actualQ(r.joined()))
	want := "-H npipe:////./pipe/koya_docker run -d --name N --entrypoint powershell.exe --label koya.oneshot=true --label koya.managed=true --label koya.profile=P --label koya.workdir=W --label koya.hash=H --label koya.opts= --hostname koya-P -e KOYA_PROFILE=P -v W:CW -w CW I -NoLogo -NoProfile -Command while ($true) { Start-Sleep -Seconds 3600 }"
	if got := r.joined(); len(got) != 1 || got[0] != want {
		t.Errorf("(a) %q", got)
	}
	// (b) 2 つ目の reg.exe の exec だけが失敗する
	e, r = newWindowsRecorder(func(a []string) reply {
		if a[0] == "exec" && a[6] == "Local AppData" {
			return reply{stderr: "denied", code: 1}
		}
		return reply{}
	})
	err := e.CreateContainer(windowsSpec())
	t.Logf("実際: (b) エラー=%v", err)
	t.Logf("実際: (b) エンジンに渡した引数=%s", actualQ(r.joined()))
	if err == nil || err.Error() != "永続ホームのフォルダの設定に失敗しました: docker.exe exec: denied" {
		t.Errorf("(b) %v", err)
	}
	if errors.Unwrap(err) == nil {
		t.Errorf("(b) 元のエラーを包んでいない: %v", err)
	}
	got := r.joined()
	const regKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`
	if len(got) != 4 ||
		got[1] != `-H npipe:////./pipe/koya_docker exec koya-node-app-0123abcd reg.exe add `+regKey+` /v AppData /t REG_EXPAND_SZ /d C:\Users\taro\AppData\Roaming /f` ||
		got[2] != `-H npipe:////./pipe/koya_docker exec koya-node-app-0123abcd reg.exe add `+regKey+` /v Local AppData /t REG_EXPAND_SZ /d C:\Users\taro\AppData\Local /f` ||
		got[3] != "-H npipe:////./pipe/koya_docker rm -f koya-node-app-0123abcd" {
		t.Errorf("(b) %q", got)
	}
	// (c) run が失敗する
	e, r = newWindowsRecorder(func(a []string) reply {
		if a[0] == "run" {
			return reply{stderr: "no such image", code: 125}
		}
		return reply{}
	})
	err = e.CreateContainer(windowsSpec())
	t.Logf("実際: (c) エラー=%v", err)
	t.Logf("実際: (c) エンジンに渡した引数=%s", actualQ(r.joined()))
	if err == nil || err.Error() != "docker.exe run: no such image" || len(r.calls) != 1 {
		t.Errorf("(c) %v %q", err, r.joined())
	}
}

// AC-0010-04（単体で確かめられる部分）: 種類 podman・nerdctl のエンジンでは、共有フォルダーのボリュームを作れない。
// 確かめる時点（名前解決・パスワードの読み取りより前）は隔離環境の手順で、あとの段で確かめる。
func TestAC_0010_04_UncNotSupported(t *testing.T) {
	for _, kind := range []domain.EngineKind{domain.Podman, domain.Nerdctl} {
		e := NewEngine(&recorder{bin: string(kind)}, kind, false, false)
		err := e.CheckUncVolume()
		t.Logf("実際: %s のエラー=%v", kind, err)
		want := `ネットワーク上のパス（\\server\share）は docker でだけ使えます（今のランタイム: ` + string(kind) + `。KOYA_RUNTIME=docker で切り替えられます）`
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

// AC-0010-11: 共有フォルダーのボリュームを作る（Windows の koya、偽の docker.exe（rootful））。
func TestAC_0010_11_CreateUncVolumes(t *testing.T) {
	for _, rootless := range []bool{false, true} {
		r := &recorder{bin: "docker.exe"}
		e := NewEngine(r, domain.Docker, rootless, false)
		e.GOOS = "windows"
		user := domain.ContainerUser{Name: "u", UID: 1000, GID: 1000, Home: "/home/u"}
		tr := e.Traits(user)
		const c = domain.ContainerName("koya-base-proj-12345678")
		share := domain.UncShare{User: "u,1", Domain: "D", Password: "p,w"}
		wd := domain.WorkDir(`\\fs01\share\proj`)
		s1 := share
		s1.Addr, s1.Share, s1.Rest = "10.0.0.5", "share", "proj"
		s2 := share
		s2.Addr, s2.Share, s2.Rest = "10.0.0.6", "pub", "a"
		v1, err := domain.NewUncVolume(tr, domain.UncVolumeName(c), wd, s1, user, true)
		if err != nil {
			t.Fatal(err)
		}
		v2, _ := domain.NewUncVolume(tr, domain.ExtraUncVolumeName(c, 2), wd, s2, user, domain.HasReadOnly("ro,z"))
		err1 := e.CreateUncVolume(v1, "fs01")
		t.Logf("実際: rootless=%v 1 つ目のエラー=%v", rootless, err1)
		if err := err1; err != nil {
			t.Fatal(err)
		}
		err2 := e.CreateUncVolume(v2, "fs02")
		t.Logf("実際: rootless=%v 2 つ目のエラー=%v", rootless, err2)
		if err := err2; err != nil {
			t.Fatal(err)
		}
		t.Logf("実際: rootless=%v エンジンに渡した引数=%s", rootless, actualQ(r.calls))
		t.Logf("実際: 1 つ目のボリュームの状態=%s", v1.State())
		ids := "uid=1000,gid=1000"
		if rootless {
			ids = "uid=0,gid=0"
		}
		want := [][]string{
			{"volume", "rm", "-f", "koya-base-proj-12345678-unc"},
			{"volume", "create", "--driver", "local", "--label", "koya.managed=true", "--label", `koya.workdir=\\fs01\share\proj`, "--opt", "type=cifs", "--opt", "device=//10.0.0.5/share/proj", "--opt", "o=addr=10.0.0.5,username=u,,1,domain=D," + ids + ",vers=3.0,ro,password=p,,w", "koya-base-proj-12345678-unc"},
			{"volume", "rm", "-f", "koya-base-proj-12345678-unc-2"},
			{"volume", "create", "--driver", "local", "--label", "koya.managed=true", "--label", `koya.workdir=\\fs01\share\proj`, "--opt", "type=cifs", "--opt", "device=//10.0.0.6/pub/a", "--opt", "o=addr=10.0.0.6,username=u,,1,domain=D," + ids + ",vers=3.0,ro,password=p,,w", "koya-base-proj-12345678-unc-2"},
		}
		if !reflect.DeepEqual(r.calls, want) {
			t.Errorf("rootless=%v:\n%q", rootless, r.calls)
		}
		if v1.State() != domain.UncVolumeCreated {
			t.Errorf("状態: %s", v1.State())
		}
	}
	// ドメインが空のときは domain= の項目が無い
	v, _ := domain.NewUncVolume(domain.NewEngineTraits(domain.Docker, false, false, 1000), "n", "w",
		domain.UncShare{Addr: "1.2.3.4", Share: "s", User: "u", Password: "p"}, domain.ContainerUser{UID: 1000, GID: 1000}, false)
	t.Logf("実際: ドメインが空のときの作成の引数=%s", actualQ(v.CreateArgs()))
	if o := v.CreateArgs()[13]; o != "o=addr=1.2.3.4,username=u,uid=1000,gid=1000,vers=3.0,password=p" {
		t.Errorf("ドメインが空: %s", o)
	}
}
