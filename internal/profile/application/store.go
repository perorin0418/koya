// Package application は、プロファイル（profile）の区切りの手順を持つ。
// プロファイルの読み込み・内容のハッシュ・イメージの用意（koya run・koya build）・一覧（koya profiles）・
// イメージの一覧・削除・掃除（koya image）を、エンジンの入口（internal/engine/application）を通して行う（REL-0002・REL-0006）。
package application

import (
	"path/filepath"

	"github.com/perorin0418/koya/internal/profile/domain"
	"github.com/perorin0418/koya/internal/profile/infrastructure"
)

// Store は、1 回の実行の中で使う、1 つの系統のプロファイルの置き場（同梱と利用者の置き場所）。
// 読み込めたプロファイルと求めたハッシュを覚え、同じ名前は探し直さない（REQ-0003-02・INV-0111）。
type Store struct {
	Settings domain.TargetSettings
	builtin  infrastructure.Builtin
	userDirs []string
	cache    map[string]*domain.Profile
	hashes   map[string]domain.ContentHash
}

// NewStore は同梱のプロファイルと、設定ディレクトリ configDir（決まらなければ空）の下の利用者の置き場所を使う置き場を作る。
func NewStore(s domain.TargetSettings, configDir string) *Store {
	return NewStoreWith(s, infrastructure.DefaultBuiltin(), domain.UserProfileDirs(configDir, s.Target, filepath.Join))
}

// NewStoreWith は同梱のプロファイルと利用者の置き場所を指定して置き場を作る（検査で差し替える）。
func NewStoreWith(s domain.TargetSettings, builtin infrastructure.Builtin, userDirs []string) *Store {
	return &Store{Settings: s, builtin: builtin, userDirs: userDirs,
		cache: map[string]*domain.Profile{}, hashes: map[string]domain.ContentHash{}}
}

// UserDir は利用者の置き場所の 1 つ目（置き場所が無ければ空。REQ-0003-12）。
func (s *Store) UserDir() string {
	if len(s.userDirs) == 0 {
		return ""
	}
	return s.userDirs[0]
}

// UserDirs は利用者の置き場所を探す順に返す。
func (s *Store) UserDirs() []string { return append([]string(nil), s.userDirs...) }

// Names はプロファイルの一覧（INV-0106・REQ-0003-03）。
func (s *Store) Names() []string {
	set := map[string]bool{}
	for _, n := range s.builtin.Names(s.Settings.Target) {
		set[n] = true
	}
	for _, n := range infrastructure.UserNames(s.userDirs) {
		set[n] = true
	}
	return domain.SortedNames(set)
}

// Get はプロファイルを読み込む（INV-0101・INV-0103・INV-0104。利用者のものを同梱より優先する）。
func (s *Store) Get(name string) (*domain.Profile, error) {
	if p, ok := s.cache[name]; ok {
		return p, nil
	}
	if !domain.ValidName(name) {
		return nil, domain.InvalidNameError(name)
	}
	t := s.Settings.Target
	hasBuiltin := s.builtin.Has(t, name)
	var p *domain.Profile
	if userPath := infrastructure.UserPath(s.userDirs, name); userPath != "" {
		files, err := infrastructure.UserFiles(userPath)
		if err != nil {
			return nil, err
		}
		p = domain.NewProfile(name, domain.User, userPath, files, hasBuiltin)
	} else if hasBuiltin {
		files, err := s.builtin.Files(t, name)
		if err != nil {
			return nil, err
		}
		p = domain.NewProfile(name, domain.Builtin, "", files, false)
	} else {
		return nil, domain.NotFoundError(name, s.Names())
	}
	s.cache[name] = p
	return p, nil
}

// Hash はプロファイルの内容のハッシュ（親を含む。INV-0111）。親をたどって同じプロファイルに戻ればエラー（INV-0105）。
func (s *Store) Hash(name string) (domain.ContentHash, error) {
	return s.hash(name, map[string]bool{})
}

func (s *Store) hash(name string, visiting map[string]bool) (domain.ContentHash, error) {
	if h, ok := s.hashes[name]; ok {
		return h, nil
	}
	if visiting[name] {
		return "", domain.CycleError(name)
	}
	visiting[name] = true
	p, err := s.Get(name)
	if err != nil {
		return "", err
	}
	var parent domain.ContentHash
	if p.Parent != "" {
		if parent, err = s.hash(p.Parent, visiting); err != nil {
			return "", err
		}
	}
	h := domain.ComputeHash(p.Files, s.Settings.BuildArgs, parent)
	s.hashes[name] = h
	return h, nil
}
