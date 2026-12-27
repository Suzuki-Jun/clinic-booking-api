package session

import "errors"

var (
	ErrInvalidSessionType        = errors.New("診療区分は morning または afternoon を指定してください")
	ErrInvalidReceptionStatus    = errors.New("受付ステータスが不正です")
	ErrSessionNotFound           = errors.New("診療区分が見つかりません")
	ErrNoOpenSession             = errors.New("現在受付中の診療区分はありません")
	ErrReceptionClosed           = errors.New("現在受付は終了しています")
	ErrSessionAlreadyOpen        = errors.New("指定された診療区分は既に受付中です")
	ErrSessionAlreadyClosed      = errors.New("指定された診療区分は既に受付終了しています")
	ErrAnotherSessionAlreadyOpen = errors.New("別の診療区分が既に受付中です。先に受付を終了してください")
)
