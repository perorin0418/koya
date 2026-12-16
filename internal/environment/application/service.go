// Package application は、隔離環境（environment）の区切りの手順（koya run・koya attach・koya ls・koya stop・koya rm・koya image rm のコンテナの部分）を持つ。
// 入口（cmd/koya）がオプションを読んだあとに呼ぶ形の型（Run・Attach・List・Stop・Remove・RemoveImages）を置く。
// エンジン・プロファイルには、それぞれのアプリケーション層の入口を通して頼む（REL-0001・REL-0003・REL-0005）。
package application

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	goruntime "runtime"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
	"github.com/perorin0418/koya/internal/environment/infrastructure"
	profapp "github.com/perorin0418/koya/internal/profile/application"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

// ExitError は、標準エラーに何も出さずに、その終了コードで終わることを表す（POL-0016）。
type ExitError int

func (e ExitError) Error() string { return fmt.Sprintf("exit %d", int(e)) }

// Service は隔離環境の手順を進める。OS とエンジンの操作はすべてフィールドで受け取り、検査では差し替える。
type Service struct {
	GOOS    string
	Getenv  func(string) string
	Getwd   func() (string, error)
	Account func() (domain.HostAccount, error)

	Stdin     io.Reader
	Stdout    io.Writer
	Stderr    io.Writer
	StdinTTY  func() bool
	StdoutTTY func() bool

	MkdirAll        func(string, os.FileMode) error
	ReadProfileName func(path string) string
	LoadConfig      func(domain.OSEnv) (*domain.Config, error)
	DetectGPU       func() (*domain.GpuDetection, error)
	LookupIP        func(string) ([]net.IP, error)
	ReadPassword    func() (string, error)
	Pid             func() int
	IgnoreInterrupt func()

	// LinuxEngine は Linux コンテナ用のエンジンを探す（engine の POL-0312）。
	LinuxEngine func() (*engapp.Engine, error)
	// EnsureWindowsEngine は Windows コンテナ用のデーモンを入れて起動し、つなぐ（engine の INV-0313。koya run --win）。
	EnsureWindowsEngine func(base func() (engdomain.WindowsBase, error)) (*engapp.Engine, error)
	// AttachWindowsEngine は入れも起動もせずに、起動中のデーモンにつなぐ（koya attach・ls・stop・rm・image rm の --win）。
	AttachWindowsEngine func() (*engapp.Engine, error)
	// WindowsBase はホストのベースイメージを決める（profile の INV-0112）。
	WindowsBase func() (profdomain.WindowsBase, error)
	// NewStore はプロファイルの置き場を作る（profile）。
	NewStore func(s profdomain.TargetSettings, configDir string) *profapp.Store
}

// NewService は本物の OS とエンジンを使う Service を返す。
func NewService() *Service {
	daemon := engapp.NewDaemonService()
	host := profapp.Host{HostBuild: daemon.HostBuild, Getenv: os.Getenv}
	return &Service{
		GOOS:            goruntime.GOOS,
		Getenv:          os.Getenv,
		Getwd:           infrastructure.Getwd,
		Account:         infrastructure.CurrentAccount,
		Stdin:           os.Stdin,
		Stdout:          os.Stdout,
		Stderr:          os.Stderr,
		StdinTTY:        func() bool { return infrastructure.IsTerminal(os.Stdin) },
		StdoutTTY:       func() bool { return infrastructure.IsTerminal(os.Stdout) },
		MkdirAll:        os.MkdirAll,
		ReadProfileName: infrastructure.ReadProfileName,
		LoadConfig:      infrastructure.LoadConfig,
		DetectGPU:       infrastructure.DetectGPU,
		LookupIP:        infrastructure.LookupIP,
		ReadPassword:    infrastructure.ReadPassword,
		Pid:             os.Getpid,
		IgnoreInterrupt: func() { signal.Ignore(os.Interrupt) },
		LinuxEngine:     func() (*engapp.Engine, error) { return engapp.DetectEngine(os.Getenv) },
		EnsureWindowsEngine: func(base func() (engdomain.WindowsBase, error)) (*engapp.Engine, error) {
			return daemon.Ensure(base)
		},
		AttachWindowsEngine: daemon.Attach,
		WindowsBase:         host.WindowsBase,
		NewStore:            profapp.NewStore,
	}
}

