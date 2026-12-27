package session

import (
	"time"

	domainsession "clinic-booking-api/internal/domain/session"
)

// SessionOutput は診療区分の受付状態出力DTO。
type SessionOutput struct {
	QueueDate string
	Session   string
	Status    string
	OpenedAt  *time.Time
	ClosedAt  *time.Time
	UpdatedAt *time.Time
}

// SessionListOutput は指定日の診療区分一覧出力DTO。
type SessionListOutput struct {
	QueueDate string
	Sessions  []SessionOutput
}

func toSessionOutput(s *domainsession.ReceptionSession) SessionOutput {
	updatedAt := s.UpdatedAt()
	return SessionOutput{
		QueueDate: s.QueueDate().String(),
		Session:   s.SessionType().String(),
		Status:    s.Status().String(),
		OpenedAt:  s.OpenedAt(),
		ClosedAt:  s.ClosedAt(),
		UpdatedAt: &updatedAt,
	}
}
