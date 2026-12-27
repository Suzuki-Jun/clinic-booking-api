package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appsession "clinic-booking-api/internal/application/session"
	appticket "clinic-booking-api/internal/application/ticket"
	domainsession "clinic-booking-api/internal/domain/session"
	domainticket "clinic-booking-api/internal/domain/ticket"
	presentationhttp "clinic-booking-api/internal/presentation/http"
	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type stubTicketUseCase struct {
	getQueueStatusFn func(ctx context.Context, rawSession string) (appticket.QueueStatusOutput, error)
	registerFn       func(ctx context.Context, input appticket.RegisterInput) (appticket.TicketDetailOutput, error)
	getByIDFn        func(ctx context.Context, rawID string) (appticket.TicketDetailOutput, error)
	cancelFn         func(ctx context.Context, rawID string) (appticket.TicketOutput, error)
	listAdminFn      func(ctx context.Context, input appticket.ListAdminInput) (appticket.AdminTicketListOutput, error)
	callNextFn       func(ctx context.Context, input appticket.CallNextInput) (appticket.TicketOutput, error)
	updateStatusFn   func(ctx context.Context, input appticket.UpdateStatusInput) (appticket.TicketOutput, error)
}

func (s *stubTicketUseCase) GetQueueStatus(ctx context.Context, rawSession string) (appticket.QueueStatusOutput, error) {
	return s.getQueueStatusFn(ctx, rawSession)
}

func (s *stubTicketUseCase) Register(ctx context.Context, input appticket.RegisterInput) (appticket.TicketDetailOutput, error) {
	return s.registerFn(ctx, input)
}

func (s *stubTicketUseCase) GetByID(ctx context.Context, rawID string) (appticket.TicketDetailOutput, error) {
	return s.getByIDFn(ctx, rawID)
}

func (s *stubTicketUseCase) Cancel(ctx context.Context, rawID string) (appticket.TicketOutput, error) {
	return s.cancelFn(ctx, rawID)
}

func (s *stubTicketUseCase) ListAdmin(ctx context.Context, input appticket.ListAdminInput) (appticket.AdminTicketListOutput, error) {
	return s.listAdminFn(ctx, input)
}

func (s *stubTicketUseCase) CallNext(ctx context.Context, input appticket.CallNextInput) (appticket.TicketOutput, error) {
	return s.callNextFn(ctx, input)
}

func (s *stubTicketUseCase) UpdateStatus(ctx context.Context, input appticket.UpdateStatusInput) (appticket.TicketOutput, error) {
	return s.updateStatusFn(ctx, input)
}

type stubSessionUseCase struct {
	listByDateFn func(ctx context.Context, rawDate string) (appsession.SessionListOutput, error)
	openFn       func(ctx context.Context, rawSessionType string) (appsession.SessionOutput, error)
	closeFn      func(ctx context.Context, rawSessionType string) (appsession.SessionOutput, error)
}

func (s *stubSessionUseCase) ListByDate(ctx context.Context, rawDate string) (appsession.SessionListOutput, error) {
	return s.listByDateFn(ctx, rawDate)
}

func (s *stubSessionUseCase) Open(ctx context.Context, rawSessionType string) (appsession.SessionOutput, error) {
	return s.openFn(ctx, rawSessionType)
}

func (s *stubSessionUseCase) Close(ctx context.Context, rawSessionType string) (appsession.SessionOutput, error) {
	return s.closeFn(ctx, rawSessionType)
}

func TestRouter_Health(t *testing.T) {
	router := presentationhttp.NewRouter(
		presentationhttp.NewTicketHandler(&stubTicketUseCase{}),
		presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
		newAdminStubVerifier(),
	)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON解析失敗: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("got body %v, want status=ok", body)
	}
}

