// Package application は、隔離環境（environment）とプロファイル（profile）から呼ばれる、コンテナエンジンの入口を持つ。
// どのオプションを使うか・作成の手順の順番は呼び出す側（隔離環境）が決め、ここでは 1 つずつの操作をエンジンの引数に移して実行する。
package application

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	goruntime "runtime"
	"strings"

	"github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/engine/infrastructure"
)

// CommandRunner はエンジンのコマンドを実行するもの（本物は infrastructure.Runner。検査では偽物に差し替える）。
type CommandRunner interface {
	Output(args ...string) (string, error)
	Quiet(args ...string) error
	Run(args ...string) error
	Command(args ...string) *exec.Cmd
	Exec(args ...string) error
}

// Engine は使うコンテナエンジン（Linux コンテナ用の podman・docker・nerdctl か、Windows コンテナ用の dockerd）。
type Engine struct {
	Runner   CommandRunner
	Kind     domain.EngineKind
	Rootless bool
	Windows  bool // Windows コンテナ用のデーモンか
	// GOOS は koya が動く OS（:z・DooD のつなぎ先・nerdctl のパスの前置きを決める。検査では差し替える）。
	GOOS string
	// Stderr は警告の出力先（検査では差し替える）。
	Stderr io.Writer
}

// DetectEngine は Linux コンテナに使うエンジンを探す（POL-0312・REQ-0001-12）。
// 見つけたらすぐに rootless かを 1 回だけ判定する（POL-0314）。
func DetectEngine(getenv func(string) string) (*Engine, error) {
	want := getenv("KOYA_RUNTIME")
	candidates := []string{"podman", "docker", "nerdctl"}
	if want != "" {
		candidates = []string{want}
	}
	for _, c := range candidates {
		p, ok := infrastructure.LookPath(c)
		if !ok {
			continue
		}
		return NewDetectedEngine(&infrastructure.Runner{Bin: p}, domain.KindOf(c)), nil
	}
	if want != "" {
		return nil, fmt.Errorf("KOYA_RUNTIME=%s が見つかりません", want)
	}
	return nil, errors.New("podman・docker・nerdctl のどれも見つかりません。どれかをインストールしてください")
}

// NewDetectedEngine は、見つけたエンジンを作り、rootless かを 1 回だけ判定する（POL-0314）。
// 隔離環境の検査では、偽の CommandRunner を渡して、判定のコマンドも含めて記録する。
func NewDetectedEngine(r CommandRunner, kind domain.EngineKind) *Engine {
	e := NewEngine(r, kind, false, false)
	out, err := e.Runner.Output(domain.RootlessCommand(e.Kind)...)
	e.Rootless = domain.IsRootless(e.Kind, out, err != nil)
	return e
}

// NewEngine はエンジンを作る（rootless の判定はしない）。
func NewEngine(r CommandRunner, kind domain.EngineKind, rootless, windows bool) *Engine {
	return &Engine{Runner: r, Kind: kind, Rootless: rootless, Windows: windows, GOOS: goruntime.GOOS, Stderr: os.Stderr}
}

// NewWindowsEngine は Windows コンテナ用のエンジンを作る（実行ファイル <実行ファイルのフォルダー>\docker.exe、
// 先頭に -H npipe:////./pipe/koya_docker。種類 docker、rootless でない。判定のコマンドは出さない。REQ-0011-01）。
func NewWindowsEngine(paths domain.DaemonPaths) *Engine {
	r := &infrastructure.Runner{Bin: paths.DockerCLI(), Prefix: domain.WindowsEnginePrefix()}
	return NewEngine(r, domain.Docker, false, true)
}

// Traits はエンジンの性質を、ホストのユーザーの UID も使って決める（POL-0317）。
func (e *Engine) Traits(user domain.ContainerUser) domain.EngineTraits {
	return domain.NewEngineTraits(e.Kind, e.Rootless, e.Windows, user.UID)
}

func (e *Engine) warnf(format string, a ...any) {
	fmt.Fprintf(e.Stderr, "koya: "+format+"\n", a...)
}

// --- コマンドの実行（隔離環境がコンテナの中の手順に使う） ---

// Output・Quiet・Run・Command・Exec はエンジンのコマンドを実行する（REQ-0001-08・REQ-0001-10）。
func (e *Engine) Output(args ...string) (string, error) { return e.Runner.Output(args...) }
func (e *Engine) Quiet(args ...string) error            { return e.Runner.Quiet(args...) }
func (e *Engine) Run(args ...string) error              { return e.Runner.Run(args...) }

// Command は使い捨てのコンテナに入るコマンド（子のプロセス）を返す。
func (e *Engine) Command(args ...string) *exec.Cmd { return e.Runner.Command(args...) }

// Exec は常駐のコンテナに入る（Linux・macOS ではプロセスを置き換え、Windows では子のプロセスの終了コードで終わる。POL-0316）。
func (e *Engine) Exec(args ...string) error { return e.Runner.Exec(args...) }

// --- コンテナ（POL-0303・POL-0304・POL-0305・POL-0310） ---

