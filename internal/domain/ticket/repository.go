package ticket

import (
	"context"

	domainsession "clinic-booking-api/internal/domain/session"
)

// QueueStatus は指定日・診療区分の待ち行列サマリーを表す。
type QueueStatus struct {
	QueueDate      QueueDate
	Session        domainsession.SessionType
	WaitingCount   int
	CurrentNumber  *TicketNumber
	CallingNumbers []TicketNumber
}

// ListFilter は受付一覧取得時の絞り込み条件を表す。
type ListFilter struct {
	QueueDate QueueDate
	Session   *domainsession.SessionType
	Status    *Status
}

// Repository は Ticket 集約の永続化・検索を抽象化するドメインリポジトリ。
// 具体的な実装は infrastructure 層が担う。
type Repository interface {
	// ExistsActiveByPatientID は指定日・診療区分に同じ patient_id でアクティブ（waiting / called）な
	// チケットが存在するかを返す。
	ExistsActiveByPatientID(ctx context.Context, date QueueDate, session domainsession.SessionType, patientID PatientID) (bool, error)

	// NextTicketNumber は指定日・診療区分の整理番号を原子的に採番して返す。
	NextTicketNumber(ctx context.Context, date QueueDate, session domainsession.SessionType) (TicketNumber, error)

	// Save は新しい Ticket を永続化する。
	// 同時リクエスト等でアクティブな重複受付が発生した場合は ErrDuplicateActiveTicket を返す。
	Save(ctx context.Context, t *Ticket) error

	// Update は既存 Ticket の変更（ステータス・更新日時）を永続化する。
	Update(ctx context.Context, t *Ticket) error

	// FindByID は指定IDの Ticket を取得する。存在しない場合は ErrTicketNotFound を返す。
	FindByID(ctx context.Context, id TicketID) (*Ticket, error)

	// FindByIDForUpdate は更新用ロック付きで指定IDの Ticket を取得する。
	FindByIDForUpdate(ctx context.Context, id TicketID) (*Ticket, error)

	// FindNextWaitingForUpdate は指定日・診療区分で最も番号の若い waiting チケットをロック付きで1件取得する。
	// 該当がない場合は ErrNoWaitingTickets を返す。
	FindNextWaitingForUpdate(ctx context.Context, date QueueDate, session domainsession.SessionType) (*Ticket, error)

	// CountAhead は同じ受付日・診療区分で number より前に待機中（waiting）の件数を返す。
	CountAhead(ctx context.Context, date QueueDate, session domainsession.SessionType, number TicketNumber) (int, error)

	// List は条件に一致する Ticket を診療区分（午前→午後）・整理番号の昇順で返す。
	List(ctx context.Context, filter ListFilter) ([]*Ticket, error)

	// GetQueueStatus は指定日・診療区分の待ち人数・呼び出し中番号を取得する。
	GetQueueStatus(ctx context.Context, date QueueDate, session domainsession.SessionType) (QueueStatus, error)
}
