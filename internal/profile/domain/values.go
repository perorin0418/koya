// Package domain は、プロファイル（profile）の区切りの業務の規則を持つ。
// プロファイルの名前・探し方・内容・親・内容のハッシュ・イメージの用意と削除の決め方を持ち、
// ファイルの読み書きとエンジンの操作には依存しない（外の機能は引数の関数で受け取る）。
package domain

import "fmt"

// 区切りをまたぐ値。規約は相手の区切り（engine・environment）と同じキー・値にする（変換しない）。

// ContentHash はプロファイルの内容のハッシュ（SHA-256 の 16 進（小文字）の先頭 16 文字。sha256-hex16。INV-0111）。
type ContentHash string

// ContainerTarget はプロファイルの系統（Linux コンテナ用か Windows コンテナ用か。linux-or-windows）。
type ContainerTarget int

const (
	// LinuxTarget は Linux コンテナ用の系統。
	LinuxTarget ContainerTarget = iota
	// WindowsTarget は Windows コンテナ用の系統。
	WindowsTarget
)

// UserDirNames は利用者のプロファイルの置き場所の名前を、探す順に返す（INV-0103）。
// Linux コンテナ用は profiles-linux、次に旧名の profiles。Windows コンテナ用は profiles-win だけ。
func (t ContainerTarget) UserDirNames() []string {
	if t == WindowsTarget {
		return []string{"profiles-win"}
	}
	return []string{"profiles-linux", "profiles"}
}

// UserProfileDirs は利用者のプロファイルの置き場所を、探す順に返す（INV-0103・REQ-0003-02）。
// configDir は設定ディレクトリ（決まらなければ空で、そのときは置き場所も無い）。join はその OS の区切りでつなぐもの（filepath.Join）。
func UserProfileDirs(configDir string, t ContainerTarget, join func(elem ...string) string) []string {
	if configDir == "" {
		return nil
	}
	var dirs []string
	for _, n := range t.UserDirNames() {
		dirs = append(dirs, join(configDir, n))
	}
	return dirs
}

// WindowsBase は Windows コンテナのベースイメージのタグと分離方式（tag-isolation。INV-0112）。
type WindowsBase struct {
	Tag       string
	Isolation string // process か hyperv
}

// TargetSettings は系統ごとのビルドの設定（REQ-0003-14）。
// ビルドの引数（KEY=VALUE）は内容のハッシュにすべて入れ、Isolation はビルドの --isolation に渡す（Linux コンテナ用は空）。
type TargetSettings struct {
	Target    ContainerTarget
	BuildArgs []string
	Isolation string
}

// LinuxSettings は Linux コンテナ用の系統の設定（ビルドの引数もビルドのフラグも無い）。
func LinuxSettings() TargetSettings { return TargetSettings{Target: LinuxTarget} }

// WindowsSettings は Windows コンテナ用の系統の設定（ビルドの引数 BASE_TAG=<タグ>、--isolation <分離方式>）。
func WindowsSettings(b WindowsBase) TargetSettings {
	return TargetSettings{Target: WindowsTarget, BuildArgs: []string{"BASE_TAG=" + b.Tag}, Isolation: b.Isolation}
}

// Labels はプロファイルのイメージに付ける目印（docker-labels。koya.managed=true・koya.profile・koya.hash。INV-0109）。
type Labels struct {
	Profile string
	Hash    ContentHash
}

// BuildSpec はエンジンに渡すイメージの作り方（koya-build-spec。REL-0002）。
type BuildSpec struct {
	Image  string // localhost/koya/<名前>:latest
	Labels Labels
	// Files はプロファイルの内容（/ で区切った相対パス → 中身。INV-0104）。
	Files     map[string][]byte
	BuildArgs []string // ビルドに渡す引数（Dockerfile が ARG で宣言したもの。POL-0102）
	NoCache   bool
	Isolation string // Windows コンテナ用の --isolation（Linux コンテナ用は空）
}

// ImageState はエンジンが読み戻したイメージの目印（koya-image-state。REL-0006）。
// 値は engine の POL-0317 の読み方で読んだもの。空は目印が無いものとして扱う（INV-0110）。
type ImageState struct {
	Hash    ContentHash // 目印 koya.hash
	Home    string      // 目印 koya.home
	Session string      // 目印 koya.session
}

// ProfileDefaults はプロファイルが決める既定（永続ホーム・セッションを使うか。image-labels。INV-0115）。
type ProfileDefaults struct {
	Home    bool
	Session bool
}

// Defaults はイメージの目印から、プロファイルが決める既定を作る（INV-0115）。
// 値がちょうど true のときだけ「使う」（大文字・小文字を区別する。無い・空は「使わない」）。
func (s ImageState) Defaults() ProfileDefaults {
	return ProfileDefaults{Home: s.Home == "true", Session: s.Session == "true"}
}

// BaseFor はホストの Windows のビルド番号からベースイメージのタグと分離方式を決める（INV-0112・REQ-0011-03）。
// getenv で KOYA_WIN_BASE_TAG・KOYA_WIN_ISOLATION を読み、空でなければ置き換える。
func BaseFor(build int, getenv func(string) string) (WindowsBase, error) {
	var b WindowsBase
	switch {
	case build >= 26100:
		b = WindowsBase{"ltsc2025", "process"}
	case build >= 20348:
		b = WindowsBase{"ltsc2022", "process"}
	case build == 17763:
		b = WindowsBase{"ltsc2019", "process"}
	case build > 17763:
		b = WindowsBase{"ltsc2019", "hyperv"}
	}
	if v := getenv("KOYA_WIN_BASE_TAG"); v != "" {
		b.Tag = v
	}
	if v := getenv("KOYA_WIN_ISOLATION"); v != "" {
		if v != "process" && v != "hyperv" {
			return WindowsBase{}, fmt.Errorf("KOYA_WIN_ISOLATION は process か hyperv です（%q）", v)
		}
		b.Isolation = v
	}
	if b.Tag == "" || b.Isolation == "" {
		return WindowsBase{}, fmt.Errorf("この Windows（ビルド %d）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください", build)
	}
	return b, nil
}
