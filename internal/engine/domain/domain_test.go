package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func words(s string) []string { return strings.Fields(s) }

func eqArgs(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("引数が違います\n got: %q\nwant: %q", got, want)
	}
}

// AC-0004-42: ユーザーの引数を決める処理の単体の検査（UID 1000・GID 100）。
func TestAC_0004_42_UserArgs(t *testing.T) {
	u := ContainerUser{Name: "me", UID: 1000, GID: 100, Home: "/home/me"}
	root := ContainerUser{Name: "root", UID: 0, GID: 0, Home: "/root"}
	cases := []struct {
		kind     EngineKind
		rootless bool
		user     ContainerUser
		want     string
	}{
		{Podman, true, u, "--userns=keep-id --user 1000:100"},
		{Podman, false, u, "--user 1000:100"},
		{Docker, true, u, "--user 0:0"},
		{Docker, false, u, "--user 1000:100"},
		{Nerdctl, true, u, "--user 0:0"},
		{Podman, false, root, "--user 0:0"},
	}
	for _, c := range cases {
		got := UserArgs(NewEngineTraits(c.kind, c.rootless, false, c.user.UID), c.user)
		eqArgs(t, got, words(c.want))
	}
}

func baseSpec() ContainerSpec {
	return ContainerSpec{
		Name:             "koya-base-app-0123abcd",
		Image:            "localhost/koya/base:latest",
		Labels:           Labels{Profile: "base", WorkDir: "/w", Hash: "h", Opts: "o"},
		User:             ContainerUser{Name: "me", UID: 1000, GID: 100, Home: "/home/me"},
		ContainerWorkDir: "/w",
	}
}

func argValues(args []string, flag string) []string {
	var out []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			out = append(out, args[i+1])
		}
	}
	return out
}

// AC-0004-54: 作成の引数を作る処理の単体の検査（永続ホーム /h/base、パッケージのキャッシュ /c/base、-v /data:/data、--ro）。
func TestAC_0004_54_MountSuffixByHostOS(t *testing.T) {
	s := baseSpec()
	s.ReadOnly = true
	s.Home = "/h/base"
	s.PkgCache = "/c/base"
	s.Volumes = []VolumeMount{{Value: "/data:/data"}}
	tr := NewEngineTraits(Podman, true, false, 1000)

	linux := argValues(LinuxCreateArgs(s, tr, "linux"), "-v")
	eqArgs(t, linux, []string{"/h/base:/home/me:z", "/w:/w:ro,z", "/c/base:/var/cache/koya:z", "/data:/data"})
	mac := argValues(LinuxCreateArgs(s, tr, "darwin"), "-v")
	eqArgs(t, mac, []string{"/h/base:/home/me", "/w:/w:ro", "/c/base:/var/cache/koya", "/data:/data"})
}

// AC-0004-33: koya run --no-gpu --home -e B=2 -e A=1 -p 8080:80 -v /data:/data --net none --ro base -- true の作成の run の並び。
// 作成の引数のうち、隔離環境が決める値（作業ディレクトリ・ホーム・作成時の設定の文字列）は、作り方として受け取る（engine の単体の検査）。
func TestAC_0004_33_LinuxRunArgsOrder(t *testing.T) {
	const wd, home, data, cache = "/src/app", "/home/me", "/d", "/c"
	opts := "net=none;ro;e=A=1;e=B=2;p=8080:80;v=/data:/data;home=" + data + "/koya/home/base;pkg-cache=" + cache + "/koya/pkg-cache/base"
	s := ContainerSpec{
		Name:             "C",
		Image:            "localhost/koya/base:latest",
		Labels:           Labels{Profile: "base", WorkDir: wd, Hash: "H", Opts: CreationOptions(opts)},
		User:             ContainerUser{Name: "me", UID: 1000, GID: 100, Home: home},
		ContainerWorkDir: wd,
		ReadOnly:         true,
		Home:             data + "/koya/home/base",
		PkgCache:         cache + "/koya/pkg-cache/base",
		Net:              "none",
		Env:              []string{"B=2", "A=1"},
		Ports:            []string{"8080:80"},
		Volumes:          []VolumeMount{{Value: "/data:/data"}},
	}
	got := LinuxRunArgs(s, NewEngineTraits(Podman, false, false, 1000), "linux", true)
	want := []string{"run", "--init", "-d", "--name", "C", "--entrypoint", "sleep",
		"--label", "koya.managed=true", "--label", "koya.profile=base", "--label", "koya.workdir=" + wd,
		"--label", "koya.hash=H", "--label", "koya.opts=" + opts,
		"--hostname", "koya-base",
		"-e", "KOYA_PROFILE=base", "-e", "HOME=" + home, "-e", "USER=me", "-e", "LOGNAME=me",
		"-v", data + "/koya/home/base:" + home + ":z",
		"-v", wd + ":" + wd + ":ro,z", "-w", wd,
		"-v", cache + "/koya/pkg-cache/base:/var/cache/koya:z",
		"-e", "XDG_CACHE_HOME=/var/cache/koya", "-e", "npm_config_cache=/var/cache/koya/npm",
		"-e", "GOMODCACHE=/var/cache/koya/go-mod", "-e", "UV_LINK_MODE=copy",
		"--user", "1000:100",
		"--network", "none",
		"-e", "B=2", "-e", "A=1", "-p", "8080:80", "-v", "/data:/data",
		"localhost/koya/base:latest", "infinity"}
	eqArgs(t, got, want)
}

