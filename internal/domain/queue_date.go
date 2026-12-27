package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const queueDateLayout = "2006-01-02"

// ErrInvalidQueueDate は受付日の形式が不正な場合に返されるドメインエラー。
var ErrInvalidQueueDate = errors.New("受付日の形式が不正です")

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
