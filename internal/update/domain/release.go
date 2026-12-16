package domain

import (
	"fmt"
	"strings"
)

// Repo はリリースを取ってくる GitHub のリポジトリ（INV-0404）。
const Repo = "perorin0418/koya"

// DefaultAPIBase は本番の <API の基点>（REQ-0012-07。main.apiBase の初期値）。
const DefaultAPIBase = "https://api.github.com/"

// ChecksumsName は、配布物の SHA-256 を書いたリリースの添付の名前（INV-0401・INV-0405）。
const ChecksumsName = "checksums.txt"

// LatestReleaseURL は、最新のリリースを調べる取得先（<API の基点>repos/perorin0418/koya/releases/latest。REQ-0012-07）。
func LatestReleaseURL(apiBase string) string {
	return apiBase + "repos/" + Repo + "/releases/latest"
}

// ReleaseAsset はリリースの添付 1 つ（値オブジェクト。FLOW-0005 が運ぶ配布物）。
type ReleaseAsset struct {
	Name string // 添付の名前（assets の name）
	URL  string // 取得先（assets の browser_download_url）
}

// Release は最新のリリース（集約。INV-0401・INV-0404）。
type Release struct {
	Tag    Version           // tag_name（無い・空なら空）
	assets map[string]string // 添付の名前 → 取得先
}

// NewRelease は、最新のリリースの tag_name と assets からリリースを作る。
// 同じ name の添付が複数あれば、後ろの要素の取得先を使う（REQ-0012-07）。
func NewRelease(tag string, assets []ReleaseAsset) *Release {
	r := &Release{Tag: Version(tag), assets: map[string]string{}}
	for _, a := range assets {
		r.assets[a.Name] = a.URL
	}
	return r
}

// Asset は、名前が name の添付を返す。
func (r *Release) Asset(name string) (ReleaseAsset, bool) {
	u, ok := r.assets[name]
	return ReleaseAsset{Name: name, URL: u}, ok
}

// AssetName は配布物の名前（INV-0401・REQ-0012-12）。
// koya_<タグから先頭の v を 1 つ除いたもの>_<GOOS>_<GOARCH> に、windows なら .zip、それ以外なら .tar.gz を付ける。
func AssetName(tag Version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("koya_%s_%s_%s%s", strings.TrimPrefix(string(tag), "v"), goos, goarch, ext)
}

// AssetsFor は、goos・goarch 向けの配布物と checksums.txt を、配布物、checksums.txt の順に探す（INV-0405・REQ-0012-12）。
// どちらかが無ければエラー（何も取得しない）。
func (r *Release) AssetsFor(goos, goarch string) (archive, sums ReleaseAsset, err error) {
	name := AssetName(r.Tag, goos, goarch)
	archive, ok := r.Asset(name)
	if !ok {
		return ReleaseAsset{}, ReleaseAsset{}, fmt.Errorf("%s には %s/%s 向けのファイル（%s）がありません", r.Tag, goos, goarch, name)
	}
	sums, ok = r.Asset(ChecksumsName)
	if !ok {
		return ReleaseAsset{}, ReleaseAsset{}, fmt.Errorf("%s に checksums.txt がないため、中身を確かめられません", r.Tag)
	}
	return archive, sums, nil
}

// LatestReleaseFetchError は最新のリリースを取得できなかったときのエラー（REQ-0012-07）。
func LatestReleaseFetchError(err error) error {
	return fmt.Errorf("最新リリースを調べられません: %w", err)
}

// LatestReleaseDecodeError は最新のリリースの本文を読めなかったときのエラー（REQ-0012-07）。
func LatestReleaseDecodeError(err error) error {
	return fmt.Errorf("最新リリースの情報を読めません: %w", err)
}
