package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	domainticket "clinic-booking-api/internal/domain/ticket"
	"clinic-booking-api/internal/infrastructure/clock"
	"clinic-booking-api/internal/infrastructure/postgres"
)

func TestTicketRepository_Integration(t *testing.T) {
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

	// テスト用テーブルを初期化
	if _, err := pool.Exec(ctx, "TRUNCATE TABLE tickets, daily_counters"); err != nil {
		t.Fatalf("テーブル初期化に失敗: %v", err)
	}

	repo := postgres.NewTicketRepository(pool)
	txManager := postgres.NewTxManager(pool)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, clock.JSTLocation)
	today := domainticket.NewQueueDate(now)
	validator := domainticket.DefaultPatientIDValidator()

	t.Run("日別採番と保存および同日アクティブ重複受付の防止が動作する", func(t *testing.T) {
		p1, _ := domainticket.NewPatientID("0001", validator)

		var savedID domainticket.TicketID
		err := txManager.WithinTx(ctx, func(txCtx context.Context) error {
			num, err := repo.NextTicketNumber(txCtx, today)
			if err != nil {
				return err
			}
			if num.Int() != 1 {
				t.Errorf("got number %d, want 1", num.Int())
			}
			tk, err := domainticket.NewTicket(domainticket.NewTicketID(), today, num, p1, now)
			if err != nil {
				return err
			}
			savedID = tk.ID()
			return repo.Save(txCtx, tk)
		})
		if err != nil {
			t.Fatalf("1件目の保存に失敗: %v", err)
		}

		// DBの部分一意インデックスによる重複防止を直接検証
		num2, err := repo.NextTicketNumber(ctx, today)
		if err != nil {
			t.Fatalf("2件目の採番に失敗: %v", err)
		}
		dup, _ := domainticket.NewTicket(domainticket.NewTicketID(), today, num2, p1, now)
		if err := repo.Save(ctx, dup); !errors.Is(err, domainticket.ErrDuplicateActiveTicket) {
			t.Errorf("got err %v, want ErrDuplicateActiveTicket", err)
		}

		loaded, err := repo.FindByID(ctx, savedID)
		if err != nil {
			t.Fatalf("FindByIDに失敗: %v", err)
		}
		if loaded.PatientID() != p1 || loaded.Number().Int() != 1 || loaded.Status() != domainticket.StatusWaiting {
			t.Errorf("復元結果が想定外: id=%s number=%d status=%s", loaded.ID(), loaded.Number().Int(), loaded.Status())
		}
	})

	t.Run("次の待機チケット呼び出しと一覧・待ち状況取得が動作する", func(t *testing.T) {
		p2, _ := domainticket.NewPatientID("0002", validator)
		num, _ := repo.NextTicketNumber(ctx, today)
		tk2, _ := domainticket.NewTicket(domainticket.NewTicketID(), today, num, p2, now.Add(time.Minute))
		if err := repo.Save(ctx, tk2); err != nil {
			t.Fatalf("2人目の保存に失敗: %v", err)
		}

		var called *domainticket.Ticket
		err := txManager.WithinTx(ctx, func(txCtx context.Context) error {
			tk, err := repo.FindNextWaitingForUpdate(txCtx, today)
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

		qs, err := repo.GetQueueStatus(ctx, today)
		if err != nil {
			t.Fatalf("GetQueueStatusに失敗: %v", err)
		}
		if qs.WaitingCount != 1 || qs.CurrentNumber == nil || qs.CurrentNumber.Int() != 1 {
			t.Errorf("QueueStatusが想定外: %+v", qs)
		}
	})
}
