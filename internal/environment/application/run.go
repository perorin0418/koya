package application

import (
	"errors"
	"os/exec"

	engapp "github.com/perorin0418/koya/internal/engine/application"
	engdomain "github.com/perorin0418/koya/internal/engine/domain"
	"github.com/perorin0418/koya/internal/environment/domain"
	profapp "github.com/perorin0418/koya/internal/profile/application"
	profdomain "github.com/perorin0418/koya/internal/profile/domain"
)

// RunOptions は koya run の入力（入口がオプションを読んだもの）。
type RunOptions struct {
	domain.RunFlags
	Net      string
	ReadOnly bool
	Env      []string
	Ports    []string
	Volumes  []string
	Rm       bool
	// OptsGiven は、--rm・--session・--no-session・--win・--linux 以外のオプションを 1 つでも書いたか（値は問わない。INV-0019 の (1)）。
	OptsGiven bool
	// Command は -- より右のコマンド（無ければ空）。
	Command []string
}

// runState は koya run の 1 回の中で決めたもの。
type runState struct {
	o       RunOptions
	target  domain.ContainerTarget
	wd      domain.WorkDir
	profile string
	user    domain.ContainerUser
	engine  *engapp.Engine
	opts    domain.CreationOptions
	spec    domain.ContainerSpec
	dood    *engdomain.DoodResult
	wdUnc   *domain.UncMount
	volUnc  []*domain.UncMount
}

