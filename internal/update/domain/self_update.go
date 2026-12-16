package domain

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"
)

// UserAgent は、本体の更新と新しい版のお知らせのすべての取得に付ける User-Agent（INV-0404・REQ-0012-08）。
const UserAgent = "koya-self-update"

// SelfUpdateTimeout は本体の更新の取得のタイムアウト（INV-0404・REQ-0012-08）。
const SelfUpdateTimeout = 2 * time.Minute

// Header は取得に付ける見出し 1 つ。
type Header struct{ Name, Value string }

// RequestHeaders は、取得先 url に付ける見出しを返す（INV-0404・REQ-0012-08）。
// User-Agent はすべてに付け、url が apiBase で始まるときだけ Accept と、token が空でなければ Authorization を付ける。
func RequestHeaders(url, apiBase, token string) []Header {
	h := []Header{{"User-Agent", UserAgent}}
	if strings.HasPrefix(url, apiBase) {
		h = append(h, Header{"Accept", "application/vnd.github+json"})
		// API の回数制限に引っかかったとき用（任意）
		if token != "" {
			h = append(h, Header{"Authorization", "Bearer " + token})
		}
	}
	return h
}

// StatusError は、応答の状態が 200 以外のときのエラー（<最初に要求した URL>: <状態>。REQ-0012-08）。
func StatusError(url, status string) error { return fmt.Errorf("%s: %s", url, status) }

// Decision は本体の更新で何をするか（POL-0401）。
type Decision int

const (
	// DecideReport は、確かめた結果を知らせて終わる（--check。入れ替えない）。
	DecideReport Decision = iota
	// DecideUpToDate は、最新であると知らせて終わる（入れ替えない）。
	DecideUpToDate
	// DecideRefuse は、版が分からないのでエラーで終わる。
	DecideRefuse
	// DecideReplace は、入れ替える。
	DecideReplace
)

// SelfUpdate は本体の更新 1 回（集約。POL-0401・INV-0402〜INV-0407）。
type SelfUpdate struct {
	Current Version  // 今の版（INV-0402）
	Latest  *Release // 最初に調べた最新のリリース
	Check   bool     // --check
	Force   bool     // --force
}

// Decide は、今の版と最新のタグを比べて、何をするかと、知らせる文（DecideRefuse ならエラー）を決める（POL-0401・REQ-0012-10）。
func (s *SelfUpdate) Decide() (Decision, string, error) {
	cur, tag := s.Current, s.Latest.Tag
	_, known := Compare(cur, tag)
	newer := cur.OlderThan(tag)
	if s.Check {
		switch {
		case !known:
			return DecideReport, fmt.Sprintf("今の版: %s（開発版のため比べられません）、最新版: %s", cur, tag), nil
		case newer:
			return DecideReport, string(NewUpdateNotice(cur, tag)), nil
		default:
			return DecideReport, upToDate(cur), nil
		}
	}
	if !s.Force {
		if !known {
			return DecideRefuse, "", fmt.Errorf("今の koya の版（%s）が分からないため、更新するか判断できません。最新版 %s に入れ替えるなら --force を付けてください", cur, tag)
		}
		if !newer {
			return DecideUpToDate, upToDate(cur), nil
		}
	}
	return DecideReplace, "", nil
}

func upToDate(cur Version) string { return fmt.Sprintf("最新です（%s）", cur) }

// FetchingLine は、入れ替えを始めるときに標準エラーに出す行（「koya: 」に続ける文。REQ-0012-11 の (2)）。
func (s *SelfUpdate) FetchingLine() string {
	return fmt.Sprintf("%s を取ってきます", s.Latest.Tag)
}

// UpdatedLine は、入れ替え終えたときに標準出力に出す行（REQ-0012-11 の (5)）。
func (s *SelfUpdate) UpdatedLine(exe string) string {
	return fmt.Sprintf("koya を更新しました: %s → %s（%s）", s.Current, s.Latest.Tag, exe)
}

