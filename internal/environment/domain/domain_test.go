package domain

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"path"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

func eq(t *testing.T, got, want any) {
	t.Helper()
	t.Logf("実際: %s", actualText(got))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("\n got  %#v\n want %#v", got, want)
	}
}

// logActual は、判定に使う実際の値を「実際: <項目>=<値>」の行で出す（sdh が受領証に合格の根拠として残す）。
func logActual(t *testing.T, label string, v any) {
	t.Helper()
	t.Logf("実際: %s=%s", label, actualText(v))
}

// actualText は値を文字列にする。長いときは、長さ・SHA-256・先頭だけにする。
func actualText(v any) string {
	// 改行を含む値は複数行にする（長くても縮めない。受領証に残る長さは sdh が切る）
	if m, ok := actualMulti(v); ok {
		return m
	}
	var s string
	switch x := v.(type) {
	case string:
		s = fmt.Sprintf("%q", x)
	case error:
		s = fmt.Sprintf("%q", x.Error())
	case []string:
		s = fmt.Sprintf("%q", x)
	default:
		s = fmt.Sprintf("%#v", v)
	}
	if len(s) <= 600 {
		return s
	}
	sum := sha256.Sum256([]byte(s))
	head := []rune(s)
	if len(head) > 200 {
		head = head[:200]
	}
	return fmt.Sprintf("（長さ %d バイト、sha256 %x、先頭 %s…）", len(s), sum[:8], string(head))
}

// decodePwsh は pwsh.exe -EncodedCommand の Base64 を戻す。
func decodePwsh(t *testing.T, args []string) string {
	t.Helper()
	if len(args) != 5 || args[0] != "pwsh.exe" || args[1] != "-NoLogo" || args[2] != "-NoProfile" || args[3] != "-EncodedCommand" {
		t.Fatalf("pwsh.exe の引数でない: %q", args)
	}
	b, err := base64.StdEncoding.DecodeString(args[4])
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

var linuxOps = PathOps{GOOS: "linux", Join: path.Join, Dir: path.Dir, Clean: path.Clean, Base: path.Base}

func TestAC_0004_13_DefaultWinProfile(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	eq(t, DefaultWinProfile(get), "base")
	env["KOYA_WIN_PROFILE"] = "win1"
	eq(t, DefaultWinProfile(get), "win1")
}

func TestAC_0004_16_UserFromWindowsName(t *testing.T) {
	for in, want := range map[string]string{
		`DOMAIN\Taro.Yamada`:                "taro.yamada",
		"山田":                                "user",
		"9user":                             "u9user",
		`DOMAIN\A_B`:                        "a_b",
		"abcdefghijabcdefghijabcdefghijabc": "abcdefghijabcdefghijabcdefghijab",
	} {
		eq(t, UserFromWindowsName(in), ContainerUser{Name: want, UID: 1000, GID: 1000, Home: "/home/" + want})
	}
}

func TestAC_0004_25_ContainerName(t *testing.T) {
	h := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return strings.ToLower(string([]byte(hexs(sum[:])[:8])))
	}
	for wd, label := range map[string]string{
		"/home/me/My App!.": "my-app",
		"/home/me/---":      "root",
		"/home/me/日本語":      "root",
		"/home/me/abcdefghijabcdefghijabcdefghij-xyz": "abcdefghijabcdefghijabcdefghij",
	} {
		eq(t, string(NewContainerName("python", WorkDir(wd))), "koya-python-"+label+"-"+h(wd))
	}
}

func hexs(b []byte) string {
	const d = "0123456789abcdef"
	var s strings.Builder
	for _, c := range b {
		s.WriteByte(d[c>>4])
		s.WriteByte(d[c&15])
	}
	return s.String()
}

func TestAC_0004_29_WindowsShell(t *testing.T) {
	eq(t, WindowsShell(true), []string{"cmd.exe", "/d", "/c", "where /q pwsh.exe & if errorlevel 1 (powershell.exe -NoLogo) else (pwsh.exe -NoLogo)"})
	eq(t, WindowsShell(false), []string{"cmd.exe", "/d", "/c", "where /q pwsh.exe & if errorlevel 1 (powershell.exe -NoLogo -NoProfile -Command -) else (pwsh.exe -NoLogo -NoProfile -Command -)"})
}

