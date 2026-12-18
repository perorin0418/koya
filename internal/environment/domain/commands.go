package domain

import (
	"fmt"
	"strconv"
)

// --- シェル（POL-0004・REQ-0004-15・REQ-0004-16） ---

// DefaultShell は Linux コンテナでシェルを起動するコマンド。
var DefaultShell = []string{"sh", "-c",
	`if [ ! -t 0 ]; then if command -v bash >/dev/null 2>&1; then exec bash -s; else exec sh -s; fi; fi; ` +
		`if [ -f /etc/koya/bashrc ] && command -v bash >/dev/null 2>&1; then exec bash --rcfile /etc/koya/bashrc -i; ` +
		`elif command -v bash >/dev/null 2>&1; then exec bash -i; else exec sh -i; fi`}

// WindowsShell は Windows コンテナでシェルを起動するコマンド。tty は端末から使うか。
func WindowsShell(tty bool) []string {
	args := "-NoLogo"
	if !tty {
		args = "-NoLogo -NoProfile -Command -"
	}
	return []string{"cmd.exe", "/d", "/c",
		"where /q pwsh.exe & if errorlevel 1 (powershell.exe " + args + ") else (pwsh.exe " + args + ")"}
}

// Shell は系統ごとのシェルを起動するコマンド。
func Shell(t ContainerTarget, tty bool) []string {
	if t == WindowsTarget {
		return WindowsShell(tty)
	}
	return append([]string(nil), DefaultShell...)
}

// ShellTTYWarning は、標準入力が端末で標準出力が端末でないときの警告（4 行。最後の行の改行は含まない）。それ以外は空。
func ShellTTYWarning(stdinTTY, stdoutTTY bool) string {
	if !stdinTTY || stdoutTTY {
		return ""
	}
	return "koya: 警告: 標準入力は端末ですが、標準出力が端末ではありません（パイプかファイルに向いています）。\n" +
		"      シェルはプロンプトを出さずに動き、出力も画面に出ないため、止まったように見えます。\n" +
		"      ls -l /proc/$$/fd/1 >&2 で、今のシェルの標準出力の向き先を確かめてください\n" +
		"      （ssh でつなぐときのコマンドに exec `$SHELL -l` のようなバッククォートがあると、こうなります）。"
}

// --- exec（POL-0005・REQ-0004-32） ---

// ExecArgs はコンテナに入る exec の引数。ctrWorkDir はコンテナの中の作業ディレクトリ、term はホストの TERM。
func ExecArgs(t ContainerTarget, name ContainerName, ctrWorkDir string, tty bool, term string, cmd []string) []string {
	args := []string{"exec", "-i"}
	if tty {
		args = append(args, "-t")
		if term != "" && t != WindowsTarget {
			args = append(args, "-e", "TERM="+term)
		}
	}
	args = append(args, "-w", ctrWorkDir, string(name))
	return append(args, cmd...)
}

// --- ユーザーの登録（INV-0006・REQ-0004-24） ---

// UserSetupScript はコンテナの中にホストのユーザーを登録するスクリプト（root で動かす）。
const UserSetupScript = `
name=$1; uid=$2; gid=$3; home=$4
shell=/bin/sh
[ -x /bin/bash ] && shell=/bin/bash
line="$name:x:$uid:$gid:$name:$home:$shell"
tmp=$(mktemp)
{
  if [ "$uid" = 0 ]; then echo "$line"; fi
  while IFS= read -r l; do
    n=${l%%:*}; r=${l#*:}; r=${r#*:}; u=${r%%:*}
    if [ "$n" = "$name" ]; then continue; fi
    if [ "$u" = "$uid" ] && [ "$n" != root ]; then continue; fi
    echo "$l"
  done < /etc/passwd
  if [ "$uid" != 0 ]; then echo "$line"; fi
} > "$tmp"
cat "$tmp" > /etc/passwd
rm -f "$tmp"
if ! cut -d: -f3 /etc/group | grep -qx "$gid"; then echo "$name:x:$gid:" >> /etc/group; fi
if [ -f /etc/shadow ] && ! cut -d: -f1 /etc/shadow | grep -qx "$name"; then echo "$name:*:19000:0:99999:7:::" >> /etc/shadow; fi
if [ "$uid" != 0 ] && [ -d /etc/sudoers.d ]; then
  echo "$name ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/koya-user
  chmod 0440 /etc/sudoers.d/koya-user
fi
mkdir -p "$home"
chown "$uid:$gid" "$home" 2>/dev/null || true
`

// UserSetupArgs はユーザーの登録の exec の引数。runsAsRoot はエンジンの性質の「コンテナの中で UID 0 として動かす」。
func UserSetupArgs(name ContainerName, u ContainerUser, runsAsRoot bool) []string {
	uid, gid := u.UID, u.GID
	if runsAsRoot {
		uid, gid = 0, 0
	}
	return []string{"exec", "-u", "0", string(name), "sh", "-c", UserSetupScript, "koya-setup",
		u.Name, strconv.Itoa(uid), strconv.Itoa(gid), u.Home}
}

// UserSetupError はユーザーの登録に失敗したときのエラー。
func UserSetupError(err error) error {
	return fmt.Errorf("コンテナ内のユーザーの設定に失敗しました: %w", err)
}

// --- dnf のキャッシュ（INV-0007・REQ-0004-25） ---

// PkgCacheMount はコンテナの中のパッケージのキャッシュの置き場所。
const PkgCacheMount = "/var/cache/koya"

// DnfCacheScript は dnf5 のキャッシュの設定を書くスクリプト（root で動かす）。
const DnfCacheScript = `
confdir=$1; cachedir=$2
[ -d "$confdir" ] || exit 0
printf '[main]\nsystem_cachedir=%s\nkeepcache=True\n' "$cachedir" > "$confdir/90-koya-pkg-cache.conf"
`

// DnfCacheArgs は dnf のキャッシュの設定の exec の引数。
func DnfCacheArgs(name ContainerName) []string {
	return []string{"exec", "-u", "0", string(name), "sh", "-c", DnfCacheScript, "koya-dnf-cache",
		"/etc/dnf/libdnf5.conf.d", PkgCacheMount + "/dnf"}
}

// DnfCacheWarning は dnf のキャッシュの設定に失敗したときの警告の行。
func DnfCacheWarning(err error) string {
	return "koya: 警告: dnf のキャッシュの設定に失敗しました: " + err.Error()
}
