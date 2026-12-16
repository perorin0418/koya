package domain

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// DoodResult は DooD の結果（koya-dood-result。POL-0317。REL-0005 で隔離環境に差し出す）。
// 作るコンテナ 1 つについての結果で、作る前（ソケット・GID・nerdctl の置き場所・警告）と、
// 作った後（要るコマンドがあるか・案内するパッケージ）の 2 回に分けて差し出す。
// 作る前の値は、隔離環境が作成の要求（ContainerSpec.Dood）に添えて戻す（警告は ContainerSpec では使わない）。
type DoodResult struct {
	Kind   EngineKind // ソケットの種類（エンジンの種類と同じ）
	Socket string     // マウント元のソケットのパス（エンジンが動くマシンから見たパス）
	GID    int        // ソケットを開くために足す補助グループ。負なら付けない
	// Nerdctl は種類が nerdctl のときの、ソケットのほかに渡すもの。
	Nerdctl *NerdctlHost
	// Warning は作る前の警告（所有グループを調べられなかったとき）。
	Warning string

	// 作った後の結果（CheckCommand で確かめたもの）。
	Checked    bool // 確かめたか
	HasCommand bool // コンテナの中に要るコマンドがあるか
}

// NerdctlHost は、コンテナの中の nerdctl でホストの containerd を使うために渡すもの（POL-0308）。
type NerdctlHost struct {
	Namespace    string
	Snapshotter  string
	SnapshotRoot string
	DataRoot     string
	CNIPath      string
	CNINetconf   string
	Binary       string // エンジンが動くマシンの nerdctl 本体
	PathPrefix   string // マウント元の前に付けるもの（koya が Windows で動くときは /）
}

// コンテナの中のソケットの置き場所。
const (
	DockerSocketTarget = "/var/run/docker.sock"
	PodmanSocketTarget = "/run/podman/podman.sock"
)

// Target はコンテナの中のソケットの場所。
func (d *DoodResult) Target() string {
	switch d.Kind {
	case Nerdctl:
		return d.Socket
	case Podman:
		return PodmanSocketTarget
	}
	return DockerSocketTarget
}

// Args は作成の引数に足す DooD の引数（POL-0307・POL-0308）。
func (d *DoodResult) Args() []string {
	if d.Kind == Nerdctl {
		return d.nerdctlArgs()
	}
	target := d.Target()
	args := []string{"-v", d.Socket + ":" + target, "-e", "DOCKER_HOST=unix://" + target}
	if d.Kind == Podman {
		args = append(args, "-e", "CONTAINER_HOST=unix://"+target)
	}
	if d.GID >= 0 {
		args = append(args, "--group-add", strconv.Itoa(d.GID))
	}
	return append(args, "--security-opt", "label=disable")
}

// NeedsSocketGroup は、ソケットを開くために補助グループが要るかを返す（POL-0307）。
func NeedsSocketGroup(t EngineTraits) bool {
	if t.RunsAsRoot {
		return false
	}
	return !(t.Kind == Podman && t.Rootless)
}

// PodmanSocketArgs は podman の API のソケットの場所を調べる info の引数。
func PodmanSocketArgs() []string {
	return []string{"info", "--format", "{{.Host.RemoteSocket.Path}}\t{{.Host.RemoteSocket.Exists}}"}
}

// PodmanSocket は PodmanSocketArgs の出力からソケットを決める（REQ-0009-03 の (2)〜(5)）。
func PodmanSocket(out string, rootless bool) (string, error) {
	p, exists, _ := strings.Cut(strings.TrimSpace(out), "\t")
	p = strings.TrimPrefix(p, "unix://")
	if p == "" {
		return "", errors.New("podman の API のソケットの場所が分かりません")
	}
	if exists != "true" {
		enable := "systemctl --user enable --now podman.socket"
		if !rootless {
			enable = "sudo systemctl enable --now podman.socket"
		}
		return "", fmt.Errorf("podman の API のソケット（%s）がありません。%s で有効にしてください", p, enable)
	}
	return p, nil
}

// PodmanSocketError は info が失敗したときのエラー（REQ-0009-03 の (1)）。
func PodmanSocketError(err error) error {
	return fmt.Errorf("podman の API のソケットの場所を調べられません: %w", err)
}

// DockerContextArgs は docker の今のつなぎ先を調べる context inspect の引数。
func DockerContextArgs() []string {
	return []string{"context", "inspect", "--format", "{{.Endpoints.docker.Host}}"}
}

