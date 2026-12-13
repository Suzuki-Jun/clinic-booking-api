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
	appticket "clinic-booking-api/internal/application/ticket"
	domainauth "clinic-booking-api/internal/domain/auth"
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

type memoryRepo struct {
	counters map[domainticket.QueueDate]int
	tickets  map[domainticket.TicketID]*domainticket.Ticket
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{
		counters: make(map[domainticket.QueueDate]int),
		tickets:  make(map[domainticket.TicketID]*domainticket.Ticket),
	}
}

func clone(t *domainticket.Ticket) *domainticket.Ticket {
	c, err := domainticket.Reconstruct(
		t.ID(), t.QueueDate(), t.Number(), t.PatientID(), t.Status(), t.CreatedAt(), t.UpdatedAt(),
	)
	if err != nil {
		panic(err)
	}
	return c
}

func (r *memoryRepo) ExistsActiveByPatientID(_ context.Context, date domainticket.QueueDate, patientID domainticket.PatientID) (bool, error) {
	for _, tk := range r.tickets {
		if tk.QueueDate() == date && tk.PatientID() == patientID && tk.Status().IsActive() {
			return true, nil
		}
	}
	return false, nil
}

func (r *memoryRepo) NextTicketNumber(_ context.Context, date domainticket.QueueDate) (domainticket.TicketNumber, error) {
	r.counters[date]++
	return domainticket.NewTicketNumber(r.counters[date])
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

func (r *memoryRepo) FindNextWaitingForUpdate(_ context.Context, date domainticket.QueueDate) (*domainticket.Ticket, error) {
	var best *domainticket.Ticket
	for _, tk := range r.tickets {
		if tk.QueueDate() != date || tk.Status() != domainticket.StatusWaiting {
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

func (r *memoryRepo) CountAhead(_ context.Context, date domainticket.QueueDate, number domainticket.TicketNumber) (int, error) {
	count := 0
	for _, tk := range r.tickets {
		if tk.QueueDate() == date && tk.Status() == domainticket.StatusWaiting && tk.Number().Int() < number.Int() {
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
		if filter.Status != nil && tk.Status() != *filter.Status {
			continue
		}
		res = append(res, clone(tk))
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].Number().Int() < res[j].Number().Int()
	})
	return res, nil
}

func (r *memoryRepo) GetQueueStatus(_ context.Context, date domainticket.QueueDate) (domainticket.QueueStatus, error) {
	waiting := 0
	var calling []domainticket.TicketNumber
	for _, tk := range r.tickets {
		if tk.QueueDate() != date {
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
		WaitingCount:   waiting,
		CurrentNumber:  current,
		CallingNumbers: calling,
	}, nil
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

func runFullClinicScenario(t *testing.T, repo domainticket.Repository, tx application.TransactionManager) {
	t.Helper()

	clk := &fixedClock{now: time.Date(2026, 12, 10, 9, 0, 0, 0, clock.JSTLocation)}
	uc := appticket.NewUseCase(repo, tx, clk, domainticket.DefaultPatientIDValidator())
	router := presentationhttp.NewRouter(presentationhttp.NewTicketHandler(uc), stubAuthVerifier{})

	// 0. 管理APIは未認証(401)・非管理者(403)を拒否する
	if rec := doJSONRequest(t, router, http.MethodGet, "/api/admin/tickets", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未認証の GET /api/admin/tickets: got %d, want 401", rec.Code)
	}
	if rec := doAuthJSONRequest(t, router, http.MethodGet, "/api/admin/tickets", "", "non-admin-token"); rec.Code != http.StatusForbidden {
		t.Fatalf("非管理者の GET /api/admin/tickets: got %d, want 403", rec.Code)
	}

	// 1. ヘルスチェック
	if rec := doJSONRequest(t, router, http.MethodGet, "/health", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET /health: got %d, want 200", rec.Code)
	}

	// 2. 初期状態の待ち状況確認
	rec := doJSONRequest(t, router, http.MethodGet, "/api/queue/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/queue/status: got %d, want 200", rec.Code)
	}
	var qs struct {
		WaitingCount   int   `json:"waiting_count"`
		CurrentNumber  *int  `json:"current_number"`
		CallingNumbers []int `json:"calling_numbers"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &qs)
	if qs.WaitingCount != 0 || qs.CurrentNumber != nil || len(qs.CallingNumbers) != 0 {
		t.Fatalf("初期の待ち状況が想定外: %+v", qs)
	}

	// 3. 患者3名を順番待ち登録（うち1名は重複登録を弾く）
	type ticketRes struct {
		ID           string `json:"id"`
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
	if tk1.TicketNumber != 1 || tk1.AheadCount != 0 {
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

	// 4. 2人目がキャンセルすると、3人目の待ち人数が1人に減る
	if rec := doJSONRequest(t, router, http.MethodPost, "/api/tickets/"+tk2.ID+"/cancel", ""); rec.Code != http.StatusOK {
		t.Fatalf("2人目キャンセル: got %d, want 200", rec.Code)
	}
	rec3After := doJSONRequest(t, router, http.MethodGet, "/api/tickets/"+tk3.ID, "")
	var tk3Detail ticketRes
	_ = json.Unmarshal(rec3After.Body.Bytes(), &tk3Detail)
	if tk3Detail.AheadCount != 1 {
		t.Fatalf("キャンセル後の3人目AheadCount=%d, want 1", tk3Detail.AheadCount)
	}

	// 5. 受付が1人目を呼び出し → 呼出中のキャンセルは409 → 診察完了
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

	// 6. 次の呼び出しはキャンセル済の2番を飛ばして3番を呼ぶ → 不在（no_show）にする
	recNext2 := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/tickets/next", "", "admin-token")
	var called3 ticketRes
	_ = json.Unmarshal(recNext2.Body.Bytes(), &called3)
	if recNext2.Code != http.StatusOK || called3.TicketNumber != 3 {
		t.Fatalf("3人目呼出が想定外: status=%d %+v", recNext2.Code, called3)
	}
	if rec := doAuthJSONRequest(t, router, http.MethodPatch, "/api/admin/tickets/"+tk3.ID+"/status", `{"status":"no_show"}`, "admin-token"); rec.Code != http.StatusOK {
		t.Fatalf("3人目不在更新: got %d, want 200", rec.Code)
	}

	// 7. 待機者がいなければ404
	if rec := doAuthJSONRequest(t, router, http.MethodPost, "/api/admin/tickets/next", "", "admin-token"); rec.Code != http.StatusNotFound {
		t.Fatalf("待機者なし呼出: got %d, want 404", rec.Code)
	}

	// 8. 管理者一覧取得（全件・status絞り込み）
	recList := doAuthJSONRequest(t, router, http.MethodGet, "/api/admin/tickets", "", "admin-token")
	var listRes struct {
		QueueDate string      `json:"queue_date"`
		Tickets   []ticketRes `json:"tickets"`
	}
	_ = json.Unmarshal(recList.Body.Bytes(), &listRes)
	if recList.Code != http.StatusOK || len(listRes.Tickets) != 3 {
		t.Fatalf("管理者一覧が想定外: status=%d count=%d", recList.Code, len(listRes.Tickets))
	}

	recDoneList := doAuthJSONRequest(t, router, http.MethodGet, "/api/admin/tickets?status=done", "", "admin-token")
	var doneListRes struct {
		Tickets []ticketRes `json:"tickets"`
	}
	_ = json.Unmarshal(recDoneList.Body.Bytes(), &doneListRes)
	if recDoneList.Code != http.StatusOK || len(doneListRes.Tickets) != 1 || doneListRes.Tickets[0].TicketNumber != 1 {
		t.Fatalf("done絞り込み一覧が想定外: %s", recDoneList.Body.String())
	}

	// 9. 診察完了済の患者（00001001）は同日再受付できる
	recRequeue := doJSONRequest(t, router, http.MethodPost, "/api/tickets", `{"patient_id":"00001001"}`)
	var tk4 ticketRes
	_ = json.Unmarshal(recRequeue.Body.Bytes(), &tk4)
	if recRequeue.Code != http.StatusCreated || tk4.TicketNumber != 4 {
		t.Fatalf("診察完了後の再受付が想定外: status=%d %+v", recRequeue.Code, tk4)
	}
}

func TestE2E_FullClinicWorkflow(t *testing.T) {
	t.Run("インメモリ実装で受付から呼出・完了・再受付までの一連フローが動作する", func(t *testing.T) {
		runFullClinicScenario(t, newMemoryRepo(), noopTxManager{})
	})

	t.Run("PostgreSQL実装で受付から呼出・完了・再受付までの一連フローが動作する", func(t *testing.T) {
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

		if _, err := pool.Exec(ctx, "TRUNCATE TABLE tickets, daily_counters"); err != nil {
			t.Fatalf("テーブル初期化に失敗: %v", err)
		}
		runFullClinicScenario(t, postgres.NewTicketRepository(pool), postgres.NewTxManager(pool))
	})
}
