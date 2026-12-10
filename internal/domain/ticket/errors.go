package ticket

import "errors"

var (
	ErrInvalidTicketID         = errors.New("チケットIDの形式が不正です")
	ErrInvalidQueueDate        = errors.New("受付日の形式が不正です")
	ErrInvalidTicketNumber     = errors.New("整理番号は1以上である必要があります")
	ErrInvalidPatientID        = errors.New("診察券番号の形式が不正です")
	ErrInvalidStatus           = errors.New("チケットのステータスが不正です")
	ErrInvalidStatusTransition = errors.New("チケットのステータス遷移が許可されていません")
	ErrTicketNotFound          = errors.New("チケットが見つかりません")
	ErrNoWaitingTickets        = errors.New("待機中の患者はいません")
	ErrDuplicateActiveTicket   = errors.New("本日は既に受付済みです")
)
