package domain

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"syscall"
	"testing"
)

// AC-0012-23: 版を比べる（INV-0403・REQ-0012-09）。
func TestAC_0012_23_CompareVersions(t *testing.T) {
	const older, newer, same, unknown = "古い", "新しい", "同じ", "比べられない"
	cases := []struct {
		a, b Version
		want string
	}{
		{"v0.3.0", "v0.4.0", older},
		{"v0.10.0", "v0.9.9", newer},
		{"v1.2.3", "1.2.3", same},
		{"v0.4.0-dev+abc", "v0.4.0", same},
		{"v0.4.0+abc", "v0.4.0", same},
		{"v01.2.3", "v1.2.3", same},
		{"v0.0.0-20240101000000-abcdef123456", "v0.0.1", older},
		{"dev", "v0.4.0", unknown},
		{"v0.4.0", "nightly", unknown},
		{"V1.2.3", "v1.2.3", unknown},
		{"vv1.2.3", "v1.2.3", unknown},
		{"v1.2", "v1.2.0", unknown},
		{"v1.2.3.4", "v1.2.3", unknown},
		{"v1..3", "v1.0.3", unknown},
		{"v1.2.x", "v1.2.0", unknown},
		{"v1.2.99999999999999999999", "v1.2.0", unknown},
		{"", "v1.2.3", unknown},
	}
	for _, c := range cases {
		got := unknown
		if cmp, ok := Compare(c.a, c.b); ok {
			got = map[int]string{-1: older, 0: same, 1: newer}[cmp]
		}
		t.Logf("実際: 比べた結果(%s, %s)=%s", actualQ(c.a), actualQ(c.b), actualQ(got))
		if got != c.want {
			t.Errorf("(%q, %q) = %s、want %s", c.a, c.b, got, c.want)
		}
	}
}

// 今の版は、埋め込んだ値、ビルド情報の本体の版（空と (devel) を除く）、dev の順に決める（INV-0402）。
func TestCurrentVersion(t *testing.T) {
	cases := []struct {
		embedded, build string
		want            Version
	}{
		{"v1.2.3", "v0.3.0", "v1.2.3"},
		{"", "v0.3.0", "v0.3.0"},
		{"", "(devel)", "dev"},
		{"", "", "dev"},
	}
	for _, c := range cases {
		if got := CurrentVersion(c.embedded, c.build); got != c.want {
			t.Errorf("CurrentVersion(%q, %q) = %q", c.embedded, c.build, got)
		}
	}
}

// AC-0012-29: 配布物の名前を作る（INV-0401・REQ-0012-12）。
func TestAC_0012_29_AssetName(t *testing.T) {
	cases := []struct {
		tag          Version
		goos, goarch string
		want         string
	}{
		{"v0.4.0", "linux", "amd64", "koya_0.4.0_linux_amd64.tar.gz"},
		{"v0.4.0", "darwin", "arm64", "koya_0.4.0_darwin_arm64.tar.gz"},
		{"v0.4.0", "windows", "amd64", "koya_0.4.0_windows_amd64.zip"},
		{"0.4.0", "linux", "arm64", "koya_0.4.0_linux_arm64.tar.gz"},
		{"vv1.0.0", "linux", "amd64", "koya_v1.0.0_linux_amd64.tar.gz"},
	}
	for _, c := range cases {
		got := AssetName(c.tag, c.goos, c.goarch)
		t.Logf("実際: 配布物の名前(%s, %s, %s)=%s", actualQ(c.tag), actualQ(c.goos), actualQ(c.goarch), actualQ(got))
		if got != c.want {
			t.Errorf("AssetName(%q, %q, %q) = %q", c.tag, c.goos, c.goarch, got)
		}
	}
}

// AC-0012-32: checksums.txt から配布物の期待値を探す（INV-0405・REQ-0012-13）。
func TestAC_0012_32_ExpectedChecksum(t *testing.T) {
	const name = "koya_0.4.0_linux_amd64.tar.gz"
	cases := []struct {
		sums, want string
		ok         bool
	}{
		{"ABCDEF  *" + name + "\n", "abcdef", true},
		{"111  " + name + "\n222  " + name + "\n", "111", true},
		{"333  " + name + ".sig\n", "", false},
		{"444\t" + name + "\n", "444", true},
	}
	for _, c := range cases {
		got, ok := ExpectedChecksum([]byte(c.sums), name)
		t.Logf("実際: 期待値(%s)=%s 見つかった=%v", actualQ(c.sums), actualQ(got), ok)
		if got != c.want || ok != c.ok {
			t.Errorf("%q: %q %v", c.sums, got, ok)
		}
	}
}

type entry struct {
	name    string
	typ     byte // tar の種類（0 なら通常のファイル）
	content string
}

