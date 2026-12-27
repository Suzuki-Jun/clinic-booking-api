package session

import (
	"context"
	"errors"
	"strings"

	"clinic-booking-api/internal/application"
	"clinic-booking-api/internal/domain"
	domainsession "clinic-booking-api/internal/domain/session"
)

// UseCase は診療区分の受付開始・終了および状態参照を担うアプリケーションユースケース。
type UseCase struct {
	repo      domainsession.Repository
	txManager application.TransactionManager
	clock     domain.Clock
}

// NewUseCase は Session ユースケースを生成する。
func NewUseCase(
	repo domainsession.Repository,
	txManager application.TransactionManager,
	clock domain.Clock,
) *UseCase {
	return &UseCase{
		repo:      repo,
		txManager: txManager,
		clock:     clock,
	}
}

// ListByDate は指定日（省略時は当日）の午前診・午後診の受付状態一覧を返す。
// DB に未登録の区分はデフォルトの closed 状態として補完する。
func (u *UseCase) ListByDate(ctx context.Context, rawDate string) (SessionListOutput, error) {
	var date domain.QueueDate
	if strings.TrimSpace(rawDate) == "" {
		date = domain.NewQueueDate(u.clock.Now())
	} else {
		parsed, err := domain.ParseQueueDate(rawDate)
		if err != nil {
			return SessionListOutput{}, err
		}
		date = parsed
	}

	persisted, err := u.repo.FindByDate(ctx, date)
	if err != nil {
		return SessionListOutput{}, err
	}

	byType := make(map[domainsession.SessionType]*domainsession.ReceptionSession, len(persisted))
	for _, s := range persisted {
		byType[s.SessionType()] = s
	}

	items := make([]SessionOutput, 0, len(domainsession.AllSessionTypes()))
	for _, st := range domainsession.AllSessionTypes() {
		if existing, ok := byType[st]; ok {
			items = append(items, toSessionOutput(existing))
		} else {
			items = append(items, SessionOutput{
				QueueDate: date.String(),
				Session:   st.String(),
				Status:    domainsession.StatusClosed.String(),
			})
		}
	}

	return SessionListOutput{
		QueueDate: date.String(),
		Sessions:  items,
	}, nil
}

// Open は当日の指定診療区分の受付を開始する。
func (u *UseCase) Open(ctx context.Context, rawSessionType string) (SessionOutput, error) {
	sessionType, err := domainsession.ParseSessionType(rawSessionType)
	if err != nil {
		return SessionOutput{}, err
	}

	var opened *domainsession.ReceptionSession
	err = u.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		now := u.clock.Now()
		today := domain.NewQueueDate(now)

		openSession, err := u.repo.FindOpenByDate(txCtx, today)
		if err != nil && !errors.Is(err, domainsession.ErrNoOpenSession) {
			return err
		}
		if openSession != nil {
			if openSession.SessionType() == sessionType {
				return domainsession.ErrSessionAlreadyOpen
			}
			return domainsession.ErrAnotherSessionAlreadyOpen
		}

		s, err := u.repo.FindByDateAndTypeForUpdate(txCtx, today, sessionType)
		isNew := false
		if errors.Is(err, domainsession.ErrSessionNotFound) {
			isNew = true
			s, err = domainsession.NewClosed(today, sessionType, now)
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}

		if err := s.Open(now); err != nil {
			return err
		}

		if isNew {
			if err := u.repo.Save(txCtx, s); err != nil {
				return err
			}
		} else {
			if err := u.repo.Update(txCtx, s); err != nil {
				return err
			}
		}

		opened = s
		return nil
	})
	if err != nil {
		return SessionOutput{}, err
	}

	return toSessionOutput(opened), nil
}

// Close は当日の指定診療区分の受付を終了する。
func (u *UseCase) Close(ctx context.Context, rawSessionType string) (SessionOutput, error) {
	sessionType, err := domainsession.ParseSessionType(rawSessionType)
	if err != nil {
		return SessionOutput{}, err
	}

	var closed *domainsession.ReceptionSession
	err = u.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		now := u.clock.Now()
		today := domain.NewQueueDate(now)

		s, err := u.repo.FindByDateAndTypeForUpdate(txCtx, today, sessionType)
		if errors.Is(err, domainsession.ErrSessionNotFound) {
			return domainsession.ErrSessionAlreadyClosed
		}
		if err != nil {
			return err
		}

		if err := s.Close(now); err != nil {
			return err
		}

		if err := u.repo.Update(txCtx, s); err != nil {
			return err
		}

		closed = s
		return nil
	})
	if err != nil {
		return SessionOutput{}, err
	}

	return toSessionOutput(closed), nil
}
