package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// HostAccount は OS から得た今のユーザー（Go の os/user.Current の値）。
type HostAccount struct {
	Username string
	Uid      string
	Gid      string
	HomeDir  string
}

// UserLookupError は今のユーザーを得られないときのエラー（REQ-0004-09）。
func UserLookupError(err error) error {
	return fmt.Errorf("ユーザー情報を取得できません: %w", err)
}

// LinuxContainerUser は、ホストのユーザーから Linux コンテナの中のユーザーを決める（FLOW-0002 の E2E-0005・E2E-0006）。goos は koya が動く OS。
func LinuxContainerUser(goos string, a HostAccount) (ContainerUser, error) {
	if goos == "windows" {
		return UserFromWindowsName(a.Username), nil
	}
	uid, err1 := strconv.Atoi(a.Uid)
	gid, err2 := strconv.Atoi(a.Gid)
	if err1 != nil || err2 != nil {
		return ContainerUser{}, fmt.Errorf("UID/GID が数値ではありません: %s/%s", a.Uid, a.Gid)
	}
	home := a.HomeDir
	if home == "" || home == "/" {
		home = "/home/" + a.Username
	}
	return ContainerUser{Name: a.Username, UID: uid, GID: gid, Home: home}, nil
}

// UserFromWindowsName は Windows のユーザー名から Linux コンテナの中のユーザーを作る（E2E-0006）。
func UserFromWindowsName(username string) ContainerUser {
	if i := strings.LastIndex(username, `\`); i >= 0 {
		username = username[i+1:]
	}
	var b strings.Builder
	for _, r := range strings.ToLower(username) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	name := b.String()
	if strings.Trim(name, "_-.") == "" {
		name = "user"
	}
	if !(name[0] >= 'a' && name[0] <= 'z' || name[0] == '_') {
		name = "u" + name
	}
	if len(name) > 32 {
		name = name[:32]
	}
	return ContainerUser{Name: name, UID: 1000, GID: 1000, Home: "/home/" + name}
}

// winReserved は C:\Users に元からある名前（小文字）。
var winReserved = []string{"administrator", "containeradministrator", "containeruser", "public", "default", "default user", "all users"}

// WindowsContainerUser は Windows コンテナ用のユーザー（名前とホーム）を決める（E2E-0007・REQ-0011-17）。
func WindowsContainerUser(username string) ContainerUser {
	if i := strings.LastIndex(username, `\`); i >= 0 {
		username = username[i+1:]
	}
	name := strings.Trim(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 0x20 {
			return '_'
		}
		return r
	}, username), " .")
	if name == "" {
		name = "user"
	}
	for _, r := range winReserved {
		if strings.EqualFold(name, r) {
			name = "koya-" + name
			break
		}
	}
	return ContainerUser{Name: name, Home: `C:\Users\` + name}
}
