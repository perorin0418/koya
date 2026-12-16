package domain

import (
	"errors"
	"fmt"
	"net"
	"strings"
)

// --- 作成時の表示（REQ-0004-17） ---

// UncMount は、共有フォルダーとしてつなぐもの 1 つ（作業ディレクトリか -v）と、決めた資格情報。
type UncMount struct {
	UNC
	Index    int    // -v の番号（1 から。作業ディレクトリは 0）
	Target   string // マウント先（作業ディレクトリはコンテナの中のパス）
	Options  string // -v のマウントのオプション
	Addr     string // サーバーの IP アドレス
	User     string
	Domain   string
	Password string
}

// CreationLines は、常駐の隔離環境を作り始める前に出す行（各行の末尾の改行は含まない）。
func CreationLines(name ContainerName, home, userHome, pkgCache string, wd *UncMount, vols []*UncMount) []string {
	lines := []string{fmt.Sprintf("koya: コンテナ %s を作成します", name)}
	if home != "" {
		lines = append(lines, fmt.Sprintf("koya: 永続ホーム %s を %s にマウントします", home, userHome))
	}
	if pkgCache != "" {
		lines = append(lines, fmt.Sprintf("koya: パッケージのキャッシュ %s を %s にマウントします", pkgCache, PkgCacheMount))
	}
	if wd != nil {
		lines = append(lines, fmt.Sprintf("koya: ネットワーク上のパスを CIFS（%s）でつなぎ、%s にマウントします。", wd.Addr, wd.Target),
			fmt.Sprintf("      パスワードはボリューム %s-unc の設定に残ります（koya rm で消えます）", name))
	}
	for _, m := range vols {
		if m == nil {
			continue
		}
		lines = append(lines, fmt.Sprintf("koya: ネットワーク上のパス \\\\%s\\%s を CIFS（%s）でつなぎ、%s にマウントします。", m.Server, m.Share, m.Addr, m.Target),
			fmt.Sprintf("      パスワードはボリューム %s-unc-%d の設定に残ります（koya rm で消えます）", name, m.Index))
	}
	return lines
}

// --- 既存のコンテナ（INV-0019・REQ-0004-28・REQ-0004-29・REQ-0004-31） ---

// OptionsDiffer は、作成時の設定の違いの警告を出すかを決める（INV-0019 の (1)〜(3)）。
func OptionsDiffer(optsGiven bool, current CreationOptions, created string) bool {
	return (optsGiven && created != current.Key()) || HomeOf(created) != current.Home || GPUOf(created) != current.GPU
}

// OptionsWarning は作成時の設定の違いの警告（2 行。末尾の改行は含まない）。
func OptionsWarning(created, profile string) string {
	if created == "" {
		created = "オプションなし"
	}
	return fmt.Sprintf("koya: 警告: 既存のコンテナは別のオプションで作られているため、今回のオプションは効きません（作成時: %s）。\n"+
		"      反映するには koya rm -f %s で削除してから作り直してください。", created, profile)
}

// IsStale は、既存のコンテナが古いか（目印 koya.hash が空でなく、今の内容のハッシュと違う。E2E-0009）を返す。
func IsStale(exists bool, created, current ContentHash) bool {
	return exists && created != "" && created != current
}

// StaleNotice はイメージの更新の知らせ（末尾の改行は含まない）。
func StaleNotice(profile string) string {
	return fmt.Sprintf("koya: イメージが更新されています。反映するには koya rm -f %s で削除してから作り直してください。", profile)
}

// StartError は既存のコンテナの start に失敗したときのエラー（REQ-0004-31）。
func StartError(err error, wd WorkDir, win bool, created, profile string) error {
	if _, ok := ParseUNC(string(wd)); ok || (!win && strings.Contains(created, `v=\\`)) {
		return fmt.Errorf("%w\nネットワーク上のパスにつなげない可能性があります（パスワードを変えた場合など）。"+
			"koya rm -f %s で削除してから作り直してください", err, profile)
	}
	return err
}

