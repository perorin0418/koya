package application

import (
	"fmt"
	"text/tabwriter"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
	profapp "github.com/perorin0418/koya/internal/profile/application"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

// ListOptions は koya ls の入力。
type ListOptions struct {
	All   bool
	Win   bool
	Linux bool
}

// List は koya ls の手順（REQ-0007-01〜05）。作業ディレクトリの検査はしない。
func (s *Service) List(o ListOptions) error {
	if err := domain.CheckTarget(o.Win, o.Linux); err != nil {
		return err
	}
	e, err := s.connect(o.Win)
	if err != nil {
		return err
	}
	var wd domain.WorkDir
	if !o.All {
		if wd, err = s.workDir(); err != nil {
			return err
		}
	}
	list, err := s.list(e, wd, "")
	if err != nil {
		return err
	}
	if len(list) == 0 {
		s.println(domain.NoContainersMessage(o.All))
		return nil
	}
	tw := tabwriter.NewWriter(s.Stdout, 0, 0, 2, ' ', 0)
	writeRow(tw, domain.ListHeader(o.All))
	t := targetOf(e)
	for _, c := range list {
		var ss []domain.Session
		if c.Running() {
			ss = s.sessions(e, t, c.Name)
		}
		writeRow(tw, domain.ListRow(o.All, c, domain.SessionsCell(c.Running(), ss)))
	}
	return tw.Flush()
}

func writeRow(tw *tabwriter.Writer, cells []string) {
	for i, c := range cells {
		if i > 0 {
			fmt.Fprint(tw, "\t")
		}
		fmt.Fprint(tw, c)
	}
	fmt.Fprintln(tw)
}

// list は koya のコンテナの一覧を取る（REQ-0007-02。読み方と並べ方はエンジン）。
func (s *Service) list(e *engapp.Engine, wd domain.WorkDir, profile string) ([]domain.ContainerState, error) {
	states, err := e.ListContainers(engdomain.WorkDir(wd), profile)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ContainerState, 0, len(states))
	for _, st := range states {
		out = append(out, stateOf(st))
	}
	return out, nil
}

// TargetOptions は koya stop・koya rm の入力。
type TargetOptions struct {
	Win      bool
	Linux    bool
	Force    bool // koya rm の -f
	Profiles []string
}

func (s *Service) targets(o TargetOptions) (*engapp.Engine, []domain.ContainerState, error) {
	if err := domain.CheckTarget(o.Win, o.Linux); err != nil {
		return nil, nil, err
	}
	e, err := s.connect(o.Win)
	if err != nil {
		return nil, nil, err
	}
	wd, err := s.workDir()
	if err != nil {
		return nil, nil, err
	}
	list, err := s.list(e, wd, "")
	if err != nil {
		return nil, nil, err
	}
	ts, err := domain.SelectTargets(list, o.Profiles)
	return e, ts, err
}

// Stop は koya stop の手順（POL-0009・REQ-0007-08）。起動中かは一覧を取ったときの値で決める。
func (s *Service) Stop(o TargetOptions) error {
	e, ts, err := s.targets(o)
	if err != nil {
		return err
	}
	for _, t := range ts {
		if !t.Running() {
			continue
		}
		if err := e.StopContainer(engdomain.ContainerName(t.Name)); err != nil {
			return err
		}
		s.println(domain.StoppedMessage(t))
	}
	return nil
}

// Remove は koya rm の手順（POL-0009・INV-0010・REQ-0007-10・REQ-0007-11）。
func (s *Service) Remove(o TargetOptions) error {
	e, ts, err := s.targets(o)
	if err != nil {
		return err
	}
	if err := domain.CheckRemovable(ts, o.Force); err != nil {
		return err
	}
	for _, t := range ts {
		if err := e.RemoveContainer(engdomain.ContainerName(t.Name)); err != nil {
			return err
		}
		s.println(domain.RemovedMessage(t))
	}
	return nil
}

// ImageRemoveOptions は koya image rm の入力（--win と --linux の検査と、名前か -a のどちらかを書いたかの検査は入口が済ませる）。
type ImageRemoveOptions struct {
	Win      bool
	All      bool
	Force    bool
	Profiles []string
}

// RemoveImages は koya image rm の手順。消すプロファイルの決め方とイメージの削除はプロファイルに頼み（profile の POL-0104）、
// そのイメージのコンテナの確認と削除をここで行う（POL-0010・REQ-0003-17）。
func (s *Service) RemoveImages(o ImageRemoveOptions) error {
	e, err := s.connect(o.Win)
	if err != nil {
		return err
	}
	profiles, err := profapp.RemovalTargets(e, o.Profiles, o.All)
	if err != nil {
		return err
	}
	if o.All && len(profiles) == 0 {
		s.println(profdomain.NoImagesMessage)
		return nil
	}
	var ctrs []domain.ContainerState
	for _, p := range profiles {
		list, err := s.list(e, "", p)
		if err != nil {
			return err
		}
		ctrs = append(ctrs, list...)
	}
	if err := domain.CheckImageContainers(ctrs, o.Force); err != nil {
		return err
	}
	for _, c := range ctrs {
		if err := e.RemoveContainer(engdomain.ContainerName(c.Name)); err != nil {
			return err
		}
		s.println(domain.RemovedImageContainerMessage(c))
	}
	return profapp.RemoveImages(e, profiles, s.Stderr)
}
