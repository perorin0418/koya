package domain

import "fmt"

// EnvironmentState は隔離環境の状態（集約 Environment・OneShotEnvironment）。
type EnvironmentState string

const (
	EnvRunning EnvironmentState = "running"
	EnvStopped EnvironmentState = "stopped"
	EnvRemoved EnvironmentState = "removed" // 終わりの状態
)

// StateOf は読み戻した状態から集約の状態を決める（inspect が失敗したら removed。running 以外の値はすべて stopped）。
func StateOf(s *ContainerState) EnvironmentState {
	switch {
	case s == nil:
		return EnvRemoved
	case s.Running():
		return EnvRunning
	}
	return EnvStopped
}

// Environment は常駐の隔離環境（集約。作業ディレクトリとプロファイルの組ごとに 1 つ。INV-0001）。
// 作り方・入り方の手順はアプリケーション層が進め、ここでは状態の移り方を持つ。
type Environment struct {
	Name    ContainerName
	Profile string
	WorkDir WorkDir
	state   EnvironmentState
}

// NewEnvironment は隔離環境を、読み戻した状態（無ければ nil）から作る。
func NewEnvironment(ops PathOps, profile string, wd WorkDir, read *ContainerState) *Environment {
	return &Environment{Name: NewContainerNameFor(ops, profile, wd), Profile: profile, WorkDir: wd, state: StateOf(read)}
}

// State は今の状態。
func (e *Environment) State() EnvironmentState { return e.state }

// Exists はコンテナがあるか。
func (e *Environment) Exists() bool { return e.state != EnvRemoved }

// Create は作って起動したことを記録する（create。最初の状態は running）。
func (e *Environment) Create() { e.state = EnvRunning }

// CreateFailedLeftStopped・CreateFailedLeftRunning は、作成の途中の失敗でコンテナが残ったことを記録する。
func (e *Environment) CreateFailedLeftStopped() error {
	return e.move("create_failed_left_stopped", EnvStopped, EnvRunning)
}
func (e *Environment) CreateFailedLeftRunning() error {
	return e.move("create_failed_left_running", EnvRunning, EnvRunning)
}

// Enter は入ったことを記録する（stopped なら start してから。enter）。
func (e *Environment) Enter() error { return e.move("enter", EnvRunning, EnvRunning, EnvStopped) }

// Attach はセッションにつないだことを記録する（running のときだけ）。
func (e *Environment) Attach() error { return e.move("attach", EnvRunning, EnvRunning) }

// Stop は止めたことを記録する。
func (e *Environment) Stop() error { return e.move("stop", EnvStopped, EnvRunning) }

// StoppedOutsideKoya・StartedOutsideKoya・RemovedOutsideKoya は koya の外の出来事を記録する。
func (e *Environment) StoppedOutsideKoya() error {
	return e.move("stopped_outside_koya", EnvStopped, EnvRunning)
}
func (e *Environment) StartedOutsideKoya() error {
	return e.move("started_outside_koya", EnvRunning, EnvStopped)
}
func (e *Environment) RemovedOutsideKoya() error {
	return e.move("removed_outside_koya", EnvRemoved, EnvRunning, EnvStopped)
}

// Remove は消したことを記録する（-f なし。stopped のときだけ）。
func (e *Environment) Remove() error { return e.move("remove", EnvRemoved, EnvStopped) }

// ForceRemove は強制的に消したことを記録する。
func (e *Environment) ForceRemove() error {
	return e.move("force_remove", EnvRemoved, EnvRunning, EnvStopped)
}

func (e *Environment) move(cmd string, to EnvironmentState, from ...EnvironmentState) error {
	if err := moveFrom(string(e.Name), cmd, e.state, from); err != nil {
		return err
	}
	e.state = to
	return nil
}

// OneShotEnvironment は使い捨ての隔離環境（集約。koya run --rm。INV-0012・INV-0013）。
type OneShotEnvironment struct {
	Name    ContainerName // <隔離環境のコンテナの名前>-tmp<プロセス ID>
	Profile string
	WorkDir WorkDir
	state   EnvironmentState
}

