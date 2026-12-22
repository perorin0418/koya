package application

import (
	"archive/zip"
	"bytes"
	"errors"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/engine/infrastructure"
)

const versionCall = "-H npipe:////./pipe/koya_docker version --format {{.Server.Os}}"

const installMsg = "koya: Windows コンテナ用のデーモン（Docker 29.9.3）を入れます。管理者権限の確認が出ます\n"

func eqCalls(t *testing.T, what string, got, want [][]string) {
	t.Helper()
	t.Logf("実際: %s=%s", what, actualQ(got))
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

// AC-0011-02（エンジンの部分）: 置き場所から作る Windows コンテナ用のエンジン。作るときに rootless の判定のコマンドを出さない。
func TestAC_0011_02_WindowsEngine(t *testing.T) {
	e := NewWindowsEngine(domain.DaemonPathsFor("", ""))
	r, ok := e.Runner.(*infrastructure.Runner)
	if ok {
		t.Logf("実際: 実行ファイル=%s 先頭に付ける引数=%s", actualQ(r.Bin), actualQ(r.Prefix))
	} else {
		t.Logf("実際: エンジン=%+v", e.Runner)
	}
	t.Logf("実際: 種類=%s rootless=%v Windows=%v", e.Kind, e.Rootless, e.Windows)
	if !ok || r.Bin != `C:\Program Files\koya\docker-29.9.3\docker.exe` || !reflect.DeepEqual(r.Prefix, []string{"-H", "npipe:////./pipe/koya_docker"}) {
		t.Errorf("エンジン: %+v", e.Runner)
	}
	if e.Kind != domain.Docker || e.Rootless || !e.Windows {
		t.Errorf("性質: %+v", e)
	}
}

// AC-0011-12: サービス koya-docker が無いときは、入れる（昇格して _install --user DOM\taro）。そのあと version を 1 回出す。
func TestAC_0011_12_EnsureInstalls(t *testing.T) {
	f := newDaemonFixture(t)
	f.svc.missing["koya-docker"] = true
	e, err := f.d.Ensure(baseOK)
	t.Logf("実際: エラー=%v エンジンがあるか=%v", err, e != nil)
	t.Logf("実際: 標準エラー=%s", actualQ(f.stderr.String()))
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.engine.joined()))
	if err != nil || e == nil || !e.Windows {
		t.Fatalf("Ensure: %v %v", e, err)
	}
	if f.stderr.String() != installMsg {
		t.Errorf("標準エラー: %q", f.stderr.String())
	}
	eqCalls(t, "昇格", f.elevated, [][]string{{"_install", "--user", `DOM\taro`}})
	if got := f.engine.joined(); !reflect.DeepEqual(got, []string{versionCall}) {
		t.Errorf("エンジンへのコマンド: %q", got)
	}
}

// AC-0011-13: サービスがあり状態の値が 1 で docker.exe がある → 起動する（昇格して _start）。
func TestAC_0011_13_EnsureStarts(t *testing.T) {
	f := newDaemonFixture(t)
	f.svc.states["koya-docker"] = []uint32{1}
	f.fs.write(t, f.d.Paths.DockerCLI(), "x")
	_, errEnsure := f.d.Ensure(baseOK)
	t.Logf("実際: エラー=%v", errEnsure)
	if err := errEnsure; err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 標準エラー=%s", actualQ(f.stderr.String()))
	t.Logf("実際: エンジンに渡した引数=%s", actualQ(f.engine.joined()))
	if f.stderr.String() != "koya: Windows コンテナ用のデーモンを起動します。管理者権限の確認が出ます\n" {
		t.Errorf("標準エラー: %q", f.stderr.String())
	}
	eqCalls(t, "昇格", f.elevated, [][]string{{"_start"}})
	if got := f.engine.joined(); !reflect.DeepEqual(got, []string{versionCall}) {
		t.Errorf("エンジンへのコマンド: %q", got)
	}
}

// AC-0011-14: 状態の値が 4 で docker.exe があれば何もしない。docker.exe が無ければ入れる。
func TestAC_0011_14_EnsureRunning(t *testing.T) {
	f := newDaemonFixture(t)
	f.svc.states["koya-docker"] = []uint32{4}
	f.fs.write(t, f.d.Paths.DockerCLI(), "x")
	_, errF := f.d.Ensure(baseOK)
	t.Logf("実際: docker.exe があるときのエラー=%v", errF)
	if err := errF; err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: docker.exe があるときの標準エラー=%s 昇格=%s エンジンに渡した引数=%s", actualQ(f.stderr.String()), actualQ(f.elevated), actualQ(f.engine.joined()))
	if f.stderr.Len() != 0 || len(f.elevated) != 0 || !reflect.DeepEqual(f.engine.joined(), []string{versionCall}) {
		t.Errorf("何もしないはずです: %q %q %q", f.stderr.String(), f.elevated, f.engine.joined())
	}
	g := newDaemonFixture(t)
	g.svc.states["koya-docker"] = []uint32{4}
	_, errG := g.d.Ensure(baseOK)
	t.Logf("実際: docker.exe が無いときのエラー=%v", errG)
	if err := errG; err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: docker.exe が無いときの標準エラー=%s", actualQ(g.stderr.String()))
	if g.stderr.String() != installMsg {
		t.Errorf("標準エラー: %q", g.stderr.String())
	}
	eqCalls(t, "昇格", g.elevated, [][]string{{"_install", "--user", `DOM\taro`}})
}

