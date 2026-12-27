package ticket

import (
	"errors"

	"clinic-booking-api/internal/domain"
)

var (
	ErrInvalidTicketID         = errors.New("チケットIDの形式が不正です")
	ErrInvalidQueueDate        = domain.ErrInvalidQueueDate
	ErrInvalidTicketNumber     = errors.New("整理番号は1以上である必要があります")
	ErrInvalidPatientID        = errors.New("診察券番号の形式が不正です")
	ErrInvalidStatus           = errors.New("チケットのステータスが不正です")
	ErrInvalidStatusTransition = errors.New("チケットのステータス遷移が許可されていません")
	ErrTicketNotFound          = errors.New("チケットが見つかりません")
	ErrNoWaitingTickets        = errors.New("待機中の患者はいません")
	ErrDuplicateActiveTicket   = errors.New("この診療区分では既に受付済みです")
)
