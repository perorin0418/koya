// Package presentation は、コンテナエンジン（engine）の区切りの表示層を持つ。
// koya win の 2 つ目の引数（status・setup・uninstall・_install・_start・_uninstall）の中身と、詳細ログの切り替えを受け持つ。
// 2 つ目の引数の振り分けの前の読み方（--log・--user の読み方と --log の向け先）は入口（cmd/koya）が行う（environment の POL-0016）。
package presentation

import (
	"fmt"
	"io"
	"os"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	"github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/engine/infrastructure"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

// EnableVerbose は詳細ログを有効にする（入口が --verbose を取り除いたとき。POL-0311）。
func EnableVerbose() { infrastructure.Verbose = true }

// Daemon は koya win が使う Windows コンテナ用のデーモンの操作（本物は engapp.DaemonService。検査では差し替える）。
type Daemon interface {
	Status(baseFor func(build int) (domain.WindowsBase, error)) string
	Ensure(base func() (domain.WindowsBase, error)) (*engapp.Engine, error)
	RequestUninstall() error
	Install(user string) error
	Start() error
	Uninstall() error
	HostBuild() (int, error)
}

// daemon は engapp.DaemonService に HostBuild を足したもの。
type daemon struct{ *engapp.DaemonService }

func (d daemon) HostBuild() (int, error) { return d.DaemonService.HostBuild() }

// NewDaemon は本物の OS の操作を使うデーモンを返す。標準エラーの向け先を変えたあと（--log）に呼ぶ。
func NewDaemon() Daemon { return daemon{engapp.NewDaemonService()} }

// Win は koya win <sub> の中身を実行する（REQ-0011-06・REQ-0011-09〜14）。user は --user の値。
func Win(d Daemon, sub, user string, getenv func(string) string, stdout, stderr io.Writer) error {
	baseFor := func(build int) (domain.WindowsBase, error) {
		b, err := profdomain.BaseFor(build, getenv)
		return domain.WindowsBase{Tag: b.Tag, Isolation: b.Isolation}, err
	}
	var err error
	switch sub {
	case "status":
		fmt.Fprint(stdout, d.Status(baseFor))
	case "setup":
		base := func() (domain.WindowsBase, error) {
			build, err := d.HostBuild()
			if err != nil {
				return domain.WindowsBase{}, err
			}
			return baseFor(build)
		}
		if _, err = d.Ensure(base); err == nil {
			fmt.Fprintln(stderr, "koya: Windows コンテナ用のデーモンを使えます")
		}
	case "uninstall":
		err = d.RequestUninstall()
	case "_install":
		err = d.Install(user)
	case "_start":
		err = d.Start()
	case "_uninstall":
		err = d.Uninstall()
	default:
		err = fmt.Errorf("koya win %s というコマンドはありません（koya help win）", sub)
	}
	return err
}

// RunWin は本物のデーモンで koya win <sub> を実行する。
func RunWin(sub, user string) error {
	return Win(NewDaemon(), sub, user, os.Getenv, os.Stdout, os.Stderr)
}
