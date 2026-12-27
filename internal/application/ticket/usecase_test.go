package ticket_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	appticket "clinic-booking-api/internal/application/ticket"
	"clinic-booking-api/internal/domain"
	domainsession "clinic-booking-api/internal/domain/session"
	domainticket "clinic-booking-api/internal/domain/ticket"
)

type fixedClock struct {
	now time.Time
}

func (c *fixedClock) Now() time.Time {
	return c.now
}

type noopTxManager struct {
	calledCount int
}

func (m *noopTxManager) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	m.calledCount++
	return fn(ctx)
}

type counterKey struct {
	date    domainticket.QueueDate
	session domainsession.SessionType
}

type inMemoryRepo struct {
	counters map[counterKey]int
	tickets  map[domainticket.TicketID]*domainticket.Ticket
}

func newInMemoryRepo() *inMemoryRepo {
	return &inMemoryRepo{
		counters: make(map[counterKey]int),
		tickets:  make(map[domainticket.TicketID]*domainticket.Ticket),
	}
}

func cloneTicket(t *domainticket.Ticket) *domainticket.Ticket {
	cloned, err := domainticket.Reconstruct(
		t.ID(),
		t.QueueDate(),
		t.Session(),
		t.Number(),
		t.PatientID(),
		t.Status(),
		t.CreatedAt(),
		t.UpdatedAt(),
	)
	if err != nil {
		panic(err)
	}
	return cloned
}

func (r *inMemoryRepo) ExistsActiveByPatientID(
	_ context.Context,
	date domainticket.QueueDate,
	session domainsession.SessionType,
	patientID domainticket.PatientID,
) (bool, error) {
	for _, tk := range r.tickets {
		if tk.QueueDate() == date && tk.Session() == session && tk.PatientID() == patientID && tk.Status().IsActive() {
			return true, nil
		}
	}
	return false, nil
}

func (r *inMemoryRepo) NextTicketNumber(
	_ context.Context,
	date domainticket.QueueDate,
	session domainsession.SessionType,
) (domainticket.TicketNumber, error) {
	key := counterKey{date: date, session: session}
	r.counters[key]++
	return domainticket.NewTicketNumber(r.counters[key])
}

func (r *inMemoryRepo) Save(_ context.Context, tk *domainticket.Ticket) error {
	for _, existing := range r.tickets {
		if existing.QueueDate() == tk.QueueDate() &&
			existing.Session() == tk.Session() &&
			existing.PatientID() == tk.PatientID() &&
			existing.Status().IsActive() {
			return domainticket.ErrDuplicateActiveTicket
		}
	}
	r.tickets[tk.ID()] = cloneTicket(tk)
	return nil
}

func (r *inMemoryRepo) Update(_ context.Context, tk *domainticket.Ticket) error {
	if _, ok := r.tickets[tk.ID()]; !ok {
		return domainticket.ErrTicketNotFound
	}
	r.tickets[tk.ID()] = cloneTicket(tk)
	return nil
}

func (r *inMemoryRepo) FindByID(_ context.Context, id domainticket.TicketID) (*domainticket.Ticket, error) {
	tk, ok := r.tickets[id]
	if !ok {
		return nil, domainticket.ErrTicketNotFound
	}
	return cloneTicket(tk), nil
}

func (r *inMemoryRepo) FindByIDForUpdate(ctx context.Context, id domainticket.TicketID) (*domainticket.Ticket, error) {
	return r.FindByID(ctx, id)
}

func (r *inMemoryRepo) FindNextWaitingForUpdate(
	_ context.Context,
	date domainticket.QueueDate,
	session domainsession.SessionType,
) (*domainticket.Ticket, error) {
	var best *domainticket.Ticket
	for _, tk := range r.tickets {
		if tk.QueueDate() != date || tk.Session() != session || tk.Status() != domainticket.StatusWaiting {
			continue
		}
		if best == nil || tk.Number().Int() < best.Number().Int() {
			best = tk
		}
	}
	if best == nil {
		return nil, domainticket.ErrNoWaitingTickets
	}
	return cloneTicket(best), nil
}

