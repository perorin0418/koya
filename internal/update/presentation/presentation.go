// Package presentation は、本体の更新（update）の区切りの表示層を持つ。
// koya self-update のオプションの読み方と使い方の文、koya version の出し方、起動時のお知らせと古い実行ファイルの片付けの入口を受け持つ。
package presentation

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/perorin0418/koya/internal/update/application"
)

// SelfUpdateUsage は koya self-update の使い方（AC-0012-17）。
const SelfUpdateUsage = "使い方: koya self-update [--check] [--force]\n\n" +
	"GitHub Releases から koya の最新版を取ってきて、今の実行ファイルと入れ替えます。\n\n" +
	"  --check   新しい版があるかを確かめるだけで、入れ替えない\n" +
	"  --force   最新版と同じ版や、版が分からない（開発版の）場合も入れ替える\n"

// ErrHelpShown は、オプションでヘルプを求められ、使い方を標準出力に出したことを表す（入口は何も出さずに終了コード 0 で終わる）。
var ErrHelpShown = errors.New("help shown")

// Runner は koya self-update の入れ替えを行うもの（本物は application.SelfUpdateService。検査では差し替える）。
type Runner interface {
	Run(check, force bool) error
}

// SelfUpdate は koya self-update のオプションを読み（REQ-0012-06）、本体の更新を行う。
// embedded は -X main.version の値、apiBase は -X main.apiBase の値。
func SelfUpdate(args []string, embedded, apiBase string) error {
	return selfUpdate(args, os.Stdout, func() Runner {
		return application.NewSelfUpdateService(application.CurrentVersion(embedded), apiBase)
	})
}

func selfUpdate(args []string, stdout io.Writer, newRunner func() Runner) error {
	fs := flag.NewFlagSet("self-update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	check := fs.Bool("check", false, "")
	force := fs.Bool("force", false, "")
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(stdout, SelfUpdateUsage)
				return ErrHelpShown
			}
			return fmt.Errorf("%v\n\n%s", err, SelfUpdateUsage)
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	if len(pos) > 0 {
		return errors.New(SelfUpdateUsage)
	}
	return newRunner().Run(*check, *force)
}

// VersionLine は koya version で出す行（「koya <版>」。REQ-0001-04・INV-0402）。
func VersionLine(embedded string) string {
	return "koya " + string(application.CurrentVersion(embedded))
}

// Notice は新しい版のお知らせの文を返す（POL-0402。入口が問い合わせると決めたときだけ呼ぶ）。
func Notice(embedded, apiBase string) (string, bool) {
	n, ok := application.NewNoticeService(apiBase).Notice(application.CurrentVersion(embedded))
	return string(n), ok
}

// Cleanup は古い実行ファイル <実行ファイル>.old を片付ける（INV-0408。入口が起動のたびに 1 回頼む）。
func Cleanup() { application.Cleanup() }
