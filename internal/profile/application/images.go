package application

import (
	"fmt"
	"io"
	"os"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/profile/domain"
)

// ImageService はプロファイルのイメージを用意する（koya run・koya build。POL-0101・POL-0103）。
// 1 回の実行に 1 つ作る（--no-cache でビルドし直したものを覚える）。
type ImageService struct {
	Store   *Store
	Engine  *engapp.Engine
	NoCache bool
	Stderr  io.Writer
	rebuilt map[string]bool
}

// NewImageService は置き場とエンジンからイメージの用意を作る。
func NewImageService(store *Store, e *engapp.Engine, noCache bool) *ImageService {
	return &ImageService{Store: store, Engine: e, NoCache: noCache, Stderr: os.Stderr}
}

func (s *ImageService) printf(format string, a ...any) {
	fmt.Fprintf(s.Stderr, "koya: "+format+"\n", a...)
}

// ImageHash はイメージの目印 koya.hash を読む（REL-0006。無い・読めないときは空。INV-0110）。
func ImageHash(e *engapp.Engine, name string) domain.ContentHash {
	return domain.ContentHash(e.ImageLabel(domain.ImageName(name), engdomain.LabelHash))
}

// ImageState はイメージの目印 koya.hash・koya.home・koya.session を読み戻す（REL-0006）。
func ImageState(e *engapp.Engine, name string) domain.ImageState {
	st := e.ImageState(domain.ImageName(name))
	return domain.ImageState{Hash: domain.ContentHash(st.Hash), Home: st.Defaults.Home, Session: st.Defaults.Session}
}

// Defaults はプロファイルが決める既定（永続ホーム・セッションを使うか）を、イメージの目印から作る（INV-0115・REL-0003）。
func Defaults(e *engapp.Engine, name string) domain.ProfileDefaults {
	return ImageState(e, name).Defaults()
}

// HomeDefault は、プロファイルが決める既定の永続ホームを「使う」かを、イメージの目印 koya.home だけを読んで決める（INV-0115・REL-0003）。
// 隔離環境は、旧版と同じ順と回数で目印を 1 つずつ読むため、ImageState ではなくこれを使う。
func HomeDefault(e *engapp.Engine, name string) bool {
	return domain.ImageState{Home: e.ImageLabel(domain.ImageName(name), engdomain.LabelHome)}.Defaults().Home
}

// SessionDefault は、プロファイルが決める既定のセッションを「使う」かを、イメージの目印 koya.session だけを読んで決める（INV-0115・REL-0003）。
func SessionDefault(e *engapp.Engine, name string) bool {
	return domain.ImageState{Session: e.ImageLabel(domain.ImageName(name), engdomain.LabelSession)}.Defaults().Session
}

// Ensure はプロファイルのイメージを用意する（POL-0101・REQ-0003-08）。koya run は force=false、koya build は force=true。
func (s *ImageService) Ensure(name string, force bool) error {
	p, err := s.Store.Get(name)
	if err != nil {
		return err
	}
	want, err := s.Store.Hash(name)
	if err != nil {
		return err
	}
	if p.Parent != "" {
		if err := s.Ensure(p.Parent, false); err != nil {
			return err
		}
	}
	build := domain.BuildDecision(s.NoCache, s.rebuilt[name], force, want, func() domain.ContentHash {
		return ImageHash(s.Engine, name)
	})
	if !build {
		return nil
	}
	if err := s.build(p, want); err != nil {
		return err
	}
	if s.NoCache {
		if s.rebuilt == nil {
			s.rebuilt = map[string]bool{}
		}
		s.rebuilt[name] = true
	}
	return nil
}

// BuildAll は koya build の手順（POL-0103・REQ-0003-13）。names が空ならプロファイルの一覧の全部を、強制してビルドする。
// この実行でビルドし終えた名前は飛ばし、最初のエラーで止める。
func (s *ImageService) BuildAll(names []string) error {
	if len(names) == 0 {
		names = s.Store.Names()
	}
	built := map[string]bool{}
	for _, n := range names {
		if built[n] {
			continue
		}
		if err := s.Ensure(n, true); err != nil {
			return err
		}
		built[n] = true
	}
	return nil
}

// build はイメージをビルドする（REQ-0003-09・REQ-0003-10）。一時ディレクトリへの書き出しと build はエンジンが行う（REL-0002）。
func (s *ImageService) build(p *domain.Profile, hash domain.ContentHash) error {
	img := domain.ProfileImage{Profile: p.Name, Hash: hash}
	spec := img.BuildSpec(p, s.Store.Settings, s.NoCache)
	prepared := false
	prepare := func() error {
		s.printf("%s", domain.BuildingMessage(spec.Image, p.Source))
		if spec.NoCache {
			for _, ref := range spec.PullTargets() {
				s.printf("%s", domain.PullingMessage(ref))
				if err := s.Engine.PullImage(ref); err != nil {
					return domain.PullFailedError(err)
				}
			}
		}
		prepared = true
		return nil
	}
	err := s.Engine.BuildImage(toEngineBuildSpec(spec), prepare)
	if err != nil && prepared {
		// build そのものの失敗（一時ディレクトリを作れない・書けない・取り直しの失敗は、そのエラーのまま）
		return domain.BuildFailedError(err)
	}
	return err
}

// toEngineBuildSpec はビルドの要求をエンジンの型に移す（REL-0002。値は変換しない）。
func toEngineBuildSpec(b domain.BuildSpec) engdomain.BuildSpec {
	return engdomain.BuildSpec{
		Image:     b.Image,
		Profile:   b.Labels.Profile,
		Hash:      engdomain.ContentHash(b.Labels.Hash),
		Files:     b.Files,
		BuildArgs: b.BuildArgs,
		NoCache:   b.NoCache,
		Isolation: b.Isolation,
	}
}
