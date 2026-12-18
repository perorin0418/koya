//go:build linux

package application

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/perorin0418/koya/internal/environment/domain"
)

// AC-0004-47：ユーザーの登録のスクリプトを、本物の podman のコンテナの中で動かす統合の検査。
// CI（環境変数 CI がある）では podman が無ければ失敗にする。手元で podman が無いときだけ飛ばす。
func TestAC_0004_47_UserSetupScriptInPodman(t *testing.T) {
	podman, err := exec.LookPath("podman")
	logActual(t, "podman を探したエラー", err)
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("podman がありません（CI では必ず入れる）")
		}
		t.Skip("podman がありません")
	}
	const image = "docker.io/library/ubuntu:24.04"
	run := func(uid string) string {
		t.Helper()
		probe := `mkdir -p /etc/sudoers.d
sh -c "$1" koya-setup me ` + uid + ` ` + uid + ` /home/me; echo "EXIT=$?"
echo "--passwd"; cat /etc/passwd
echo "--sudoers"; if [ -f /etc/sudoers.d/koya-user ]; then stat -c %a /etc/sudoers.d/koya-user; cat /etc/sudoers.d/koya-user; else echo none; fi
echo "--home"; stat -c %u:%g /home/me`
		out, err := exec.Command(podman, "run", "--rm", image, "sh", "-c", probe, "_", domain.UserSetupScript).CombinedOutput()
		logActual(t, "podman の終了", err)
		logActual(t, "podman の出力", string(out))
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}
	sections := func(out string) map[string][]string {
		m := map[string][]string{}
		key := "head"
		for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if strings.HasPrefix(l, "--") {
				key = l[2:]
				continue
			}
			m[key] = append(m[key], l)
		}
		return m
	}
	s := sections(run("1000"))
	shell := "/bin/bash"
	logActual(t, "スクリプトの終了", s["head"])
	if s["head"][len(s["head"])-1] != "EXIT=0" {
		t.Fatal(s)
	}
	passwd := s["passwd"]
	logActual(t, "/etc/passwd", passwd)
	for _, l := range passwd {
		if strings.HasPrefix(l, "ubuntu:") {
			t.Fatal("ubuntu の行が残る", passwd)
		}
	}
	logActual(t, "sudoers", s["sudoers"])
	logActual(t, "ホームの持ち主", s["home"])
	if passwd[len(passwd)-1] != "me:x:1000:1000:me:/home/me:"+shell || strings.Join(s["sudoers"], "\n") != "440\nme ALL=(ALL) NOPASSWD:ALL" || s["home"][0] != "1000:1000" {
		t.Fatal(s)
	}
	s = sections(run("0"))
	passwd = s["passwd"]
	logActual(t, "スクリプトの終了", s["head"])
	logActual(t, "/etc/passwd", passwd)
	logActual(t, "sudoers", s["sudoers"])
	if s["head"][len(s["head"])-1] != "EXIT=0" || passwd[0] != "me:x:0:0:me:/home/me:"+shell || !strings.HasPrefix(passwd[1], "root:") || s["sudoers"][0] != "none" {
		t.Fatal(s)
	}
}