// AC-0008-13: GPU の引数（デバイス /dev/kfd・/dev/dri、所有 GID は 44・0・7 の順で受け取る。利用者の -v に /a:/b）。
func TestAC_0008_13_GpuArgs(t *testing.T) {
	g := &GpuDevices{Devices: []string{"/dev/kfd", "/dev/dri"}, GIDs: []int{44, 0, 7}}
	cases := []struct {
		kind     EngineKind
		rootless bool
		uid      int
		want     string
	}{
		{Podman, true, 1000, "--device /dev/kfd --device /dev/dri --group-add keep-groups --security-opt label=disable"},
		{Podman, true, 0, "--device /dev/kfd --device /dev/dri --security-opt label=disable"},
		{Docker, true, 1000, "--device /dev/kfd --device /dev/dri --security-opt label=disable"},
		{Podman, false, 1000, "--device /dev/kfd --device /dev/dri --group-add 7 --group-add 44 --security-opt label=disable"},
		{Nerdctl, false, 0, "--device /dev/kfd --device /dev/dri --group-add 7 --group-add 44 --security-opt label=disable"},
	}
	for _, c := range cases {
		s := baseSpec()
		s.User.UID = c.uid
		s.Volumes = []VolumeMount{{Value: "/a:/b"}}
		s.GPU = g
		args := LinuxCreateArgs(s, NewEngineTraits(c.kind, c.rootless, false, c.uid), "linux")
		got := strings.Join(args, " ")
		if !strings.HasSuffix(got, "-v /a:/b "+c.want) {
			t.Errorf("%s rootless=%v uid=%d: 末尾が違います: %s", c.kind, c.rootless, c.uid, got)
		}
	}
}

// AC-0008-14: rootful の docker で GPU（/dev/dri、GID 105）と DooD（/var/run/docker.sock、GID 998）。GPU の引数が DooD の引数より左。
func TestAC_0008_14_GpuBeforeDood(t *testing.T) {
	s := baseSpec()
	s.GPU = &GpuDevices{Devices: []string{"/dev/dri"}, GIDs: []int{105}}
	s.Dood = &DoodResult{Kind: Docker, Socket: "/var/run/docker.sock", GID: 998}
	got := strings.Join(LinuxCreateArgs(s, NewEngineTraits(Docker, false, false, 1000), "linux"), " ")
	want := "--device /dev/dri --group-add 105 --security-opt label=disable -v /var/run/docker.sock:/var/run/docker.sock -e DOCKER_HOST=unix:///var/run/docker.sock --group-add 998 --security-opt label=disable"
	if !strings.HasSuffix(got, want) {
		t.Errorf("末尾が違います: %s", got)
	}
}

