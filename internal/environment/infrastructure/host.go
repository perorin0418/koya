// Package infrastructure は、隔離環境（environment）が使う OS の操作（今のディレクトリ・ユーザー・ファイル・端末・名前解決・GPU のデバイス・パスワードの読み取り）を持つ。
package infrastructure

import (
	"bufio"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/perorin0418/koya/internal/environment/domain"
)

// Getwd は作業ディレクトリ（Go の os.Getwd を filepath.Abs で整えたもの。REQ-0004-04）。
func Getwd() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return filepath.Abs(wd)
}

// CurrentAccount は OS の今のユーザー（Go の os/user.Current）。
func CurrentAccount() (domain.HostAccount, error) {
	u, err := user.Current()
	if err != nil {
		return domain.HostAccount{}, err
	}
	return domain.HostAccount{Username: u.Username, Uid: u.Uid, Gid: u.Gid, HomeDir: u.HomeDir}, nil
}

// IsTerminal は f が端末か（Stat のモードがキャラクターデバイス。Stat に失敗したら端末でない。POL-0005）。
func IsTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// ReadProfileName は .koya ファイルを開いて名前を読む（開けなければ空。POL-0001）。
func ReadProfileName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	return domain.ProfileNameFrom(f)
}

// LoadConfig は設定ファイルを 1 回だけ開いて読む（POL-0014・REQ-0002-02）。無ければ既定の値。
func LoadConfig(env domain.OSEnv) (*domain.Config, error) {
	path := env.ConfigPath()
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return env.DefaultConfig(), nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return env.ParseConfig(f, path)
}

// LookupIP は名前解決（Go の net.LookupIP）。
func LookupIP(host string) ([]net.IP, error) { return net.LookupIP(host) }

// Console は、パスワードを読むときに入力の表示を外すコンソールの操作（Windows の GetConsoleMode・SetConsoleMode）。
type Console interface {
	Mode() (uint32, error)
	SetMode(uint32) error
}

// enableEchoInput は入力の表示（ENABLE_ECHO_INPUT）。
const enableEchoInput = 0x0004

// ReadPasswordLine はパスワードを 1 行読む（REQ-0010-07）。con が nil か、モードを取れなければコンソールでないとして、そのまま読む。
// 表示を外せなければ、読まずにそのエラーを返す。読み終えたら元のモードに戻す（失敗は無視する）。
func ReadPasswordLine(r io.Reader, con Console) (string, error) {
	if con != nil {
		if mode, err := con.Mode(); err == nil {
			if err := con.SetMode(mode &^ enableEchoInput); err != nil {
				return "", err
			}
			defer func() { _ = con.SetMode(mode) }()
		}
	}
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