// AC-0011-15: パイプにつなげるユーザー（USERDOMAIN・USERNAME のどちらかが空）。
func TestAC_0011_15_EnsureUser(t *testing.T) {
	f := newDaemonFixture(t)
	f.svc.missing["koya-docker"] = true
	f.setEnv("USERDOMAIN", "")
	f.d.Ensure(baseOK)
	eqCalls(t, "(a)", f.elevated, [][]string{{"_install", "--user", "taro"}})
	g := newDaemonFixture(t)
	g.svc.missing["koya-docker"] = true
	g.setEnv("USERNAME", "")
	g.d.Ensure(baseOK)
	eqCalls(t, "(b)", g.elevated, [][]string{{"_install", "--user", ""}})
}

// AC-0011-16: 使える状態にする途中のエラー（ベースイメージ・コンテナー機能・昇格・サービスの状態）。
func TestAC_0011_16_EnsureErrors(t *testing.T) {
	baseErr := errors.New("この Windows（ビルド 14393）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください")
	f := newDaemonFixture(t)
	_, err := f.d.Ensure(func() (domain.WindowsBase, error) { return domain.WindowsBase{}, baseErr })
	t.Logf("実際: (a) エラー=%v サービスの操作=%s", err, actualQ(f.svc.log))
	if err != baseErr || len(f.svc.log) != 0 {
		t.Errorf("(a) %v %q", err, f.svc.log)
	}

	f = newDaemonFixture(t)
	f.svc.missing["vmcompute"] = true
	_, err = f.d.Ensure(baseOK)
	t.Logf("実際: (b) エラー=%v サービスの操作=%s 昇格=%s", err, actualQ(f.svc.log), actualQ(f.elevated))
	if err != domain.ErrNoContainersFeature || !reflect.DeepEqual(f.svc.log, []string{"state vmcompute"}) || len(f.elevated) != 0 {
		t.Errorf("(b) %v %q", err, f.svc.log)
	}

	f = newDaemonFixture(t)
	f.svc.missing["koya-docker"] = true
	elevErr := errors.New("管理者権限での実行に失敗しました（確認を拒否した場合もこうなります）: exit status 1")
	f.d.Elevate = func(...string) error { return elevErr }
	_, err = f.d.Ensure(baseOK)
	t.Logf("実際: (c) エラー=%v エンジンに渡した引数=%s", err, actualQ(f.engine.joined()))
	if err != elevErr || len(f.engine.calls) != 0 {
		t.Errorf("(c) %v %q", err, f.engine.joined())
	}

	f = newDaemonFixture(t)
	f.svc.stateErr["koya-docker"] = errors.New("サービス管理につなげません: x")
	_, err = f.d.Ensure(baseOK)
	t.Logf("実際: (d) エラー=%v 昇格=%s エンジンに渡した引数=%s", err, actualQ(f.elevated), actualQ(f.engine.joined()))
	if err == nil || err.Error() != "サービス管理につなげません: x" || len(f.elevated) != 0 || len(f.engine.calls) != 0 {
		t.Errorf("(d) %v", err)
	}
}

// AC-0011-17: 応答の待ち方（時計と待つ処理を差し替え）。
func TestAC_0011_17_EnsureWaitsForDaemon(t *testing.T) {
	setup := func(handle func([]string) reply) *daemonFixture {
		f := newDaemonFixture(t)
		f.svc.states["koya-docker"] = []uint32{4}
		f.fs.write(t, f.d.Paths.DockerCLI(), "x")
		f.engine.handle = handle
		return f
	}
	f := setup(func([]string) reply { return reply{out: "linux\n"} })
	_, errA := f.d.Ensure(baseOK)
	t.Logf("実際: (a) エラー=%v エンジンに渡した引数=%s", errA, actualQ(f.engine.joined()))
	if err := errA; err == nil || err.Error() != "koya のデーモンが Windows コンテナ用になっていません（linux）" || len(f.engine.calls) != 1 {
		t.Errorf("(a) %v", err)
	}
	n := 0
	f = setup(func([]string) reply {
		n++
		if n < 3 {
			return reply{stderr: "pipe not found", code: 1}
		}
		return reply{out: "windows\n"}
	})
	_, errB := f.d.Ensure(baseOK)
	t.Logf("実際: (b) エラー=%v 呼び出しの数=%d 待った時間=%v", errB, len(f.engine.calls), f.clock.sleeps)
	if err := errB; err != nil || len(f.engine.calls) != 3 || !reflect.DeepEqual(f.clock.sleeps, []time.Duration{time.Second, time.Second}) {
		t.Errorf("(b) %v calls=%d sleeps=%v", err, len(f.engine.calls), f.clock.sleeps)
	}
	f = setup(func([]string) reply { return reply{stderr: "pipe not found", code: 1} })
	start := f.clock.now
	_, err := f.d.Ensure(baseOK)
	t.Logf("実際: (c) エラー=%v 経過=%v", err, f.clock.now.Sub(start))
	if err == nil || err.Error() != "Windows コンテナ用のデーモンが応答しません: docker.exe version: pipe not found" || f.clock.now.Sub(start) <= 90*time.Second {
		t.Errorf("(c) %v（%v 経過）", err, f.clock.now.Sub(start))
	}
}

