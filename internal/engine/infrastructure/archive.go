package infrastructure

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/perorin0418/koya/internal/engine/domain"
)

// Download は url を HTTP の GET で取ってきて、SHA-256 を want と照合してから返す（REQ-0011-11）。
// client が nil なら、全体のタイムアウト 10 分の既定のものを使う。
func Download(client *http.Client, url, want string) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("%s を取ってこられません: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s を取ってこられません: %s", url, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != want {
		return nil, fmt.Errorf("docker-%s.zip のチェックサムが合いません（期待: %s、実際: %s）", domain.DockerVersion, want, got)
	}
	return b, nil
}

// FileSystem は、展開・入れる・外すときのファイルの操作（検査では差し替える）。パスはその OS のもの。
type FileSystem interface {
	Stat(name string) (os.FileInfo, error)
	MkdirAll(name string, perm os.FileMode) error
	Create(name string) (io.WriteCloser, error)
	WriteFile(name string, data []byte, perm os.FileMode) error
	Rename(from, to string) error
	Remove(name string) error
	RemoveAll(name string) error
	Glob(pattern string) ([]string, error)
}

// Extract は zip のうち名前が .exe で終わる項目（大文字・小文字を区別しない）だけを、
// フォルダーの階層を捨てて dir の直下に取り出す（REQ-0011-11）。join は dir と名前をつなぐ関数。
func Extract(fs FileSystem, archive []byte, dir string, join func(dir, name string) string) error {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return err
	}
	if err := fs.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	found := map[string]bool{}
	for _, f := range zr.File {
		base := path.Base(f.Name)
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(base), ".exe") {
			continue
		}
		if err := extractFile(fs, f, join(dir, base)); err != nil {
			return err
		}
		found[strings.ToLower(base)] = true
	}
	for _, need := range []string{"dockerd.exe", "docker.exe"} {
		if !found[need] {
			return fmt.Errorf("docker-%s.zip に %s がありません", domain.DockerVersion, need)
		}
	}
	return nil
}

func extractFile(fs FileSystem, f *zip.File, dst string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	tmp := dst + ".tmp"
	out, err := fs.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		fs.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		fs.Remove(tmp)
		return err
	}
	return fs.Rename(tmp, dst)
}

// OSFileSystem は本物のファイルの操作。
type OSFileSystem struct{}

func (OSFileSystem) Stat(name string) (os.FileInfo, error)        { return os.Stat(name) }
func (OSFileSystem) MkdirAll(name string, perm os.FileMode) error { return os.MkdirAll(name, perm) }
func (OSFileSystem) Create(name string) (io.WriteCloser, error)   { return os.Create(name) }
func (OSFileSystem) WriteFile(name string, data []byte, perm os.FileMode) error {
	return os.WriteFile(name, data, perm)
}
func (OSFileSystem) Rename(from, to string) error { return os.Rename(from, to) }
func (OSFileSystem) Remove(name string) error     { return os.Remove(name) }
func (OSFileSystem) RemoveAll(name string) error  { return os.RemoveAll(name) }
func (OSFileSystem) Glob(pattern string) ([]string, error) {
	return filepath.Glob(pattern)
}
