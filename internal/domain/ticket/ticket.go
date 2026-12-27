package ticket

import (
	"fmt"
	"time"

	domainsession "clinic-booking-api/internal/domain/session"
)

// Ticket は順番待ち受付を表す集約ルート（Entity）。
type Ticket struct {
	id        TicketID
	queueDate QueueDate
	session   domainsession.SessionType
	number    TicketNumber
	patientID PatientID
	status    Status
	createdAt time.Time
	updatedAt time.Time
}

// NewTicket は新しい順番待ちチケットを waiting 状態で生成する。
func NewTicket(
	id TicketID,
	queueDate QueueDate,
	session domainsession.SessionType,
	number TicketNumber,
	patientID PatientID,
	now time.Time,
) (*Ticket, error) {
	return buildTicket(id, queueDate, session, number, patientID, StatusWaiting, now, now)
}

// Reconstruct は永続化データから Ticket 集約を復元する。
func Reconstruct(
	id TicketID,
	queueDate QueueDate,
	session domainsession.SessionType,
	number TicketNumber,
	patientID PatientID,
	status Status,
	createdAt time.Time,
	updatedAt time.Time,
) (*Ticket, error) {
	return buildTicket(id, queueDate, session, number, patientID, status, createdAt, updatedAt)
}

func buildTicket(
	id TicketID,
	queueDate QueueDate,
	session domainsession.SessionType,
	number TicketNumber,
	patientID PatientID,
	status Status,
	createdAt time.Time,
	updatedAt time.Time,
) (*Ticket, error) {
	if id.IsZero() {
		return nil, ErrInvalidTicketID
	}
	if queueDate.IsZero() {
		return nil, ErrInvalidQueueDate
	}
	if !session.IsValid() {
		return nil, domainsession.ErrInvalidSessionType
	}
	if number.IsZero() {
		return nil, ErrInvalidTicketNumber
	}
	if patientID.IsZero() {
		return nil, ErrInvalidPatientID
	}
	if !status.IsValid() {
		return nil, ErrInvalidStatus
	}

	return &Ticket{
		id:        id,
		queueDate: queueDate,
		session:   session,
		number:    number,
		patientID: patientID,
		status:    status,
		createdAt: createdAt,
		updatedAt: updatedAt,
	}, nil
}

func (t *Ticket) ID() TicketID                       { return t.id }
func (t *Ticket) QueueDate() QueueDate               { return t.queueDate }
func (t *Ticket) Session() domainsession.SessionType { return t.session }
func (t *Ticket) Number() TicketNumber               { return t.number }
func (t *Ticket) PatientID() PatientID               { return t.patientID }
func (t *Ticket) Status() Status                     { return t.status }
func (t *Ticket) CreatedAt() time.Time               { return t.createdAt }
func (t *Ticket) UpdatedAt() time.Time               { return t.updatedAt }

// Call は待機中の患者を呼び出し中（called）へ遷移させる。
func (t *Ticket) Call(now time.Time) error {
	return t.TransitionTo(StatusCalled, now)
}

// Cancel は待機中のチケットをキャンセル済（canceled）へ遷移させる。
func (t *Ticket) Cancel(now time.Time) error {
	return t.TransitionTo(StatusCanceled, now)
}

// Complete は呼出中のチケットを診察完了（done）へ遷移させる。
func (t *Ticket) Complete(now time.Time) error {
	return t.TransitionTo(StatusDone, now)
}

// MarkNoShow は呼出中のチケットを不在（no_show）へ遷移させる。
func (t *Ticket) MarkNoShow(now time.Time) error {
	return t.TransitionTo(StatusNoShow, now)
}

// TransitionTo はドメインの状態遷移ルールに従ってステータスを変更する。
func (t *Ticket) TransitionTo(next Status, now time.Time) error {
	if !next.IsValid() {
		return fmt.Errorf("%w: %q", ErrInvalidStatus, next)
	}
	if !t.status.CanTransitionTo(next) {
		return fmt.Errorf("%w: %s から %s へは遷移できません", ErrInvalidStatusTransition, t.status, next)
	}
	t.status = next
	t.updatedAt = now
	return nil
}
