package domain

import (
	"errors"
	"fmt"
	"strings"
)

// 取ってくる Docker の静的バイナリ（INV-0309）。版を上げるときは、ハッシュも実物から計算し直して書き換える。
const (
	DockerVersion = "29.9.3"
	DockerSHA256  = "7c4ff7bbb31579046cd34dd8b91f7cbd3ab3482a1a85330170be726ef792d751"
	downloadBase  = "https://download.docker.com/win/static/stable/x86_64/"
)

// koya 専用の名前（INV-0309）。
const (
	ServiceName = "koya-docker"
	PipeName    = "koya_docker"
	DaemonHost  = "npipe:////./pipe/" + PipeName
)

// DownloadURL は取ってくる zip の URL。
func DownloadURL() string { return downloadBase + "docker-" + DockerVersion + ".zip" }

// サービスの状態の値（SERVICE_STATUS.dwCurrentState）。
const (
	ServiceStopped uint32 = 1
	ServiceRunning uint32 = 4
)

// DaemonPaths はデーモンが使うファイルの置き場所（INV-0309）。
type DaemonPaths struct {
	BinDir   string // dockerd.exe・docker.exe
	DataRoot string // イメージやコンテナ
	ExecRoot string
	PidFile  string
	Config   string // daemon.json
}

// DaemonPathsFor は ProgramFiles・ProgramData の値から置き場所を決める。空なら C:\Program Files・C:\ProgramData。
// パスは Go の filepath.Join の Windows での規則でつなぐ（koya がどの OS で動いても同じ文字列になるように、ここで \ を使う）。
func DaemonPathsFor(programFiles, programData string) DaemonPaths {
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	if programData == "" {
		programData = `C:\ProgramData`
	}
	data := WindowsJoin(programData, "koya")
	return DaemonPaths{
		BinDir:   WindowsJoin(programFiles, "koya", "docker-"+DockerVersion),
		DataRoot: WindowsJoin(data, "docker"),
		ExecRoot: WindowsJoin(data, "exec-root"),
		PidFile:  WindowsJoin(data, "docker.pid"),
		Config:   WindowsJoin(data, "daemon.json"),
	}
}

// Dockerd・DockerCLI は実行ファイルのパス。
func (p DaemonPaths) Dockerd() string   { return WindowsJoin(p.BinDir, "dockerd.exe") }
func (p DaemonPaths) DockerCLI() string { return WindowsJoin(p.BinDir, "docker.exe") }

// Root は実行ファイルのフォルダーの親（<ProgramFiles>\koya）。
func (p DaemonPaths) Root() string { return WindowsDir(p.BinDir) }

// ConfigDir は設定のフォルダー（<ProgramData>\koya）。
func (p DaemonPaths) ConfigDir() string { return WindowsDir(p.Config) }

// RegisterArgs はサービスとして登録するときの dockerd.exe の引数（REQ-0011-10 の (8)）。
func (p DaemonPaths) RegisterArgs(user string) []string {
	args := []string{
		"--register-service",
		"--service-name", ServiceName,
		"-H", DaemonHost,
		"--data-root", p.DataRoot,
		"--exec-root", p.ExecRoot,
		"--pidfile", p.PidFile,
		"--config-file", p.Config,
	}
	if user != "" {
		args = append(args, "--group", user)
	}
	return args
}

// WindowsEngineTraits は Windows コンテナ用のエンジンの性質（種類 docker、rootless でない、Windows コンテナ用。POL-0313・POL-0314）。
func WindowsEngineTraits() EngineTraits { return NewEngineTraits(Docker, false, true, -1) }

// WindowsEnginePrefix は Windows コンテナ用のエンジンへのすべてのコマンドの先頭に付ける引数（POL-0315）。
func WindowsEnginePrefix() []string { return []string{"-H", DaemonHost} }

