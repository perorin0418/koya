package domain

import (
	"fmt"
	"path/filepath"
	"time"
)

// CheckInterval は、起動時に最新の版を問い合わせる間隔（1 日に数回。POL-0402・REQ-0012-04）。
const CheckInterval = 6 * time.Hour

// CheckTimeout は、起動時のお知らせのための問い合わせのタイムアウト（INV-0409。起動を遅くしないよう短くする）。
const CheckTimeout = 3 * time.Second

// RecordDirMode・RecordFileMode は、版の確認の記録のフォルダーとファイルを作るときの権限（POL-0402）。
const (
	RecordDirMode  = 0o755
	RecordFileMode = 0o644
)

// UpdateNotice は新しい版のお知らせの文（値オブジェクト。入口が「koya: 」を付けて標準エラーに 1 行出す。REQ-0012-05）。
type UpdateNotice string

// NewUpdateNotice はお知らせの文を作る。今の版と最新のタグは元の文字列のまま出す（REQ-0012-05）。
func NewUpdateNotice(cur, latest Version) UpdateNotice {
	return UpdateNotice(fmt.Sprintf("新しい版があります: %s → %s（koya self-update で更新できます）", cur, latest))
}

// UpdateCheck は版の確認の記録（集約。INV-0409・POL-0402）。
// ファイルには {"checked_at":"<時刻>","latest":"<タグ>"} の形で、この順に書く。
type UpdateCheck struct {
	CheckedAt time.Time `json:"checked_at"`
	Latest    string    `json:"latest"`
}

// RecordPath は、キャッシュの置き場所 cacheDir の下の版の確認の記録のパス（koya/update-check.json。INV-0409）。
func RecordPath(cacheDir string) string {
	return filepath.Join(cacheDir, "koya", "update-check.json")
}

// NoticeApplies は、お知らせを決めるか（問い合わせ・記録の読み書きをするか）を返す（POL-0402・REQ-0012-03）。
// 今の版が読めないとき（dev など）、キャッシュの置き場所が決まらないときは決めない。開発版などは比べられないため。
func NoticeApplies(cur Version, cacheDirKnown bool) bool {
	return cur.Readable() && cacheDirKnown
}

// NeedsQuery は、GitHub に問い合わせるかを返す（POL-0402・REQ-0012-04 の (2)）。
// 前回の確認から 6 時間以上たっているか、前回の時刻が今より後（時計が戻った）なら問い合わせる。
func (c *UpdateCheck) NeedsQuery(now time.Time) bool {
	age := now.Sub(c.CheckedAt)
	return age >= CheckInterval || age < 0
}

// Queried は問い合わせた結果を記録する（REQ-0012-04 の (3)）。
// 成否にかかわらず確認した時刻を now にし、成功したときだけ latest を書き換える。
// 問い合わせに失敗しても時刻を記録するのは、オフラインのときに毎回待たされないようにするため。
func (c *UpdateCheck) Queried(now time.Time, latest string, ok bool) {
	c.CheckedAt = now
	if ok {
		c.Latest = latest
	}
}

// Notice は、記録の latest が読め、今の版より新しければお知らせの文を返す（POL-0402・REQ-0012-05）。
func (c *UpdateCheck) Notice(cur Version) (UpdateNotice, bool) {
	latest := Version(c.Latest)
	if !cur.OlderThan(latest) {
		return "", false
	}
	return NewUpdateNotice(cur, latest), true
}