func TestAC_0004_32_CreationLinesWithUnc(t *testing.T) {
	wd, _ := ParseUNC(`\\fs\share\proj`)
	v2, dst, _, _ := SplitUncVolume(`\\fs2\data:/data`)
	lines := CreationLines("C1", "", "", "",
		&UncMount{UNC: wd, Target: LinuxContainerPath("windows", `\\fs\share\proj`), Addr: "10.0.0.5"},
		[]*UncMount{nil, {UNC: v2, Index: 2, Target: dst, Addr: "10.0.0.6"}})
	eq(t, strings.Join(lines, "\n"), `koya: コンテナ C1 を作成します
koya: ネットワーク上のパスを CIFS（10.0.0.5）でつなぎ、/unc/fs/share/proj にマウントします。
      パスワードはボリューム C1-unc の設定に残ります（koya rm で消えます）
koya: ネットワーク上のパス \\fs2\data を CIFS（10.0.0.6）でつなぎ、/data にマウントします。
      パスワードはボリューム C1-unc-2 の設定に残ります（koya rm で消えます）`)
}

func TestAC_0004_41_CreationOptionsKey(t *testing.T) {
	o := CreationOptions{Net: "host", ReadOnly: true, Env: []string{"b=1", "a=2", "A=3"}, Ports: []string{"9000:9000", "80:80"},
		Volumes: []string{"/z:/z", "/a:/a"}, Home: "/h/base", PkgCache: "/c/base", GPU: true, Dood: true}
	eq(t, o.Key(), "net=host;ro;e=A=3;e=a=2;e=b=1;p=80:80;p=9000:9000;v=/a:/a;v=/z:/z;home=/h/base;pkg-cache=/c/base;gpu;dood")
	eq(t, CreationOptions{}.Key(), "")
}

func TestAC_0004_52_ExecArgs(t *testing.T) {
	cmd := []string{"bash"}
	eq(t, ExecArgs(LinuxTarget, "c1", LinuxContainerPath("linux", "/w"), true, "xterm-256color", cmd),
		strings.Fields("exec -i -t -e TERM=xterm-256color -w /w c1 bash"))
	eq(t, ExecArgs(LinuxTarget, "c1", LinuxContainerPath("linux", "/w"), true, "", cmd), strings.Fields("exec -i -t -w /w c1 bash"))
	eq(t, ExecArgs(WindowsTarget, "c1", ContainerWorkDir(WindowsTarget, "windows", `D:\src`), true, "xterm", cmd),
		[]string{"exec", "-i", "-t", "-w", `C:\mnt\d\src`, "c1", "bash"})
	eq(t, ExecArgs(LinuxTarget, "c1", ContainerWorkDir(LinuxTarget, "windows", `C:\src`), false, "xterm", cmd),
		strings.Fields("exec -i -w /c/src c1 bash"))
}

func TestAC_0004_56_LinuxContainerUser(t *testing.T) {
	_, err := LinuxContainerUser("linux", HostAccount{Username: "me", Uid: "abc", Gid: "1000", HomeDir: "/h"})
	eq(t, err.Error(), "UID/GID が数値ではありません: abc/1000")
	_, err = LinuxContainerUser("linux", HostAccount{Username: "me", Uid: "1000", Gid: "x", HomeDir: "/h"})
	eq(t, err.Error(), "UID/GID が数値ではありません: 1000/x")
	u, err := LinuxContainerUser("linux", HostAccount{Username: "me", Uid: "1000", Gid: "1000", HomeDir: "/"})
	eq(t, err, nil)
	eq(t, u, ContainerUser{Name: "me", UID: 1000, GID: 1000, Home: "/home/me"})
	eq(t, UserLookupError(errors.New("boom")).Error(), "ユーザー情報を取得できません: boom")
}

