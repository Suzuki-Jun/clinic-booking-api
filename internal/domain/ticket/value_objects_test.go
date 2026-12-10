package ticket_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"clinic-booking-api/internal/domain/ticket"
)

type prefixClinicValidator struct{}

func (prefixClinicValidator) Validate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "CL-") || len(s) <= 3 {
		return "", errors.New("CL- から始まる必要があります")
	}
	return s, nil
}

func TestTicketID(t *testing.T) {
	id := ticket.NewTicketID()
	if id.IsZero() {
		t.Fatal("expected non-zero TicketID")
	}

	// 大文字・前後空白があっても小文字UUIDとして正規化される
	parsed, err := ticket.ParseTicketID("  " + strings.ToUpper(id.String()) + "  ")
	if err != nil {
		t.Fatalf("ParseTicketID returned error: %v", err)
	}
	if parsed != id {
		t.Errorf("got %q, want %q", parsed, id)
	}

	invalidCases := []string{
		"",
		"not-a-uuid",
		"00000000-0000-0000-0000-000000000000",  // Nil UUID
		"550e8400-e29b-41d4-a716-44665544000",   // 短すぎる
		"550e8400-e29b-41d4-a716-4466554400000", // 長すぎる
		"550e8400xe29b-41d4-a716-446655440000",  // ハイフン位置不正
		"550e8400-e29b-41d4-a716-44665544000g",  // 16進文字以外
	}
	for _, raw := range invalidCases {
		if _, err := ticket.ParseTicketID(raw); !errors.Is(err, ticket.ErrInvalidTicketID) {
			t.Errorf("ParseTicketID(%q): got err %v, want ErrInvalidTicketID", raw, err)
		}
	}
}

func TestQueueDate(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	now := time.Date(2026, 12, 10, 9, 30, 0, 0, jst)

	d := ticket.NewQueueDate(now)
	if d.String() != "2026-12-10" {
		t.Errorf("got %q, want %q", d.String(), "2026-12-10")
	}

	parsed, err := ticket.ParseQueueDate("2026-12-10")
	if err != nil {
		t.Fatalf("ParseQueueDate returned error: %v", err)
	}
	if parsed != d {
		t.Errorf("got %q, want %q", parsed, d)
	}

	for _, raw := range []string{"", "2026/12/10", "2026-13-01", "2026-02-30", "invalid"} {
		if _, err := ticket.ParseQueueDate(raw); !errors.Is(err, ticket.ErrInvalidQueueDate) {
			t.Errorf("ParseQueueDate(%q): got err %v, want ErrInvalidQueueDate", raw, err)
		}
	}
}

func TestTicketNumber(t *testing.T) {
	n, err := ticket.NewTicketNumber(1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n.Int() != 1 {
		t.Errorf("got %d, want 1", n.Int())
	}

	for _, bad := range []int{0, -1, -100} {
		if _, err := ticket.NewTicketNumber(bad); !errors.Is(err, ticket.ErrInvalidTicketNumber) {
			t.Errorf("NewTicketNumber(%d): got err %v, want ErrInvalidTicketNumber", bad, err)
		}
	}
}

func TestPatientID_DefaultNumericValidator(t *testing.T) {
	validator := ticket.DefaultPatientIDValidator()

	pid, err := ticket.NewPatientID("  0000123456  ", validator)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pid.String() != "0000123456" {
		t.Errorf("got %q, want %q", pid.String(), "0000123456")
	}

	// 20桁ちょうどは許可
	digits20 := strings.Repeat("9", 20)
	if _, err := ticket.NewPatientID(digits20, validator); err != nil {
		t.Errorf("20 ASCII digits should be valid, got err: %v", err)
	}

	// 異常系
	invalidCases := []string{
		"",
		"   ",
		strings.Repeat("1", 21), // 21桁
		"P001234",               // 英字混在
		"123-456",               // ハイフン混在
		"１２３４５",                 // 全角数字
	}
	for _, raw := range invalidCases {
		if _, err := ticket.NewPatientID(raw, validator); !errors.Is(err, ticket.ErrInvalidPatientID) {
			t.Errorf("NewPatientID(%q): got err %v, want ErrInvalidPatientID", raw, err)
		}
	}
}

func TestPatientID_CustomValidator(t *testing.T) {
	// 固定20桁のみのクリニック向けポリシー
	fixed20, err := ticket.NewNumericPatientIDValidator(20, 20)
	if err != nil {
		t.Fatalf("NewNumericPatientIDValidator(20, 20): %v", err)
	}
	if _, err := ticket.NewPatientID("12345", fixed20); !errors.Is(err, ticket.ErrInvalidPatientID) {
		t.Errorf("expected error for 5 digits with fixed 20 validator, got %v", err)
	}
	if _, err := ticket.NewPatientID(strings.Repeat("0", 20), fixed20); err != nil {
		t.Errorf("expected 20 digits to succeed, got %v", err)
	}

	// 独自フォーマット（CL-xxx）のクリニック向けポリシー
	pid, err := ticket.NewPatientID("CL-9876", prefixClinicValidator{})
	if err != nil {
		t.Fatalf("custom validator failed: %v", err)
	}
	if pid.String() != "CL-9876" {
		t.Errorf("got %q, want %q", pid.String(), "CL-9876")
	}
	if _, err := ticket.NewPatientID("9876", prefixClinicValidator{}); !errors.Is(err, ticket.ErrInvalidPatientID) {
		t.Errorf("custom validator error should wrap ErrInvalidPatientID, got %v", err)
	}
}

func TestReconstructPatientID(t *testing.T) {
	pid, err := ticket.ReconstructPatientID("CL-LEGACY-01")
	if err != nil {
		t.Fatalf("ReconstructPatientID failed: %v", err)
	}
	if pid.String() != "CL-LEGACY-01" {
		t.Errorf("got %q, want %q", pid.String(), "CL-LEGACY-01")
	}

	if _, err := ticket.ReconstructPatientID("   "); !errors.Is(err, ticket.ErrInvalidPatientID) {
		t.Errorf("got err %v, want ErrInvalidPatientID", err)
	}
}

func TestStatus(t *testing.T) {
	valid := []string{"waiting", "called", "done", "canceled", "no_show"}
	for _, raw := range valid {
		s, err := ticket.ParseStatus(raw)
		if err != nil {
			t.Errorf("ParseStatus(%q) returned error: %v", raw, err)
		}
		if s.String() != raw {
			t.Errorf("got %q, want %q", s.String(), raw)
		}
	}

	if _, err := ticket.ParseStatus("unknown"); !errors.Is(err, ticket.ErrInvalidStatus) {
		t.Errorf("got err %v, want ErrInvalidStatus", err)
	}

	if !ticket.StatusWaiting.IsActive() || !ticket.StatusCalled.IsActive() {
		t.Error("waiting and called should be active")
	}
	if ticket.StatusDone.IsActive() || ticket.StatusCanceled.IsActive() || ticket.StatusNoShow.IsActive() {
		t.Error("done, canceled, no_show should not be active")
	}
	if ticket.StatusWaiting.IsTerminal() || ticket.StatusCalled.IsTerminal() {
		t.Error("waiting and called should not be terminal")
	}
	if !ticket.StatusDone.IsTerminal() || !ticket.StatusCanceled.IsTerminal() || !ticket.StatusNoShow.IsTerminal() {
		t.Error("done, canceled, no_show should be terminal")
	}
}
