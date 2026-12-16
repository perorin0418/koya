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
	if _, err := f.d.Ensure(baseOK); err != nil {
		t.Fatal(err)
	}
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
	if _, err := f.d.Ensure(baseOK); err != nil {
		t.Fatal(err)
	}
	if f.stderr.Len() != 0 || len(f.elevated) != 0 || !reflect.DeepEqual(f.engine.joined(), []string{versionCall}) {
		t.Errorf("何もしないはずです: %q %q %q", f.stderr.String(), f.elevated, f.engine.joined())
	}
	g := newDaemonFixture(t)
	g.svc.states["koya-docker"] = []uint32{4}
	if _, err := g.d.Ensure(baseOK); err != nil {
		t.Fatal(err)
	}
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
	if err != baseErr || len(f.svc.log) != 0 {
		t.Errorf("(a) %v %q", err, f.svc.log)
	}

	f = newDaemonFixture(t)
	f.svc.missing["vmcompute"] = true
	_, err = f.d.Ensure(baseOK)
	if err != domain.ErrNoContainersFeature || !reflect.DeepEqual(f.svc.log, []string{"state vmcompute"}) || len(f.elevated) != 0 {
		t.Errorf("(b) %v %q", err, f.svc.log)
	}

	f = newDaemonFixture(t)
	f.svc.missing["koya-docker"] = true
	elevErr := errors.New("管理者権限での実行に失敗しました（確認を拒否した場合もこうなります）: exit status 1")
	f.d.Elevate = func(...string) error { return elevErr }
	_, err = f.d.Ensure(baseOK)
	if err != elevErr || len(f.engine.calls) != 0 {
		t.Errorf("(c) %v %q", err, f.engine.joined())
	}

	f = newDaemonFixture(t)
	f.svc.stateErr["koya-docker"] = errors.New("サービス管理につなげません: x")
	_, err = f.d.Ensure(baseOK)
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
	if _, err := f.d.Ensure(baseOK); err == nil || err.Error() != "koya のデーモンが Windows コンテナ用になっていません（linux）" || len(f.engine.calls) != 1 {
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
	if _, err := f.d.Ensure(baseOK); err != nil || len(f.engine.calls) != 3 || !reflect.DeepEqual(f.clock.sleeps, []time.Duration{time.Second, time.Second}) {
		t.Errorf("(b) %v calls=%d sleeps=%v", err, len(f.engine.calls), f.clock.sleeps)
	}
	f = setup(func([]string) reply { return reply{stderr: "pipe not found", code: 1} })
	start := f.clock.now
	_, err := f.d.Ensure(baseOK)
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
	if err := f.d.RequestUninstall(); err != nil || len(f.elevated) != 0 || strings.Contains(f.stderr.String(), "外します") ||
		!strings.Contains(f.stderr.String(), "の下の dockerd.exe などを消しました") {
		t.Errorf("(a) %v %q %q", err, f.elevated, f.stderr.String())
	}
	f = newDaemonFixture(t)
	f.admin = false
	if err := f.d.RequestUninstall(); err != nil || f.stderr.String() != "koya: Windows コンテナ用のデーモンを外します。管理者権限の確認が出ます\n" || len(f.svc.log) != 0 {
		t.Errorf("(b) %v %q", err, f.stderr.String())
	}
	eqCalls(t, "(b) 昇格", f.elevated, [][]string{{"_uninstall"}})
	f = newDaemonFixture(t)
	asked := false
	f.d.IsAdmin = func() bool { asked = true; return true }
	f.d.HostBuild = func() (int, error) {
		return 0, errors.New("OS のバージョンを取得できません（0xc0000001）")
	}
	if err := f.d.RequestUninstall(); err == nil || err.Error() != "OS のバージョンを取得できません（0xc0000001）" || asked || len(f.elevated) != 0 || len(f.svc.log) != 0 {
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
	if err := f.d.Install(`DOM\taro`); err != nil {
		t.Fatal(err)
	}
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
		if got := f.fs.read(`C:\Program Files\koya\docker-29.9.3\` + n); got != "bin:docker/"+n {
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
	if err := f.d.Install(`DOM\taro`); err != nil || len(f.fetched) != 0 || len(f.execs) != 0 || f.fs.read(p.Config) != `{"debug":true}` ||
		contains(f.svc.log, "stop koya-docker") || !contains(f.svc.log, "start koya-docker") {
		t.Errorf("(a) %v fetched=%q execs=%q log=%q", err, f.fetched, f.execs, f.svc.log)
	}
	// (b)
	f = installFixture(t)
	f.svc.missing["koya-docker"] = false
	f.svc.states["koya-docker"] = []uint32{4}
	if err := f.d.Install(`DOM\taro`); err != nil {
		t.Fatalf("(b) %v", err)
	}
	if !contains(f.svc.log, "stop koya-docker") || len(f.execs) != 2 ||
		!reflect.DeepEqual(f.execs[0], []string{"sc.exe", "delete", "koya-docker"}) || !strings.HasSuffix(f.execs[1][0], "dockerd.exe") ||
		!strings.Contains(f.stderr.String(), "koya: サービス koya-docker の登録を外しました\n") {
		t.Errorf("(b) execs=%q log=%q stderr=%q", f.execs, f.svc.log, f.stderr.String())
	}
	// (c)
	f = installFixture(t)
	f.fs.write(t, p.Dockerd(), "x")
	if err := f.d.Install(""); err != nil {
		t.Fatalf("(c) %v", err)
	}
	args := f.execs[0]
	if args[len(args)-2] != "--config-file" || args[len(args)-1] != p.Config ||
		!strings.Contains(f.stderr.String(), "koya: サービス koya-docker を登録しました（パイプにつなげるユーザー: ）\n") {
		t.Errorf("(c) %q %q", args, f.stderr.String())
	}
	// (d)
	f = installFixture(t)
	f.fs.write(t, p.Dockerd(), "x")
	f.d.CombinedOutput = func(string, ...string) ([]byte, error) { return []byte("access denied"), errors.New("exit status 1") }
	if err := f.d.Install(`DOM\taro`); err == nil || err.Error() != "サービス koya-docker を登録できません: exit status 1\naccess denied" || contains(f.svc.log, "start koya-docker") {
		t.Errorf("(d) %v", err)
	}
}

// AC-0011-26: koya win _install のエラー（管理者でない・コンテナー機能が無い・zip に dockerd.exe が無い）。
func TestAC_0011_26_InstallErrors(t *testing.T) {
	f := installFixture(t)
	f.admin = false
	if err := f.d.Install("u"); err != domain.ErrNotAdmin || len(f.svc.log) != 0 {
		t.Errorf("(a) %v", err)
	}
	f = installFixture(t)
	f.svc.missing["vmcompute"] = true
	if err := f.d.Install("u"); err != domain.ErrNoContainersFeature || len(f.fetched) != 0 {
		t.Errorf("(b) %v", err)
	}
	f = installFixture(t, "docker/docker.exe")
	err := f.d.Install("u")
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
	if err2 == nil || err2.Error() != "サービス koya-docker の状態が変わりません（状態: 1）" {
		t.Errorf("(b) %v", err2)
	}
	for _, x := range []*daemonFixture{f, g} {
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
	if err != nil || !reflect.DeepEqual(f.clock.sleeps, []time.Duration{500 * time.Millisecond, 500 * time.Millisecond}) {
		t.Errorf("(a) %v %v", err, f.clock.sleeps)
	}
	if _, err = run(&scmFake{exists: true, states: []uint32{4}, startErr: syscall.Errno(1056)}, true); err != nil {
		t.Errorf("(b) %v", err)
	}
	if _, err = run(&scmFake{exists: true, states: []uint32{4}, startErr: syscall.Errno(1058)}, true); err == nil || err.Error() != "サービス koya-docker を起動できません: "+syscall.Errno(1058).Error() {
		t.Errorf("(c) %v", err)
	}
	f, err = run(&scmFake{exists: true, states: []uint32{2}}, true)
	if err == nil || err.Error() != "サービス koya-docker の状態が変わりません（状態: 2）" || f.clock.now.Sub(time.Unix(1000, 0)) <= 60*time.Second {
		t.Errorf("(d) %v", err)
	}
	s := &scmFake{exists: true, states: []uint32{4}}
	if _, err = run(s, false); err != domain.ErrNotAdmin || s.started {
		t.Errorf("(e) %v", err)
	}
	if _, err = run(&scmFake{managerErrs: []error{denied}}, true); err == nil || err.Error() != "サービス koya-docker を起動できません: サービス管理につなげません: "+denied.Error() {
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
	if err := f.d.Uninstall(); err != nil {
		t.Fatal(err)
	}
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
	if err := f.d.Uninstall(); err != nil || len(f.execs) != 0 || f.fs.exists(`C:\Program Files\koya\docker-28.0.0`) ||
		!f.fs.exists(`C:\Program Files\koya\notes.txt`) ||
		f.stderr.String() != `koya: C:\Program Files\koya の下の dockerd.exe などを消しました。イメージとコンテナは C:\ProgramData\koya\docker に残っています`+"\n" {
		t.Errorf("(a) %v %q", err, f.stderr.String())
	}
	f = uninstallFixture(t, &scmFake{exists: true, states: []uint32{1}, controlErr: syscall.Errno(1062)})
	f.d.CombinedOutput = func(string, ...string) ([]byte, error) {
		return []byte("[SC] DeleteService FAILED 1072"), errors.New("exit status 1")
	}
	if err := f.d.Uninstall(); err == nil || err.Error() != "サービス koya-docker の登録を外せません: exit status 1\n[SC] DeleteService FAILED 1072" || !f.fs.exists(`C:\Program Files\koya\docker-28.0.0`) {
		t.Errorf("(b) %v", err)
	}
	f = uninstallFixture(t, &scmFake{exists: true, states: []uint32{4}, controlErr: denied})
	if err := f.d.Uninstall(); err == nil || err.Error() != "サービス koya-docker を止められません: "+denied.Error() {
		t.Errorf("(c) %v", err)
	}
	f = uninstallFixture(t, &scmFake{exists: true, states: []uint32{4}})
	f.admin = false
	if err := f.d.Uninstall(); err != domain.ErrNotAdmin || !f.fs.exists(`C:\Program Files\koya\docker-28.0.0`) {
		t.Errorf("(d) %v", err)
	}
	f = uninstallFixture(t, &scmFake{exists: true, states: []uint32{4}, managerErrs: []error{nil, denied}})
	if err := f.d.Uninstall(); err == nil || err.Error() != "サービス koya-docker を止められません: サービス管理につなげません: "+denied.Error() || !f.fs.exists(`C:\Program Files\koya\docker-28.0.0`) {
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
	if got := f.d.Status(baseFor); got != want {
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
	if lines[1] != "ホストのビルド: 14393（この Windows（ビルド 14393）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください）" ||
		lines[2] != "コンテナー機能: 無効" || lines[3] != "サービス koya-docker: 未登録" || lines[4] != `実行ファイル: C:\Program Files\koya\docker-29.9.3` {
		t.Errorf("(a) %q", lines)
	}
	f = newDaemonFixture(t)
	f.svc.states["koya-docker"] = []uint32{1}
	if lines = strings.Split(f.d.Status(baseFor), "\n"); lines[3] != "サービス koya-docker: 停止中" {
		t.Errorf("(b) %q", lines)
	}
	f = newDaemonFixture(t)
	x := errors.New("サービス管理につなげません: x")
	f.svc.stateErr["koya-docker"], f.svc.stateErr["vmcompute"] = x, x
	if lines = strings.Split(f.d.Status(baseFor), "\n"); lines[2] != "コンテナー機能: 無効" || lines[3] != "サービス koya-docker: サービス管理につなげません: x" {
		t.Errorf("(c) %q", lines)
	}
}

// AC-0011-10: サービス vmcompute が無いときの「コンテナー」機能の確かめ（サービスの状態を調べる処理を差し替え）。
func TestAC_0011_10_ContainersFeature(t *testing.T) {
	f := newDaemonFixture(t)
	f.svc.missing["vmcompute"] = true
	if err := f.d.CheckContainersFeature(); err != domain.ErrNoContainersFeature {
		t.Errorf("%v", err)
	}
}