func (r *inMemoryRepo) CountAhead(
	_ context.Context,
	date domainticket.QueueDate,
	session domainsession.SessionType,
	number domainticket.TicketNumber,
) (int, error) {
	count := 0
	for _, tk := range r.tickets {
		if tk.QueueDate() == date && tk.Session() == session && tk.Status() == domainticket.StatusWaiting && tk.Number().Int() < number.Int() {
			count++
		}
	}
	return count, nil
}

func (r *inMemoryRepo) List(_ context.Context, filter domainticket.ListFilter) ([]*domainticket.Ticket, error) {
	var result []*domainticket.Ticket
	for _, tk := range r.tickets {
		if tk.QueueDate() != filter.QueueDate {
			continue
		}
		if filter.Session != nil && tk.Session() != *filter.Session {
			continue
		}
		if filter.Status != nil && tk.Status() != *filter.Status {
			continue
		}
		result = append(result, cloneTicket(tk))
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Session() != result[j].Session() {
			return result[i].Session() == domainsession.SessionMorning
		}
		return result[i].Number().Int() < result[j].Number().Int()
	})
	return result, nil
}

func (r *inMemoryRepo) GetQueueStatus(
	_ context.Context,
	date domainticket.QueueDate,
	session domainsession.SessionType,
) (domainticket.QueueStatus, error) {
	waitingCount := 0
	var calling []domainticket.TicketNumber

	for _, tk := range r.tickets {
		if tk.QueueDate() != date || tk.Session() != session {
			continue
		}
		switch tk.Status() {
		case domainticket.StatusWaiting:
			waitingCount++
		case domainticket.StatusCalled:
			calling = append(calling, tk.Number())
		}
	}

	sort.Slice(calling, func(i, j int) bool {
		return calling[i].Int() < calling[j].Int()
	})

	var current *domainticket.TicketNumber
	if len(calling) > 0 {
		latest := calling[len(calling)-1]
		current = &latest
	}

	return domainticket.QueueStatus{
		QueueDate:      date,
		Session:        session,
		WaitingCount:   waitingCount,
		CurrentNumber:  current,
		CallingNumbers: calling,
	}, nil
}

type inMemorySessionRepo struct {
	sessions map[counterKey]*domainsession.ReceptionSession
}

func newInMemorySessionRepo() *inMemorySessionRepo {
	return &inMemorySessionRepo{
		sessions: make(map[counterKey]*domainsession.ReceptionSession),
	}
}

func (r *inMemorySessionRepo) openForTest(date domain.QueueDate, st domainsession.SessionType, now time.Time) {
	s, _ := domainsession.NewClosed(date, st, now)
	_ = s.Open(now)
	r.sessions[counterKey{date: date, session: st}] = s
}

func (r *inMemorySessionRepo) closeForTest(date domain.QueueDate, st domainsession.SessionType, now time.Time) {
	key := counterKey{date: date, session: st}
	s, ok := r.sessions[key]
	if !ok {
		return
	}
	_ = s.Close(now)
}

func (r *inMemorySessionRepo) Save(_ context.Context, s *domainsession.ReceptionSession) error {
	key := counterKey{date: s.QueueDate(), session: s.SessionType()}
	if _, exists := r.sessions[key]; exists {
		return domainsession.ErrSessionAlreadyOpen
	}
	r.sessions[key] = s
	return nil
}

func (r *inMemorySessionRepo) Update(_ context.Context, s *domainsession.ReceptionSession) error {
	key := counterKey{date: s.QueueDate(), session: s.SessionType()}
	if _, exists := r.sessions[key]; !exists {
		return domainsession.ErrSessionNotFound
	}
	r.sessions[key] = s
	return nil
}

func (r *inMemorySessionRepo) FindByDate(_ context.Context, date domain.QueueDate) ([]*domainsession.ReceptionSession, error) {
	var res []*domainsession.ReceptionSession
	for _, st := range domainsession.AllSessionTypes() {
		if s, ok := r.sessions[counterKey{date: date, session: st}]; ok {
			res = append(res, s)
		}
	}
	return res, nil
}

