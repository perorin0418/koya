package domain

import (
	"errors"
	"fmt"
	"strings"
)

// PathOps は、koya が動く OS（GOOS）のパスの規則（Go の filepath の Join・Dir・Clean・Base）。
// 検査では、Linux の機械で Windows の規則を渡せるように、外から受け取る。
type PathOps struct {
	GOOS  string
	Join  func(elem ...string) string
	Dir   func(string) string
	Clean func(string) string
	Base  func(string) string
}

// --- ネットワーク上のパス（REQ-0010-01） ---

// UNC は \\ の形のネットワーク上のパスを分けたもの。
type UNC struct {
	Server string
	Share  string
	Rest   string // 共有の下のパス（/ 区切り、先頭と末尾の / なし。共有そのものなら空）
}

// ParseUNC は \\server\share\... を分ける。\\?\UNC\server\share\... も受け付ける。読めなければ ok=false。
func ParseUNC(p string) (UNC, bool) {
	p = strings.ReplaceAll(p, "/", `\`)
	switch {
	case len(p) >= 8 && strings.EqualFold(p[:8], `\\?\UNC\`):
		p = p[8:]
	case strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`):
		return UNC{}, false
	case strings.HasPrefix(p, `\\`):
		p = p[2:]
	default:
		return UNC{}, false
	}
	var parts []string
	for _, s := range strings.Split(p, `\`) {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) < 2 {
		return UNC{}, false
	}
	return UNC{Server: parts[0], Share: parts[1], Rest: strings.Join(parts[2:], "/")}, true
}

// IsWSL は WSL のパス（サーバーが wsl$ か wsl.localhost）かを返す。
func (u UNC) IsWSL() bool {
	return strings.EqualFold(u.Server, "wsl$") || strings.EqualFold(u.Server, "wsl.localhost")
}

// ContainerPath はコンテナの中のパス（/unc/<サーバー>/<共有>[/<共有の下のパス>]）。
func (u UNC) ContainerPath() string {
	p := "/unc/" + u.Server + "/" + u.Share
	if u.Rest != "" {
		p += "/" + u.Rest
	}
	return p
}

// ShareLabel は \\<サーバー>\<共有>。
func (u UNC) ShareLabel() string { return `\\` + u.Server + `\` + u.Share }

// SplitUncVolume は、-v の値のうち、マウント元が共有フォルダーのものを分ける（REQ-0010-02）。
// マウント先を省くと、マウント元のコンテナの中のパスにする。共有フォルダーでなければ ok=false。
func SplitUncVolume(v string) (u UNC, dst, opts string, ok bool) {
	if !strings.HasPrefix(v, `\\`) && !strings.HasPrefix(v, "//") {
		return UNC{}, "", "", false
	}
	src, rest, _ := strings.Cut(v, ":")
	if u, ok = ParseUNC(src); !ok || u.IsWSL() {
		return UNC{}, "", "", false
	}
	dst, opts, _ = strings.Cut(rest, ":")
	if dst == "" {
		dst = u.ContainerPath()
	}
	return u, dst, opts, true
}

// --- コンテナの中のパス（FLOW-0001） ---

// LinuxContainerPath は Linux コンテナの中の作業ディレクトリ（E2E-0001・E2E-0002。REQ-0004-19）。goos は koya が動く OS。
func LinuxContainerPath(goos, p string) string {
	if goos != "windows" {
		return p
	}
	if u, ok := ParseUNC(p); ok {
		return u.ContainerPath()
	}
	if len(p) >= 2 && p[1] == ':' && isASCIILetter(p[0]) {
		rest := strings.TrimRight(strings.ReplaceAll(p[2:], `\`, "/"), "/")
		return "/" + strings.ToLower(p[:1]) + rest
	}
	return strings.ReplaceAll(p, `\`, "/")
}

// WindowsContainerPath は Windows コンテナの中のパス（E2E-0003。REQ-0011-16）。
func WindowsContainerPath(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, "/", `\`), `\`)
	if len(p) >= 2 && p[1] == ':' && isASCIILetter(p[0]) {
		drive := strings.ToLower(p[:1])
		if drive == "c" {
			return "C:" + p[2:]
		}
		return `C:\mnt\` + drive + p[2:]
	}
	return p
}

// ContainerWorkDir は系統ごとのコンテナの中の作業ディレクトリ。
func ContainerWorkDir(t ContainerTarget, goos string, wd WorkDir) string {
	if t == WindowsTarget {
		return WindowsContainerPath(string(wd))
	}
	return LinuxContainerPath(goos, string(wd))
}

func isASCIILetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// --- 作業ディレクトリの検査（POL-0002・E2E-0004・REQ-0004-05） ---

// CheckWorkDir は作業ディレクトリを検査する。home はホームディレクトリ（分からなければ空）。
func CheckWorkDir(wd WorkDir, win bool, home string, ops PathOps) error {
	w := string(wd)
	if ops.Dir(w) == w {
		return fmt.Errorf("%s（ドライブやファイルシステムの最上位）はマウントできません。プロジェクトのディレクトリで実行してください", w)
	}
	if ops.GOOS == "windows" && strings.HasPrefix(w, `\\`) {
		u, ok := ParseUNC(w)
		switch {
		case !ok:
			return fmt.Errorf("%s はマウントできません。ローカルのドライブかネットワーク上のパス（\\\\server\\share\\...）で実行してください", w)
		case u.IsWSL():
			return errors.New("WSL のディストリビューションのパス（\\\\wsl$\\... など）はマウントできません。WSL の中で Linux 版の koya を使ってください")
		case win:
			return ErrUncWithWin
		}
	}
	if home != "" && ops.Clean(home) == w {
		return errors.New("ホームディレクトリそのものはマウントできません（隔離にならないため）。プロジェクトのディレクトリで実行してください")
	}
	return nil
}

// ErrUncWithWin は --win で共有フォルダーを使ったときのエラー。
var ErrUncWithWin = errors.New("ネットワーク上のパス（\\\\server\\share）は --win（Windows コンテナ）では使えません。ローカルのドライブで実行するか、Linux コンテナで使ってください")

// ErrTargetConflict は --win と --linux を両方付けたときのエラー（POL-0012）。
var ErrTargetConflict = errors.New("--win と --linux は同時に指定できません")

// CheckTarget は --win と --linux を両方付けていないかを確かめる（POL-0012）。
func CheckTarget(win, linux bool) error {
	if win && linux {
		return ErrTargetConflict
	}
	return nil
}

// --- Windows コンテナの永続ホーム（INV-0008） ---

// WinHomeDirs は永続ホームの中に先に作っておくディレクトリ。
var WinHomeDirs = []string{`AppData\Roaming`, `AppData\Local`, "Documents"}

// WinHomeMountpoint は、作業ディレクトリのコンテナの中のパスが home の下にあるとき、その下の相対パスを返す（無ければ空）。
func WinHomeMountpoint(home string, wd WorkDir) string {
	ctr := WindowsContainerPath(string(wd))
	prefix := strings.TrimRight(home, `\`) + `\`
	if len(ctr) <= len(prefix) || !strings.EqualFold(ctr[:len(prefix)], prefix) {
		return ""
	}
	return ctr[len(prefix):]
}

// WinHomeSubdirs は Windows コンテナの永続ホームの中に作るディレクトリ（相対パス）を作る順に返す。
func WinHomeSubdirs(home string, wd WorkDir) []string {
	subs := append([]string(nil), WinHomeDirs...)
	if rel := WinHomeMountpoint(home, wd); rel != "" {
		subs = append(subs, rel)
	}
	return subs
}