// ExecutableError は今の実行ファイルの場所が分からないときのエラー（REQ-0012-11 の (1)）。
func ExecutableError(err error) error {
	return fmt.Errorf("今の実行ファイルの場所が分かりません: %w", err)
}

// ChecksumsFetchError は checksums.txt を取れなかったときのエラー（REQ-0012-13 の (1)）。
func ChecksumsFetchError(err error) error {
	return fmt.Errorf("checksums.txt を取ってこられません: %w", err)
}

// ArchiveFetchError は配布物を取れなかったときのエラー（REQ-0012-13 の (3)）。
func ArchiveFetchError(name string, err error) error {
	return fmt.Errorf("%s を取ってこられません: %w", name, err)
}

// ExpectedChecksum は checksums.txt（sha256sum の出力の形）から name の期待値を探す（INV-0405・REQ-0012-13 の (2)）。
// 空白で分けてちょうど 2 つになる行のうち、2 つ目から先頭の * を 1 つ除いたものが name と同じ最初の行の 1 つ目を小文字にして返す。
func ExpectedChecksum(sums []byte, name string) (string, bool) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), true
		}
	}
	return "", false
}

// MissingChecksumError は checksums.txt に配布物の行が無いときのエラー（REQ-0012-13 の (2)）。
func MissingChecksumError(name string) error {
	return fmt.Errorf("checksums.txt に %s がありません", name)
}

// VerifyChecksum は配布物の SHA-256（小文字の 16 進）が期待値と同じかを確かめる（INV-0405・REQ-0012-13 の (4)）。
func VerifyChecksum(name string, archive []byte, want string) error {
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("%s のチェックサムが合いません（期待: %s、実際: %s）", name, want, got)
	}
	return nil
}

// ExtractBinary は配布物から koya の実行ファイルを取り出す（INV-0406・REQ-0012-14）。
// name が .zip で終われば、フォルダーでなく最後の部分が koya.exe の最初の項目、
// それ以外は gzip で圧縮した tar として、通常のファイルで最後の部分が koya の最初の項目の中身を返す。
func ExtractBinary(archive []byte, name string) ([]byte, error) {
	bin := "koya"
	if strings.HasSuffix(name, ".zip") {
		bin = "koya.exe"
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if path.Base(f.Name) == bin && !f.FileInfo().IsDir() {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, fmt.Errorf("%s の中に %s がありません", name, bin)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && path.Base(h.Name) == bin {
			return io.ReadAll(tr)
		}
	}
	return nil, fmt.Errorf("%s の中に %s がありません", name, bin)
}

// TempPattern は、入れ替える先と同じフォルダーに作る一時ファイルの名前の形（INV-0407・REQ-0012-15 の (2)）。
const TempPattern = ".koya-update-*"

// ReplacedMode は一時ファイルの権限（元のファイルの権限のビットに 0111 を足したもの。INV-0407・REQ-0012-15 の (4)）。
func ReplacedMode(orig os.FileMode) os.FileMode { return orig.Perm() | 0o111 }

// OldPath は、Windows で退避する古い実行ファイルのパス（<実行ファイル>.old。INV-0407・INV-0408）。
func OldPath(exe string) string { return exe + ".old" }

// RenamesViaOld は、入れ替えのときに元のファイルを .old へ退避するか（Windows だけ。INV-0407）。
// Windows では実行中のファイルを上書きできないが、名前は変えられるため。
func RenamesViaOld(goos string) bool { return goos == "windows" }

// CleansUpOld は、起動のたびに .old を片付けるか（Windows だけ。INV-0408）。
func CleansUpOld(goos string) bool { return goos == "windows" }

// PermissionHint は、一時ファイルの作成・Windows の .old への名前の変更・Windows 以外の名前の変更の失敗が
// 権限のエラーなら、管理者権限で実行するよう案内する文にし、そうでなければそのまま返す（INV-0407・REQ-0012-17）。
func PermissionHint(dir string, err error) error {
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("%s に書き込めません。管理者権限で実行するか（例: sudo koya self-update）、"+
			"書き込める場所に置いた koya で実行してください: %w", dir, err)
	}
	return err
}
