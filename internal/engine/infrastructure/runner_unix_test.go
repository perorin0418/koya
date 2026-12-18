//go:build !windows

package infrastructure

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// AC-0001-16: 詳細ログの 10 秒ごとの表示と、完了・失敗の行（10 秒の間隔はそのまま使う）。
func TestAC_0001_16_VerboseHeartbeatAndResult(t *testing.T) {
	var buf strings.Builder
	setVerbose(t, true, &buf)
	dir := t.TempDir()
	bin := fakeEngine(t, dir, "podman", `case "$1" in
image) sleep 12 ;;
ps) echo boom >&2; exit 1 ;;
esac`)
	r := &Runner{Bin: bin}
	_, errImage := r.Output("image", "inspect", "web")
	t.Logf("実際: image inspect のエラー=%v", errImage)
	if err := errImage; err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	t.Logf("実際: 1 つ目の詳細ログ=%s", actualQ(lines))
	if len(lines) != 3 || lines[0] != "koya: [詳細] 実行: podman image inspect web" ||
		lines[1] != "koya: [詳細] 実行中（10s 経過）: podman image inspect web" ||
		!regexp.MustCompile(`^koya: \[詳細\] 完了（12(\.\d{1,3})?s）$`).MatchString(lines[2]) {
		t.Errorf("1 つ目の行が違います:\n%s", buf.String())
	}
	buf.Reset()
	_, errPs := r.Output("ps", "-a")
	t.Logf("実際: ps のエラー=%v", errPs)
	if err := errPs; err == nil {
		t.Fatal("失敗するはずです")
	}
	lines = strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	t.Logf("実際: 2 つ目の詳細ログ=%s", actualQ(lines))
	if len(lines) != 2 || lines[0] != "koya: [詳細] 実行: podman ps -a" ||
		!regexp.MustCompile(`^koya: \[詳細\] 失敗（\d+(\.\d{1,3})?ms）: podman ps: boom$`).MatchString(lines[1]) {
		t.Errorf("2 つ目の行が違います:\n%s", buf.String())
	}
}

