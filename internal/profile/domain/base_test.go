package domain

import "testing"

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// AC-0011-07: ビルド番号からベースイメージのタグと分離方式を決める。
func TestAC_0011_07_BaseForBuild(t *testing.T) {
	ok := map[int]WindowsBase{
		26100: {"ltsc2025", "process"}, 26099: {"ltsc2022", "process"}, 22631: {"ltsc2022", "process"}, 20348: {"ltsc2022", "process"},
		20347: {"ltsc2019", "hyperv"}, 19045: {"ltsc2019", "hyperv"}, 17764: {"ltsc2019", "hyperv"}, 17763: {"ltsc2019", "process"},
	}
	for build, want := range ok {
		b, err := BaseFor(build, envOf(nil))
		t.Logf("実際: ビルド %d のベースイメージ=%s 分離方式=%s エラー=%v", build, actualQ(b.Tag), actualQ(b.Isolation), err)
		if err != nil || b != want {
			t.Errorf("%d: %v %v", build, b, err)
		}
	}
	for _, build := range []struct {
		n    int
		want string
	}{
		{17762, "この Windows（ビルド 17762）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください"},
		{14393, "この Windows（ビルド 14393）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください"},
	} {
		_, err := BaseFor(build.n, envOf(nil))
		t.Logf("実際: ビルド %d のエラー=%v", build.n, err)
		if err == nil || err.Error() != build.want {
			t.Errorf("%d: %v", build.n, err)
		}
	}
}

// AC-0011-08: KOYA_WIN_BASE_TAG・KOYA_WIN_ISOLATION で置き換える。分離方式は大文字・小文字を区別する。
func TestAC_0011_08_BaseForEnv(t *testing.T) {
	b, err := BaseFor(14393, envOf(map[string]string{"KOYA_WIN_BASE_TAG": "ltsc2019", "KOYA_WIN_ISOLATION": "hyperv"}))
	t.Logf("実際: (a) ベースイメージ=%+v エラー=%v", b, err)
	if err != nil || b != (WindowsBase{"ltsc2019", "hyperv"}) {
		t.Errorf("(a) %v %v", b, err)
	}
	b, err = BaseFor(26100, envOf(map[string]string{"KOYA_WIN_BASE_TAG": "ltsc2022"}))
	t.Logf("実際: (b) ベースイメージ=%+v エラー=%v", b, err)
	if err != nil || b != (WindowsBase{"ltsc2022", "process"}) {
		t.Errorf("(b) %v %v", b, err)
	}
	for _, x := range []struct {
		build int
		env   map[string]string
		want  string
	}{
		{14393, map[string]string{"KOYA_WIN_BASE_TAG": "ltsc2019"}, "この Windows（ビルド 14393）に合うベースイメージが分かりません。KOYA_WIN_BASE_TAG と KOYA_WIN_ISOLATION で指定してください"},
		{26100, map[string]string{"KOYA_WIN_ISOLATION": "bogus"}, `KOYA_WIN_ISOLATION は process か hyperv です（"bogus"）`},
		{26100, map[string]string{"KOYA_WIN_ISOLATION": "Process"}, `KOYA_WIN_ISOLATION は process か hyperv です（"Process"）`},
	} {
		_, err := BaseFor(x.build, envOf(x.env))
		t.Logf("実際: %v のエラー=%v", x.env, err)
		if err == nil || err.Error() != x.want {
			t.Errorf("%v: %v", x.env, err)
		}
	}
}
