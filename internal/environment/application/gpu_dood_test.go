//go:build !windows

package application

import (
	"strings"
	"testing"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
)

// GPU（FEAT-0008）と DooD（FEAT-0009）の受入基準のうち、隔離環境の分。

func TestAC_0008_01_GpuConflicts(t *testing.T) {
	for _, c := range []struct {
		f    domain.RunFlags
		want string
	}{
		{domain.RunFlags{Profiles: []string{"base"}, GPU: true, NoGPU: true}, "--gpu と --no-gpu は同時に指定できません"},
		{domain.RunFlags{Profiles: []string{"base"}, GPU: true, Win: true}, "--gpu は --win（Windows コンテナ）では使えません"},
		{domain.RunFlags{Profiles: []string{"base"}, GPU: true, NoGPU: true, Win: true}, "--gpu と --no-gpu は同時に指定できません"},
		{domain.RunFlags{Profiles: []string{"base"}, Home: true, NoHome: true, GPU: true, NoGPU: true}, "--home と --no-home は同時に指定できません"},
		{domain.RunFlags{GPU: true, Win: true, Dood: true, PkgCache: true, NoPkgCache: true}, "--gpu は --win（Windows コンテナ）では使えません"},
	} {
		h := newHarness(t)
		expectErr(t, h.run(RunOptions{RunFlags: c.f}), c.want)
		logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
		if len(h.fe.calls) != 0 {
			t.Fatal(h.fe.joined())
		}
	}
}

// AC-0008-02：--gpu=false は付けないのと同じ（入口が偽として読んだもの）。
func TestAC_0008_02_GpuFalse(t *testing.T) {
	h := newHarness(t)
	h.gpu = func() (*domain.GpuDetection, error) { return &domain.GpuDetection{Devices: []string{"/dev/dri"}}, nil }
	o := noGPU(opts("base", "true"))
	h.mustRun(o)
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if strings.Contains(h.stderr.String(), "koya: GPU") || contains(h.fe.runArgs(), "--device") {
		t.Fatal(h.stderr.String())
	}
}

func TestAC_0008_04_ExistingGpuNotDetected(t *testing.T) {
	for _, gpu := range []bool{false, true} {
		h := newHarness(t)
		h.config("pkg-cache = off")
		h.existing("base", "running", h.hashOf("base"), "gpu")
		o := opts("base", "true")
		o.GPU, o.OptsGiven = gpu, gpu
		h.mustRun(o)
		logActual(t, "GPU を探した回数", h.gpuCalls)
		logActual(t, "標準エラー", h.stderr.String())
		logActual(t, "最後にエンジンに渡した引数", h.fe.last())
		if h.gpuCalls != 0 || strings.Contains(h.stderr.String(), "koya: GPU") || strings.Contains(h.stderr.String(), "既存のコンテナは別のオプション") || h.fe.last()[0] != "exec" {
			t.Fatal(gpu, h.stderr.String())
		}
	}
}

func TestAC_0008_05_ConfigGpuOnExisting(t *testing.T) {
	h := newHarness(t)
	h.config("pkg-cache = off", "gpu = on")
	h.existing("base", "running", h.hashOf("base"), "")
	h.mustRun(opts("base", "true"))
	logActual(t, "GPU を探した回数", h.gpuCalls)
	if h.gpuCalls != 0 {
		t.Fatal("探した")
	}
	eqv(t, h.stderr.String(), "koya: 警告: 既存のコンテナは別のオプションで作られているため、今回のオプションは効きません（作成時: オプションなし）。\n"+
		"      反映するには koya rm -f base で削除してから作り直してください。\n")
	logActual(t, "最後にエンジンに渡した引数", h.fe.last())
	if contains(h.fe.last(), "--device") || h.fe.last()[0] != "exec" {
		t.Fatal(h.fe.last())
	}
}

func TestAC_0008_07_GpuDetectedOnCreate(t *testing.T) {
	h := newHarness(t)
	o := opts("base")
	o.GPU, o.Dood = true, true
	expectErr(t, h.run(o), domain.ErrNoGpuDevice.Error())
	logActual(t, "GPU を探した回数", h.gpuCalls)
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.gpuCalls != 1 || h.fe.runArgs() != nil || h.fe.has("info --format {{.Host.RemoteSocket.Path}}") {
		t.Fatal(h.fe.joined())
	}
	h = newHarness(t)
	h.mustRun(opts("base", "true"))
	logActual(t, "GPU を探した回数", h.gpuCalls)
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if h.gpuCalls != 1 || strings.Contains(h.stderr.String(), "koya: GPU") || contains(h.fe.runArgs(), "--device") || strings.Contains(strings.Join(h.fe.runArgs(), " "), "gpu") {
		t.Fatal(h.stderr.String(), h.fe.runArgs())
	}
}

