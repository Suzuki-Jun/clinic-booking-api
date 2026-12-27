package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"testing"
	"time"

	"clinic-booking-api/internal/application"
	appsession "clinic-booking-api/internal/application/session"
	appticket "clinic-booking-api/internal/application/ticket"
	"clinic-booking-api/internal/domain"
	domainauth "clinic-booking-api/internal/domain/auth"
	domainsession "clinic-booking-api/internal/domain/session"
	domainticket "clinic-booking-api/internal/domain/ticket"
	"clinic-booking-api/internal/infrastructure/clock"
	"clinic-booking-api/internal/infrastructure/postgres"
	presentationhttp "clinic-booking-api/internal/presentation/http"
	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type fixedClock struct {
	now time.Time
}

func (c *fixedClock) Now() time.Time { return c.now }

type noopTxManager struct{}

func (noopTxManager) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type sessionKey struct {
	date    domainticket.QueueDate
	session domainsession.SessionType
}

type memoryRepo struct {
	counters map[sessionKey]int
	tickets  map[domainticket.TicketID]*domainticket.Ticket
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{
		counters: make(map[sessionKey]int),
		tickets:  make(map[domainticket.TicketID]*domainticket.Ticket),
	}
}

func clone(t *domainticket.Ticket) *domainticket.Ticket {
	c, err := domainticket.Reconstruct(
		t.ID(), t.QueueDate(), t.Session(), t.Number(), t.PatientID(), t.Status(), t.CreatedAt(), t.UpdatedAt(),
	)
	if err != nil {
		panic(err)
	}
	return c
}

func (r *memoryRepo) ExistsActiveByPatientID(_ context.Context, date domainticket.QueueDate, session domainsession.SessionType, patientID domainticket.PatientID) (bool, error) {
	for _, tk := range r.tickets {
		if tk.QueueDate() == date && tk.Session() == session && tk.PatientID() == patientID && tk.Status().IsActive() {
			return true, nil
		}
	}
	return false, nil
}

func (r *memoryRepo) NextTicketNumber(_ context.Context, date domainticket.QueueDate, session domainsession.SessionType) (domainticket.TicketNumber, error) {
	key := sessionKey{date: date, session: session}
	r.counters[key]++
	return domainticket.NewTicketNumber(r.counters[key])
}

func (r *memoryRepo) Save(_ context.Context, tk *domainticket.Ticket) error {
	r.tickets[tk.ID()] = clone(tk)
	return nil
}

func (r *memoryRepo) Update(_ context.Context, tk *domainticket.Ticket) error {
	if _, ok := r.tickets[tk.ID()]; !ok {
		return domainticket.ErrTicketNotFound
	}
	r.tickets[tk.ID()] = clone(tk)
	return nil
}

func (r *memoryRepo) FindByID(_ context.Context, id domainticket.TicketID) (*domainticket.Ticket, error) {
	tk, ok := r.tickets[id]
	if !ok {
		return nil, domainticket.ErrTicketNotFound
	}
	return clone(tk), nil
}

func (r *memoryRepo) FindByIDForUpdate(ctx context.Context, id domainticket.TicketID) (*domainticket.Ticket, error) {
	return r.FindByID(ctx, id)
}

func (r *memoryRepo) FindNextWaitingForUpdate(_ context.Context, date domainticket.QueueDate, session domainsession.SessionType) (*domainticket.Ticket, error) {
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
	return clone(best), nil
}

func (r *memoryRepo) CountAhead(_ context.Context, date domainticket.QueueDate, session domainsession.SessionType, number domainticket.TicketNumber) (int, error) {
	count := 0
	for _, tk := range r.tickets {
		if tk.QueueDate() == date && tk.Session() == session && tk.Status() == domainticket.StatusWaiting && tk.Number().Int() < number.Int() {
			count++
		}
	}
	return count, nil
}

func (r *memoryRepo) List(_ context.Context, filter domainticket.ListFilter) ([]*domainticket.Ticket, error) {
	var res []*domainticket.Ticket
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
		res = append(res, clone(tk))
	}
	sort.Slice(res, func(i, j int) bool {
		if res[i].Session() != res[j].Session() {
			return res[i].Session() == domainsession.SessionMorning
		}
		return res[i].Number().Int() < res[j].Number().Int()
	})
	return res, nil
}

