package auth

import "context"

// TokenVerifier は外部認証基盤（Firebase Auth 等）が発行したトークンを検証し、
// 認証済みユーザー情報（Identity）を返すドメインインターフェース。
type TokenVerifier interface {
	Verify(ctx context.Context, rawToken string) (Identity, error)
}
