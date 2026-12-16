package main

// 使い方の文（旧版の文言のまま。FEAT-0001 の AC-0001-01・06〜10・13）。

const usage = `koya - カレントディレクトリをマウントした用途別の隔離コンテナ

使い方:
  koya run [プロファイル] [オプション] [-- コマンド...]   環境に入る / コマンドを実行する
  koya attach [--win] [プロファイル] [セッション]   セッションにつなぎ直す
  koya ls [-a]                   このディレクトリのコンテナとセッションの一覧（-a で全ディレクトリ）
  koya stop [プロファイル]        停止する（省略時はこのディレクトリの全プロファイル）
  koya rm [-f] [プロファイル]     削除する（省略時はこのディレクトリの全プロファイル）
  koya container <ls|stop|rm>    上の ls・stop・rm と同じ（koya ls は koya container ls の略）
  koya image ls                  koya のイメージの一覧
  koya image rm [-f] <プロファイル...|-a>   イメージを消す（次に使うときにビルドし直す）
  koya image prune               ビルドし直して古くなったイメージを消す
  koya profiles                  使えるプロファイルの一覧
  koya build [--no-cache] [プロファイル...]   イメージをビルドし直す（省略時は全プロファイル。
                                 --no-cache でキャッシュを使わず、親プロファイルも含めて作り直す）
  koya self-update [--check]     koya 本体を最新版に更新する（--check は確認だけ）
  koya win <status|setup|uninstall>   Windows コンテナ用のデーモンを管理する（Windows のみ）
  koya version                   バージョンを表示する
  koya help [コマンド]            ヘルプを表示する

どのコマンドにも --verbose を付けられます。ランタイム（podman / docker / nerdctl）に渡すコマンドと、
かかった時間・結果を表示します。終わらないコマンドは 10 秒ごとに「実行中」と表示します。

プロファイルを省略したときは、上の階層へたどって見つかる .koya ファイル、
環境変数 KOYA_PROFILE、base の順に決めます。

run・ls・stop・rm・container・image・profiles・build は、--linux（Linux コンテナ。省略時の既定）か
--win（Windows コンテナ。Windows のみ。koya help win）で対象を選びます。

環境変数:
  KOYA_RUNTIME   使うランタイム（podman / docker / nerdctl）。既定は podman → docker → nerdctl の順に自動検出
  KOYA_PROFILE   既定のプロファイル
  KOYA_NO_UPDATE_CHECK  設定すると、起動時に新しい版を確かめない
  KOYA_VERBOSE   設定すると、--verbose と同じく詳細ログを表示する
`

