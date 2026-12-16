package application

import (
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
)

// AttachOptions は koya attach の入力。Args は位置引数（[プロファイル] [セッション]。3 個以上は入口がエラーにする）。
type AttachOptions struct {
	Win   bool
	Linux bool
	Args  []string
}

// Attach は koya attach の手順（INV-0016・INV-0017・REQ-0006-11〜13）。作業ディレクトリの検査はしない。
func (s *Service) Attach(o AttachOptions) error {
	wd, err := s.workDir()
	if err != nil {
		return err
	}
	if err := domain.CheckTarget(o.Win, o.Linux); err != nil {
		return err
	}
	// POL-0001 の例外：--win でも、プロファイルを書いても、必ず先に Linux コンテナの既定を求める
	profile := domain.DefaultProfile(wd, s.Getenv, s.ReadProfileName, s.ops())
	if o.Win {
		profile = domain.DefaultWinProfile(s.Getenv)
	}
	if len(o.Args) >= 1 {
		profile = o.Args[0]
	}
	e, err := s.connect(o.Win)
	if err != nil {
		return err
	}
	t := targetOf(e)
	name := domain.NewContainerNameFor(s.ops(), profile, wd)
	var read *domain.ContainerState
	if st, ok := e.InspectContainer(engdomain.ContainerName(name)); ok {
		v := stateOf(st)
		read = &v
	}
	env := domain.NewEnvironment(s.ops(), profile, wd, read)
	if env.State() != domain.EnvRunning {
		return domain.NoRunningContainerError(profile)
	}
	if !(s.StdinTTY() && s.StdoutTTY()) {
		return domain.ErrAttachNotTerminal
	}
	var given *string
	if len(o.Args) == 2 {
		given = &o.Args[1]
	}
	sess, err := domain.AttachSession(profile, given, func() []domain.Session { return s.sessions(e, t, name) })
	if err != nil {
		return err
	}
	_ = env.Attach()
	return e.Exec(domain.ExecArgs(t, name, domain.ContainerWorkDir(t, s.GOOS, wd), true, s.Getenv("TERM"), domain.AttachCommand(t, sess))...)
}
