package container

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	goruntime "runtime"
	"strings"

	"github.com/perorin0418/koya/internal/profile"
	"github.com/perorin0418/koya/internal/runtime"
)

// nerdctlFifoDir は containerd のクライアントが FIFO を作る場所の親（既定の /run/containerd/fifo）。
const nerdctlFifoDir = "/run/containerd"

// NerdctlWrapperPath は、コンテナの中で nerdctl として呼ぶスクリプトの置き場所。
const NerdctlWrapperPath = "/usr/local/bin/nerdctl"

// detectNerdctl は、コンテナの中から nerdctl でホストの containerd を使うために渡すものを調べる。
//   - アドレス・名前空間などは、ランタイムが動くマシンの nerdctl の --help の既定値から取る
//     （環境変数・nerdctl.toml を反映した値が出る。Rancher Desktop は環境変数でアドレスを決めている）
//   - スナップショットの置き場所は、containerd のプラグインの情報（info --mode native）から取る
//   - nerdctl 本体のパスは、使い捨てのコンテナを作って OCI のフックのパスを見る
//     （Rancher Desktop の nerdctl はスクリプトで、本体は別の場所にある）
func detectNerdctl(rt *runtime.Runtime, prof string) (*HostRuntime, error) {
	if rt.Rootless {
		// rootless の containerd のソケットは rootlesskit の名前空間の中にあり、外のコンテナからは入れない
		return nil, errors.New("--dood は rootless の nerdctl では使えません")
	}
	help, err := rt.Output("--help")
	if err != nil {
		return nil, fmt.Errorf("nerdctl の設定を調べられません: %w", err)
	}
	d := nerdctlDefaults(help)
	for _, k := range []string{"address", "namespace", "snapshotter", "data-root", "cni-path", "cni-netconfpath"} {
		if d[k] == "" {
			return nil, fmt.Errorf("nerdctl の --%s の値が分かりません（nerdctl --help に既定値がありません）", k)
		}
	}
	addr := strings.TrimPrefix(d["address"], "unix://")
	if !strings.HasPrefix(addr, "/") {
		return nil, fmt.Errorf("--dood はソケットでつなぐ containerd でだけ使えます（今のつなぎ先: %s）", d["address"])
	}
	plugins, err := rt.Output("info", "--mode", "native", "--format", "{{json .Daemon.Plugins}}")
	if err != nil {
		return nil, fmt.Errorf("containerd のプラグインの情報を調べられません: %w", err)
	}
	snapRoot, err := snapshotterRoot(plugins, d["snapshotter"])
	if err != nil {
		return nil, err
	}
	bin, err := nerdctlBinary(rt, prof)
	if err != nil {
		return nil, err
	}
	prefix := ""
	if goruntime.GOOS == "windows" {
		prefix = "/"
	}
	return &HostRuntime{Kind: "nerdctl", Socket: addr, GID: -1, Nerdctl: &NerdctlHost{
		Namespace:    d["namespace"],
		Snapshotter:  d["snapshotter"],
		SnapshotRoot: snapRoot,
		DataRoot:     d["data-root"],
		CNIPath:      d["cni-path"],
		CNINetconf:   d["cni-netconfpath"],
		Binary:       bin,
		PathPrefix:   prefix,
	}}, nil
}

// nerdctlHelpFlag は --help の行（例: `      --cni-path string   ... (default "/usr/libexec/cni")`）から、長い名前と既定値を取り出す。
var nerdctlHelpFlag = regexp.MustCompile(`^\s+(?:-\S+, )?--([a-z-]+) \S+ .*\(default "([^"]*)"\)\s*$`)

