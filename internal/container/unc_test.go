package container

import (
	"reflect"
	"testing"

	"github.com/perorin0418/koya/internal/runtime"
)

func TestParseUNC(t *testing.T) {
	cases := []struct {
		in   string
		want UNC
		ok   bool
	}{
		{`\\srv\share\a\b`, UNC{"srv", "share", "a/b"}, true},
		{`\\srv\share\`, UNC{"srv", "share", ""}, true},
		{`\\srv\K60_業務系\K910_開発\ZZ 1、2`, UNC{"srv", "K60_業務系", "K910_開発/ZZ 1、2"}, true},
		{`\\?\UNC\srv\share\x`, UNC{"srv", "share", "x"}, true},
		{`//srv/share/x`, UNC{"srv", "share", "x"}, true},
		{`\\srv`, UNC{}, false},
		{`\\?\C:\src`, UNC{}, false},
		{`C:\src`, UNC{}, false},
		{`/home/me`, UNC{}, false},
	}
	for _, c := range cases {
		got, ok := ParseUNC(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("ParseUNC(%q) = %+v, %v; want %+v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestUNCIsWSL(t *testing.T) {
	for in, want := range map[string]bool{`\\wsl$\Ubuntu\home`: true, `\\WSL.localhost\Ubuntu\x`: true, `\\srv\share`: false} {
		u, _ := ParseUNC(in)
		if u.IsWSL() != want {
			t.Errorf("IsWSL(%q) = %v", in, !want)
		}
	}
}

func TestWindowsToContainerUNC(t *testing.T) {
	if got := windowsToContainer(`\\srv\share\a\b\`); got != "/unc/srv/share/a/b" {
		t.Errorf("got %q", got)
	}
}

func TestUNCVolumeArgs(t *testing.T) {
	m := &UNCMount{UNC: UNC{"srv", "共有", "a/b c"}, Addr: "10.0.0.5", User: "taro", Domain: "DOM", Password: "p,w"}
	got := uncVolumeArgs("koya-base-x-unc", `\\srv\共有\a\b c`, m, 1000, 1000, true)
	want := []string{"volume", "create", "--driver", "local",
		"--label", "koya.managed=true",
		"--label", `koya.workdir=\\srv\共有\a\b c`,
		"--opt", "type=cifs",
		"--opt", "device=//10.0.0.5/共有/a/b c",
		"--opt", "o=addr=10.0.0.5,username=taro,domain=DOM,uid=1000,gid=1000,vers=3.0,ro,password=p,,w",
		"koya-base-x-unc"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	m.Domain = ""
	got = uncVolumeArgs("v", "w", m, 0, 0, false)
	if o := got[len(got)-2]; o != "o=addr=10.0.0.5,username=taro,uid=0,gid=0,vers=3.0,password=p,,w" {
		t.Errorf("o = %q", o)
	}
}

func TestRunArgsUNC(t *testing.T) {
	rt := &runtime.Runtime{Kind: "docker"}
	s := Spec{Profile: "base", Workdir: `\\srv\share\a`, User: User{Name: "me", UID: 1000, GID: 1000, Home: "/home/me"},
		UNC: &UNCMount{UNC: UNC{"srv", "share", "a"}}, uncVolume: "koya-base-a-12345678-unc"}
	args := RunArgs(rt, s)
	found := false
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-v" && args[i+1] == "koya-base-a-12345678-unc:"+ContainerPath(`\\srv\share\a`)+mountSuffix(false) {
			found = true
		}
	}
	if !found {
		t.Errorf("UNC のボリュームのマウントがありません: %q", args)
	}
}