// AC-0001-28: 標準入出力をつなぐ形の失敗の行には「に失敗しました」が付かない。返るエラーには付く。
func TestAC_0001_28_VerboseRunFailure(t *testing.T) {
	var buf strings.Builder
	setVerbose(t, true, &buf)
	bin := fakeEngine(t, t.TempDir(), "podman", `[ "$1" = build ] && exit 1`)
	err := (&Runner{Bin: bin}).Run("build", "-t", "localhost/koya/base:latest", ".")
	t.Logf("実際: エラー=%v", err)
	t.Logf("実際: 詳細ログ=%s", actualQ(buf.String()))
	if err == nil || err.Error() != "podman build に失敗しました: exit status 1" {
		t.Errorf("エラー: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "koya: [詳細] 実行: podman build -t localhost/koya/base:latest .\n") ||
		!regexp.MustCompile(`koya: \[詳細\] 失敗（[^）]+）: exit status 1\n`).MatchString(out) {
		t.Errorf("詳細ログが違います:\n%s", out)
	}
}

// AC-0001-18（単体で確かめられる部分）: 詳細ログが無効なら何も出さない。CLI 全体（koya profiles）は cmd/koya で確かめる。
func TestAC_0001_18_SilentWhenNotVerbose(t *testing.T) {
	var buf strings.Builder
	setVerbose(t, false, &buf)
	bin := fakeEngine(t, t.TempDir(), "podman", "")
	r := &Runner{Bin: bin}
	_, _ = r.Output("images")
	_ = r.Run("build", ".")
	_ = r.Command("exec", "c", "true")
	t.Logf("実際: 詳細ログ=%s", actualQ(buf.String()))
	if buf.Len() != 0 {
		t.Errorf("詳細ログが出ています: %s", buf.String())
	}
}

// AC-0001-19: 詳細ログのコマンドラインの直し方。
func TestAC_0001_19_CommandLine(t *testing.T) {
	r := &Runner{Bin: "/usr/bin/podman"}
	got := r.CommandLine([]string{"volume", "create", "--opt", "o=addr=10.0.0.1,username=u,password=p,w",
		"", "a b", "a\nbc", strings.Repeat("x", 201), `x"y`})
	t.Logf("実際: コマンドライン=%s", actualQ(got))
	want := `podman volume create --opt o=addr=10.0.0.1,username=u,password=*** "" "a b" <4 文字の引数> <201 文字の引数> "x\"y"`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// AC-0001-21: 失敗したときのエラーの文（出力を受け取る形・終わったかだけを見る形・標準入出力をつなぐ形）。
func TestAC_0001_21_ErrorMessages(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "podman", `case "$1" in
image) echo "  no such image  " >&2; exit 1 ;;
volume) exit 2 ;;
build) exit 1 ;;
esac`)
	r := &Runner{Bin: bin}
	_, errImage := r.Output("image", "inspect", "web")
	t.Logf("実際: image inspect のエラー=%v", errImage)
	if err := errImage; err == nil || err.Error() != "podman image: no such image" {
		t.Errorf("image inspect: %v", err)
	}
	errVolume := r.Quiet("volume", "rm", "-f", "x")
	t.Logf("実際: volume rm のエラー=%v", errVolume)
	if err := errVolume; err == nil || err.Error() != "podman volume: exit status 2" {
		t.Errorf("volume rm: %v", err)
	}
	errBuild := r.Run("build", ".")
	t.Logf("実際: build のエラー=%v", errBuild)
	if err := errBuild; err == nil || err.Error() != "podman build に失敗しました: exit status 1" {
		t.Errorf("build: %v", err)
	}
}

// AC-0001-38: 起動できないときは Go が返すエラーの文をそのまま返す。
func TestAC_0001_38_StartFailureMessages(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{Bin: filepath.Join(dir, "podman")}
	errExec := r.Exec("exec", "-i", "c", "true")
	t.Logf("実際: 常駐のコンテナに入る処理のエラー=%v", errExec)
	if err := errExec; err == nil || err.Error() != "no such file or directory" {
		t.Errorf("常駐のコンテナに入る処理: %v", err)
	}
	err := r.Command("exec", "-i", "c", "true").Start()
	t.Logf("実際: 使い捨てのコンテナに入るコマンドのエラー=%v", err)
	if err == nil || err.Error() != "fork/exec "+dir+"/podman: no such file or directory" {
		t.Errorf("使い捨てのコンテナに入るコマンド: %v", err)
	}
}

// helperExecEnv が設定されていれば、この検査のプロセスは Exec でエンジンに置き換わる（AC-0004-53・AC-0001-17 の子）。
const helperExecEnv = "KOYA_TEST_EXEC_BIN"

func TestHelperExecProcess(t *testing.T) {
	bin := os.Getenv(helperExecEnv)
	if bin == "" {
		t.Skip("検査の子のプロセスとしてだけ動かす")
	}
	Verbose = os.Getenv("KOYA_TEST_VERBOSE") != ""
	VerboseOut = os.Stderr
	err := (&Runner{Bin: bin}).Exec("exec", "-i", "-w", "/w", "C", "true")
	os.Stderr.WriteString("koya: " + err.Error() + "\n")
	os.Exit(99)
}

func runExecHelper(t *testing.T, bin string, verbose bool) (exitCode, pid int, stderr string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperExecProcess$")
	cmd.Env = append(os.Environ(), helperExecEnv+"="+bin)
	if verbose {
		cmd.Env = append(cmd.Env, "KOYA_TEST_VERBOSE=1")
	}
	var se strings.Builder
	cmd.Stderr = &se
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, cmd.Process.Pid, se.String()
}

// AC-0004-53（単体で確かめられる部分）: 常駐のコンテナに入る exec で、koya のプロセスがエンジンに置き換わり、終了コードはエンジンのもの。
func TestAC_0004_53_ExecReplacesProcess(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	bin := fakeEngine(t, dir, "podman", `echo $$ > '`+pidFile+`'; exit 7`)
	code, pid, stderr := runExecHelper(t, bin, false)
	t.Logf("実際: 終了コード=%d", code)
	t.Logf("実際: 標準エラー=%s", actualQ(stderr))
	if code != 7 {
		t.Errorf("終了コード %d（7 のはず）", code)
	}
	if strings.Contains(stderr, "koya: ") {
		t.Errorf("koya: で始まる行が出ています: %s", stderr)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 偽の podman のプロセス ID=%s 起動したプロセス=%d", actualQ(strings.TrimSpace(string(b))), pid)
	if got, _ := strconv.Atoi(strings.TrimSpace(string(b))); got != pid {
		t.Errorf("偽の podman のプロセス ID %d が、起動したプロセス %d と違います", got, pid)
	}
}

// AC-0001-17（単体で確かめられる部分）: 常駐のコンテナに入る exec は「実行（ここからはコンテナの中）」の行だけ、
// 使い捨てのコンテナに入る exec は「実行」の行だけが出て、完了・失敗の行は出ない。koya run の全体は cmd/koya で確かめる。
func TestAC_0001_17_VerboseExecLines(t *testing.T) {
	bin := fakeEngine(t, t.TempDir(), "podman", `exit 0`)
	_, _, stderr := runExecHelper(t, bin, true)
	t.Logf("実際: 常駐のコンテナに入る exec の標準エラー=%s", actualQ(stderr))
	if stderr != "koya: [詳細] 実行（ここからはコンテナの中）: podman exec -i -w /w C true\n" {
		t.Errorf("常駐のコンテナに入る exec の行が違います: %q", stderr)
	}
	var buf strings.Builder
	setVerbose(t, true, &buf)
	cmd := (&Runner{Bin: bin}).Command("exec", "-i", "-w", "/w", "C", "true")
	errRun := cmd.Run()
	t.Logf("実際: 使い捨てのコンテナに入る exec のエラー=%v", errRun)
	if err := errRun; err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 使い捨てのコンテナに入る exec の詳細ログ=%s", actualQ(buf.String()))
	if buf.String() != "koya: [詳細] 実行: podman exec -i -w /w C true\n" {
		t.Errorf("使い捨てのコンテナに入る exec の行が違います: %q", buf.String())
	}
}