// ops は koya が動く OS のパスの規則（Go の filepath。検査で別の OS を渡したときは、その OS の規則）。
func (s *Service) ops() domain.PathOps {
	switch {
	case s.GOOS == goruntime.GOOS:
		return domain.PathOps{GOOS: s.GOOS, Join: filepath.Join, Dir: filepath.Dir, Clean: filepath.Clean, Base: filepath.Base}
	case s.GOOS == "windows":
		return domain.PathOps{GOOS: s.GOOS, Join: engdomain.WindowsJoin, Dir: engdomain.WindowsDir, Clean: engdomain.WindowsClean, Base: engdomain.WindowsBaseName}
	}
	return domain.PathOps{GOOS: s.GOOS, Join: path.Join, Dir: path.Dir, Clean: path.Clean, Base: path.Base}
}

func (s *Service) osEnv() domain.OSEnv { return domain.OSEnv{Getenv: s.Getenv, Ops: s.ops()} }

func (s *Service) println(line string) { fmt.Fprintln(s.Stderr, line) }

// workDir は作業ディレクトリを求める（REQ-0004-04）。
func (s *Service) workDir() (domain.WorkDir, error) {
	wd, err := s.Getwd()
	return domain.WorkDir(wd), err
}

// connect は koya attach・ls・stop・rm・image rm のエンジンを用意する（REQ-0007-09。--win は入れも起動もしない）。
func (s *Service) connect(win bool) (*engapp.Engine, error) {
	if win {
		return s.AttachWindowsEngine()
	}
	return s.LinuxEngine()
}

// sessions はコンテナのセッションの一覧を求める（REQ-0006-12。exec が失敗したら 0 個）。
func (s *Service) sessions(e *engapp.Engine, t domain.ContainerTarget, name domain.ContainerName) []domain.Session {
	out, err := e.Output(domain.SessionListArgs(t, name)...)
	if err != nil {
		return nil
	}
	return domain.ParseSessions(out)
}

// --- エンジンの型との変換（REL-0001・REL-0005。値は変換しない） ---

func engineUser(u domain.ContainerUser) engdomain.ContainerUser {
	return engdomain.ContainerUser{Name: u.Name, UID: u.UID, GID: u.GID, Home: u.Home}
}

func targetOf(e *engapp.Engine) domain.ContainerTarget { return domain.TargetOf(e.Windows) }

func stateOf(s engdomain.ContainerState) domain.ContainerState {
	return domain.ContainerState{Name: domain.ContainerName(s.Name), Profile: s.Profile, WorkDir: domain.WorkDir(s.WorkDir),
		Status: s.Status, Hash: domain.ContentHash(s.Hash), Opts: string(s.Opts)}
}

func doodOf(d *engdomain.DoodResult) domain.DoodResult {
	return domain.DoodResult{Kind: string(d.Kind), Socket: d.Socket, Target: d.Target(), Warning: d.Warning,
		Checked: d.Checked, HasCommand: d.HasCommand, Package: d.Package()}
}

func engineSpec(s domain.ContainerSpec, dood *engdomain.DoodResult) engdomain.ContainerSpec {
	es := engdomain.ContainerSpec{
		Name:   engdomain.ContainerName(s.Name),
		Image:  s.Image,
		Target: engdomain.ContainerTarget(s.Target),
		Labels: engdomain.Labels{Profile: s.Labels.Profile, WorkDir: engdomain.WorkDir(s.Labels.WorkDir),
			Hash: engdomain.ContentHash(s.Labels.Hash), Opts: engdomain.CreationOptions(s.Labels.Opts)},
		ExtraLabels:      s.ExtraLabels,
		User:             engineUser(s.User),
		ContainerWorkDir: s.ContainerWorkDir,
		WorkDirVolume:    s.WorkDirVolume,
		ReadOnly:         s.ReadOnly,
		Home:             s.Home,
		PkgCache:         s.PkgCache,
		Net:              s.Net,
		Env:              s.Env,
		Ports:            s.Ports,
		Dood:             dood,
		Isolation:        s.Isolation,
	}
	for _, v := range s.Volumes {
		es.Volumes = append(es.Volumes, engdomain.VolumeMount{Value: v.Value, UncVolume: v.UncVolume, Target: v.Target, Options: v.Options})
	}
	if s.GPU != nil {
		es.GPU = &engdomain.GpuDevices{Devices: s.GPU.Devices, GIDs: s.GPU.GIDs}
	}
	return es
}

func uncShare(m *domain.UncMount) engdomain.UncShare {
	return engdomain.UncShare{Addr: m.Addr, Share: m.Share, Rest: m.Rest, User: m.User, Domain: m.Domain, Password: m.Password}
}
