//go:build !windows

package application

import (
	"testing"
)

// koya image rm のコンテナの部分の受入基準（FEAT-0003 の REQ-0003-17。environment の POL-0010）。

func imageRmHarness(t *testing.T) *harness {
	h := newHarness(t)
	h.onPrefix("image inspect localhost/koya/web:latest", reply{})
	return h
}

func TestAC_0003_37_ImageContainers(t *testing.T) {
	h := imageRmHarness(t)
	h.onPrefix("ps -a -q --filter label=koya.managed=true --filter label=koya.profile=web", reply{out: "c1\nc2\n"})
	h.onPrefix("container inspect", reply{out: "/koya-x\tweb\t/home/u/p2\trunning\th\t\n/koya-y\tweb\t/home/u/p1\texited\th\t\n"})
	expectErr(t, h.svc.RemoveImages(ImageRemoveOptions{Profiles: []string{"web"}}),
		"このイメージのコンテナがあります: web（/home/u/p1）, web（/home/u/p2）\nkoya rm で消すか、-f を付けてコンテナごと消してください")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("rm") || h.fe.has("rmi") {
		t.Fatal(h.fe.joined())
	}
	h.reset()
	err := h.svc.RemoveImages(ImageRemoveOptions{Profiles: []string{"web"}, Force: true})
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	j := h.fe.joined()
	eqs(t, j[len(j)-5:], []string{"rm -f koya-y", "volume ls -q --filter name=koya-y-unc", "rm -f koya-x", "volume ls -q --filter name=koya-x-unc", "rmi localhost/koya/web:latest"})
	eqv(t, h.stderr.String(), "コンテナを削除しました: web (/home/u/p1)\nコンテナを削除しました: web (/home/u/p2)\nイメージを削除しました: web\n")
}

func TestAC_0003_54_ListFailures(t *testing.T) {
	h := imageRmHarness(t)
	h.onPrefix("ps", reply{stderr: "boom", code: 1})
	expectErr(t, h.svc.RemoveImages(ImageRemoveOptions{Profiles: []string{"web"}, Force: true}), "podman ps: boom")
	h = imageRmHarness(t)
	h.onPrefix("ps", reply{out: "c1\n"})
	h.onPrefix("container inspect", reply{stderr: "boom", code: 1})
	expectErr(t, h.svc.RemoveImages(ImageRemoveOptions{Profiles: []string{"web"}, Force: true}), "podman container: boom")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("rm") || h.fe.has("rmi") {
		t.Fatal(h.fe.joined())
	}
}

func TestAC_0003_57_SameProfileTwice(t *testing.T) {
	h := imageRmHarness(t)
	h.onPrefix("ps -a -q --filter label=koya.managed=true --filter label=koya.profile=web", reply{out: "c1\n"})
	h.onPrefix("container inspect --format", reply{out: "/koya-web-w-0123abcd\tweb\t/w\texited\t\t\n"})
	expectErr(t, h.svc.RemoveImages(ImageRemoveOptions{Profiles: []string{"web", "web"}}),
		"このイメージのコンテナがあります: web（/w）, web（/w）\nkoya rm で消すか、-f を付けてコンテナごと消してください")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("rm") || h.fe.has("rmi") {
		t.Fatal(h.fe.joined())
	}
	h.reset()
	n := 0
	h.on(func(args []string) (reply, bool) {
		if args[0] == "rm" {
			n++
			if n >= 2 {
				return reply{stderr: "no such container", code: 1}, true
			}
		}
		return reply{}, false
	})
	expectErr(t, h.svc.RemoveImages(ImageRemoveOptions{Profiles: []string{"web", "web"}, Force: true}), "podman rm: no such container")
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if len(h.fe.find("rm", "-f", "koya-web-w-0123abcd")) != 2 || h.fe.has("rmi") {
		t.Fatal(h.fe.joined())
	}
	eqv(t, h.stderr.String(), "コンテナを削除しました: web (/w)\n")
}