// AC-0009-06: ソケットのパスを決める関数を、OS とつなぎ先を与えて単体で検査する。
func TestAC_0009_06_DockerSocketFrom(t *testing.T) {
	ok := []struct{ goos, host, want string }{
		{"linux", "", "/var/run/docker.sock"},
		{"darwin", "tcp://1.2.3.4:2375", "/var/run/docker.sock"},
		{"windows", "unix:///x.sock", "/var/run/docker.sock"},
		{"linux", "unix:///run/user/1000/docker.sock", "/run/user/1000/docker.sock"},
		{"linux", "unix:///home/me/.docker/desktop/docker.sock", "/var/run/docker.sock"},
	}
	for _, c := range ok {
		got, err := DockerSocketFrom(c.goos, c.host)
		if err != nil || got != c.want {
			t.Errorf("(%s, %s) = %q, %v; want %q", c.goos, c.host, got, err, c.want)
		}
	}
	for _, host := range []string{"tcp://1.2.3.4:2375", "npipe:////./pipe/docker_engine"} {
		_, err := DockerSocketFrom("linux", host)
		want := "--dood はソケットでつなぐデーモンでだけ使えます（今のつなぎ先: " + host + "）"
		if err == nil || err.Error() != want {
			t.Errorf("(linux, %s) のエラー = %v; want %s", host, err, want)
		}
	}
}

// AC-0009-12: nerdctl --help の出力から既定値を取り出す。
func TestAC_0009_12_NerdctlDefaults(t *testing.T) {
	help := strings.Join([]string{
		`  -n, --namespace string        containerd namespace (default "k8s.io")`,
		`      --namespace string        dup (default "other")`,
		`      --address string          containerd address [$CONTAINERD_ADDRESS] (default "unix:///run/k3s/containerd/containerd.sock")`,
		`      --debug                   debug mode`,
		`      --cni-path string   x (default "")`,
	}, "\r\n")
	d := NerdctlDefaults(help)
	if d["namespace"] != "k8s.io" || d["address"] != "unix:///run/k3s/containerd/containerd.sock" {
		t.Errorf("既定値が違います: %v", d)
	}
	if v, ok := d["cni-path"]; !ok || v != "" {
		t.Errorf("cni-path は空のはずです: %q %v", v, ok)
	}
	if _, ok := d["debug"]; ok {
		t.Errorf("debug は取り出されないはずです")
	}
}

func nerdctlResult(cniPath, binary, prefix string) *DoodResult {
	return &DoodResult{Kind: Nerdctl, Socket: "/run/containerd/containerd.sock", GID: -1, Nerdctl: &NerdctlHost{
		Namespace: "default", Snapshotter: "overlayfs",
		SnapshotRoot: "/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs",
		DataRoot:     "/var/lib/nerdctl", CNIPath: cniPath, CNINetconf: "/etc/cni/net.d",
		Binary: binary, PathPrefix: prefix,
	}}
}

// AC-0009-16（単体で確かめられる部分）: nerdctl の DooD の引数と、koya が Windows で動くときのマウント元の前置き。
func TestAC_0009_16_NerdctlArgs(t *testing.T) {
	got := strings.Join(nerdctlResult("/opt/cni/bin", "/usr/bin/nerdctl", "").Args(), " ")
	want := "-v /run/containerd:/run/containerd -v /var/lib/containerd/io.containerd.snapshotter.v1.overlayfs:/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs -v /var/lib/nerdctl:/var/lib/nerdctl -v /etc/cni/net.d:/etc/cni/net.d -v /opt/cni/bin:/opt/cni/bin:ro -v /usr/bin/nerdctl:/usr/bin/nerdctl:ro --privileged -e CONTAINERD_ADDRESS=/run/containerd/containerd.sock -e CONTAINERD_NAMESPACE=default -e CONTAINERD_SNAPSHOTTER=overlayfs -e CNI_PATH=/opt/cni/bin -e NETCONFPATH=/etc/cni/net.d"
	if got != want {
		t.Errorf("引数が違います\n got: %s\nwant: %s", got, want)
	}
	win := nerdctlResult("/opt/cni/bin", "/usr/bin/nerdctl", NerdctlPathPrefix("windows")).Args()
	vs := argValues(win, "-v")
	if vs[0] != "//run/containerd:/run/containerd" || vs[4] != "//opt/cni/bin:/opt/cni/bin:ro" {
		t.Errorf("Windows の前置きが違います: %q", vs)
	}
	for _, e := range argValues(win, "-e") {
		if strings.Contains(e, "=//") {
			t.Errorf("-e の値に前置きが付いています: %s", e)
		}
	}
}

