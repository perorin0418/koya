package presentation

import (
	"io"
	"os/exec"
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/profile/application"
)

// recorder は渡された引数を記録し、すべて成功する偽のエンジン。
type recorder struct{ calls [][]string }

func (r *recorder) record(args []string) { r.calls = append(r.calls, append([]string(nil), args...)) }

func (r *recorder) Output(args ...string) (string, error) { r.record(args); return "", nil }
func (r *recorder) Quiet(args ...string) error            { r.record(args); return nil }
func (r *recorder) Run(args ...string) error              { r.record(args); return nil }
func (r *recorder) Exec(args ...string) error             { r.record(args); return nil }
func (r *recorder) Command(args ...string) *exec.Cmd      { r.record(args); return exec.Command("true") }

// AC-0011-43-BUILD-ISOLATION: koya build --win で、決めた分離方式とタグがビルドまで変わらずに届く（FLOW-0007 の E2E-0021）。
func TestAC_0011_43_BuildIsolation(t *testing.T) {
	for _, c := range []struct {
		build          int
		tag, isolation string
	}{
		{20348, "ltsc2022", "process"},
		{19045, "ltsc2019", "hyperv"},
	} {
		r := &recorder{}
		cmds := &Commands{
			ConfigDir: t.TempDir(),
			Host:      application.Host{HostBuild: func() (int, error) { return c.build, nil }, Getenv: func(string) string { return "" }},
			EnsureWindowsEngine: func(base func() (engdomain.WindowsBase, error)) (*engapp.Engine, error) {
				b, err := base()
				t.Logf("実際: ビルド番号 %d で、エンジンに届いたタグ=%q、分離方式=%q", c.build, b.Tag, b.Isolation)
				if err != nil {
					return nil, err
				}
				return engapp.NewEngine(r, engdomain.Docker, false, true), nil
			},
			Stdout: io.Discard,
			Stderr: io.Discard,
		}
		if err := cmds.Build(true, false, []string{"base"}); err != nil {
			t.Fatal(err)
		}
		var builds []string
		for _, a := range r.calls {
			if a[0] == "build" {
				builds = append(builds, strings.Join(a, " "))
			}
		}
		t.Logf("実際: build の引数=%q", builds)
		if len(builds) != 1 || !strings.Contains(builds[0], " --isolation "+c.isolation+" ") || !strings.Contains(builds[0], " --build-arg BASE_TAG="+c.tag+" ") {
			t.Errorf("ビルド番号 %d: %q", c.build, builds)
		}
	}
}
