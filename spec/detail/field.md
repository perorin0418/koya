---
format: sdh/detail@1
derives_from:
  - { id: STORY-0001-ISOLATED-ENV, blob: 81390b3f188f251790fa845c8820be78190587cf }
---
# 視野（field）の詳細

## AI が決めたこと

ストーリー STORY-0001-ISOLATED-ENV（開発者が、今いるディレクトリをマウントした隔離環境を、プロファイルからコマンド一つで起動して入る）と、リポジトリのコードから決めた。

- **検査するコンテキスト**：environment（隔離環境）・profile（プロファイル）・engine（コンテナエンジン）・update（本体の更新）の 4 つ。ストーリーの「隔離環境を起動して入る」は environment、「用途ごとのプロファイル」は profile、「コマンド一つで」コンテナを作るのは engine が受け持つ。update は、利用者が koya を新しい版に保つためのもので、入口が起動のたびに使う。
- **検査するコード**：cmd/・internal/・profiles/・scripts/ の下のすべて。テストのファイル（*_test.go）も入れる（受入基準とテストを結び付けるため）。.github/ の 2 つのワークフロー（リリースの release.yml と、テストの test.yml）は視野の外（GitHub Actions の上で動くため。視野外にそれぞれ 1 項目を置き、リリースのワークフローの決まりは ADR-0004 に書く）。リポジトリの直下の go.mod・.gitattributes・README.md も、sdh コマンドが読まないので視野外に書く。
- **標準ライブラリの写し（jsonv1）**：internal/engine/infrastructure/jsonv1/ と internal/update/infrastructure/jsonv1/ は、Go 1.24.13 の encoding/json をそのまま写したもの（LICENSE を含む）。写し元から変えない。視野には残し、koya のインフラ層のコードとして検査する（engine から update へ依存できないなど、依存の向きを検査し続けるため。写しを 2 つ置くのもそのため）。振る舞いは、写しを使う要求（FEAT-0009 の REQ-0009-08・09、FEAT-0012 の REQ-0012-04）の受入基準で検査する。LICENSE には読み方が当たらず、検査しない。
- **読み方**：Go は望遠鏡で読む（文字コードは UTF-8。ファイルを読んで確かめた）。Dockerfile・シェル（.sh と bashrc）・tmux の設定・PowerShell は、sdh コマンドが解析できないので目視で読む。同梱プロファイルは旧版のファイルを 1 文字も変えずに持ち込むので（ADR-0003）、中身を仕様に書き写さず、ファイルそのものを目視で見る。
- **置き場所とコンテキスト・層の対応**：internal/<コンテキスト>/<層>/ の形を基本にする。形の違う 3 つは次のとおり。
  - cmd/koya/：入口（main）。利用者のコマンドを各コンテキストの表示層へ振り分けるだけで、いちばん多く使う koya run が隔離環境のものなので、environment の presentation 層にする。
  - profiles/：同梱プロファイルのファイルと、それを埋め込む Go のファイル（embed.go）。プロファイルが読み込む外部のデータなので、profile の infrastructure 層にする。
  - scripts/：リリースを作るスクリプト。配布物の名前と checksums.txt の約束を self-update と共有するので、update の infrastructure 層にする。
- **視野外**：コンテナエンジンとその周辺のソフト、端末多重化のソフトと端末、Windows の OS、GitHub のサービス側、リリースのワークフロー、テストのワークフローと GitHub のランナー、Docker の配布元、同梱イメージに入るパッケージ、利用者の環境の設定、リポジトリの直下の設定（go.mod・.gitattributes・README.md）。
  - 外部のソフト・OS・サービス・利用者の環境は koya のソースに無い。koya が渡す値までは検査し、その先は実機の動作確認で確かめる。
  - 2 つのワークフローとリポジトリの直下の設定はリポジトリにあるが、sdh コマンドは検査しない。ワークフローは Actions の実行で確かめ、直下の設定は変えるときに目視で見る。
