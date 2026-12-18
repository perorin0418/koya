package infrastructure

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
)

// fakeSCM はサービス管理の API の偽物。
type fakeSCM struct {
	managerErr []error          // OpenSCManager の呼ばれた順の結果（足りなければ成功）
	serviceErr map[string]error // OpenService の名前ごとのエラー
	opened     int
}

func (f *fakeSCM) OpenSCManager() (uintptr, error) {
	i := f.opened
	f.opened++
	if i < len(f.managerErr) && f.managerErr[i] != nil {
		return 0, f.managerErr[i]
	}
	return 1, nil
}
func (f *fakeSCM) OpenService(_ uintptr, name string, _ uint32) (uintptr, error) {
	if err := f.serviceErr[name]; err != nil {
		return 0, err
	}
	return 2, nil
}
func (f *fakeSCM) QueryServiceStatus(uintptr) (uint32, error) { return 4, nil }
func (f *fakeSCM) StartService(uintptr) error                 { return nil }
func (f *fakeSCM) ControlStop(uintptr) error                  { return nil }
func (f *fakeSCM) CloseServiceHandle(uintptr)                 {}

// AC-0011-11: OpenServiceW がエラー 1060 ならサービスが無い。ほかのエラーはそのまま。OpenSCManagerW の失敗は「サービス管理につなげません: 」を付ける。
func TestAC_0011_11_ServiceState(t *testing.T) {
	denied := syscall.Errno(5)
	s := Services{API: &fakeSCM{serviceErr: map[string]error{"koya-docker": syscall.Errno(1060), "x": denied}}}
	_, exists0, err0 := s.State("koya-docker")
	t.Logf("実際: koya-docker の有無=%v エラー=%v", exists0, err0)
	if exists, err := exists0, err0; err != nil || exists {
		t.Errorf("koya-docker: exists=%v err=%v", exists, err)
	}
	_, _, errX := s.State("x")
	t.Logf("実際: x のエラー=%v", errX)
	if err := errX; err == nil || err.Error() != denied.Error() {
		t.Errorf("x: %v", err)
	}
	s = Services{API: &fakeSCM{managerErr: []error{denied}}}
	_, _, errMgr := s.State("koya-docker")
	t.Logf("実際: OpenSCManagerW の失敗のエラー=%v", errMgr)
	if err := errMgr; err == nil || err.Error() != "サービス管理につなげません: "+denied.Error() {
		t.Errorf("OpenSCManagerW の失敗: %v", err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// AC-0011-27: zip の取得（HTTP の通信を差し替え）。
func TestAC_0011_27_Download(t *testing.T) {
	const url = "https://download.docker.com/win/static/stable/x86_64/docker-29.9.3.zip"
	const want = "7c4ff7bbb31579046cd34dd8b91f7cbd3ab3482a1a85330170be726ef792d751"
	resp := func(code int, status, body string) *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: code, Status: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
	}
	_, errA := Download(resp(404, "404 Not Found", ""), url, want)
	t.Logf("実際: (a) エラー=%v", errA)
	if err := errA; err == nil || err.Error() != url+" を取ってこられません: 404 Not Found" {
		t.Errorf("(a) %v", err)
	}
	_, errB := Download(resp(200, "200 OK", "x"), url, want)
	t.Logf("実際: (b) エラー=%v", errB)
	if err := errB; err == nil || err.Error() != "docker-29.9.3.zip のチェックサムが合いません（期待: "+want+"、実際: 2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881）" {
		t.Errorf("(b) %v", err)
	}
	boom := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("boom") })}
	_, errC := Download(boom, url, want)
	t.Logf("実際: (c) エラー=%v", errC)
	if err := errC; err == nil || err.Error() != url+` を取ってこられません: Get "`+url+`": boom` {
		t.Errorf("(c) %v", err)
	}
}

