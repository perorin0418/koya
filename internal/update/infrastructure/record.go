package infrastructure

import (
	"os"
	"path/filepath"

	"github.com/perorin0418/koya/internal/update/domain"
	"github.com/perorin0418/koya/internal/update/infrastructure/jsonv1"
)

// CacheDir は OS のキャッシュの置き場所（Go の os.UserCacheDir。INV-0409・REQ-0012-03）。
func CacheDir() (string, error) { return os.UserCacheDir() }

// LoadUpdateCheck は版の確認の記録を読む（INV-0409・REQ-0012-04 の (1)）。
// 無い・読めない・JSON として読めないときは記録が無いもの（ゼロの値）とし、エラーにしない。
// 値の型だけが合わないときは、Go 1.24 の encoding/json の Unmarshal が読めたところまでを使う（jsonv1）。
func LoadUpdateCheck(path string) domain.UpdateCheck {
	var c domain.UpdateCheck
	if data, err := os.ReadFile(path); err == nil {
		_ = jsonv1.Unmarshal(data, &c)
	}
	return c
}

// SaveUpdateCheck は版の確認の記録を書く（REQ-0012-04 の (4)）。
// フォルダーを 0755 で作り、ファイルを 0644 で書く。作れない・書けないときは何もせずに無視する。
func SaveUpdateCheck(path string, c domain.UpdateCheck) {
	data, err := jsonv1.Marshal(c)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(path), domain.RecordDirMode) == nil {
		_ = os.WriteFile(path, data, domain.RecordFileMode)
	}
}