// AC-0011-19: 入れも起動もしない経路のエンジン。
func TestAC_0011_19_Attach(t *testing.T) {
	cases := []struct {
		setup func(*daemonFixture)
		want  string
	}{
		{func(f *daemonFixture) { f.svc.missing["koya-docker"] = true }, "Windows コンテナ用のデーモンが入っていません（koya run --win か koya win setup で入れます）"},
		{func(f *daemonFixture) { f.svc.states["koya-docker"] = []uint32{1} }, "Windows コンテナ用のデーモンが止まっています（koya win setup で起動します）"},
		{func(f *daemonFixture) { f.svc.states["koya-docker"] = []uint32{2} }, "Windows コンテナ用のデーモンが止まっています（koya win setup で起動します）"},
		{func(f *daemonFixture) { f.svc.states["koya-docker"] = []uint32{4} }, ""},
		{func(f *daemonFixture) {
			f.svc.stateErr["koya-docker"] = errors.New("サービス管理につなげません: x")
		}, "サービス管理につなげません: x"},
	}
	for i, c := range cases {
		f := newDaemonFixture(t)
		c.setup(f)
		e, err := f.d.Attach()
		t.Logf("実際: (%c) エラー=%v エンジンがあるか=%v エンジンに渡した引数=%s 昇格=%s", 'a'+i, err, e != nil, actualQ(f.engine.joined()), actualQ(f.elevated))
		if c.want == "" {
			if err != nil || e == nil || !e.Windows || len(f.engine.calls) != 0 {
				t.Errorf("(%c) %v %q", 'a'+i, err, f.engine.joined())
			}
		} else if err == nil || err.Error() != c.want {
			t.Errorf("(%c) %v", 'a'+i, err)
		}
		if len(f.elevated) != 0 {
			t.Errorf("(%c) 昇格しています", 'a'+i)
		}
	}
}

// AC-0011-23: koya win uninstall の処理。
func TestAC_0011_23_RequestUninstall(t *testing.T) {
	f := newDaemonFixture(t)
	f.svc.missing["koya-docker"] = true
	errA := f.d.RequestUninstall()
	t.Logf("実際: (a) エラー=%v 昇格=%s", errA, actualQ(f.elevated))
	t.Logf("実際: (a) 標準エラー=%s", actualQ(f.stderr.String()))
	if err := errA; err != nil || len(f.elevated) != 0 || strings.Contains(f.stderr.String(), "外します") ||
		!strings.Contains(f.stderr.String(), "の下の dockerd.exe などを消しました") {
		t.Errorf("(a) %v %q %q", err, f.elevated, f.stderr.String())
	}
	f = newDaemonFixture(t)
	f.admin = false
	errB := f.d.RequestUninstall()
	t.Logf("実際: (b) エラー=%v サービスの操作=%s", errB, actualQ(f.svc.log))
	t.Logf("実際: (b) 標準エラー=%s", actualQ(f.stderr.String()))
	if err := errB; err != nil || f.stderr.String() != "koya: Windows コンテナ用のデーモンを外します。管理者権限の確認が出ます\n" || len(f.svc.log) != 0 {
		t.Errorf("(b) %v %q", err, f.stderr.String())
	}
	eqCalls(t, "(b) 昇格", f.elevated, [][]string{{"_uninstall"}})
	f = newDaemonFixture(t)
	asked := false
	f.d.IsAdmin = func() bool { asked = true; return true }
	f.d.HostBuild = func() (int, error) {
		return 0, errors.New("OS のバージョンを取得できません（0xc0000001）")
	}
	errC := f.d.RequestUninstall()
	t.Logf("実際: (c) エラー=%v 管理者かを調べたか=%v 昇格=%s サービスの操作=%s", errC, asked, actualQ(f.elevated), actualQ(f.svc.log))
	if err := errC; err == nil || err.Error() != "OS のバージョンを取得できません（0xc0000001）" || asked || len(f.elevated) != 0 || len(f.svc.log) != 0 {
		t.Errorf("(c) %v", err)
	}
}

func dockerZip(t *testing.T, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, _ := zw.Create(n)
		w.Write([]byte("bin:" + n))
	}
	zw.Close()
	return buf.Bytes()
}

