package domain

import (
	"errors"
	"fmt"
	"strings"
)

// --- koya ls（REQ-0007-03〜05） ---

// NoContainersMessage は koya ls の一覧が 0 件のときに標準エラーに出す文（改行は含まない）。
func NoContainersMessage(all bool) string {
	if all {
		return "koya のコンテナはありません"
	}
	return "このディレクトリのコンテナはありません（koya ls -a で全ディレクトリ）"
}

// ListHeader は koya ls の見出しの列。
func ListHeader(all bool) []string {
	if all {
		return []string{"PROFILE", "STATUS", "SESSIONS", "WORKDIR", "NAME"}
	}
	return []string{"PROFILE", "STATUS", "SESSIONS", "NAME"}
}

// ListRow は koya ls の 1 行の列。
func ListRow(all bool, s ContainerState, sessions string) []string {
	if all {
		return []string{s.Profile, s.Status, sessions, string(s.WorkDir), string(s.Name)}
	}
	return []string{s.Profile, s.Status, sessions, string(s.Name)}
}

// --- koya stop・koya rm（POL-0009・REQ-0007-07〜11） ---

// ErrNoContainersHere はこのディレクトリにコンテナが無いときのエラー。
var ErrNoContainersHere = errors.New("このディレクトリのコンテナはありません")

// SelectTargets は操作するコンテナを選ぶ（POL-0009）。list は作業ディレクトリで絞った一覧。
func SelectTargets(list []ContainerState, profiles []string) ([]ContainerState, error) {
	if len(profiles) == 0 {
		if len(list) == 0 {
			return nil, ErrNoContainersHere
		}
		return list, nil
	}
	var out []ContainerState
	for _, p := range profiles {
		found := false
		for _, s := range list {
			if s.Profile == p {
				out = append(out, s)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("このディレクトリに %s のコンテナはありません", p)
		}
	}
	return out, nil
}

// CheckRemovable は、-f が無いときに起動中のものがあればエラーにする（REQ-0007-10）。
func CheckRemovable(targets []ContainerState, force bool) error {
	if force {
		return nil
	}
	var running []string
	for _, t := range targets {
		if t.Running() {
			running = append(running, t.Profile)
		}
	}
	if len(running) > 0 {
		return fmt.Errorf("起動中のコンテナがあります: %s（koya stop で止めるか、-f を付けてください）", strings.Join(running, ", "))
	}
	return nil
}

// StoppedMessage・RemovedMessage は止めた・消したときに標準エラーに出す文。
func StoppedMessage(s ContainerState) string {
	return fmt.Sprintf("停止しました: %s (%s)", s.Profile, s.Name)
}
func RemovedMessage(s ContainerState) string {
	return fmt.Sprintf("削除しました: %s (%s)", s.Profile, s.Name)
}

// --- koya image rm（POL-0010・REQ-0003-17） ---

// CheckImageContainers は、消すイメージのコンテナがあり -f が無ければエラーにする。
func CheckImageContainers(list []ContainerState, force bool) error {
	if len(list) == 0 || force {
		return nil
	}
	var names []string
	for _, c := range list {
		names = append(names, c.Profile+"（"+string(c.WorkDir)+"）")
	}
	return fmt.Errorf("このイメージのコンテナがあります: %s\nkoya rm で消すか、-f を付けてコンテナごと消してください", strings.Join(names, ", "))
}

// RemovedImageContainerMessage はイメージのコンテナを消したときに標準エラーに出す文。
func RemovedImageContainerMessage(s ContainerState) string {
	return fmt.Sprintf("コンテナを削除しました: %s (%s)", s.Profile, s.WorkDir)
}