func (r *memoryRepo) GetQueueStatus(_ context.Context, date domainticket.QueueDate, session domainsession.SessionType) (domainticket.QueueStatus, error) {
	waiting := 0
	var calling []domainticket.TicketNumber
	for _, tk := range r.tickets {
		if tk.QueueDate() != date || tk.Session() != session {
			continue
		}
		switch tk.Status() {
		case domainticket.StatusWaiting:
			waiting++
		case domainticket.StatusCalled:
			calling = append(calling, tk.Number())
		}
	}
	sort.Slice(calling, func(i, j int) bool { return calling[i].Int() < calling[j].Int() })
	var current *domainticket.TicketNumber
	if len(calling) > 0 {
		latest := calling[len(calling)-1]
		current = &latest
	}
	return domainticket.QueueStatus{
		QueueDate:      date,
		Session:        session,
		WaitingCount:   waiting,
		CurrentNumber:  current,
		CallingNumbers: calling,
	}, nil
}

type memorySessionRepo struct {
	sessions map[sessionKey]*domainsession.ReceptionSession
}

func newMemorySessionRepo() *memorySessionRepo {
	return &memorySessionRepo{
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

func (r *memorySessionRepo) Save(_ context.Context, s *domainsession.ReceptionSession) error {
	key := sessionKey{date: s.QueueDate(), session: s.SessionType()}
	if _, exists := r.sessions[key]; exists {
		return domainsession.ErrSessionAlreadyOpen
	}
	if s.IsOpen() {
		for k, existing := range r.sessions {
			if k.date == s.QueueDate() && k.session != s.SessionType() && existing.IsOpen() {
				return domainsession.ErrAnotherSessionAlreadyOpen
			}
		}
	}
	r.sessions[key] = cloneSession(s)
	return nil
}

func (r *memorySessionRepo) Update(_ context.Context, s *domainsession.ReceptionSession) error {
	key := sessionKey{date: s.QueueDate(), session: s.SessionType()}
	if _, exists := r.sessions[key]; !exists {
		return domainsession.ErrSessionNotFound
	}
	if s.IsOpen() {
		for k, existing := range r.sessions {
			if k.date == s.QueueDate() && k.session != s.SessionType() && existing.IsOpen() {
				return domainsession.ErrAnotherSessionAlreadyOpen
			}
		}
	}
	r.sessions[key] = cloneSession(s)
	return nil
}

func (r *memorySessionRepo) FindByDate(_ context.Context, date domain.QueueDate) ([]*domainsession.ReceptionSession, error) {
	var res []*domainsession.ReceptionSession
	for _, st := range domainsession.AllSessionTypes() {
		if s, ok := r.sessions[sessionKey{date: date, session: st}]; ok {
			res = append(res, cloneSession(s))
		}
	}
	return res, nil
}

func (r *memorySessionRepo) FindByDateAndType(_ context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	s, ok := r.sessions[sessionKey{date: date, session: st}]
	if !ok {
		return nil, domainsession.ErrSessionNotFound
	}
	return cloneSession(s), nil
}

func (r *memorySessionRepo) FindByDateAndTypeForShare(ctx context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	return r.FindByDateAndType(ctx, date, st)
}

func (r *memorySessionRepo) FindByDateAndTypeForUpdate(ctx context.Context, date domain.QueueDate, st domainsession.SessionType) (*domainsession.ReceptionSession, error) {
	return r.FindByDateAndType(ctx, date, st)
}

func (r *memorySessionRepo) FindOpenByDate(_ context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	for _, st := range domainsession.AllSessionTypes() {
		if s, ok := r.sessions[sessionKey{date: date, session: st}]; ok && s.IsOpen() {
			return cloneSession(s), nil
		}
	}
	return nil, domainsession.ErrNoOpenSession
}

func (r *memorySessionRepo) FindOpenByDateForShare(ctx context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	return r.FindOpenByDate(ctx, date)
}

func (r *memorySessionRepo) FindLatestByDate(_ context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	var latest *domainsession.ReceptionSession
	for _, st := range domainsession.AllSessionTypes() {
		s, ok := r.sessions[sessionKey{date: date, session: st}]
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

type stubAuthVerifier struct{}

func (stubAuthVerifier) Verify(_ context.Context, rawToken string) (domainauth.Identity, error) {
	switch rawToken {
	case "admin-token":
		return domainauth.NewIdentity("admin-uid-001", "admin@clinic.example.com", domainauth.RoleAdmin)
	case "non-admin-token":
		return domainauth.NewIdentity("user-uid-001", "user@clinic.example.com", domainauth.RoleNone)
	default:
		return domainauth.Identity{}, domainauth.ErrInvalidToken
	}
}

func doJSONRequest(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doAuthJSONRequest(t, router, method, path, body, "")
}

func doAuthJSONRequest(t *testing.T, router *gin.Engine, method, path, body, bearerToken string) *httptest.ResponseRecorder {
	t.Helper()
	var buf *bytes.Buffer
	if body != "" {
		buf = bytes.NewBufferString(body)
	} else {
		buf = &bytes.Buffer{}
	}
	req := httptest.NewRequest(method, path, buf)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func runFullClinicScenario(t *testing.T, repo domainticket.Repository, sessionRepo domainsession.Repository, tx application.TransactionManager) {
	t.Helper()

	clk := &fixedClock{now: time.Date(2026, 12, 10, 9, 0, 0, 0, clock.JSTLocation)}
	ticketUC := appticket.NewUseCase(repo, sessionRepo, tx, clk, domainticket.DefaultPatientIDValidator())
	sessionUC := appsession.NewUseCase(sessionRepo, tx, clk)
	router := presentationhttp.NewRouter(
		presentationhttp.NewTicketHandler(ticketUC),
		presentationhttp.NewSessionHandler(sessionUC),
		stubAuthVerifier{},
	)

	// 0. 管理APIは未認証(401)・非管理者(403)を拒否する
	if rec := doJSONRequest(t, router, http.MethodGet, "/api/admin/tickets", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未認証の GET /api/admin/tickets: got %d, want 401", rec.Code)
	}
	if rec := doAuthJSONRequest(t, router, http.MethodGet, "/api/admin/tickets", "", "non-admin-token"); rec.Code != http.StatusForbidden {
		t.Fatalf("非管理者の GET /api/admin/tickets: got %d, want 403", rec.Code)
	}
	if rec := doJSONRequest(t, router, http.MethodPost, "/api/admin/sessions/open", `{"session":"morning"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未認証の POST /api/admin/sessions/open: got %d, want 401", rec.Code)
	}

	// 1. ヘルスチェック
	if rec := doJSONRequest(t, router, http.MethodGet, "/health", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET /health: got %d, want 200", rec.Code)
	}

	// 2. 初期状態（受付開始前）は待ち状況が closed で、新規受付は 409 RECEPTION_CLOSED
	rec := doJSONRequest(t, router, http.MethodGet, "/api/queue/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/queue/status: got %d, want 200", rec.Code)
	}
	var qs struct {
		Session         *string `json:"session"`
		ReceptionStatus string  `json:"reception_status"`
		WaitingCount    int     `json:"waiting_count"`
		CurrentNumber   *int    `json:"current_number"`
		CallingNumbers  []int   `json:"calling_numbers"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &qs)
	if qs.ReceptionStatus != "closed" || qs.WaitingCount != 0 || qs.CurrentNumber != nil || len(qs.CallingNumbers) != 0 {
		t.Fatalf("初期の待ち状況が想定外: %+v", qs)
	}
	if recClosed := doJSONRequest(t, router, http.MethodPost, "/api/tickets", `{"patient_id":"00001001"}`); recClosed.Code != http.StatusConflict {
		t.Fatalf("受付開始前の登録: got %d, want 409", recClosed.Code)
	}

	// 3. 管理者が午前診（morning）を受付開始 → 同時オープン（afternoon）は 409
	if rec := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/sessions/open", `{"session":"morning"}`, "admin-token"); rec.Code != http.StatusOK {
		t.Fatalf("morning 受付開始: got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if rec := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/sessions/open", `{"session":"afternoon"}`, "admin-token"); rec.Code != http.StatusConflict {
		t.Fatalf("afternoon 同時オープン: got %d, want 409", rec.Code)
	}

	// 4. 午前診に患者3名を順番待ち登録（うち1名は重複登録を弾く）
	type ticketRes struct {
		ID           string `json:"id"`
		Session      string `json:"session"`
		TicketNumber int    `json:"ticket_number"`
		Status       string `json:"status"`
		AheadCount   int    `json:"ahead_count"`
	}

	rec1 := doJSONRequest(t, router, http.MethodPost, "/api/tickets", `{"patient_id":"00001001"}`)
	if rec1.Code != http.StatusCreated {
		t.Fatalf("1人目登録: got %d, want 201: %s", rec1.Code, rec1.Body.String())
	}
	var tk1 ticketRes
	_ = json.Unmarshal(rec1.Body.Bytes(), &tk1)
	if tk1.Session != "morning" || tk1.TicketNumber != 1 || tk1.AheadCount != 0 {
		t.Fatalf("1人目の結果が想定外: %+v", tk1)
	}

	recDup := doJSONRequest(t, router, http.MethodPost, "/api/tickets", `{"patient_id":"00001001"}`)
	if recDup.Code != http.StatusConflict {
		t.Fatalf("重複受付: got %d, want 409", recDup.Code)
	}

	rec2 := doJSONRequest(t, router, http.MethodPost, "/api/tickets", `{"patient_id":"00001002"}`)
	var tk2 ticketRes
	_ = json.Unmarshal(rec2.Body.Bytes(), &tk2)
	if rec2.Code != http.StatusCreated || tk2.TicketNumber != 2 || tk2.AheadCount != 1 {
		t.Fatalf("2人目の結果が想定外: status=%d %+v", rec2.Code, tk2)
	}

	rec3 := doJSONRequest(t, router, http.MethodPost, "/api/tickets", `{"patient_id":"00001003"}`)
	var tk3 ticketRes
	_ = json.Unmarshal(rec3.Body.Bytes(), &tk3)
	if rec3.Code != http.StatusCreated || tk3.TicketNumber != 3 || tk3.AheadCount != 2 {
		t.Fatalf("3人目の結果が想定外: status=%d %+v", rec3.Code, tk3)
	}

	// 5. 午前診を受付終了 → 新規受付は 409 だが、既存チケットのキャンセル・呼び出し・完了は継続可能
	clk.now = clk.now.Add(3 * time.Hour)
	if rec := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/sessions/close", `{"session":"morning"}`, "admin-token"); rec.Code != http.StatusOK {
		t.Fatalf("morning 受付終了: got %d, want 200", rec.Code)
	}
	if rec := doJSONRequest(t, router, http.MethodPost, "/api/tickets", `{"patient_id":"00001004"}`); rec.Code != http.StatusConflict {
		t.Fatalf("受付終了後の新規登録: got %d, want 409", rec.Code)
	}

	// 2人目がキャンセルすると、3人目の待ち人数が1人に減る
	if rec := doJSONRequest(t, router, http.MethodPost, "/api/tickets/"+tk2.ID+"/cancel", ""); rec.Code != http.StatusOK {
		t.Fatalf("2人目キャンセル: got %d, want 200", rec.Code)
	}
	rec3After := doJSONRequest(t, router, http.MethodGet, "/api/tickets/"+tk3.ID, "")
	var tk3Detail ticketRes
	_ = json.Unmarshal(rec3After.Body.Bytes(), &tk3Detail)
	if tk3Detail.AheadCount != 1 {
		t.Fatalf("キャンセル後の3人目AheadCount=%d, want 1", tk3Detail.AheadCount)
	}

	// 受付が1人目を呼び出し → 呼出中のキャンセルは409 → 診察完了
	recNext1 := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/tickets/next", "", "admin-token")
	var called1 ticketRes
	_ = json.Unmarshal(recNext1.Body.Bytes(), &called1)
	if recNext1.Code != http.StatusOK || called1.TicketNumber != 1 || called1.Status != "called" {
		t.Fatalf("1人目呼出が想定外: status=%d %+v", recNext1.Code, called1)
	}
	if rec := doJSONRequest(t, router, http.MethodPost, "/api/tickets/"+tk1.ID+"/cancel", ""); rec.Code != http.StatusConflict {
		t.Fatalf("呼出中キャンセル: got %d, want 409", rec.Code)
	}
	if rec := doAuthJSONRequest(t, router, http.MethodPatch, "/api/admin/tickets/"+tk1.ID+"/status", `{"status":"done"}`, "admin-token"); rec.Code != http.StatusOK {
		t.Fatalf("1人目診察完了: got %d, want 200", rec.Code)
	}

	// 次の呼び出しはキャンセル済の2番を飛ばして3番を呼ぶ → 不在（no_show）
	recNext2 := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/tickets/next", `{"session":"morning"}`, "admin-token")
	var called3 ticketRes
	_ = json.Unmarshal(recNext2.Body.Bytes(), &called3)
	if recNext2.Code != http.StatusOK || called3.TicketNumber != 3 {
		t.Fatalf("3人目呼出が想定外: status=%d %+v", recNext2.Code, called3)
	}
	if rec := doAuthJSONRequest(t, router, http.MethodPatch, "/api/admin/tickets/"+tk3.ID+"/status", `{"status":"no_show"}`, "admin-token"); rec.Code != http.StatusOK {
		t.Fatalf("3人目不在更新: got %d, want 200", rec.Code)
	}

	// 待機者がいなければ404
	if rec := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/tickets/next", `{"session":"morning"}`, "admin-token"); rec.Code != http.StatusNotFound {
		t.Fatalf("待機者なし呼出: got %d, want 404", rec.Code)
	}

	// 6. 午後診（afternoon）を受付開始 → 整理番号は1番からリセットされ、午前の患者も受付できる
	clk.now = clk.now.Add(2 * time.Hour)
	if rec := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/sessions/open", `{"session":"afternoon"}`, "admin-token"); rec.Code != http.StatusOK {
		t.Fatalf("afternoon 受付開始: got %d, want 200", rec.Code)
	}
	recAfternoon := doJSONRequest(t, router, http.MethodPost, "/api/tickets", `{"patient_id":"00001001"}`)
	var tkA1 ticketRes
	_ = json.Unmarshal(recAfternoon.Body.Bytes(), &tkA1)
	if recAfternoon.Code != http.StatusCreated || tkA1.Session != "afternoon" || tkA1.TicketNumber != 1 {
		t.Fatalf("午後診1人目が想定外: status=%d %+v", recAfternoon.Code, tkA1)
	}

	// 7. 管理者一覧取得（全件・session絞り込み・status絞り込み）
	recList := doAuthJSONRequest(t, router, http.MethodGet, "/api/admin/tickets", "", "admin-token")
	var listRes struct {
		QueueDate string      `json:"queue_date"`
		Tickets   []ticketRes `json:"tickets"`
	}
	_ = json.Unmarshal(recList.Body.Bytes(), &listRes)
	if recList.Code != http.StatusOK || len(listRes.Tickets) != 4 {
		t.Fatalf("管理者一覧が想定外: status=%d count=%d", recList.Code, len(listRes.Tickets))
	}

	recAfternoonList := doAuthJSONRequest(t, router, http.MethodGet, "/api/admin/tickets?session=afternoon", "", "admin-token")
	var afternoonListRes struct {
		Tickets []ticketRes `json:"tickets"`
	}
	_ = json.Unmarshal(recAfternoonList.Body.Bytes(), &afternoonListRes)
	if recAfternoonList.Code != http.StatusOK || len(afternoonListRes.Tickets) != 1 || afternoonListRes.Tickets[0].TicketNumber != 1 {
		t.Fatalf("afternoon絞り込み一覧が想定外: %s", recAfternoonList.Body.String())
	}

	recDoneList := doAuthJSONRequest(t, router, http.MethodGet, "/api/admin/tickets?session=morning&status=done", "", "admin-token")
	var doneListRes struct {
		Tickets []ticketRes `json:"tickets"`
	}
	_ = json.Unmarshal(recDoneList.Body.Bytes(), &doneListRes)
	if recDoneList.Code != http.StatusOK || len(doneListRes.Tickets) != 1 || doneListRes.Tickets[0].TicketNumber != 1 {
		t.Fatalf("done絞り込み一覧が想定外: %s", recDoneList.Body.String())
	}

	// 8. 管理者向け診療区分一覧
	recSessions := doAuthJSONRequest(t, router, http.MethodGet, "/api/admin/sessions", "", "admin-token")
	var sessionsRes struct {
		QueueDate string `json:"queue_date"`
		Sessions  []struct {
			Session string `json:"session"`
			Status  string `json:"status"`
		} `json:"sessions"`
	}
	_ = json.Unmarshal(recSessions.Body.Bytes(), &sessionsRes)
	if recSessions.Code != http.StatusOK || len(sessionsRes.Sessions) != 2 ||
		sessionsRes.Sessions[0].Status != "closed" || sessionsRes.Sessions[1].Status != "open" {
		t.Fatalf("診療区分一覧が想定外: status=%d %s", recSessions.Code, recSessions.Body.String())
	}
}

func TestE2E_FullClinicWorkflow(t *testing.T) {
	t.Run("インメモリ実装で受付開閉・午前午後切替・呼出・完了までの一連フローが動作する", func(t *testing.T) {
		runFullClinicScenario(t, newMemoryRepo(), newMemorySessionRepo(), noopTxManager{})
	})

	t.Run("PostgreSQL実装で受付開閉・午前午後切替・呼出・完了までの一連フローが動作する", func(t *testing.T) {
		dbURL := os.Getenv("TEST_DATABASE_URL")
		if dbURL == "" {
			t.Skip("TEST_DATABASE_URL が未設定のため PostgreSQL E2E テストをスキップします")
		}
		ctx := context.Background()
		pool, err := postgres.NewPool(ctx, dbURL)
		if err != nil {
			t.Fatalf("DB接続に失敗: %v", err)
		}
		defer pool.Close()

		if _, err := pool.Exec(ctx, "TRUNCATE TABLE tickets, daily_counters, reception_sessions"); err != nil {
			t.Fatalf("テーブル初期化に失敗: %v", err)
		}
		runFullClinicScenario(t, postgres.NewTicketRepository(pool), postgres.NewSessionRepository(pool), postgres.NewTxManager(pool))
	})
}
