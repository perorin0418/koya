package domain

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ProfileImage はプロファイルのイメージ（集約）。名前と、ビルドするときの内容のハッシュを持つ。
type ProfileImage struct {
	Profile string
	Hash    ContentHash
}

// ImageName はプロファイルのイメージの名前（INV-0109）。
// localhost/ を付けて、ローカルに無いときに Docker Hub の同じ名前のイメージを取ってこないようにする。
func ImageName(name string) string { return "localhost/koya/" + name + ":latest" }

// Ref はイメージの名前。
func (i ProfileImage) Ref() string { return ImageName(i.Profile) }

// BuildSpec はイメージの作り方を作る（INV-0109・POL-0102）。ビルドに渡す引数は Dockerfile が宣言したものだけ。
func (i ProfileImage) BuildSpec(p *Profile, s TargetSettings, noCache bool) BuildSpec {
	return BuildSpec{
		Image:     i.Ref(),
		Labels:    Labels{Profile: p.Name, Hash: i.Hash},
		Files:     p.Files,
		BuildArgs: UsedBuildArgs(p.Dockerfile(), s.BuildArgs),
		NoCache:   noCache,
		Isolation: s.Isolation,
	}
}

// PullTargets は --no-cache のときに取り直す外部のイメージ（POL-0102）。
func (b BuildSpec) PullTargets() []string {
	return ExternalImages(b.Files["Dockerfile"], b.BuildArgs)
}

// BuildDecision はイメージを用意するときに、ビルドするかを決める（POL-0101・REQ-0003-08 の (3)・(4)）。
// labelHash はイメージの目印 koya.hash を読むもの（--no-cache でなく、強制でもないときだけ呼ぶ）。
func BuildDecision(noCache, rebuiltThisRun, force bool, want ContentHash, labelHash func() ContentHash) bool {
	if noCache {
		return !rebuiltThisRun
	}
	if force {
		return true
	}
	return labelHash() != want
}

// BuildStatus はビルドの状況（POL-0107。読み戻したイメージの目印 ImageState とは呼び分ける）。
type BuildStatus string

const (
	NotBuilt     BuildStatus = "未ビルド"
	Built        BuildStatus = "ビルド済み"
	NeedsRebuild BuildStatus = "要再ビルド"
)

// StatusOf は目印 koya.hash（have）と内容のハッシュ（want。求められなければ空）からビルドの状況を決める（POL-0107）。
func StatusOf(have, want ContentHash) BuildStatus {
	switch {
	case have == "":
		return NotBuilt
	case have == want:
		return Built
	default:
		return NeedsRebuild
	}
}

// SourceLabel は一覧の SOURCE の列（同梱なら builtin、利用者なら user。同梱を上書きしていれば（同梱を上書き）を付ける。REQ-0003-12）。
func (p *Profile) SourceLabel() string {
	s := string(p.Source)
	if p.Overrode {
		s += "（同梱を上書き）"
	}
	return s
}

// ParentLabel は一覧の BASE の列（親の名前、無ければ -）。
func (p *Profile) ParentLabel() string {
	if p.Parent == "" {
		return "-"
	}
	return p.Parent
}

// UserProfileLocation は koya profiles の最後に出す置き場所の案内（REQ-0003-12。/<名前>/Dockerfile の / はどの OS でも /）。
func UserProfileLocation(userDir string) string {
	return "ユーザー定義プロファイルの置き場所: " + userDir + "/<名前>/Dockerfile"
}

// BuildingMessage はビルドを始めるときの知らせ（REQ-0003-09 の (2)。先頭の「koya: 」は出す側が付ける）。
func BuildingMessage(image string, src Source) string {
	return fmt.Sprintf("イメージ %s をビルドします（%s）", image, src)
}

// PullingMessage は外部のイメージを取り直すときの知らせ（REQ-0003-10）。
func PullingMessage(ref string) string {
	return fmt.Sprintf("イメージ %s を取り直します", ref)
}

// BuildFailedError・PullFailedError はビルド・取り直しに失敗したときのエラー（REQ-0003-09・REQ-0003-10）。
func BuildFailedError(err error) error {
	return errors.New("イメージのビルドに失敗しました: " + err.Error())
}
func PullFailedError(err error) error {
	return errors.New("イメージの取得に失敗しました: " + err.Error())
}

// NoImagesMessage は koya のイメージが無いときの知らせ（REQ-0003-15・REQ-0003-16）。
const NoImagesMessage = "koya のイメージはありません"

// InvalidRemovalNameError は koya image rm で名前の規則に合わないときのエラー（REQ-0003-16。REQ-0003-01 とは別の文言）。
func InvalidRemovalNameError(name string) error {
	return fmt.Errorf("プロファイル名 %q は使えません", name)
}

// NoImageError は koya image rm でイメージが無いときのエラー（REQ-0003-16）。
func NoImageError(name string) error { return fmt.Errorf("%s のイメージはありません", name) }

// RemovedImageMessage はイメージを消したときの知らせ（REQ-0003-18。「koya: 」は付けない）。
func RemovedImageMessage(name string) string { return "イメージを削除しました: " + name }

// RemovedBaseMessage・KeptBaseMessage は koya image prune --win でベースイメージを消した・残したときの知らせ（REQ-0003-19）。
func RemovedBaseMessage(ref string) string {
	return "ベースイメージを削除しました: " + ref
}
func KeptBaseMessage(ref string) string {
	return "残しました: " + ref + "（使っているイメージがあります。koya build --win でビルドし直すと消せます）"
}

// NonEmptyLines はエンジンの出力の各行の前後の空白を取り、空の行を除く。
func NonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// ProfilesOfRepositories は koya image rm -a で消すプロファイルを、イメージのリポジトリの一覧から決める（POL-0104）。
// 先頭の localhost/ を 1 つ取り、koya/ で始まるものの残りのうち名前の規則に合うものを、重複なく文字列の順に並べる。
func ProfilesOfRepositories(repos []string) []string {
	set := map[string]bool{}
	for _, r := range repos {
		r = strings.TrimPrefix(r, "localhost/")
		if name, ok := strings.CutPrefix(r, "koya/"); ok && ValidName(name) {
			set[name] = true
		}
	}
	return SortedNames(set)
}

// RemoveRepeatedly はイメージを順に消し、消せたものがある限り、消せなかったものを元の順でやり直す（POL-0104・REQ-0003-18）。
// 1 回りで 1 つも消せなければやめ、最後の回のエラーを改行でつないで返す。removed は消せるたびに呼ぶ。
func RemoveRepeatedly(names []string, remove func(name string) error, removed func(name string)) error {
	left := names
	var errs []error
	for len(left) > 0 {
		var next []string
		errs = nil
		for _, n := range left {
			if err := remove(n); err != nil {
				next = append(next, n)
				errs = append(errs, err)
				continue
			}
			removed(n)
		}
		if len(next) == len(left) {
			break
		}
		left = next
	}
	return errors.Join(errs...)
}

// StaleWindowsBases は、イメージの一覧（<リポジトリ>:<タグ>）のうち、mcr.microsoft.com/windows/ で始まり、
// :<none> で終わらず、残すイメージ keep と違うものを、文字列の順に返す（POL-0105 の (3)）。
func StaleWindowsBases(refs []string, keep string) []string {
	var out []string
	for _, r := range refs {
		if strings.HasPrefix(r, "mcr.microsoft.com/windows/") && !strings.HasSuffix(r, ":<none>") && r != keep {
			out = append(out, r)
		}
	}
	sort.Strings(out)
	return out
}
