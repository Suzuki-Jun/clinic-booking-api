package ticket

import (
	"time"

	domainticket "clinic-booking-api/internal/domain/ticket"
)

// RegisterInput は順番待ち受付ユースケースの入力DTO。
type RegisterInput struct {
	PatientID string
	Session   string // 任意: 省略時は現在 open 中の診療区分を自動選択
}

// ListAdminInput は管理者向け受付一覧取得ユースケースの入力DTO。
type ListAdminInput struct {
	Date    string
	Session string
	Status  string
}

// CallNextInput は管理者向け呼び出しユースケースの入力DTO。
type CallNextInput struct {
	Session string // 任意: 省略時は現在 open 中（なければ直近更新）の診療区分を対象
}

// UpdateStatusInput は管理者向けステータス更新ユースケースの入力DTO。
type UpdateStatusInput struct {
	TicketID string
	Status   string
}

// TicketOutput はチケットの基本出力DTO。
type TicketOutput struct {
	ID           string
	QueueDate    string
	Session      string
	TicketNumber int
	PatientID    string
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// TicketDetailOutput は待ち人数を含むチケット詳細出力DTO。
type TicketDetailOutput struct {
	TicketOutput
	AheadCount int
}

// QueueStatusOutput は当日の待ち状況サマリー出力DTO。
type QueueStatusOutput struct {
	QueueDate       string
	Session         *string
	ReceptionStatus string
	WaitingCount    int
	CurrentNumber   *int
	CallingNumbers  []int
}

// AdminTicketListOutput は管理者向け受付一覧出力DTO。
type AdminTicketListOutput struct {
	QueueDate string
	Session   *string
	Tickets   []TicketOutput
}

func toTicketOutput(t *domainticket.Ticket) TicketOutput {
	return TicketOutput{
		ID:           t.ID().String(),
		QueueDate:    t.QueueDate().String(),
		Session:      t.Session().String(),
		TicketNumber: t.Number().Int(),
		PatientID:    t.PatientID().String(),
		Status:       t.Status().String(),
		CreatedAt:    t.CreatedAt(),
		UpdatedAt:    t.UpdatedAt(),
	}
}
