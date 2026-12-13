package auth

import "errors"

var (
	ErrMissingToken    = errors.New("認証トークンが指定されていません")
	ErrInvalidToken    = errors.New("認証トークンが無効または期限切れです")
	ErrForbidden       = errors.New("この操作を実行する権限がありません")
	ErrInvalidIdentity = errors.New("認証ユーザー情報が不正です")
)