// Run は koya run の手順を進める（POL-0003 の (1)〜(15)）。
// 常駐のコンテナに入るときは、エンジンの exec で終わる（Linux・macOS ではプロセスが置き換わる。engine の POL-0316）。
func (s *Service) Run(o RunOptions) error {
	// (1) オプションの組み合わせ・作業ディレクトリ・--win と --linux・プロファイル
	if err := domain.CheckRunFlags(o.RunFlags); err != nil {
		return err
	}
	ops := s.ops()
	env := s.osEnv()
	wd, err := s.workDir()
	if err != nil {
		return err
	}
	if err := domain.CheckWorkDir(wd, o.Win, env.HomeDir(), ops); err != nil {
		return err
	}
	if err := domain.CheckTarget(o.Win, o.Linux); err != nil {
		return err
	}
	r := &runState{o: o, target: domain.TargetOf(o.Win), wd: wd}
	switch {
	case len(o.Profiles) == 1:
		r.profile = o.Profiles[0]
	case o.Win:
		r.profile = domain.DefaultWinProfile(s.Getenv)
	default:
		r.profile = domain.DefaultProfile(wd, s.Getenv, s.ReadProfileName, ops)
	}
	// (2) 設定ファイル
	cfg, err := s.LoadConfig(env)
	if err != nil {
		return err
	}
	// (3) ホストのユーザー
	acct, err := s.Account()
	if err != nil {
		return domain.UserLookupError(err)
	}
	if r.user, err = domain.LinuxContainerUser(s.GOOS, acct); err != nil {
		return err
	}
	if o.Win {
		// 旧版のとおり、今のユーザーをもう一度問い合わせ、得られないときだけ環境変数 USERNAME を使う（REQ-0004-09）。
		name := ""
		if a, err := s.Account(); err == nil {
			name = a.Username
		} else {
			name = s.Getenv("USERNAME")
		}
		r.user = domain.WindowsContainerUser(name)
	}
	// (4) エンジン
	settings := profdomain.LinuxSettings()
	isolation := ""
	if o.Win {
		var base profdomain.WindowsBase
		r.engine, err = s.EnsureWindowsEngine(func() (engdomain.WindowsBase, error) {
			b, err := s.WindowsBase()
			base = b
			return engdomain.WindowsBase{Tag: b.Tag, Isolation: b.Isolation}, err
		})
		settings = profdomain.WindowsSettings(base)
		isolation = base.Isolation
	} else {
		r.engine, err = s.LinuxEngine()
	}
	if err != nil {
		return err
	}
	e := r.engine
	// (5)(6) イメージとハッシュ
	store := s.NewStore(settings, env.ConfigDir())
	images := profapp.NewImageService(store, e, false)
	images.Stderr = s.Stderr
	if err := images.Ensure(r.profile, false); err != nil {
		return err
	}
	ph, err := store.Hash(r.profile)
	if err != nil {
		return err
	}
	hash := domain.ContentHash(ph)
	name := domain.NewContainerNameFor(ops, r.profile, wd)
	r.opts = domain.CreationOptions{Net: o.Net, ReadOnly: o.ReadOnly, Env: o.Env, Ports: o.Ports, Volumes: o.Volumes, Dood: o.Dood}
	// (7) 永続ホーム
	if domain.UseHome(cfg.HomeEnabled(r.profile), func() bool { return profapp.HomeDefault(e, r.profile) }, o.Home, o.NoHome) {
		dir, err := s.makeHome(o.Win, cfg.HomeRoot(o.Win, ops.Clean), domain.HomeScope(o.HomeScope, cfg.HomeScope), r.profile, name, r.user, wd)
		if err != nil {
			return err
		}
		r.opts.Home = dir
	}
	// (8) パッケージのキャッシュ
	if domain.UsePkgCache(cfg.PkgCache, o.PkgCache, o.NoPkgCache, o.Win) {
		if cfg.PkgCacheDir == "" {
			return domain.ErrNoPkgCacheRoot
		}
		dir := ops.Join(cfg.PkgCacheDir, r.profile)
		if err := s.MkdirAll(dir, 0o700); err != nil {
			return domain.PkgCacheDirError(dir, err)
		}
		r.opts.PkgCache = dir
	}
	// (9) コンテナの状態
	var info *domain.ContainerState
	if st, ok := e.InspectContainer(engdomain.ContainerName(name)); ok {
		v := stateOf(st)
		info = &v
	}
	envAgg := domain.NewEnvironment(ops, r.profile, wd, info)
	exists := envAgg.Exists()
	creates := !exists || o.Rm
	// (10) GPU・DooD・共有フォルダー
	var gpu *domain.GpuDetection
	mode := domain.GpuModeFor(o.GPU, o.NoGPU, o.Win, cfg.GPU)
	if !creates {
		r.opts.GPU = domain.ExistingGpu(mode, info.Opts)
	} else if mode != domain.GpuOff {
		det, derr := s.DetectGPU()
		use, lines, err := domain.SelectGpu(mode, det, derr)
		if err != nil {
			return err
		}
		for _, l := range lines {
			s.println(l)
		}
		gpu = use
		r.opts.GPU = use != nil
	}
	if o.Dood && creates {
		if r.dood, err = e.DetectDood(engineUser(r.user), profdomain.ImageName(r.profile), s.Getenv); err != nil {
			return err
		}
		for _, l := range domain.DoodLines(doodOf(r.dood)) {
			s.println(l)
		}
	}
	if err := s.uncMounts(r, creates); err != nil {
		return err
	}
	r.spec = domain.ContainerSpec{
		Name:             name,
		Image:            profdomain.ImageName(r.profile),
		Target:           r.target,
		Labels:           domain.Labels{Profile: r.profile, WorkDir: wd, Hash: hash, Opts: r.opts.Key()},
		User:             r.user,
		ContainerWorkDir: domain.ContainerWorkDir(r.target, s.GOOS, wd),
		ReadOnly:         o.ReadOnly,
		Home:             r.opts.Home,
		PkgCache:         r.opts.PkgCache,
		Net:              o.Net,
		Env:              o.Env,
		Ports:            o.Ports,
		GPU:              gpu,
		Isolation:        isolation,
	}
	for _, v := range o.Volumes {
		r.spec.Volumes = append(r.spec.Volumes, domain.VolumeMount{Value: v})
	}
	// (11) セッション
	stdinTTY, stdoutTTY := s.StdinTTY(), s.StdoutTTY()
	tty := stdinTTY && stdoutTTY
	var created domain.ContainerState
	if info != nil {
		created = *info
	}
	stale := domain.IsStale(exists, created.Hash, hash)
	useSession, err := domain.UseSession(o.Session, o.NoSession, o.Rm, tty, stale,
		func() bool { return profapp.SessionDefault(e, r.profile) })
	if err != nil {
		return err
	}
	// (12) コマンド
	command := o.Command
	if useSession {
		command = domain.SessionCommand(r.target, domain.NewSessionName(o.Session.Name, command), command)
	}
	if len(command) == 0 {
		if w := domain.ShellTTYWarning(stdinTTY, stdoutTTY); w != "" {
			s.println(w)
		}
		command = domain.Shell(r.target, tty)
	}
	// (13) 使い捨て
	if o.Rm {
		return s.runOneshot(r, tty, command)
	}
	// (14) 作るか、既存のコンテナに入る
	if !exists {
		for _, l := range domain.CreationLines(name, r.opts.Home, r.user.Home, r.opts.PkgCache, r.wdUnc, r.volUnc) {
			s.println(l)
		}
		if err := s.create(r); err != nil {
			return err
		}
		envAgg.Create()
		s.doodHint(r)
	} else {
		if domain.OptionsDiffer(o.OptsGiven, r.opts, created.Opts) {
			s.println(domain.OptionsWarning(created.Opts, r.profile))
		}
		if stale {
			s.println(domain.StaleNotice(r.profile))
		}
		if !created.Running() {
			if err := e.StartContainer(engdomain.ContainerName(name)); err != nil {
				return domain.StartError(err, wd, o.Win, created.Opts, r.profile)
			}
		}
		_ = envAgg.Enter()
	}
	// (15) exec
	return e.Exec(domain.ExecArgs(r.target, name, r.spec.ContainerWorkDir, tty, s.Getenv("TERM"), command)...)
}

