// Package jsonv1 は、Go 1.24.13 の encoding/json（JSON v2 を使わない実装）の写し。
//
// 本体の更新は、最新のリリースの情報と版の確認の記録を、Go 1.24 の encoding/json の
// Unmarshal の振る舞いとエラーの文のとおりに読む（FEAT-0012 の REQ-0012-04・REQ-0012-07）。
// 新しい Go では encoding/json の既定の実装が JSON v2 に変わり、型の合わない値のときに読むのをやめる位置や
// エラーの文が変わるので、手元の Go の版によらず同じに動くよう、旧版の実装をここに写して使う。
//
// 写し元は https://github.com/golang/go の go1.24.13 の src/encoding/json/ の
// decode.go・encode.go・fold.go・indent.go・scanner.go・stream.go・tables.go・tags.go（LICENSE も写した）。
// 変えたのは、パッケージの名前（json → jsonv1）と、//go:linkname の行と、そのための unsafe の import を除いたことだけ。
package jsonv1
