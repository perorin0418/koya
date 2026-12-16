package domain

import (
	"sort"
	"strconv"
	"strings"
)

// ContainerSpec はコンテナの作り方（koya-container-spec。REL-0001 で隔離環境から受け取る）。
// どの値を使うか（永続ホーム・パッケージのキャッシュ・GPU・DooD を使うか、パスの変換、ユーザー）は隔離環境が決め、
// エンジンはそれを、エンジンごとの引数に移す（POL-0303・POL-0305）。
type ContainerSpec struct {
	Name   ContainerName
	Image  string // localhost/koya/<プロファイル>:latest（プロファイルが決める）
	Target ContainerTarget
	Labels Labels
	// ExtraLabels は追加の目印（使い捨ての隔離環境の koya.oneshot=true）。KEY=VALUE の形。
	ExtraLabels []string
	User        ContainerUser
	// ContainerWorkDir は作業ディレクトリのコンテナの中のパス（変換は隔離環境の FLOW-0001）。
	ContainerWorkDir string
	// WorkDirVolume は、作業ディレクトリを共有フォルダーのボリュームでつなぐときのボリュームの名前（<名前>-unc）。空なら Labels.WorkDir をマウントする。
	WorkDirVolume string
	ReadOnly      bool
	Home          string // 永続ホームのホストのディレクトリ（空なら使わない）
	PkgCache      string // パッケージのキャッシュのホストのディレクトリ（空なら使わない。Linux コンテナだけ）
	Net           string
	Env           []string
	Ports         []string
	Volumes       []VolumeMount
	GPU           *GpuDevices // GPU を渡すとき（Linux コンテナだけ）
	Dood          *DoodResult // --dood のとき（作る前の DooD の結果。Linux コンテナだけ）
	Isolation     string      // Windows コンテナの分離方式（WindowsBase.Isolation。空なら付けない）
}

// VolumeMount は利用者の -v の 1 つ。
type VolumeMount struct {
	Value string // 利用者が書いたままの値
	// UncVolume は、共有フォルダーとしてつなぐときのボリュームの名前（<名前>-unc-<番号>）。空ならそのまま渡す。
	UncVolume string
	Target    string // UncVolume のときのマウント先
	Options   string // UncVolume のときのマウントのオプション（利用者が書いたまま）
}

// arg は -v に渡す値を返す（REQ-0010-10）。
func (v VolumeMount) arg() string {
	if v.UncVolume == "" {
		return v.Value
	}
	s := v.UncVolume + ":" + v.Target
	if v.Options != "" {
		s += ":" + v.Options
	}
	return s
}

// GpuDevices は隔離環境が見つけた GPU のデバイスと所有 GID（environment の POL-0006）。
type GpuDevices struct {
	Devices []string
	GIDs    []int
}

// PkgCacheMount はコンテナの中のパッケージのキャッシュの置き場所。
const PkgCacheMount = "/var/cache/koya"

// pkgCacheEnv はパッケージのキャッシュを PkgCacheMount に向ける環境変数（E2E-0016）。
var pkgCacheEnv = []string{
	"XDG_CACHE_HOME=" + PkgCacheMount,
	"npm_config_cache=" + PkgCacheMount + "/npm",
	"GOMODCACHE=" + PkgCacheMount + "/go-mod",
	"UV_LINK_MODE=copy",
}

// MountSuffix は Linux コンテナの作業ディレクトリ・永続ホーム・パッケージのキャッシュのマウントのオプション（POL-0302・REQ-0004-34）。
// 読み取り専用なら ro、koya が Linux で動いているなら z を、この順に , でつなぎ、先頭に : を付ける（どちらも無ければ空）。
func MountSuffix(ro bool, goos string) string {
	var opts []string
	if ro {
		opts = append(opts, "ro")
	}
	if goos == "linux" {
		opts = append(opts, "z")
	}
	if len(opts) == 0 {
		return ""
	}
	return ":" + strings.Join(opts, ",")
}

// LinuxCreateArgs は Linux コンテナの作成の引数（POL-0303 の (1)〜(12)）。goos は koya が動く OS。
func LinuxCreateArgs(s ContainerSpec, t EngineTraits, goos string) []string {
	src := string(s.Labels.WorkDir)
	suffix := MountSuffix(s.ReadOnly, goos)
	if s.WorkDirVolume != "" {
		// 共有フォルダーのボリュームには z を付けない（REQ-0010-10）
		src = s.WorkDirVolume
		suffix = ""
		if s.ReadOnly {
			suffix = ":ro"
		}
	}
	args := s.Labels.Args()
	args = append(args,
		"--hostname", "koya-"+s.Labels.Profile,
		"-e", "KOYA_PROFILE="+s.Labels.Profile,
		"-e", "HOME="+s.User.Home,
		"-e", "USER="+s.User.Name,
		"-e", "LOGNAME="+s.User.Name,
	)
	// 永続ホームを先にマウントし、作業ディレクトリがホームの下にあっても上から重ねられるようにする
	if s.Home != "" {
		args = append(args, "-v", s.Home+":"+s.User.Home+MountSuffix(false, goos))
	}
	args = append(args, "-v", src+":"+s.ContainerWorkDir+suffix, "-w", s.ContainerWorkDir)
	// キャッシュの環境変数は -e より前に置き、利用者が -e で上書きできるようにする
	if s.PkgCache != "" {
		args = append(args, "-v", s.PkgCache+":"+PkgCacheMount+MountSuffix(false, goos))
		for _, e := range pkgCacheEnv {
			args = append(args, "-e", e)
		}
	}
	args = append(args, UserArgs(t, s.User)...)
	if s.Net != "" {
		args = append(args, "--network", s.Net)
	}
	for _, e := range s.Env {
		args = append(args, "-e", e)
	}
	for _, p := range s.Ports {
		args = append(args, "-p", p)
	}
	for _, v := range s.Volumes {
		args = append(args, "-v", v.arg())
	}
	if s.GPU != nil {
		args = append(args, GpuArgs(t, s.GPU)...)
	}
	if s.Dood != nil {
		args = append(args, s.Dood.Args()...)
	}
	return args
}

