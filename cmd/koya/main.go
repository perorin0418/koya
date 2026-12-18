// koya はカレントディレクトリをマウントした用途別の隔離コンテナを起動して中に入るためのコマンド。
// このパッケージは隔離環境（environment）の表示層で、入口の振り分けと終わり方を受け持つ（POL-0016）。
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"

	engpres "github.com/perorin0418/koya/internal/engine/presentation"
	envapp "github.com/perorin0418/koya/internal/environment/application"
	envdomain "github.com/perorin0418/koya/internal/environment/domain"
	profpres "github.com/perorin0418/koya/internal/profile/presentation"
	updpres "github.com/perorin0418/koya/internal/update/presentation"
)

// version はビルド時に -ldflags "-X main.version=..." で埋め込む（版を決めるのは本体の更新。INV-0402）。
var version = ""

// apiBase は本体の更新が問い合わせる GitHub の API の基点（REQ-0012-07）。
// 受入基準では -ldflags "-X main.apiBase=<偽の API のサーバーの URL>/" で差し替える。
var apiBase = "https://api.github.com/"

// cleanupOld は古い実行ファイルの片付け（update の INV-0408。検査では差し替える）。
var cleanupOld = updpres.Cleanup

// step は入口の手順の区切りを知らせる（検査で順を確かめるため。本番では何もしない）。
var step = func(string) {}

func main() {
	os.Exit(realMain(os.Args[1:]))
}

// realMain は入口の手順を進め、終了コードを返す（POL-0016）。
func realMain(args []string) int {
	cleanupOld()
	return exitCode(run(args))
}

// exitCode はエラーから終了コードを決め、要るときは標準エラーに「koya: <エラーの文>」を出す（REQ-0001-06）。
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee envapp.ExitError
	if errors.As(err, &ee) {
		return int(ee)
	}
	if errors.Is(err, updpres.ErrHelpShown) {
		return 0
	}
	fmt.Fprintln(os.Stderr, "koya:", err)
	return 1
}

// stripVerbose は -- より前にある --verbose を取り除き、あれば詳細ログを有効にする（REQ-0001-02）。
// どのコマンドのどこに書いてもよいようにするため、各コマンドのフラグとは別に扱う。
func stripVerbose(args []string) []string {
	out := make([]string, 0, len(args))
	for i, a := range args {
		if a == "--" {
			return append(out, args[i:]...)
		}
		if a == "--verbose" {
			engpres.EnableVerbose()
			continue
		}
		out = append(out, a)
	}
	return out
}

func run(args []string) error {
	step("strip")
	args = stripVerbose(args)
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	cmd, rest := args[0], args[1:]
	notifyUpdate(cmd, rest)
	step("dispatch")
	switch cmd {
	case "run":
		return cmdRun(rest)
	case "attach":
		return cmdAttach(rest)
	case "ls", "list":
		return cmdLs(rest)
	case "container":
		return cmdContainer(rest)
	case "image":
		return cmdImage(rest)
	case "stop":
		return cmdStop(rest)
	case "rm":
		return cmdRm(rest)
	case "profiles":
		return cmdProfiles(rest)
	case "build":
		return cmdBuild(rest)
	case "self-update":
		return updpres.SelfUpdate(rest, version, apiBase)
	case "win":
		return cmdWin(rest)
	case "version", "--version":
		fmt.Println(updpres.VersionLine(version))
		return nil
	case "help", "-h", "--help":
		if len(rest) > 0 && rest[0] == "run" {
			fmt.Print(runUsage)
		} else if len(rest) > 0 && rest[0] == "config" {
			fmt.Print(configUsage)
		} else if len(rest) > 0 && rest[0] == "win" {
			fmt.Print(winUsage)
		} else if len(rest) > 0 && rest[0] == "container" {
			fmt.Print(containerUsage)
		} else if len(rest) > 0 && rest[0] == "image" {
			fmt.Print(imageUsage)
		} else {
			fmt.Print(usage)
		}
		return nil
	default:
		return fmt.Errorf("%q というコマンドはありません（koya help で一覧を表示）", cmd)
	}
}

// notifyUpdate は、新しい版が出ていれば標準エラーにお知らせする（POL-0011・REQ-0012-02）。
// 端末でないとき（スクリプトから呼ばれたとき）や、KOYA_NO_UPDATE_CHECK が設定されているときは何もしない。
func notifyUpdate(cmd string, rest []string) {
	switch cmd {
	case "self-update", "version", "--version", "help", "-h", "--help":
		return
	case "win":
		// 管理者権限で自分自身を実行するとき（_install など）は対象外
		if len(rest) > 0 && strings.HasPrefix(rest[0], "_") {
			return
		}
	}
	if os.Getenv("KOYA_NO_UPDATE_CHECK") != "" || !isTTY(os.Stderr) {
		return
	}
	if msg, ok := updpres.Notice(version, apiBase); ok {
		fmt.Fprintln(os.Stderr, "koya:", msg)
	}
}