// DaemonUser は、パイプにつなげるユーザー（USERDOMAIN と USERNAME が両方空でなければ <USERDOMAIN>\<USERNAME>、そうでなければ USERNAME）。
func DaemonUser(getenv func(string) string) string {
	d, u := getenv("USERDOMAIN"), getenv("USERNAME")
	if d != "" && u != "" {
		return d + `\` + u
	}
	return u
}

// エラーの文。
var (
	// ErrNotWindows は Windows 以外で動く koya で --win を使ったときのエラー（INV-0315）。
	ErrNotWindows = errors.New("--win（Windows コンテナ）は Windows 版の koya でだけ使えます（WSL の中の koya からは使えません）")
	// ErrNotAdmin は管理者でないときのエラー。
	ErrNotAdmin = errors.New("管理者として実行してください")
	// ErrNoContainersFeature は Windows の「コンテナー」機能が有効になっていないときのエラー（INV-0310）。
	ErrNoContainersFeature = errors.New(`Windows の「コンテナー」機能が有効になっていません。
管理者の PowerShell で次を実行し、Windows を再起動してから、もう一度実行してください:

  Enable-WindowsOptionalFeature -Online -FeatureName Containers -All
  # Hyper-V 分離も使う場合（Windows 10 など）は、さらに次も:
  Enable-WindowsOptionalFeature -Online -FeatureName Microsoft-Hyper-V -All

Windows の Home エディションでは使えません（Pro / Enterprise / Education が必要です）`)
	errDaemonNotInstalled = errors.New("Windows コンテナ用のデーモンが入っていません（koya run --win か koya win setup で入れます）")
	errDaemonStopped      = errors.New("Windows コンテナ用のデーモンが止まっています（koya win setup で起動します）")
)

// ServiceStatus はサービスの有無と状態の値。
type ServiceStatus struct {
	Exists bool
	State  uint32
}

// DaemonState は Windows コンテナ用のデーモンの状態。
type DaemonState string

const (
	DaemonNotInstalled DaemonState = "not_installed"
	DaemonNotRunning   DaemonState = "not_running"
	DaemonRunning      DaemonState = "running"
)

// WindowsDaemon は koya 専用の Windows コンテナ用のデーモン（集約。状態は not_installed・not_running・running）。
type WindowsDaemon struct {
	Paths DaemonPaths
	state DaemonState
}

// ReadWindowsDaemon は、デーモンを使える状態にする経路での状態を読む（集約の注釈）。
// サービスが無いか今の版の docker.exe が無ければ not_installed、状態の値が 4 なら running、それ以外は not_running。
func ReadWindowsDaemon(paths DaemonPaths, svc ServiceStatus, dockerExe bool) *WindowsDaemon {
	d := &WindowsDaemon{Paths: paths}
	switch {
	case !svc.Exists || !dockerExe:
		d.state = DaemonNotInstalled
	case svc.State == ServiceRunning:
		d.state = DaemonRunning
	default:
		d.state = DaemonNotRunning
	}
	return d
}

// State は今の状態。
func (d *WindowsDaemon) State() DaemonState { return d.state }

// CheckRunningWithoutInstall は、入れも起動もしない経路で、使えるかを確かめる（INV-0313。docker.exe の有無は見ない）。
func CheckRunningWithoutInstall(svc ServiceStatus) error {
	if !svc.Exists {
		return errDaemonNotInstalled
	}
	if svc.State != ServiceRunning {
		return errDaemonStopped
	}
	return nil
}

// 遷移（集約の commands）。from の状態でなければエラーにする。
func (d *WindowsDaemon) Install() error { return d.move("install", DaemonRunning, DaemonNotInstalled) }
func (d *WindowsDaemon) Start() error   { return d.move("start", DaemonRunning, DaemonNotRunning) }
func (d *WindowsDaemon) Uninstall() error {
	return d.move("uninstall", DaemonNotInstalled, DaemonNotInstalled, DaemonNotRunning, DaemonRunning)
}
func (d *WindowsDaemon) InstallFailedLeftNotRunning() error {
	return d.move("install_failed_left_not_running", DaemonNotRunning, DaemonNotInstalled)
}
func (d *WindowsDaemon) InstallFailedLeftRunning() error {
	return d.move("install_failed_left_running", DaemonRunning, DaemonNotInstalled)
}
func (d *WindowsDaemon) UninstallFailedLeftNotRunning() error {
	return d.move("uninstall_failed_left_not_running", DaemonNotRunning, DaemonRunning)
}
func (d *WindowsDaemon) StoppedOutsideKoya() error {
	return d.move("stopped_outside_koya", DaemonNotRunning, DaemonRunning)
}
func (d *WindowsDaemon) StartedOutsideKoya() error {
	return d.move("started_outside_koya", DaemonRunning, DaemonNotRunning)
}
func (d *WindowsDaemon) RemovedOutsideKoya() error {
	return d.move("removed_outside_koya", DaemonNotInstalled, DaemonNotRunning, DaemonRunning)
}

func (d *WindowsDaemon) move(cmd string, to DaemonState, from ...DaemonState) error {
	for _, f := range from {
		if d.state == f {
			d.state = to
			return nil
		}
	}
	return fmt.Errorf("デーモンの状態 %s では %s できません", d.state, cmd)
}

// エラーの文（REQ-0011-05・REQ-0011-10・REQ-0011-12・REQ-0011-13）。
func NotWindowsDaemonError(os string) error {
	return fmt.Errorf("koya のデーモンが Windows コンテナ用になっていません（%s）", os)
}
func DaemonNotRespondingError(err error) error {
	return fmt.Errorf("Windows コンテナ用のデーモンが応答しません: %w", err)
}
func StartServiceError(err error) error {
	return fmt.Errorf("サービス %s を起動できません: %w", ServiceName, err)
}
func StopServiceError(err error) error {
	return fmt.Errorf("サービス %s を止められません: %w", ServiceName, err)
}
func ServiceStateTimeoutError(state uint32) error {
	return fmt.Errorf("サービス %s の状態が変わりません（状態: %d）", ServiceName, state)
}
func RegisterServiceError(err error, out []byte) error {
	return fmt.Errorf("サービス %s を登録できません: %v\n%s", ServiceName, err, out)
}
func DeleteServiceError(err error, out []byte) error {
	return fmt.Errorf("サービス %s の登録を外せません: %v\n%s", ServiceName, err, out)
}
func ElevateError(err error) error {
	return fmt.Errorf("管理者権限での実行に失敗しました（確認を拒否した場合もこうなります）: %w", err)
}
func ConnectSCMError(err error) error {
	return fmt.Errorf("サービス管理につなげません: %w", err)
}

// DaemonVersionArgs はデーモンの応答を確かめる version の引数（INV-0312）。
func DaemonVersionArgs() []string { return []string{"version", "--format", "{{.Server.Os}}"} }

// --- Windows のコマンドラインと PowerShell ---

// QuoteWindowsArg は Windows のコマンドライン用に引数を 1 つ直す（CommandLineToArgvW の規則。REQ-0011-08）。
func QuoteWindowsArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n\v\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			slashes++
			continue
		case '"':
			b.WriteString(strings.Repeat(`\`, slashes*2+1))
		default:
			b.WriteString(strings.Repeat(`\`, slashes))
		}
		slashes = 0
		b.WriteByte(c)
	}
	b.WriteString(strings.Repeat(`\`, slashes*2))
	b.WriteByte('"')
	return b.String()
}

// JoinWindowsArgs は引数を Windows のコマンドラインの文字列にする。
func JoinWindowsArgs(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = QuoteWindowsArg(a)
	}
	return strings.Join(q, " ")
}

// psString は PowerShell の単一引用符の文字列にする（中の ' を ” にする）。
func psString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// ElevateScript は exe を管理者として実行し、終わるまで待ってその終了コードで終わる PowerShell のスクリプト（REQ-0011-08 の (4)）。
func ElevateScript(exe string, args []string) string {
	return "$p = Start-Process -FilePath " + psString(exe) +
		" -ArgumentList " + psString(JoinWindowsArgs(args)) +
		" -Verb RunAs -Wait -PassThru; exit $p.ExitCode"
}

// ElevateCommand は昇格のために実行する powershell.exe の引数。
func ElevateCommand(exe string, childArgs []string) []string {
	return []string{"-NoProfile", "-NonInteractive", "-Command", ElevateScript(exe, childArgs)}
}

// --- Windows のパス（koya がどの OS で動いても同じ結果にする） ---

func isWinSep(c byte) bool { return c == '\\' || c == '/' }

// windowsVolumeLen は、パスの先頭のボリューム名（C: や \\server\share）の長さ。
func windowsVolumeLen(p string) int {
	if len(p) >= 2 && p[1] == ':' && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) {
		return 2
	}
	if len(p) >= 2 && isWinSep(p[0]) && isWinSep(p[1]) {
		// \\server\share
		i := 2
		for i < len(p) && !isWinSep(p[i]) {
			i++
		}
		if i == 2 || i >= len(p) {
			return 0
		}
		i++
		j := i
		for j < len(p) && !isWinSep(p[j]) {
			j++
		}
		if j == i {
			return 0
		}
		return j
	}
	return 0
}

// WindowsClean は Go の filepath.Clean の Windows での規則で、パスを整える（区切りは \）。
func WindowsClean(p string) string {
	vol := windowsVolumeLen(p)
	volume := strings.ReplaceAll(p[:vol], "/", `\`)
	rest := p[vol:]
	if rest == "" {
		if vol > 1 && isWinSep(p[0]) {
			return volume
		}
		return volume + "."
	}
	rooted := isWinSep(rest[0])
	var parts []string
	for _, e := range strings.FieldsFunc(rest, func(r rune) bool { return r == '\\' || r == '/' }) {
		switch {
		case e == ".":
		case e == "..":
			if len(parts) > 0 && parts[len(parts)-1] != ".." {
				parts = parts[:len(parts)-1]
			} else if !rooted {
				parts = append(parts, "..")
			}
		default:
			parts = append(parts, e)
		}
	}
	s := strings.Join(parts, `\`)
	if rooted {
		s = `\` + s
	}
	if s == "" {
		s = "."
	}
	return volume + s
}

// WindowsJoin は Go の filepath.Join の Windows での規則で、空でない要素を \ でつないで整える。
func WindowsJoin(elem ...string) string {
	var parts []string
	for _, e := range elem {
		if e != "" {
			parts = append(parts, e)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return WindowsClean(strings.Join(parts, `\`))
}

// WindowsDir は Go の filepath.Dir の Windows での規則で、最後の要素を除いたパスを返す。
func WindowsDir(p string) string {
	vol := windowsVolumeLen(p)
	i := len(p) - 1
	for i >= vol && !isWinSep(p[i]) {
		i--
	}
	dir := WindowsClean(p[vol : i+1])
	if dir == "." && vol > 2 {
		return p[:vol]
	}
	return p[:vol] + dir
}

// WindowsBaseName は Go の filepath.Base の Windows での規則で、パスの最後の要素を返す。
func WindowsBaseName(p string) string {
	if p == "" {
		return "."
	}
	for len(p) > 0 && isWinSep(p[len(p)-1]) {
		p = p[:len(p)-1]
	}
	p = p[windowsVolumeLen(p):]
	i := len(p) - 1
	for i >= 0 && !isWinSep(p[i]) {
		i--
	}
	if i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return `\`
	}
	return p
}
