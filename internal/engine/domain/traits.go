package domain

import (
	"path/filepath"
	"strconv"
	"strings"
)

// EngineKind はエンジンの種類（POL-0313）。
type EngineKind string

const (
	Podman  EngineKind = "podman"
	Docker  EngineKind = "docker"
	Nerdctl EngineKind = "nerdctl"
)

// KindOf は候補のコマンド名（KOYA_RUNTIME の値か候補名。パスでもよい）から種類を決める（POL-0313）。
// ファイル名の部分が podman を含めば podman、そうでなく nerdctl を含めば nerdctl、それ以外はすべて docker。
// ファイル名の部分は、その OS のパスの区切りで分けた最後の部分（Go の filepath.Base）。
func KindOf(bin string) EngineKind {
	base := filepath.Base(bin)
	switch {
	case strings.Contains(base, "podman"):
		return Podman
	case strings.Contains(base, "nerdctl"):
		return Nerdctl
	default:
		return Docker
	}
}

// RootlessCommand は rootless かを判定するために出す info の引数（POL-0314）。
func RootlessCommand(kind EngineKind) []string {
	if kind == Podman {
		return []string{"info", "--format", "{{.Host.Security.Rootless}}"}
	}
	return []string{"info", "--format", "{{json .SecurityOptions}}"}
}

// IsRootless は RootlessCommand の出力から rootless かを読む（POL-0314）。
// コマンドが失敗したら（failed）rootless でない。
func IsRootless(kind EngineKind, out string, failed bool) bool {
	if failed {
		return false
	}
	if kind == Podman {
		return strings.TrimSpace(out) == "true"
	}
	return strings.Contains(out, "rootless")
}

// EngineTraits はエンジンの性質（POL-0317。REL-0005 で隔離環境に差し出す）。
// エンジン（とホストのユーザー）で決まり、作るコンテナごとには変わらない事実だけを持つ。
type EngineTraits struct {
	Kind     EngineKind // エンジンの種類（DooD の種類もこれ）
	Rootless bool       // rootless か
	Windows  bool       // Windows コンテナ用のデーモンか
	// RunsAsRoot は、コンテナの中で UID 0 として動かすか（POL-0301 の (1)）。
	RunsAsRoot bool
	// CanCreateUncVolume は、共有フォルダーのボリュームを作れるか（INV-0306）。
	CanCreateUncVolume bool
}

// NewEngineTraits は、エンジンの性質を、ホストのユーザーの UID も使って決める。
func NewEngineTraits(kind EngineKind, rootless, windows bool, hostUID int) EngineTraits {
	return EngineTraits{
		Kind:               kind,
		Rootless:           rootless,
		Windows:            windows,
		RunsAsRoot:         !windows && (hostUID == 0 || (rootless && kind != Podman)),
		CanCreateUncVolume: !windows && kind == Docker,
	}
}

// UserArgs は Linux コンテナのユーザーの引数（POL-0301）。Windows コンテナには付けない。
func UserArgs(t EngineTraits, u ContainerUser) []string {
	switch {
	case t.Windows:
		return nil
	case t.RunsAsRoot:
		return []string{"--user", "0:0"}
	case t.Kind == Podman && t.Rootless:
		return []string{"--userns=keep-id", "--user", ids(u.UID, u.GID)}
	default:
		return []string{"--user", ids(u.UID, u.GID)}
	}
}

func ids(uid, gid int) string { return strconv.Itoa(uid) + ":" + strconv.Itoa(gid) }
