package application

import (
	"errors"
	"fmt"
	"strings"

	"github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/engine/infrastructure"
)

// DetectDood は、コンテナを作る前の DooD の結果（ソケット・GID・nerdctl の置き場所・警告）を調べる（POL-0307・POL-0308）。
// image はそのプロファイルのイメージ（所有グループと nerdctl 本体の場所を調べるのに使う）。
// getenv は DOCKER_HOST を読むのに使う。警告は DoodResult.Warning に入れ、エラーにはしない。
func (e *Engine) DetectDood(user domain.ContainerUser, image string, getenv func(string) string) (*domain.DoodResult, error) {
	if e.Windows {
		return nil, errors.New("--dood は --win（Windows コンテナ）では使えません")
	}
	if e.Kind == domain.Nerdctl {
		return e.detectNerdctl(image)
	}
	d := &domain.DoodResult{Kind: e.Kind, GID: -1}
	var err error
	if e.Kind == domain.Podman {
		d.Socket, err = e.podmanSocket()
	} else {
		d.Socket, err = e.dockerSocket(getenv)
	}
	if err != nil {
		return nil, err
	}
	if !domain.NeedsSocketGroup(e.Traits(user)) {
		return d, nil
	}
	// ソケットはエンジンが動くマシン（VM のこともある）にあるので、ホストで stat せず、コンテナにマウントして調べる
	out, runErr := e.Output(domain.SocketGIDArgs(d.Socket, image)...)
	d.GID, d.Warning = domain.SocketGID(d.Socket, out, runErr)
	return d, nil
}

func (e *Engine) podmanSocket() (string, error) {
	out, err := e.Output(domain.PodmanSocketArgs()...)
	if err != nil {
		return "", domain.PodmanSocketError(err)
	}
	return domain.PodmanSocket(out, e.Rootless)
}

func (e *Engine) dockerSocket(getenv func(string) string) (string, error) {
	host := ""
	if e.GOOS == "linux" {
		host = strings.TrimSpace(getenv("DOCKER_HOST"))
		if host == "" {
			if out, err := e.Output(domain.DockerContextArgs()...); err == nil {
				host = strings.TrimSpace(out)
			}
		}
	}
	return domain.DockerSocketFrom(e.GOOS, host)
}

func (e *Engine) detectNerdctl(image string) (*domain.DoodResult, error) {
	if e.Rootless {
		// rootless の containerd のソケットは rootlesskit の名前空間の中にあり、外のコンテナからは入れない
		return nil, domain.ErrRootlessNerdctl
	}
	help, err := e.Output("--help")
	if err != nil {
		return nil, fmt.Errorf("nerdctl の設定を調べられません: %w", err)
	}
	d := domain.NerdctlDefaults(help)
	socket, err := domain.NerdctlSocket(d)
	if err != nil {
		return nil, err
	}
	plugins, err := e.Output(domain.NerdctlPluginsArgs()...)
	if err != nil {
		return nil, fmt.Errorf("containerd のプラグインの情報を調べられません: %w", err)
	}
	snapRoot, err := infrastructure.SnapshotterRoot(plugins, d["snapshotter"])
	if err != nil {
		return nil, err
	}
	bin, err := e.nerdctlBinary(image)
	if err != nil {
		return nil, err
	}
	return &domain.DoodResult{Kind: domain.Nerdctl, Socket: socket, GID: -1, Nerdctl: &domain.NerdctlHost{
		Namespace:    d["namespace"],
		Snapshotter:  d["snapshotter"],
		SnapshotRoot: snapRoot,
		DataRoot:     d["data-root"],
		CNIPath:      d["cni-path"],
		CNINetconf:   d["cni-netconfpath"],
		Binary:       bin,
		PathPrefix:   domain.NerdctlPathPrefix(e.GOOS),
	}}, nil
}

// nerdctlBinary は、使い捨てのコンテナを作り（起動しない）、フックのパスからエンジンが動くマシンの nerdctl 本体を調べる（REQ-0009-09）。
func (e *Engine) nerdctlBinary(image string) (string, error) {
	out, err := e.Output(domain.NerdctlProbeArgs(image)...)
	if err != nil {
		return "", fmt.Errorf("nerdctl の本体の場所を調べるコンテナを作れません: %w", err)
	}
	id, ok := domain.NerdctlProbeID(out)
	if !ok {
		return "", errors.New("nerdctl の本体の場所を調べるコンテナの ID が分かりません")
	}
	defer func() { _ = e.Quiet(domain.RemoveArgs(domain.ContainerName(id))...) }()
	hooks, err := e.Output(domain.NerdctlHooksArgs(id)...)
	if err != nil {
		return "", fmt.Errorf("nerdctl の本体の場所を調べられません: %w", err)
	}
	return infrastructure.HookPath(hooks)
}

// SetupNerdctl は、nerdctl の DooD で作ったコンテナに nerdctl のスクリプトを置く（REQ-0009-11）。
// 置けなかったときのエラーは、呼び出す側が警告にする（作成は続ける）。
func (e *Engine) SetupNerdctl(name domain.ContainerName, d *domain.DoodResult) error {
	if d == nil {
		return nil
	}
	args := d.NerdctlWrapperArgs(name)
	if args == nil {
		return nil
	}
	if err := e.Quiet(args...); err != nil {
		return fmt.Errorf("コンテナに nerdctl のスクリプトを置けませんでした: %w", err)
	}
	return nil
}

// CheckDoodCommand は、作った後にコンテナの中に要るコマンドがあるかを確かめ、DooD の結果に入れる（POL-0307・POL-0308・REQ-0009-12）。
// exec が理由を問わず失敗したら無いとする。案内するパッケージは d.Package()。
func (e *Engine) CheckDoodCommand(name domain.ContainerName, d *domain.DoodResult) {
	if d == nil {
		return
	}
	d.HasCommand = e.Quiet(d.DoodCheckCommand(name)...) == nil
	d.Checked = true
}
