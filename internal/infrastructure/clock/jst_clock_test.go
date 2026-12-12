package clock_test

import (
	"testing"

	"clinic-booking-api/internal/infrastructure/clock"
)

func TestJSTClock_Now(t *testing.T) {
	clk := clock.NewJSTClock()
	now := clk.Now()

	name, offset := now.Zone()
	if name != "Asia/Tokyo" || offset != 9*60*60 {
		t.Errorf("got zone (%q, %d), want (Asia/Tokyo, 32400)", name, offset)
	}
}
