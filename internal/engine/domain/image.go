package domain

// BuildSpec はイメージの作り方（koya-build-spec。REL-0002 でプロファイルから受け取る）。
// どのイメージをビルドするか・ビルドに渡す引数・取り直す外部のイメージはプロファイルが決める（profile の POL-0101・POL-0102）。
type BuildSpec struct {
	Image   string      // イメージの名前（localhost/koya/<プロファイル>:latest）
	Profile string      // 目印 koya.profile
	Hash    ContentHash // 目印 koya.hash
	// Files はプロファイルの内容（/ で区切った相対パス → 中身。profile の INV-0104）。
	Files     map[string][]byte
	BuildArgs []string // KEY=VALUE（--build-arg）
	NoCache   bool
	// Isolation は Windows コンテナのとき --isolation に渡す分離方式（WindowsBase.Isolation。Linux コンテナでは空）。
	Isolation string
}

// BuildArgs は build の引数（末尾に一時ディレクトリ dir を付ける。POL-0309）。--pull は付けない。
func (b BuildSpec) Args(dir string) []string {
	args := []string{"build",
		"-t", b.Image,
		"--label", LabelManaged + "=true",
		"--label", LabelProfile + "=" + b.Profile,
		"--label", LabelHash + "=" + string(b.Hash),
	}
	for _, a := range b.BuildArgs {
		args = append(args, "--build-arg", a)
	}
	if b.NoCache {
		args = append(args, "--no-cache")
	}
	if b.Isolation != "" {
		args = append(args, "--isolation", b.Isolation)
	}
	return append(args, dir)
}

// ProfileDefaults は、プロファイルが決める既定の元になるイメージの目印 koya.home・koya.session の値（image-label-strings）。
// 値は POL-0317 の読み方で読んだもの（無い・読めないときは空）。「使う」かはプロファイルが決める（profile の INV-0115）。
type ProfileDefaults struct {
	Home    string
	Session string
}

// ImageState はエンジンが読み戻したイメージの状態（koya-image-state。REL-0006 でプロファイルに差し出す）。
type ImageState struct {
	Hash     ContentHash // 目印 koya.hash
	Defaults ProfileDefaults
}

// ImageLabelArgs はイメージの目印を読む image inspect の引数（POL-0309）。
func ImageLabelArgs(image, key string) []string {
	return []string{"image", "inspect", "--format", `{{index .Config.Labels "` + key + `"}}`, image}
}

// ParseImageLabel は ImageLabelArgs の出力を読む（POL-0317。失敗なら空、前後の空白を取り、<no value> は空）。
func ParseImageLabel(out string, failed bool) string {
	if failed {
		return ""
	}
	return trimLabelValue(out)
}

// ImageListArgs は koya image ls の一覧の引数（POL-0309）。Windows コンテナ用のデーモンでなければ目印で絞る。
func ImageListArgs(windows bool) []string {
	args := []string{"images", "--format", "{{.Repository}}:{{.Tag}}\t{{.ID}}\t{{.Size}}\t{{.CreatedSince}}"}
	if !windows {
		args = append(args, ManagedFilter...)
	}
	return args
}

// ManagedRepositoriesArgs は koya image rm -a で消すプロファイルを集める一覧の引数（常に目印で絞る。POL-0309）。
func ManagedRepositoriesArgs() []string {
	return append([]string{"images", "--format", "{{.Repository}}"}, ManagedFilter...)
}

// AllImageRefsArgs は koya image prune --win で使わないベースイメージを探す一覧の引数（絞らない。POL-0309）。
func AllImageRefsArgs() []string {
	return []string{"images", "--format", "{{.Repository}}:{{.Tag}}"}
}

// PruneArgs は掃除の引数（POL-0309）。Windows コンテナ用のデーモンでなければ目印で絞る。
func PruneArgs(windows bool) []string {
	args := []string{"image", "prune", "-f"}
	if !windows {
		args = append(args, ManagedFilter...)
	}
	return args
}

// RemoveImageArgs・PullArgs・ImageExistsArgs はイメージの操作の引数（POL-0309）。
func RemoveImageArgs(ref string) []string { return []string{"rmi", ref} }
func PullArgs(ref string) []string        { return []string{"pull", ref} }
func ImageExistsArgs(ref string) []string { return []string{"image", "inspect", ref} }
