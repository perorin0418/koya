package infrastructure

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// AC-0012-44-REDIRECT-HEADERS: リダイレクト先には Accept を引き継ぎ、Authorization は同じホストのときだけ引き継ぐ。
func TestAC_0012_44_RedirectHeaders(t *testing.T) {
	got := map[string]http.Header{}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got["別のホスト名の"+r.URL.Path] = r.Header.Clone()
	}))
	defer other.Close()
	// httptest のサーバーは 127.0.0.1 で待ち受けるので、localhost と書くと別のホスト名になる。
	otherURL := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got[r.URL.Path] = r.Header.Clone()
		switch r.URL.Path {
		case "/other":
			http.Redirect(w, r, otherURL+"/got", http.StatusFound)
		case "/same":
			http.Redirect(w, r, "/got", http.StatusFound)
		}
	}))
	defer api.Close()

	g := NewGetter(api.URL+"/", "abc", 10*time.Second)
	for _, p := range []string{"other", "same"} {
		if _, err := g.Get(api.URL + "/" + p); err != nil {
			t.Fatalf("/%s を取得できない: %v", p, err)
		}
	}
	for _, c := range []struct{ path, auth string }{
		{"/other", "Bearer abc"},
		{"/same", "Bearer abc"},
		{"/got", "Bearer abc"},
		{"別のホスト名の/got", ""},
	} {
		h, ok := got[c.path]
		if !ok {
			t.Errorf("%s への要求が無い", c.path)
			continue
		}
		t.Logf("実際: %s への要求の User-Agent=%s Accept=%s Authorization=%s", c.path, actualQ(h.Get("User-Agent")), actualQ(h.Get("Accept")), actualQ(h.Get("Authorization")))
		if h.Get("User-Agent") != "koya-self-update" || h.Get("Accept") != "application/vnd.github+json" || h.Get("Authorization") != c.auth {
			t.Errorf("%s への要求の見出しが違う: %v", c.path, h)
		}
	}
}