func TestAC_0008_08_OneshotDetectsGpu(t *testing.T) {
	h := newHarness(t)
	h.gpu = func() (*domain.GpuDetection, error) {
		return &domain.GpuDetection{Devices: []string{"/dev/dri"}, GIDs: []int{105}}, nil
	}
	h.existing("base", "running", h.hashOf("base"), "")
	o := opts("base", "true")
	o.GPU = true
	h.mustRun(rm(o))
	logActual(t, "GPU を探した回数", h.gpuCalls)
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "エンジンに渡した引数", h.fe.runArgs())
	if h.gpuCalls != 1 || !strings.Contains(h.stderr.String(), "koya: GPU（/dev/dri）を渡します\n") ||
		!contains(h.fe.runArgs(), "--device", "/dev/dri", "--group-add", "105", "--security-opt", "label=disable") {
		t.Fatal(h.stderr.String(), h.fe.runArgs())
	}
	for _, rmFlag := range []bool{false, true} {
		h.reset()
		o := noGPU(opts("base", "true"))
		o.Rm = rmFlag
		h.mustRun(o)
		logActual(t, "GPU を探した回数", h.gpuCalls)
		logActual(t, "標準エラー", h.stderr.String())
		if h.gpuCalls != 0 || strings.Contains(h.stderr.String(), "koya: GPU") {
			t.Fatal(h.stderr.String())
		}
	}
}

func TestAC_0008_12_GpuOptsAndArgs(t *testing.T) {
	h := newHarness(t)
	h.config("pkg-cache = off")
	h.gpu = func() (*domain.GpuDetection, error) {
		return &domain.GpuDetection{Devices: []string{"/dev/kfd", "/dev/dri"}, GIDs: []int{0, 39}}, nil
	}
	h.mustRun(opts("base", "true"))
	run := h.fe.runArgs()
	logActual(t, "エンジンに渡した引数", run)
	if !contains(run, "--label", "koya.opts=gpu") || !contains(run, "--device", "/dev/kfd", "--device", "/dev/dri", "--group-add", "39", "--security-opt", "label=disable") ||
		contains(run, "--group-add", "0") {
		t.Fatal(run)
	}
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.Contains(h.stderr.String(), "koya: GPU（/dev/kfd, /dev/dri）を渡します\n") {
		t.Fatal(h.stderr.String())
	}
}

// --- DooD（FEAT-0009） ---

func TestAC_0009_01_DoodWithWin(t *testing.T) {
	for _, c := range []struct {
		f    domain.RunFlags
		want string
	}{
		{domain.RunFlags{Dood: true, Win: true}, "--dood は --win（Windows コンテナ）では使えません"},
		{domain.RunFlags{GPU: true, Dood: true, Win: true}, "--gpu は --win（Windows コンテナ）では使えません"},
		{domain.RunFlags{Dood: true, Win: true, PkgCache: true, HomeScope: "x"}, "--dood は --win（Windows コンテナ）では使えません"},
	} {
		h := newHarness(t)
		expectErr(t, h.run(RunOptions{RunFlags: c.f}), c.want)
		logActual(t, "エンジンの呼び出しの数", len(h.fe.calls))
		if len(h.fe.calls) != 0 {
			t.Fatal(h.fe.joined())
		}
	}
}

func dood(o RunOptions) RunOptions { o.Dood = true; o.OptsGiven = true; return o }

const remoteSocket = "info --format {{.Host.RemoteSocket.Path}}\t{{.Host.RemoteSocket.Exists}}"

func TestAC_0009_02_ExistingDoodNotDetected(t *testing.T) {
	h := newHarness(t)
	h.rootless = true
	h.existing("base", "running", h.hashOf("base"), "dood")
	h.mustRun(dood(noGPU(opts("base", "true"))))
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	logActual(t, "標準エラー", h.stderr.String())
	if h.fe.has(remoteSocket) || strings.Contains(h.stderr.String(), "koya: ホストの") || h.fe.runArgs() != nil || h.fe.last()[0] != "exec" {
		t.Fatal(h.fe.joined(), h.stderr.String())
	}
}

func doodHarness(t *testing.T) *harness {
	h := newHarness(t)
	h.rootless = true
	h.onPrefix(remoteSocket, reply{out: "unix:///run/user/1000/podman/podman.sock\ttrue\n"})
	return h
}

