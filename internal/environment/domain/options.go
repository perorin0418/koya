package domain

import (
	"errors"
	"fmt"
	"strings"
)

// SessionFlag は koya run の --session（値の無い --session と --session=<値> の両方を受け付ける。REQ-0006-01）。
// Go の flag パッケージの flag.Value（真偽のオプション）として使える。
type SessionFlag struct {
	Enabled bool   // 有効か
	Name    string // 有効のときの名前（空なら名前なし）
	Given   bool   // 値を問わず 1 度でも書いたか（--session を指定した）
}

func (f *SessionFlag) String() string   { return f.Name }
func (f *SessionFlag) IsBoolFlag() bool { return true }

// Set は --session の値を読む。true は有効・名前なし、false は無効、それ以外は有効・その値を名前とする。
func (f *SessionFlag) Set(v string) error {
	f.Given = true
	switch v {
	case "true":
		f.Enabled, f.Name = true, ""
	case "false":
		f.Enabled, f.Name = false, ""
	default:
		f.Enabled, f.Name = true, v
	}
	return nil
}

// RunFlags は、koya run のオプションのうち、組み合わせを確かめるもの（POL-0015）。
type RunFlags struct {
	Profiles   []string // 位置引数
	Session    SessionFlag
	NoSession  bool
	Home       bool
	NoHome     bool
	GPU        bool
	NoGPU      bool
	Win        bool
	Linux      bool
	Dood       bool
	PkgCache   bool
	NoPkgCache bool
	HomeScope  string
}

// CheckRunFlags は、オプションの組み合わせを POL-0015 の順に確かめ、最初に当たったものをエラーにする。
func CheckRunFlags(f RunFlags) error {
	switch {
	case len(f.Profiles) > 1:
		return fmt.Errorf("プロファイルは1つだけ指定できます（コマンドは -- の後ろに書きます）: %s", strings.Join(f.Profiles, " "))
	case f.Session.Enabled && f.NoSession:
		return errors.New("--session と --no-session は同時に指定できません")
	case f.Home && f.NoHome:
		return errors.New("--home と --no-home は同時に指定できません")
	case f.GPU && f.NoGPU:
		return errors.New("--gpu と --no-gpu は同時に指定できません")
	case f.GPU && f.Win:
		return errors.New("--gpu は --win（Windows コンテナ）では使えません")
	case f.Dood && f.Win:
		return errors.New("--dood は --win（Windows コンテナ）では使えません")
	case f.PkgCache && f.NoPkgCache:
		return errors.New("--pkg-cache と --no-pkg-cache は同時に指定できません")
	case f.PkgCache && f.Win:
		return errors.New("--pkg-cache は --win（Windows コンテナ）では使えません")
	case f.HomeScope != "" && f.HomeScope != "shared" && f.HomeScope != "project":
		return errors.New("--home-scope は shared か project です")
	}
	return nil
}

// UseHome は永続ホームを使うかを決める（E2E-0015・REQ-0004-10）。
// configEnabled は設定ファイルの home.enable で使うと決めたか、label はプロファイルが決める既定を読むもの（configEnabled が偽のときだけ呼ぶ）。
func UseHome(configEnabled bool, label func() bool, home, noHome bool) bool {
	use := configEnabled || label()
	if home {
		use = true
	} else if noHome {
		use = false
	}
	return use
}

// HomeScope は永続ホームの単位（--home-scope が空でなければそれ、空なら設定ファイルの home.scope）。
func HomeScope(flag, config string) string {
	if flag != "" {
		return flag
	}
	return config
}

// UsePkgCache はパッケージのキャッシュを使うかを決める（E2E-0016・INV-0020・REQ-0004-12）。
func UsePkgCache(config, flag, noFlag, win bool) bool {
	return (config || flag) && !noFlag && !win
}

// GpuModeFor は GPU の方式を決める（POL-0006・REQ-0008-02）。
func GpuModeFor(gpu, noGPU, win bool, config GpuMode) GpuMode {
	switch {
	case gpu:
		return GpuOn
	case noGPU || win:
		return GpuOff
	}
	return config
}

// ExistingGpu は、既存のコンテナに入るときに GPU を渡すとみなすかを決める（REQ-0008-03。デバイスは探さない）。
func ExistingGpu(mode GpuMode, createdOpts string) bool {
	return mode == GpuOn || (mode == GpuAuto && GPUOf(createdOpts))
}
