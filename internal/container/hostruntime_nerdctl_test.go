package container

import (
	"reflect"
	"strings"
	"testing"

	"github.com/perorin0418/koya/internal/runtime"
)

// Rancher Desktop（Windows、containerd）の nerdctl --help の抜粋
const rancherHelp = "Flags:\r\n" +
	"  -H, --H string                 Alias of --address (default \"/run/k3s/containerd/containerd.sock\")\r\n" +
	"      --address string           containerd address, optionally with \"unix://\" prefix [$CONTAINERD_ADDRESS] (default \"/run/k3s/containerd/containerd.sock\")\r\n" +
	"      --cni-netconfpath string   cni config directory [$NETCONFPATH] (default \"/etc/cni/net.d\")\r\n" +
	"      --cni-path string          cni plugins binary directory [$CNI_PATH] (default \"/usr/libexec/cni\")\r\n" +
	"      --data-root string         Root directory of persistent nerdctl state (managed by nerdctl, not by containerd) (default \"/var/lib/nerdctl\")\r\n" +
	"      --debug                    debug mode\r\n" +
	"      --hosts-dir strings        A directory that contains <HOST:PORT>/hosts.toml (default [/etc/containerd/certs.d,/etc/docker/certs.d])\r\n" +
	"  -n, --n string                 Alias of --namespace (default \"default\")\r\n" +
	"      --namespace string         containerd namespace, such as \"moby\" for Docker, \"k8s.io\" for Kubernetes [$CONTAINERD_NAMESPACE] (default \"default\")\r\n" +
	"      --snapshotter string       containerd snapshotter [$CONTAINERD_SNAPSHOTTER] (default \"overlayfs\")\r\n"

func TestNerdctlDefaults(t *testing.T) {
	got := nerdctlDefaults(rancherHelp)
	want := map[string]string{
		"address":         "/run/k3s/containerd/containerd.sock",
		"cni-netconfpath": "/etc/cni/net.d",
		"cni-path":        "/usr/libexec/cni",
		"data-root":       "/var/lib/nerdctl",
		"n":               "default",
		"namespace":       "default",
		"snapshotter":     "overlayfs",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestSnapshotterRoot(t *testing.T) {
	js := `{"plugins":[{"type":"io.containerd.content.v1","id":"content","exports":{"root":"/c"}},` +
		`{"type":"io.containerd.snapshotter.v1","id":"btrfs","exports":{"root":"/s/btrfs"}},` +
		`{"type":"io.containerd.snapshotter.v1","id":"overlayfs","exports":{"root":"/s/overlayfs"}}]}`
	if got, err := snapshotterRoot(js, "overlayfs"); err != nil || got != "/s/overlayfs" {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err := snapshotterRoot(`[{"type":"io.containerd.snapshotter.v1","id":"native","exports":{"root":"/n"}}]`, "native"); err != nil || got != "/n" {
		t.Errorf("array form: got %q, %v", got, err)
	}
	if _, err := snapshotterRoot(js, "zfs"); err == nil {
		t.Error("unknown snapshotter must be an error")
	}
}

func TestHookPath(t *testing.T) {
	js := `{"createRuntime":[{"path":"/usr/local/libexec/nerdctl/nerdctl","args":["/usr/local/libexec/nerdctl/nerdctl","internal","oci-hook","createRuntime"]}],` +
		`"postStop":[{"path":"/usr/local/libexec/nerdctl/nerdctl"}]}`
	if got, err := hookPath(js); err != nil || got != "/usr/local/libexec/nerdctl/nerdctl" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := hookPath(`{}`); err == nil {
		t.Error("no hook must be an error")
	}
	if _, err := hookPath(`null`); err == nil {
		t.Error("null must be an error")
	}
}

func rancherHost(prefix string) *HostRuntime {
	return &HostRuntime{Kind: "nerdctl", Socket: "/run/k3s/containerd/containerd.sock", GID: -1, Nerdctl: &NerdctlHost{
		Namespace:    "default",
		Snapshotter:  "overlayfs",
		SnapshotRoot: "/var/lib/rancher/k3s/agent/containerd/io.containerd.snapshotter.v1.overlayfs",
		DataRoot:     "/var/lib/nerdctl",
		CNIPath:      "/usr/libexec/cni",
		CNINetconf:   "/etc/cni/net.d",
		Binary:       "/usr/local/libexec/nerdctl/nerdctl",
		PathPrefix:   prefix,
	}}
}

func TestNerdctlArgs(t *testing.T) {
	want := []string{
		"-v", "//run/k3s/containerd:/run/k3s/containerd",
		"-v", "//run/containerd:/run/containerd",
		"-v", "//var/lib/rancher/k3s/agent/containerd/io.containerd.snapshotter.v1.overlayfs:/var/lib/rancher/k3s/agent/containerd/io.containerd.snapshotter.v1.overlayfs",
		"-v", "//var/lib/nerdctl:/var/lib/nerdctl",
		"-v", "//etc/cni/net.d:/etc/cni/net.d",
		"-v", "//usr/libexec/cni:/usr/libexec/cni:ro",
		"-v", "//usr/local/libexec/nerdctl/nerdctl:/usr/local/libexec/nerdctl/nerdctl:ro",
		"--privileged",
		"-e", "CONTAINERD_ADDRESS=/run/k3s/containerd/containerd.sock",
		"-e", "CONTAINERD_NAMESPACE=default",
		"-e", "CONTAINERD_SNAPSHOTTER=overlayfs",
		"-e", "CNI_PATH=/usr/libexec/cni",
		"-e", "NETCONFPATH=/etc/cni/net.d",
	}
	if got := hostRuntimeArgs(rancherHost("/")); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	// Linux の containerd: ソケットの置き場所と FIFO の置き場所が同じなら 1 回だけマウントする
	h := rancherHost("")
	h.Socket = "/run/containerd/containerd.sock"
	got := strings.Join(hostRuntimeArgs(h), " ")
	if strings.Count(got, "/run/containerd:/run/containerd") != 1 || strings.Contains(got, "//") {
		t.Errorf("got %v", got)
	}
	if h.Target() != "/run/containerd/containerd.sock" {
		t.Errorf("target: %q", h.Target())
	}
}

func TestNerdctlWrapper(t *testing.T) {
	got := nerdctlWrapper(rancherHost("/"))
	for _, s := range []string{
		"#!/bin/sh\n",
		`[ "$(id -u)" = 0 ] || exec sudo "$0" "$@"`,
		"export CONTAINERD_ADDRESS='/run/k3s/containerd/containerd.sock'\n",
		"export NETCONFPATH='/etc/cni/net.d'\n",
		`exec '/usr/local/libexec/nerdctl/nerdctl' --data-root='/var/lib/nerdctl' "$@"`,
	} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in\n%s", s, got)
		}
	}
	if shellQuote("a'b") != `'a'\''b'` {
		t.Errorf("quote: %s", shellQuote("a'b"))
	}
}

func TestRunArgsHostRuntimeNerdctl(t *testing.T) {
	rt := &runtime.Runtime{Kind: "nerdctl"}
	s := Spec{Profile: "base", Workdir: "/w", User: User{Name: "u", UID: 1000, GID: 1000, Home: "/home/u"},
		Opts: Options{HostRT: true}, HostRT: rancherHost("")}
	got := strings.Join(RunArgs(rt, s), " ")
	if !strings.Contains(got, "--privileged") || strings.Contains(got, "label=disable") || strings.Contains(got, "DOCKER_HOST") {
		t.Errorf("got %v", got)
	}
}
