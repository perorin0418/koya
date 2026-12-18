// Package presentation は、プロファイル（profile）の区切りの表示層を持つ。
// koya profiles・koya build・koya image ls・koya image prune の中身（表の作り方と知らせ）を受け持つ。
// オプションの読み方と --win・--linux の検査、image の 2 つ目の引数の振り分けは入口（cmd/koya）が行う（environment の POL-0016）。
package presentation

import (
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/profile/application"
	"github.com/perorin0418/koya/internal/profile/domain"
)

// Commands はプロファイルの表示層が使うエンジンと出力先（検査では差し替える）。
type Commands struct {
	// ConfigDir は koya の設定ディレクトリ（利用者のプロファイルの置き場所の親。決まらなければ空）。
	ConfigDir string
	Host      application.Host
	// LinuxEngine は Linux コンテナ用のエンジンを探す。
	LinuxEngine func() (*engapp.Engine, error)
	// EnsureWindowsEngine は Windows コンテナ用のデーモンを入れて起動し、つなぐ（koya build --win）。
	EnsureWindowsEngine func(base func() (engdomain.WindowsBase, error)) (*engapp.Engine, error)
	// AttachWindowsEngine は入れも起動もせずに、起動中のデーモンにつなぐ（koya profiles・image ls・image prune の --win）。
	AttachWindowsEngine func() (*engapp.Engine, error)
	Stdout              io.Writer
	Stderr              io.Writer
}

// NewCommands は本物のエンジンと標準出力・標準エラーを使う Commands を返す。
func NewCommands(configDir string) *Commands {
	daemon := engapp.NewDaemonService()
	return &Commands{
		ConfigDir:   configDir,
		Host:        application.Host{HostBuild: daemon.HostBuild, Getenv: os.Getenv},
		LinuxEngine: func() (*engapp.Engine, error) { return engapp.DetectEngine(os.Getenv) },
		EnsureWindowsEngine: func(base func() (engdomain.WindowsBase, error)) (*engapp.Engine, error) {
			return daemon.Ensure(base)
		},
		AttachWindowsEngine: daemon.Attach,
		Stdout:              os.Stdout,
		Stderr:              os.Stderr,
	}
}

func targetOf(win bool) domain.ContainerTarget {
	if win {
		return domain.WindowsTarget
	}
	return domain.LinuxTarget
}

// connect は入れも起動もせずにエンジンにつなぐ（Linux はエンジンを探す）。
func (c *Commands) connect(win bool) (*engapp.Engine, error) {
	if win {
		return c.AttachWindowsEngine()
	}
	return c.LinuxEngine()
}

func newTable(w io.Writer) *tabwriter.Writer { return tabwriter.NewWriter(w, 0, 0, 2, ' ', 0) }

func writeRow(tw *tabwriter.Writer, cells []string) {
	for i, cell := range cells {
		if i > 0 {
			fmt.Fprint(tw, "\t")
		}
		fmt.Fprint(tw, cell)
	}
	fmt.Fprintln(tw)
}

// Profiles は koya profiles の表を標準出力に、利用者のプロファイルの置き場所を標準エラーに出す（REQ-0003-11・REQ-0003-12）。
func (c *Commands) Profiles(win bool) error {
	rows, userDir, err := application.ProfilesListing(targetOf(win), c.ConfigDir, c.Host, func() (*engapp.Engine, error) { return c.connect(win) })
	if err != nil {
		return err
	}
	tw := newTable(c.Stdout)
	writeRow(tw, []string{"NAME", "SOURCE", "BASE", "IMAGE"})
	for _, r := range rows {
		writeRow(tw, r.Cells())
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(c.Stderr, "\n%s\n", domain.UserProfileLocation(userDir))
	return nil
}

// Build は koya build の中身（POL-0103・REQ-0003-13）。names が空なら全プロファイルをビルドし直す。
func (c *Commands) Build(win, noCache bool, names []string) error {
	var e *engapp.Engine
	var err error
	settings := domain.LinuxSettings()
	if win {
		var base domain.WindowsBase
		e, err = c.EnsureWindowsEngine(func() (engdomain.WindowsBase, error) {
			b, err := c.Host.WindowsBase()
			base = b
			return engdomain.WindowsBase{Tag: b.Tag, Isolation: b.Isolation}, err
		})
		settings = domain.WindowsSettings(base)
	} else {
		e, err = c.LinuxEngine()
	}
	if err != nil {
		return err
	}
	images := application.NewImageService(application.NewStore(settings, c.ConfigDir), e, noCache)
	images.Stderr = c.Stderr
	return images.BuildAll(names)
}

// ImageLs は koya image ls の表を標準出力に出す（POL-0106・REQ-0003-15）。イメージが無ければ標準エラーに知らせる。
func (c *Commands) ImageLs(win bool) error {
	e, err := c.connect(win)
	if err != nil {
		return err
	}
	lines, err := application.ListImageLines(e)
	if err != nil {
		return err
	}
	if len(lines) == 0 {
		fmt.Fprintln(c.Stderr, domain.NoImagesMessage)
		return nil
	}
	tw := newTable(c.Stdout)
	fmt.Fprintln(tw, "IMAGE\tID\tSIZE\tCREATED")
	for _, l := range lines {
		fmt.Fprintln(tw, l)
	}
	return tw.Flush()
}

// ImagePrune は koya image prune の中身（POL-0105・REQ-0003-19）。
func (c *Commands) ImagePrune(win bool) error {
	e, err := c.connect(win)
	if err != nil {
		return err
	}
	return application.Prune(e, c.Host, func(s domain.TargetSettings) *application.Store {
		return application.NewStore(s, c.ConfigDir)
	}, c.Stderr)
}
