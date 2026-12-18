// Package jsonv1 は、Go 1.24.13 の encoding/json（JSON v2 を使わない実装）の写し。
//
// コンテナエンジンは、nerdctl の containerd のプラグインの情報とコンテナのフックの設定を、Go 1.24 の encoding/json の
// Unmarshal の振る舞いとエラーの文のとおりに読む（FEAT-0009 の REQ-0009-08・REQ-0009-09）。
// engine は update に依存できないので、internal/update/infrastructure/jsonv1 と同じ写しをここにも置く。
// 新しい Go では encoding/json の既定の実装が JSON v2 に変わり、型の合わない値のときに読むのをやめる位置や
// エラーの文が変わるので、手元の Go の版によらず同じに動くよう、旧版の実装をここに写して使う。
//
// 写し元は https://github.com/golang/go の go1.24.13 の src/encoding/json/ の
// decode.go・encode.go・fold.go・indent.go・scanner.go・stream.go・tables.go・tags.go（LICENSE も写した）。
// 変えたのは、パッケージの名前（json → jsonv1）と、//go:linkname の行と、そのための unsafe の import を除いたことだけ。
package jsonv1
