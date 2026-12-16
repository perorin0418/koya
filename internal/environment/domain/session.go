package domain

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

// --- セッションを使うか（POL-0013・REQ-0006-03・REQ-0006-04） ---

// UseSession はセッションを使うかを決める。stale は既存のコンテナが古いか（E2E-0009）、
// label はプロファイルが決める既定のセッションを読むもの（既定で決めるときで、--rm でなく端末から使い古くないときだけ呼ぶ）。
// 明示して使うのに --rm か端末なしならエラーにする（--rm を先に確かめる）。
func UseSession(f SessionFlag, noSession, rm, tty, stale bool, label func() bool) (bool, error) {
	use := f.Enabled
	if !f.Given && !noSession && !rm && tty && !stale && label() {
		return true, nil
	}
	if !use {
		return false, nil
	}
	if rm {
		return false, errors.New("--session と --rm は同時に指定できません")
	}
	if !tty {
		return false, errors.New("--session は端末から実行してください（ssh なら -t を付けてください）")
	}
	return true, nil
}

// --- セッションの名前（INV-0014・REQ-0006-05） ---

// NewSessionName はセッションの名前を決める。given は --session=<名前> の名前、cmd は -- より右のコマンド。
func NewSessionName(given string, cmd []string) SessionName {
	name := given
	if name == "" {
		name = "shell"
		if len(cmd) > 0 {
			name = strings.TrimRight(cmd[0], `/\`)
			name = name[strings.LastIndexAny(name, `/\`)+1:]
			if strings.HasSuffix(strings.ToLower(name), ".exe") {
				name = name[:len(name)-len(".exe")]
			}
		}
	}
	name = strings.NewReplacer(".", "-", ":", "-", " ", "-").Replace(name)
	if name == "" {
		name = "shell"
	}
	return SessionName(name)
}

// --- Linux コンテナ（tmux。INV-0016） ---

const sessionPrelude = `
if ! command -v tmux >/dev/null 2>&1; then
  echo "koya: このイメージには tmux がないため、セッション機能を使えません（プロファイルに tmux を入れてください）" >&2
  exit 127
fi
# 手元の端末の種類（TERM）の定義がコンテナにないと tmux が起動できないので、一般的なものに置き換える
if ! tput -T "$TERM" longname >/dev/null 2>&1; then export TERM=xterm-256color; fi
conf=
[ -f /etc/koya/tmux.conf ] && conf="-f /etc/koya/tmux.conf"
name=$1; shift
`

// SessionNewScript はセッションがあればつなぎ、無ければ作るスクリプト（REQ-0006-07）。
const SessionNewScript = sessionPrelude + `
if [ $# -eq 0 ]; then exec tmux $conf new-session -A -D -s "$name"; fi
exec tmux $conf new-session -A -D -s "$name" -- "$@"
`

// SessionAttachScript は既存のセッションにつなぐスクリプト（REQ-0006-13）。
const SessionAttachScript = sessionPrelude + `
if ! tmux has-session -t "=$name" 2>/dev/null; then
  echo "koya: セッション $name はありません" >&2
  exit 1
fi
exec tmux $conf attach-session -d -t "=$name"
`

// sessionListScript はセッションの一覧を出すスクリプト（REQ-0006-12）。
const sessionListScript = "command -v tmux >/dev/null 2>&1 && tmux ls -F '#{session_name}\t#{session_attached}' 2>/dev/null"

// --- Windows コンテナ（psmux。REQ-0006-08・REQ-0006-09） ---

const winTmuxConf = `C:\ProgramData\koya\tmux.conf`

// WinSessionPrelude は Windows の共通の前処理。
const WinSessionPrelude = `$exe = Get-Command psmux.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if (-not $exe) {
  [Console]::Error.WriteLine('koya: このコンテナには psmux がないため、セッション機能を使えません（koya rm -f --win で作り直すか、プロファイルを localhost/koya/base から作ってください）')
  exit 127
}
$exe = $exe.Source
$conf = @()
if (Test-Path -LiteralPath '` + winTmuxConf + `') { $conf = @('-f', '` + winTmuxConf + `') }
`

// WinSessionNewScript は Windows の新規の処理。
const WinSessionNewScript = `if ($cmd.Count -eq 0) {
  $cmd = @('pwsh.exe', '-NoLogo')
} else {
  $app = Get-Command -Name $cmd[0] -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
  if (-not ($app -and $app.Extension -eq '.exe')) {
    $q = foreach ($a in $cmd) { "'" + ($a -replace "['‘’‚‛]", '$0$0') + "'" }
    $inner = '& ' + ($q -join ' ') + '; exit $LASTEXITCODE'
    $cmd = @('pwsh.exe', '-NoLogo', '-NoProfile', '-EncodedCommand', [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($inner)))
  }
}
& $exe @conf new-session -A -D -s $name -- @cmd
exit $LASTEXITCODE
`

// WinSessionAttachScript は Windows のつなぐ処理。
const WinSessionAttachScript = `& $exe has-session -t "=$name" 2>$null
if ($LASTEXITCODE -ne 0) {
  [Console]::Error.WriteLine("koya: セッション $name はありません")
  exit 1
}
& $exe @conf attach-session -d -t "=$name"
exit $LASTEXITCODE
`

// WinSessionListScript は Windows の一覧のスクリプト。
const WinSessionListScript = `$exe = Get-Command psmux.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if ($exe) { & $exe.Source ls -F "#{session_name}` + "`t" + `#{session_attached}" 2>$null }
exit 0
`

// Pwsh は PowerShell のスクリプトを pwsh.exe -EncodedCommand で動かすコマンドにする（UTF-16LE を Base64）。
func Pwsh(script string) []string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return []string{"pwsh.exe", "-NoLogo", "-NoProfile", "-EncodedCommand", base64.StdEncoding.EncodeToString(b)}
}

// PsQuote は s を PowerShell の単一引用符の文字列にする（'・‘・’・‚・‛ は 2 つ重ねる）。
func PsQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\'', '\u2018', '\u2019', '\u201a', '\u201b':
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

func psArray(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = PsQuote(s)
	}
	return "@(" + strings.Join(q, ", ") + ")"
}

// SessionCommand はセッション name の中で cmd を動かす（あればつなぐ）コマンド（REQ-0006-06・REQ-0006-08）。
func SessionCommand(t ContainerTarget, name SessionName, cmd []string) []string {
	if t == WindowsTarget {
		return Pwsh(WinSessionPrelude + "$name = " + PsQuote(string(name)) + "\n$cmd = " + psArray(cmd) + "\n" + WinSessionNewScript)
	}
	return append([]string{"sh", "-c", SessionNewScript, "koya-session", string(name)}, cmd...)
}

// AttachCommand は既存のセッションにつなぐコマンド（REQ-0006-13）。
func AttachCommand(t ContainerTarget, name string) []string {
	if t == WindowsTarget {
		return Pwsh(WinSessionPrelude + "$name = " + PsQuote(name) + "\n" + WinSessionAttachScript)
	}
	return []string{"sh", "-c", SessionAttachScript, "koya-session", name}
}

// --- セッションの一覧（REQ-0006-12） ---

// Session はコンテナの中のセッション。
type Session struct {
	Name     string
	Attached bool
}

// SessionListArgs はセッションの一覧を求める exec の引数。
func SessionListArgs(t ContainerTarget, name ContainerName) []string {
	if t == WindowsTarget {
		return append([]string{"exec", string(name)}, Pwsh(WinSessionListScript)...)
	}
	return []string{"exec", string(name), "sh", "-c", sessionListScript}
}

// ParseSessions は一覧の exec の出力を読む（exec が失敗したときは呼ばずに 0 個とする）。
func ParseSessions(out string) []Session {
	var ss []Session
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		name, attached, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || name == "" {
			continue
		}
		ss = append(ss, Session{Name: name, Attached: attached != "0"})
	}
	return ss
}

// SessionsCell は koya ls の SESSIONS の値（REQ-0007-05）。
func SessionsCell(running bool, ss []Session) string {
	if !running {
		return "-"
	}
	var names []string
	for _, s := range ss {
		n := s.Name
		if s.Attached {
			n += "*"
		}
		names = append(names, n)
	}
	if len(names) == 0 {
		return "-"
	}
	return strings.Join(names, ",")
}

// AttachSession は koya attach でつなぐセッションの名前を決める（INV-0017・REQ-0006-12）。
// given は 2 つ目の位置引数（書かなければ空で、list を呼んで一覧から決める）。
func AttachSession(profile string, given *string, list func() []Session) (string, error) {
	if given != nil {
		return *given, nil
	}
	ss := list()
	switch len(ss) {
	case 0:
		return "", fmt.Errorf("%s のコンテナにセッションはありません", profile)
	case 1:
		return ss[0].Name, nil
	}
	var names []string
	for _, s := range ss {
		names = append(names, s.Name)
	}
	return "", fmt.Errorf("セッションが複数あります。名前を指定してください: %s", strings.Join(names, ", "))
}

// NoRunningContainerError は koya attach で起動中のコンテナが無いときのエラー。
func NoRunningContainerError(profile string) error {
	return fmt.Errorf("このディレクトリに起動中の %s のコンテナはありません（koya ls で確認できます）", profile)
}

// ErrAttachNotTerminal は koya attach を端末から使っていないときのエラー。
var ErrAttachNotTerminal = errors.New("koya attach は端末から実行してください（ssh なら -t を付けてください）")