// nerdctlDefaults は nerdctl --help の出力から、グローバルなフラグの既定値を取り出す。
func nerdctlDefaults(help string) map[string]string {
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

// snapshotterRoot は containerd のプラグインの情報（JSON）から、スナップショッターのデータの置き場所を返す。
func snapshotterRoot(pluginsJSON, snapshotter string) (string, error) {
	type plugin struct {
		Type    string            `json:"type"`
		ID      string            `json:"id"`
		Exports map[string]string `json:"exports"`
	}
	var wrapped struct {
		Plugins []plugin `json:"plugins"`
	}
	var list []plugin
	data := []byte(strings.TrimSpace(pluginsJSON))
	if err := json.Unmarshal(data, &wrapped); err == nil && wrapped.Plugins != nil {
		list = wrapped.Plugins
	} else if err := json.Unmarshal(data, &list); err != nil {
		return "", fmt.Errorf("containerd のプラグインの情報を読めません: %w", err)
	}
	for _, p := range list {
		if p.Type == "io.containerd.snapshotter.v1" && p.ID == snapshotter && p.Exports["root"] != "" {
			return p.Exports["root"], nil
		}
	}
	return "", fmt.Errorf("containerd のスナップショッター %s のデータの置き場所が分かりません", snapshotter)
}

// nerdctlBinary は、ランタイムが動くマシンの nerdctl 本体のパスを返す。
// 使い捨てのコンテナを作り（起動はしない）、nerdctl がフックとして登録した自分自身のパスを見る。
func nerdctlBinary(rt *runtime.Runtime, prof string) (string, error) {
	out, err := rt.Output("create", "--net", "none", "--entrypoint", "true", profile.ImageName(prof))
	if err != nil {
		return "", fmt.Errorf("nerdctl の本体の場所を調べるコンテナを作れません: %w", err)
	}
	lines := strings.Fields(out)
	if len(lines) == 0 {
		return "", errors.New("nerdctl の本体の場所を調べるコンテナの ID が分かりません")
	}
	id := lines[len(lines)-1]
	defer func() { _ = rt.Quiet("rm", "-f", id) }()
	hooks, err := rt.Output("inspect", "--mode", "native", "--format", "{{json .Spec.hooks}}", id)
	if err != nil {
		return "", fmt.Errorf("nerdctl の本体の場所を調べられません: %w", err)
	}
	return hookPath(hooks)
}

// hookPath は OCI のフックの設定（JSON）から、createRuntime のフックの実行ファイルのパスを返す。
func hookPath(hooksJSON string) (string, error) {
	var hooks map[string][]struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(hooksJSON)), &hooks); err != nil {
		return "", fmt.Errorf("コンテナのフックの設定を読めません: %w", err)
	}
	for _, h := range hooks["createRuntime"] {
		if strings.HasPrefix(h.Path, "/") {
			return h.Path, nil
		}
	}
	return "", errors.New("nerdctl の本体の場所が分かりません（コンテナに nerdctl のフックがありません）")
}

// nerdctlArgs は、ホストの containerd をコンテナの中の nerdctl から使うための引数を返す。
// スナップショットをクライアントの側でマウントするので、特権で動かす（ソケットに触れる時点でホストの root と同じことができる）。
func nerdctlArgs(h *HostRuntime) []string {
	n := h.Nerdctl
	if n == nil {
		return nil
	}
	mounts := []struct {
		path string
		ro   bool
	}{
		{path.Dir(h.Socket), false},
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
	for _, e := range nerdctlEnv(h) {
		args = append(args, "-e", e)
	}
	return args
}

// nerdctlEnv は、コンテナの中の nerdctl がホストと同じ containerd・設定を使うための環境変数。
// フックはこの環境変数を受け継いで、ランタイムが動くマシンで動く。
func nerdctlEnv(h *HostRuntime) []string {
	n := h.Nerdctl
	return []string{
		"CONTAINERD_ADDRESS=" + h.Socket,
		"CONTAINERD_NAMESPACE=" + n.Namespace,
		"CONTAINERD_SNAPSHOTTER=" + n.Snapshotter,
		"CNI_PATH=" + n.CNIPath,
		"NETCONFPATH=" + n.CNINetconf,
	}
}

// nerdctlWrapper は、コンテナの中で nerdctl として呼ぶスクリプトを返す。
// ソケットとデータは root のものなので、root でなければ sudo で root になる（sudo は環境変数を消すので、スクリプトの中で設定し直す）。
// データの置き場所には環境変数がないので、--data-root で渡す（フックにも引き継がれる）。
func nerdctlWrapper(h *HostRuntime) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# koya --dood: ホストの containerd を、ランタイムが動くマシンの nerdctl で使う\n")
	b.WriteString(`[ "$(id -u)" = 0 ] || exec sudo "$0" "$@"` + "\n")
	for _, e := range nerdctlEnv(h) {
		k, v, _ := strings.Cut(e, "=")
		b.WriteString("export " + k + "=" + shellQuote(v) + "\n")
	}
	b.WriteString("exec " + shellQuote(h.Nerdctl.Binary) + " --data-root=" + shellQuote(h.Nerdctl.DataRoot) + ` "$@"` + "\n")
	return b.String()
}

// shellQuote は sh の単一引用符で囲む。
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// setupNerdctl は、--dood（nerdctl）で作ったコンテナに nerdctl のスクリプトを置く。
// ランタイムが動くマシンの nerdctl 本体がスクリプトと同じ場所にあるときは、本体をそのまま使う（root で動かす前提）。
func setupNerdctl(rt *runtime.Runtime, name string, h *HostRuntime) error {
	if h == nil || h.Kind != "nerdctl" || h.Nerdctl == nil || h.Nerdctl.Binary == NerdctlWrapperPath {
		return nil
	}
	const script = `mkdir -p "$(dirname "$2")" && printf '%s' "$1" > "$2" && chmod 0755 "$2"`
	if err := rt.Quiet("exec", "-u", "0", name, "sh", "-c", script, "koya-nerdctl", nerdctlWrapper(h), NerdctlWrapperPath); err != nil {
		return fmt.Errorf("コンテナに nerdctl のスクリプトを置けませんでした: %w", err)
	}
	return nil
}
