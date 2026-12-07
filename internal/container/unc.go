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

// ExtraUNCVolume はコンテナ name の i 番目（0 から）の -v に使うボリュームの名前。
func ExtraUNCVolume(name string, i int) string { return UNCVolume(name) + "-" + strconv.Itoa(i+1) }

// SplitUNCVolume は -v の値（SRC:DST[:OPTS]）のうち、SRC がネットワーク上のパス（\\server\share\...）のものを分ける。
// DST を省くと、作業ディレクトリと同じ /unc/<サーバー>/<共有>/... にマウントする。
// WSL のパス（\\wsl$\...）は対象にしない（そのままランタイムに渡す）。
func SplitUNCVolume(v string) (u UNC, dst, mopts string, ok bool) {
	if !strings.HasPrefix(v, `\\`) && !strings.HasPrefix(v, "//") {
		return UNC{}, "", "", false
	}
	src, rest, _ := strings.Cut(v, ":") // UNC のパスには : が入らない
	if u, ok = ParseUNC(src); !ok || u.IsWSL() {
		return UNC{}, "", "", false
	}
	dst, mopts, _ = strings.Cut(rest, ":")
	if dst == "" {
		dst = u.ContainerPath()
	}
	return u, dst, mopts, true
}

// hasRO はマウントのオプション（ro,z など）に ro があるかを返す。
func hasRO(mopts string) bool {
	for _, o := range strings.Split(mopts, ",") {
		if o == "ro" {
			return true
		}
	}
	return false
}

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

// createUNCVolume はネットワーク上のパス m のボリュームを作る。同じ名前の古いボリュームがあれば消してから作る。
func createUNCVolume(rt *runtime.Runtime, volume string, s Spec, m *UNCMount, ro bool) error {
	uid, gid := s.User.UID, s.User.GID
	if runsAsRoot(rt, s.User) {
		uid, gid = 0, 0
	}
	_ = rt.Quiet("volume", "rm", "-f", volume)
	if err := rt.Quiet(uncVolumeArgs(volume, s.Workdir, m, uid, gid, ro)...); err != nil {
		return fmt.Errorf("ネットワーク上のパス \\\\%s\\%s のボリュームを作れません: %w", m.Server, m.Share, err)
	}
	return nil
}

// createUNCVolumes は、作業ディレクトリと -v のネットワーク上のパスのボリュームを作り、名前を s に入れる。
// 途中で失敗したら、作ったボリュームを消す。
func createUNCVolumes(rt *runtime.Runtime, name string, s *Spec) error {
	if s.UNC != nil {
		s.uncVolume = UNCVolume(name)
		if err := createUNCVolume(rt, s.uncVolume, *s, s.UNC, s.Opts.ReadOnly); err != nil {
			return err
		}
	}
	for i, m := range s.VolUNC {
		if m == nil || i >= len(s.Opts.Volumes) {
			continue
		}
		_, _, mopts, _ := SplitUNCVolume(s.Opts.Volumes[i])
		if s.volUNC == nil {
			s.volUNC = make([]string, len(s.Opts.Volumes))
		}
		s.volUNC[i] = ExtraUNCVolume(name, i)
		if err := createUNCVolume(rt, s.volUNC[i], *s, m, hasRO(mopts)); err != nil {
			_ = removeUNCVolumes(rt, name)
			return err
		}
	}
	return nil
}

// usesUNC は、ネットワーク上のパスのボリュームを使うかを返す。
func (s Spec) usesUNC() bool {
	if s.UNC != nil {
		return true
	}
	for _, m := range s.VolUNC {
		if m != nil {
			return true
		}
	}
	return false
}

// removeUNCVolumes はコンテナ name のネットワーク上のパスのボリューム（<name>-unc と <name>-unc-<番号>）を消す。
func removeUNCVolumes(rt *runtime.Runtime, name string) error {
	if rt.Windows {
		return nil
	}
	// 一覧を取れないランタイムでは何もしない（ボリュームを作るのは docker だけ）
	out, err := rt.Output("volume", "ls", "-q", "--filter", "name="+UNCVolume(name))
	if err != nil {
		return nil
	}
	for _, v := range strings.Fields(out) {
		if v != UNCVolume(name) && !strings.HasPrefix(v, UNCVolume(name)+"-") {
			continue
		}
		if err := rt.Quiet("volume", "rm", "-f", v); err != nil {
			return fmt.Errorf("ボリューム %s を消せません: %w", v, err)
		}
	}
	return nil
}

// Remove はコンテナを消す。ネットワーク上のパスのボリュームがあれば、それも消す
// （ボリュームの設定にパスワードが残っているため）。
func Remove(rt *runtime.Runtime, name string) error {
	if err := rt.Quiet("rm", "-f", name); err != nil {
		return err
	}
	// あるボリュームだけ消す（ランタイムによっては、無いボリュームの rm -f が失敗するため）
	return removeUNCVolumes(rt, name)
}
