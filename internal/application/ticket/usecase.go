package ticket

import (
	"context"
	"strings"

	"clinic-booking-api/internal/application"
	"clinic-booking-api/internal/domain"
	domainticket "clinic-booking-api/internal/domain/ticket"
)

// UseCase は順番待ちチケットに関するアプリケーションユースケースを提供する。
// ビジネスルール自体は domain 層に委譲し、トランザクション境界と協調処理を担う。
type UseCase struct {
	repo               domainticket.Repository
	txManager          application.TransactionManager
	clock              domain.Clock
	patientIDValidator domainticket.PatientIDValidator
}

// NewUseCase は Ticket ユースケースを生成する。
func NewUseCase(
	repo domainticket.Repository,
	txManager application.TransactionManager,
	clock domain.Clock,
	patientIDValidator domainticket.PatientIDValidator,
) *UseCase {
	if patientIDValidator == nil {
		patientIDValidator = domainticket.DefaultPatientIDValidator()
	}
	return &UseCase{
		repo:               repo,
		txManager:          txManager,
		clock:              clock,
		patientIDValidator: patientIDValidator,
	}
}

// GetQueueStatus は当日の待ち人数と呼び出し中の整理番号を取得する。
func (u *UseCase) GetQueueStatus(ctx context.Context) (QueueStatusOutput, error) {
	today := domainticket.NewQueueDate(u.clock.Now())

	status, err := u.repo.GetQueueStatus(ctx, today)
	if err != nil {
		return QueueStatusOutput{}, err
	}

	var currentNumber *int
	if status.CurrentNumber != nil {
		n := status.CurrentNumber.Int()
		currentNumber = &n
	}

	callingNumbers := make([]int, 0, len(status.CallingNumbers))
	for _, n := range status.CallingNumbers {
		callingNumbers = append(callingNumbers, n.Int())
	}

	return QueueStatusOutput{
		QueueDate:      status.QueueDate.String(),
		WaitingCount:   status.WaitingCount,
		CurrentNumber:  currentNumber,
		CallingNumbers: callingNumbers,
	}, nil
}

// Register は患者の順番待ちを登録し、整理番号を発行する。
func (u *UseCase) Register(ctx context.Context, input RegisterInput) (TicketDetailOutput, error) {
	patientID, err := domainticket.NewPatientID(input.PatientID, u.patientIDValidator)
	if err != nil {
		return TicketDetailOutput{}, err
	}

	var created *domainticket.Ticket
	var aheadCount int

	err = u.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		now := u.clock.Now()
		today := domainticket.NewQueueDate(now)

		exists, err := u.repo.ExistsActiveByPatientID(txCtx, today, patientID)
		if err != nil {
			return err
		}
		if exists {
			return domainticket.ErrDuplicateActiveTicket
		}

		number, err := u.repo.NextTicketNumber(txCtx, today)
		if err != nil {
			return err
		}

		tk, err := domainticket.NewTicket(
			domainticket.NewTicketID(),
			today,
			number,
			patientID,
			now,
		)
		if err != nil {
			return err
		}

		if err := u.repo.Save(txCtx, tk); err != nil {
			return err
		}

		ahead, err := u.repo.CountAhead(txCtx, today, number)
		if err != nil {
			return err
		}

		created = tk
		aheadCount = ahead
		return nil
	})
	if err != nil {
		return TicketDetailOutput{}, err
	}

	return TicketDetailOutput{
		TicketOutput: toTicketOutput(created),
		AheadCount:   aheadCount,
	}, nil
}

// GetByID は指定IDのチケットと、自分より前に待機している人数を取得する。
func (u *UseCase) GetByID(ctx context.Context, rawID string) (TicketDetailOutput, error) {
	id, err := domainticket.ParseTicketID(rawID)
	if err != nil {
		return TicketDetailOutput{}, err
	}

	tk, err := u.repo.FindByID(ctx, id)
	if err != nil {
		return TicketDetailOutput{}, err
	}

	aheadCount := 0
	if tk.Status() == domainticket.StatusWaiting {
		aheadCount, err = u.repo.CountAhead(ctx, tk.QueueDate(), tk.Number())
		if err != nil {
			return TicketDetailOutput{}, err
		}
	}

	return TicketDetailOutput{
		TicketOutput: toTicketOutput(tk),
		AheadCount:   aheadCount,
	}, nil
}