func (r *inMemorySessionRepo) FindByDateAndType(_ context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	s, ok := r.sessions[counterKey{date: date, session: st}]
	if !ok {
		return nil, domainsession.ErrSessionNotFound
	}
	return s, nil
}

func (r *inMemorySessionRepo) FindByDateAndTypeForShare(ctx context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	return r.FindByDateAndType(ctx, date, st)
}

func (r *inMemorySessionRepo) FindByDateAndTypeForUpdate(ctx context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	return r.FindByDateAndType(ctx, date, st)
}

func (r *inMemorySessionRepo) FindOpenByDate(_ context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	for _, st := range domainsession.AllSessionTypes() {
		if s, ok := r.sessions[counterKey{date: date, session: st}]; ok && s.IsOpen() {
			return s, nil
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
		s, ok := r.sessions[counterKey{date: date, session: st}]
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
	return latest, nil
}

func newTestUseCase(now time.Time) (*appticket.UseCase, *inMemoryRepo, *inMemorySessionRepo, *noopTxManager, *fixedClock) {
	repo := newInMemoryRepo()
	sessionRepo := newInMemorySessionRepo()
	sessionRepo.openForTest(domainticket.NewQueueDate(now), domainsession.SessionMorning, now)
	tx := &noopTxManager{}
	clk := &fixedClock{now: now}
	uc := appticket.NewUseCase(repo, sessionRepo, tx, clk, domainticket.DefaultPatientIDValidator())
	return uc, repo, sessionRepo, tx, clk
}

func TestUseCase_Register(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	baseTime := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)

	t.Run("新規受付で整理番号が1から連番採番され待ち人数が返る", func(t *testing.T) {
		uc, _, _, tx, _ := newTestUseCase(baseTime)

		first, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		if err != nil {
			t.Fatalf("1人目の登録に失敗: %v", err)
		}
		if first.TicketNumber != 1 || first.AheadCount != 0 || first.Status != "waiting" || first.QueueDate != "2026-12-10" || first.Session != "morning" {
			t.Errorf("1人目の結果が想定外: %+v", first)
		}

		second, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0002"})
		if err != nil {
			t.Fatalf("2人目の登録に失敗: %v", err)
		}
		if second.TicketNumber != 2 || second.AheadCount != 1 {
			t.Errorf("2人目の結果が想定外: %+v", second)
		}
		if tx.calledCount != 2 {
			t.Errorf("トランザクション実行回数=%d, want 2", tx.calledCount)
		}
	})

	t.Run("受付終了中は新規受付を拒否する", func(t *testing.T) {
		uc, _, sessionRepo, _, clk := newTestUseCase(baseTime)
		sessionRepo.closeForTest(domainticket.NewQueueDate(baseTime), domainsession.SessionMorning, clk.now.Add(time.Minute))

		_, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		if !errors.Is(err, domainsession.ErrReceptionClosed) {
			t.Errorf("got err %v, want ErrReceptionClosed", err)
		}

		_, err = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001", Session: "afternoon"})
		if !errors.Is(err, domainsession.ErrReceptionClosed) {
			t.Errorf("got err %v, want ErrReceptionClosed", err)
		}
	})

	t.Run("午後診に切り替えると整理番号は1からリセットされ午前と同じ患者も受付できる", func(t *testing.T) {
		uc, _, sessionRepo, _, clk := newTestUseCase(baseTime)
		today := domainticket.NewQueueDate(baseTime)

		m1, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		if err != nil || m1.TicketNumber != 1 || m1.Session != "morning" {
			t.Fatalf("午前受付が想定外: %+v err=%v", m1, err)
		}

		sessionRepo.closeForTest(today, domainsession.SessionMorning, clk.now.Add(3*time.Hour))
		clk.now = baseTime.Add(5 * time.Hour)
		sessionRepo.openForTest(today, domainsession.SessionAfternoon, clk.now)

		a1, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		if err != nil {
			t.Fatalf("午後受付に失敗: %v", err)
		}
		if a1.Session != "afternoon" || a1.TicketNumber != 1 || a1.AheadCount != 0 {
			t.Errorf("午後受付結果が想定外: %+v", a1)
		}
	})

	t.Run("不正な診察券番号や診療区分はエラーになりトランザクションを開始しない", func(t *testing.T) {
		uc, _, _, tx, _ := newTestUseCase(baseTime)

		_, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "ABC-123"})
		if !errors.Is(err, domainticket.ErrInvalidPatientID) {
			t.Errorf("got err %v, want ErrInvalidPatientID", err)
		}
		_, err = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001", Session: "night"})
		if !errors.Is(err, domainsession.ErrInvalidSessionType) {
			t.Errorf("got err %v, want ErrInvalidSessionType", err)
		}
		if tx.calledCount != 0 {
			t.Errorf("入力不正時はTxを開始しない想定: called=%d", tx.calledCount)
		}
	})

	t.Run("同一診療区分にアクティブなチケットがある患者は二重受付できない", func(t *testing.T) {
		uc, repo, _, _, _ := newTestUseCase(baseTime)

		if _, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"}); err != nil {
			t.Fatalf("初回登録に失敗: %v", err)
		}

		_, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		if !errors.Is(err, domainticket.ErrDuplicateActiveTicket) {
			t.Errorf("got err %v, want ErrDuplicateActiveTicket", err)
		}
		today := domainticket.NewQueueDate(baseTime)
		key := counterKey{date: today, session: domainsession.SessionMorning}
		if repo.counters[key] != 1 {
			t.Errorf("重複エラー時に採番が進んでいる: counter=%d", repo.counters[key])
		}
	})

	t.Run("キャンセル済みであれば同じ診療区分でも再受付できる", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		first, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		if err != nil {
			t.Fatalf("初回登録に失敗: %v", err)
		}
		if _, err := uc.Cancel(context.Background(), first.ID); err != nil {
			t.Fatalf("キャンセルに失敗: %v", err)
		}

		requeued, err := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		if err != nil {
			t.Fatalf("再受付に失敗: %v", err)
		}
		if requeued.TicketNumber != 2 {
			t.Errorf("got TicketNumber %d, want 2", requeued.TicketNumber)
		}
	})
}

