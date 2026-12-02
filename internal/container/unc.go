package container

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/perorin0418/koya/internal/runtime"
)

// ネットワーク上のパス（UNC: \\server\share\...）の作業ディレクトリ
//
// Windows の Linux コンテナ用のランタイム（Rancher Desktop・Docker Desktop など）は、
// UNC のパスをそのままバインドマウントできない。そこで、ランタイムが動く Linux（WSL の VM）から
// CIFS（SMB）でファイルサーバーにつなぐ docker のボリューム（local ドライバー、type=cifs）を作り、
// それをマウントする。WSL の drvfs で UNC をマウントする方法より 3〜10 倍速い（2026-12 の実測）。
//
// - VM の中の DNS は社内のサーバー名を引けないことがあるため、サーバーの IP アドレスは Windows で調べて渡す。
// - パスワードはボリュームの設定（docker volume inspect で見える）に残る。コンテナを消すときにボリュームも消す。

// UNC はネットワーク上のパスを分けたもの。
type UNC struct {
	Server string // サーバー名（gcommainfl01 など）
	Share  string // 共有名
	Rest   string // 共有の下のパス（/ 区切り、先頭と末尾の / なし。共有そのものなら空）
}

// ParseUNC は \\server\share\... の形のパスを分ける。\\?\UNC\server\share\... の形も受け付ける。
// UNC の形でなければ ok=false。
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

// IsWSL は WSL のディストリビューションを指すパス（\\wsl$\... や \\wsl.localhost\...）かを返す。
func (u UNC) IsWSL() bool {
	return strings.EqualFold(u.Server, "wsl$") || strings.EqualFold(u.Server, "wsl.localhost")
}

// ContainerPath はコンテナ内のパス（/unc/<サーバー>/<共有>/...）を返す。
func (u UNC) ContainerPath() string {
	p := "/unc/" + u.Server + "/" + u.Share
	if u.Rest != "" {
		p += "/" + u.Rest
	}
	return p
}

// device はボリュームの device（//<IP アドレス>/<共有>/<共有の下のパス>）を返す。
func (u UNC) device(addr string) string {
	d := "//" + addr + "/" + u.Share
	if u.Rest != "" {
		d += "/" + u.Rest
	}
	return d
}

// UNCMount はネットワーク上のパスをマウントするための情報。
type UNCMount struct {
	UNC
	Addr     string // サーバーの IP アドレス（Windows で調べたもの）
	User     string // ユーザー名
	Domain   string // ドメイン（空ならなし）
	Password string
}

// UNCVolume はコンテナ name の作業ディレクトリに使うボリュームの名前。
func UNCVolume(name string) string { return name + "-unc" }

// escapeCIFSOpt は CIFS のマウントオプションの値に含まれる , を ,, にする（カーネルの書き方）。
func escapeCIFSOpt(s string) string { return strings.ReplaceAll(s, ",", ",,") }

// uncVolumeArgs はボリュームを作る volume create の引数を返す。
// パスワードは詳細ログで伏せられるよう、オプションの最後に置く。
func uncVolumeArgs(volume, workdir string, m *UNCMount, uid, gid int, ro bool) []string {
	o := []string{"addr=" + m.Addr, "username=" + escapeCIFSOpt(m.User)}
	if m.Domain != "" {
		o = append(o, "domain="+escapeCIFSOpt(m.Domain))
	}
	o = append(o, "uid="+strconv.Itoa(uid), "gid="+strconv.Itoa(gid), "vers=3.0")
	if ro {
		o = append(o, "ro")
	}
	o = append(o, "password="+escapeCIFSOpt(m.Password))
	return []string{"volume", "create", "--driver", "local",
		"--label", LabelManaged + "=true",
		"--label", LabelWorkdir + "=" + workdir,
		"--opt", "type=cifs",
		"--opt", "device=" + m.device(m.Addr),
		"--opt", "o=" + strings.Join(o, ","),
		volume}
}

// CheckUNCRuntime は、ネットワーク上のパスをマウントできるランタイムかを確かめる。
// 確かめたのは docker（Rancher Desktop の moby）だけ。
func CheckUNCRuntime(rt *runtime.Runtime) error {
	if rt.Windows {
		return errors.New("ネットワーク上のパス（\\\\server\\share）は --win（Windows コンテナ）では使えません。ローカルのドライブで実行するか、Linux コンテナで使ってください")
	}
	if rt.Kind != "docker" {
		return fmt.Errorf("ネットワーク上のパス（\\\\server\\share）は docker でだけ使えます（今のランタイム: %s。KOYA_RUNTIME=docker で切り替えられます）", rt.Kind)
	}
	return nil
}

// createUNCVolume は作業ディレクトリ用のボリュームを作る。同じ名前の古いボリュームがあれば消してから作る。
func createUNCVolume(rt *runtime.Runtime, volume string, s Spec) error {
	uid, gid := s.User.UID, s.User.GID
	if runsAsRoot(rt, s.User) {
		uid, gid = 0, 0
	}
	_ = rt.Quiet("volume", "rm", "-f", volume)
	if err := rt.Quiet(uncVolumeArgs(volume, s.Workdir, s.UNC, uid, gid, s.Opts.ReadOnly)...); err != nil {
		return fmt.Errorf("ネットワーク上のパスのボリュームを作れません: %w", err)
	}
	return nil
}

// Remove はコンテナを消す。ネットワーク上のパスのボリュームがあれば、それも消す
// （ボリュームの設定にパスワードが残っているため）。
func Remove(rt *runtime.Runtime, name string) error {
	if err := rt.Quiet("rm", "-f", name); err != nil {
		return err
	}
	// ボリュームがあるときだけ消す（ランタイムによっては、無いボリュームの rm -f が失敗するため）
	if rt.Windows || rt.Quiet("volume", "inspect", UNCVolume(name)) != nil {
		return nil
	}
	if err := rt.Quiet("volume", "rm", "-f", UNCVolume(name)); err != nil {
		return fmt.Errorf("ボリューム %s を消せません: %w", UNCVolume(name), err)
	}
	return nil
}
