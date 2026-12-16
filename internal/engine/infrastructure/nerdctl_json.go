package infrastructure

import (
	"errors"
	"fmt"
	"strings"

	"github.com/perorin0418/koya/internal/engine/infrastructure/jsonv1"
)

// nerdctl の DooD で読む JSON（containerd のプラグインの情報と、コンテナのフックの設定）。
// 旧版と同じ読み方（キーの大文字・小文字を区別しない当て方・エラーの文）にするため、Go 1.24 の encoding/json の写し（jsonv1）で読む。

// plugin は containerd のプラグインの情報の 1 つ。
type plugin struct {
	Type    string            `json:"type"`
	ID      string            `json:"id"`
	Exports map[string]string `json:"exports"`
}

// SnapshotterRoot はプラグインの情報（JSON）からスナップショッターのデータの置き場所を決める（REQ-0009-08 の (2)・(3)）。
func SnapshotterRoot(pluginsJSON, snapshotter string) (string, error) {
	var wrapped struct {
		Plugins []plugin `json:"plugins"`
	}
	var list []plugin
	data := []byte(strings.TrimSpace(pluginsJSON))
	if err := jsonv1.Unmarshal(data, &wrapped); err == nil && wrapped.Plugins != nil {
		list = wrapped.Plugins
	} else if err := jsonv1.Unmarshal(data, &list); err != nil {
		return "", fmt.Errorf("containerd のプラグインの情報を読めません: %s", oldJSONError(err))
	}
	for _, p := range list {
		if p.Type == "io.containerd.snapshotter.v1" && p.ID == snapshotter && p.Exports["root"] != "" {
			return p.Exports["root"], nil
		}
	}
	return "", fmt.Errorf("containerd のスナップショッター %s のデータの置き場所が分かりません", snapshotter)
}

// oldJSONError は JSON のエラーの文を旧版のものに合わせる。
// 型が合わないときの文は、旧版の型の名前（container パッケージの plugin）を使った文で固定する（REQ-0009-08 の (2)）。
// jsonv1 でも、型の名前はこのパッケージの名前（infrastructure.plugin）になるため。
// 全体が配列でないとき（[]container.plugin）も、要素の型が合わないとき（[5]・["x"] など。旧版は container.plugin）も置き換える。
func oldJSONError(err error) string {
	var te *jsonv1.UnmarshalTypeError
	if errors.As(err, &te) && te.Struct == "" && te.Field == "" {
		switch te.Type.String() {
		case "[]infrastructure.plugin":
			return "json: cannot unmarshal " + te.Value + " into Go value of type []container.plugin"
		case "infrastructure.plugin":
			return "json: cannot unmarshal " + te.Value + " into Go value of type container.plugin"
		}
	}
	return err.Error()
}

// HookPath はフックの設定（JSON）から nerdctl 本体のパスを決める（REQ-0009-09 の (4)・(5)）。
func HookPath(hooksJSON string) (string, error) {
	var hooks map[string][]struct {
		Path string `json:"path"`
	}
	if err := jsonv1.Unmarshal([]byte(strings.TrimSpace(hooksJSON)), &hooks); err != nil {
		return "", fmt.Errorf("コンテナのフックの設定を読めません: %w", err)
	}
	for _, h := range hooks["createRuntime"] {
		if strings.HasPrefix(h.Path, "/") {
			return h.Path, nil
		}
	}
	return "", errors.New("nerdctl の本体の場所が分かりません（コンテナに nerdctl のフックがありません）")
}