func TestUseCase_GetByID(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	baseTime := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)

	t.Run("待機中チケットは自分より前の待機人数を返す", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		_, _ = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		second, _ := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0002"})
		third, _ := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0003"})

		if _, err := uc.CallNext(context.Background(), appticket.CallNextInput{}); err != nil {
			t.Fatalf("CallNextに失敗: %v", err)
		}

		detail3, err := uc.GetByID(context.Background(), third.ID)
		if err != nil {
			t.Fatalf("GetByIDに失敗: %v", err)
		}
		if detail3.AheadCount != 1 {
			t.Errorf("3人目のAheadCount=%d, want 1", detail3.AheadCount)
		}

		detail2, err := uc.GetByID(context.Background(), second.ID)
		if err != nil {
			t.Fatalf("GetByIDに失敗: %v", err)
		}
		if detail2.AheadCount != 0 {
			t.Errorf("2人目のAheadCount=%d, want 0", detail2.AheadCount)
		}
	})

	t.Run("呼出中など待機中以外のチケットは待ち人数が0になる", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		first, _ := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		if _, err := uc.CallNext(context.Background(), appticket.CallNextInput{}); err != nil {
			t.Fatalf("CallNextに失敗: %v", err)
		}

		detail, err := uc.GetByID(context.Background(), first.ID)
		if err != nil {
			t.Fatalf("GetByIDに失敗: %v", err)
		}
		if detail.Status != "called" || detail.AheadCount != 0 {
			t.Errorf("got status=%s ahead=%d, want called/0", detail.Status, detail.AheadCount)
		}
	})

	t.Run("不正なUUIDや存在しないIDはエラーを返す", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		if _, err := uc.GetByID(context.Background(), "invalid-uuid"); !errors.Is(err, domainticket.ErrInvalidTicketID) {
			t.Errorf("got err %v, want ErrInvalidTicketID", err)
		}
		missingID := domainticket.NewTicketID().String()
		if _, err := uc.GetByID(context.Background(), missingID); !errors.Is(err, domainticket.ErrTicketNotFound) {
			t.Errorf("got err %v, want ErrTicketNotFound", err)
		}
	})
}

