package auth_test

import (
	"context"
	"errors"
	"testing"

	domainauth "clinic-booking-api/internal/domain/auth"
	infraauth "clinic-booking-api/internal/infrastructure/auth"
	firebaseauth "firebase.google.com/go/v4/auth"
)

type stubIDTokenClient struct {
	verifyFn func(ctx context.Context, idToken string) (*firebaseauth.Token, error)
}

func (s *stubIDTokenClient) VerifyIDToken(ctx context.Context, idToken string) (*firebaseauth.Token, error) {
	return s.verifyFn(ctx, idToken)
}

func TestFirebaseVerifier_Verify(t *testing.T) {
	t.Run("有効なadminクレーム付きトークンから管理者Identityを生成できる", func(t *testing.T) {
		client := &stubIDTokenClient{
			verifyFn: func(_ context.Context, idToken string) (*firebaseauth.Token, error) {
				if idToken != "valid-admin-token" {
					t.Errorf("got idToken %q, want %q", idToken, "valid-admin-token")
				}
				return &firebaseauth.Token{
					UID: "staff-uid-001",
					Claims: map[string]any{
						"email": "staff@clinic.example.com",
						"role":  "admin",
					},
				}, nil
			},
		}
		verifier, err := infraauth.NewFirebaseVerifierWithClient(client)
		if err != nil {
			t.Fatalf("NewFirebaseVerifierWithClientに失敗: %v", err)
		}

		identity, err := verifier.Verify(context.Background(), "  valid-admin-token  ")
		if err != nil {
			t.Fatalf("Verifyに失敗: %v", err)
		}
		if identity.UserID() != "staff-uid-001" {
			t.Errorf("got UserID %q, want %q", identity.UserID(), "staff-uid-001")
		}
		if identity.Email() != "staff@clinic.example.com" {
			t.Errorf("got Email %q, want %q", identity.Email(), "staff@clinic.example.com")
		}
		if !identity.IsAdmin() {
			t.Error("role=admin のトークンは IsAdmin() == true であるべき")
		}
	})

	t.Run("roleクレームが未設定・nil・文字列以外でも安全に変換できる", func(t *testing.T) {
		cases := []struct {
			name   string
			claims map[string]any
		}{
			{"role未設定", map[string]any{"email": "user@example.com"}},
			{"roleが数値型", map[string]any{"role": 123}},
			{"Claimsがnil", nil},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				client := &stubIDTokenClient{
					verifyFn: func(_ context.Context, _ string) (*firebaseauth.Token, error) {
						return &firebaseauth.Token{
							UID:    "user-uid-001",
							Claims: tc.claims,
						}, nil
					},
				}
				verifier, err := infraauth.NewFirebaseVerifierWithClient(client)
				if err != nil {
					t.Fatalf("NewFirebaseVerifierWithClientに失敗: %v", err)
				}

				identity, err := verifier.Verify(context.Background(), "some-token")
				if err != nil {
					t.Fatalf("Verifyに失敗: %v", err)
				}
				if identity.IsAdmin() {
					t.Errorf("%s なのに IsAdmin() == true になった", tc.name)
				}
			})
		}
	})

	t.Run("空トークンはErrMissingTokenを返す", func(t *testing.T) {
		called := false
		client := &stubIDTokenClient{
			verifyFn: func(_ context.Context, _ string) (*firebaseauth.Token, error) {
				called = true
				return nil, nil
			},
		}
		verifier, err := infraauth.NewFirebaseVerifierWithClient(client)
		if err != nil {
			t.Fatalf("NewFirebaseVerifierWithClientに失敗: %v", err)
		}

		_, err = verifier.Verify(context.Background(), "   ")
		if !errors.Is(err, domainauth.ErrMissingToken) {
			t.Errorf("got err %v, want ErrMissingToken", err)
		}
		if called {
			t.Error("空トークン時はSDKのVerifyIDTokenを呼ばない想定")
		}
	})

	t.Run("SDKの検証エラーはErrInvalidTokenでラップして返す", func(t *testing.T) {
		client := &stubIDTokenClient{
			verifyFn: func(_ context.Context, _ string) (*firebaseauth.Token, error) {
				return nil, errors.New("token has expired")
			},
		}
		verifier, err := infraauth.NewFirebaseVerifierWithClient(client)
		if err != nil {
			t.Fatalf("NewFirebaseVerifierWithClientに失敗: %v", err)
		}

		_, err = verifier.Verify(context.Background(), "expired-token")
		if !errors.Is(err, domainauth.ErrInvalidToken) {
			t.Errorf("got err %v, want ErrInvalidToken", err)
		}
	})
}

func TestNewFirebaseVerifier_EmulatorMode(t *testing.T) {
	t.Run("プロジェクトIDが空ならエラーを返す", func(t *testing.T) {
		if _, err := infraauth.NewFirebaseVerifier(context.Background(), "   "); err == nil {
			t.Fatal("空のprojectIDではエラーを返す想定")
		}
	})

	t.Run("エミュレータ設定時はGCP認証情報なしでも初期化できる", func(t *testing.T) {
		t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "localhost:9099")

		verifier, err := infraauth.NewFirebaseVerifier(context.Background(), "demo-clinic-booking")
		if err != nil {
			t.Fatalf("エミュレータモードの初期化に失敗: %v", err)
		}
		if verifier == nil {
			t.Fatal("verifier が nil です")
		}
	})
}