// LinuxRunArgs は Linux コンテナの作成の run（POL-0303）。withInit が偽なら --init を付けない（POL-0304 の作り直し）。
func LinuxRunArgs(s ContainerSpec, t EngineTraits, goos string, withInit bool) []string {
	args := []string{"run"}
	if withInit {
		args = append(args, "--init")
	}
	args = append(args, "-d", "--name", string(s.Name), "--entrypoint", "sleep")
	for _, l := range s.ExtraLabels {
		args = append(args, "--label", l)
	}
	args = append(args, LinuxCreateArgs(s, t, goos)...)
	return append(args, s.Image, "infinity")
}

// NeedsInitFallback は、Linux コンテナの作成の失敗で --init を外して作り直すかを返す（POL-0304）。
func NeedsInitFallback(t EngineTraits, err error) bool {
	return err != nil && t.Kind == Nerdctl && strings.Contains(err.Error(), "tini")
}

// InitFallbackWarning は --init を外して作り直すときの警告（REQ-0004-22。先頭の「koya: 」と末尾の改行は除く）。
func InitFallbackWarning(err error) string {
	return "警告: nerdctl の --init に使う tini が見つからないため、--init なしでコンテナを作ります" +
		"（tini をランタイムが動くマシンの PATH に入れると、コンテナを止めるのが速くなります）: " + err.Error()
}

// GpuArgs は GPU を渡す引数（POL-0306）。
func GpuArgs(t EngineTraits, g *GpuDevices) []string {
	var args []string
	for _, d := range g.Devices {
		args = append(args, "--device", d)
	}
	switch {
	case t.Rootless && t.Kind == Podman && !t.RunsAsRoot:
		args = append(args, "--group-add", "keep-groups")
	case t.Rootless:
	default:
		gids := append([]int(nil), g.GIDs...)
		sort.Ints(gids)
		for _, gid := range gids {
			if gid != 0 {
				args = append(args, "--group-add", strconv.Itoa(gid))
			}
		}
	}
	return append(args, "--security-opt", "label=disable")
}

// windowsKeepAlive は Windows コンテナを常駐させるコマンド（sleep infinity の代わり）。
var windowsKeepAlive = []string{"-NoLogo", "-NoProfile", "-Command", "while ($true) { Start-Sleep -Seconds 3600 }"}

// WindowsCreateArgs は Windows コンテナの作成の引数（POL-0305・REQ-0011-15）。ユーザーの引数は付けない。
func WindowsCreateArgs(s ContainerSpec) []string {
	mount := string(s.Labels.WorkDir) + ":" + s.ContainerWorkDir
	if s.ReadOnly {
		mount += ":ro"
	}
	args := s.Labels.Args()
	args = append(args,
		"--hostname", "koya-"+s.Labels.Profile,
		"-e", "KOYA_PROFILE="+s.Labels.Profile,
	)
	// ホームを先にマウントし、作業ディレクトリがホームの下にあっても上から重ねられるようにする
	if s.Home != "" {
		h := s.User.Home
		args = append(args, "-v", s.Home+":"+h,
			"-e", "USERPROFILE="+h,
			"-e", "HOME="+h,
			"-e", `APPDATA=`+h+`\AppData\Roaming`,
			"-e", `LOCALAPPDATA=`+h+`\AppData\Local`,
		)
	}
	args = append(args, "-v", mount, "-w", s.ContainerWorkDir)
	if s.Isolation != "" {
		args = append(args, "--isolation", s.Isolation)
	}
	if s.Net != "" {
		args = append(args, "--network", s.Net)
	}
	for _, e := range s.Env {
		args = append(args, "-e", e)
	}
	for _, p := range s.Ports {
		args = append(args, "-p", p)
	}
	for _, v := range s.Volumes {
		args = append(args, "-v", v.Value)
	}
	return args
}

// WindowsRunArgs は Windows コンテナの作成の run（POL-0305。--init は付けない）。
func WindowsRunArgs(s ContainerSpec) []string {
	args := []string{"run", "-d", "--name", string(s.Name), "--entrypoint", "powershell.exe"}
	for _, l := range s.ExtraLabels {
		args = append(args, "--label", l)
	}
	args = append(args, WindowsCreateArgs(s)...)
	args = append(args, s.Image)
	return append(args, windowsKeepAlive...)
}

// ShellFolderCommands は、Windows コンテナの永続ホームのユーザーのフォルダーの設定を行う exec の引数（POL-0305。environment の INV-0008）。
// cmd.exe を通さず reg.exe に引数を直接渡す。
func ShellFolderCommands(name ContainerName, home string) [][]string {
	const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`
	var cmds [][]string
	for _, f := range [][2]string{
		{"AppData", home + `\AppData\Roaming`},
		{"Local AppData", home + `\AppData\Local`},
		{"Personal", home + `\Documents`},
	} {
		cmds = append(cmds, []string{"exec", string(name), "reg.exe", "add", key, "/v", f[0], "/t", "REG_EXPAND_SZ", "/d", f[1], "/f"})
	}
	return cmds
}

// ShellFolderError は、ユーザーのフォルダーの設定に失敗したときのエラーの文。
func ShellFolderError(err error) string {
	return "永続ホームのフォルダの設定に失敗しました: " + err.Error()
}