const runUsage = `使い方: koya run [プロファイル] [オプション] [-- コマンド...]

カレントディレクトリをマウントしたコンテナに入ります。なければ作ります。
-- の後ろにコマンドを書くと、シェルに入らずにそのコマンドだけ実行します。

オプション（コンテナを作るときだけ効きます）:
  --net <モード>   ネットワーク（none で切断）
  --ro             カレントディレクトリを読み取り専用でマウントする
  -e KEY=VAL       環境変数（複数可）
  -p HOST:CTR      ポートを公開する（複数可）
  -v SRC:DST       追加でマウントする（複数可）。Windows では SRC にネットワーク上のパス（\\server\share\...）も書ける
                   （CIFS でつなぐ。DST を省くと /unc/<サーバー>/<共有>/...。docker の Linux コンテナのみ）
  --home           永続ホームを使う（ホストのディレクトリをホームにマウントする）
  --no-home        永続ホームを使わない（設定やプロファイルで有効でも）
  --home-scope S   永続ホームの単位: shared（プロファイルごと）/ project（プロジェクトごと）
  --gpu            GPU を必ず使う（見つからなければエラー）
  --no-gpu         GPU を使わない
                   どちらもなければ、GPU（/dev/kfd、/dev/dri）があれば自動で使う（Linux のみ）
  --dood           ホストのランタイム（docker / podman / nerdctl）をコンテナ内から使えるようにする
                   （DooD: Docker-outside-of-Docker。中から作ったコンテナはホストの上で動く）。
                   どれかを自動で判断し、API のソケットのマウントと DOCKER_HOST などの設定をする。
                   nerdctl では、コンテナを特権で動かし、ランタイムが動くマシンの nerdctl をコンテナ内に置く。
                   ホストのコンテナをすべて操作できるようになるので、隔離は弱まる（Linux コンテナのみ。rootless の nerdctl では使えない）
  --pkg-cache      パッケージのキャッシュを使う（既定。Linux コンテナのみ）
  --no-pkg-cache   パッケージのキャッシュを使わない
                   uv・pip・npm・Go・dnf などのパッケージのキャッシュを、プロファイルごとに全プロジェクトで共有する
                   （<pkg-cache.linux.dir>/<プロファイル>/ を /var/cache/koya にマウントする）

そのほかのオプション:
  --session[=名前] セッションの中で動かす。端末が切れても動き続け、同じコマンドか
                   koya attach でつなぎ直せる（名前の既定はコマンド名、なければ shell）。
                   プロファイルに LABEL koya.session="true" があれば、付けなくても有効
  --no-session     セッションを使わない（プロファイルで有効でも）
  --rm             使い捨て: 新しいコンテナで実行し、終了したら削除する
  --linux          Linux コンテナで動かす（既定）
  --win            Windows コンテナで動かす（Windows のみ。koya help win）

コンテナ内では koya を実行したユーザー（同じ名前・UID・ホームのパス）で動きます。
Windows でネットワーク上のパス（\\server\share\...）にいるときは、コンテナを作るときにパスワードをたずね、
CIFS でつないで /unc/<サーバー>/<共有>/... にマウントします（docker の Linux コンテナのみ）。
永続ホームの置き場所などは ~/.config/koya/config で設定します（koya help config）。
`

const configUsage = `設定ファイル: ~/.config/koya/config（$XDG_CONFIG_HOME/koya/config、Windows は %APPDATA%\koya\config）

「キー = 値」の形で書きます。# 以降はコメントです。

  home.linux.dir = /mnt/pool/koya-home   永続ホームの置き場所（既定: ~/.local/share/koya/home）
                                       旧名の home.dir も同じ意味で読みます
  home.win.dir   = C:\koya\home-win      --win（Windows コンテナ）の永続ホームの置き場所
                                       （既定: <home.linux.dir>-win）
  home.enable = claude, python        既定で永続ホームを使うプロファイル（all で全部）
  home.scope  = shared                shared: プロファイルごとに1つ（全プロジェクトで共有）
                                      project: プロジェクトごとに分ける
  gpu         = auto                  auto: GPU があれば使う（既定）/ on: 必ず使う / off: 使わない
  pkg-cache   = on                    on: パッケージのキャッシュを使う（既定）/ off: 使わない
  pkg-cache.linux.dir = /mnt/pool/koya-pkg-cache  パッケージのキャッシュの置き場所。<ここ>/<プロファイル>/ をマウントする
                                       （既定: ~/.cache/koya/pkg-cache）

永続ホームを使うかどうかは、--home / --no-home、home.enable、
プロファイルの LABEL koya.home="true" の順に決まります。
GPU を使うかどうかは、--gpu / --no-gpu、gpu の順に決まります（Linux のホストの Linux コンテナのみ）。
パッケージのキャッシュを使うかどうかは、--pkg-cache / --no-pkg-cache、pkg-cache の順に決まります（Linux コンテナのみ）。
`

