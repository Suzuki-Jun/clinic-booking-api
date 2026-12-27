package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	domainsession "clinic-booking-api/internal/domain/session"
	domainticket "clinic-booking-api/internal/domain/ticket"
	"clinic-booking-api/internal/infrastructure/clock"
	"clinic-booking-api/internal/infrastructure/postgres"
)

func TestTicketAndSessionRepository_Integration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL が未設定のため PostgreSQL 統合テストをスキップします")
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

	repo := postgres.NewTicketRepository(pool)
	sessionRepo := postgres.NewSessionRepository(pool)
	txManager := postgres.NewTxManager(pool)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, clock.JSTLocation)
	today := domainticket.NewQueueDate(now)
	validator := domainticket.DefaultPatientIDValidator()

	t.Run("診療区分の開閉と同日同時オープン防止がDB制約込みで動作する", func(t *testing.T) {
		morning, _ := domainsession.NewClosed(today, domainsession.SessionMorning, now)
		_ = morning.Open(now)
		if err := sessionRepo.Save(ctx, morning); err != nil {
			t.Fatalf("morning Open保存に失敗: %v", err)
		}

		// 同日に morning を重複 Save しようとすると主キー制約違反で ErrSessionAlreadyOpen になる
		if err := sessionRepo.Save(ctx, morning); !errors.Is(err, domainsession.ErrSessionAlreadyOpen) {
			t.Errorf("got err %v, want ErrSessionAlreadyOpen", err)
		}

		// 同日に afternoon を同時 open しようとすると部分一意インデックスで拒否される
		afternoon, _ := domainsession.NewClosed(today, domainsession.SessionAfternoon, now)
		_ = afternoon.Open(now)
		if err := sessionRepo.Save(ctx, afternoon); !errors.Is(err, domainsession.ErrAnotherSessionAlreadyOpen) {
			t.Errorf("got err %v, want ErrAnotherSessionAlreadyOpen", err)
		}

		openSession, err := sessionRepo.FindOpenByDate(ctx, today)
		if err != nil || openSession.SessionType() != domainsession.SessionMorning {
			t.Fatalf("FindOpenByDateが想定外: %+v err=%v", openSession, err)
		}

		// Update で close -> 再 open できること
		_ = morning.Close(now.Add(time.Minute))
		if err := sessionRepo.Update(ctx, morning); err != nil {
			t.Fatalf("morning Close更新に失敗: %v", err)
		}
		_ = morning.Open(now.Add(2 * time.Minute))
		if err := sessionRepo.Update(ctx, morning); err != nil {
			t.Fatalf("morning 再Open更新に失敗: %v", err)
		}
	})

	t.Run("診療区分別採番と保存および同一区分アクティブ重複受付の防止が動作する", func(t *testing.T) {
		p1, _ := domainticket.NewPatientID("0001", validator)

		var savedID domainticket.TicketID
		err := txManager.WithinTx(ctx, func(txCtx context.Context) error {
			num, err := repo.NextTicketNumber(txCtx, today, domainsession.SessionMorning)
			if err != nil {
				return err
			}
			if num.Int() != 1 {
				t.Errorf("got number %d, want 1", num.Int())
			}
			tk, err := domainticket.NewTicket(domainticket.NewTicketID(), today, domainsession.SessionMorning, num, p1, now)
			if err != nil {
				return err
			}
			savedID = tk.ID()
			return repo.Save(txCtx, tk)
		})
		if err != nil {
			t.Fatalf("1件目の保存に失敗: %v", err)
		}

		// 同一区分でのDB部分一意インデックスによる重複防止
		num2, err := repo.NextTicketNumber(ctx, today, domainsession.SessionMorning)
		if err != nil {
			t.Fatalf("2件目の採番に失敗: %v", err)
		}
		dup, _ := domainticket.NewTicket(domainticket.NewTicketID(), today, domainsession.SessionMorning, num2, p1, now)
		if err := repo.Save(ctx, dup); !errors.Is(err, domainticket.ErrDuplicateActiveTicket) {
			t.Errorf("got err %v, want ErrDuplicateActiveTicket", err)
		}

		// 午後診は1番からリセットされ、同じ患者でも保存できる
		numAfternoon, err := repo.NextTicketNumber(ctx, today, domainsession.SessionAfternoon)
		if err != nil || numAfternoon.Int() != 1 {
			t.Fatalf("午後診の採番が想定外: num=%d err=%v", numAfternoon.Int(), err)
		}
		tkAfternoon, _ := domainticket.NewTicket(domainticket.NewTicketID(), today, domainsession.SessionAfternoon, numAfternoon, p1, now.Add(5*time.Hour))
		if err := repo.Save(ctx, tkAfternoon); err != nil {
			t.Fatalf("午後診の保存に失敗: %v", err)
		}

		loaded, err := repo.FindByID(ctx, savedID)
		if err != nil {
			t.Fatalf("FindByIDに失敗: %v", err)
		}
		if loaded.PatientID() != p1 || loaded.Session() != domainsession.SessionMorning || loaded.Number().Int() != 1 || loaded.Status() != domainticket.StatusWaiting {
			t.Errorf("復元結果が想定外: id=%s session=%s number=%d status=%s", loaded.ID(), loaded.Session(), loaded.Number().Int(), loaded.Status())
		}
	})

	t.Run("次の待機チケット呼び出しと一覧・待ち状況取得が動作する", func(t *testing.T) {
		p2, _ := domainticket.NewPatientID("0002", validator)
		num, _ := repo.NextTicketNumber(ctx, today, domainsession.SessionMorning)
		tk2, _ := domainticket.NewTicket(domainticket.NewTicketID(), today, domainsession.SessionMorning, num, p2, now.Add(time.Minute))
		if err := repo.Save(ctx, tk2); err != nil {
			t.Fatalf("2人目の保存に失敗: %v", err)
		}

		var called *domainticket.Ticket
		err := txManager.WithinTx(ctx, func(txCtx context.Context) error {
			tk, err := repo.FindNextWaitingForUpdate(txCtx, today, domainsession.SessionMorning)
			if err != nil {
				return err
			}
			if err := tk.Call(now.Add(2 * time.Minute)); err != nil {
				return err
			}
			if err := repo.Update(txCtx, tk); err != nil {
				return err
			}
			called = tk
			return nil
		})
		if err != nil {
			t.Fatalf("CallNextトランザクションに失敗: %v", err)
		}
		if called.Number().Int() != 1 || called.Status() != domainticket.StatusCalled {
			t.Errorf("呼出結果が想定外: number=%d status=%s", called.Number().Int(), called.Status())
		}

		qs, err := repo.GetQueueStatus(ctx, today, domainsession.SessionMorning)
		if err != nil {
			t.Fatalf("GetQueueStatusに失敗: %v", err)
		}
		if qs.WaitingCount != 1 || qs.CurrentNumber == nil || qs.CurrentNumber.Int() != 1 {
			t.Errorf("QueueStatusが想定外: %+v", qs)
		}
	})
}
