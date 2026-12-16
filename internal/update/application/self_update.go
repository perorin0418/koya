package application

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"

	"github.com/perorin0418/koya/internal/update/domain"
	"github.com/perorin0418/koya/internal/update/infrastructure"
)

// CurrentVersion は今の koya の版（INV-0402）。embedded は -X main.version で埋め込んだ値。
func CurrentVersion(embedded string) domain.Version {
	return domain.CurrentVersion(embedded, infrastructure.BuildVersion())
}

// ReleaseSource は、最新のリリースと、その添付を取ってくるもの。
type ReleaseSource interface {
	LatestRelease() (*domain.Release, error)
	Get(url string) ([]byte, error)
}

// SelfUpdateService は本体の更新（集約 SelfUpdate。koya self-update）を行う。
// OS の操作はすべてフィールドで受け取り、検査では差し替える。
type SelfUpdateService struct {
	Current    domain.Version
	Source     ReleaseSource
	GOOS       string
	GOARCH     string
	Executable func() (string, error)
	FS         infrastructure.FileSystem
	Stdout     io.Writer
	Stderr     io.Writer
}

// NewSelfUpdateService は本物の取得・ファイルの操作を使う SelfUpdateService を返す。
// apiBase は <API の基点>（main.apiBase。本番は https://api.github.com/）。
func NewSelfUpdateService(cur domain.Version, apiBase string) *SelfUpdateService {
	return &SelfUpdateService{
		Current:    cur,
		Source:     infrastructure.NewGetter(apiBase, os.Getenv("GITHUB_TOKEN"), domain.SelfUpdateTimeout),
		GOOS:       goruntime.GOOS,
		GOARCH:     goruntime.GOARCH,
		Executable: infrastructure.Executable,
		FS:         infrastructure.OSFileSystem{},
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
	}
}

// Run は、オプションを読み終えた後の本体の更新を行う（POL-0401・REQ-0012-07・REQ-0012-10・REQ-0012-11）。
// 最初に最新のリリースを調べ、今の版と比べて、知らせて終わるか、エラーにするか、入れ替える。
func (s *SelfUpdateService) Run(check, force bool) error {
	rel, err := s.Source.LatestRelease()
	if err != nil {
		return err
	}
	u := &domain.SelfUpdate{Current: s.Current, Latest: rel, Check: check, Force: force}
	decision, msg, err := u.Decide()
	switch decision {
	case domain.DecideReport, domain.DecideUpToDate:
		fmt.Fprintln(s.Stdout, msg)
		return nil
	case domain.DecideRefuse:
		return err
	}
	exe, err := s.Executable()
	if err != nil {
		return domain.ExecutableError(err)
	}
	fmt.Fprintf(s.Stderr, "koya: %s\n", u.FetchingLine())
	bin, err := s.Download(rel)
	if err != nil {
		return err
	}
	if err := Replace(s.FS, s.GOOS, exe, bin); err != nil {
		return err
	}
	fmt.Fprintln(s.Stdout, u.UpdatedLine(exe))
	return nil
}

// Download は、今の OS・CPU 向けの配布物を取ってきて、checksums.txt で確かめ、実行ファイルを取り出す（INV-0405・INV-0406・REQ-0012-12〜14）。
func (s *SelfUpdateService) Download(rel *domain.Release) ([]byte, error) {
	archive, sums, err := rel.AssetsFor(s.GOOS, s.GOARCH)
	if err != nil {
		return nil, err
	}
	sumsData, err := s.Source.Get(sums.URL)
	if err != nil {
		return nil, domain.ChecksumsFetchError(err)
	}
	want, ok := domain.ExpectedChecksum(sumsData, archive.Name)
	if !ok {
		return nil, domain.MissingChecksumError(archive.Name)
	}
	data, err := s.Source.Get(archive.URL)
	if err != nil {
		return nil, domain.ArchiveFetchError(archive.Name, err)
	}
	if err := domain.VerifyChecksum(archive.Name, data, want); err != nil {
		return nil, err
	}
	return domain.ExtractBinary(data, archive.Name)
}

// Replace は実行ファイル exe を bin の中身に入れ替える（INV-0407・REQ-0012-15〜17）。goos は今動いている koya の OS。
// 同じフォルダーに一時ファイルを書いてから名前を変えるので、途中で失敗しても元のファイルは壊れない。
// Windows では実行中のファイルを上書きできないので、元のファイルを .old に退避してから置き換える（.old は次の起動で片付ける）。
func Replace(fs infrastructure.FileSystem, goos, exe string, bin []byte) error {
	info, err := fs.Stat(exe)
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	tmp, err := fs.CreateTemp(dir, domain.TempPattern)
	if err != nil {
		return domain.PermissionHint(dir, err)
	}
	tmpName := tmp.Name()
	defer fs.Remove(tmpName)
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := fs.Chmod(tmpName, domain.ReplacedMode(info.Mode())); err != nil {
		return err
	}
	if domain.RenamesViaOld(goos) {
		old := domain.OldPath(exe)
		_ = fs.Remove(old)
		if err := fs.Rename(exe, old); err != nil {
			return domain.PermissionHint(dir, err)
		}
		if err := fs.Rename(tmpName, exe); err != nil {
			_ = fs.Rename(old, exe)
			return err
		}
		return nil
	}
	if err := fs.Rename(tmpName, exe); err != nil {
		return domain.PermissionHint(dir, err)
	}
	return nil
}

// CleanupOld は、Windows で前回の入れ替えのときに退避した <実行ファイル>.old を消す（INV-0408・REQ-0012-18）。
// パスが分からない・消せない・無いときは何もしない。Windows 以外では何もしない。
func CleanupOld(fs infrastructure.FileSystem, goos string, executable func() (string, error)) {
	if !domain.CleansUpOld(goos) {
		return
	}
	if exe, err := executable(); err == nil {
		_ = fs.Remove(domain.OldPath(exe))
	}
}

// Cleanup は、入口が起動のたびに頼む古い実行ファイルの片付け（本物の OS の操作を使う）。
func Cleanup() {
	CleanupOld(infrastructure.OSFileSystem{}, goruntime.GOOS, infrastructure.Executable)
}
