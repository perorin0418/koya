package infrastructure

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/perorin0418/koya/internal/profile/domain"
)

// builtinSums は同梱の系統のファイルの一覧と SHA-256 を、"<名前>/<ファイル> <SHA-256>" の形で返す。
func builtinSums(t *testing.T, target domain.ContainerTarget) []string {
	t.Helper()
	b := DefaultBuiltin()
	var out []string
	for _, n := range b.Names(target) {
		files, err := b.Files(target, n)
		if err != nil {
			t.Fatal(err)
		}
		for rel, data := range files {
			sum := sha256.Sum256(data)
			out = append(out, n+"/"+rel+" "+hex.EncodeToString(sum[:]))
		}
	}
	sort.Strings(out)
	short := make([]string, len(out))
	for i, l := range out {
		if j := strings.IndexByte(l, ' '); j >= 0 && len(l) > j+13 {
			short[i] = l[:j+13]
		} else {
			short[i] = l
		}
	}
	t.Logf("実際: 同梱の系統 %d のファイル=%d 件（SHA-256 の先頭 12 桁）%s", target, len(out), actualQ(short))
	return out
}

func checkProfiles(t *testing.T, target domain.ContainerTarget, args []string, parents, externals map[string]string) {
	t.Helper()
	b := DefaultBuiltin()
	for _, n := range b.Names(target) {
		files, _ := b.Files(target, n)
		df := files["Dockerfile"]
		parent := domain.ParentOf(df)
		t.Logf("実際: %s の親=%s", n, actualQ(parent))
		if got := parent; got != parents[n] {
			t.Errorf("%s の親: got %q, want %q", n, got, parents[n])
		}
		got := strings.Join(domain.ExternalImages(df, domain.UsedBuildArgs(df, args)), ",")
		t.Logf("実際: %s の外部のイメージ=%s", n, actualQ(got))
		if got != externals[n] {
			t.Errorf("%s の外部のイメージ: got %q, want %q", n, got, externals[n])
		}
		hasLabels := strings.Contains(string(df), `koya.home="true"`) && strings.Contains(string(df), `koya.session="true"`)
		mentions := strings.Contains(string(df), "koya.home") || strings.Contains(string(df), "koya.session")
		t.Logf("実際: %s の目印の LABEL=%v 目印への言及=%v", n, hasLabels, mentions)
		if n == "claude" && !hasLabels {
			t.Errorf("claude は koya.home・koya.session の LABEL を持つはず")
		}
		if n != "claude" && mentions {
			t.Errorf("%s は koya.home・koya.session を含まないはず", n)
		}
	}
}

// AC-0003-44：同梱の Linux コンテナ用のプロファイル（旧版と同じファイル・親・外部のイメージ・目印）。
func TestAC_0003_44_BuiltinLinux(t *testing.T) {
	want := []string{
		"base/Dockerfile 339f1bc255c586f5f3136472d51645ac375313c75c1083a821e9de09c9d0e0a5",
		"base/bashrc f7c05dee684789aae360f0f442cd6f15efdcbcdf6d7a8c6471175340f9eb3c81",
		"base/tmux.conf 072fb5bf402afbe9d571fd5583c277f4c85aee8a552f159a97905bcf6e1c8af0",
		"claude/Dockerfile 182fe133813e67eaa6d6ad8ef0a5ea4a8003b8ba5489a2b03abc72cb4a067305",
		"go/Dockerfile 48968e20c18769bfd8810f003b2851b71c0012c9da03ff574430f25e9b46177a",
		"node/Dockerfile 0178513cad009b7669a30f600a1bb7b9f40746c06b1f60b14e2789ac8b0a05dd",
		"python/Dockerfile 3d70f855cf3fd332fec27d8b7ab0f4caa16347606782f0400f8886933e8e2fd5",
	}
	if got := builtinSums(t, domain.LinuxTarget); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	checkProfiles(t, domain.LinuxTarget, nil,
		map[string]string{"base": "", "python": "base", "node": "base", "go": "base", "claude": "node"},
		map[string]string{"base": "registry.fedoraproject.org/fedora:latest", "python": "ghcr.io/astral-sh/uv:latest",
			"node": "docker.io/library/node:lts-slim", "go": "docker.io/library/golang:latest", "claude": ""})
}