// NewOneShotEnvironment は使い捨ての隔離環境を作る前の値（状態は removed。CreateOneshot で running になる）。
func NewOneShotEnvironment(ops PathOps, profile string, wd WorkDir, pid int) *OneShotEnvironment {
	return &OneShotEnvironment{Name: OneShotName(NewContainerNameFor(ops, profile, wd), pid), Profile: profile, WorkDir: wd, state: EnvRemoved}
}

// State は今の状態。
func (o *OneShotEnvironment) State() EnvironmentState { return o.state }

// CreateOneshot は作って起動したことを記録する（create_oneshot）。
func (o *OneShotEnvironment) CreateOneshot() { o.state = EnvRunning }

func (o *OneShotEnvironment) CreateFailedLeftStopped() error {
	return o.move("create_failed_left_stopped", EnvStopped, EnvRunning)
}
func (o *OneShotEnvironment) CreateFailedLeftRunning() error {
	return o.move("create_failed_left_running", EnvRunning, EnvRunning)
}
func (o *OneShotEnvironment) Stop() error { return o.move("stop", EnvStopped, EnvRunning) }
func (o *OneShotEnvironment) StoppedOutsideKoya() error {
	return o.move("stopped_outside_koya", EnvStopped, EnvRunning)
}
func (o *OneShotEnvironment) StartedOutsideKoya() error {
	return o.move("started_outside_koya", EnvRunning, EnvStopped)
}
func (o *OneShotEnvironment) RemovedOutsideKoya() error {
	return o.move("removed_outside_koya", EnvRemoved, EnvRunning, EnvStopped)
}
func (o *OneShotEnvironment) Remove() error { return o.move("remove", EnvRemoved, EnvStopped) }
func (o *OneShotEnvironment) ForceRemove() error {
	return o.move("force_remove", EnvRemoved, EnvRunning, EnvStopped)
}

// Finish はコマンドが終わって消したことを記録する（finish。消すのに失敗しても無視する）。
func (o *OneShotEnvironment) Finish() error {
	return o.move("finish", EnvRemoved, EnvRunning, EnvStopped)
}

func (o *OneShotEnvironment) move(cmd string, to EnvironmentState, from ...EnvironmentState) error {
	if err := moveFrom(string(o.Name), cmd, o.state, from); err != nil {
		return err
	}
	o.state = to
	return nil
}

func moveFrom(name, cmd string, cur EnvironmentState, from []EnvironmentState) error {
	for _, f := range from {
		if cur == f {
			return nil
		}
	}
	return fmt.Errorf("コンテナ %s は %s の前の状態にありません（状態: %q）", name, cmd, cur)
}

// ContainerSpec はコンテナの作り方（koya-container-spec。REL-0001 でエンジンに渡す）。
// DooD の結果はエンジンから受け取ったものをアプリケーション層がそのまま添える（INV-0005）。
type ContainerSpec struct {
	Name             ContainerName
	Image            string
	Target           ContainerTarget
	Labels           Labels
	ExtraLabels      []string
	User             ContainerUser
	ContainerWorkDir string
	WorkDirVolume    string // 作業ディレクトリを共有フォルダーのボリュームでつなぐときの名前
	ReadOnly         bool
	Home             string
	PkgCache         string
	Net              string
	Env              []string
	Ports            []string
	Volumes          []VolumeMount
	GPU              *GpuDetection
	Isolation        string
}

// VolumeMount は利用者の -v の 1 つ。UncVolume が空でなければ共有フォルダーのボリュームに置き換える。
type VolumeMount struct {
	Value     string
	UncVolume string
	Target    string
	Options   string
}

// UncVolumeName・ExtraUncVolumeName は共有フォルダーのボリュームの名前（E2E-0017）。
func UncVolumeName(name ContainerName) string { return string(name) + "-unc" }
func ExtraUncVolumeName(name ContainerName, n int) string {
	return fmt.Sprintf("%s-unc-%d", name, n)
}
