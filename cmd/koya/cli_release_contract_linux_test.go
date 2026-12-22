//go:build linux

package main

// AC-0013-07（REQ-0013-02・update の POL-0403）：リリースのスクリプトが作ったものを、本体の更新がそのまま見つけて入れ替えられる。

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// copyTree は src の下の、名前が names のものを dst に写す（シンボリックリンクは無い前提）。
func copyTree(t *testing.T, src, dst string, names ...string) {
	t.Helper()
	for _, n := range names {
		from := filepath.Join(src, n)
		if _, err := os.Stat(from); os.IsNotExist(err) {
			continue
		}
		err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			to := filepath.Join(dst, rel)
			if info.IsDir() {
				return os.MkdirAll(to, 0o755)
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(to, b, info.Mode().Perm())
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// AC-0013-07: build-release.sh v9.9.9 で作った dist/ を偽のリリースとして配り、v1.0.0 の koya が self-update で v9.9.9 になる。
func TestAC_0013_07_ReleaseMatchesSelfUpdate(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("リリースのスクリプトが作らない CPU")
	}
	for _, tool := range []string{"go", "python3", "sha256sum", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s が無い: %v", tool, err)
		}
	}
	// リポジトリの作業ツリーを一時フォルダーに写し、そこでリリースのスクリプトを動かす（リポジトリの dist/ には触れない）。
	repo, _ := filepath.Abs(filepath.Join("..", ".."))
	work := t.TempDir()
	copyTree(t, repo, work, "go.mod", "go.sum", "README.md", "cmd", "internal", "profiles", "scripts")
	cmd := exec.Command("bash", "scripts/build-release.sh", "v9.9.9")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "GOFLAGS=-buildvcs=false")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build-release.sh: %v\n%s", err, b)
	}
	distDir := filepath.Join(work, "dist")
	ents, err := os.ReadDir(distDir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	t.Logf("実際: dist の中身=%s", actualQ(names))

	// 偽の配布のサーバーと、dist/ の各ファイルを添付にした最新のリリース（tag_name はスクリプトに渡した版と同じ）。
	d := newDist(t)
	var assets []string
	for _, n := range names {
		p := filepath.Join(distDir, n)
		d.routes["/"+n] = func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, p) }
		assets = append(assets, fmt.Sprintf(`{"name":%q,"browser_download_url":"%s/%s"}`, n, d.srv.URL, n))
	}
	setAPI(t, releaseJSON(`{"tag_name":"v9.9.9","assets":[`+strings.Join(assets, ",")+`]}`))

	c := newCLI(t)
	exe := c.placeKoya("v1.0.0")
	r := c.run("self-update")
	t.Logf("実際: self-update の終了コード=%d", r.code)
	t.Logf("実際: self-update の標準出力=%s", actualQ(r.stdout))
	t.Logf("実際: self-update の標準エラー=%s", actualQ(r.stderr))
	want := "koya_9.9.9_linux_" + runtime.GOARCH + ".tar.gz"
	got := strings.Join(d.requests(), " ")
	t.Logf("実際: 配布の要求=%s", actualQ(got))
	if r.code != 0 || r.stdout != "koya を更新しました: v1.0.0 → v9.9.9（"+exe+"）\n" {
		t.Fatalf("self-update %+v", r)
	}
	if got != "/checksums.txt /"+want {
		t.Errorf("配布の要求 %q（ほしいのは /checksums.txt /%s）", got, want)
	}
	v := c.run("version")
	t.Logf("実際: 入れ替わった koya の version=%s", actualQ(v.stdout))
	v.expect(t, 0, "koya v9.9.9\n", "")
}
