// Package domain は、コンテナエンジン（engine）の区切りの業務の規則を持つ。
// エンジン（podman・docker・nerdctl・Windows コンテナ用の dockerd）ごとの違いを、ここに閉じる。
// 外の機能（コマンドの実行・OS の操作）には依存せず、引数の組み立てと、出力の読み方だけを持つ。
package domain

import "strings"

// 上流（隔離環境・プロファイル）から受け取る値。規約は上流と同じにする（変換しない）。

// WorkDir はホストの作業ディレクトリの絶対パス（host-absolute-path）。
// 目印 koya.workdir に、この文字列をそのまま入れる（FLOW-0001 の E2E-0019）。
type WorkDir string

// ContainerName はコンテナの名前（koya-<プロファイル>-<ディレクトリ名>-<ハッシュ>。決め方は隔離環境）。
type ContainerName string

// ContentHash はプロファイルの内容のハッシュ（SHA-256 の 16 進の先頭 16 文字。決め方はプロファイル）。
type ContentHash string

// CreationOptions は作成時の設定の文字列（目印 koya.opts の値。作り方は隔離環境の E2E-0013）。
// エンジンは中身を読まず、目印に記録して読み戻すだけにする。
type CreationOptions string

// ContainerTarget はコンテナの系統（Linux コンテナか Windows コンテナか）。
type ContainerTarget int

const (
	// LinuxTarget は Linux コンテナ。
	LinuxTarget ContainerTarget = iota
	// WindowsTarget は Windows コンテナ。
	WindowsTarget
)

// ContainerUser はコンテナの中のユーザー（決め方は隔離環境の FLOW-0002）。
// Windows コンテナでは Name と Home だけを使う。
type ContainerUser struct {
	Name string
	UID  int
	GID  int
	Home string
}

// WindowsBase は Windows コンテナのベースイメージのタグと分離方式（決め方はプロファイルの INV-0112。エンジンでは判定し直さない）。
type WindowsBase struct {
	Tag       string
	Isolation string // process か hyperv
}

// 目印のキー（FLOW-0010 の E2E-0026）。
const (
	LabelManaged = "koya.managed"
	LabelProfile = "koya.profile"
	LabelWorkdir = "koya.workdir"
	LabelHash    = "koya.hash"
	LabelOpts    = "koya.opts"
	LabelOneshot = "koya.oneshot"
	LabelHome    = "koya.home"
	LabelSession = "koya.session"
)

// ManagedFilter は koya のものだけに絞る --filter の引数。
var ManagedFilter = []string{"--filter", "label=" + LabelManaged + "=true"}

// Labels はコンテナに記録する目印（docker-labels。値は隔離環境の INV-0002）。
type Labels struct {
	Profile string
	WorkDir WorkDir
	Hash    ContentHash
	Opts    CreationOptions
}

// Args は目印を --label の引数にする（koya.managed・koya.profile・koya.workdir・koya.hash・koya.opts の順）。
func (l Labels) Args() []string {
	return []string{
		"--label", LabelManaged + "=true",
		"--label", LabelProfile + "=" + l.Profile,
		"--label", LabelWorkdir + "=" + string(l.WorkDir),
		"--label", LabelHash + "=" + string(l.Hash),
		"--label", LabelOpts + "=" + string(l.Opts),
	}
}

// labelValue は inspect で読んだ目印の値を整える。<no value> は空にする。
func labelValue(v string) string {
	if v == "<no value>" {
		return ""
	}
	return v
}

// trimLabelValue はイメージの目印の値を読む（前後の空白を取り、<no value> は空にする。POL-0317）。
func trimLabelValue(out string) string {
	return labelValue(strings.TrimSpace(out))
}
