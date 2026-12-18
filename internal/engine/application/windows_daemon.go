package application

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/engine/infrastructure"
)

// DaemonService は koya 専用の Windows コンテナ用のデーモン（集約 WindowsDaemon）を扱う。
// OS の操作はすべてフィールドで受け取り、検査では差し替える（どの OS でも動かせる）。
type DaemonService struct {
	Paths    domain.DaemonPaths
	Services infrastructure.ServiceControl
	FS       infrastructure.FileSystem
	// HostBuild はホストの Windows のビルド番号を返す（Windows 以外ではエラー）。
	HostBuild func() (int, error)
	IsAdmin   func() bool
	Elevate   func(args ...string) error
	// CombinedOutput は外部のコマンド（dockerd.exe・sc.exe）を実行し、標準出力と標準エラーをまとめて返す。
	CombinedOutput func(name string, args ...string) ([]byte, error)
	// HTTP はデーモンの zip を取ってくる HTTP のクライアント（検査では取得元を差し替える）。
	HTTP *http.Client
	// WantSHA256 は取ってきた zip の照合に使う期待値（検査では差し替える）。
	WantSHA256 string
	// Engine は、つなぐ Windows コンテナ用のエンジンを作る（検査では偽物に差し替える）。
	Engine func(domain.DaemonPaths) *Engine
	Getenv func(string) string
	Now    func() time.Time
	Sleep  func(time.Duration)
	Stderr io.Writer
}

// NewDaemonService は本物の OS の操作を使う DaemonService を返す。
func NewDaemonService() *DaemonService {
	elev := infrastructure.DefaultElevator()
	return &DaemonService{
		Paths:     domain.DaemonPathsFor(os.Getenv("ProgramFiles"), os.Getenv("ProgramData")),
		Services:  infrastructure.DefaultServices(),
		FS:        infrastructure.OSFileSystem{},
		HostBuild: infrastructure.HostBuild,
		IsAdmin:   infrastructure.IsAdmin,
		Elevate:   elev.Elevate,
		CombinedOutput: func(name string, args ...string) ([]byte, error) {
			return exec.Command(name, args...).CombinedOutput()
		},
		HTTP:       &http.Client{Timeout: 10 * time.Minute},
		WantSHA256: domain.DockerSHA256,
		Engine:     NewWindowsEngine,
		Getenv:     os.Getenv,
		Now:        time.Now,
		Sleep:      time.Sleep,
		Stderr:     os.Stderr,
	}
}

func (d *DaemonService) printf(format string, a ...any) {
	fmt.Fprintf(d.Stderr, "koya: "+format+"\n", a...)
}

func (d *DaemonService) serviceStatus(name string) (domain.ServiceStatus, error) {
	st, exists, err := d.Services.State(name)
	return domain.ServiceStatus{Exists: exists, State: st}, err
}

// CheckContainersFeature は Windows の「コンテナー」機能（サービス vmcompute）が有効かを確かめる（REQ-0011-04）。
func (d *DaemonService) CheckContainersFeature() error {
	svc, err := d.serviceStatus("vmcompute")
	if err != nil {
		return err
	}
	if !svc.Exists {
		return domain.ErrNoContainersFeature
	}
	return nil
}

// Ensure はデーモンを使える状態にして、そこにつなぐエンジンを返す（koya run --win・koya build --win・koya win setup。REQ-0011-05）。
// base はプロファイルが決めたベースイメージ（決まらなければエラー。INV-0310）。
func (d *DaemonService) Ensure(base func() (domain.WindowsBase, error)) (*Engine, error) {
	if _, err := base(); err != nil {
		return nil, err
	}
	if err := d.CheckContainersFeature(); err != nil {
		return nil, err
	}
	svc, err := d.serviceStatus(domain.ServiceName)
	if err != nil {
		return nil, err
	}
	_, statErr := d.FS.Stat(d.Paths.DockerCLI())
	daemon := domain.ReadWindowsDaemon(d.Paths, svc, statErr == nil)
	switch daemon.State() {
	case domain.DaemonNotInstalled:
		d.printf("Windows コンテナ用のデーモン（Docker %s）を入れます。管理者権限の確認が出ます", domain.DockerVersion)
		if err := d.Elevate("_install", "--user", domain.DaemonUser(d.Getenv)); err != nil {
			return nil, err
		}
		_ = daemon.Install()
	case domain.DaemonNotRunning:
		d.printf("Windows コンテナ用のデーモンを起動します。管理者権限の確認が出ます")
		if err := d.Elevate("_start"); err != nil {
			return nil, err
		}
		_ = daemon.Start()
	}
	e := d.Engine(d.Paths)
	if err := d.waitReady(e, 90*time.Second); err != nil {
		return nil, err
	}
	return e, nil
}