// isTTY は f が端末（キャラクターデバイス）かを返す（POL-0005。Stat に失敗したら偽）。
func isTTY(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// multiFlag は複数回指定できるフラグ。
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// parseInterspersed はフラグと位置引数が混ざった引数を解析し、位置引数を返す（REQ-0001-07）。
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// flagErr はオプションを読めなかったときのエラーにする。ヘルプを求められたら使い方を出して終了コード 0 にする。
func flagErr(err error, help string) error {
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(help)
		return envapp.ExitError(0)
	}
	return fmt.Errorf("%v\n\n%s", err, help)
}

// newService は隔離環境の手順を進める Service を作る。
var newService = envapp.NewService

// configDir は koya の設定ディレクトリ（REQ-0002-01。プロファイルの利用者の置き場所の親）。
func configDir() string {
	return configDirFrom(os.Getenv, envdomain.PathOps{GOOS: goruntime.GOOS, Join: filepath.Join, Dir: filepath.Dir, Clean: filepath.Clean})
}

// configDirFrom は、環境変数 getenv と OS のパスの扱い ops から、environment の規則で設定ディレクトリを求める（検査で OS を外から渡す）。
func configDirFrom(getenv func(string) string, ops envdomain.PathOps) string {
	return envdomain.OSEnv{Getenv: getenv, Ops: ops}.ConfigDir()
}

func cmdRun(args []string) error {
	var command []string
	for i, a := range args {
		if a == "--" {
			command = args[i+1:]
			args = args[:i]
			break
		}
	}
	fs := newFlagSet("run")
	var o envapp.RunOptions
	var env, ports, vols multiFlag
	fs.StringVar(&o.Net, "net", "", "")
	fs.BoolVar(&o.ReadOnly, "ro", false, "")
	fs.Var(&env, "e", "")
	fs.Var(&ports, "p", "")
	fs.Var(&vols, "v", "")
	fs.BoolVar(&o.Rm, "rm", false, "")
	fs.BoolVar(&o.Home, "home", false, "")
	fs.BoolVar(&o.NoHome, "no-home", false, "")
	fs.StringVar(&o.HomeScope, "home-scope", "", "")
	fs.BoolVar(&o.GPU, "gpu", false, "")
	fs.BoolVar(&o.NoGPU, "no-gpu", false, "")
	fs.BoolVar(&o.Dood, "dood", false, "")
	fs.BoolVar(&o.PkgCache, "pkg-cache", false, "")
	fs.BoolVar(&o.NoPkgCache, "no-pkg-cache", false, "")
	fs.BoolVar(&o.Win, "win", false, "")
	fs.BoolVar(&o.Linux, "linux", false, "")
	fs.Var(&o.Session, "session", "")
	fs.BoolVar(&o.NoSession, "no-session", false, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagErr(err, runUsage)
	}
	o.Profiles = pos
	o.Env, o.Ports, o.Volumes = env, ports, vols
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "rm" && f.Name != "session" && f.Name != "no-session" && f.Name != "win" && f.Name != "linux" {
			o.OptsGiven = true
		}
	})
	o.Command = command
	return newService().Run(o)
}

func cmdAttach(args []string) error {
	fs := newFlagSet("attach")
	win := fs.Bool("win", false, "")
	linux := fs.Bool("linux", false, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagErr(err, attachUsage)
	}
	if len(pos) > 2 {
		return errors.New(attachUsage)
	}
	return newService().Attach(envapp.AttachOptions{Win: *win, Linux: *linux, Args: pos})
}

func cmdLs(args []string) error {
	fs := newFlagSet("ls")
	all := fs.Bool("a", false, "")
	win := fs.Bool("win", false, "")
	linux := fs.Bool("linux", false, "")
	if _, err := parseInterspersed(fs, args); err != nil {
		return flagErr(err, lsUsage)
	}
	return newService().List(envapp.ListOptions{All: *all, Win: *win, Linux: *linux})
}

func cmdStop(args []string) error {
	fs := newFlagSet("stop")
	win := fs.Bool("win", false, "")
	linux := fs.Bool("linux", false, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagErr(err, stopUsage)
	}
	return newService().Stop(envapp.TargetOptions{Win: *win, Linux: *linux, Profiles: pos})
}

func cmdRm(args []string) error {
	fs := newFlagSet("rm")
	force := fs.Bool("f", false, "")
	win := fs.Bool("win", false, "")
	linux := fs.Bool("linux", false, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagErr(err, rmUsage)
	}
	return newService().Remove(envapp.TargetOptions{Win: *win, Linux: *linux, Force: *force, Profiles: pos})
}

