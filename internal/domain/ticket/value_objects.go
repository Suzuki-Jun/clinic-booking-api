package ticket

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const queueDateLayout = "2006-01-02"

// TicketID はチケットを一意に識別するUUID値オブジェクト。
type TicketID struct {
	value uuid.UUID
}

// NewTicketID は新しい UUID v4 の TicketID を生成する。
func NewTicketID() TicketID {
	return TicketID{value: uuid.New()}
}

// ParseTicketID は文字列をUUID形式として検証し、TicketID を返す。
func ParseTicketID(raw string) (TicketID, error) {
	s := strings.TrimSpace(raw)
	u, err := uuid.Parse(s)
	if err != nil || u == uuid.Nil {
		return TicketID{}, fmt.Errorf("%w: %q", ErrInvalidTicketID, raw)
	}
	return TicketID{value: u}, nil
}

func (id TicketID) String() string {
	if id.IsZero() {
		return ""
	}
	return id.value.String()
}

func (id TicketID) IsZero() bool {
	return id.value == uuid.Nil
}

// QueueDate は受付日（YYYY-MM-DD）を表す値オブジェクト。
type QueueDate struct {
	value string
}

// NewQueueDate は指定された時刻のローカル日付から QueueDate を生成する。
func NewQueueDate(t time.Time) QueueDate {
	return QueueDate{value: t.Format(queueDateLayout)}
}

// ParseQueueDate は YYYY-MM-DD 形式の文字列から QueueDate を生成する。
func ParseQueueDate(raw string) (QueueDate, error) {
	s := strings.TrimSpace(raw)
	parsed, err := time.Parse(queueDateLayout, s)
	if err != nil || parsed.Format(queueDateLayout) != s {
		return QueueDate{}, fmt.Errorf("%w: %q", ErrInvalidQueueDate, raw)
	}
	return QueueDate{value: s}, nil
}

func (d QueueDate) String() string {
	return d.value
}

func (d QueueDate) IsZero() bool {
	return d.value == ""
}

// TicketNumber は当日の整理番号（1以上の連番）を表す値オブジェクト。
type TicketNumber struct {
	value int
}

// NewTicketNumber は1以上の整数から TicketNumber を生成する。
func NewTicketNumber(n int) (TicketNumber, error) {
	if n < 1 {
		return TicketNumber{}, fmt.Errorf("%w: %d", ErrInvalidTicketNumber, n)
	}
	return TicketNumber{value: n}, nil
}

func (n TicketNumber) Int() int {
	return n.value
}

func (n TicketNumber) IsZero() bool {
	return n.value == 0
}

// PatientID は患者の診察券番号を表す値オブジェクト。
// クリニックごとのフォーマット検証は PatientIDValidator に委譲する。
type PatientID struct {
	value string
}

// NewPatientID は指定された PatientIDValidator で検証・正規化して PatientID を生成する。
// validator が nil の場合は DefaultPatientIDValidator（半角数字 1〜20桁）を使用する。
func NewPatientID(raw string, validator PatientIDValidator) (PatientID, error) {
	if validator == nil {
		validator = DefaultPatientIDValidator()
	}
	normalized, err := validator.Validate(raw)
	if err != nil {
		if errors.Is(err, ErrInvalidPatientID) {
			return PatientID{}, err
		}
		return PatientID{}, fmt.Errorf("%w: %w", ErrInvalidPatientID, err)
	}
	length := utf8.RuneCountInString(normalized)
	if length < 1 || length > maxPatientIDStorageLength {
		return PatientID{}, fmt.Errorf("%w: 文字数=%d", ErrInvalidPatientID, length)
	}
	return PatientID{value: normalized}, nil
}

// ReconstructPatientID は永続化データから PatientID を復元する。
// クリニックの番号規則が変わっても過去レコードを読み込めるよう、最小限の不変条件のみ検証する。
func ReconstructPatientID(raw string) (PatientID, error) {
	trimmed := strings.TrimSpace(raw)
	length := utf8.RuneCountInString(trimmed)
	if length < 1 || length > maxPatientIDStorageLength {
		return PatientID{}, fmt.Errorf("%w: 文字数=%d", ErrInvalidPatientID, length)
	}
	return PatientID{value: trimmed}, nil
}

func (p PatientID) String() string {
	return p.value
}

func (p PatientID) IsZero() bool {
	return p.value == ""
}

// Status はチケットの順番待ち状態を表す値オブジェクト。
type Status string

const (
	StatusWaiting  Status = "waiting"
	StatusCalled   Status = "called"
	StatusDone     Status = "done"
	StatusCanceled Status = "canceled"
	StatusNoShow   Status = "no_show"
)

// ParseStatus は文字列を検証して Status を返す。
func ParseStatus(raw string) (Status, error) {
	s := Status(strings.TrimSpace(raw))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: %q", ErrInvalidStatus, raw)
	}
	return s, nil
}

func (s Status) String() string {
	return string(s)
}

func (s Status) IsValid() bool {
	switch s {
	case StatusWaiting, StatusCalled, StatusDone, StatusCanceled, StatusNoShow:
		return true
	default:
		return false
	}
}

func (s Status) IsActive() bool {
	return s == StatusWaiting || s == StatusCalled
}

func (s Status) IsTerminal() bool {
	switch s {
	case StatusDone, StatusCanceled, StatusNoShow:
		return true
	default:
		return false
	}
}

// CanTransitionTo は現在のステータスから next へ遷移可能かを返す。
func (s Status) CanTransitionTo(next Status) bool {
	switch s {
	case StatusWaiting:
		return next == StatusCalled || next == StatusCanceled
	case StatusCalled:
		return next == StatusDone || next == StatusNoShow
	default:
		return false
	}
}