func TestAC_0009_03_DoodDetected(t *testing.T) {
	line := "koya: ホストの podman（/run/user/1000/podman/podman.sock）をコンテナ内から使えるようにします（/run/podman/podman.sock）\n"
	tail := []string{"-v", "/run/user/1000/podman/podman.sock:/run/podman/podman.sock", "-e", "DOCKER_HOST=unix:///run/podman/podman.sock",
		"-e", "CONTAINER_HOST=unix:///run/podman/podman.sock", "--security-opt", "label=disable", "localhost/koya/base:latest"}
	check := func(h *harness) {
		t.Helper()
		run := h.fe.runArgs()
		eqs(t, run[len(run)-10:len(run)-1], tail)
		logActual(t, "エンジンの呼び出し", h.fe.joined())
		if contains(run, "--group-add") || h.fe.has("run --rm") || !strings.Contains(strings.Join(run, " "), ";dood") && !contains(run, "koya.opts=dood") {
			t.Fatal(run)
		}
	}
	h := doodHarness(t)
	h.mustRun(dood(noGPU(opts("base", "true"))))
	s := h.stderr.String()
	logActual(t, "標準エラー", s)
	if !strings.HasPrefix(s, line+"koya: コンテナ koya-base-") {
		t.Fatal(s)
	}
	check(h)
	h = doodHarness(t)
	h.existing("base", "running", h.hashOf("base"), "dood")
	h.mustRun(rm(dood(noGPU(opts("base", "true")))))
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.Contains(h.stderr.String(), line) {
		t.Fatal(h.stderr.String())
	}
	check(h)
}

// AC-0009-20: macOS の docker では DOCKER_HOST を見ず、/var/run/docker.sock をつなぐと知らせる。
func TestAC_0009_20_DoodNoticeOnMac(t *testing.T) {
	h := newHarness(t)
	h.kind, h.fe.bin = engdomain.Docker, "docker"
	h.svc.GOOS = "darwin"
	h.env["DOCKER_HOST"] = "unix:///Users/me/.docker/run/docker.sock"
	h.onPrefix("info --format {{json .SecurityOptions}}", reply{out: "[\"name=rootless\"]\n"})
	h.svc.LinuxEngine = func() (*engapp.Engine, error) {
		e := engapp.NewDetectedEngine(h.fe, h.kind)
		e.GOOS, e.Stderr = "darwin", &h.stderr
		return e, nil
	}
	h.mustRun(dood(opts("base", "true")))
	logActual(t, "標準エラー", h.stderr.String())
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if !strings.Contains(h.stderr.String(), "koya: ホストの docker（/var/run/docker.sock）をコンテナ内から使えるようにします（/var/run/docker.sock）\n") {
		t.Errorf("知らせが無い: %q", h.stderr.String())
	}
	if h.fe.has("context inspect") {
		t.Errorf("context inspect が出た: %q", h.fe.joined())
	}
}

func TestAC_0009_19_DoodHint(t *testing.T) {
	podmanLine := "koya: コンテナに docker・podman のコマンドがありません。sudo dnf install -y podman-remote などで入れてください（プロファイルの Dockerfile に書いておくと、作り直しても残ります）\n"
	checkCmd := "command -v docker || command -v podman || command -v podman-remote"
	h := doodHarness(t)
	h.onArg(checkCmd, reply{code: 1})
	h.mustRun(dood(noGPU(opts("base", "true"))))
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.HasSuffix(h.stderr.String(), podmanLine) {
		t.Fatal(h.stderr.String())
	}
	// --rm でも、中のコマンドを動かす exec より先に出す
	h = doodHarness(t)
	h.onArg(checkCmd, reply{code: 1})
	h.mustRun(rm(dood(noGPU(opts("base", "true")))))
	j := h.fe.joined()
	idxCheck, idxExec := -1, -1
	for i, l := range j {
		if strings.HasSuffix(l, checkCmd) {
			idxCheck = i
		}
		if strings.HasPrefix(l, "exec -i") {
			idxExec = i
		}
	}
	logActual(t, "確かめる exec の位置", idxCheck)
	logActual(t, "コマンドを動かす exec の位置", idxExec)
	logActual(t, "標準エラー", h.stderr.String())
	if idxCheck < 0 || idxExec < idxCheck || !strings.Contains(h.stderr.String(), podmanLine) {
		t.Fatal(j)
	}
	// docker
	h = newHarness(t)
	h.kind, h.fe.bin = engdomain.Docker, "docker"
	h.onArg(checkCmd, reply{code: 1})
	h.mustRun(dood(noGPU(opts("base", "true"))))
	logActual(t, "標準エラー", h.stderr.String())
	if !strings.HasSuffix(h.stderr.String(), "koya: コンテナに docker・podman のコマンドがありません。sudo dnf install -y docker-cli などで入れてください（プロファイルの Dockerfile に書いておくと、作り直しても残ります）\n") {
		t.Fatal(h.stderr.String())
	}
	// 成功すれば出ない・既存のコンテナでは確かめない
	h = doodHarness(t)
	h.mustRun(dood(noGPU(opts("base", "true"))))
	logActual(t, "標準エラー", h.stderr.String())
	if strings.Contains(h.stderr.String(), "コマンドがありません") {
		t.Fatal(h.stderr.String())
	}
	h = doodHarness(t)
	h.existing("base", "running", h.hashOf("base"), "dood")
	h.mustRun(dood(noGPU(opts("base", "true"))))
	logActual(t, "エンジンの呼び出し", h.fe.joined())
	if h.fe.has("exec " + h.name("base") + " sh -c " + checkCmd) {
		t.Fatal(h.fe.joined())
	}
}