// cmdContainer は koya container <ls|stop|rm> を、koya ls・stop・rm に振り分ける（REQ-0001-13）。
func cmdContainer(args []string) error {
	if len(args) == 0 {
		fmt.Print(containerUsage)
		return nil
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "ls", "list":
		return cmdLs(rest)
	case "stop":
		return cmdStop(rest)
	case "rm":
		return cmdRm(rest)
	case "help", "-h", "--help":
		fmt.Print(containerUsage)
		return nil
	default:
		return fmt.Errorf("koya container %s というコマンドはありません\n\n%s", sub, containerUsage)
	}
}

// cmdImage は koya image <ls|rm|prune> を振り分ける（REQ-0001-14）。ls・prune はプロファイル、rm は隔離環境が受け持つ。
func cmdImage(args []string) error {
	if len(args) == 0 {
		fmt.Print(imageUsage)
		return nil
	}
	sub, rest := args[0], args[1:]
	fs := newFlagSet("image " + sub)
	win := fs.Bool("win", false, "")
	linux := fs.Bool("linux", false, "")
	force := fs.Bool("f", false, "")
	all := fs.Bool("a", false, "")
	pos, err := parseInterspersed(fs, rest)
	if err != nil {
		return flagErr(err, imageUsage)
	}
	if err := envdomain.CheckTarget(*win, *linux); err != nil {
		return err
	}
	switch sub {
	case "ls", "list":
		if len(pos) > 0 || *force || *all {
			return errors.New(imageUsage)
		}
		return profpres.NewCommands(configDir()).ImageLs(*win)
	case "rm":
		if *all == (len(pos) > 0) {
			return fmt.Errorf("消すプロファイルを指定するか、-a を付けてください\n\n%s", imageUsage)
		}
		return newService().RemoveImages(envapp.ImageRemoveOptions{Win: *win, All: *all, Force: *force, Profiles: pos})
	case "prune":
		if len(pos) > 0 || *force || *all {
			return errors.New(imageUsage)
		}
		return profpres.NewCommands(configDir()).ImagePrune(*win)
	case "help", "-h", "--help":
		fmt.Print(imageUsage)
		return nil
	default:
		return fmt.Errorf("koya image %s というコマンドはありません\n\n%s", sub, imageUsage)
	}
}

func cmdProfiles(args []string) error {
	fs := newFlagSet("profiles")
	win := fs.Bool("win", false, "")
	linux := fs.Bool("linux", false, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagErr(err, profilesUsage)
	}
	if err := envdomain.CheckTarget(*win, *linux); err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New(profilesUsage)
	}
	return profpres.NewCommands(configDir()).Profiles(*win)
}

func cmdBuild(args []string) error {
	fs := newFlagSet("build")
	noCache := fs.Bool("no-cache", false, "")
	win := fs.Bool("win", false, "")
	linux := fs.Bool("linux", false, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagErr(err, buildUsage)
	}
	if err := envdomain.CheckTarget(*win, *linux); err != nil {
		return err
	}
	return profpres.NewCommands(configDir()).Build(*win, *noCache, pos)
}

// cmdWin は Windows コンテナ用のデーモンを管理する（REQ-0001-15）。中身はエンジンの表示層が受け持つ。
// _install・_start・_uninstall は、koya が管理者権限で自分自身を実行するときに使う（--log に出力を書く）。
func cmdWin(args []string) (err error) {
	if len(args) == 0 {
		fmt.Print(winUsage)
		return nil
	}
	sub, rest := args[0], args[1:]
	fs := newFlagSet("win " + sub)
	logPath := fs.String("log", "", "")
	user := fs.String("user", "", "")
	pos, err := parseInterspersed(fs, rest)
	if err != nil {
		return flagErr(err, winUsage)
	}
	if len(pos) > 0 {
		return errors.New(winUsage)
	}
	if *logPath != "" {
		// 管理者権限で実行されたとき: 出力とエラーをログに書き、呼び出し元の koya に表示させる
		finish, ferr := redirectToLog(*logPath)
		if ferr != nil {
			return ferr
		}
		defer func() { finish(err) }()
	}
	return engpres.RunWin(sub, *user)
}

// redirectToLog は、すでにあるファイル path を追記で開き（無ければ作らない）、koya の標準エラーをそこへ向ける（REQ-0001-15）。
// 返す finish は、エラーがあれば「koya: <エラーの文>」をそのファイルに書いて閉じる（標準エラーは閉じたファイルのまま）。
// 詳細ログの出力先は起動したときの標準エラーのままにする（engine の POL-0311）。
func redirectToLog(path string) (finish func(error), err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return nil, err
	}
	os.Stderr = f
	return func(err error) {
		if err != nil {
			fmt.Fprintln(f, "koya:", err)
		}
		f.Close()
	}, nil
}