func TestUseCase_Cancel(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	baseTime := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)

	t.Run("受付終了後でも待機中のチケットをキャンセルできる", func(t *testing.T) {
		uc, _, sessionRepo, _, clk := newTestUseCase(baseTime)

		created, _ := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		clk.now = baseTime.Add(5 * time.Minute)
		sessionRepo.closeForTest(domainticket.NewQueueDate(baseTime), domainsession.SessionMorning, clk.now)

		canceled, err := uc.Cancel(context.Background(), created.ID)
		if err != nil {
			t.Fatalf("Cancelに失敗: %v", err)
		}
		if canceled.Status != "canceled" || !canceled.UpdatedAt.Equal(clk.now) {
			t.Errorf("キャンセル結果が想定外: %+v", canceled)
		}
	})

	t.Run("呼出中のチケットはキャンセルできない", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		created, _ := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		_, _ = uc.CallNext(context.Background(), appticket.CallNextInput{})

		_, err := uc.Cancel(context.Background(), created.ID)
		if !errors.Is(err, domainticket.ErrInvalidStatusTransition) {
			t.Errorf("got err %v, want ErrInvalidStatusTransition", err)
		}
	})
}

func TestUseCase_CallNextAndUpdateStatus(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	baseTime := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)

	t.Run("待機中の患者がいない場合はエラーを返す", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		_, err := uc.CallNext(context.Background(), appticket.CallNextInput{})
		if !errors.Is(err, domainticket.ErrNoWaitingTickets) {
			t.Errorf("got err %v, want ErrNoWaitingTickets", err)
		}
	})

	t.Run("受付終了後でも既存チケットを呼び出して診察完了へ更新できる", func(t *testing.T) {
		uc, _, sessionRepo, _, clk := newTestUseCase(baseTime)

		_, _ = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		_, _ = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0002"})
		sessionRepo.closeForTest(domainticket.NewQueueDate(baseTime), domainsession.SessionMorning, clk.now.Add(time.Minute))

		called1, err := uc.CallNext(context.Background(), appticket.CallNextInput{})
		if err != nil {
			t.Fatalf("1人目のCallNextに失敗: %v", err)
		}
		if called1.TicketNumber != 1 || called1.Status != "called" {
			t.Errorf("got %+v, want number=1 status=called", called1)
		}

		done1, err := uc.UpdateStatus(context.Background(), appticket.UpdateStatusInput{
			TicketID: called1.ID,
			Status:   "done",
		})
		if err != nil {
			t.Fatalf("done更新に失敗: %v", err)
		}
		if done1.Status != "done" {
			t.Errorf("got status %q, want done", done1.Status)
		}

		called2, err := uc.CallNext(context.Background(), appticket.CallNextInput{Session: "morning"})
		if err != nil {
			t.Fatalf("2人目のCallNextに失敗: %v", err)
		}
		if called2.TicketNumber != 2 {
			t.Errorf("got number %d, want 2", called2.TicketNumber)
		}

		noShow2, err := uc.UpdateStatus(context.Background(), appticket.UpdateStatusInput{
			TicketID: called2.ID,
			Status:   "no_show",
		})
		if err != nil {
			t.Fatalf("no_show更新に失敗: %v", err)
		}
		if noShow2.Status != "no_show" {
			t.Errorf("got status %q, want no_show", noShow2.Status)
		}
	})

	t.Run("不正なステータスや不正遷移はエラーになる", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		created, _ := uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})

		if _, err := uc.UpdateStatus(context.Background(), appticket.UpdateStatusInput{
			TicketID: created.ID,
			Status:   "unknown",
		}); !errors.Is(err, domainticket.ErrInvalidStatus) {
			t.Errorf("got err %v, want ErrInvalidStatus", err)
		}

		if _, err := uc.UpdateStatus(context.Background(), appticket.UpdateStatusInput{
			TicketID: created.ID,
			Status:   "done",
		}); !errors.Is(err, domainticket.ErrInvalidStatusTransition) {
			t.Errorf("got err %v, want ErrInvalidStatusTransition", err)
		}
	})
}

