package clock

import (
	"time"

	"clinic-booking-api/internal/domain"
)

// JSTLocation は日本標準時（Asia/Tokyo, UTC+9）のロケーション。
var JSTLocation = time.FixedZone("Asia/Tokyo", 9*60*60)

var _ domain.Clock = (*JSTClock)(nil)

// JSTClock は日本標準時で現在時刻を返す domain.Clock 実装。
type JSTClock struct{}

// NewJSTClock は JSTClock を生成する。
func NewJSTClock() *JSTClock {
	return &JSTClock{}
}

// Now は日本標準時（Asia/Tokyo）の現在時刻を返す。
func (c *JSTClock) Now() time.Time {
	return time.Now().In(JSTLocation)
}
