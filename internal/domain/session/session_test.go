package session_test

import (
	"errors"
	"testing"
	"time"

	"clinic-booking-api/internal/domain"
	"clinic-booking-api/internal/domain/session"
)

func TestParseSessionType(t *testing.T) {
	if got, err := session.ParseSessionType("morning"); err != nil || got != session.SessionMorning {
		t.Errorf("got (%q, %v), want (morning, nil)", got, err)
	}
	if got, err := session.ParseSessionType(" afternoon "); err != nil || got != session.SessionAfternoon {
		t.Errorf("got (%q, %v), want (afternoon, nil)", got, err)
	}
	if _, err := session.ParseSessionType("evening"); !errors.Is(err, session.ErrInvalidSessionType) {
		t.Errorf("got err %v, want ErrInvalidSessionType", err)
	}
}

func TestReceptionSession_OpenAndClose(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	t0 := time.Date(2026, 12, 10, 8, 30, 0, 0, jst)
	t1 := t0.Add(30 * time.Minute)
	t2 := t0.Add(3 * time.Hour)
	date := domain.NewQueueDate(t0)

	s, err := session.NewClosed(date, session.SessionMorning, t0)
	if err != nil {
		t.Fatalf("NewClosed: %v", err)
	}
	if s.IsOpen() || s.Status() != session.StatusClosed {
		t.Fatalf("初期状態は closed であるべき: %s", s.Status())
	}

	// closed -> close はエラー
	if err := s.Close(t1); !errors.Is(err, session.ErrSessionAlreadyClosed) {
		t.Errorf("got err %v, want ErrSessionAlreadyClosed", err)
	}

	// closed -> open
	if err := s.Open(t1); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !s.IsOpen() || s.OpenedAt() == nil || !s.OpenedAt().Equal(t1) || s.ClosedAt() != nil {
		t.Errorf("Open後の状態が想定外: status=%s openedAt=%v closedAt=%v", s.Status(), s.OpenedAt(), s.ClosedAt())
	}

	// open -> open はエラー
	if err := s.Open(t2); !errors.Is(err, session.ErrSessionAlreadyOpen) {
		t.Errorf("got err %v, want ErrSessionAlreadyOpen", err)
	}

	// open -> close
	if err := s.Close(t2); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if s.IsOpen() || s.ClosedAt() == nil || !s.ClosedAt().Equal(t2) || !s.UpdatedAt().Equal(t2) {
		t.Errorf("Close後の状態が想定外: status=%s closedAt=%v updatedAt=%v", s.Status(), s.ClosedAt(), s.UpdatedAt())
	}
}
