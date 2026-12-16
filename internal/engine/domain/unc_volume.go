package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// UncVolumeState は共有フォルダーのボリュームの状態。
type UncVolumeState string

const (
	UncVolumeCreated UncVolumeState = "created"
	UncVolumeRemoved UncVolumeState = "removed" // 終わりの状態
)

// UncShare は、共有フォルダーとしてつなぐもの 1 つの資格情報（隔離環境が集めたもの。environment の POL-0008）。
type UncShare struct {
	Addr     string // サーバーの IP アドレス（Windows で調べたもの）
	Share    string // 共有名
	Rest     string // 共有の下のパス（/ 区切り、先頭と末尾の / なし。共有そのものなら空）
	User     string
	Domain   string // 空ならなし
	Password string
}

// UncVolume は共有フォルダーの CIFS のボリューム（集約。状態は created→removed）。
// いつ作り、いつ消すかは隔離環境が決める（environment の INV-0009・INV-0010）。ここには作り方・消し方を持つ。
type UncVolume struct {
	Name     string  // <コンテナの名前>-unc か <コンテナの名前>-unc-<番号>
	WorkDir  WorkDir // 目印 koya.workdir（-v のボリュームでも作業ディレクトリ）
	Share    UncShare
	UID, GID int
	ReadOnly bool
	state    UncVolumeState
}

// UncVolumeName は作業ディレクトリのボリュームの名前（E2E-0017）。
func UncVolumeName(container ContainerName) string { return string(container) + "-unc" }

// ExtraUncVolumeName は -v のボリュームの名前。n は、すべての -v の中で何番目か（1 から）。
func ExtraUncVolumeName(container ContainerName, n int) string {
	return UncVolumeName(container) + "-" + strconv.Itoa(n)
}

// CheckUncVolume は、エンジンが共有フォルダーのボリュームを作れるかを確かめる（INV-0306・REQ-0010-03）。
func CheckUncVolume(t EngineTraits) error {
	if t.Windows {
		return errors.New("ネットワーク上のパス（\\\\server\\share）は --win（Windows コンテナ）では使えません。ローカルのドライブで実行するか、Linux コンテナで使ってください")
	}
	if t.Kind != Docker {
		return fmt.Errorf("ネットワーク上のパス（\\\\server\\share）は docker でだけ使えます（今のランタイム: %s。KOYA_RUNTIME=docker で切り替えられます）", t.Kind)
	}
	return nil
}

// NewUncVolume は、作るボリュームを決める（INV-0306・INV-0307）。まだ作っていない（Create で created になる）。
// uid・gid は、コンテナの中で UID 0 として動かすなら 0・0、そうでなければユーザーの UID・GID。
func NewUncVolume(t EngineTraits, name string, workdir WorkDir, share UncShare, user ContainerUser, readOnly bool) (*UncVolume, error) {
	if err := CheckUncVolume(t); err != nil {
		return nil, err
	}
	uid, gid := user.UID, user.GID
	if t.RunsAsRoot {
		uid, gid = 0, 0
	}
	return &UncVolume{Name: name, WorkDir: workdir, Share: share, UID: uid, GID: gid, ReadOnly: readOnly}, nil
}

// HasReadOnly は -v のマウントのオプション（3 つ目の欄）を , で分けた中に、ちょうど ro があるかを返す（INV-0307）。
func HasReadOnly(options string) bool {
	for _, o := range strings.Split(options, ",") {
		if o == "ro" {
			return true
		}
	}
	return false
}

// State は今の状態（作る前は空）。
func (v *UncVolume) State() UncVolumeState { return v.state }

// RemoveStaleArgs は、作る前に同じ名前の古いボリュームを消す volume rm -f の引数（INV-0307。結果は見ない）。
func (v *UncVolume) RemoveStaleArgs() []string {
	return []string{"volume", "rm", "-f", v.Name}
}

// CreateArgs はボリュームを作る volume create の引数（INV-0307）。password は詳細ログで伏せられるよう最後に置く。
func (v *UncVolume) CreateArgs() []string {
	s := v.Share
	o := []string{"addr=" + s.Addr, "username=" + escapeCIFS(s.User)}
	if s.Domain != "" {
		o = append(o, "domain="+escapeCIFS(s.Domain))
	}
	o = append(o, "uid="+strconv.Itoa(v.UID), "gid="+strconv.Itoa(v.GID), "vers=3.0")
	if v.ReadOnly {
		o = append(o, "ro")
	}
	o = append(o, "password="+escapeCIFS(s.Password))
	device := "//" + s.Addr + "/" + s.Share
	if s.Rest != "" {
		device += "/" + s.Rest
	}
	return []string{"volume", "create", "--driver", "local",
		"--label", LabelManaged + "=true",
		"--label", LabelWorkdir + "=" + string(v.WorkDir),
		"--opt", "type=cifs",
		"--opt", "device=" + device,
		"--opt", "o=" + strings.Join(o, ","),
		v.Name}
}

// Created は作れたことを記録する（create。最初の状態は created）。
func (v *UncVolume) Created() { v.state = UncVolumeCreated }

// Removed は消したことを記録する（remove。created → removed）。
func (v *UncVolume) Removed() error { return v.toRemoved("remove") }

// RemovedOutsideKoya は koya の外で消されたことを記録する（removed_outside_koya。created → removed）。
func (v *UncVolume) RemovedOutsideKoya() error { return v.toRemoved("removed_outside_koya") }

func (v *UncVolume) toRemoved(cmd string) error {
	if v.state != UncVolumeCreated {
		return fmt.Errorf("ボリューム %s は %s の前の状態にありません（状態: %q）", v.Name, cmd, v.state)
	}
	v.state = UncVolumeRemoved
	return nil
}

// CreateUncVolumeError は作るのに失敗したときのエラー（旧版の文）。server は共有フォルダーのサーバー名。
func CreateUncVolumeError(server, share string, err error) error {
	return fmt.Errorf("ネットワーク上のパス \\\\%s\\%s のボリュームを作れません: %w", server, share, err)
}

// UncVolumeListArgs は、コンテナのボリュームを探す volume ls の引数（INV-0308）。
func UncVolumeListArgs(container ContainerName) []string {
	return []string{"volume", "ls", "-q", "--filter", "name=" + UncVolumeName(container)}
}

// UncVolumesToRemove は volume ls の出力のうち、消すもの（<名前>-unc と <名前>-unc- で始まるもの）を出力の順に返す（INV-0308）。
func UncVolumesToRemove(container ContainerName, lsOutput string) []string {
	base := UncVolumeName(container)
	var out []string
	for _, v := range strings.Fields(lsOutput) {
		if v == base || strings.HasPrefix(v, base+"-") {
			out = append(out, v)
		}
	}
	return out
}

// RemoveUncVolumeArgs はボリュームを消す volume rm -f の引数。
func RemoveUncVolumeArgs(volume string) []string { return []string{"volume", "rm", "-f", volume} }

// RemoveUncVolumeError はボリュームを消せなかったときのエラー（REQ-0010-11 の (4)）。
func RemoveUncVolumeError(volume string, err error) error {
	return fmt.Errorf("ボリューム %s を消せません: %w", volume, err)
}

// escapeCIFS は CIFS のマウントオプションの値の , を ,, にする。
func escapeCIFS(s string) string { return strings.ReplaceAll(s, ",", ",,") }
