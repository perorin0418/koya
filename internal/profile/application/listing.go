package application

import (
	engapp "github.com/perorin0418/koya/internal/engine/application"
	"github.com/perorin0418/koya/internal/profile/domain"
)

// Host はホストから受け取るもの（検査では差し替える）。
type Host struct {
	// HostBuild はホストの Windows のビルド番号を返す（Windows 以外ではエラー）。
	HostBuild func() (int, error)
	Getenv    func(string) string
}

// WindowsBase はホストの Windows のベースイメージのタグと分離方式を決める（INV-0112・REQ-0011-03）。
func (h Host) WindowsBase() (domain.WindowsBase, error) {
	build, err := h.HostBuild()
	if err != nil {
		return domain.WindowsBase{}, err
	}
	return domain.BaseFor(build, h.Getenv)
}

// Settings は系統の設定を作る（REQ-0003-14）。Windows コンテナ用はホストのベースイメージを決める（決まらなければエラー）。
func (h Host) Settings(t domain.ContainerTarget) (domain.TargetSettings, error) {
	if t != domain.WindowsTarget {
		return domain.LinuxSettings(), nil
	}
	b, err := h.WindowsBase()
	if err != nil {
		return domain.TargetSettings{}, err
	}
	return domain.WindowsSettings(b), nil
}

// ProfileRow は koya profiles の 1 行（POL-0107・REQ-0003-12）。
type ProfileRow struct {
	Name    string
	Profile *domain.Profile    // 読み込めなければ nil
	Err     error              // 読み込めなかった理由
	Status  domain.BuildStatus // エンジンが無ければ空
}

// Cells は行のセル（NAME・SOURCE・BASE・IMAGE。読み込めない行は「<名前>」「(エラー: <文>)」、空、空）。
func (r ProfileRow) Cells() []string {
	if r.Err != nil {
		return []string{r.Name, "(エラー: " + r.Err.Error() + ")", "", ""}
	}
	status := "-"
	if r.Status != "" {
		status = string(r.Status)
	}
	return []string{r.Name, r.Profile.SourceLabel(), r.Profile.ParentLabel(), status}
}

// ListProfiles はプロファイルの一覧の順に、行を作る（POL-0107）。e はつないだエンジン（つなげなければ nil）。
// ハッシュを求められないときは、行をエラーにせず空と比べる。
func ListProfiles(store *Store, e *engapp.Engine) []ProfileRow {
	var rows []ProfileRow
	for _, n := range store.Names() {
		p, err := store.Get(n)
		if err != nil {
			rows = append(rows, ProfileRow{Name: n, Err: err})
			continue
		}
		row := ProfileRow{Name: n, Profile: p}
		if e != nil {
			want, _ := store.Hash(n)
			row.Status = domain.StatusOf(ImageHash(e, n), want)
		}
		rows = append(rows, row)
	}
	return rows
}

// ProfilesListing は koya profiles の手順（REQ-0003-11・REQ-0003-12）。
// --win なら先にベースイメージを決め（決まらなければエラーで、一覧は出さない）、Windows コンテナ用のデーモンにつなぐ（入れも起動もしない）。
// connect はエンジンにつなぐもの（Linux はエンジンを探し、Windows は起動中のデーモンにつなぐ）。つなげなければビルドの状況を出さない。
// 返す userDir は利用者の置き場所の 1 つ目（無ければ空）。
func ProfilesListing(t domain.ContainerTarget, configDir string, h Host, connect func() (*engapp.Engine, error)) ([]ProfileRow, string, error) {
	s, err := h.Settings(t)
	if err != nil {
		return nil, "", err
	}
	store := NewStore(s, configDir)
	e, err := connect()
	if err != nil {
		e = nil
	}
	return ListProfiles(store, e), store.UserDir(), nil
}