// AC-0009-17（単体で確かめられる部分）: nerdctl のスクリプトを置く exec の引数と中身。本体が /usr/local/bin/nerdctl なら置かない。
func TestAC_0009_17_NerdctlWrapper(t *testing.T) {
	d := nerdctlResult("/opt/it's/bin", "/usr/bin/nerdctl", "")
	args := d.NerdctlWrapperArgs("C")
	want := "#!/bin/sh\n" +
		"# koya --dood: ホストの containerd を、ランタイムが動くマシンの nerdctl で使う\n" +
		`[ "$(id -u)" = 0 ] || exec sudo "$0" "$@"` + "\n" +
		"export CONTAINERD_ADDRESS='/run/containerd/containerd.sock'\n" +
		"export CONTAINERD_NAMESPACE='default'\n" +
		"export CONTAINERD_SNAPSHOTTER='overlayfs'\n" +
		`export CNI_PATH='/opt/it'\''s/bin'` + "\n" +
		"export NETCONFPATH='/etc/cni/net.d'\n" +
		"exec '/usr/bin/nerdctl' --data-root='/var/lib/nerdctl' \"$@\"\n"
	eqArgs(t, args, []string{"exec", "-u", "0", "C", "sh", "-c",
		`mkdir -p "$(dirname "$2")" && printf '%s' "$1" > "$2" && chmod 0755 "$2"`,
		"koya-nerdctl", want, "/usr/local/bin/nerdctl"})
	if a := nerdctlResult("/opt/cni/bin", "/usr/local/bin/nerdctl", "").NerdctlWrapperArgs("C"); a != nil {
		t.Errorf("本体が /usr/local/bin/nerdctl なら置かないはずです: %q", a)
	}
}

// AC-0010-05: 共有フォルダーのボリュームを作れるかを確かめる関数。
func TestAC_0010_05_CheckUncVolume(t *testing.T) {
	if err := CheckUncVolume(WindowsEngineTraits()); err == nil || err.Error() != `ネットワーク上のパス（\\server\share）は --win（Windows コンテナ）では使えません。ローカルのドライブで実行するか、Linux コンテナで使ってください` {
		t.Errorf("Windows コンテナ用: %v", err)
	}
	if err := CheckUncVolume(NewEngineTraits(Docker, false, false, 1000)); err != nil {
		t.Errorf("docker: %v", err)
	}
	if err := CheckUncVolume(NewEngineTraits(Podman, false, false, 1000)); err == nil || err.Error() != `ネットワーク上のパス（\\server\share）は docker でだけ使えます（今のランタイム: podman。KOYA_RUNTIME=docker で切り替えられます）` {
		t.Errorf("podman: %v", err)
	}
}