const winUsage = `使い方: koya run --win [プロファイル] [オプション] [-- コマンド...]
       koya win <status|setup|uninstall>

--win を付けると、Linux コンテナの代わりに Windows コンテナ（プロセス分離）で動かします。
VM を挟まないので、カレントディレクトリのファイルをネイティブに近い速さで読み書きできます。
Windows 版の koya でだけ使えます（WSL の中の koya からは使えません）。

  - koya 専用のデーモン（Docker の静的バイナリの dockerd.exe）を使います。初めて使うときに自動で
    取ってきて（SHA-256 を照合）、Windows サービス koya-docker として登録します。管理者権限の確認が出ます。
    Rancher Desktop・Docker Desktop のデーモンとは別に動き、ぶつかりません。
  - Windows の「コンテナー」機能が必要です（有効でなければ、有効にする手順を表示します）。
  - プロファイルは Windows 用の別系統です（同梱: base・node・python・dotnet・claude。
    ユーザー定義: %APPDATA%\koya\profiles-win\<名前>\Dockerfile）。
    ベースイメージ（windows/server）のタグはホストのビルドに合わせて自動で選び、ビルド引数 BASE_TAG で渡します。
  - カレントディレクトリは、C: ならそのままのパス、ほかのドライブなら C:\mnt\<ドライブ>\... にマウントします。
  - ユーザーは ContainerAdministrator です。
  - --session・koya attach --win は、tmux の代わりに psmux（base に同梱）を使います。
  - 永続ホーム（--home）は C:\Users\<ホストのユーザー名> にマウントし、USERPROFILE・HOME・APPDATA・
    LOCALAPPDATA とユーザーのフォルダの設定をそこに向けます。置き場所は設定の home.win.dir
    （既定 <home.linux.dir>-win、つまり %LOCALAPPDATA%\koya\home-win）。Windows の API でホームそのものをたずねるツールや、
    レジストリ（HKCU）に書かれる設定は残りません。
  - プロファイルを省略したときは、環境変数 KOYA_WIN_PROFILE、なければ base です（.koya は見ません）。

koya win status      デーモンとホストの状態を表示する
koya win setup       デーモンを入れて起動する（koya run --win でも自動で行います）
koya win uninstall   サービスの登録を外し、dockerd.exe などを消す（イメージとコンテナは残します）

環境変数:
  KOYA_WIN_PROFILE    --win のときの既定のプロファイル
  KOYA_WIN_BASE_TAG   ベースイメージのタグを指定する（ltsc2022 など）
  KOYA_WIN_ISOLATION  分離の方式を指定する（process / hyperv）
`

const containerUsage = `使い方: koya container <ls|stop|rm> [オプション] [プロファイル...]

  koya container ls [-a]          コンテナとセッションの一覧（koya ls と同じ）
  koya container stop [プロファイル...]  停止する（koya stop と同じ）
  koya container rm [-f] [プロファイル...]  削除する（koya rm と同じ）

どれも --linux（既定）か --win で対象を選びます。
`

const imageUsage = `使い方: koya image <ls|rm|prune> [--linux | --win] [オプション]

  koya image ls                       koya のイメージの一覧（--win ではベースイメージも含めて全部）
  koya image rm [-f] <プロファイル...>   プロファイルのイメージを消す（次に使うときにビルドし直す）
  koya image rm [-f] -a               koya のイメージを全部消す
  koya image prune                    ビルドし直して古くなったイメージを消す
                                      （--win では、今のホストで使わないベースイメージも消す）

  -f   そのイメージのコンテナがあれば、コンテナごと消す（全ディレクトリが対象）
`

const lsUsage = "使い方: koya ls [-a] [--linux | --win]\n\n  -a        全ディレクトリのコンテナを表示する\n  --linux   Linux コンテナを表示する（既定）\n  --win     Windows コンテナを表示する\n"

const stopUsage = "使い方: koya stop [--linux | --win] [プロファイル...]\n"

const rmUsage = "使い方: koya rm [-f] [--linux | --win] [プロファイル...]\n\n  -f        起動中でも削除する\n  --linux   Linux コンテナを対象にする（既定）\n  --win     Windows コンテナを対象にする\n"

const profilesUsage = "使い方: koya profiles [--linux | --win]\n"

const buildUsage = "使い方: koya build [--linux | --win] [--no-cache] [プロファイル...]\n" +
	"  --no-cache  キャッシュを使わずにビルドし直す。FROM・COPY --from= の外部のイメージも取り直し、\n" +
	"              親プロファイル（FROM koya/<名前>）も含めてすべて作り直す\n"

const attachUsage = "使い方: koya attach [--win] [プロファイル] [セッション]\n\n" +
	"このディレクトリのコンテナのセッションにつなぎ直します。\n" +
	"セッションを省略したときは、セッションが1つだけならそれにつなぎます。\n" +
	"--win を付けると Windows コンテナのセッションにつなぎます。\n"
