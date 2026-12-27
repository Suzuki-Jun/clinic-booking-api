package ticket_test

import (
	"errors"
	"testing"
	"time"

	domainsession "clinic-booking-api/internal/domain/session"
	"clinic-booking-api/internal/domain/ticket"
)

func newTestTicket(t *testing.T, createdAt time.Time) *ticket.Ticket {
	t.Helper()
	id := ticket.NewTicketID()
	date := ticket.NewQueueDate(createdAt)
	num, err := ticket.NewTicketNumber(1)
	if err != nil {
		t.Fatalf("NewTicketNumber: %v", err)
	}
	patientID, err := ticket.NewPatientID("0000123456", ticket.DefaultPatientIDValidator())
	if err != nil {
		t.Fatalf("NewPatientID: %v", err)
	}
	tk, err := ticket.NewTicket(id, date, domainsession.SessionMorning, num, patientID, createdAt)
	if err != nil {
		t.Fatalf("NewTicket: %v", err)
	}
	return tk
}

func TestNewTicket_InitialState(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)

	tk := newTestTicket(t, now)

	if tk.Status() != ticket.StatusWaiting {
		t.Errorf("got status %q, want %q", tk.Status(), ticket.StatusWaiting)
	}
	if tk.PatientID().String() != "0000123456" {
		t.Errorf("got patientID %q, want %q", tk.PatientID().String(), "0000123456")
	}
	if !tk.CreatedAt().Equal(now) || !tk.UpdatedAt().Equal(now) {
		t.Errorf("unexpected timestamps: created=%v updated=%v", tk.CreatedAt(), tk.UpdatedAt())
	}
}

func TestTicket_ValidTransitions(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)
	t1 := t0.Add(10 * time.Minute)
	t2 := t0.Add(20 * time.Minute)

	t.Run("待機中から呼出中を経て診察完了へ遷移できる", func(t *testing.T) {
		tk := newTestTicket(t, t0)

		if err := tk.Call(t1); err != nil {
			t.Fatalf("Call failed: %v", err)
		}
		if tk.Status() != ticket.StatusCalled || !tk.UpdatedAt().Equal(t1) {
			t.Errorf("got status=%s updatedAt=%v", tk.Status(), tk.UpdatedAt())
		}

		if err := tk.Complete(t2); err != nil {
			t.Fatalf("Complete failed: %v", err)
		}
		if tk.Status() != ticket.StatusDone || !tk.UpdatedAt().Equal(t2) {
			t.Errorf("got status=%s updatedAt=%v", tk.Status(), tk.UpdatedAt())
		}
	})

	t.Run("待機中から呼出中を経て不在へ遷移できる", func(t *testing.T) {
		tk := newTestTicket(t, t0)

		if err := tk.Call(t1); err != nil {
			t.Fatalf("Call failed: %v", err)
		}
		if err := tk.MarkNoShow(t2); err != nil {
			t.Fatalf("MarkNoShow failed: %v", err)
		}
		if tk.Status() != ticket.StatusNoShow || !tk.UpdatedAt().Equal(t2) {
			t.Errorf("got status=%s updatedAt=%v", tk.Status(), tk.UpdatedAt())
		}
	})

	t.Run("待機中からキャンセル済へ遷移できる", func(t *testing.T) {
		tk := newTestTicket(t, t0)

		if err := tk.Cancel(t1); err != nil {
			t.Fatalf("Cancel failed: %v", err)
		}
		if tk.Status() != ticket.StatusCanceled || !tk.UpdatedAt().Equal(t1) {
			t.Errorf("got status=%s updatedAt=%v", tk.Status(), tk.UpdatedAt())
		}
	})
}

func TestTicket_InvalidTransitions(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)
	t1 := t0.Add(10 * time.Minute)

	cases := []struct {
		name string
		from ticket.Status
		to   ticket.Status
	}{
		{"待機中から診察完了へ直接遷移できない", ticket.StatusWaiting, ticket.StatusDone},
		{"待機中から不在へ直接遷移できない", ticket.StatusWaiting, ticket.StatusNoShow},
		{"待機中から待機中へ遷移できない", ticket.StatusWaiting, ticket.StatusWaiting},
		{"呼出中から待機中へ戻せない", ticket.StatusCalled, ticket.StatusWaiting},
		{"呼出中からキャンセル済へ遷移できない", ticket.StatusCalled, ticket.StatusCanceled},
		{"呼出中から呼出中へ遷移できない", ticket.StatusCalled, ticket.StatusCalled},
		{"診察完了から呼出中へ遷移できない", ticket.StatusDone, ticket.StatusCalled},
		{"診察完了からキャンセル済へ遷移できない", ticket.StatusDone, ticket.StatusCanceled},
		{"キャンセル済から待機中へ遷移できない", ticket.StatusCanceled, ticket.StatusWaiting},
		{"キャンセル済から呼出中へ遷移できない", ticket.StatusCanceled, ticket.StatusCalled},
		{"不在から診察完了へ遷移できない", ticket.StatusNoShow, ticket.StatusDone},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := ticket.NewTicketID()
			date := ticket.NewQueueDate(t0)
			num, _ := ticket.NewTicketNumber(1)
			patientID, _ := ticket.NewPatientID("0000123456", ticket.DefaultPatientIDValidator())

			tk, err := ticket.Reconstruct(id, date, domainsession.SessionMorning, num, patientID, tc.from, t0, t0)
			if err != nil {
				t.Fatalf("Reconstruct failed: %v", err)
			}

			err = tk.TransitionTo(tc.to, t1)
			if !errors.Is(err, ticket.ErrInvalidStatusTransition) {
				t.Errorf("got err %v, want ErrInvalidStatusTransition", err)
			}
			// 不正遷移時に状態や更新日時が変わっていないこと
			if tk.Status() != tc.from || !tk.UpdatedAt().Equal(t0) {
				t.Errorf("ticket mutated on failed transition: status=%s updatedAt=%v", tk.Status(), tk.UpdatedAt())
			}
		})
	}
}
