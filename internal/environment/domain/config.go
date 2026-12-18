package domain

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// OSEnv は、設定ファイル・永続ホーム・キャッシュの置き場所を決めるのに使う OS の値（POL-0014・REQ-0002-01・REQ-0002-07）。
// Go の os.UserHomeDir・os.UserCacheDir・os.UserConfigDir と同じ規則を、GOOS と環境変数から求める（検査で OS を外から渡せるように）。
type OSEnv struct {
	Getenv func(string) string
	Ops    PathOps
}

// HomeDir はホームディレクトリ（Go の os.UserHomeDir。分からなければ空）。
func (e OSEnv) HomeDir() string {
	switch e.Ops.GOOS {
	case "windows":
		return e.Getenv("USERPROFILE")
	case "plan9":
		return e.Getenv("home")
	}
	return e.Getenv("HOME")
}

// CacheDir は OS のキャッシュの置き場所（Go の os.UserCacheDir。分からなければ空）。
func (e OSEnv) CacheDir() string {
	switch e.Ops.GOOS {
	case "windows":
		return e.Getenv("LOCALAPPDATA")
	case "darwin", "ios":
		if h := e.Getenv("HOME"); h != "" {
			return h + "/Library/Caches"
		}
		return ""
	case "plan9":
		if h := e.Getenv("home"); h != "" {
			return h + "/lib/cache"
		}
		return ""
	}
	if d := e.Getenv("XDG_CACHE_HOME"); d != "" {
		if !strings.HasPrefix(d, "/") {
			return ""
		}
		return d
	}
	if h := e.Getenv("HOME"); h != "" {
		return h + "/.cache"
	}
	return ""
}

// ConfigDir は koya の設定ディレクトリ（決まらなければ空。REQ-0002-01）。
func (e OSEnv) ConfigDir() string {
	base := e.Getenv("XDG_CONFIG_HOME")
	if base == "" && e.Ops.GOOS == "windows" {
		base = e.Getenv("APPDATA")
	}
	if base == "" {
		home := e.HomeDir()
		if home == "" {
			return ""
		}
		base = e.Ops.Join(home, ".config")
	}
	return e.Ops.Join(base, "koya")
}

// ConfigPath は設定ファイルのパス（設定ディレクトリが決まらなければ config）。
func (e OSEnv) ConfigPath() string { return e.Ops.Join(e.ConfigDir(), "config") }

// DefaultHomeDir は永続ホームの置き場所（Linux コンテナ用）の既定（REQ-0002-07）。
func (e OSEnv) DefaultHomeDir() string {
	base := e.Getenv("XDG_DATA_HOME")
	if base == "" && e.Ops.GOOS == "windows" {
		base = e.Getenv("LOCALAPPDATA")
	}
	if base == "" {
		home := e.HomeDir()
		if home == "" {
			return ""
		}
		base = e.Ops.Join(home, ".local", "share")
	}
	return e.Ops.Join(base, "koya", "home")
}

// DefaultPkgCacheDir はパッケージのキャッシュの置き場所の既定（REQ-0002-07）。
func (e OSEnv) DefaultPkgCacheDir() string {
	base := e.CacheDir()
	if base == "" {
		return ""
	}
	return e.Ops.Join(base, "koya", "pkg-cache")
}