// installFixture は koya win _install の検査の差し替え（管理者、vmcompute あり、取得元は zip を返す）。
func installFixture(t *testing.T, zipNames ...string) *daemonFixture {
	f := newDaemonFixture(t)
	f.svc.missing["koya-docker"] = true
	if len(zipNames) == 0 {
		zipNames = []string{"docker/dockerd.exe", "docker/docker.exe"}
	}
	f.serveZip(dockerZip(t, zipNames...))
	f.d.CombinedOutput = func(name string, args ...string) ([]byte, error) {
		f.execs = append(f.execs, append([]string{name}, args...))
		if strings.HasSuffix(name, "dockerd.exe") {
			f.svc.missing["koya-docker"] = false
			f.svc.states["koya-docker"] = []uint32{4}
		}
		return nil, nil
	}
	return f
}

// AC-0011-24: 新しく入れる（取得・展開・設定・登録・起動）。
func TestAC_0011_24_Install(t *testing.T) {
	f := installFixture(t)
	errInstall := f.d.Install(`DOM\taro`)
	t.Logf("実際: エラー=%v", errInstall)
	if err := errInstall; err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 標準エラー=%s", actualQ(f.stderr.String()))
	t.Logf("実際: daemon.json=%s", actualQ(f.fs.read(`C:\ProgramData\koya\daemon.json`)))
	t.Logf("実際: サービスの操作=%s", actualQ(f.svc.log))
	t.Logf("実際: 取得元=%s", actualQ(f.fetched))
	want := "koya: https://download.docker.com/win/static/stable/x86_64/docker-29.9.3.zip を取ってきます\n" +
		`koya: C:\Program Files\koya\docker-29.9.3 に展開しました` + "\n" +
		`koya: サービス koya-docker を登録しました（パイプにつなげるユーザー: DOM\taro）` + "\n"
	if f.stderr.String() != want {
		t.Errorf("標準エラー:\n%s", f.stderr.String())
	}
	if got := f.fs.read(`C:\ProgramData\koya\daemon.json`); got != "{}\n" {
		t.Errorf("daemon.json: %q", got)
	}
	eqCalls(t, "dockerd.exe", f.execs, [][]string{{`C:\Program Files\koya\docker-29.9.3\dockerd.exe`,
		"--register-service", "--service-name", "koya-docker", "-H", "npipe:////./pipe/koya_docker",
		"--data-root", `C:\ProgramData\koya\docker`, "--exec-root", `C:\ProgramData\koya\exec-root`,
		"--pidfile", `C:\ProgramData\koya\docker.pid`, "--config-file", `C:\ProgramData\koya\daemon.json`, "--group", `DOM\taro`}})
	if !contains(f.svc.log, "start koya-docker") {
		t.Errorf("サービスを起動していません: %q", f.svc.log)
	}
	if !reflect.DeepEqual(f.fetched, []string{"https://download.docker.com/win/static/stable/x86_64/docker-29.9.3.zip"}) {
		t.Errorf("取得元: %q", f.fetched)
	}
	for _, n := range []string{"dockerd.exe", "docker.exe"} {
		got := f.fs.read(`C:\Program Files\koya\docker-29.9.3\` + n)
		t.Logf("実際: 展開先の %s=%s", n, actualQ(got))
		if got != "bin:docker/"+n {
			t.Errorf("展開先の %s: %q", n, got)
		}
	}
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// AC-0011-25: すでにあるもの（dockerd.exe・サービス・daemon.json）と、登録の失敗。
func TestAC_0011_25_InstallVariants(t *testing.T) {
	p := domain.DaemonPathsFor("", "")
	// (a)
	f := installFixture(t)
	f.fs.write(t, p.Dockerd(), "x")
	f.fs.write(t, p.Config, `{"debug":true}`)
	f.svc.missing["koya-docker"] = false
	f.svc.states["koya-docker"] = []uint32{4}
	errA := f.d.Install(`DOM\taro`)
	t.Logf("実際: (a) エラー=%v 取得元=%s 実行したもの=%s サービスの操作=%s daemon.json=%s", errA, actualQ(f.fetched), actualQ(f.execs), actualQ(f.svc.log), actualQ(f.fs.read(p.Config)))
	if err := errA; err != nil || len(f.fetched) != 0 || len(f.execs) != 0 || f.fs.read(p.Config) != `{"debug":true}` ||
		contains(f.svc.log, "stop koya-docker") || !contains(f.svc.log, "start koya-docker") {
		t.Errorf("(a) %v fetched=%q execs=%q log=%q", err, f.fetched, f.execs, f.svc.log)
	}
	// (b)
	f = installFixture(t)
	f.svc.missing["koya-docker"] = false
	f.svc.states["koya-docker"] = []uint32{4}
	errB := f.d.Install(`DOM\taro`)
	t.Logf("実際: (b) エラー=%v", errB)
	if err := errB; err != nil {
		t.Fatalf("(b) %v", err)
	}
	t.Logf("実際: (b) 実行したもの=%s サービスの操作=%s", actualQ(f.execs), actualQ(f.svc.log))
	t.Logf("実際: (b) 標準エラー=%s", actualQ(f.stderr.String()))
	t.Logf("実際: (b) 取得元=%s", actualQ(f.fetched))
	stopped := strings.Index(strings.Join(f.svc.log, "\n")+"\n", "stop koya-docker\nstate koya-docker\n")
	if len(f.fetched) != 1 || stopped < 0 || len(f.execs) != 2 ||
		!reflect.DeepEqual(f.execs[0], []string{"sc.exe", "delete", "koya-docker"}) || !strings.HasSuffix(f.execs[1][0], "dockerd.exe") ||
		!strings.Contains(f.stderr.String(), "koya: サービス koya-docker の登録を外しました\n") {
		t.Errorf("(b) execs=%q log=%q stderr=%q", f.execs, f.svc.log, f.stderr.String())
	}
	// (c)
	f = installFixture(t)
	f.fs.write(t, p.Dockerd(), "x")
	errC := f.d.Install("")
	t.Logf("実際: (c) エラー=%v", errC)
	if err := errC; err != nil {
		t.Fatalf("(c) %v", err)
	}
	args := f.execs[0]
	t.Logf("実際: (c) dockerd.exe に渡した引数=%s", actualQ(args))
	t.Logf("実際: (c) 標準エラー=%s", actualQ(f.stderr.String()))
	if args[len(args)-2] != "--config-file" || args[len(args)-1] != p.Config ||
		!strings.Contains(f.stderr.String(), "koya: サービス koya-docker を登録しました（パイプにつなげるユーザー: ）\n") {
		t.Errorf("(c) %q %q", args, f.stderr.String())
	}
	// (d)
	f = installFixture(t)
	f.fs.write(t, p.Dockerd(), "x")
	f.d.CombinedOutput = func(string, ...string) ([]byte, error) { return []byte("access denied"), errors.New("exit status 1") }
	errD := f.d.Install(`DOM\taro`)
	t.Logf("実際: (d) エラー=%v サービスの操作=%s", errD, actualQ(f.svc.log))
	if err := errD; err == nil || err.Error() != "サービス koya-docker を登録できません: exit status 1\naccess denied" || contains(f.svc.log, "start koya-docker") {
		t.Errorf("(d) %v", err)
	}
}

// AC-0011-26: koya win _install のエラー（管理者でない・コンテナー機能が無い・zip に dockerd.exe が無い）。
func TestAC_0011_26_InstallErrors(t *testing.T) {
	f := installFixture(t)
	f.admin = false
	errA := f.d.Install("u")
	t.Logf("実際: (a) エラー=%v サービスの操作=%s", errA, actualQ(f.svc.log))
	if err := errA; err != domain.ErrNotAdmin || len(f.svc.log) != 0 {
		t.Errorf("(a) %v", err)
	}
	f = installFixture(t)
	f.svc.missing["vmcompute"] = true
	errB := f.d.Install("u")
	t.Logf("実際: (b) エラー=%v 取得元=%s", errB, actualQ(f.fetched))
	if err := errB; err != domain.ErrNoContainersFeature || len(f.fetched) != 0 {
		t.Errorf("(b) %v", err)
	}
	f = installFixture(t, "docker/docker.exe")
	err := f.d.Install("u")
	t.Logf("実際: (c) エラー=%v 実行したもの=%s", err, actualQ(f.execs))
	t.Logf("実際: (c) 標準エラー=%s", actualQ(f.stderr.String()))
	if err == nil || err.Error() != `C:\Program Files\koya\docker-29.9.3 に展開できません: docker-29.9.3.zip に dockerd.exe がありません` ||
		strings.Contains(f.stderr.String(), "に展開しました") || len(f.execs) != 0 {
		t.Errorf("(c) %v %q", err, f.stderr.String())
	}
}

// AC-0011-41: 登録したあとの起動の失敗では、登録したサービスを外さない。
func TestAC_0011_41_InstallStartFails(t *testing.T) {
	p := domain.DaemonPathsFor("", "")
	f := installFixture(t)
	f.fs.write(t, p.Dockerd(), "x")
	e1053 := syscall.Errno(1053)
	f.svc.startErr = e1053
	err := f.d.Install(`DOM\taro`)
	t.Logf("実際: (a) エラー=%v", err)
	if err == nil || err.Error() != "サービス koya-docker を起動できません: "+e1053.Error() {
		t.Errorf("(a) %v", err)
	}
	g := installFixture(t)
	g.fs.write(t, p.Dockerd(), "x")
	g.d.CombinedOutput = func(name string, args ...string) ([]byte, error) {
		g.execs = append(g.execs, append([]string{name}, args...))
		g.svc.missing["koya-docker"] = false
		g.svc.states["koya-docker"] = []uint32{1}
		return nil, nil
	}
	err2 := g.d.Install(`DOM\taro`)
	t.Logf("実際: (b) エラー=%v", err2)
	if err2 == nil || err2.Error() != "サービス koya-docker の状態が変わりません（状態: 1）" {
		t.Errorf("(b) %v", err2)
	}
	for _, x := range []*daemonFixture{f, g} {
		t.Logf("実際: 標準エラー=%s サービスの操作=%s 実行したもの=%s", actualQ(x.stderr.String()), actualQ(x.svc.log), actualQ(x.execs))
		if !strings.Contains(x.stderr.String(), `koya: サービス koya-docker を登録しました（パイプにつなげるユーザー: DOM\taro）`) ||
			contains(x.svc.log, "stop koya-docker") || len(x.execs) != 1 {
			t.Errorf("登録したサービスを外しています: %q %q", x.svc.log, x.execs)
		}
	}
}

// scmFake は Windows の API（サービス管理）の偽物。
type scmFake struct {
	managerErrs []error // OpenSCManager の呼ばれた順のエラー
	opened      int
	exists      bool
	states      []uint32
	startErr    error
	controlErr  error
	started     bool
	stopped     bool // ControlStop が呼ばれた
}

func (s *scmFake) OpenSCManager() (uintptr, error) {
	i := s.opened
	s.opened++
	if i < len(s.managerErrs) && s.managerErrs[i] != nil {
		return 0, s.managerErrs[i]
	}
	return 1, nil
}
func (s *scmFake) OpenService(uintptr, string, uint32) (uintptr, error) {
	if !s.exists {
		return 0, syscall.Errno(1060)
	}
	return 2, nil
}
func (s *scmFake) QueryServiceStatus(uintptr) (uint32, error) {
	v := s.states[0]
	if len(s.states) > 1 {
		s.states = s.states[1:]
	}
	return v, nil
}
func (s *scmFake) StartService(uintptr) error { s.started = true; return s.startErr }
func (s *scmFake) ControlStop(uintptr) error  { s.stopped = true; return s.controlErr }
func (s *scmFake) CloseServiceHandle(uintptr) {}

// AC-0011-29: koya win _start の処理（Windows の API と時計を差し替え）。
func TestAC_0011_29_Start(t *testing.T) {
	denied := syscall.Errno(5)
	run := func(s *scmFake, admin bool) (*daemonFixture, error) {
		f := newDaemonFixture(t)
		f.d.Services = infrastructure.Services{API: s}
		f.admin = admin
		return f, f.d.Start()
	}
	f, err := run(&scmFake{exists: true, states: []uint32{2, 2, 4}}, true)
	t.Logf("実際: (a) エラー=%v 待った時間=%v", err, f.clock.sleeps)
	if err != nil || !reflect.DeepEqual(f.clock.sleeps, []time.Duration{500 * time.Millisecond, 500 * time.Millisecond}) {
		t.Errorf("(a) %v %v", err, f.clock.sleeps)
	}
	_, err = run(&scmFake{exists: true, states: []uint32{4}, startErr: syscall.Errno(1056)}, true)
	t.Logf("実際: (b) エラー=%v", err)
	if err != nil {
		t.Errorf("(b) %v", err)
	}
	_, err = run(&scmFake{exists: true, states: []uint32{4}, startErr: syscall.Errno(1058)}, true)
	t.Logf("実際: (c) エラー=%v", err)
	if err == nil || err.Error() != "サービス koya-docker を起動できません: "+syscall.Errno(1058).Error() {
		t.Errorf("(c) %v", err)
	}
	f, err = run(&scmFake{exists: true, states: []uint32{2}}, true)
	t.Logf("実際: (d) エラー=%v 経過=%v", err, f.clock.now.Sub(time.Unix(1000, 0)))
	if err == nil || err.Error() != "サービス koya-docker の状態が変わりません（状態: 2）" || f.clock.now.Sub(time.Unix(1000, 0)) <= 60*time.Second {
		t.Errorf("(d) %v", err)
	}
	s := &scmFake{exists: true, states: []uint32{4}}
	_, err = run(s, false)
	t.Logf("実際: (e) エラー=%v 起動したか=%v", err, s.started)
	if err != domain.ErrNotAdmin || s.started {
		t.Errorf("(e) %v", err)
	}
	_, err = run(&scmFake{managerErrs: []error{denied}}, true)
	t.Logf("実際: (f) エラー=%v", err)
	if err == nil || err.Error() != "サービス koya-docker を起動できません: サービス管理につなげません: "+denied.Error() {
		t.Errorf("(f) %v", err)
	}
}

// uninstallFixture は koya win _uninstall の検査の差し替え（<PF>\koya の下に docker-28.0.0 と docker-29.9.3、<PD>\koya\docker にファイル）。
func uninstallFixture(t *testing.T, s *scmFake, extra ...string) *daemonFixture {
	f := newDaemonFixture(t)
	f.d.Services = infrastructure.Services{API: s}
	for _, p := range append([]string{`C:\Program Files\koya\docker-28.0.0\dockerd.exe`, `C:\ProgramData\koya\docker\image.db`}, extra...) {
		f.fs.write(t, p, "x")
	}
	return f
}

// AC-0011-30: koya win _uninstall の処理（サービスを外し、docker-* と <PF>\koya を消し、データは残す）。
func TestAC_0011_30_Uninstall(t *testing.T) {
	s := &scmFake{exists: true, states: []uint32{4, 1}}
	f := uninstallFixture(t, s, `C:\Program Files\koya\docker-29.9.3\dockerd.exe`)
	errUninstall := f.d.Uninstall()
	t.Logf("実際: エラー=%v 停止を頼んだか=%v", errUninstall, s.stopped)
	if err := errUninstall; err != nil {
		t.Fatal(err)
	}
	t.Logf("実際: 標準エラー=%s", actualQ(f.stderr.String()))
	t.Logf("実際: <PF>\\koya の有無=%v image.db の有無=%v", f.fs.exists(`C:\Program Files\koya`), f.fs.exists(`C:\ProgramData\koya\docker\image.db`))
	if !s.stopped {
		t.Errorf("ControlService で停止を頼んでいません")
	}
	eqCalls(t, "sc.exe", f.execs, [][]string{{"sc.exe", "delete", "koya-docker"}})
	want := "koya: サービス koya-docker の登録を外しました\n" +
		`koya: C:\Program Files\koya の下の dockerd.exe などを消しました。イメージとコンテナは C:\ProgramData\koya\docker に残っています` + "\n"
	if f.stderr.String() != want {
		t.Errorf("標準エラー:\n%s", f.stderr.String())
	}
	if f.fs.exists(`C:\Program Files\koya`) || !f.fs.exists(`C:\ProgramData\koya\docker\image.db`) {
		t.Errorf("消し方が違います")
	}
}

// AC-0011-31: koya win _uninstall のサービスが無いとき・失敗するとき。
func TestAC_0011_31_UninstallVariants(t *testing.T) {
	denied := syscall.Errno(5)
	f := uninstallFixture(t, &scmFake{exists: false}, `C:\Program Files\koya\notes.txt`)
	errA := f.d.Uninstall()
	t.Logf("実際: (a) エラー=%v 実行したもの=%s docker-28.0.0 の有無=%v notes.txt の有無=%v", errA, actualQ(f.execs), f.fs.exists(`C:\Program Files\koya\docker-28.0.0`), f.fs.exists(`C:\Program Files\koya\notes.txt`))
	t.Logf("実際: (a) 標準エラー=%s", actualQ(f.stderr.String()))
	if err := errA; err != nil || len(f.execs) != 0 || f.fs.exists(`C:\Program Files\koya\docker-28.0.0`) ||
		!f.fs.exists(`C:\Program Files\koya\notes.txt`) ||
		f.stderr.String() != `koya: C:\Program Files\koya の下の dockerd.exe などを消しました。イメージとコンテナは C:\ProgramData\koya\docker に残っています`+"\n" {
		t.Errorf("(a) %v %q", err, f.stderr.String())
	}
	f = uninstallFixture(t, &scmFake{exists: true, states: []uint32{1}, controlErr: syscall.Errno(1062)})
	f.d.CombinedOutput = func(string, ...string) ([]byte, error) {
		return []byte("[SC] DeleteService FAILED 1072"), errors.New("exit status 1")
	}
	errB := f.d.Uninstall()
	t.Logf("実際: (b) エラー=%v docker-28.0.0 の有無=%v", errB, f.fs.exists(`C:\Program Files\koya\docker-28.0.0`))
	if err := errB; err == nil || err.Error() != "サービス koya-docker の登録を外せません: exit status 1\n[SC] DeleteService FAILED 1072" || !f.fs.exists(`C:\Program Files\koya\docker-28.0.0`) {
		t.Errorf("(b) %v", err)
	}
	f = uninstallFixture(t, &scmFake{exists: true, states: []uint32{4}, controlErr: denied})
	errC := f.d.Uninstall()
	t.Logf("実際: (c) エラー=%v", errC)
	if err := errC; err == nil || err.Error() != "サービス koya-docker を止められません: "+denied.Error() {
		t.Errorf("(c) %v", err)
	}
	f = uninstallFixture(t, &scmFake{exists: true, states: []uint32{4}})
	f.admin = false
	errD := f.d.Uninstall()
	t.Logf("実際: (d) エラー=%v docker-28.0.0 の有無=%v", errD, f.fs.exists(`C:\Program Files\koya\docker-28.0.0`))
	if err := errD; err != domain.ErrNotAdmin || !f.fs.exists(`C:\Program Files\koya\docker-28.0.0`) {
		t.Errorf("(d) %v", err)
	}
	f = uninstallFixture(t, &scmFake{exists: true, states: []uint32{4}, managerErrs: []error{nil, denied}})
	errE := f.d.Uninstall()
	t.Logf("実際: (e) エラー=%v docker-28.0.0 の有無=%v", errE, f.fs.exists(`C:\Program Files\koya\docker-28.0.0`))
	if err := errE; err == nil || err.Error() != "サービス koya-docker を止められません: サービス管理につなげません: "+denied.Error() || !f.fs.exists(`C:\Program Files\koya\docker-28.0.0`) {
		t.Errorf("(e) %v", err)
	}
}

func baseFor(build int) (domain.WindowsBase, error) {
	if build >= 26100 {
		return domain.WindowsBase{Tag: "ltsc2025", Isolation: "process"}, nil
	}
	return domain.WindowsBase{}, errors.New("この Windows（ビルド 14393）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください")
}

// AC-0011-32: koya win status の文。
func TestAC_0011_32_Status(t *testing.T) {
	f := newDaemonFixture(t)
	f.svc.states["koya-docker"] = []uint32{4}
	want := "Docker の版（固定）: 29.9.3\n" +
		"ホストのビルド: 26100 → ベースイメージ windows/server:ltsc2025、分離: process\n" +
		"コンテナー機能: 有効\n" +
		"サービス koya-docker: 起動中（npipe:////./pipe/koya_docker）\n" +
		`実行ファイル: C:\Program Files\koya\docker-29.9.3` + "\n" +
		`データ: C:\ProgramData\koya\docker` + "\n"
	got := f.d.Status(baseFor)
	t.Logf("実際: 標準出力=%s", actualQ(got))
	if got != want {
		t.Errorf("got:\n%s", got)
	}
}

// AC-0011-33: koya win status の文（ベースイメージが決まらない・停止中・状態を調べるエラー）。
func TestAC_0011_33_StatusVariants(t *testing.T) {
	f := newDaemonFixture(t)
	f.d.HostBuild = func() (int, error) { return 14393, nil }
	f.svc.missing["vmcompute"] = true
	f.svc.missing["koya-docker"] = true
	lines := strings.Split(f.d.Status(baseFor), "\n")
	t.Logf("実際: (a) 標準出力の行=%s", actualQ(lines))
	if lines[1] != "ホストのビルド: 14393（この Windows（ビルド 14393）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください）" ||
		lines[2] != "コンテナー機能: 無効" || lines[3] != "サービス koya-docker: 未登録" || lines[4] != `実行ファイル: C:\Program Files\koya\docker-29.9.3` ||
		lines[5] != `データ: C:\ProgramData\koya\docker` {
		t.Errorf("(a) %q", lines)
	}
	f = newDaemonFixture(t)
	f.svc.states["koya-docker"] = []uint32{1}
	lines = strings.Split(f.d.Status(baseFor), "\n")
	t.Logf("実際: (b) 標準出力の行=%s", actualQ(lines))
	if lines[3] != "サービス koya-docker: 停止中" {
		t.Errorf("(b) %q", lines)
	}
	f = newDaemonFixture(t)
	x := errors.New("サービス管理につなげません: x")
	f.svc.stateErr["koya-docker"], f.svc.stateErr["vmcompute"] = x, x
	lines = strings.Split(f.d.Status(baseFor), "\n")
	t.Logf("実際: (c) 標準出力の行=%s", actualQ(lines))
	if lines[2] != "コンテナー機能: 無効" || lines[3] != "サービス koya-docker: サービス管理につなげません: x" {
		t.Errorf("(c) %q", lines)
	}
}

// AC-0011-10: サービス vmcompute が無いときの「コンテナー」機能の確かめ（サービスの状態を調べる処理を差し替え）。
func TestAC_0011_10_ContainersFeature(t *testing.T) {
	f := newDaemonFixture(t)
	f.svc.missing["vmcompute"] = true
	errFeature := f.d.CheckContainersFeature()
	t.Logf("実際: エラー=%v", errFeature)
	if err := errFeature; err != domain.ErrNoContainersFeature {
		t.Errorf("%v", err)
	}
}

// 古いサービスの登録を外せないとき（REQ-0011-10 の (7)・REQ-0011-13 の (a)）は、そのエラーで終わり、
// 入れるときは dockerd.exe で登録し直さず、外すときは実行ファイルのフォルダーを消さない。
func TestRemoveOldServiceFailures(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(f *daemonFixture)
		want string
	}{
		{"止める依頼の失敗", func(f *daemonFixture) { f.svc.stopErr = errors.New("denied") }, "サービス koya-docker を止められません: denied"},
		{"60 秒の期限切れ", func(f *daemonFixture) { f.svc.stuck = true }, "サービス koya-docker の状態が変わりません（状態: 4）"},
		{"sc.exe delete の失敗", func(f *daemonFixture) {
			f.d.CombinedOutput = func(name string, args ...string) ([]byte, error) {
				f.execs = append(f.execs, append([]string{name}, args...))
				return []byte("out"), errors.New("exit status 5")
			}
		}, "サービス koya-docker の登録を外せません: exit status 5\nout"},
	} {
		for _, op := range []string{"_install", "_uninstall"} {
			f := installFixture(t)
			f.svc.missing["koya-docker"] = false
			f.svc.states["koya-docker"] = []uint32{4}
			c.set(f)
			var err error
			if op == "_install" {
				err = f.d.Install(`DOM\taro`)
			} else {
				f.fs.write(t, f.d.Paths.Dockerd(), "x")
				err = f.d.Uninstall()
			}
			t.Logf("実際: %s %s: エラー=%v 実行したもの=%s", op, c.name, err, actualQ(f.execs))
			if err == nil || err.Error() != c.want {
				t.Errorf("%s %s: %v", op, c.name, err)
			}
			for _, x := range f.execs {
				if strings.HasSuffix(x[0], "dockerd.exe") {
					t.Errorf("%s %s: 登録し直した: %q", op, c.name, x)
				}
			}
			if _, err := f.fs.Stat(f.d.Paths.Dockerd()); err != nil {
				t.Errorf("%s %s: 実行ファイルのフォルダーが消えた: %v", op, c.name, err)
			}
		}
	}
}
