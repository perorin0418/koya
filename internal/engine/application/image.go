package application

import (
	"os"
	"path/filepath"

	"github.com/perorin0418/koya/internal/engine/domain"
)

// BuildImage はイメージをビルドする（POL-0309・REQ-0003-09）。
// 一時ディレクトリ（os.MkdirTemp("", "koya-build-")）にプロファイルの内容を書き出し（フォルダーは 0755、ファイルは 0644）、
// prepare を呼んでから（ビルドを知らせる表示と、--no-cache のときの外部のイメージの取り直しはプロファイルが行う）、
// 標準入出力をつなぐ形で build を出す。一時ディレクトリは、成功しても失敗しても終わるときに消す。
// 返すエラーは、エンジンの失敗なら REQ-0001-10 の (2) の文のまま（「イメージのビルドに失敗しました」はプロファイルが付ける）。
func (e *Engine) BuildImage(b domain.BuildSpec, prepare func() error) error {
	dir, err := os.MkdirTemp("", "koya-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for rel, data := range b.Files {
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
	}
	if prepare != nil {
		if err := prepare(); err != nil {
			return err
		}
	}
	return e.Run(b.Args(dir)...)
}

// PullImage は外部のイメージを取り直す（pull。build --pull は使わない）。
func (e *Engine) PullImage(ref string) error { return e.Run(domain.PullArgs(ref)...) }

// ImageState はイメージの目印 koya.hash・koya.home・koya.session を読む（POL-0317）。読めない目印は空。
func (e *Engine) ImageState(image string) domain.ImageState {
	return domain.ImageState{
		Hash: domain.ContentHash(e.ImageLabel(image, domain.LabelHash)),
		Defaults: domain.ProfileDefaults{
			Home:    e.ImageLabel(image, domain.LabelHome),
			Session: e.ImageLabel(image, domain.LabelSession),
		},
	}
}

// ImageLabel はイメージの目印 key の値を読む（inspect が失敗したら空、前後の空白を取り、<no value> は空）。
func (e *Engine) ImageLabel(image, key string) string {
	out, err := e.Output(domain.ImageLabelArgs(image, key)...)
	return domain.ParseImageLabel(out, err != nil)
}

// ImageExists はイメージがあるかを確かめる（image inspect）。
func (e *Engine) ImageExists(image string) error { return e.Quiet(domain.ImageExistsArgs(image)...) }

// ListImages は koya image ls の一覧の出力を返す（POL-0309。Windows コンテナ用のデーモンでは絞らない）。
func (e *Engine) ListImages() (string, error) { return e.Output(domain.ImageListArgs(e.Windows)...) }

// ManagedRepositories は koya image rm -a で消すプロファイルを集める一覧の出力を返す（常に目印で絞る）。
func (e *Engine) ManagedRepositories() (string, error) {
	return e.Output(domain.ManagedRepositoriesArgs()...)
}

// AllImageRefs は koya image prune --win で使わないベースイメージを探す一覧の出力を返す（絞らない）。
func (e *Engine) AllImageRefs() (string, error) { return e.Output(domain.AllImageRefsArgs()...) }

// PruneImages は名前の無くなったイメージを消す（Windows コンテナ用のデーモンでなければ目印で絞る）。
func (e *Engine) PruneImages() error { return e.Run(domain.PruneArgs(e.Windows)...) }

// RemoveImage はイメージを消す（rmi）。
func (e *Engine) RemoveImage(ref string) error { return e.Quiet(domain.RemoveImageArgs(ref)...) }