func makeZip(t *testing.T, entries map[string]string, dirs ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, d := range dirs {
		if _, err := zw.Create(d); err != nil {
			t.Fatal(err)
		}
	}
	names := make([]string, 0, len(entries))
	for n := range entries {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(entries[n]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// AC-0011-28: zip の展開（.exe だけを、階層を捨てて直下に取り出す）。
func TestAC_0011_28_Extract(t *testing.T) {
	join := func(d, n string) string { return filepath.Join(d, n) }
	dir := t.TempDir()
	z := makeZip(t, map[string]string{
		"docker/dockerd.exe":          "bin:docker/dockerd.exe",
		"docker/docker.exe":           "bin:docker/docker.exe",
		"docker/README.md":            "readme",
		"docker/sub/DOCKER-PROXY.EXE": "proxy",
	}, "docker/")
	errExtract := Extract(OSFileSystem{}, z, dir, join)
	t.Logf("実際: 展開のエラー=%v", errExtract)
	if err := errExtract; err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	t.Logf("実際: 取り出したもの=%s", actualQ(names))
	if strings.Join(names, ",") != "DOCKER-PROXY.EXE,docker.exe,dockerd.exe" {
		t.Errorf("取り出したもの: %v", names)
	}
	dockerd, _ := os.ReadFile(filepath.Join(dir, "dockerd.exe"))
	t.Logf("実際: dockerd.exe の中身=%s", actualQ(dockerd))
	if b := dockerd; string(b) != "bin:docker/dockerd.exe" {
		t.Errorf("dockerd.exe の中身: %q", b)
	}
	for _, only := range []string{"docker/docker.exe", "docker/README.md"} {
		err := Extract(OSFileSystem{}, makeZip(t, map[string]string{only: "x"}), t.TempDir(), join)
		t.Logf("実際: %s だけの zip のエラー=%v", only, err)
		if err == nil || err.Error() != "docker-29.9.3.zip に dockerd.exe がありません" {
			t.Errorf("%s だけの zip: %v", only, err)
		}
	}
}

// AC-0011-22: 昇格して実行する処理（powershell.exe を実行する部分を差し替え）。
func TestAC_0011_22_Elevate(t *testing.T) {
	for _, code := range []int{0, 1} {
		var stderr bytes.Buffer
		var gotName string
		var gotArgs []string
		var logPath string
		e := Elevator{
			Executable: func() (string, error) { return `C:\koya.exe`, nil },
			Stderr:     &stderr,
			Run: func(name string, args []string, _, _ io.Writer) error {
				gotName, gotArgs = name, args
				script := args[len(args)-1]
				i := strings.Index(script, "--log ")
				rest := script[i+len("--log "):]
				rest = rest[:strings.Index(rest, "' -Verb")]
				logPath = strings.Trim(rest, `"`)
				os.WriteFile(logPath, []byte("koya: x\n"), 0o644)
				if code != 0 {
					return errors.New("exit status 1")
				}
				return nil
			},
		}
		err := e.Elevate("_start")
		t.Logf("実際: 終了コード %d のとき 実行したもの=%s 引数=%s", code, actualQ(gotName), actualQ(gotArgs))
		t.Logf("実際: ログのファイル名=%s", actualQ(filepath.Base(logPath)))
		t.Logf("実際: 標準エラー=%s", actualQ(stderr.String()))
		_, logStat := os.Stat(logPath)
		t.Logf("実際: ログのファイルの有無のエラー=%v", logStat)
		t.Logf("実際: エラー=%v", err)
		if gotName != "powershell.exe" || len(gotArgs) != 4 || gotArgs[0] != "-NoProfile" || gotArgs[1] != "-NonInteractive" || gotArgs[2] != "-Command" {
			t.Errorf("引数: %s %q", gotName, gotArgs)
		}
		if !strings.Contains(gotArgs[3], "-ArgumentList 'win _start --log ") {
			t.Errorf("スクリプト: %s", gotArgs[3])
		}
		base := filepath.Base(logPath)
		if !strings.HasPrefix(base, "koya-win-") || !strings.HasSuffix(base, ".log") {
			t.Errorf("ログのファイル名: %s", base)
		}
		if stderr.String() != "koya: x\n" {
			t.Errorf("標準エラー: %q", stderr.String())
		}
		if _, statErr := os.Stat(logPath); !os.IsNotExist(statErr) {
			t.Errorf("ログのファイルが残っています: %s", logPath)
		}
		if code == 0 && err != nil {
			t.Errorf("(a) %v", err)
		}
		if code == 1 && (err == nil || err.Error() != "管理者権限での実行に失敗しました（確認を拒否した場合もこうなります）: exit status 1") {
			t.Errorf("(b) %v", err)
		}
	}
}