// DockerSocketFrom は koya が動く OS とつなぎ先から、マウント元のソケットを決める（REQ-0009-04 の (2)〜(5)）。
func DockerSocketFrom(goos, host string) (string, error) {
	if goos != "linux" || host == "" {
		return DockerSocketTarget, nil
	}
	p, ok := strings.CutPrefix(host, "unix://")
	if !ok {
		return "", fmt.Errorf("--dood はソケットでつなぐデーモンでだけ使えます（今のつなぎ先: %s）", host)
	}
	if strings.Contains(p, "/.docker/desktop/") {
		return DockerSocketTarget, nil
	}
	return p, nil
}

// SocketGIDArgs はソケットの所有グループを調べる使い捨てのコンテナの run の引数（POL-0307）。
func SocketGIDArgs(socket, image string) []string {
	return []string{"run", "--rm", "--security-opt", "label=disable",
		"-v", socket + ":/koya-probe.sock", "--entrypoint", "stat",
		image, "-c", "%g", "/koya-probe.sock"}
}

// SocketGID は SocketGIDArgs の結果から GID を決める（REQ-0009-05）。調べられなければ GID は -1 で警告を返す。
func SocketGID(socket, out string, runErr error) (gid int, warning string) {
	n, convErr := strconv.Atoi(strings.TrimSpace(out))
	if runErr != nil || convErr != nil {
		reason := runErr
		if reason == nil {
			reason = convErr
		}
		return -1, fmt.Sprintf("ソケット %s の所有グループを調べられませんでした（%v）。コンテナ内では sudo が必要になるかもしれません", socket, reason)
	}
	return n, ""
}

// DoodCheckCommand は、作った後にコンテナの中に要るコマンドがあるかを確かめる exec の引数（POL-0307・POL-0308）。
func (d *DoodResult) DoodCheckCommand(name ContainerName) []string {
	script := "command -v docker || command -v podman || command -v podman-remote"
	if d.Kind == Nerdctl {
		script = "command -v iptables"
	}
	return []string{"exec", string(name), "sh", "-c", script}
}

// Package は、要るコマンドが無いときに案内するパッケージ（POL-0307・POL-0308）。
func (d *DoodResult) Package() string {
	switch d.Kind {
	case Nerdctl:
		return "iptables-nft"
	case Podman:
		return "podman-remote"
	}
	return "docker-cli"
}

// --- nerdctl（POL-0308） ---

// nerdctlFifoDir は containerd のクライアントが FIFO を作る場所の親。
const nerdctlFifoDir = "/run/containerd"

// NerdctlWrapperPath は、コンテナの中で nerdctl として呼ぶスクリプトの置き場所。
const NerdctlWrapperPath = "/usr/local/bin/nerdctl"

// ErrRootlessNerdctl は rootless の nerdctl で --dood を使うときのエラー。
var ErrRootlessNerdctl = errors.New("--dood は rootless の nerdctl では使えません")

// nerdctlHelpFlag は --help の行から、長い名前と既定値を取り出す。
var nerdctlHelpFlag = regexp.MustCompile(`^\s+(?:-\S+, )?--([a-z-]+) \S+ .*\(default "([^"]*)"\)\s*$`)

// NerdctlDefaults は nerdctl --help の出力から、フラグの既定値を取り出す（REQ-0009-07 の (3)）。同じ名前は最初の行の値を使う。
func NerdctlDefaults(help string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(strings.ReplaceAll(help, "\r\n", "\n"), "\n") {
		if g := nerdctlHelpFlag.FindStringSubmatch(l); g != nil {
			if _, ok := m[g[1]]; !ok {
				m[g[1]] = g[2]
			}
		}
	}
	return m
}

// NerdctlSocket は既定値を確かめ、ソケットを決める（REQ-0009-07 の (4)・(5)）。
func NerdctlSocket(d map[string]string) (string, error) {
	for _, k := range []string{"address", "namespace", "snapshotter", "data-root", "cni-path", "cni-netconfpath"} {
		if d[k] == "" {
			return "", fmt.Errorf("nerdctl の --%s の値が分かりません（nerdctl --help に既定値がありません）", k)
		}
	}
	addr := strings.TrimPrefix(d["address"], "unix://")
	if !strings.HasPrefix(addr, "/") {
		return "", fmt.Errorf("--dood はソケットでつなぐ containerd でだけ使えます（今のつなぎ先: %s）", d["address"])
	}
	return addr, nil
}