func TestTicketHandler_RegisterTicket(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	now := time.Date(2026, 12, 10, 9, 30, 0, 0, jst)

	t.Run("正常に順番待ち登録できると201を返す", func(t *testing.T) {
		stub := &stubTicketUseCase{
			registerFn: func(_ context.Context, in appticket.RegisterInput) (appticket.TicketDetailOutput, error) {
				if in.PatientID != "0000123456" || in.Session != "morning" {
					t.Errorf("got input %+v, want patient_id=0000123456 session=morning", in)
				}
				return appticket.TicketDetailOutput{
					TicketOutput: appticket.TicketOutput{
						ID:           "550e8400-e29b-41d4-a716-446655440000",
						QueueDate:    "2026-12-10",
						Session:      "morning",
						TicketNumber: 1,
						PatientID:    "0000123456",
						Status:       "waiting",
						CreatedAt:    now,
						UpdatedAt:    now,
					},
					AheadCount: 0,
				}, nil
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(stub),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		req := httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewBufferString(`{"patient_id":"0000123456","session":"morning"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("got status %d, want 201: body=%s", rec.Code, rec.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("JSON解析失敗: %v", err)
		}
		if body["patient_id"] != "0000123456" || body["session"] != "morning" || body["ticket_number"] != float64(1) || body["ahead_count"] != float64(0) {
			t.Errorf("想定外のレスポンス: %v", body)
		}
	})

	t.Run("不正なJSONボディは400を返す", func(t *testing.T) {
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(&stubTicketUseCase{}),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		req := httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewBufferString(`{invalid`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got status %d, want 400", rec.Code)
		}
	})

	t.Run("受付終了エラーは409とRECEPTION_CLOSEDを返す", func(t *testing.T) {
		stub := &stubTicketUseCase{
			registerFn: func(_ context.Context, _ appticket.RegisterInput) (appticket.TicketDetailOutput, error) {
				return appticket.TicketDetailOutput{}, domainsession.ErrReceptionClosed
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(stub),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		req := httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewBufferString(`{"patient_id":"0001"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusConflict {
			t.Fatalf("got status %d, want 409", rec.Code)
		}
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body.Error.Code != "RECEPTION_CLOSED" {
			t.Errorf("got code %q, want RECEPTION_CLOSED", body.Error.Code)
		}
	})

	t.Run("同一区分重複受付エラーは409とDUPLICATE_ACTIVE_TICKETを返す", func(t *testing.T) {
		stub := &stubTicketUseCase{
			registerFn: func(_ context.Context, _ appticket.RegisterInput) (appticket.TicketDetailOutput, error) {
				return appticket.TicketDetailOutput{}, domainticket.ErrDuplicateActiveTicket
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(stub),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		req := httptest.NewRequest(http.MethodPost, "/api/tickets", bytes.NewBufferString(`{"patient_id":"0001"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusConflict {
			t.Fatalf("got status %d, want 409", rec.Code)
		}
		var body struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("JSON解析失敗: %v", err)
		}
		if body.Error.Code != "DUPLICATE_ACTIVE_TICKET" {
			t.Errorf("got code %q, want DUPLICATE_ACTIVE_TICKET", body.Error.Code)
		}
	})
}

func TestTicketHandler_EndpointsAndErrors(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	now := time.Date(2026, 12, 10, 9, 30, 0, 0, jst)

	t.Run("待ち状況取得で呼び出し中が0件でもcalling_numbersが空配列で返る", func(t *testing.T) {
		morning := "morning"
		stub := &stubTicketUseCase{
			getQueueStatusFn: func(_ context.Context, rawSession string) (appticket.QueueStatusOutput, error) {
				if rawSession != "morning" {
					t.Errorf("got session %q, want morning", rawSession)
				}
				return appticket.QueueStatusOutput{
					QueueDate:       "2026-12-10",
					Session:         &morning,
					ReceptionStatus: "open",
					WaitingCount:    3,
					CurrentNumber:   nil,
					CallingNumbers:  []int{},
				}, nil
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(stub),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		req := httptest.NewRequest(http.MethodGet, "/api/queue/status?session=morning", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("got status %d, want 200", rec.Code)
		}
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body["current_number"] != nil || body["reception_status"] != "open" || body["session"] != "morning" {
			t.Errorf("想定外のレスポンス: %v", body)
		}
		calling, ok := body["calling_numbers"].([]any)
		if !ok || len(calling) != 0 {
			t.Errorf("got calling_numbers %v, want empty array", body["calling_numbers"])
		}
	})

	t.Run("次の患者呼び出しでJSONボディ・クエリ指定・不正JSONを適切に処理する", func(t *testing.T) {
		var capturedSession string
		stub := &stubTicketUseCase{
			callNextFn: func(_ context.Context, in appticket.CallNextInput) (appticket.TicketOutput, error) {
				capturedSession = in.Session
				return appticket.TicketOutput{
					ID:           "550e8400-e29b-41d4-a716-446655440000",
					QueueDate:    "2026-12-10",
					Session:      in.Session,
					TicketNumber: 1,
					PatientID:    "0001",
					Status:       "called",
					CreatedAt:    now,
					UpdatedAt:    now,
				}, nil
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(stub),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		// JSONボディ指定
		reqBody := httptest.NewRequest(http.MethodPost, "/api/admin/tickets/next", bytes.NewBufferString(`{"session":"morning"}`))
		reqBody.Header.Set("Content-Type", "application/json")
		reqBody.Header.Set("Authorization", "Bearer admin-token")
		recBody := httptest.NewRecorder()
		router.ServeHTTP(recBody, reqBody)
		if recBody.Code != http.StatusOK || capturedSession != "morning" {
			t.Fatalf("JSONボディ指定: status=%d session=%q", recBody.Code, capturedSession)
		}

		// クエリパラメータ指定
		reqQuery := httptest.NewRequest(http.MethodPost, "/api/admin/tickets/next?session=afternoon", nil)
		reqQuery.Header.Set("Authorization", "Bearer admin-token")
		recQuery := httptest.NewRecorder()
		router.ServeHTTP(recQuery, reqQuery)
		if recQuery.Code != http.StatusOK || capturedSession != "afternoon" {
			t.Fatalf("クエリ指定: status=%d session=%q", recQuery.Code, capturedSession)
		}

		// 不正JSONは400
		reqBad := httptest.NewRequest(http.MethodPost, "/api/admin/tickets/next", bytes.NewBufferString(`{invalid`))
		reqBad.Header.Set("Content-Type", "application/json")
		reqBad.Header.Set("Authorization", "Bearer admin-token")
		recBad := httptest.NewRecorder()
		router.ServeHTTP(recBad, reqBad)
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("不正JSON: got status %d, want 400", recBad.Code)
		}
	})

	t.Run("次の患者呼び出しで待機者なしは404とNO_WAITING_TICKETSを返す", func(t *testing.T) {
		stub := &stubTicketUseCase{
			callNextFn: func(_ context.Context, _ appticket.CallNextInput) (appticket.TicketOutput, error) {
				return appticket.TicketOutput{}, domainticket.ErrNoWaitingTickets
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(stub),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		req := httptest.NewRequest(http.MethodPost, "/api/admin/tickets/next", nil)
		req.Header.Set("Authorization", "Bearer admin-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("got status %d, want 404", rec.Code)
		}
	})

	t.Run("管理者一覧取得でクエリパラメータがユースケースに渡される", func(t *testing.T) {
		var captured appticket.ListAdminInput
		stub := &stubTicketUseCase{
			listAdminFn: func(_ context.Context, in appticket.ListAdminInput) (appticket.AdminTicketListOutput, error) {
				captured = in
				return appticket.AdminTicketListOutput{
					QueueDate: "2026-12-10",
					Tickets: []appticket.TicketOutput{
						{
							ID:           "550e8400-e29b-41d4-a716-446655440000",
							QueueDate:    "2026-12-10",
							Session:      "morning",
							TicketNumber: 1,
							PatientID:    "0001",
							Status:       "waiting",
							CreatedAt:    now,
							UpdatedAt:    now,
						},
					},
				}, nil
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(stub),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		req := httptest.NewRequest(http.MethodGet, "/api/admin/tickets?date=2026-12-10&session=morning&status=waiting", nil)
		req.Header.Set("Authorization", "Bearer admin-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("got status %d, want 200", rec.Code)
		}
		if captured.Date != "2026-12-10" || captured.Session != "morning" || captured.Status != "waiting" {
			t.Errorf("クエリパラメータが正しく渡っていない: %+v", captured)
		}
	})

	t.Run("ステータス更新で不正遷移は409を返し想定外エラーは500で詳細を漏らさない", func(t *testing.T) {
		stub := &stubTicketUseCase{
			updateStatusFn: func(_ context.Context, _ appticket.UpdateStatusInput) (appticket.TicketOutput, error) {
				return appticket.TicketOutput{}, domainticket.ErrInvalidStatusTransition
			},
			cancelFn: func(_ context.Context, _ string) (appticket.TicketOutput, error) {
				return appticket.TicketOutput{}, errors.New("secret db connection error")
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(stub),
			presentationhttp.NewSessionHandler(&stubSessionUseCase{}),
			newAdminStubVerifier(),
		)

		req := httptest.NewRequest(http.MethodPatch, "/api/admin/tickets/550e8400-e29b-41d4-a716-446655440000/status", bytes.NewBufferString(`{"status":"done"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer admin-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("got status %d, want 409", rec.Code)
		}

		req500 := httptest.NewRequest(http.MethodPost, "/api/tickets/550e8400-e29b-41d4-a716-446655440000/cancel", nil)
		rec500 := httptest.NewRecorder()
		router.ServeHTTP(rec500, req500)
		if rec500.Code != http.StatusInternalServerError {
			t.Fatalf("got status %d, want 500", rec500.Code)
		}
		if bytes.Contains(rec500.Body.Bytes(), []byte("secret db connection error")) {
			t.Error("500レスポンスに内部エラーの詳細が漏れている")
		}
	})
}

func TestSessionHandler_Endpoints(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, jst)

	t.Run("管理者が受付開始・終了・一覧取得を呼べる", func(t *testing.T) {
		stub := &stubSessionUseCase{
			listByDateFn: func(_ context.Context, rawDate string) (appsession.SessionListOutput, error) {
				if rawDate != "2026-12-10" {
					t.Errorf("got date %q, want 2026-12-10", rawDate)
				}
				return appsession.SessionListOutput{
					QueueDate: "2026-12-10",
					Sessions: []appsession.SessionOutput{
						{QueueDate: "2026-12-10", Session: "morning", Status: "open", OpenedAt: &now, UpdatedAt: &now},
						{QueueDate: "2026-12-10", Session: "afternoon", Status: "closed"},
					},
				}, nil
			},
			openFn: func(_ context.Context, st string) (appsession.SessionOutput, error) {
				if st == "afternoon" {
					return appsession.SessionOutput{}, domainsession.ErrAnotherSessionAlreadyOpen
				}
				return appsession.SessionOutput{QueueDate: "2026-12-10", Session: st, Status: "open", OpenedAt: &now, UpdatedAt: &now}, nil
			},
			closeFn: func(_ context.Context, st string) (appsession.SessionOutput, error) {
				return appsession.SessionOutput{QueueDate: "2026-12-10", Session: st, Status: "closed", ClosedAt: &now, UpdatedAt: &now}, nil
			},
		}
		router := presentationhttp.NewRouter(
			presentationhttp.NewTicketHandler(&stubTicketUseCase{}),
			presentationhttp.NewSessionHandler(stub),
			newAdminStubVerifier(),
		)

		reqOpen := httptest.NewRequest(http.MethodPost, "/api/admin/sessions/open", bytes.NewBufferString(`{"session":"morning"}`))
		reqOpen.Header.Set("Content-Type", "application/json")
		reqOpen.Header.Set("Authorization", "Bearer admin-token")
		recOpen := httptest.NewRecorder()
		router.ServeHTTP(recOpen, reqOpen)
		if recOpen.Code != http.StatusOK {
			t.Fatalf("open: got %d, want 200", recOpen.Code)
		}

		reqConflict := httptest.NewRequest(http.MethodPost, "/api/admin/sessions/open", bytes.NewBufferString(`{"session":"afternoon"}`))
		reqConflict.Header.Set("Content-Type", "application/json")
		reqConflict.Header.Set("Authorization", "Bearer admin-token")
		recConflict := httptest.NewRecorder()
		router.ServeHTTP(recConflict, reqConflict)
		if recConflict.Code != http.StatusConflict {
			t.Fatalf("open conflict: got %d, want 409", recConflict.Code)
		}

		reqList := httptest.NewRequest(http.MethodGet, "/api/admin/sessions?date=2026-12-10", nil)
		reqList.Header.Set("Authorization", "Bearer admin-token")
		recList := httptest.NewRecorder()
		router.ServeHTTP(recList, reqList)
		if recList.Code != http.StatusOK {
			t.Fatalf("list: got %d, want 200", recList.Code)
		}

		reqClose := httptest.NewRequest(http.MethodPost, "/api/admin/sessions/close", bytes.NewBufferString(`{"session":"morning"}`))
		reqClose.Header.Set("Content-Type", "application/json")
		reqClose.Header.Set("Authorization", "Bearer admin-token")
		recClose := httptest.NewRecorder()
		router.ServeHTTP(recClose, reqClose)
		if recClose.Code != http.StatusOK {
			t.Fatalf("close: got %d, want 200", recClose.Code)
		}
	})
}
