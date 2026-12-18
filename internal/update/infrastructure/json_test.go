package infrastructure

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// AC-0012-19 (d): 型の合わない本文のエラーの文は、Go 1.24 の encoding/json の文（手元の Go の版によらない）。
func TestAC_0012_19_DecodeErrorIsGo124(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"tag_name":1}`) }))
	defer srv.Close()
	_, err := NewGetter(srv.URL+"/", "", time.Second).LatestRelease()
	t.Logf("実際: エラー=%v", err)
	if want := "最新リリースの情報を読めません: json: cannot unmarshal number into Go struct field .tag_name of type string"; err == nil || err.Error() != want {
		t.Errorf("エラー %v", err)
	}
}

// 版の確認の記録は Go 1.24 の encoding/json の Unmarshal のとおりに読む（REQ-0012-04 の (1)。読めない checked_at で読むのをやめる）。
func TestLoadUpdateCheckGo124(t *testing.T) {
	cases := []struct {
		content, latest string
		zeroTime        bool
	}{
		{`{"checked_at":"bad","latest":"v0.4.0"}`, "", true},
		{`{"latest":"v0.4.0","checked_at":123}`, "v0.4.0", true},
		{`{"checked_at":null,"latest":"v0.4.0"}`, "v0.4.0", true},
		{`{"latest":1,"checked_at":"2020-01-01T00:00:00Z"}`, "", false},
		{`[{"latest":"v0.4.0"}]`, "", true},
	}
	for _, c := range cases {
		p := filepath.Join(t.TempDir(), "update-check.json")
		if err := os.WriteFile(p, []byte(c.content), 0o644); err != nil {
			t.Fatal(err)
		}
		got := LoadUpdateCheck(p)
		if got.Latest != c.latest || got.CheckedAt.IsZero() != c.zeroTime {
			t.Errorf("%s: %+v", c.content, got)
		}
	}
}
