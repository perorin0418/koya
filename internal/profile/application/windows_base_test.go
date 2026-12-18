package application

import (
	"strings"
	"testing"

	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/profile/domain"
)

// AC-0011-09: ベースイメージ ltsc2022・process から、Windows コンテナ用のビルドの引数・オプションと、コンテナの作り方の分離方式を作る。
func TestAC_0011_09_WindowsSettingsFromBase(t *testing.T) {
	base := domain.WindowsBase{Tag: "ltsc2022", Isolation: "process"}
	s := domain.WindowsSettings(base)
	t.Logf("実際: ビルドの引数=%s 分離方式=%s", actualQ(s.BuildArgs), actualQ(s.Isolation))
	if strings.Join(s.BuildArgs, " ") != "BASE_TAG=ltsc2022" || s.Isolation != "process" {
		t.Fatalf("%+v", s)
	}
	p := domain.NewProfile("base", domain.Builtin, "", map[string][]byte{"Dockerfile": []byte("ARG BASE_TAG\nFROM mcr.microsoft.com/windows/server:${BASE_TAG}\n")}, false)
	b := toEngineBuildSpec(domain.ProfileImage{Profile: "base", Hash: "h"}.BuildSpec(p, s, false))
	args := strings.Join(b.Args("DIR"), " ")
	t.Logf("実際: エンジンに渡したビルドの引数=%s", actualQ(args))
	if !strings.HasSuffix(args, " --build-arg BASE_TAG=ltsc2022 --isolation process DIR") {
		t.Errorf("build %s", args)
	}
	spec := engdomain.ContainerSpec{Name: "c", Target: engdomain.WindowsTarget, Isolation: base.Isolation, ContainerWorkDir: `C:\w`}
	created := strings.Join(engdomain.WindowsCreateArgs(spec), " ")
	t.Logf("実際: エンジンに渡したコンテナの作成の引数=%s", actualQ(created))
	if got := created; !strings.Contains(got, " --isolation process") {
		t.Errorf("作成 %s", got)
	}
}
