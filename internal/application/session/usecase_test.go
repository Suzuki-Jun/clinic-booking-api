package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appsession "clinic-booking-api/internal/application/session"
	"clinic-booking-api/internal/domain"
	domainsession "clinic-booking-api/internal/domain/session"
)

type fixedClock struct {
	now time.Time
}

func (c *fixedClock) Now() time.Time { return c.now }

type noopTxManager struct{}

func (noopTxManager) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type sessionKey struct {
	date        domain.QueueDate
	sessionType domainsession.SessionType
}

type inMemorySessionRepo struct {
	sessions map[sessionKey]*domainsession.ReceptionSession
}

func newInMemorySessionRepo() *inMemorySessionRepo {
	return &inMemorySessionRepo{
		sessions: make(map[sessionKey]*domainsession.ReceptionSession),
	}
}

func cloneSession(s *domainsession.ReceptionSession) *domainsession.ReceptionSession {
	c, err := domainsession.Reconstruct(
		s.QueueDate(), s.SessionType(), s.Status(), s.OpenedAt(), s.ClosedAt(), s.UpdatedAt(),
	)
	if err != nil {
		panic(err)
	}
	return c
}

func (r *inMemorySessionRepo) Save(_ context.Context, s *domainsession.ReceptionSession) error {
	key := sessionKey{date: s.QueueDate(), sessionType: s.SessionType()}
	if _, exists := r.sessions[key]; exists {
		return domainsession.ErrSessionAlreadyOpen
	}
	if s.IsOpen() {
		for k, existing := range r.sessions {
			if k.date == s.QueueDate() && k.sessionType != s.SessionType() && existing.IsOpen() {
				return domainsession.ErrAnotherSessionAlreadyOpen
			}
		}
	}
	r.sessions[key] = cloneSession(s)
	return nil
}

func (r *inMemorySessionRepo) Update(_ context.Context, s *domainsession.ReceptionSession) error {
	key := sessionKey{date: s.QueueDate(), sessionType: s.SessionType()}
	if _, exists := r.sessions[key]; !exists {
		return domainsession.ErrSessionNotFound
	}
	if s.IsOpen() {
		for k, existing := range r.sessions {
			if k.date == s.QueueDate() && k.sessionType != s.SessionType() && existing.IsOpen() {
				return domainsession.ErrAnotherSessionAlreadyOpen
			}
		}
	}
	r.sessions[key] = cloneSession(s)
	return nil
}

func (r *inMemorySessionRepo) FindByDate(_ context.Context, date domain.QueueDate) ([]*domainsession.ReceptionSession, error) {
	var res []*domainsession.ReceptionSession
	for _, st := range domainsession.AllSessionTypes() {
		if s, ok := r.sessions[sessionKey{date: date, sessionType: st}]; ok {
			res = append(res, cloneSession(s))
		}
	}
	return res, nil
}

func (r *inMemorySessionRepo) FindByDateAndType(_ context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	s, ok := r.sessions[sessionKey{date: date, sessionType: st}]
	if !ok {
		return nil, domainsession.ErrSessionNotFound
	}
	return cloneSession(s), nil
}

func (r *inMemorySessionRepo) FindByDateAndTypeForShare(ctx context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	return r.FindByDateAndType(ctx, date, st)
}

func (r *inMemorySessionRepo) FindByDateAndTypeForUpdate(ctx context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	return r.FindByDateAndType(ctx, date, st)
}

func (r *inMemorySessionRepo) FindOpenByDate(_ context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	for _, st := range domainsession.AllSessionTypes() {
		if s, ok := r.sessions[sessionKey{date: date, sessionType: st}]; ok && s.IsOpen() {
			return cloneSession(s), nil
		}
	}
	return nil, domainsession.ErrNoOpenSession
}

func (r *inMemorySessionRepo) FindOpenByDateForShare(ctx context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	return r.FindOpenByDate(ctx, date)
}

