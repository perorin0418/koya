package application

import (
	"fmt"
	"io"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	"github.com/perorin0418/koya/internal/profile/domain"
)

// ListImageLines は koya image ls の一覧の行を返す（POL-0106・REQ-0003-15）。どのイメージを出すかはエンジンが決める（engine の POL-0309）。
// 各行の前後の空白を取り、空の行を除く。空なら、呼び出す側が domain.NoImagesMessage を出す。
func ListImageLines(e *engapp.Engine) ([]string, error) {
	out, err := e.ListImages()
	if err != nil {
		return nil, err
	}
	return domain.NonEmptyLines(out), nil
}

// RemovalTargets は koya image rm で消すプロファイルを決める（POL-0104・REQ-0003-16）。
// all なら koya のイメージの一覧から決め（無ければ空を返し、呼び出す側が domain.NoImagesMessage を出す）、
// そうでなければ書いた順に名前の規則とイメージがあるかを確かめる（同じ名前を 2 回書いても重複を除かない）。
// このあとのコンテナの確認と削除は隔離環境が行う（environment の POL-0010）。
func RemovalTargets(e *engapp.Engine, names []string, all bool) ([]string, error) {
	if all {
		out, err := e.ManagedRepositories()
		if err != nil {
			return nil, err
		}
		return domain.ProfilesOfRepositories(domain.NonEmptyLines(out)), nil
	}
	for _, n := range names {
		if !domain.ValidName(n) {
			return nil, domain.InvalidRemovalNameError(n)
		}
		if err := e.ImageExists(domain.ImageName(n)); err != nil {
			return nil, domain.NoImageError(n)
		}
	}
	return names, nil
}

// RemoveImages は消すプロファイルのイメージを消す（POL-0104・REQ-0003-18）。消せたものがある限りやり直す。
func RemoveImages(e *engapp.Engine, names []string, stderr io.Writer) error {
	return domain.RemoveRepeatedly(names,
		func(n string) error { return e.RemoveImage(domain.ImageName(n)) },
		func(n string) { fmt.Fprintln(stderr, domain.RemovedImageMessage(n)) })
}

// Prune は koya image prune の手順（POL-0105・REQ-0003-19）。
// Windows コンテナ用のデーモンでは、続けてベースイメージを決め、今のホストで使わないベースイメージを消す。
// store は系統の設定から置き場を作るもの（利用者の置き場所を含めて base を解決する）。
func Prune(e *engapp.Engine, h Host, store func(domain.TargetSettings) *Store, stderr io.Writer) error {
	if err := e.PruneImages(); err != nil {
		return err
	}
	if !e.Windows {
		return nil
	}
	s, err := h.Settings(domain.WindowsTarget)
	if err != nil {
		return err
	}
	p, err := store(s).Get("base")
	if err != nil {
		return err
	}
	keep := domain.KeepBaseImage(p.Dockerfile(), s.BuildArgs)
	out, err := e.AllImageRefs()
	if err != nil {
		return err
	}
	for _, ref := range domain.StaleWindowsBases(domain.NonEmptyLines(out), keep) {
		if err := e.RemoveImage(ref); err != nil {
			fmt.Fprintln(stderr, domain.KeptBaseMessage(ref))
			continue
		}
		fmt.Fprintln(stderr, domain.RemovedBaseMessage(ref))
	}
	return nil
}