// waitReady はデーモンが応答するまで 1 秒ごとに問い合わせる（INV-0312）。
func (d *DaemonService) waitReady(e *Engine, timeout time.Duration) error {
	deadline := d.Now().Add(timeout)
	for {
		out, err := e.Output(domain.DaemonVersionArgs()...)
		if err == nil {
			if kind := strings.TrimSpace(out); kind != "windows" {
				return domain.NotWindowsDaemonError(kind)
			}
			return nil
		}
		if d.Now().After(deadline) {
			return domain.DaemonNotRespondingError(err)
		}
		d.Sleep(time.Second)
	}
}

// Attach は、入れも起動もせずに、起動中のデーモンにつなぐエンジンを返す（INV-0313・REQ-0011-07）。
func (d *DaemonService) Attach() (*Engine, error) {
	svc, err := d.serviceStatus(domain.ServiceName)
	if err != nil {
		return nil, err
	}
	if err := domain.CheckRunningWithoutInstall(svc); err != nil {
		return nil, err
	}
	return d.Engine(d.Paths), nil
}

// RequestUninstall は koya win uninstall の処理（REQ-0011-09）。管理者ならその場で外し、そうでなければ昇格して外す。
func (d *DaemonService) RequestUninstall() error {
	if _, err := d.HostBuild(); err != nil {
		return err
	}
	if d.IsAdmin() {
		return d.Uninstall()
	}
	d.printf("Windows コンテナ用のデーモンを外します。管理者権限の確認が出ます")
	return d.Elevate("_uninstall")
}

// Install は koya win _install の処理（REQ-0011-10。管理者の権限で動く）。user はパイプにつなげるユーザー。
func (d *DaemonService) Install(user string) error {
	if !d.IsAdmin() {
		return domain.ErrNotAdmin
	}
	if err := d.CheckContainersFeature(); err != nil {
		return err
	}
	p := d.Paths
	fresh := false
	if _, err := d.FS.Stat(p.Dockerd()); err != nil {
		fresh = true
		d.printf("%s を取ってきます", domain.DownloadURL())
		zip, err := infrastructure.Download(d.HTTP, domain.DownloadURL(), d.WantSHA256)
		if err != nil {
			return err
		}
		if err := infrastructure.Extract(d.FS, zip, p.BinDir, d.join); err != nil {
			return fmt.Errorf("%s に展開できません: %w", p.BinDir, err)
		}
		d.printf("%s に展開しました", p.BinDir)
	}
	if err := d.FS.MkdirAll(p.ConfigDir(), 0o755); err != nil {
		return err
	}
	if _, err := d.FS.Stat(p.Config); os.IsNotExist(err) {
		if err := d.FS.WriteFile(p.Config, []byte("{}\n"), 0o644); err != nil {
			return err
		}
	}
	svc, err := d.serviceStatus(domain.ServiceName)
	if err != nil {
		return err
	}
	exists := svc.Exists
	if exists && fresh {
		// 別の版の dockerd.exe を指しているサービスを登録し直す（koya の Docker の版を上げたとき）
		if err := d.removeService(); err != nil {
			return err
		}
		exists = false
	}
	if !exists {
		out, err := d.CombinedOutput(p.Dockerd(), p.RegisterArgs(user)...)
		if err != nil {
			return domain.RegisterServiceError(err, out)
		}
		d.printf("サービス %s を登録しました（パイプにつなげるユーザー: %s）", domain.ServiceName, user)
	}
	return d.Start()
}

// Start は koya win _start の処理（REQ-0011-12。管理者の権限で動く）。
func (d *DaemonService) Start() error {
	if !d.IsAdmin() {
		return domain.ErrNotAdmin
	}
	if err := d.Services.Start(domain.ServiceName); err != nil {
		return domain.StartServiceError(err)
	}
	return d.waitState(domain.ServiceRunning, 60*time.Second)
}

