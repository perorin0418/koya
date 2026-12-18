package infrastructure

import (
	"io"
	"net/http"
	"time"

	"github.com/perorin0418/koya/internal/update/domain"
	"github.com/perorin0418/koya/internal/update/infrastructure/jsonv1"
)

// Getter は、本体の更新と新しい版のお知らせの HTTP の GET（INV-0404・REQ-0012-08）。
type Getter struct {
	Client  *http.Client
	APIBase string // <API の基点>（本番は https://api.github.com/。main.apiBase）
	Token   string // 環境変数 GITHUB_TOKEN の値（空なら Authorization を付けない）
}

// NewGetter は、タイムアウトが timeout の Getter を返す。
// リダイレクトは Go の http.Client の既定どおりたどる（10 回目で止める）。
func NewGetter(apiBase, token string, timeout time.Duration) *Getter {
	return &Getter{Client: &http.Client{Timeout: timeout}, APIBase: apiBase, Token: token}
}

// Get は url を GET し、200 なら本文をすべて読んで返す。200 以外は「<url>: <状態>」のエラー。
func (g *Getter) Get(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	for _, h := range domain.RequestHeaders(url, g.APIBase, g.Token) {
		req.Header.Set(h.Name, h.Value)
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, domain.StatusError(url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// LatestRelease は最新のリリースを調べる（INV-0404・REQ-0012-07）。
// 本文は Go 1.24 の encoding/json の Unmarshal の振る舞いとエラーの文で読む（jsonv1）。
// 取得の失敗と本文を読めないときは、それぞれ REQ-0012-07 の文で包んだエラーを返す。
func (g *Getter) LatestRelease() (*domain.Release, error) {
	// エラーの文に型の名前が出るので、旧版と同じ名前の無い構造体で読む。
	var body struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	data, err := g.Get(domain.LatestReleaseURL(g.APIBase))
	if err != nil {
		return nil, domain.LatestReleaseFetchError(err)
	}
	if err := jsonv1.Unmarshal(data, &body); err != nil {
		return nil, domain.LatestReleaseDecodeError(err)
	}
	assets := make([]domain.ReleaseAsset, 0, len(body.Assets))
	for _, a := range body.Assets {
		assets = append(assets, domain.ReleaseAsset{Name: a.Name, URL: a.URL})
	}
	return domain.NewRelease(body.TagName, assets), nil
}