// Cancel は待機中のチケットをキャンセルする。
func (u *UseCase) Cancel(ctx context.Context, rawID string) (TicketOutput, error) {
	id, err := domainticket.ParseTicketID(rawID)
	if err != nil {
		return TicketOutput{}, err
	}

	var updated *domainticket.Ticket
	err = u.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		tk, err := u.repo.FindByIDForUpdate(txCtx, id)
		if err != nil {
			return err
		}

		if err := tk.Cancel(u.clock.Now()); err != nil {
			return err
		}

		if err := u.repo.Update(txCtx, tk); err != nil {
			return err
		}

		updated = tk
		return nil
	})
	if err != nil {
		return TicketOutput{}, err
	}

	return toTicketOutput(updated), nil
}

// ListAdmin は管理画面向けに受付一覧を整理番号昇順で取得する。
func (u *UseCase) ListAdmin(ctx context.Context, input ListAdminInput) (AdminTicketListOutput, error) {
	var date domainticket.QueueDate
	if strings.TrimSpace(input.Date) == "" {
		date = domainticket.NewQueueDate(u.clock.Now())
	} else {
		parsed, err := domainticket.ParseQueueDate(input.Date)
		if err != nil {
			return AdminTicketListOutput{}, err
		}
		date = parsed
	}

	var statusFilter *domainticket.Status
	if strings.TrimSpace(input.Status) != "" {
		parsed, err := domainticket.ParseStatus(input.Status)
		if err != nil {
			return AdminTicketListOutput{}, err
		}
		statusFilter = &parsed
	}

	tickets, err := u.repo.List(ctx, domainticket.ListFilter{
		QueueDate: date,
		Status:    statusFilter,
	})
	if err != nil {
		return AdminTicketListOutput{}, err
	}

	items := make([]TicketOutput, 0, len(tickets))
	for _, tk := range tickets {
		items = append(items, toTicketOutput(tk))
	}

	return AdminTicketListOutput{
		QueueDate: date.String(),
		Tickets:   items,
	}, nil
}

// CallNext は当日で最も番号の若い待機中患者を呼び出す。
func (u *UseCase) CallNext(ctx context.Context) (TicketOutput, error) {
	var called *domainticket.Ticket

	err := u.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		now := u.clock.Now()
		today := domainticket.NewQueueDate(now)

		tk, err := u.repo.FindNextWaitingForUpdate(txCtx, today)
		if err != nil {
			return err
		}

		if err := tk.Call(now); err != nil {
			return err
		}

		if err := u.repo.Update(txCtx, tk); err != nil {
			return err
		}

		called = tk
		return nil
	})
	if err != nil {
		return TicketOutput{}, err
	}

	return toTicketOutput(called), nil
}

// UpdateStatus は管理者操作で指定チケットのステータスを遷移させる。
func (u *UseCase) UpdateStatus(ctx context.Context, input UpdateStatusInput) (TicketOutput, error) {
	id, err := domainticket.ParseTicketID(input.TicketID)
	if err != nil {
		return TicketOutput{}, err
	}

	nextStatus, err := domainticket.ParseStatus(input.Status)
	if err != nil {
		return TicketOutput{}, err
	}

	var updated *domainticket.Ticket
	err = u.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		tk, err := u.repo.FindByIDForUpdate(txCtx, id)
		if err != nil {
			return err
		}

		if err := tk.TransitionTo(nextStatus, u.clock.Now()); err != nil {
			return err
		}

		if err := u.repo.Update(txCtx, tk); err != nil {
			return err
		}

		updated = tk
		return nil
	})
	if err != nil {
		return TicketOutput{}, err
	}

	return toTicketOutput(updated), nil
}
