//go:build unix

package application

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/perorin0418/koya/internal/update/infrastructure"
)

// AC-0012-07: 記録のフォルダーは 0755、ファイルは 0644 で作り、中身は末尾に改行の無い 1 行の JSON（checked_at、latest の順）。
func TestAC_0012_07_NoticeRecordFormat(t *testing.T) {
	withUmask(0o022, func() {
		api := noticeAPI(t, "v0.4.0")
		cache := t.TempDir()
		from := time.Now()
		askNotice(api.apiBase(), cache, "v0.3.0")
		to := time.Now()
		logStat(t, filepath.Join(cache, "koya"))
		if st, err := os.Stat(filepath.Join(cache, "koya")); err != nil || st.Mode().Perm() != 0o755 {
			t.Errorf("フォルダーの権限 %v %v", st, err)
		}
		p := recordPath(cache)
		logStat(t, p)
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o644 {
			t.Errorf("ファイルの権限 %v %v", st, err)
		}
		raw := readFile(t, p)
		re := regexp.MustCompile(`^\{"checked_at":"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d*[1-9])?(Z|[+-]\d{2}:\d{2})","latest":"v0\.4\.0"\}$`)
		if !re.MatchString(raw) {
			t.Errorf("中身 %q", raw)
		}
		rec := infrastructure.LoadUpdateCheck(p)
		t.Logf("実際: 記録の checked_at=%v", rec.CheckedAt)
		if !within(rec.CheckedAt, from, to) {
			t.Errorf("checked_at %v", rec.CheckedAt)
		}
	})
}