func tarGz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o755, Typeflag: tar.TypeReg, Size: int64(len(e.content))}
		if e.typ == tar.TypeSymlink {
			h.Typeflag, h.Size, h.Linkname = tar.TypeSymlink, 0, "x"
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// breakZipCRC は、zip の唯一の項目の、記録した CRC-32（ローカルヘッダーと中央ディレクトリの両方）を書き換える。
func breakZipCRC(t *testing.T, b []byte) []byte {
	t.Helper()
	out := append([]byte(nil), b...)
	n := 0
	for i := 0; i+4 <= len(out); i++ {
		switch binary.LittleEndian.Uint32(out[i:]) {
		case 0x04034b50: // ローカルヘッダー（CRC は 14 バイト目から）
			binary.LittleEndian.PutUint32(out[i+14:], binary.LittleEndian.Uint32(out[i+14:])^0xffffffff)
			n++
		case 0x02014b50: // 中央ディレクトリ（CRC は 16 バイト目から）
			binary.LittleEndian.PutUint32(out[i+16:], binary.LittleEndian.Uint32(out[i+16:])^0xffffffff)
			n++
		}
	}
	if n != 2 {
		t.Fatalf("CRC を書き換えた数 %d", n)
	}
	return out
}

// AC-0012-33: 配布物から実行ファイルを取り出す（INV-0406・REQ-0012-14）。
func TestAC_0012_33_ExtractBinary(t *testing.T) {
	const tgz, wzip = "koya_0.4.0_linux_amd64.tar.gz", "koya_0.4.0_windows_amd64.zip"
	ok := []struct {
		name, archiveName string
		archive           []byte
		want              string
	}{
		{"a", tgz, tarGz(t, entry{"d/README.md", 0, "readme"}, entry{"d/koya", 0, "BIN"}), "BIN"},
		{"b", tgz, tarGz(t, entry{"d/koya", tar.TypeSymlink, ""}, entry{"e/koya", 0, "BIN2"}), "BIN2"},
		{"c", wzip, zipOf(t, entry{"koya.exe/", 0, ""}, entry{"d/koya.exe", 0, "WIN"}), "WIN"},
	}
	for _, c := range ok {
		got, err := ExtractBinary(c.archive, c.archiveName)
		t.Logf("実際: (%s) 取り出した中身=%s エラー=%v", c.name, actualQ(got), err)
		if err != nil || string(got) != c.want {
			t.Errorf("(%s) %q %v", c.name, got, err)
		}
	}
	bad := []struct {
		name, archiveName string
		archive           []byte
		want              string
	}{
		{"d", tgz, tarGz(t, entry{"d/README.md", 0, "readme"}), "koya_0.4.0_linux_amd64.tar.gz の中に koya がありません"},
		{"e", wzip, zipOf(t, entry{"d/koya", 0, "BIN"}), "koya_0.4.0_windows_amd64.zip の中に koya.exe がありません"},
		{"f", tgz, []byte("this is not gzip data"), "gzip: invalid header"},
		{"g", wzip, []byte("plain"), "zip: not a valid zip file"},
		{"h", wzip, breakZipCRC(t, zipOf(t, entry{"d/koya.exe", 0, "WIN"})), "zip: checksum error"},
	}
	for _, c := range bad {
		_, err := ExtractBinary(c.archive, c.archiveName)
		t.Logf("実際: (%s) エラー=%v", c.name, err)
		if err == nil || err.Error() != c.want {
			t.Errorf("(%s) エラー %v、want %s", c.name, err, c.want)
		}
	}
}

// AC-0012-37: 権限のエラーなら案内を付け、そうでなければそのまま返す（INV-0407・REQ-0012-17）。
func TestAC_0012_37_PermissionHint(t *testing.T) {
	perm := &os.LinkError{Op: "rename", Old: "a", New: "b", Err: syscall.EACCES}
	got := PermissionHint("/x", perm)
	t.Logf("実際: (a) エラーの文=%s", actualQ(got.Error()))
	if want := "/x に書き込めません。管理者権限で実行するか（例: sudo koya self-update）、書き込める場所に置いた koya で実行してください: rename a b: permission denied"; got.Error() != want {
		t.Errorf("(a) %q", got)
	}
	nospace := &os.LinkError{Op: "rename", Old: "a", New: "b", Err: syscall.ENOSPC}
	got = PermissionHint("/x", nospace)
	t.Logf("実際: (b) 元のエラーのまま=%v エラーの文=%s", got == error(nospace), actualQ(got.Error()))
	if got != error(nospace) || got.Error() != "rename a b: no space left on device" {
		t.Errorf("(b) %q", got)
	}
}

// 起動時のお知らせの間隔と、問い合わせるかの判定（POL-0402。6 時間以上前・未来の時刻なら問い合わせる）。
func TestUpdateCheckNeedsQuery(t *testing.T) {
	var c UpdateCheck
	now := c.CheckedAt.Add(CheckInterval)
	if !c.NeedsQuery(now) || c.NeedsQuery(now.Add(-CheckInterval+1)) || !c.NeedsQuery(now.Add(-CheckInterval-1)) {
		t.Error("6 時間の境目")
	}
}