func (r *inMemorySessionRepo) FindLatestByDate(_ context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	var latest *domainsession.ReceptionSession
	for _, st := range domainsession.AllSessionTypes() {
		s, ok := r.sessions[sessionKey{date: date, sessionType: st}]
		if !ok {
			continue
		}
		if latest == nil || s.UpdatedAt().After(latest.UpdatedAt()) {
			latest = s
		}
	}
	if latest == nil {
		return nil, domainsession.ErrSessionNotFound
	}
	return cloneSession(latest), nil
}

func TestSessionUseCase_OpenCloseAndList(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	baseTime := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)
	clk := &fixedClock{now: baseTime}
	uc := appsession.NewUseCase(newInMemorySessionRepo(), noopTxManager{}, clk)

	// 初期状態は午前・午後ともに closed
	list, err := uc.ListByDate(context.Background(), "")
	if err != nil {
		t.Fatalf("ListByDate: %v", err)
	}
	if list.QueueDate != "2026-12-10" || len(list.Sessions) != 2 ||
		list.Sessions[0].Session != "morning" || list.Sessions[0].Status != "closed" ||
		list.Sessions[1].Session != "afternoon" || list.Sessions[1].Status != "closed" {
		t.Fatalf("初期一覧が想定外: %+v", list)
	}

	// 未開始の区分を close するとエラー
	if _, err := uc.Close(context.Background(), "morning"); !errors.Is(err, domainsession.ErrSessionAlreadyClosed) {
		t.Errorf("got err %v, want ErrSessionAlreadyClosed", err)
	}

	// morning を open
	opened, err := uc.Open(context.Background(), "morning")
	if err != nil {
		t.Fatalf("Open(morning): %v", err)
	}
	if opened.Status != "open" || opened.OpenedAt == nil {
		t.Fatalf("Open結果が想定外: %+v", opened)
	}

	// 重複 open は ErrSessionAlreadyOpen
	if _, err := uc.Open(context.Background(), "morning"); !errors.Is(err, domainsession.ErrSessionAlreadyOpen) {
		t.Errorf("got err %v, want ErrSessionAlreadyOpen", err)
	}

	// morning が open のまま afternoon を open すると ErrAnotherSessionAlreadyOpen
	if _, err := uc.Open(context.Background(), "afternoon"); !errors.Is(err, domainsession.ErrAnotherSessionAlreadyOpen) {
		t.Errorf("got err %v, want ErrAnotherSessionAlreadyOpen", err)
	}

	// morning を close したあとに再開（再 open）も Update で動作する
	clk.now = baseTime.Add(3 * time.Hour)
	closed, err := uc.Close(context.Background(), "morning")
	if err != nil {
		t.Fatalf("Close(morning): %v", err)
	}
	if closed.Status != "closed" || closed.ClosedAt == nil {
		t.Fatalf("Close結果が想定外: %+v", closed)
	}

	clk.now = baseTime.Add(3*time.Hour + 5*time.Minute)
	reopened, err := uc.Open(context.Background(), "morning")
	if err != nil {
		t.Fatalf("再Open(morning): %v", err)
	}
	if reopened.Status != "open" || reopened.ClosedAt != nil {
		t.Fatalf("再Open結果が想定外: %+v", reopened)
	}

	clk.now = baseTime.Add(4 * time.Hour)
	if _, err := uc.Close(context.Background(), "morning"); err != nil {
		t.Fatalf("2回目のClose(morning): %v", err)
	}

	clk.now = baseTime.Add(5 * time.Hour)
	openedAfternoon, err := uc.Open(context.Background(), "afternoon")
	if err != nil {
		t.Fatalf("Open(afternoon): %v", err)
	}
	if openedAfternoon.Session != "afternoon" || openedAfternoon.Status != "open" {
		t.Fatalf("afternoon Open結果が想定外: %+v", openedAfternoon)
	}
}