func TestUseCase_ListAdminAndQueueStatus(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	baseTime := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)

	t.Run("呼び出し中がいないときはcurrent_numberがnilでcalling_numbersが空配列になる", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		_, _ = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})

		qs, err := uc.GetQueueStatus(context.Background(), "")
		if err != nil {
			t.Fatalf("GetQueueStatusに失敗: %v", err)
		}
		if qs.QueueDate != "2026-12-10" || qs.Session == nil || *qs.Session != "morning" || qs.ReceptionStatus != "open" ||
			qs.WaitingCount != 1 || qs.CurrentNumber != nil || len(qs.CallingNumbers) != 0 {
			t.Errorf("想定外のQueueStatus: %+v", qs)
		}
		if qs.CallingNumbers == nil {
			t.Error("CallingNumbers は nil ではなく空スライスであるべき")
		}
	})

	t.Run("呼び出し中と待機中のサマリーおよび管理者一覧絞り込みが正しく動作する", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		_, _ = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0001"})
		_, _ = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0002"})
		_, _ = uc.Register(context.Background(), appticket.RegisterInput{PatientID: "0003"})
		_, _ = uc.CallNext(context.Background(), appticket.CallNextInput{})
		_, _ = uc.CallNext(context.Background(), appticket.CallNextInput{})

		qs, err := uc.GetQueueStatus(context.Background(), "morning")
		if err != nil {
			t.Fatalf("GetQueueStatusに失敗: %v", err)
		}
		if qs.WaitingCount != 1 {
			t.Errorf("WaitingCount=%d, want 1", qs.WaitingCount)
		}
		if qs.CurrentNumber == nil || *qs.CurrentNumber != 2 {
			t.Errorf("CurrentNumber=%v, want 2", qs.CurrentNumber)
		}
		if len(qs.CallingNumbers) != 2 || qs.CallingNumbers[0] != 1 || qs.CallingNumbers[1] != 2 {
			t.Errorf("CallingNumbers=%v, want [1 2]", qs.CallingNumbers)
		}

		// 全件取得（日付省略で当日）
		all, err := uc.ListAdmin(context.Background(), appticket.ListAdminInput{})
		if err != nil {
			t.Fatalf("ListAdminに失敗: %v", err)
		}
		if all.QueueDate != "2026-12-10" || len(all.Tickets) != 3 {
			t.Errorf("全件取得結果が想定外: %+v", all)
		}

		// session + status絞り込み
		onlyCalled, err := uc.ListAdmin(context.Background(), appticket.ListAdminInput{
			Date:    "2026-12-10",
			Session: "morning",
			Status:  "called",
		})
		if err != nil {
			t.Fatalf("ListAdmin(called)に失敗: %v", err)
		}
		if len(onlyCalled.Tickets) != 2 || onlyCalled.Session == nil || *onlyCalled.Session != "morning" {
			t.Errorf("called件数が想定外: %+v", onlyCalled)
		}
	})

	t.Run("一覧取得で不正な日付・診療区分・ステータスを指定するとエラーになる", func(t *testing.T) {
		uc, _, _, _, _ := newTestUseCase(baseTime)

		if _, err := uc.ListAdmin(context.Background(), appticket.ListAdminInput{Date: "2026/12/10"}); !errors.Is(err, domainticket.ErrInvalidQueueDate) {
			t.Errorf("got err %v, want ErrInvalidQueueDate", err)
		}
		if _, err := uc.ListAdmin(context.Background(), appticket.ListAdminInput{Session: "evening"}); !errors.Is(err, domainsession.ErrInvalidSessionType) {
			t.Errorf("got err %v, want ErrInvalidSessionType", err)
		}
		if _, err := uc.ListAdmin(context.Background(), appticket.ListAdminInput{Status: "bad"}); !errors.Is(err, domainticket.ErrInvalidStatus) {
			t.Errorf("got err %v, want ErrInvalidStatus", err)
		}
	})
}