// --- DooD（POL-0007・REQ-0009-02・REQ-0009-13） ---

// DoodLines は、ソケットを検出したときに出す行。
func DoodLines(d DoodResult) []string {
	lines := []string{fmt.Sprintf("koya: ホストの %s（%s）をコンテナ内から使えるようにします（%s）", d.Kind, d.Socket, d.Target)}
	if d.Warning != "" {
		lines = append(lines, "koya: 警告: "+d.Warning)
	}
	return lines
}

// DoodHint は、作った後に要るコマンドが無いときの案内（無ければ空）。種類で文を選ぶ。
func DoodHint(d DoodResult) string {
	if !d.Checked || d.HasCommand {
		return ""
	}
	if d.Kind == "nerdctl" {
		return "koya: コンテナ内の nerdctl で -p（ポートの公開）を使うには iptables が要ります。sudo dnf install -y iptables-nft などで入れてください" +
			"（プロファイルの Dockerfile に書いておくと、作り直しても残ります）"
	}
	return "koya: コンテナに docker・podman のコマンドがありません。sudo dnf install -y " + d.Package +
		" などで入れてください（プロファイルの Dockerfile に書いておくと、作り直しても残ります）"
}

// NerdctlSetupWarning は nerdctl のスクリプトを置けなかったときの警告の行。
func NerdctlSetupWarning(err error) string { return "koya: 警告: " + err.Error() }

// --- 共有フォルダーの資格情報（POL-0008・REQ-0010-04〜06） ---

// UncAccount は環境変数からユーザーとドメインを決める（ドメインが COMPUTERNAME と同じならローカルのアカウント）。
func UncAccount(getenv func(string) string) (user, domain string, err error) {
	user, domain = getenv("USERNAME"), getenv("USERDOMAIN")
	if strings.EqualFold(domain, getenv("COMPUTERNAME")) {
		domain = ""
	}
	if user == "" {
		return "", "", errors.New("ユーザー名が分かりません（環境変数 USERNAME がありません）")
	}
	return user, domain, nil
}

// ResolveIPv4 はサーバーの IP アドレスを決める（REQ-0010-05）。lookup は Windows の名前解決（net.LookupIP）。
func ResolveIPv4(host string, lookup func(string) ([]net.IP, error)) (string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), nil
	}
	ips, err := lookup(host)
	if err != nil {
		return "", fmt.Errorf("サーバー %s の IP アドレスが分かりません: %w", host, err)
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4.String(), nil
		}
	}
	return "", fmt.Errorf("サーバー %s の IPv4 アドレスが分かりません", host)
}

// ErrPasswordNeedsTerminal は標準入力が端末でないときのエラー。
var ErrPasswordNeedsTerminal = errors.New("ネットワーク上のパスでは、コンテナを作るときにパスワードをたずねます。端末から実行してください")

// ErrEmptyPassword はパスワードが空のときのエラー。
var ErrEmptyPassword = errors.New("パスワードが空です")

// PasswordReadError はパスワードを読めないときのエラー。
func PasswordReadError(err error) error {
	return fmt.Errorf("パスワードを読めません: %w", err)
}

// PasswordPrompt はパスワードの問い（末尾は「: 」で改行しない）。ms は作業ディレクトリ、-v の順（nil は飛ばす）。
func PasswordPrompt(ms []*UncMount, user, domain string) string {
	var shares []string
	for _, m := range ms {
		if m == nil {
			continue
		}
		s := m.ShareLabel()
		dup := false
		for _, x := range shares {
			if x == s {
				dup = true
			}
		}
		if !dup {
			shares = append(shares, s)
		}
	}
	who := user
	if domain != "" {
		who = domain + `\` + user
	}
	return fmt.Sprintf("koya: %s につなぐ %s のパスワード: ", strings.Join(shares, "・"), who)
}