// CreateContainer はコンテナを作って常駐させる。共有フォルダーのボリュームは、先に CreateUncVolume で作っておく。
// Linux コンテナで nerdctl の tini が無いときは、警告を出して --init なしで作り直す（POL-0304）。
// Windows コンテナで永続ホームを使うときは、作った後にユーザーのフォルダーを設定し、失敗したらコンテナを消してエラーにする（POL-0305）。
func (e *Engine) CreateContainer(s domain.ContainerSpec) error {
	if e.Windows {
		return e.createWindows(s)
	}
	t := e.Traits(s.User)
	err := e.Quiet(domain.LinuxRunArgs(s, t, e.GOOS, true)...)
	if !domain.NeedsInitFallback(t, err) {
		return err
	}
	e.warnf("%s", domain.InitFallbackWarning(err))
	_ = e.Quiet(domain.RemoveArgs(s.Name)...)
	return e.Quiet(domain.LinuxRunArgs(s, t, e.GOOS, false)...)
}

func (e *Engine) createWindows(s domain.ContainerSpec) error {
	if err := e.Quiet(domain.WindowsRunArgs(s)...); err != nil {
		return err
	}
	if s.Home == "" {
		return nil
	}
	for _, c := range domain.ShellFolderCommands(s.Name, s.User.Home) {
		if err := e.Quiet(c...); err != nil {
			_ = e.Quiet(domain.RemoveArgs(s.Name)...)
			return fmt.Errorf("永続ホームのフォルダの設定に失敗しました: %w", err)
		}
	}
	return nil
}

// InspectContainer はコンテナの状態を読む。inspect が失敗したら（理由を問わず）無い（ok=false）。
func (e *Engine) InspectContainer(name domain.ContainerName) (domain.ContainerState, bool) {
	out, err := e.Output(domain.InspectArgs(string(name))...)
	if err != nil {
		return domain.ContainerState{}, false
	}
	return domain.ParseInspectOne(out)
}

// ListContainers は koya のコンテナの一覧を取る（POL-0310・REQ-0007-02）。workdir・profile が空なら、その条件で絞らない。
func (e *Engine) ListContainers(workdir domain.WorkDir, profile string) ([]domain.ContainerState, error) {
	out, err := e.Output(domain.ListArgs(workdir, profile)...)
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(out)
	if len(ids) == 0 {
		return nil, nil
	}
	out, err = e.Output(domain.InspectArgs(ids...)...)
	if err != nil {
		return nil, err
	}
	return domain.ParseContainerList(out), nil
}

// StopContainer はコンテナを止める（stop -t 2。起動中のものだけに出すのは呼び出す側）。
func (e *Engine) StopContainer(name domain.ContainerName) error {
	return e.Quiet(domain.StopArgs(name)...)
}

// StartContainer はコンテナを起動する。
func (e *Engine) StartContainer(name domain.ContainerName) error {
	return e.Quiet(domain.StartArgs(name)...)
}

// RemoveContainer はコンテナを消し、続けて共有フォルダーのボリュームを消す（REQ-0010-11）。
// rm -f が失敗したらボリュームは消さずにエラー。エラーを無視するかは呼び出す側が決める（environment の INV-0010）。
func (e *Engine) RemoveContainer(name domain.ContainerName) error {
	if err := e.Quiet(domain.RemoveArgs(name)...); err != nil {
		return err
	}
	return e.RemoveUncVolumes(name)
}

// --- 共有フォルダーのボリューム（集約 UncVolume） ---

// CheckUncVolume は、このエンジンが共有フォルダーのボリュームを作れるかを確かめる（INV-0306・REQ-0010-03）。
func (e *Engine) CheckUncVolume() error {
	return domain.CheckUncVolume(e.Traits(domain.ContainerUser{UID: -1}))
}

// CreateUncVolume はボリュームを作る（INV-0307）。作る前に同じ名前の古いボリュームを消す（結果は見ない）。
func (e *Engine) CreateUncVolume(v *domain.UncVolume, server string) error {
	_ = e.Quiet(v.RemoveStaleArgs()...)
	if err := e.Quiet(v.CreateArgs()...); err != nil {
		return domain.CreateUncVolumeError(server, v.Share.Share, err)
	}
	v.Created()
	return nil
}

// RemoveUncVolumes はコンテナの共有フォルダーのボリュームを消す（INV-0308）。
// Windows コンテナ用のエンジンでは何もしない。volume ls が失敗したら何もしない。最初の volume rm の失敗で止まる。
func (e *Engine) RemoveUncVolumes(name domain.ContainerName) error {
	if e.Windows {
		return nil
	}
	out, err := e.Output(domain.UncVolumeListArgs(name)...)
	if err != nil {
		return nil
	}
	for _, v := range domain.UncVolumesToRemove(name, out) {
		if err := e.Quiet(domain.RemoveUncVolumeArgs(v)...); err != nil {
			return domain.RemoveUncVolumeError(v, err)
		}
	}
	return nil
}
