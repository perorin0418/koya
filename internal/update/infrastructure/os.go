package infrastructure

import (
	"os"
	"path/filepath"
	"runtime/debug"
)

// BuildVersion は Go のビルド情報の本体の版を返す（読めなければ空。INV-0402）。
func BuildVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		return bi.Main.Version
	}
	return ""
}

// Executable は今の実行ファイルのパス（os.Executable を filepath.EvalSymlinks でたどった先。INV-0407・INV-0408）。
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// TempFile は、入れ替えのために作った一時ファイル。
type TempFile interface {
	Name() string
	Write(p []byte) (int, error)
	Close() error
}

// FileSystem は、実行ファイルの入れ替えと片付けで使うファイルの操作（検査では差し替える）。
type FileSystem interface {
	Stat(name string) (os.FileInfo, error)
	CreateTemp(dir, pattern string) (TempFile, error)
	Chmod(name string, mode os.FileMode) error
	Rename(oldpath, newpath string) error
	Remove(name string) error
}

// OSFileSystem は本物のファイルの操作。
type OSFileSystem struct{}

func (OSFileSystem) Stat(name string) (os.FileInfo, error) { return os.Stat(name) }
func (OSFileSystem) CreateTemp(dir, pattern string) (TempFile, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	return f, nil
}
func (OSFileSystem) Chmod(name string, mode os.FileMode) error { return os.Chmod(name, mode) }
func (OSFileSystem) Rename(oldpath, newpath string) error      { return os.Rename(oldpath, newpath) }
func (OSFileSystem) Remove(name string) error                  { return os.Remove(name) }