// makeHome は永続ホームのディレクトリを決めて作る（E2E-0015・INV-0008・REQ-0004-11）。root は置き場所、scope は単位。
func (s *Service) makeHome(win bool, root, scope, profile string, name domain.ContainerName, user domain.ContainerUser, wd domain.WorkDir) (string, error) {
	if root == "" {
		return "", domain.HomeRootError(win)
	}
	ops := s.ops()
	dir := ops.Join(root, profile)
	if scope == "project" {
		dir = ops.Join(root, string(name))
	}
	if err := s.MkdirAll(dir, 0o700); err != nil {
		return "", domain.HomeDirError(dir, err)
	}
	if win {
		for _, sub := range domain.WinHomeSubdirs(user.Home, wd) {
			if err := s.MkdirAll(ops.Join(dir, sub), 0o700); err != nil {
				return "", domain.HomeDirError(dir, err)
			}
		}
	}
	return dir, nil
}

// uncMounts は共有フォルダーとしてつなぐものを決め、作るときだけ資格情報を集める（POL-0008・REQ-0010-02〜06）。
func (s *Service) uncMounts(r *runState, creates bool) error {
	if s.GOOS != "windows" {
		return nil
	}
	n := 1 + len(r.o.Volumes)
	us := make([]domain.UNC, n)
	use := make([]bool, n)
	dst := make([]string, n)
	mopts := make([]string, n)
	us[0], use[0] = domain.ParseUNC(string(r.wd))
	dst[0] = domain.LinuxContainerPath(s.GOOS, string(r.wd))
	any := use[0]
	for i, v := range r.o.Volumes {
		var ok bool
		us[i+1], dst[i+1], mopts[i+1], ok = domain.SplitUncVolume(v)
		use[i+1] = ok && !r.o.Win
		any = any || use[i+1]
	}
	if !any {
		return nil
	}
	if err := r.engine.CheckUncVolume(); err != nil {
		return err
	}
	if !creates {
		return nil
	}
	user, dom, err := domain.UncAccount(s.Getenv)
	if err != nil {
		return err
	}
	ms := make([]*domain.UncMount, n)
	for i := range us {
		if !use[i] {
			continue
		}
		addr, err := domain.ResolveIPv4(us[i].Server, s.LookupIP)
		if err != nil {
			return err
		}
		ms[i] = &domain.UncMount{UNC: us[i], Index: i, Target: dst[i], Options: mopts[i], Addr: addr, User: user, Domain: dom}
	}
	if !s.StdinTTY() {
		return domain.ErrPasswordNeedsTerminal
	}
	_, _ = s.Stderr.Write([]byte(domain.PasswordPrompt(ms, user, dom)))
	pw, err := s.ReadPassword()
	_, _ = s.Stderr.Write([]byte("\n"))
	if err != nil {
		return domain.PasswordReadError(err)
	}
	if pw == "" {
		return domain.ErrEmptyPassword
	}
	for _, m := range ms {
		if m != nil {
			m.Password = pw
		}
	}
	r.wdUnc = ms[0]
	for _, m := range ms[1:] {
		if m != nil {
			r.volUnc = ms[1:]
			break
		}
	}
	return nil
}

