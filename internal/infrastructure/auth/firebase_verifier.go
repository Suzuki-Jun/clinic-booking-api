package auth

import (
	"context"
	"fmt"
	"os"
	"strings"

	domainauth "clinic-booking-api/internal/domain/auth"
	firebase "firebase.google.com/go/v4"
	firebaseauth "firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
)

var _ domainauth.TokenVerifier = (*FirebaseVerifier)(nil)

// IDTokenClient は Firebase Auth SDK の ID トークン検証機能を抽象化するインターフェース。
// 単体テスト時に外部通信なしでスタブを差し込めるように定義している。
type IDTokenClient interface {
	VerifyIDToken(ctx context.Context, idToken string) (*firebaseauth.Token, error)
}

// FirebaseVerifier は Firebase Authentication の ID トークンを検証する TokenVerifier 実装。
type FirebaseVerifier struct {
	client IDTokenClient
}

// NewFirebaseVerifier は指定した Firebase プロジェクト向けの FirebaseVerifier を生成する。
// FIREBASE_AUTH_EMULATOR_HOST が設定されている場合はエミュレータ接続用に認証オプションを省略する。
func NewFirebaseVerifier(ctx context.Context, projectID string) (*FirebaseVerifier, error) {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return nil, fmt.Errorf("FIREBASE_PROJECT_ID が指定されていません")
	}

	var opts []option.ClientOption
	if strings.TrimSpace(os.Getenv("FIREBASE_AUTH_EMULATOR_HOST")) != "" {
		opts = append(opts, option.WithoutAuthentication())
	}

	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: pid}, opts...)
	if err != nil {
		return nil, fmt.Errorf("Firebase アプリの初期化に失敗しました: %w", err)
	}

	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("Firebase Auth クライアントの初期化に失敗しました: %w", err)
	}

	return &FirebaseVerifier{client: client}, nil
}

// NewFirebaseVerifierWithClient は任意の IDTokenClient を注入して FirebaseVerifier を生成する。
func NewFirebaseVerifierWithClient(client IDTokenClient) (*FirebaseVerifier, error) {
	if client == nil {
		return nil, fmt.Errorf("IDTokenClient が nil です")
	}
	return &FirebaseVerifier{client: client}, nil
}

// Verify は Firebase ID トークンを検証し、クレームから domain/auth.Identity を構築して返す。
func (v *FirebaseVerifier) Verify(ctx context.Context, rawToken string) (domainauth.Identity, error) {
	tokenStr := strings.TrimSpace(rawToken)
	if tokenStr == "" {
		return domainauth.Identity{}, domainauth.ErrMissingToken
	}

	token, err := v.client.VerifyIDToken(ctx, tokenStr)
	if err != nil || token == nil {
		return domainauth.Identity{}, fmt.Errorf("%w: %v", domainauth.ErrInvalidToken, err)
	}

	email := stringClaim(token.Claims, "email")
	role := domainauth.ParseRole(stringClaim(token.Claims, "role"))

	return domainauth.NewIdentity(token.UID, email, role)
}

func stringClaim(claims map[string]any, key string) string {
	if claims == nil {
		return ""
	}
	v, ok := claims[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}