func TestAC_0004_62_ShellWarningOnlyForTTYInNonTTYOut(t *testing.T) {
	eq(t, ShellTTYWarning(true, true), "")
	eq(t, ShellTTYWarning(false, true), "")
	eq(t, ShellTTYWarning(false, false), "")
	logActual(t, "警告", ShellTTYWarning(true, false))
	if ShellTTYWarning(true, false) == "" {
		t.Fatal("警告が出ない")
	}
}

// --- FEAT-0006 ---

func TestAC_0006_01_SessionFlag(t *testing.T) {
	parse := func(args ...string) SessionFlag {
		var f SessionFlag
		fs := flag.NewFlagSet("run", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		fs.Var(&f, "session", "")
		if err := fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		return f
	}
	eq(t, parse("--session"), SessionFlag{Enabled: true, Given: true})
	eq(t, parse("--session=true"), SessionFlag{Enabled: true, Given: true})
	eq(t, parse("--session=false"), SessionFlag{Given: true})
	eq(t, parse("--session="), SessionFlag{Enabled: true, Given: true})
	eq(t, parse("--session=TRUE"), SessionFlag{Enabled: true, Name: "TRUE", Given: true})
	eq(t, parse("--session=work"), SessionFlag{Enabled: true, Name: "work", Given: true})
	eq(t, parse("--session=work", "--session=false"), SessionFlag{Given: true})
	eq(t, parse("--session=false", "--session"), SessionFlag{Enabled: true, Given: true})
	eq(t, parse(), SessionFlag{})
}

func TestAC_0006_10_SessionName(t *testing.T) {
	for cmd, want := range map[string]string{`/usr/bin/`: "bin", `C:\tools\Claude.EXE`: "Claude", "python3.12": "python3-12", "my app:x": "my-app-x", "/": "shell", ".exe": "shell"} {
		eq(t, NewSessionName("", []string{cmd}), SessionName(want))
	}
	eq(t, NewSessionName("", nil), SessionName("shell"))
	eq(t, NewSessionName("my.sess", nil), SessionName("my-sess"))
	eq(t, NewSessionName("a\tb\u3000c", nil), SessionName("a\tb\u3000c"))
}

const linuxPrelude = "\n" + `if ! command -v tmux >/dev/null 2>&1; then
  echo "koya: このイメージには tmux がないため、セッション機能を使えません（プロファイルに tmux を入れてください）" >&2
  exit 127
fi
# 手元の端末の種類（TERM）の定義がコンテナにないと tmux が起動できないので、一般的なものに置き換える
if ! tput -T "$TERM" longname >/dev/null 2>&1; then export TERM=xterm-256color; fi
conf=
[ -f /etc/koya/tmux.conf ] && conf="-f /etc/koya/tmux.conf"
name=$1; shift

`

func TestAC_0006_12_LinuxSessionScript(t *testing.T) {
	want := linuxPrelude + `if [ $# -eq 0 ]; then exec tmux $conf new-session -A -D -s "$name"; fi
exec tmux $conf new-session -A -D -s "$name" -- "$@"
`
	eq(t, SessionCommand(LinuxTarget, "claude", []string{"claude", "--x"}), []string{"sh", "-c", want, "koya-session", "claude", "claude", "--x"})
}

func TestAC_0006_19_LinuxAttachScript(t *testing.T) {
	want := linuxPrelude + `if ! tmux has-session -t "=$name" 2>/dev/null; then
  echo "koya: セッション $name はありません" >&2
  exit 1
fi
exec tmux $conf attach-session -d -t "=$name"
`
	eq(t, AttachCommand(LinuxTarget, "work"), []string{"sh", "-c", want, "koya-session", "work"})
}

const winPrelude = `$exe = Get-Command psmux.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if (-not $exe) {
  [Console]::Error.WriteLine('koya: このコンテナには psmux がないため、セッション機能を使えません（koya rm -f --win で作り直すか、プロファイルを localhost/koya/base から作ってください）')
  exit 127
}
$exe = $exe.Source
$conf = @()
if (Test-Path -LiteralPath 'C:\ProgramData\koya\tmux.conf') { $conf = @('-f', 'C:\ProgramData\koya\tmux.conf') }
`

const winNew = `if ($cmd.Count -eq 0) {
  $cmd = @('pwsh.exe', '-NoLogo')
} else {
  $app = Get-Command -Name $cmd[0] -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
  if (-not ($app -and $app.Extension -eq '.exe')) {
    $q = foreach ($a in $cmd) { "'" + ($a -replace "['‘’‚‛]", '$0$0') + "'" }
    $inner = '& ' + ($q -join ' ') + '; exit $LASTEXITCODE'
    $cmd = @('pwsh.exe', '-NoLogo', '-NoProfile', '-EncodedCommand', [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($inner)))
  }
}
& $exe @conf new-session -A -D -s $name -- @cmd
exit $LASTEXITCODE
`

func TestAC_0006_15_WindowsSessionScript(t *testing.T) {
	got := decodePwsh(t, SessionCommand(WindowsTarget, "a'b", []string{"claude", "x‘y"}))
	eq(t, got, winPrelude+"$name = 'a''b'\n$cmd = @('claude', 'x‘‘y')\n"+winNew)
}

func TestAC_0006_16_WindowsSessionScriptNoCommand(t *testing.T) {
	got := decodePwsh(t, SessionCommand(WindowsTarget, "shell", nil))
	eq(t, got, winPrelude+"$name = 'shell'\n$cmd = @()\n"+winNew)
}

func TestAC_0006_20_WindowsAttachScript(t *testing.T) {
	got := decodePwsh(t, AttachCommand(WindowsTarget, "s"))
	eq(t, got, winPrelude+"$name = 's'\n"+`& $exe has-session -t "=$name" 2>$null
if ($LASTEXITCODE -ne 0) {
  [Console]::Error.WriteLine("koya: セッション $name はありません")
  exit 1
}
& $exe @conf attach-session -d -t "=$name"
exit $LASTEXITCODE
`)
}

const winList = "$exe = Get-Command psmux.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1\n" +
	"if ($exe) { & $exe.Source ls -F \"#{session_name}`t#{session_attached}\" 2>$null }\nexit 0\n"

func TestAC_0006_21_WindowsSessionListScript(t *testing.T) {
	args := SessionListArgs(WindowsTarget, "c")
	eq(t, args[:2], []string{"exec", "c"})
	eq(t, decodePwsh(t, args[2:]), winList)
}

func TestAC_0006_33_ParseSessions(t *testing.T) {
	eq(t, ParseSessions("a\t0\nb\t1\nc\t00\nd\t 0\ne\t\n"), []Session{{"a", false}, {"b", true}, {"c", true}, {"d", true}})
}

// --- FEAT-0008 ---

func TestAC_0008_03_GpuMode(t *testing.T) {
	eq(t, GpuModeFor(true, false, false, GpuOff), GpuOn)
	eq(t, GpuModeFor(false, true, false, GpuOn), GpuOff)
	eq(t, GpuModeFor(false, false, true, GpuOn), GpuOff)
	eq(t, GpuModeFor(false, false, false, GpuOn), GpuOn)
	eq(t, GpuModeFor(false, false, false, GpuOff), GpuOff)
	eq(t, GpuModeFor(false, false, false, GpuAuto), GpuAuto)
}

func TestAC_0008_06_SelectGpu(t *testing.T) {
	use, lines, err := SelectGpu(GpuAuto, nil, errors.New("x"))
	logActual(t, "使う GPU", use)
	logActual(t, "表示する行", lines)
	logActual(t, "エラー", err)
	if use != nil || lines != nil || err != nil {
		t.Fatal("(a)")
	}
	use, lines, err = SelectGpu(GpuAuto, &GpuDetection{Devices: []string{"/dev/kfd", "/dev/dri"}, Denied: []string{"/dev/dri/renderD128"}}, nil)
	eq(t, use == nil && err == nil, true)
	eq(t, lines, []string{"koya: GPU がありますが、今のユーザーでは /dev/dri/renderD128 を開けないため使いません（render・video グループに入るか、--gpu で強制できます）"})
	det := &GpuDetection{Devices: []string{"/dev/kfd", "/dev/dri"}, Denied: []string{"/dev/kfd", "/dev/dri/renderD128"}}
	use, lines, err = SelectGpu(GpuOn, det, nil)
	eq(t, use == det && err == nil, true)
	eq(t, lines, []string{
		"koya: 警告: 今のユーザーでは /dev/kfd, /dev/dri/renderD128 を開けません。コンテナ内でも GPU を使えない可能性があります（sudo usermod -aG render,video $USER でグループに入り、ログインし直してください）",
		"koya: GPU（/dev/kfd, /dev/dri）を渡します"})
	det = &GpuDetection{Devices: []string{"/dev/dri"}}
	use, lines, _ = SelectGpu(GpuAuto, det, nil)
	eq(t, use == det, true)
	eq(t, lines, []string{"koya: GPU（/dev/dri）を渡します"})
	use, lines, err = SelectGpu(GpuOn, nil, ErrNoGpuDevice)
	eq(t, use == nil && lines == nil, true)
	eq(t, err.Error(), "GPU のデバイス（/dev/kfd、/dev/dri）が見つかりません。ドライバ（amdgpu など）が読み込まれているか確かめてください")
}

// AC-0008-11 の GPU を決める処理（Linux 以外の探す処理のエラー）。探す処理そのものは infrastructure の検査。
func TestAC_0008_11_SelectGpuNotLinux(t *testing.T) {
	_, _, err := SelectGpu(GpuOn, nil, ErrGpuNotLinux)
	eq(t, err.Error(), "--gpu は Linux でだけ使えます")
	use, lines, err := SelectGpu(GpuAuto, nil, ErrGpuNotLinux)
	eq(t, use == nil && lines == nil && err == nil, true)
}

// --- FEAT-0010 ---

func TestAC_0010_01_ParseUNC(t *testing.T) {
	for in, want := range map[string][2]string{
		`\\fs01\share\a\b`:   {"fs01|share|a/b", "/unc/fs01/share/a/b"},
		`//fs01/share/a/`:    {"fs01|share|a", "/unc/fs01/share/a"},
		`\\?\unc\fs01\Share`: {"fs01|Share|", "/unc/fs01/Share"},
		`\\fs01\\share\\\a`:  {"fs01|share|a", "/unc/fs01/share/a"},
	} {
		u, ok := ParseUNC(in)
		eq(t, ok && !u.IsWSL(), true)
		eq(t, u.Server+"|"+u.Share+"|"+u.Rest, want[0])
		eq(t, u.ContainerPath(), want[1])
	}
	for _, in := range []string{`\\?\C:\x`, `\\.\pipe\x`, `\\fs01`, `\\fs01\`, `C:\x`} {
		_, ok := ParseUNC(in)
		eq(t, ok, false)
	}
	for _, in := range []string{`\\wsl$\Ubuntu\home`, `\\WSL.LOCALHOST\Ubuntu`} {
		u, ok := ParseUNC(in)
		eq(t, ok && u.IsWSL(), true)
	}
}

func TestAC_0010_02_SplitUncVolume(t *testing.T) {
	check := func(v, dst, opts string) {
		_, d, o, ok := SplitUncVolume(v)
		eq(t, []any{ok, d, o}, []any{true, dst, opts})
	}
	check(`\\fs01\share\data:/data:ro,z`, "/data", "ro,z")
	check(`//fs01/share`, "/unc/fs01/share", "")
	check(`\\fs01\share\x::ro`, "/unc/fs01/share/x", "ro")
	for _, v := range []string{`\\wsl$\Ubuntu\home:/h`, `C:\src:/src`, `\\fs01:/x`} {
		_, _, _, ok := SplitUncVolume(v)
		eq(t, ok, false)
	}
}

func TestAC_0010_07_ResolveIPv4Literal(t *testing.T) {
	none := func(string) ([]net.IP, error) { t.Fatal("名前解決を呼んだ"); return nil, nil }
	for in, want := range map[string]string{"10.0.0.5": "10.0.0.5", "::ffff:10.0.0.1": "10.0.0.1", "FE80::1": "fe80::1"} {
		got, err := ResolveIPv4(in, none)
		eq(t, []any{got, err}, []any{want, nil})
	}
}

func TestAC_0010_19_ResolveIPv4Errors(t *testing.T) {
	_, err := ResolveIPv4("fs01", func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("fe80::1"), net.ParseIP("::1")}, nil })
	eq(t, err.Error(), "サーバー fs01 の IPv4 アドレスが分かりません")
	_, err = ResolveIPv4("fs01", func(string) ([]net.IP, error) { return nil, errors.New("no such host") })
	logActual(t, "エラー", err)
	if !strings.HasPrefix(err.Error(), "サーバー fs01 の IP アドレスが分かりません: ") || !strings.Contains(err.Error(), "no such host") {
		t.Fatal(err)
	}
}