// Uninstall は koya win _uninstall の処理（REQ-0011-13。管理者の権限で動く）。データは消さない。
func (d *DaemonService) Uninstall() error {
	if !d.IsAdmin() {
		return domain.ErrNotAdmin
	}
	p := d.Paths
	svc, err := d.serviceStatus(domain.ServiceName)
	if err != nil {
		return err
	}
	if svc.Exists {
		if err := d.removeService(); err != nil {
			return err
		}
	}
	// どの版の dockerd.exe も消す（<ProgramFiles>\koya\docker-<版>）
	root := p.Root()
	olds, _ := d.FS.Glob(d.join(root, "docker-*"))
	for _, dir := range olds {
		if err := d.FS.RemoveAll(dir); err != nil {
			return err
		}
	}
	_ = d.FS.Remove(root) // 空なら消える
	d.printf("%s の下の dockerd.exe などを消しました。イメージとコンテナは %s に残っています", root, p.DataRoot)
	return nil
}

// removeService はサービスを止めて登録を外す（REQ-0011-13 の (a)）。
// dockerd.exe --unregister-service ではなく sc.exe を使い、dockerd.exe が消えていても外せるようにする。
func (d *DaemonService) removeService() error {
	if err := d.Services.Stop(domain.ServiceName); err != nil {
		return domain.StopServiceError(err)
	}
	if err := d.waitState(domain.ServiceStopped, 60*time.Second); err != nil {
		return err
	}
	out, err := d.CombinedOutput("sc.exe", "delete", domain.ServiceName)
	if err != nil {
		return domain.DeleteServiceError(err, out)
	}
	d.printf("サービス %s の登録を外しました", domain.ServiceName)
	return nil
}

// waitState はサービスの状態が want になるまで 0.5 秒ごとに待つ。
func (d *DaemonService) waitState(want uint32, timeout time.Duration) error {
	deadline := d.Now().Add(timeout)
	for {
		st, _, err := d.Services.State(domain.ServiceName)
		if err != nil {
			return err
		}
		if st == want {
			return nil
		}
		if d.Now().After(deadline) {
			return domain.ServiceStateTimeoutError(st)
		}
		d.Sleep(500 * time.Millisecond)
	}
}

// Status は koya win status で出す文（REQ-0011-14）。baseFor はビルド番号からベースイメージを決める（プロファイルの INV-0112）。
func (d *DaemonService) Status(baseFor func(build int) (domain.WindowsBase, error)) string {
	var b strings.Builder
	p := d.Paths
	fmt.Fprintf(&b, "Docker の版（固定）: %s\n", domain.DockerVersion)
	if build, err := d.HostBuild(); err != nil {
		fmt.Fprintf(&b, "ホスト: %v\n", err)
		return b.String()
	} else if base, err := baseFor(build); err != nil {
		fmt.Fprintf(&b, "ホストのビルド: %d（%v）\n", build, err)
	} else {
		fmt.Fprintf(&b, "ホストのビルド: %d → ベースイメージ windows/server:%s、分離: %s\n", build, base.Tag, base.Isolation)
	}
	if err := d.CheckContainersFeature(); err != nil {
		fmt.Fprintln(&b, "コンテナー機能: 無効")
	} else {
		fmt.Fprintln(&b, "コンテナー機能: 有効")
	}
	switch st, exists, err := d.Services.State(domain.ServiceName); {
	case err != nil:
		fmt.Fprintf(&b, "サービス %s: %v\n", domain.ServiceName, err)
	case !exists:
		fmt.Fprintf(&b, "サービス %s: 未登録\n", domain.ServiceName)
	case st == domain.ServiceRunning:
		fmt.Fprintf(&b, "サービス %s: 起動中（%s）\n", domain.ServiceName, domain.DaemonHost)
	default:
		fmt.Fprintf(&b, "サービス %s: 停止中\n", domain.ServiceName)
	}
	fmt.Fprintf(&b, "実行ファイル: %s\nデータ: %s\n", p.BinDir, p.DataRoot)
	return b.String()
}

// join は Windows のパスをつなぐ（Go の filepath.Join の Windows での規則）。
func (d *DaemonService) join(dir, name string) string { return domain.WindowsJoin(dir, name) }
