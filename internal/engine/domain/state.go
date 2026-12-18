package domain

import (
	"sort"
	"strings"
)

// ContainerState はエンジンから読み戻したコンテナの状態と目印（POL-0317。REL-0005 で隔離環境に差し出す）。
type ContainerState struct {
	Name    ContainerName // 先頭の / を除いた名前
	Profile string        // 目印 koya.profile
	WorkDir WorkDir       // 目印 koya.workdir
	Status  string        // .State.Status
	Hash    ContentHash   // 目印 koya.hash
	Opts    CreationOptions
}

// Running は起動中か（状態の値がちょうど running）を返す。
func (s ContainerState) Running() bool { return s.Status == "running" }

// InspectFormat は container inspect の --format（6 つをタブでつないだもの）。
const InspectFormat = `{{.Name}}	{{index .Config.Labels "koya.profile"}}	{{index .Config.Labels "koya.workdir"}}	{{.State.Status}}	{{index .Config.Labels "koya.hash"}}	{{index .Config.Labels "koya.opts"}}`

// InspectArgs は container inspect の引数。
func InspectArgs(names ...string) []string {
	return append([]string{"container", "inspect", "--format", InspectFormat}, names...)
}

// ParseContainerState は inspect の 1 行を読む（POL-0317）。4 つより少なければ ok=false。
func ParseContainerState(line string) (ContainerState, bool) {
	f := strings.Split(strings.TrimRight(line, "\r"), "\t")
	if len(f) < 4 {
		return ContainerState{}, false
	}
	for len(f) < 6 {
		f = append(f, "")
	}
	for i := range f {
		f[i] = labelValue(f[i])
	}
	return ContainerState{
		Name:    ContainerName(strings.TrimPrefix(f[0], "/")),
		Profile: f[1],
		WorkDir: WorkDir(f[2]),
		Status:  f[3],
		Hash:    ContentHash(f[4]),
		Opts:    CreationOptions(f[5]),
	}, true
}

// ParseInspectOne は 1 つのコンテナの inspect の出力を読む（末尾の \r\n を除く）。
func ParseInspectOne(out string) (ContainerState, bool) {
	return ParseContainerState(strings.TrimRight(out, "\r\n"))
}

// ListArgs はコンテナの一覧の ID を取る ps の引数（POL-0310）。workdir・profile が空なら、その条件で絞らない。
func ListArgs(workdir WorkDir, profile string) []string {
	args := append([]string{"ps", "-a", "-q"}, ManagedFilter...)
	if workdir != "" {
		args = append(args, "--filter", "label="+LabelWorkdir+"="+string(workdir))
	}
	if profile != "" {
		args = append(args, "--filter", "label="+LabelProfile+"="+profile)
	}
	return args
}

// ParseContainerList は、まとめて inspect した出力を行ごとに読み、作業ディレクトリ・プロファイルの順に並べる（POL-0310）。
// 読めない行は飛ばす。並べ方は Go の sort.Slice（安定でない）。
func ParseContainerList(out string) []ContainerState {
	var list []ContainerState
	for _, line := range strings.Split(strings.TrimRight(out, "\r\n"), "\n") {
		if s, ok := ParseContainerState(line); ok {
			list = append(list, s)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].WorkDir != list[j].WorkDir {
			return list[i].WorkDir < list[j].WorkDir
		}
		return list[i].Profile < list[j].Profile
	})
	return list
}

// StopArgs・StartArgs・RemoveArgs はコンテナの操作の引数（POL-0310）。
func StopArgs(name ContainerName) []string   { return []string{"stop", "-t", "2", string(name)} }
func StartArgs(name ContainerName) []string  { return []string{"start", string(name)} }
func RemoveArgs(name ContainerName) []string { return []string{"rm", "-f", string(name)} }
