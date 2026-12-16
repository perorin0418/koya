//go:build !windows

package main

// FEAT-0011（Windows コンテナ）の、Linux の koya で確かめる受入基準。

import "testing"

// AC-0011-03: Linux の koya の --win は、偽の podman に何も出さずにエラー。
func TestAC_0011_03_WinOnLinuxCLI(t *testing.T) {
	c := newCLI(t)
	c.fake("podman")
	for _, args := range [][]string{
		{"ls", "--win"}, {"stop", "--win"}, {"rm", "--win"}, {"container", "ls", "--win"}, {"image", "ls", "--win"},
		{"image", "rm", "--win", "web"}, {"image", "prune", "--win"}, {"attach", "--win"}, {"profiles", "--win"},
		{"build", "--win"}, {"run", "--win", "--no-gpu"}, {"win", "setup"}, {"win", "uninstall"},
	} {
		c.run(args...).expectErr(t, notWindows)
	}
	c.noCalls("podman")
}

// AC-0011-04: --win と --linux・image rm の引数・profiles の位置引数は、Windows かを確かめる前に検査する。
func TestAC_0011_04_ChecksBeforeWindows(t *testing.T) {
	c := newCLI(t)
	c.run("ls", "--win", "--linux").expectErr(t, "koya: --win と --linux は同時に指定できません\n")
	c.run("image", "rm", "--win").expectErr(t, "koya: 消すプロファイルを指定するか、-a を付けてください\n\n"+specBlock(t, "AC-0001-10")+"\n")
	c.run("profiles", "--win", "extra").expectErr(t, "koya: 使い方: koya profiles [--linux | --win]\n\n")
}

// AC-0011-05: Linux の koya の _install・_start・_uninstall は「管理者として実行してください」。
func TestAC_0011_05_AdminOnlyCLI(t *testing.T) {
	c := newCLI(t)
	for _, args := range [][]string{{"win", "_install", "--user", "u"}, {"win", "_start"}, {"win", "_uninstall"}} {
		c.run(args...).expectErr(t, "koya: 管理者として実行してください\n")
	}
}

// AC-0011-06: Linux の koya の koya win status。
func TestAC_0011_06_StatusCLI(t *testing.T) {
	newCLI(t).run("win", "status").expect(t, 0, specBlock(t, "AC-0011-06"), "")
}
