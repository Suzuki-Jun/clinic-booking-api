package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	domainauth "clinic-booking-api/internal/domain/auth"
	presentationhttp "clinic-booking-api/internal/presentation/http"
	"github.com/gin-gonic/gin"
)

type stubTokenVerifier struct {
	verifyFn func(ctx context.Context, rawToken string) (domainauth.Identity, error)
}

func (s *stubTokenVerifier) Verify(ctx context.Context, rawToken string) (domainauth.Identity, error) {
	return s.verifyFn(ctx, rawToken)
}

func newAdminStubVerifier() domainauth.TokenVerifier {
	return &stubTokenVerifier{
		verifyFn: func(_ context.Context, _ string) (domainauth.Identity, error) {
			return domainauth.NewIdentity("admin-uid", "admin@clinic.example.com", domainauth.RoleAdmin)
		},
	}
}

func TestRequireAdmin(t *testing.T) {
	newProtectedRouter := func(verifier domainauth.TokenVerifier, called *bool, gotIdentity *domainauth.Identity) *gin.Engine {
		r := gin.New()
		r.GET("/protected", presentationhttp.RequireAdmin(verifier), func(c *gin.Context) {
			*called = true
			if id, ok := presentationhttp.IdentityFromContext(c); ok {
				*gotIdentity = id
			}
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		return r
	}

	t.Run("Authorizationヘッダーが無いまたはBearer形式でない場合は401を返す", func(t *testing.T) {
		headers := []struct {
			name  string
			value string
		}{
			{"ヘッダー未指定", ""},
			{"Basicスキーム", "Basic dXNlcjpwYXNz"},
			{"Bearerの後にトークン無し", "Bearer   "},
			{"スキーム無し", "raw-token-only"},
		}

		for _, tc := range headers {
			t.Run(tc.name, func(t *testing.T) {
				called := false
				var gotID domainauth.Identity
				r := newProtectedRouter(newAdminStubVerifier(), &called, &gotID)

				req := httptest.NewRequest(http.MethodGet, "/protected", nil)
				if tc.value != "" {
					req.Header.Set("Authorization", tc.value)
				}
				rec := httptest.NewRecorder()
				r.ServeHTTP(rec, req)

				if rec.Code != http.StatusUnauthorized {
					t.Errorf("got status %d, want 401", rec.Code)
				}
				if called {
					t.Error("未認証リクエストで後続ハンドラーが実行された")
				}
			})
		}
	})

	t.Run("無効トークンは401を返し内部エラー詳細を漏らさない", func(t *testing.T) {
		called := false
		var gotID domainauth.Identity
		verifier := &stubTokenVerifier{
			verifyFn: func(_ context.Context, _ string) (domainauth.Identity, error) {
				return domainauth.Identity{}, errors.Join(domainauth.ErrInvalidToken, errors.New("secret sdk detail"))
			},
		}
		r := newProtectedRouter(verifier, &called, &gotID)

		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer bad-token")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("got status %d, want 401", rec.Code)
		}
		if called {
			t.Error("無効トークンで後続ハンドラーが実行された")
		}
		if bytes.Contains(rec.Body.Bytes(), []byte("secret sdk detail")) {
			t.Error("401レスポンスに内部エラー詳細が漏れている")
		}
	})

	t.Run("非管理者ロールは403とFORBIDDENを返す", func(t *testing.T) {
		called := false
		var gotID domainauth.Identity
		verifier := &stubTokenVerifier{
			verifyFn: func(_ context.Context, _ string) (domainauth.Identity, error) {
				return domainauth.NewIdentity("user-uid", "user@example.com", domainauth.RoleNone)
			},
		}
		r := newProtectedRouter(verifier, &called, &gotID)

		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer non-admin-token")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("got status %d, want 403", rec.Code)
		}
		if called {
			t.Error("非管理者リクエストで後続ハンドラーが実行された")
		}
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body.Error.Code != "FORBIDDEN" {
			t.Errorf("got code %q, want FORBIDDEN", body.Error.Code)
		}
	})

	t.Run("管理者トークンは後続ハンドラーへ進みIdentityを取得できる", func(t *testing.T) {
		called := false
		var gotID domainauth.Identity
		var receivedToken string
		verifier := &stubTokenVerifier{
			verifyFn: func(_ context.Context, rawToken string) (domainauth.Identity, error) {
				receivedToken = rawToken
				return domainauth.NewIdentity("admin-uid-1", "admin@clinic.example.com", domainauth.RoleAdmin)
			},
		}
		r := newProtectedRouter(verifier, &called, &gotID)

		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "bearer valid-admin-token")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("got status %d, want 200", rec.Code)
		}
		if !called {
			t.Error("後続ハンドラーが呼ばれていない")
		}
		if receivedToken != "valid-admin-token" {
			t.Errorf("got token %q, want %q", receivedToken, "valid-admin-token")
		}
		if gotID.UserID() != "admin-uid-1" || !gotID.IsAdmin() {
			t.Errorf("コンテキストから取得したIdentityが想定外: %+v", gotID)
		}
	})

	t.Run("verifierがnilや想定外エラーのときはフェイルクローズで500を返す", func(t *testing.T) {
		called := false
		var gotID domainauth.Identity
		rNil := newProtectedRouter(nil, &called, &gotID)
		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer any")
		rec := httptest.NewRecorder()
		rNil.ServeHTTP(rec, req)
		if rec.Code != http.StatusInternalServerError || called {
			t.Errorf("nil verifier: status=%d called=%v, want 500/false", rec.Code, called)
		}

		rErr := newProtectedRouter(&stubTokenVerifier{
			verifyFn: func(_ context.Context, _ string) (domainauth.Identity, error) {
				return domainauth.Identity{}, errors.New("upstream timeout")
			},
		}, &called, &gotID)
		recErr := httptest.NewRecorder()
		rErr.ServeHTTP(recErr, req)
		if recErr.Code != http.StatusInternalServerError || called {
			t.Errorf("unexpected err: status=%d called=%v, want 500/false", recErr.Code, called)
		}
	})
}
