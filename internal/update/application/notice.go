package application

import (
	"os"
	"time"

	"github.com/perorin0418/koya/internal/update/domain"
	"github.com/perorin0418/koya/internal/update/infrastructure"
)

// NoticeService は、起動のたびの新しい版のお知らせを決める（集約 UpdateCheck。POL-0402）。
// 入口（environment の POL-0011）が問い合わせると決めたときだけ呼ばれる。
type NoticeService struct {
	CacheDir func() (string, error)
	Now      func() time.Time
	// LatestTag は最新のリリースのタグを問い合わせる（3 秒まで）。
	LatestTag func() (string, error)
	Load      func(path string) domain.UpdateCheck
	Save      func(path string, c domain.UpdateCheck)
}

// NewNoticeService は本物の問い合わせ・記録を使う NoticeService を返す。apiBase は <API の基点>（main.apiBase）。
func NewNoticeService(apiBase string) *NoticeService {
	return &NoticeService{
		CacheDir: infrastructure.CacheDir,
		Now:      time.Now,
		LatestTag: func() (string, error) {
			g := infrastructure.NewGetter(apiBase, os.Getenv("GITHUB_TOKEN"), domain.CheckTimeout)
			r, err := g.LatestRelease()
			if err != nil {
				return "", err
			}
			return string(r.Tag), nil
		},
		Load: infrastructure.LoadUpdateCheck,
		Save: infrastructure.SaveUpdateCheck,
	}
}

// Notice は、新しい版があればお知らせの文を返す（POL-0402・REQ-0012-03〜05）。
// 前回の確認から 6 時間以上たっていれば（時計が戻ったときも）問い合わせ、結果を記録する。
func (n *NoticeService) Notice(cur domain.Version) (domain.UpdateNotice, bool) {
	dir, err := n.CacheDir()
	if !domain.NoticeApplies(cur, err == nil) {
		return "", false // 開発版などは比べられない
	}
	path := domain.RecordPath(dir)
	c := n.Load(path)
	if now := n.Now(); c.NeedsQuery(now) {
		latest, err := n.LatestTag()
		c.Queried(now, latest, err == nil)
		n.Save(path, c)
	}
	return c.Notice(cur)
}
