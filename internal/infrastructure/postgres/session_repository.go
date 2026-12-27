package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"clinic-booking-api/internal/domain"
	domainsession "clinic-booking-api/internal/domain/session"
	"clinic-booking-api/internal/infrastructure/clock"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	constraintSessionPrimaryKey    = "reception_sessions_pkey"
	constraintOneOpenSessionPerDay = "uq_reception_sessions_one_open_per_day"
)

var _ domainsession.Repository = (*SessionRepository)(nil)

// SessionRepository は PostgreSQL（pgx/v5）による ReceptionSession リポジトリ実装。
type SessionRepository struct {
	pool *pgxpool.Pool
}

// NewSessionRepository は SessionRepository を生成する。
func NewSessionRepository(pool *pgxpool.Pool) *SessionRepository {
	return &SessionRepository{pool: pool}
}

func (r *SessionRepository) Save(ctx context.Context, s *domainsession.ReceptionSession) error {
	const query = `
		INSERT INTO reception_sessions (
			queue_date, session_type, status, opened_at, closed_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6)
	`
	_, err := getQuerier(ctx, r.pool).Exec(
		ctx,
		query,
		s.QueueDate().String(),
		s.SessionType().String(),
		s.Status().String(),
		s.OpenedAt(),
		s.ClosedAt(),
		s.UpdatedAt(),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgErrCodeUniqueViolation {
			switch pgErr.ConstraintName {
			case constraintOneOpenSessionPerDay:
				return domainsession.ErrAnotherSessionAlreadyOpen
			case constraintSessionPrimaryKey:
				return domainsession.ErrSessionAlreadyOpen
			}
		}
		return fmt.Errorf("診療区分の保存に失敗しました: %w", err)
	}
	return nil
}

func (r *SessionRepository) Update(ctx context.Context, s *domainsession.ReceptionSession) error {
	const query = `
		UPDATE reception_sessions
		SET status = $1,
		    opened_at = $2,
		    closed_at = $3,
		    updated_at = $4
		WHERE queue_date = $5
		  AND session_type = $6
	`
	tag, err := getQuerier(ctx, r.pool).Exec(
		ctx,
		query,
		s.Status().String(),
		s.OpenedAt(),
		s.ClosedAt(),
		s.UpdatedAt(),
		s.QueueDate().String(),
		s.SessionType().String(),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgErrCodeUniqueViolation && pgErr.ConstraintName == constraintOneOpenSessionPerDay {
			return domainsession.ErrAnotherSessionAlreadyOpen
		}
		return fmt.Errorf("診療区分の更新に失敗しました: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domainsession.ErrSessionNotFound
	}
	return nil
}

func (r *SessionRepository) FindByDate(ctx context.Context, date domain.QueueDate) ([]*domainsession.ReceptionSession, error) {
	const query = `
		SELECT to_char(queue_date, 'YYYY-MM-DD'), session_type, status, opened_at, closed_at, updated_at
		FROM reception_sessions
		WHERE queue_date = $1
		ORDER BY CASE session_type WHEN 'morning' THEN 1 WHEN 'afternoon' THEN 2 ELSE 3 END ASC
	`
	rows, err := getQuerier(ctx, r.pool).Query(ctx, query, date.String())
	if err != nil {
		return nil, fmt.Errorf("診療区分一覧の取得に失敗しました: %w", err)
	}
	defer rows.Close()

	result := make([]*domainsession.ReceptionSession, 0, 2)
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("診療区分一覧の読み込みに失敗しました: %w", err)
		}
		result = append(result, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("診療区分一覧の読み込み中にエラーが発生しました: %w", err)
	}
	return result, nil
}

func (r *SessionRepository) FindByDateAndType(
	ctx context.Context,
	date domain.QueueDate,
	sessionType domainsession.SessionType,
) (*domainsession.ReceptionSession, error) {
	return r.findByDateAndType(ctx, date, sessionType, "")
}

func (r *SessionRepository) FindByDateAndTypeForShare(
	ctx context.Context,
	date domain.QueueDate,
	sessionType domainsession.SessionType,
) (*domainsession.ReceptionSession, error) {
	return r.findByDateAndType(ctx, date, sessionType, "FOR SHARE")
}