// NerdctlPluginsArgs は containerd のプラグインの情報を調べる info の引数。
func NerdctlPluginsArgs() []string {
	return []string{"info", "--mode", "native", "--format", "{{json .Daemon.Plugins}}"}
}

// NerdctlProbeArgs は nerdctl 本体の場所を調べるコンテナを作る create の引数（起動しない）。
func NerdctlProbeArgs(image string) []string {
	return []string{"create", "--net", "none", "--entrypoint", "true", image}
}

// NerdctlProbeID は create の出力からコンテナの ID（空白で分けた最後の語）を取る。無ければ ok=false。
func NerdctlProbeID(out string) (string, bool) {
	f := strings.Fields(out)
	if len(f) == 0 {
		return "", false
	}
	return f[len(f)-1], true
}

// NerdctlHooksArgs はコンテナのフックの設定を読む inspect の引数。
func NerdctlHooksArgs(id string) []string {
	return []string{"inspect", "--mode", "native", "--format", "{{json .Spec.hooks}}", id}
}

// NerdctlPathPrefix はマウント元の前に付けるもの（koya が Windows で動くときは /）。
func NerdctlPathPrefix(goos string) string {
	if goos == "windows" {
		return "/"
	}
	return ""
}

// nerdctlArgs は nerdctl の DooD の引数（REQ-0009-10）。
func (d *DoodResult) nerdctlArgs() []string {
	n := d.Nerdctl
	if n == nil {
		return nil
	}
	mounts := []struct {
		path string
		ro   bool
	}{
		{path.Dir(d.Socket), false},
		{nerdctlFifoDir, false},
		{n.SnapshotRoot, false},
		{n.DataRoot, false},
		{n.CNINetconf, false},
		{n.CNIPath, true},
		{n.Binary, true},
	}
	var args []string
	seen := map[string]bool{}
	for _, m := range mounts {
		if m.path == "" || seen[m.path] {
			continue
		}
		seen[m.path] = true
		v := n.PathPrefix + m.path + ":" + m.path
		if m.ro {
			v += ":ro"
		}
		args = append(args, "-v", v)
	}
	args = append(args, "--privileged")
	for _, e := range d.nerdctlEnv() {
		args = append(args, "-e", e)
	}
	return args
}

func (d *DoodResult) nerdctlEnv() []string {
	n := d.Nerdctl
	return []string{
		"CONTAINERD_ADDRESS=" + d.Socket,
		"CONTAINERD_NAMESPACE=" + n.Namespace,
		"CONTAINERD_SNAPSHOTTER=" + n.Snapshotter,
		"CNI_PATH=" + n.CNIPath,
		"NETCONFPATH=" + n.CNINetconf,
	}
}

// NerdctlWrapper はコンテナの中で nerdctl として呼ぶスクリプトの中身（REQ-0009-11）。
func (d *DoodResult) NerdctlWrapper() string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# koya --dood: ホストの containerd を、ランタイムが動くマシンの nerdctl で使う\n")
	b.WriteString(`[ "$(id -u)" = 0 ] || exec sudo "$0" "$@"` + "\n")
	for _, e := range d.nerdctlEnv() {
		k, v, _ := strings.Cut(e, "=")
		b.WriteString("export " + k + "=" + shellQuote(v) + "\n")
	}
	b.WriteString("exec " + shellQuote(d.Nerdctl.Binary) + " --data-root=" + shellQuote(d.Nerdctl.DataRoot) + ` "$@"` + "\n")
	return b.String()
}

// NerdctlWrapperArgs は、スクリプトを置く exec の引数。置かなくてよい（本体がちょうど置き場所にある・nerdctl でない）ときは nil。
func (d *DoodResult) NerdctlWrapperArgs(name ContainerName) []string {
	if d.Kind != Nerdctl || d.Nerdctl == nil || d.Nerdctl.Binary == NerdctlWrapperPath {
		return nil
	}
	const script = `mkdir -p "$(dirname "$2")" && printf '%s' "$1" > "$2" && chmod 0755 "$2"`
	return []string{"exec", "-u", "0", string(name), "sh", "-c", script, "koya-nerdctl", d.NerdctlWrapper(), NerdctlWrapperPath}
}

// shellQuote は sh の単一引用符で囲む。
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