// --- FEAT-0011 ---

func TestAC_0011_39_WindowsContainerPath(t *testing.T) {
	for in, want := range map[string]string{`C:\Users\me\src`: `C:\Users\me\src`, `c:\work\`: `C:\work`, `D:\src\app`: `C:\mnt\d\src\app`,
		`d:/src/app/`: `C:\mnt\d\src\app`, `E:`: `C:\mnt\e`, `\\server\share\x`: `\\server\share\x`, `foo/bar`: `foo\bar`} {
		eq(t, WindowsContainerPath(in), want)
	}
}

func TestAC_0011_40_WindowsContainerUser(t *testing.T) {
	for in, want := range map[string]string{`DOM\Taro.Yamada`: "Taro.Yamada", "a<b>c": "a_b_c", " .x. ": "x", "...": "user",
		"Administrator": "koya-Administrator", `DOM\Default User`: "koya-Default User", "\tname": "_name"} {
		eq(t, WindowsContainerUser(in), ContainerUser{Name: want, Home: `C:\Users\` + want})
	}
}

// --- FEAT-0002（読み方の単体） ---

func osenv(env map[string]string) OSEnv {
	return OSEnv{Getenv: func(k string) string { return env[k] }, Ops: linuxOps}
}

func TestAC_0002_13_TildeNotExpandedWithoutHome(t *testing.T) {
	c, err := osenv(map[string]string{}).ParseConfig(strings.NewReader("home.linux.dir = ~/kh\n"), "cfg")
	eq(t, err, nil)
	eq(t, c.HomeDir, "~/kh")
}

func TestAC_0002_14_HomeRoot(t *testing.T) {
	for _, c := range []struct{ linux, win, wantLinux, wantWin string }{
		{"/mnt/pool/koya-home/", "", "/mnt/pool/koya-home/", "/mnt/pool/koya-home-win"},
		{"/mnt/pool/koya-home", "/srv/home-win", "/mnt/pool/koya-home", "/srv/home-win"},
		{"", "", "", ""},
	} {
		cfg := &Config{HomeDir: c.linux, WinHomeDir: c.win}
		eq(t, cfg.HomeRoot(false, path.Clean), c.wantLinux)
		eq(t, cfg.HomeRoot(true, path.Clean), c.wantWin)
	}
	eq(t, HomeRootError(false).Error(), "永続ホームの置き場所が決められません（設定ファイルに home.linux.dir を書いてください）")
	eq(t, HomeRootError(true).Error(), "永続ホームの置き場所が決められません（設定ファイルに home.win.dir を書いてください）")
}

func TestAC_0002_20_ParseConfigValues(t *testing.T) {
	e := osenv(map[string]string{"HOME": "/h"})
	for in, want := range map[string][3]string{
		"gpu = off\n":            {"off", "shared", "true"},
		"gpu = on\n":             {"on", "shared", "true"},
		"home.scope = project\n": {"auto", "project", "true"},
		"pkg-cache = off\n":      {"auto", "shared", "false"},
		"":                       {"auto", "shared", "true"},
	} {
		c, err := e.ParseConfig(strings.NewReader(in), "cfg")
		eq(t, err, nil)
		pc := "false"
		if c.PkgCache {
			pc = "true"
		}
		eq(t, [3]string{string(c.GPU), c.HomeScope, pc}, want)
	}
}
