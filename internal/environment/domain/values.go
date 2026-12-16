// Package domain は、隔離環境（environment）の区切りの業務の規則を持つ。
// 作業ディレクトリ・プロファイル・コンテナの名前・作成時の設定・ユーザー・パスの変換・セッション・表示の文言を決め、
// エンジン・プロファイル・本体の更新・OS の操作には依存しない（外の機能は引数の関数で受け取る）。
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// 区切りをまたぐ値。規約は相手の区切り（engine・profile・update）と同じキー・値にする（変換しない）。

// WorkDir はホストの作業ディレクトリの絶対パス（host-absolute-path。FLOW-0001 の E2E-0019）。
type WorkDir string

// ContentHash はプロファイルの内容のハッシュ（SHA-256 の 16 進の先頭 16 文字。決め方はプロファイル）。
type ContentHash string

// ContainerName はコンテナの名前（koya-container-name。E2E-0012）。
type ContainerName string

// ContainerTarget はコンテナの系統（Linux コンテナか Windows コンテナか。POL-0012）。
type ContainerTarget int

const (
	// LinuxTarget は Linux コンテナ（既定）。
	LinuxTarget ContainerTarget = iota
	// WindowsTarget は Windows コンテナ（--win）。
	WindowsTarget
)

// TargetOf は --win を付けたかから系統を返す。
func TargetOf(win bool) ContainerTarget {
	if win {
		return WindowsTarget
	}
	return LinuxTarget
}

// ContainerUser はコンテナの中のユーザー（FLOW-0002）。Windows コンテナでは Name と Home だけを使う。
type ContainerUser struct {
	Name string
	UID  int
	GID  int
	Home string
}

// Labels はコンテナに記録する目印（docker-labels。INV-0002）。
type Labels struct {
	Profile string
	WorkDir WorkDir
	Hash    ContentHash
	Opts    string // 作成時の設定の文字列（CreationOptions.Key）
}

// OneshotLabel は使い捨ての隔離環境に足す目印（INV-0012）。
const OneshotLabel = "koya.oneshot=true"

// SessionName はセッションの名前（tmux-session-name。INV-0014）。
type SessionName string

// ProfileDefaults はプロファイルが決める既定（永続ホーム・セッションを使うか。REL-0003）。
type ProfileDefaults struct {
	Home    bool
	Session bool
}

// WindowsBase は Windows コンテナのベースイメージのタグと分離方式（決め方はプロファイル）。
type WindowsBase struct {
	Tag       string
	Isolation string
}

// UpdateNotice は新しい版のお知らせの 1 行（本体の更新が決める。入口が出す。POL-0011）。
type UpdateNotice string

// EngineTraits はエンジンの性質（REL-0005。判定はエンジン）。
type EngineTraits struct {
	Kind               string // podman・docker・nerdctl
	Rootless           bool
	Windows            bool
	RunsAsRoot         bool // コンテナの中で UID 0 として動かすか
	CanCreateUncVolume bool
}

// DoodResult は、エンジンから受け取った DooD の結果のうち、隔離環境が表示に使うもの（REL-0005。POL-0007）。
// ソケットの引数はエンジンが組むので、ここには持たない。
type DoodResult struct {
	Kind    string // podman・docker・nerdctl
	Socket  string // マウント元のソケット
	Target  string // コンテナの中のソケットの場所
	Warning string
	// 作った後の結果。
	Checked    bool
	HasCommand bool
	Package    string // 無いときに案内するパッケージ
}

// ContainerState はエンジンから読み戻したコンテナの状態と目印（REL-0005）。
type ContainerState struct {
	Name    ContainerName
	Profile string
	WorkDir WorkDir
	Status  string
	Hash    ContentHash
	Opts    string
}

// Running は起動中か（状態の値がちょうど running）を返す。
func (s ContainerState) Running() bool { return s.Status == "running" }

// --- コンテナの名前（E2E-0012・REQ-0004-13） ---

// NewContainerName はプロファイルと作業ディレクトリからコンテナの名前を決める（INV-0001）。
// ディレクトリ名は、この koya が動く OS のパスの規則（Go の filepath.Base）で取る。
func NewContainerName(profile string, wd WorkDir) ContainerName {
	return NewContainerNameFor(PathOps{Base: filepath.Base}, profile, wd)
}

// NewContainerNameFor は、ディレクトリ名を ops のパスの規則（ops.Base）で取って、コンテナの名前を決める（INV-0001）。
// 検査では、Linux の機械で Windows の規則を渡せる。
func NewContainerNameFor(ops PathOps, profile string, wd WorkDir) ContainerName {
	sum := sha256.Sum256([]byte(wd))
	return ContainerName("koya-" + profile + "-" + dirLabel(ops.Base(string(wd))) + "-" + hex.EncodeToString(sum[:])[:8])
}

func dirLabel(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if len(out) > 30 {
		out = out[:30]
	}
	if out == "" {
		out = "root"
	}
	return out
}

// OneShotName は使い捨ての隔離環境の名前（<コンテナの名前>-tmp<プロセス ID>。INV-0012）。
func OneShotName(name ContainerName, pid int) ContainerName {
	return ContainerName(string(name) + "-tmp" + strconv.Itoa(pid))
}

// --- 作成時の設定（E2E-0013・REQ-0004-20） ---

// CreationOptions は作成時の設定（koya-opts。Key で目印 koya.opts の文字列にする）。
type CreationOptions struct {
	Net      string
	ReadOnly bool
	Env      []string
	Ports    []string
	Volumes  []string // 利用者が書いたままの -v の値
	Home     string   // 永続ホームのホストのディレクトリ（使わなければ空）
	PkgCache string   // パッケージのキャッシュのホストのディレクトリ（使わなければ空）
	GPU      bool
	Dood     bool
}

// Key は作成時の設定の文字列（目印 koya.opts の値）を返す。
func (o CreationOptions) Key() string {
	var parts []string
	if o.Net != "" {
		parts = append(parts, "net="+o.Net)
	}
	if o.ReadOnly {
		parts = append(parts, "ro")
	}
	add := func(prefix string, vs []string) {
		s := append([]string(nil), vs...)
		sort.Strings(s)
		for _, v := range s {
			parts = append(parts, prefix+"="+v)
		}
	}
	add("e", o.Env)
	add("p", o.Ports)
	add("v", o.Volumes)
	if o.Home != "" {
		parts = append(parts, "home="+o.Home)
	}
	if o.PkgCache != "" {
		parts = append(parts, "pkg-cache="+o.PkgCache)
	}
	if o.GPU {
		parts = append(parts, "gpu")
	}
	if o.Dood {
		parts = append(parts, "dood")
	}
	return strings.Join(parts, ";")
}

// HomeOf は koya.opts の文字列から、最初の home= の値を取り出す（無ければ空）。
func HomeOf(opts string) string {
	for _, p := range strings.Split(opts, ";") {
		if v, ok := strings.CutPrefix(p, "home="); ok {
			return v
		}
	}
	return ""
}

// GPUOf は koya.opts の文字列を ; で分けた中に、ちょうど gpu があるかを返す。
func GPUOf(opts string) bool {
	for _, p := range strings.Split(opts, ";") {
		if p == "gpu" {
			return true
		}
	}
	return false
}