// AC-0010-13: 共有フォルダーのボリュームを作った Linux コンテナの作成の引数（Windows の koya）。
func TestAC_0010_13_UncCreateArgs(t *testing.T) {
	s := baseSpec()
	s.Name = "koya-base-proj-12345678"
	s.Labels.WorkDir = `\\fs01\share\proj`
	s.Labels.Opts = `ro;v=C:\src:/src;v=\\fs02\pub\a:/a:ro,z`
	s.ContainerWorkDir = "/unc/fs01/share/proj"
	s.WorkDirVolume = UncVolumeName(s.Name)
	s.ReadOnly = true
	s.Volumes = []VolumeMount{
		{Value: `C:\src:/src`},
		{Value: `\\fs02\pub\a:/a:ro,z`, UncVolume: ExtraUncVolumeName(s.Name, 2), Target: "/a", Options: "ro,z"},
	}
	got := strings.Join(LinuxCreateArgs(s, NewEngineTraits(Docker, false, false, 1000), "windows"), " ")
	for _, want := range []string{
		"-v koya-base-proj-12345678-unc:/unc/fs01/share/proj:ro -w /unc/fs01/share/proj",
		`-v C:\src:/src -v koya-base-proj-12345678-unc-2:/a:ro,z`,
		`--label koya.workdir=\\fs01\share\proj`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q がありません: %s", want, got)
		}
	}
	opts := strings.Split(string(s.Labels.Opts), ";")
	if !contains(opts, `v=C:\src:/src`) || !contains(opts, `v=\\fs02\pub\a:/a:ro,z`) {
		t.Errorf("koya.opts が違います: %q", opts)
	}
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// AC-0011-01: ProgramFiles が D:\PF、ProgramData が D:\PD のときの置き場所。
func TestAC_0011_01_DaemonPaths(t *testing.T) {
	p := DaemonPathsFor(`D:\PF`, `D:\PD`)
	for got, want := range map[string]string{
		p.BinDir:      `D:\PF\koya\docker-29.9.3`,
		p.Dockerd():   `D:\PF\koya\docker-29.9.3\dockerd.exe`,
		p.DockerCLI(): `D:\PF\koya\docker-29.9.3\docker.exe`,
		p.DataRoot:    `D:\PD\koya\docker`,
		p.ExecRoot:    `D:\PD\koya\exec-root`,
		p.PidFile:     `D:\PD\koya\docker.pid`,
		p.Config:      `D:\PD\koya\daemon.json`,
		DownloadURL(): "https://download.docker.com/win/static/stable/x86_64/docker-29.9.3.zip",
	} {
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

// AC-0011-02（置き場所の部分）: ProgramFiles と ProgramData がどちらも空のとき。
func TestAC_0011_02_DaemonPathsDefault(t *testing.T) {
	p := DaemonPathsFor("", "")
	if p.BinDir != `C:\Program Files\koya\docker-29.9.3` || p.DataRoot != `C:\ProgramData\koya\docker` || p.Config != `C:\ProgramData\koya\daemon.json` {
		t.Errorf("置き場所が違います: %+v", p)
	}
	tr := WindowsEngineTraits()
	if tr.Kind != Docker || tr.Rootless || !tr.Windows {
		t.Errorf("性質が違います: %+v", tr)
	}
	eqArgs(t, WindowsEnginePrefix(), []string{"-H", "npipe:////./pipe/koya_docker"})
}

// AC-0011-20: 昇格のスクリプトを作る関数。
func TestAC_0011_20_ElevateScript(t *testing.T) {
	got := ElevateScript(`C:\Users\o'neil\koya.exe`, []string{"win", "_install", "--user", `DOM\taro`, "--log", `C:\T\a b.log`})
	want := `$p = Start-Process -FilePath 'C:\Users\o''neil\koya.exe' -ArgumentList 'win _install --user DOM\taro --log "C:\T\a b.log"' -Verb RunAs -Wait -PassThru; exit $p.ExitCode`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// AC-0011-21: 引数を Windows のコマンドラインの形に直す関数。
func TestAC_0011_21_QuoteWindowsArg(t *testing.T) {
	for in, want := range map[string]string{
		"abc":                "abc",
		"":                   `""`,
		"a b":                `"a b"`,
		`C:\Program Files\x`: `"C:\Program Files\x"`,
		`a"b`:                `"a\"b"`,
		`dir\ `:              `"dir\ "`,
		`end\`:               `end\`,
		`sp ace\`:            `"sp ace\\"`,
		`a\\"b`:              `"a\\\\\"b"`,
		"a\tb":               "\"a\tb\"",
		"a\vb":               "\"a\vb\"",
	} {
		if got := QuoteWindowsArg(in); got != want {
			t.Errorf("QuoteWindowsArg(%q) = %s, want %s", in, got, want)
		}
	}
}

// AC-0011-10: 「コンテナー」機能が無いときのエラーの文（9 行、末尾に改行なし）。
func TestAC_0011_10_NoContainersFeatureText(t *testing.T) {
	want := "Windows の「コンテナー」機能が有効になっていません。\n" +
		"管理者の PowerShell で次を実行し、Windows を再起動してから、もう一度実行してください:\n" +
		"\n" +
		"  Enable-WindowsOptionalFeature -Online -FeatureName Containers -All\n" +
		"  # Hyper-V 分離も使う場合（Windows 10 など）は、さらに次も:\n" +
		"  Enable-WindowsOptionalFeature -Online -FeatureName Microsoft-Hyper-V -All\n" +
		"\n" +
		"Windows の Home エディションでは使えません（Pro / Enterprise / Education が必要です）"
	if ErrNoContainersFeature.Error() != want {
		t.Errorf("文が違います:\n%s", ErrNoContainersFeature.Error())
	}
}

// AC-0011-35 (a) と AC-0011-34（引数の並びの部分）は application の検査で、偽のエンジンに出た引数で確かめる。

// UncVolume の遷移（集約 UncVolume の commands）。
func TestUncVolumeTransitions(t *testing.T) {
	v, err := NewUncVolume(NewEngineTraits(Docker, false, false, 1000), "c-unc", `\\s\x`, UncShare{Addr: "1.2.3.4", Share: "x", User: "u", Password: "p"}, ContainerUser{UID: 1000, GID: 1000}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Removed(); err == nil {
		t.Error("作る前に消せてしまいます")
	}
	v.Created()
	if err := v.Removed(); err != nil || v.State() != UncVolumeRemoved {
		t.Errorf("消せません: %v", err)
	}
	if err := v.RemovedOutsideKoya(); err == nil {
		t.Error("removed から遷移できてしまいます")
	}
	if _, err := NewUncVolume(NewEngineTraits(Podman, false, false, 1000), "c-unc", "w", UncShare{}, ContainerUser{}, false); err == nil {
		t.Error("podman で作れてしまいます（INV-0306）")
	}
}

// WindowsDaemon の状態の読み方（集約 WindowsDaemon の注釈）と遷移。
func TestWindowsDaemonStates(t *testing.T) {
	p := DaemonPathsFor("", "")
	cases := []struct {
		svc  ServiceStatus
		exe  bool
		want DaemonState
	}{
		{ServiceStatus{}, true, DaemonNotInstalled},
		{ServiceStatus{Exists: true, State: 4}, false, DaemonNotInstalled},
		{ServiceStatus{Exists: true, State: 1}, true, DaemonNotRunning},
		{ServiceStatus{Exists: true, State: 4}, true, DaemonRunning},
	}
	for _, c := range cases {
		if got := ReadWindowsDaemon(p, c.svc, c.exe).State(); got != c.want {
			t.Errorf("%+v exe=%v: %s, want %s", c.svc, c.exe, got, c.want)
		}
	}
	d := ReadWindowsDaemon(p, ServiceStatus{Exists: true, State: 1}, true)
	if err := d.Install(); err == nil {
		t.Error("not_running から install できてしまいます")
	}
	if err := d.Start(); err != nil || d.State() != DaemonRunning {
		t.Errorf("start: %v %s", err, d.State())
	}
	if err := d.UninstallFailedLeftNotRunning(); err != nil || d.State() != DaemonNotRunning {
		t.Errorf("uninstall_failed_left_not_running: %v %s", err, d.State())
	}
	if !errors.Is(CheckRunningWithoutInstall(ServiceStatus{}), errDaemonNotInstalled) {
		t.Error("サービスが無いときのエラーが違います")
	}
}

// WindowsJoin・WindowsDir は Go の filepath.Join・filepath.Dir の Windows での規則に合う。
func TestWindowsJoin(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{WindowsJoin(`C:\Program Files`, "koya", "docker-29.9.3"), `C:\Program Files\koya\docker-29.9.3`},
		{WindowsJoin(`C:\Program Files\`, "koya"), `C:\Program Files\koya`},
		{WindowsJoin(`D:/PF`, "koya"), `D:\PF\koya`},
		{WindowsJoin(`\\srv\share`, "koya"), `\\srv\share\koya`},
		{WindowsJoin(`C:\a\..\b`, "."), `C:\b`},
		{WindowsDir(`C:\Program Files\koya\docker-29.9.3`), `C:\Program Files\koya`},
		{WindowsDir(`C:\ProgramData\koya\daemon.json`), `C:\ProgramData\koya`},
	} {
		if c.got != c.want {
			t.Errorf("got %s, want %s", c.got, c.want)
		}
	}
}
