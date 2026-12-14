package auth

import (
	"fmt"
	"strings"
)

// Role は認証済みユーザーのロールを表す値オブジェクト。
type Role string

const (
	RoleAdmin Role = "admin"
	RoleNone  Role = ""
)

// ParseRole は文字列を正規化して Role に変換する。
func ParseRole(raw string) Role {
	return Role(strings.ToLower(strings.TrimSpace(raw)))
}

func (r Role) String() string {
	return string(r)
}

// IsAdmin は管理者権限を持つロールかを返す。
func (r Role) IsAdmin() bool {
	return r == RoleAdmin
}

// Identity はトークン検証後に得られる認証済みユーザー情報を表す値オブジェクト。
type Identity struct {
	userID string
	email  string
	role   Role
}

// NewIdentity は必須項目を検証して Identity を生成する。
func NewIdentity(userID, email string, role Role) (Identity, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return Identity{}, fmt.Errorf("%w: ユーザーIDが空です", ErrInvalidIdentity)
	}
	return Identity{
		userID: uid,
		email:  strings.TrimSpace(email),
		role:   ParseRole(role.String()),
	}, nil
}

func (i Identity) UserID() string { return i.userID }
func (i Identity) Email() string  { return i.email }
func (i Identity) Role() Role     { return i.role }

// IsAdmin はこのユーザーが管理者権限を持つかを返す。
func (i Identity) IsAdmin() bool {
	return i.role.IsAdmin()
}
