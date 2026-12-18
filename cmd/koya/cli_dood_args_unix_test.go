//go:build !windows

package main

// AC-0009-23（REQ-0009-06）：DooD で作成の引数に足すソケット・環境変数・補助グループ・ラベルの並び。

import (
	"os"
	"strings"
	"testing"
)

// AC-0009-23: (a) docker と (b) rootful の podman で、作成の run のイメージの名前のすぐ左の並び。
func TestAC_0009_23_DoodCreateArgs(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("UID 0 でない利用者で動かす")
	}
	const image = "localhost/koya/base:latest"

	// (a) AC-0009-08 と同じ偽の docker（所有グループを調べる run に 988 を返す）。
	c := dockerCLI(t, rule{`"context inspect"*`, "echo " + ctxSock + "; exit 0"}, rule{`"` + probe + `"`, "echo 988; exit 0"})
	r := c.run("run", "--dood", "--no-gpu", "base", "--", "true")
	t.Logf("実際: (a) 終了コード=%d", r.code)
	got := leftOfImage(createRun(c.calls("docker")), image, 8)
	t.Logf("実際: (a) イメージの名前のすぐ左=%s", actualQ(got))
	if want := "-v /run/user/1000/docker.sock:/var/run/docker.sock -e DOCKER_HOST=unix:///var/run/docker.sock --group-add 988 --security-opt label=disable"; got != want {
		t.Errorf("(a) 作成の run %q\nほしいのは %q", got, want)
	}
	if strings.Contains(strings.Join(createRun(c.calls("docker")), " "), "CONTAINER_HOST") {
		t.Error("(a) CONTAINER_HOST があります")
	}

	// (b) rootful の偽の podman（所有グループを調べる run に 0 を返す）。
	c = newCLI(t)
	podmanProbe := "run --rm --security-opt label=disable -v /run/user/1000/podman/podman.sock:/koya-probe.sock --entrypoint stat " + image + " -c %g /koya-probe.sock"
	c.fake("podman",
		rule{`"info --format {{.Host.RemoteSocket.Path}}	{{.Host.RemoteSocket.Exists}}"`, "printf 'unix:///run/user/1000/podman/podman.sock\\ttrue\\n'; exit 0"},
		rule{`"` + podmanProbe + `"`, "echo 0; exit 0"})
	c.built("podman", "base")
	c.env["KOYA_RUNTIME"] = "podman"
	r = c.run("run", "--dood", "--no-gpu", "base", "--", "true")
	t.Logf("実際: (b) 終了コード=%d", r.code)
	got = leftOfImage(createRun(c.calls("podman")), image, 10)
	t.Logf("実際: (b) イメージの名前のすぐ左=%s", actualQ(got))
	if want := "-v /run/user/1000/podman/podman.sock:/run/podman/podman.sock -e DOCKER_HOST=unix:///run/podman/podman.sock -e CONTAINER_HOST=unix:///run/podman/podman.sock --group-add 0 --security-opt label=disable"; got != want {
		t.Errorf("(b) 作成の run %q\nほしいのは %q\n標準エラー %q", got, want, r.stderr)
	}
}
