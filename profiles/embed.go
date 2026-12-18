// Package profiles は同梱プロファイル（Dockerfile 一式）を埋め込む。
package profiles

import "embed"

// FS は linux/<名前>/（Linux コンテナ用）と win/<名前>/（Windows コンテナ用）以下のファイルを持つ。
// 中身は旧版の profiles-linux/・profiles-win/ を 1 文字も変えずに写したもの（ADR-0003）。
//
//go:embed all:linux all:win
var FS embed.FS
