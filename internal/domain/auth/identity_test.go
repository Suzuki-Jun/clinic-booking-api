package auth_test

import (
	"errors"
	"testing"

	"clinic-booking-api/internal/domain/auth"
)

func TestRole_IsAdmin(t *testing.T) {
	t.Run("adminロールは管理者として判定される", func(t *testing.T) {
		for _, raw := range []string{"admin", "ADMIN", "  Admin  "} {
			role := auth.ParseRole(raw)
			if !role.IsAdmin() {
				t.Errorf("ParseRole(%q).IsAdmin() = false, want true", raw)
			}
		}
	})

	t.Run("admin以外のロールは管理者として判定されない", func(t *testing.T) {
		for _, raw := range []string{"", "   ", "staff", "patient", "administrator"} {
			role := auth.ParseRole(raw)
			if role.IsAdmin() {
				t.Errorf("ParseRole(%q).IsAdmin() = true, want false", raw)
			}
		}
	})
}

func TestNewIdentity(t *testing.T) {
	t.Run("管理者ロール付きのユーザー情報を生成できる", func(t *testing.T) {
		id, err := auth.NewIdentity("  uid-123  ", "  admin@clinic.example.com  ", auth.ParseRole("ADMIN"))
		if err != nil {
			t.Fatalf("NewIdentityに失敗: %v", err)
		}
		if id.UserID() != "uid-123" {
			t.Errorf("got UserID %q, want %q", id.UserID(), "uid-123")
		}
		if id.Email() != "admin@clinic.example.com" {
			t.Errorf("got Email %q, want %q", id.Email(), "admin@clinic.example.com")
		}
		if !id.IsAdmin() || id.Role() != auth.RoleAdmin {
			t.Errorf("got Role %q (IsAdmin=%v), want admin", id.Role(), id.IsAdmin())
		}
	})

	t.Run("ロールが空でもユーザーIDがあれば生成でき管理者ではないと判定される", func(t *testing.T) {
		id, err := auth.NewIdentity("uid-456", "", auth.RoleNone)
		if err != nil {
			t.Fatalf("NewIdentityに失敗: %v", err)
		}
		if id.IsAdmin() {
			t.Error("ロール未設定ユーザーは IsAdmin() = false であるべき")
		}
	})

	t.Run("ユーザーIDが空の場合はErrInvalidIdentityを返す", func(t *testing.T) {
		for _, raw := range []string{"", "   "} {
			_, err := auth.NewIdentity(raw, "admin@clinic.example.com", auth.RoleAdmin)
			if !errors.Is(err, auth.ErrInvalidIdentity) {
				t.Errorf("NewIdentity(%q): got err %v, want ErrInvalidIdentity", raw, err)
			}
		}
	})
}
