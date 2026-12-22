# koya

カレントディレクトリをマウントした隔離コンテナを、コマンド一つで起動して中に入るためのツール。
用途別のイメージ（プロファイル）を同梱していて、用途ごとに隔離環境を分けられる。

```console
$ cd ~/src/myapp
$ koya run python             # python 用の隔離環境に入る（なければ作る）
(koya:python) me ~/src/myapp $ exit
$ koya run node -- npm test   # node 用の環境でコマンドを1つ実行する
$ koya ls
PROFILE  STATUS   NAME
node     running  koya-node-myapp-3fa2b91c
python   running  koya-python-myapp-3fa2b91c
```

## インストール

podman・docker・nerdctl のどれかが必要です。Linux・macOS・Windows で動きます（nerdctl については[下記](#nerdctl)）。
[Releases](https://github.com/perorin0418/koya/releases) からバイナリを取ってくるか、Go で入れます。

```bash
go install github.com/perorin0418/koya/cmd/koya@latest
```

### 更新

```bash
koya self-update           # 最新版に入れ替える
koya self-update --check   # 新しい版があるかだけ確かめる
```

GitHub Releases から今の OS・CPU 向けのファイルを取ってきて、`checksums.txt` で中身を確かめてから入れ替えます。
`/usr/local/bin` など書き込めない場所に置いている場合は `sudo koya self-update` を使ってください。
イメージ（Fedora のパッケージや Claude Code など）を新しくするには、別に `koya build --no-cache` を使います。
`--no-cache` を付けない `koya build` はレイヤーのキャッシュを使うので、Dockerfile が同じなら中身は新しくなりません。

koya は起動時に、6 時間に 1 回ほど新しい版が出ていないかを確かめ、出ていればお知らせします
（端末から使ったときだけ。結果はキャッシュに記録し、それ以外の起動では問い合わせません）。
止めるには環境変数 `KOYA_NO_UPDATE_CHECK=1` を設定してください。

## 使い方

```
koya run [プロファイル] [オプション] [-- コマンド...]   環境に入る / コマンドを実行する
koya attach [プロファイル] [セッション]   セッションにつなぎ直す
koya ls [-a] [--win]           このディレクトリのコンテナとセッションの一覧（-a で全ディレクトリ）
koya stop [プロファイル]        停止する（省略時はこのディレクトリの全プロファイル）
koya rm [-f] [プロファイル]     削除する（省略時はこのディレクトリの全プロファイル）
koya container <ls|stop|rm>    上の ls・stop・rm と同じ（koya ls は koya container ls の略）
koya image ls                  koya のイメージの一覧（--win ではベースイメージも含めて全部）
koya image rm [-f] <プロファイル...|-a>   イメージを消す（次に使うときにビルドし直す）
koya image prune               ビルドし直して古くなったイメージを消す
koya profiles                  使えるプロファイルの一覧
koya build [--no-cache] [プロファイル...]   イメージをビルドし直す（省略時は全プロファイル）
koya self-update [--check]     koya 本体を最新版に更新する
koya version
koya help [コマンド]
```

- コンテナは「ディレクトリ × プロファイル」ごとに1つ作られ、`koya rm` するまで残ります。
  2回目以降は同じコンテナに入るので、入れたパッケージなどもそのまま残ります。
- マウントするのはカレントディレクトリだけです（コンテナ内でも同じパス）。ホームや SSH 鍵は渡しません。
- コンテナ内では koya を実行したユーザー（同じユーザー名・ホームのパス）で動きます。作ったファイルの所有者もホストのユーザーのままです。sudo も使えます。
  ただし、rootless の docker・nerdctl では、コンテナ内ではすでに root（UID 0）なので sudo は要りません（打つと断られます）。`sudo` を付けずに実行してください。
- イメージは初めて使うときに自動でビルドします。同梱の Dockerfile が更新されたら自動でビルドし直します。
- ビルドし直すと古いイメージが名前のないまま残ります。`koya image prune` で消せます。`--win` では、今のホストで使わない
  ベースイメージ（`mcr.microsoft.com/windows/...`）も消します（まだ使っているプロファイルがあれば残します）。
- `koya image rm` は、そのイメージのコンテナがあると止まります。`-f` を付けるとコンテナ（全ディレクトリ）ごと消します。

### `koya run` のオプション

オプションはコンテナを作るときだけ効きます。変えたいときは `koya rm -f <プロファイル>` してから作り直します。

| オプション | 効果 |
|---|---|
| `--net none` | ネットワークを切る |
| `--ro` | カレントディレクトリを読み取り専用でマウントする |
| `-e KEY=VAL` | 環境変数（複数可） |
| `-p 8080:8080` | ポートを公開する（複数可） |
| `-v SRC:DST` | 追加でマウントする（複数可）。Windows では SRC に共有フォルダー（`\\server\share\...`）も書ける（[ネットワーク上のパス](#ネットワーク上のパス共有フォルダー)） |
| `--rm` | 使い捨て: 新しいコンテナで実行し、終了したら削除する |
| `--linux` / `--win` | Linux コンテナ（既定）/ Windows コンテナで動かす（下記） |
| `--session[=名前]` | セッションの中で動かす（下記）。これはコンテナ作成時に限らず毎回効く |
| `--no-session` | セッションを使わない（プロファイルの `LABEL koya.session="true"` で有効でも） |
| `--home` / `--no-home` | 永続ホームを使う / 使わない（下記） |
| `--home-scope shared\|project` | 永続ホームをプロファイルごとに共有するか、プロジェクトごとに分けるか |
| `--gpu` / `--no-gpu` | GPU を必ず使う / 使わない（省略時は GPU があれば自動で使う。Linux のみ、下記） |
| `--dood` | ホストの docker / podman / nerdctl をコンテナ内から使えるようにする（DooD: Docker-outside-of-Docker。Linux コンテナのみ、下記） |
| `--pkg-cache` / `--no-pkg-cache` | パッケージのキャッシュを使う（既定）/ 使わない（Linux コンテナのみ、下記） |

### 既定のプロファイル

`koya run` でプロファイルを省略すると、次の順に決めます。

1. カレントディレクトリから上にたどって見つかる `.koya` ファイル（中身はプロファイル名）
2. 環境変数 `KOYA_PROFILE`
3. `base`

## プロファイル

| 名前 | 内容 |
|---|---|
| `base` | Fedora 最新版 + git, curl, jq, sudo など（dnf が使える） |
| `python` | base + python3, pip, venv, uv, gcc |
| `node` | base + Node.js LTS, npm, corepack |
| `go` | base + Go 最新安定版, gcc |
| `claude` | node + Claude Code（永続ホームとセッションが既定で有効） |

## セッション

`--session` を付けると、コマンドをコンテナ内の tmux の中で動かします。
端末を閉じたり SSH が切れたりしても、コマンドは動き続けます。同じコマンドをもう一度実行するか、
`koya attach` でつなぎ直すと、同じ画面に戻ります。

```bash
koya run claude --session -- claude    # セッション「claude」で Claude Code を動かす
# …端末が切れる…
koya run claude --session -- claude    # 同じコマンドでつなぎ直す（新しく起動はしない）
koya attach claude                     # またはこれでつなぎ直す
koya ls                                # SESSIONS の列にセッションが出る（* はつながっている）
```

- プロファイルに `LABEL koya.session="true"` があると、`--session` を付けなくてもセッションで動きます（同梱の `claude` プロファイルは有効）。
  使わないときは `--no-session` を付けます。ラベルで有効な場合、`--rm` や端末がないとき（パイプ・`ssh` で `-t` なし）は、セッションなしで動きます
- セッション名の既定はコマンド名（`claude` など）、コマンドがなければ `shell` です。`--session=work` で名前を付けられます
- 同じセッションにつなぐと、ほかの端末からの接続は切り離されます（1つのセッションを見られるのは1か所だけ）
- tmux のステータス行は出さず、ホイールでスクロールできる設定にしています（文字の選択は Shift を押しながら）。
  tmux のキー操作（`Ctrl-b` に続けて押す）も使えます。`Ctrl-b d` で切り離せます
- セッションはコンテナの中にあるので、`koya stop` や `koya rm` をすると終わります
- SSH 越しに使うときは `ssh -t <ホスト> koya run claude --session -- claude` のように `-t` を付けてください
- 端末が切れた直後は、`koya ls` で `*`（つながっている）のまま見えることがあります。次につなぎ直したときに片付きます
- ユーザー定義プロファイルで使うには、イメージに `tmux` が必要です（`localhost/koya/base` を引き継げば入っています）
- Windows コンテナ（`--win`）でも使えます。tmux の代わりに [psmux](https://github.com/psmux/psmux)（Windows 用の tmux。base に同梱）を使います。
  つなぎ直しは `koya attach --win`、一覧は `koya ls --win` です。コマンドがなければ PowerShell 7 で始まります

## 永続ホーム

有効にすると、ホストのディレクトリをコンテナ内のホームにマウントします。
`~/.claude`、`~/.claude.json`、シェル履歴、`.gitconfig`、各種キャッシュなどが、コンテナを作り直しても残ります。
ホストのホームとは別のディレクトリなので、隔離は保たれます。

```bash
koya run python --home     # その場で有効にする
koya run claude            # claude プロファイルは既定で有効
koya run claude --no-home  # 無効にする
```

置き場所は `<home.linux.dir>/<プロファイル名>/` で、同じプロファイルなら全プロジェクトで共有します
（Claude Code へのログインは1回で済みます）。設定は `~/.config/koya/config` に書きます。

```ini
home.linux.dir = /mnt/pool/koya-home   # 置き場所（既定: ~/.local/share/koya/home。旧名の home.dir も読む）
home.win.dir   = C:\koya\home-win      # --win の置き場所（既定: <home.linux.dir>-win）
home.enable = python                # 既定で有効にするプロファイル（all で全部）
home.scope  = shared                # shared: プロファイルごと / project: プロジェクトごと
```

ランタイムが別のマシンやホストで動いている場合（リモートの Podman など）は、`home.linux.dir` に
ランタイム側から同じパスで見えるディレクトリを指定してください。

### Claude Code

```bash
cd ~/src/myapp
koya run claude -- claude                                  # 初回はログインする
koya run claude -- claude --dangerously-skip-permissions   # 隔離環境なので確認なしで動かす
```

カレントディレクトリしか見えないので、ホストの他のファイルや SSH 鍵には触れません。
Claude Code の更新は `koya build --no-cache claude` でイメージを作り直してから、`koya rm -f claude` で作り直します。

### 自分でプロファイルを追加する

`~/.config/koya/profiles-linux/<名前>/Dockerfile` を置くとプロファイルとして使えます（旧名の `profiles` に置いたものも読みます。両方にあれば `profiles-linux` が優先）。
同じディレクトリのファイルはビルドコンテキストに入ります。同梱と同じ名前にすると同梱を上書きします。

```dockerfile
# ~/.config/koya/profiles-linux/db/Dockerfile
FROM localhost/koya/python
RUN dnf install -y postgresql sqlite \
 && dnf clean all
```

`FROM localhost/koya/<名前>` と書くと、そのプロファイルを先にビルドしてから引き継ぎます。

- `$HOME` の下には何も入れないでください（ユーザーは koya が作成時に登録し、永続ホームでも隠れるため）。
- `LABEL koya.home="true"` を付けると、そのプロファイルでは永続ホームが既定で有効になります。
- `LABEL koya.session="true"` を付けると、そのプロファイルではセッション（`--session`）が既定で有効になります。

## パッケージのキャッシュ（Linux コンテナ）

uv・pip・npm・Go・dnf などのパッケージマネージャーが取ってきたパッケージやビルドのキャッシュを、プロファイルごとのディレクトリに置きます。
同じプロファイルなら全プロジェクトと使い捨てのコンテナ（`--rm`）で共有し、`koya rm` でコンテナを消しても残るので、
2回目以降のセットアップ（`uv sync`、`npm ci`、`go mod download` など）が速くなります。既定で有効です。

置き場所は `<pkg-cache.linux.dir>/<プロファイル名>/` です（既定は `~/.cache/koya/pkg-cache`。`$XDG_CACHE_HOME` があればその下。macOS は `~/Library/Caches/koya/pkg-cache`、Windows は `%LOCALAPPDATA%\koya\pkg-cache`）。
どのホストからも同じパスで見える共有のディスクを指定すれば、複数のホストでキャッシュを共有できます。

```ini
# ~/.config/koya/config
pkg-cache           = on                        # on: 使う（既定）/ off: 使わない
pkg-cache.linux.dir = /mnt/pool/koya-pkg-cache  # 置き場所（既定: ~/.cache/koya/pkg-cache）
```

コンテナ内では `/var/cache/koya` にマウントし、次の環境変数を設定します（`-e` で上書きできます）。

| 環境変数 | 値 | 対象 |
|---|---|---|
| `XDG_CACHE_HOME` | `/var/cache/koya` | uv、pip、Go のビルドキャッシュ、corepack など |
| `npm_config_cache` | `/var/cache/koya/npm` | npm |
| `GOMODCACHE` | `/var/cache/koya/go-mod` | Go のモジュール |
| `UV_LINK_MODE` | `copy` | uv（キャッシュと作業ディレクトリは別のマウントでハードリンクできないため、その警告を出さない） |

dnf（`sudo dnf install` など）のキャッシュも `/var/cache/koya/dnf` に置きます。
dnf は環境変数ではキャッシュの置き場所を変えられないので、コンテナを作るときに dnf5 の設定の追加ファイル
`/etc/dnf/libdnf5.conf.d/90-koya-pkg-cache.conf` を書き、`system_cachedir` をそこに向けます。
あわせて `keepcache=True` にして、ダウンロードした rpm を残します（同じ版をもう一度入れるときはダウンロードしません）。
dnf5 でないイメージ（dnf4 や dnf のないもの）では何もしません。

```bash
koya run python --no-pkg-cache                # 使わない
rm -rf ~/.cache/koya/pkg-cache/python         # キャッシュを消す（dnf の分を除く。下記）
```

dnf のキャッシュ（`<プロファイル>/dnf`）はコンテナ内の root が書くため、ホストのユーザーの持ち物になりません
（rootless の podman では subuid、rootful の docker では root の持ち物）。消すときは次のようにします。

```bash
podman unshare rm -rf ~/.cache/koya/pkg-cache/python/dnf   # rootless の podman
sudo rm -rf ~/.cache/koya/pkg-cache/python/dnf             # rootful の docker / podman
```

- コンテナを作るときだけ効きます。この機能より前に作ったコンテナで使うには、`koya rm -f <プロファイル>` してから作り直します。
- 永続ホームを使うプロファイルでも、キャッシュは永続ホームの `~/.cache` ではなくこちらに置きます（初回だけダウンロードし直しになります）。
- 複数のホストから同時に使うと、キャッシュのロック（排他制御）が共有のディスク（NFS など）の上で効くかどうかに頼ることになります（確認していません）。
- Windows コンテナ（`--win`）では使いません。Windows コンテナのマウントの上では、uv のファイルの名前の変更が os error 3 で失敗するためです。
- dnf の rpm は自動では消えず、古い版がたまっていきます。コンテナの中で `sudo dnf clean packages` を実行するか、上のとおりディレクトリを消します。
- 同じプロファイルの複数のコンテナで同時に `dnf install` したときに、dnf のキャッシュが壊れないかは確認していません。

## GPU（Linux）

Linux のホストで GPU があれば、コンテナを作るときに自動で渡します。AMD の GPU（ROCm）は `/dev/kfd` と `/dev/dri` を、
Intel などは `/dev/dri` を渡します。渡したときは「GPU（…）を渡します」と表示します。

```bash
koya run python                        # GPU があれば自動で使う
koya run python --gpu                  # 必ず使う（見つからなければエラー）
koya run python --no-gpu               # 使わない
koya run python -- sudo dnf install -y rocminfo   # 確認用のツールを入れて
koya run python -- rocminfo                        # GPU が見えているか確かめる
```

```ini
# ~/.config/koya/config
gpu = auto   # auto: あれば使う（既定）/ on: 必ず使う / off: 使わない
```

- 判定はコンテナを作るときだけ行います。GPU を付ける前に作ったコンテナで使うには、`koya rm -f <プロファイル>` してから作り直します。
- ホストのユーザーがデバイスを開ける必要があります（`render`・`video` グループ。`sudo usermod -aG render,video $USER` のあと、ログインし直す）。
  開けないときは、自動判定では GPU を使わずに作ります（`--gpu` なら警告を出して渡します）。
- SELinux が有効なホスト（Fedora など）でもデバイスを開けるように、GPU を使うコンテナではラベルによる隔離（`label=disable`）を外します。
- ROCm のライブラリはイメージに入っていません。PyTorch の ROCm 版（`pip install torch --index-url https://download.pytorch.org/whl/rocm6.4` など）は自前で持っているのでそのまま動きます。
- コンシューマー向けの GPU で ROCm が対応していないと言われる場合は、`-e HSA_OVERRIDE_GFX_VERSION=11.0.0` のように指定します（値は GPU の世代に合わせる）。

## コンテナの中からコンテナを起動する（`--dood`）

`--dood`（DooD: Docker-outside-of-Docker の略）を付けると、ホストのランタイムの API のソケットをコンテナに渡し、コンテナの中の `docker` / `podman` から
ホストのランタイムを使えるようにします。docker・podman・nerdctl のどれか、rootful か rootless かは koya が自動で判断します。

```bash
koya run python --dood                              # ソケットを渡してコンテナを作る
koya run python -- sudo dnf install -y podman-remote        # クライアントを入れる（docker なら docker-cli）
koya run python -- podman-remote run --rm hello-world       # ホストのランタイムでコンテナが動く
```

| ホストのランタイム | マウント元 | コンテナ内の場所 | 設定する環境変数 |
|---|---|---|---|
| podman | `podman info` の API ソケット | `/run/podman/podman.sock` | `CONTAINER_HOST`・`DOCKER_HOST` |
| docker | `DOCKER_HOST` か今のコンテキストのソケット（Docker Desktop などは `/var/run/docker.sock`） | `/var/run/docker.sock` | `DOCKER_HOST` |
| nerdctl | containerd のソケットのほか、nerdctl 本体などをランタイムが動くマシンと同じパスで（[下記](#nerdctl-の-dood)） | 同じパス | `CONTAINERD_ADDRESS` など |

- **隔離は弱まります。** ソケットを使うとホストのコンテナをすべて操作でき、rootful のランタイムならホストの root と同じことができます。
  信用しないコードを動かすコンテナには付けないでください。
- 中から作ったコンテナは、入れ子ではなくホストのランタイムの上で（koya のコンテナと並んで）動きます。
  そのため `-v` で渡すパスはホスト側のパスとして扱われます。カレントディレクトリはコンテナ内でも同じパスなので、そのまま渡せます。
- rootless の podman では、API のソケットを有効にしておく必要があります（`systemctl --user enable --now podman.socket`）。
  ないときはそう表示して止まります。
- rootful の docker などでは、ソケットの所有グループ（`docker` など）をコンテナ内のユーザーに付け足します。
- docker・podman のコマンドはイメージに入っていません。入っていないときは入れ方を表示します。
  毎回使うなら、ユーザー定義プロファイルの Dockerfile で `RUN dnf install -y podman-remote` などとしておきます。
- 判定はコンテナを作るときだけ行います。既存のコンテナで使うには、`koya rm -f <プロファイル>` してから作り直します。
- `--win`（Windows コンテナ）では使えません。Windows で Linux コンテナを使う場合（Docker Desktop・Podman Desktop）は使えます。
- rootless の nerdctl では使えません（containerd のソケットが rootlesskit の名前空間の中にあり、外のコンテナからは入れないため）。

### nerdctl の DooD

containerd のソケットは docker 互換の API を話さないので、コンテナの中でも nerdctl を使います。
nerdctl は API のほかに、クライアントの側でもネットワークの準備（自分自身を OCI のフックとして呼ぶ）やスナップショットのマウントをするため、
koya は次のものをランタイムが動くマシン（Rancher Desktop なら VM）と同じパスでマウントし、コンテナを**特権（`--privileged`）**で動かします。

- containerd のソケットのディレクトリと、`/run/containerd`（入出力の FIFO の置き場所）
- スナップショッターのデータの置き場所、nerdctl のデータ（`/var/lib/nerdctl` など）
- CNI（コンテナのネットワークのプラグイン）の設定とプラグイン
- nerdctl 本体（読み取り専用。コンテナのイメージに nerdctl を入れる必要はありません）

置き場所は、作成時に `nerdctl --help` の既定値、`nerdctl info --mode native`、使い捨てのコンテナ（作るだけで起動しない）から調べます。

```bash
koya run python --dood
koya run python -- nerdctl run --rm hello-world     # root でなければ、自動で sudo を使います
```

- コンテナの中の `nerdctl`（`/usr/local/bin/nerdctl`）は、アドレス・名前空間などを設定して本体を呼ぶスクリプトです。
  ソケットとデータは root のものなので、root でなければ sudo で root になって動きます。
- `-p`（ポートの公開）には、コンテナの中に iptables が要ります（`sudo dnf install -y iptables-nft`）。ないときは作成時にそう表示します。
- `nerdctl build` は使えません（BuildKit を渡していないため）。
- 特権のコンテナは、ランタイムが動くマシンのデバイスなどにも触れられます。ソケットを渡す時点で root と同じことができるので隔離の強さは docker と同じですが、
  信用しないコードを動かすコンテナには付けないでください。
- 確かめた環境: Windows の Rancher Desktop。Linux の rootful の nerdctl・macOS の Rancher Desktop では確かめていません。

## nerdctl

nerdctl（containerd 用の docker 互換の CLI。Rancher Desktop でコンテナエンジンに containerd を選んだときなど）でも動きます。
podman も docker もないときに自動で使います。両方あるときに nerdctl を使うには `KOYA_RUNTIME=nerdctl` とします。

- `koya build` には BuildKit（nerdctl build が使うビルドの仕組み）が要ります。プロファイルは親のイメージ（`FROM localhost/koya/base` など）を
  ローカルから使うので、BuildKit は containerd ワーカーで、nerdctl と同じ名前空間に向けて動かしてください
  （rootless なら `CONTAINERD_NAMESPACE=default containerd-rootless-setuptool.sh install-buildkit-containerd`）。
  OCI ワーカーでは親のイメージが見えず、ビルドに失敗します。
- コンテナの PID 1 には `--init`（tini）を使います。tini がランタイムの動くマシンにないときは、警告を出して `--init` なしで作ります
  （止めるのに 2 秒ほどかかり、終わったプロセスが片づけられずに残ります）。
- rootless の nerdctl では、rootless の docker と同じくコンテナ内で UID 0 として動かします（作ったファイルはホストのユーザーの持ち物になります）。
- `--dood` は rootless の nerdctl では使えません（rootful なら使えます。[上記](#nerdctl-の-dood)）。

## Windows

Windows では、Docker Desktop か Podman Desktop（podman machine）で動きます。
PowerShell やコマンドプロンプトから、Linux と同じように使えます。

```powershell
cd C:\Users\me\src\myapp
koya run python
```

Linux・macOS との違い:

| 項目 | Windows での扱い |
|---|---|
| コンテナ内の作業ディレクトリ | `C:\Users\me\src\myapp` → `/c/Users/me/src/myapp` に変換してマウントする |
| コンテナ内のユーザー | Windows のユーザー名を Linux で使える形にしたもの（例: `taro.yamada`）、UID/GID は 1000、ホームは `/home/<名前>` |
| 設定ファイル | `%APPDATA%\koya\config` |
| ユーザー定義プロファイル | `%APPDATA%\koya\profiles-linux\<名前>\Dockerfile`（旧名の `profiles` も読む） |
| 永続ホームの既定の置き場所 | `%LOCALAPPDATA%\koya\home` |

- ドライブの最上位（`C:\`）では実行できません。
- ネットワーク上のパス（`\\server\share\...`）でも、Linux コンテナなら実行できます（下記）。

#### ネットワーク上のパス（共有フォルダー）

PowerShell で `cd \\server\share\...` してから `koya run` すると、ランタイムが動く Linux（WSL の VM）から
CIFS（SMB）でファイルサーバーにつなぎ、コンテナ内の `/unc/<サーバー>/<共有>/...` にマウントします。

```powershell
cd '\\fileserver\share\project'
koya run base            # 初めて作るときに、Windows にログオンしているユーザーのパスワードをたずねる
```

追加のフォルダーとして `-v` で渡すこともできます（作業ディレクトリはローカルのドライブでもかまいません）。
`DST` を省くと、コンテナ内の `/unc/<サーバー>/<共有>/...` にマウントします。

```powershell
koya run base -v '\\fileserver\share\data:/data:ro' -v '\\fileserver\share\docs'
```

- パスワードをたずねるのは、コンテナを作るときだけです（`--rm` では毎回）。端末から実行してください。
  作業ディレクトリと `-v` で複数の共有フォルダーをつなぐときも、たずねるのは1回で、同じパスワードをすべてに使います。
- パスワードは docker のボリューム（作業ディレクトリは `<コンテナ名>-unc`、`-v` は `<コンテナ名>-unc-<番号>`）の設定に残ります（`docker volume inspect` で見えます）。
  `koya rm` でコンテナを消すと、ボリュームも消えます。詳細ログ（`--verbose`）では `***` に伏せます。
- ユーザーは Windows にログオンしているユーザー（`%USERDOMAIN%\%USERNAME%`）です。サーバーの IP アドレスは Windows で調べて渡します
  （ランタイムの VM の DNS は社内のサーバー名を引けないことがあるため）。
- パスワードを変えたなどでつなげなくなったら、`koya rm -f <プロファイル>` で消してから作り直してください。
- 使えるのは docker（Rancher Desktop・Docker Desktop）の Linux コンテナだけです。`--win`・podman・nerdctl では使えません。
  WSL のパス（`\\wsl$\...`）は、WSL の中で Linux 版の koya を使ってください。
- 速さはローカルのドライブの 3〜5 倍ほど遅くなります（約 600 ファイル・15MB の全読み込みで、ローカル 2.3 秒・CIFS 6.7 秒。
  WSL の drvfs でつなぐ方法は 56 秒だったので使っていません）。
- Git Bash（mintty）では端末として認識されず、対話シェルに入れないことがあります。
  その場合は Windows Terminal を使うか、`winpty koya run` で起動してください。
- WSL2 の中で Linux 版を使うこともできます。プロジェクトを WSL2 側（`/home/...`）に置くと、ファイルのアクセスが速くなります。

### Windows コンテナ（`--win`）

`run`・`ls`・`stop`・`rm`・`profiles`・`build` は、`--linux`（Linux コンテナ）か `--win`（Windows コンテナ）で対象を選びます。
どちらも付けなければ `--linux` です。

Windows 版の koya では、`--win` を付けると Linux コンテナの代わりに Windows コンテナ（プロセス分離）で動かせます。
VM を挟まないので、Windows のドライブにあるファイルをネイティブに近い速さで読み書きできます。
.NET Framework や MSBuild など、Windows のツールを隔離して使いたいときに向いています。

```powershell
cd D:\src\myapp
koya run --win                 # Windows の base 環境（PowerShell）に入る
koya ls --win
koya rm -f --win base
koya win status                # デーモンとホストの状態
```

- **koya 専用のデーモン**: Docker の公式の静的バイナリ（`dockerd.exe`、版は固定）を初めて使うときに自動で取ってきて、
  SHA-256 を照合してから `%ProgramFiles%\koya\` に置き、Windows サービス `koya-docker` として登録します。
  このとき管理者権限の確認（UAC）が出ます。Rancher Desktop・Docker Desktop とは別のパイプ（`\\.\pipe\koya_docker`）と
  データの置き場所（`%ProgramData%\koya\`）を使うので、ぶつかりません。
- **前提**: Windows の「コンテナー」機能（Pro / Enterprise / Education。Home は不可）。有効でなければ有効にする手順を表示します。
  有効にするには管理者権限と再起動が必要です。
- **古い Windows の制限**: Windows 10・Windows Server 2019 など（ビルド番号 17763〜20347）では、同梱のプロファイルをそのままではビルドできません。
  ホストに合うタグ `ltsc2019` のベースイメージ（`mcr.microsoft.com/windows/server`）が配布されていないためです。
  使うには、`base` を自分のプロファイルで置き換えてください。
- **プロファイル**: Windows 用の別系統です。同梱は次の5つです（ツールの版とハッシュは Dockerfile に固定）。

  | 名前 | 中身 |
  |---|---|
  | `base` | Windows Server（完全版）+ PowerShell 7 + Git for Windows（`C:\Git`。bash も入る）+ psmux（セッション機能用） |
  | `node` | base + Node.js LTS、npm、corepack |
  | `python` | base + Python 3.14、pip、venv、uv |
  | `dotnet` | base + .NET SDK 10（LTS） |
  | `claude` | node + Claude Code（既定で永続ホームとセッションを使う） |

  `%APPDATA%\koya\profiles-win\<名前>\Dockerfile` で追加できます。ベースイメージのタグは、
  ホストのビルドに合わせて koya が選び、ビルド引数 `BASE_TAG` で渡します。
- **マウント**: Windows コンテナには C: ドライブしかないため、C: のディレクトリはそのままのパス、
  ほかのドライブは `C:\mnt\<ドライブ>\...` にマウントします（例: `D:\src\myapp` → `C:\mnt\d\src\myapp`）。
- **永続ホーム（`--home`）**: `C:\Users\<ホストのユーザー名>` にマウントし、`USERPROFILE`・`HOME`・`APPDATA`・`LOCALAPPDATA` と
  ユーザーのフォルダの設定（AppData・ドキュメント）をそこに向けます。置き場所は Linux 用と分けて、設定の `home.win.dir`
  （既定は `<home.linux.dir>-win`、つまり `%LOCALAPPDATA%\koya\home-win`）。Windows の API でホームそのものをたずねるツールや、
  レジストリ（HKCU）に書かれる設定は残りません（Claude Code・git・npm・pip・uv は環境変数を見るので残ります）。
  マウントの上では一時ディレクトリの rename に失敗することがあるため（uv で確認）、同梱のプロファイルでは
  npm・pip・uv・NuGet のキャッシュと Playwright のブラウザーを、永続ホームではなくコンテナの中の `C:\cache` に置きます
  （コンテナを作り直すと消えます）。自分で追加するプロファイルでも、キャッシュは同じように逃がしてください。
- **セッション（`--session`・`koya attach --win`）**: tmux の代わりに psmux を使います（上の「セッション」を参照）。
- ユーザーは `ContainerAdministrator` です。
- プロファイルを省略したときは `KOYA_WIN_PROFILE`、なければ `base` です（`.koya` は見ません）。
- 外すときは `koya win uninstall`（イメージとコンテナは `%ProgramData%\koya\docker` に残ります）。

詳しくは `koya help win` を参照。

## 止まったとき（`--verbose`）

どのコマンドにも `--verbose` を付けると、koya がランタイム（podman / docker / nerdctl）に渡すコマンドと、
かかった時間・結果を表示します。終わらないコマンドは 10 秒ごとに「実行中」と表示するので、
どこで止まっているかが分かります。環境変数 `KOYA_VERBOSE=1` でも同じです。

```sh
koya run --rm mycc --verbose
# koya: [詳細] 実行: podman run -d --init --name koya-mycc-...-tmp1234 ...
# koya: [詳細] 実行中（10s 経過）: podman run -d --init ...
```

表示されたコマンドは、そのまま手で実行して確かめられます（長いスクリプトの引数は省略して表示します）。

シェルに入るとき、標準入力は端末なのに標準出力が端末でない（パイプやファイルに向いている）と、
シェルはプロンプトを出さず、出力も画面に出ないため止まったように見えます。koya はこの状態に気づくと警告を出します。
ssh でつなぐときのコマンドに ``exec `$SHELL -l` `` のようにバッククォートを書くと、この状態になります
（`exec $SHELL -l` と書きます）。

## 環境変数

| 名前 | 意味 |
|---|---|
| `KOYA_RUNTIME` | 使うランタイム（`podman` / `docker` / `nerdctl`）。既定は podman → docker → nerdctl の順に自動検出。名前に podman・nerdctl を含まないコマンドは docker の CLI として扱う |
| `KOYA_PROFILE` | 既定のプロファイル |
| `KOYA_VERBOSE` | 設定すると `--verbose` と同じく詳細ログを表示する |
| `KOYA_WIN_PROFILE` | `--win` のときの既定のプロファイル |
| `KOYA_WIN_BASE_TAG` | `--win` のベースイメージ（windows/server）のタグ。既定はホストのビルドから自動で選ぶ |
| `KOYA_WIN_ISOLATION` | `--win` の分離の方式（`process` / `hyperv`）。既定はホストのビルドから自動で選ぶ |

`koya help config` で設定ファイルの書き方を表示します。設計の詳細は [docs/design.md](docs/design.md) を参照。