// create はコンテナを作る（POL-0003 の作成の後の手順・INV-0006・INV-0007・INV-0009・REQ-0004-23）。
// DooD の要るコマンドの確かめ（作成が終わった後）は doodHint で行う。
func (s *Service) create(r *runState) error {
	e := r.engine
	spec := r.spec
	name := engdomain.ContainerName(spec.Name)
	if e.Windows {
		return e.CreateContainer(engineSpec(spec, nil))
	}
	traits := e.Traits(engineUser(r.user))
	usesUnc := false
	if r.wdUnc != nil {
		usesUnc = true
		spec.WorkDirVolume = domain.UncVolumeName(spec.Name)
		v, err := engdomain.NewUncVolume(traits, spec.WorkDirVolume, engdomain.WorkDir(r.wd), uncShare(r.wdUnc), engineUser(r.user), spec.ReadOnly)
		if err != nil {
			return err
		}
		if err := e.CreateUncVolume(v, r.wdUnc.Server); err != nil {
			return err
		}
	}
	spec.Volumes = append([]domain.VolumeMount(nil), spec.Volumes...)
	for i, m := range r.volUnc {
		if m == nil || i >= len(spec.Volumes) {
			continue
		}
		usesUnc = true
		vname := domain.ExtraUncVolumeName(spec.Name, i+1)
		spec.Volumes[i] = domain.VolumeMount{Value: spec.Volumes[i].Value, UncVolume: vname, Target: m.Target, Options: m.Options}
		v, err := engdomain.NewUncVolume(traits, vname, engdomain.WorkDir(r.wd), uncShare(m), engineUser(r.user), engdomain.HasReadOnly(m.Options))
		if err == nil {
			err = e.CreateUncVolume(v, m.Server)
		}
		if err != nil {
			_ = e.RemoveUncVolumes(name)
			return err
		}
	}
	if err := e.CreateContainer(engineSpec(spec, r.dood)); err != nil {
		if usesUnc {
			// マウントに失敗すると、起動できないコンテナとボリュームが残るので消す
			_ = e.RemoveContainer(name)
		}
		return err
	}
	if err := e.Quiet(domain.UserSetupArgs(spec.Name, r.user, traits.RunsAsRoot)...); err != nil {
		_ = e.RemoveContainer(name)
		return domain.UserSetupError(err)
	}
	if r.dood != nil {
		if err := e.SetupNerdctl(name, r.dood); err != nil {
			s.println(domain.NerdctlSetupWarning(err))
		}
	}
	if spec.PkgCache != "" {
		if err := e.Quiet(domain.DnfCacheArgs(spec.Name)...); err != nil {
			s.println(domain.DnfCacheWarning(err))
		}
	}
	return nil
}

// doodHint は --dood で作ったコンテナに要るコマンドがあるかをエンジンに確かめさせ、無ければ案内する（POL-0007）。
func (s *Service) doodHint(r *runState) {
	if r.dood == nil {
		return
	}
	r.engine.CheckDoodCommand(engdomain.ContainerName(r.spec.Name), r.dood)
	if h := domain.DoodHint(doodOf(r.dood)); h != "" {
		s.println(h)
	}
}

// runOneshot は使い捨ての隔離環境を作ってコマンドを子プロセスとして動かし、終わったら消す（INV-0012・INV-0013）。
func (s *Service) runOneshot(r *runState, tty bool, command []string) error {
	one := domain.NewOneShotEnvironment(s.ops(), r.profile, r.wd, s.Pid())
	r.spec.Name = one.Name
	r.spec.ExtraLabels = []string{domain.OneshotLabel}
	if err := s.create(r); err != nil {
		return err
	}
	one.CreateOneshot()
	e := r.engine
	defer func() {
		_ = e.RemoveContainer(engdomain.ContainerName(one.Name))
		_ = one.Finish()
	}()
	s.doodHint(r)
	// Ctrl-C はコンテナの中のプロセスに届くので、koya 自身は終わらないようにする
	s.IgnoreInterrupt()
	cmd := e.Command(domain.ExecArgs(r.target, one.Name, r.spec.ContainerWorkDir, tty, s.Getenv("TERM"), command)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = s.Stdin, s.Stdout, s.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ExitError(ee.ExitCode())
		}
		return err
	}
	return nil
}
