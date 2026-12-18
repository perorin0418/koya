//go:build !windows

package application

import (
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
)

// AC-0007-31（隔離環境の分）: Windows コンテナ用のエンジンで止めるときの引数と、「停止しました」の表示。
func TestAC_0007_31_StopWindowsEngine(t *testing.T) {
	h := newHarness(t)
	e, fe := winEngine()
	fe.handle = func(args []string) (reply, bool) {
		switch args[0] {
		case "ps":
			return reply{out: "c1\n"}, true
		case "container":
			return reply{out: strings.Join([]string{"/koya-base-myapp-0123abcd", "base", h.wd, "running", "h", ""}, "\t") + "\n"}, true
		}
		return reply{}, true
	}
	h.svc.AttachWindowsEngine = func() (*engapp.Engine, error) { return e, nil }
	err := h.svc.Stop(TargetOptions{Win: true})
	logActual(t, "エラー", err)
	if err != nil {
		t.Fatal(err)
	}
	stops := fe.find("-H", "npipe:////./pipe/koya_docker", "stop")
	logActual(t, "エンジンに渡した引数", fe.joined())
	if len(stops) != 1 || strings.Join(stops[0], " ") != "-H npipe:////./pipe/koya_docker stop -t 2 koya-base-myapp-0123abcd" {
		t.Errorf("%q", fe.joined())
	}
	logActual(t, "標準エラー", h.stderr.String())
	if h.stderr.String() != "停止しました: base (koya-base-myapp-0123abcd)\n" {
		t.Errorf("%q", h.stderr.String())
	}
}

// AC-0010-04（隔離環境の分）: podman・nerdctl では、名前解決とパスワードの読み取りより前にエラーにする（コンテナの有無によらない）。
func TestAC_0010_04_UncEngineCheckedFirst(t *testing.T) {
	podmanErr := "ネットワーク上のパス（\\\\server\\share）は docker でだけ使えます（今のランタイム: podman。KOYA_RUNTIME=docker で切り替えられます）"
	for _, existing := range []bool{false, true} {
		h := newUncHarness(t, `\\fs01\share\proj`)
		h.kind = engdomain.Podman
		if existing {
			h.existing("base", "running", h.hashOf("base"), "")
		}
		expectErr(t, h.run(noGPU(opts("base", "true"))), podmanErr)
		logActual(t, "名前解決したサーバー", h.lookups)
		logActual(t, "パスワードを読んだ回数", h.passwords)
		if len(h.lookups) != 0 || h.passwords != 0 {
			t.Errorf("既存 %v: 名前解決 %q・パスワード %d 回", existing, h.lookups, h.passwords)
		}
	}
	h := newUncHarness(t, `C:\work\proj`)
	h.kind = engdomain.Nerdctl
	o := noGPU(opts("base", "true"))
	o.Volumes = []string{`\\fs01\share:/s`}
	expectErr(t, h.run(o), strings.Replace(podmanErr, "podman", "nerdctl", 1))
	logActual(t, "名前解決したサーバー", h.lookups)
	logActual(t, "パスワードを読んだ回数", h.passwords)
	if len(h.lookups) != 0 || h.passwords != 0 {
		t.Errorf("nerdctl: 名前解決 %q・パスワード %d 回", h.lookups, h.passwords)
	}
}
