package session

import (
	"fmt"
	"strings"
	"time"

	"clinic-booking-api/internal/domain"
)

// SessionType は診療区分（午前診・午後診）を表す値オブジェクト。
type SessionType string

const (
	SessionMorning   SessionType = "morning"
	SessionAfternoon SessionType = "afternoon"
)

// AllSessionTypes は1日の全診療区分を表示順（午前→午後）で返す。
func AllSessionTypes() []SessionType {
	return []SessionType{SessionMorning, SessionAfternoon}
}

// ParseSessionType は文字列を検証して SessionType を返す。
func ParseSessionType(raw string) (SessionType, error) {
	s := SessionType(strings.TrimSpace(raw))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: %q", ErrInvalidSessionType, raw)
	}
	return s, nil
}

func (s SessionType) String() string {
	return string(s)
}

func (s SessionType) IsValid() bool {
	return s == SessionMorning || s == SessionAfternoon
}

// ReceptionStatus は受付の開閉状態を表す値オブジェクト。
type ReceptionStatus string

const (
	StatusOpen   ReceptionStatus = "open"
	StatusClosed ReceptionStatus = "closed"
)

// ParseReceptionStatus は文字列を検証して ReceptionStatus を返す。
func ParseReceptionStatus(raw string) (ReceptionStatus, error) {
	s := ReceptionStatus(strings.TrimSpace(raw))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: %q", ErrInvalidReceptionStatus, raw)
	}
	return s, nil
}

func (s ReceptionStatus) String() string {
	return string(s)
}

func (s ReceptionStatus) IsValid() bool {
	return s == StatusOpen || s == StatusClosed
}

// ReceptionSession は特定の日付・診療区分の受付状態を表す集約ルート。
type ReceptionSession struct {
	queueDate   domain.QueueDate
	sessionType SessionType
	status      ReceptionStatus
	openedAt    *time.Time
	closedAt    *time.Time
	updatedAt   time.Time
}

// NewClosed は受付終了状態（デフォルト）の ReceptionSession を生成する。
func NewClosed(queueDate domain.QueueDate, sessionType SessionType, now time.Time) (*ReceptionSession, error) {
	return buildSession(queueDate, sessionType, StatusClosed, nil, nil, now)
}

// Reconstruct は永続化データから ReceptionSession 集約を復元する。
func Reconstruct(
	queueDate domain.QueueDate,
	sessionType SessionType,
	status ReceptionStatus,
	openedAt *time.Time,
	closedAt *time.Time,
	updatedAt time.Time,
) (*ReceptionSession, error) {
	return buildSession(queueDate, sessionType, status, openedAt, closedAt, updatedAt)
}

func buildSession(
	queueDate domain.QueueDate,
	sessionType SessionType,
	status ReceptionStatus,
	openedAt *time.Time,
	closedAt *time.Time,
	updatedAt time.Time,
) (*ReceptionSession, error) {
	if queueDate.IsZero() {
		return nil, domain.ErrInvalidQueueDate
	}
	if !sessionType.IsValid() {
		return nil, ErrInvalidSessionType
	}
	if !status.IsValid() {
		return nil, ErrInvalidReceptionStatus
	}

	return &ReceptionSession{
		queueDate:   queueDate,
		sessionType: sessionType,
		status:      status,
		openedAt:    cloneTimePtr(openedAt),
		closedAt:    cloneTimePtr(closedAt),
		updatedAt:   updatedAt,
	}, nil
}

func (s *ReceptionSession) QueueDate() domain.QueueDate { return s.queueDate }
func (s *ReceptionSession) SessionType() SessionType    { return s.sessionType }
func (s *ReceptionSession) Status() ReceptionStatus     { return s.status }
func (s *ReceptionSession) IsOpen() bool                { return s.status == StatusOpen }
func (s *ReceptionSession) OpenedAt() *time.Time        { return cloneTimePtr(s.openedAt) }
func (s *ReceptionSession) ClosedAt() *time.Time        { return cloneTimePtr(s.closedAt) }
func (s *ReceptionSession) UpdatedAt() time.Time        { return s.updatedAt }

// Open は受付を開始状態（open）に遷移させる。
func (s *ReceptionSession) Open(now time.Time) error {
	if s.status == StatusOpen {
		return ErrSessionAlreadyOpen
	}
	t := now
	s.status = StatusOpen
	s.openedAt = &t
	s.closedAt = nil
	s.updatedAt = now
	return nil
}

// Close は受付を終了状態（closed）に遷移させる。
func (s *ReceptionSession) Close(now time.Time) error {
	if s.status == StatusClosed {
		return ErrSessionAlreadyClosed
	}
	t := now
	s.status = StatusClosed
	s.closedAt = &t
	s.updatedAt = now
	return nil
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}