// AC-0003-45：同梱の Windows コンテナ用のプロファイル（旧版と同じファイル・escape・親・外部のイメージ・ARG BASE_TAG・目印）。
func TestAC_0003_45_BuiltinWindows(t *testing.T) {
	want := []string{
		"base/Dockerfile e2c3bf92868eb4e9b8b137ee52a9d7d22de0832cdce9a577813f6bb36885e445",
		"base/add-path.ps1 ec42433795fe734243f287b1e2bd1f35cec842ca61020c7dba933aebaa881803",
		"base/fetch.ps1 27342b14675a9a9348bc87c7ea4d5e52ed6a2481374d89eb71dc71ffc331c4b7",
		"base/profile.ps1 0a0575cfe30aaf368a40b0e9490e56d6774805edde85a010601c97398ec43421",
		"base/tmux.conf 66c6b2a21293c52286ef7ea1d740deeb68b0ce2177e737e84e823bd9aefe45fb",
		"claude/Dockerfile 6b2714007df10faf322156f36504089276e38daf2a078628dcc0bb7a13d6a8b6",
		"dotnet/Dockerfile 54e553007d432b7412029812e9177f2d00213dda66cdd636e4f6a65c3b9d221f",
		"node/Dockerfile 35b3bb0d1b322675e87a7cace7c3e2507c439bdfcd26bdcbd219bc0558c89e5f",
		"python/Dockerfile 3bb043d3356afa841893203747e94407b0c044a0df3e6894c42f84e0f500b386",
	}
	if got := builtinSums(t, domain.WindowsTarget); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	args := []string{"BASE_TAG=ltsc2022"}
	checkProfiles(t, domain.WindowsTarget, args,
		map[string]string{"base": "", "node": "base", "python": "base", "dotnet": "base", "claude": "node"},
		map[string]string{"base": "mcr.microsoft.com/windows/server:ltsc2022", "node": "", "python": "", "dotnet": "", "claude": ""})
	b := DefaultBuiltin()
	for _, n := range b.Names(domain.WindowsTarget) {
		files, _ := b.Files(domain.WindowsTarget, n)
		df := files["Dockerfile"]
		first, _, _ := strings.Cut(string(df), "\n")
		t.Logf("実際: %s の 1 行目=%s", n, actualQ(first))
		if !strings.HasPrefix(string(df), "# escape=`\n") && !strings.HasPrefix(string(df), "# escape=`\r\n") {
			t.Errorf("%s の 1 行目が # escape=` でない", n)
		}
		declares := len(domain.UsedBuildArgs(df, args)) == 1
		t.Logf("実際: %s の ARG BASE_TAG の宣言=%v", n, declares)
		if declares != (n == "base") {
			t.Errorf("%s の ARG BASE_TAG の宣言: %v", n, declares)
		}
	}
}

// AC-0003-42 の 1 つ目：同梱の Windows コンテナ用の base から、残すイメージを求める。
func TestAC_0003_42_KeepFromBuiltinBase(t *testing.T) {
	files, err := DefaultBuiltin().Files(domain.WindowsTarget, "base")
	t.Logf("実際: base のファイルを読んだときのエラー=%v", err)
	if err != nil {
		t.Fatal(err)
	}
	keep := domain.KeepBaseImage(files["Dockerfile"], []string{"BASE_TAG=ltsc2025"})
	t.Logf("実際: 残すイメージ=%s", actualQ(keep))
	if got := keep; got != "mcr.microsoft.com/windows/server:ltsc2025" {
		t.Errorf("got %q", got)
	}
}
