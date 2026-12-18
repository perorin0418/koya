package infrastructure

import "testing"

// AC-0009-13: スナップショッターのデータの置き場所を決める関数（スナップショッター名 overlayfs）。
func TestAC_0009_13_SnapshotterRoot(t *testing.T) {
	ok := []struct{ in, want string }{
		{`{"plugins":[{"type":"io.containerd.snapshotter.v1","id":"native","exports":{"root":"/n"}},{"type":"io.containerd.snapshotter.v1","id":"overlayfs","exports":{"root":"/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs"}}]}`, "/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs"},
		{`[{"type":"io.containerd.snapshotter.v1","id":"overlayfs","exports":{"root":""}},{"type":"io.containerd.snapshotter.v1","id":"overlayfs","exports":{"root":"/o"}}]`, "/o"},
		{`[{"TYPE":"io.containerd.snapshotter.v1","Id":"overlayfs","Exports":{"root":"/f"}}]`, "/f"},
	}
	for _, c := range ok {
		got, err := SnapshotterRoot(c.in, "overlayfs")
		t.Logf("実際: 置き場所=%s エラー=%v", actualQ(got), err)
		if err != nil || got != c.want {
			t.Errorf("%s = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	bad := []struct{ in, want string }{
		{`[{"type":"io.containerd.content.v1","id":"overlayfs","exports":{"root":"/c"}}]`, "containerd のスナップショッター overlayfs のデータの置き場所が分かりません"},
		{`not-json`, "containerd のプラグインの情報を読めません: invalid character 'o' in literal null (expecting 'u')"},
		{`{"plugins":5}`, "containerd のプラグインの情報を読めません: json: cannot unmarshal object into Go value of type []container.plugin"},
		// 要素の型が合わないとき、旧版の文は要素の型（container.plugin）になる。
		{`[5]`, "containerd のプラグインの情報を読めません: json: cannot unmarshal number into Go value of type container.plugin"},
		{`["x"]`, "containerd のプラグインの情報を読めません: json: cannot unmarshal string into Go value of type container.plugin"},
	}
	for _, c := range bad {
		_, err := SnapshotterRoot(c.in, "overlayfs")
		t.Logf("実際: %s のエラー=%v", c.in, err)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s のエラー = %v; want %s", c.in, err, c.want)
		}
	}
}

// AC-0009-14: フックの設定から nerdctl 本体のパスを決める。
func TestAC_0009_14_HookPath(t *testing.T) {
	got, err := HookPath(`{"createRuntime":[{"path":"nerdctl"},{"path":"/usr/local/libexec/nerdctl","args":["nerdctl","oci-hook","createRuntime"]}],"postStop":[{"path":"/p"}]}`)
	t.Logf("実際: (a) 本体のパス=%s エラー=%v", actualQ(got), err)
	if err != nil || got != "/usr/local/libexec/nerdctl" {
		t.Errorf("(a) = %q, %v", got, err)
	}
	for _, in := range []string{`{"postStop":[{"path":"/usr/bin/nerdctl"}]}`, `null`} {
		_, err := HookPath(in)
		t.Logf("実際: %s のエラー=%v", in, err)
		if err == nil || err.Error() != "nerdctl の本体の場所が分かりません（コンテナに nerdctl のフックがありません）" {
			t.Errorf("%s のエラー = %v", in, err)
		}
	}
	_, err = HookPath(`[1]`)
	t.Logf("実際: (d) のエラー=%v", err)
	want := `コンテナのフックの設定を読めません: json: cannot unmarshal array into Go value of type map[string][]struct { Path string "json:\"path\"" }`
	if err == nil || err.Error() != want {
		t.Errorf("(d) のエラー = %v\nwant %s", err, want)
	}
}