func (r *SessionRepository) FindByDateAndTypeForUpdate(
	ctx context.Context,
	date domain.QueueDate,
	sessionType domainsession.SessionType,
) (*domainsession.ReceptionSession, error) {
	return r.findByDateAndType(ctx, date, sessionType, "FOR UPDATE")
}

func (r *SessionRepository) findByDateAndType(
	ctx context.Context,
	date domain.QueueDate,
	sessionType domainsession.SessionType,
	lockClause string,
) (*domainsession.ReceptionSession, error) {
	query := `
		SELECT to_char(queue_date, 'YYYY-MM-DD'), session_type, status, opened_at, closed_at, updated_at
		FROM reception_sessions
		WHERE queue_date = $1
		  AND session_type = $2
	`
	if lockClause != "" {
		query += " " + lockClause
	}
	row := getQuerier(ctx, r.pool).QueryRow(ctx, query, date.String(), sessionType.String())
	s, err := scanSession(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainsession.ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("診療区分の取得に失敗しました: %w", err)
	}
	return s, nil
}

func (r *SessionRepository) FindOpenByDate(ctx context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	return r.findOpenByDate(ctx, date, "")
}

func (r *SessionRepository) FindOpenByDateForShare(ctx context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	return r.findOpenByDate(ctx, date, "FOR SHARE")
}

func (r *SessionRepository) findOpenByDate(
	ctx context.Context,
	date domain.QueueDate,
	lockClause string,
) (*domainsession.ReceptionSession, error) {
	query := `
		SELECT to_char(queue_date, 'YYYY-MM-DD'), session_type, status, opened_at, closed_at, updated_at
		FROM reception_sessions
		WHERE queue_date = $1
		  AND status = 'open'
		LIMIT 1
	`
	if lockClause != "" {
		query += " " + lockClause
	}
	row := getQuerier(ctx, r.pool).QueryRow(ctx, query, date.String())
	s, err := scanSession(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainsession.ErrNoOpenSession
	}
	if err != nil {
		return nil, fmt.Errorf("受付中診療区分の取得に失敗しました: %w", err)
	}
	return s, nil
}

func (r *SessionRepository) FindLatestByDate(ctx context.Context, date domain.QueueDate) (*domainsession.ReceptionSession, error) {
	const query = `
		SELECT to_char(queue_date, 'YYYY-MM-DD'), session_type, status, opened_at, closed_at, updated_at
		FROM reception_sessions
		WHERE queue_date = $1
		ORDER BY updated_at DESC, CASE session_type WHEN 'afternoon' THEN 1 WHEN 'morning' THEN 2 ELSE 3 END ASC
		LIMIT 1
	`
	row := getQuerier(ctx, r.pool).QueryRow(ctx, query, date.String())
	s, err := scanSession(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainsession.ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("最新の診療区分取得に失敗しました: %w", err)
	}
	return s, nil
}

func scanSession(scanner rowScanner) (*domainsession.ReceptionSession, error) {
	var (
		rawDate    string
		rawSession string
		rawStatus  string
		openedAt   *time.Time
		closedAt   *time.Time
		updatedAt  time.Time
	)

	if err := scanner.Scan(
		&rawDate,
		&rawSession,
		&rawStatus,
		&openedAt,
		&closedAt,
		&updatedAt,
	); err != nil {
		return nil, err
	}

	date, err := domain.ParseQueueDate(rawDate)
	if err != nil {
		return nil, err
	}
	sessionType, err := domainsession.ParseSessionType(rawSession)
	if err != nil {
		return nil, err
	}
	status, err := domainsession.ParseReceptionStatus(rawStatus)
	if err != nil {
		return nil, err
	}

	var openedJST, closedJST *time.Time
	if openedAt != nil {
		t := openedAt.In(clock.JSTLocation)
		openedJST = &t
	}
	if closedAt != nil {
		t := closedAt.In(clock.JSTLocation)
		closedJST = &t
	}

	return domainsession.Reconstruct(
		date,
		sessionType,
		status,
		openedJST,
		closedJST,
		updatedAt.In(clock.JSTLocation),
	)
}