// expandHome は ~ と ~/ で始まる値をホームに展開する（REQ-0002-05）。
func (e OSEnv) expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home := e.HomeDir(); home != "" {
			return e.Ops.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// GpuMode は GPU の方式（auto・on・off）。
type GpuMode string

const (
	GpuAuto GpuMode = "auto"
	GpuOn   GpuMode = "on"
	GpuOff  GpuMode = "off"
)

// Config は設定ファイルの値（koya-config。POL-0014）。
type Config struct {
	HomeDir     string   // 永続ホームの置き場所（Linux コンテナ用）
	WinHomeDir  string   // 永続ホームの置き場所（Windows コンテナ用。空なら HomeDir に -win）
	HomeEnable  []string // 設定ファイルで永続ホームを使うと決めるプロファイル（all で全部）
	HomeScope   string   // shared か project
	GPU         GpuMode
	PkgCache    bool
	PkgCacheDir string
}

// DefaultConfig は既定の値（REQ-0002-07）。
func (e OSEnv) DefaultConfig() *Config {
	return &Config{HomeDir: e.DefaultHomeDir(), HomeScope: "shared", GPU: GpuAuto, PkgCache: true, PkgCacheDir: e.DefaultPkgCacheDir()}
}

// ParseConfig は設定ファイルの中身を読む（REQ-0002-03・REQ-0002-04）。path はエラーの文に入れるパス。
// 最初のエラーで止まる。読み込みそのもののエラー（bufio.Scanner のエラー）は、そのまま返す。
func (e OSEnv) ParseConfig(r io.Reader, path string) (*Config, error) {
	c := e.DefaultConfig()
	sc := bufio.NewScanner(r)
	linuxKey := ""
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("%s:%d: 「キー = 値」の形で書いてください", path, n)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "home.linux.dir", "home.dir":
			if linuxKey != "" && linuxKey != k {
				return nil, fmt.Errorf("%s:%d: %s と %s は同じ設定です。home.linux.dir だけを書いてください", path, n, linuxKey, k)
			}
			linuxKey = k
			c.HomeDir = e.expandHome(v)
		case "home.win.dir":
			c.WinHomeDir = e.expandHome(v)
		case "home.enable":
			c.HomeEnable = nil
			for _, p := range strings.Split(v, ",") {
				if p = strings.TrimSpace(p); p != "" {
					c.HomeEnable = append(c.HomeEnable, p)
				}
			}
		case "home.scope":
			if v != "shared" && v != "project" {
				return nil, fmt.Errorf("%s:%d: home.scope は shared か project です", path, n)
			}
			c.HomeScope = v
		case "gpu":
			if v != "auto" && v != "on" && v != "off" {
				return nil, fmt.Errorf("%s:%d: gpu は auto・on・off のどれかです", path, n)
			}
			c.GPU = GpuMode(v)
		case "pkg-cache":
			if v != "on" && v != "off" {
				return nil, fmt.Errorf("%s:%d: pkg-cache は on か off です", path, n)
			}
			c.PkgCache = v == "on"
		case "pkg-cache.linux.dir":
			c.PkgCacheDir = e.expandHome(v)
		default:
			return nil, fmt.Errorf("%s:%d: 不明なキー %q", path, n, k)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return c, nil
}

// HomeRoot は永続ホームの置き場所（REQ-0002-06）。win なら Windows コンテナ用。clean は filepath.Clean。
func (c *Config) HomeRoot(win bool, clean func(string) string) string {
	if !win {
		return c.HomeDir
	}
	if c.WinHomeDir != "" {
		return c.WinHomeDir
	}
	if c.HomeDir == "" {
		return ""
	}
	return clean(c.HomeDir) + "-win"
}

// HomeEnabled は、設定ファイルでそのプロファイルの永続ホームを使うと決めるかを返す。
func (c *Config) HomeEnabled(profile string) bool {
	for _, p := range c.HomeEnable {
		if p == profile || p == "all" {
			return true
		}
	}
	return false
}

// HomeRootError は永続ホームの置き場所が空のときのエラー（REQ-0002-06）。
func HomeRootError(win bool) error {
	key := "home.linux.dir"
	if win {
		key = "home.win.dir"
	}
	return fmt.Errorf("永続ホームの置き場所が決められません（設定ファイルに %s を書いてください）", key)
}

// ErrNoPkgCacheRoot はパッケージのキャッシュの置き場所が空のときのエラー（REQ-0002-06）。
var ErrNoPkgCacheRoot = errors.New("パッケージのキャッシュの置き場所が決められません（設定ファイルに pkg-cache.linux.dir を書くか、--no-pkg-cache を付けてください）")

// HomeDirError は永続ホームのディレクトリを作れないときのエラー（REQ-0004-11）。
func HomeDirError(dir string, err error) error {
	return fmt.Errorf("永続ホーム %s を作れません: %w", dir, err)
}

// PkgCacheDirError はパッケージのキャッシュのディレクトリを作れないときのエラー（REQ-0004-12）。
func PkgCacheDirError(dir string, err error) error {
	return fmt.Errorf("パッケージのキャッシュの置き場所 %s を作れません: %w", dir, err)
}
