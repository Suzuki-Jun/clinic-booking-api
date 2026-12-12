package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	domainticket "clinic-booking-api/internal/domain/ticket"
	"clinic-booking-api/internal/infrastructure/clock"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	pgErrCodeUniqueViolation      = "23505"
	constraintActivePatientPerDay = "uq_tickets_active_patient_per_day"
)

var _ domainticket.Repository = (*TicketRepository)(nil)

// TicketRepository は PostgreSQL（pgx/v5）による Ticket リポジトリ実装。
type TicketRepository struct {
	pool *pgxpool.Pool
}

// NewTicketRepository は TicketRepository を生成する。
func NewTicketRepository(pool *pgxpool.Pool) *TicketRepository {
	return &TicketRepository{pool: pool}
}

func (r *TicketRepository) ExistsActiveByPatientID(
	ctx context.Context,
	date domainticket.QueueDate,
	patientID domainticket.PatientID,
) (bool, error) {
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM tickets
			WHERE queue_date = $1
			  AND patient_id = $2
			  AND status IN ('waiting', 'called')
		)
	`
	var exists bool
	err := getQuerier(ctx, r.pool).QueryRow(ctx, query, date.String(), patientID.String()).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("重複受付の確認に失敗しました: %w", err)
	}
	return exists, nil
}

func (r *TicketRepository) NextTicketNumber(ctx context.Context, date domainticket.QueueDate) (domainticket.TicketNumber, error) {
	const query = `
		INSERT INTO daily_counters (queue_date, last_number)
		VALUES ($1, 1)
		ON CONFLICT (queue_date)
		DO UPDATE SET last_number = daily_counters.last_number + 1
		RETURNING last_number
	`
	var num int
	err := getQuerier(ctx, r.pool).QueryRow(ctx, query, date.String()).Scan(&num)
	if err != nil {
		return domainticket.TicketNumber{}, fmt.Errorf("整理番号の採番に失敗しました: %w", err)
	}
	return domainticket.NewTicketNumber(num)
}

func (r *TicketRepository) Save(ctx context.Context, tk *domainticket.Ticket) error {
	const query = `
		INSERT INTO tickets (
			id, queue_date, ticket_number, patient_id, status, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7)
	`
	_, err := getQuerier(ctx, r.pool).Exec(
		ctx,
		query,
		tk.ID().String(),
		tk.QueueDate().String(),
		tk.Number().Int(),
		tk.PatientID().String(),
		tk.Status().String(),
		tk.CreatedAt(),
		tk.UpdatedAt(),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgErrCodeUniqueViolation && pgErr.ConstraintName == constraintActivePatientPerDay {
			return domainticket.ErrDuplicateActiveTicket
		}
		return fmt.Errorf("チケットの保存に失敗しました: %w", err)
	}
	return nil
}

func (r *TicketRepository) Update(ctx context.Context, tk *domainticket.Ticket) error {
	const query = `
		UPDATE tickets
		SET status = $1, updated_at = $2
		WHERE id = $3
	`
	tag, err := getQuerier(ctx, r.pool).Exec(
		ctx,
		query,
		tk.Status().String(),
		tk.UpdatedAt(),
		tk.ID().String(),
	)
	if err != nil {
		return fmt.Errorf("チケットの更新に失敗しました: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domainticket.ErrTicketNotFound
	}
	return nil
}

func (r *TicketRepository) FindByID(ctx context.Context, id domainticket.TicketID) (*domainticket.Ticket, error) {
	const query = `
		SELECT id::text, to_char(queue_date, 'YYYY-MM-DD'), ticket_number, patient_id, status, created_at, updated_at
		FROM tickets
		WHERE id = $1
	`
	row := getQuerier(ctx, r.pool).QueryRow(ctx, query, id.String())
	tk, err := scanTicket(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainticket.ErrTicketNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("チケットの取得に失敗しました: %w", err)
	}
	return tk, nil
}

func (r *TicketRepository) FindByIDForUpdate(ctx context.Context, id domainticket.TicketID) (*domainticket.Ticket, error) {
	const query = `
		SELECT id::text, to_char(queue_date, 'YYYY-MM-DD'), ticket_number, patient_id, status, created_at, updated_at
		FROM tickets
		WHERE id = $1
		FOR UPDATE
	`
	row := getQuerier(ctx, r.pool).QueryRow(ctx, query, id.String())
	tk, err := scanTicket(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainticket.ErrTicketNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("更新用チケットの取得に失敗しました: %w", err)
	}
	return tk, nil
}

func (r *TicketRepository) FindNextWaitingForUpdate(ctx context.Context, date domainticket.QueueDate) (*domainticket.Ticket, error) {
	const query = `
		SELECT id::text, to_char(queue_date, 'YYYY-MM-DD'), ticket_number, patient_id, status, created_at, updated_at
		FROM tickets
		WHERE queue_date = $1
		  AND status = 'waiting'
		ORDER BY ticket_number ASC
		LIMIT 1
		FOR UPDATE SKIP LOCKED
	`
	row := getQuerier(ctx, r.pool).QueryRow(ctx, query, date.String())
	tk, err := scanTicket(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainticket.ErrNoWaitingTickets
	}
	if err != nil {
		return nil, fmt.Errorf("次の待機チケット取得に失敗しました: %w", err)
	}
	return tk, nil
}

func (r *TicketRepository) CountAhead(
	ctx context.Context,
	date domainticket.QueueDate,
	number domainticket.TicketNumber,
) (int, error) {
	const query = `
		SELECT COUNT(*)
		FROM tickets
		WHERE queue_date = $1
		  AND status = 'waiting'
		  AND ticket_number < $2
	`
	var count int
	err := getQuerier(ctx, r.pool).QueryRow(ctx, query, date.String(), number.Int()).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("待ち人数の集計に失敗しました: %w", err)
	}
	return count, nil
}

func (r *TicketRepository) List(ctx context.Context, filter domainticket.ListFilter) ([]*domainticket.Ticket, error) {
	var (
		rows pgx.Rows
		err  error
	)

	if filter.Status == nil {
		const query = `
			SELECT id::text, to_char(queue_date, 'YYYY-MM-DD'), ticket_number, patient_id, status, created_at, updated_at
			FROM tickets
			WHERE queue_date = $1
			ORDER BY ticket_number ASC
		`
		rows, err = getQuerier(ctx, r.pool).Query(ctx, query, filter.QueueDate.String())
	} else {
		const query = `
			SELECT id::text, to_char(queue_date, 'YYYY-MM-DD'), ticket_number, patient_id, status, created_at, updated_at
			FROM tickets
			WHERE queue_date = $1
			  AND status = $2
			ORDER BY ticket_number ASC
		`
		rows, err = getQuerier(ctx, r.pool).Query(ctx, query, filter.QueueDate.String(), filter.Status.String())
	}
	if err != nil {
		return nil, fmt.Errorf("チケット一覧の取得に失敗しました: %w", err)
	}
	defer rows.Close()

	result := make([]*domainticket.Ticket, 0)
	for rows.Next() {
		tk, err := scanTicket(rows)
		if err != nil {
			return nil, fmt.Errorf("チケット一覧の読み込みに失敗しました: %w", err)
		}
		result = append(result, tk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("チケット一覧の読み込み中にエラーが発生しました: %w", err)
	}
	return result, nil
}

func (r *TicketRepository) GetQueueStatus(ctx context.Context, date domainticket.QueueDate) (domainticket.QueueStatus, error) {
	q := getQuerier(ctx, r.pool)

	const waitingQuery = `
		SELECT COUNT(*)
		FROM tickets
		WHERE queue_date = $1
		  AND status = 'waiting'
	`
	var waitingCount int
	if err := q.QueryRow(ctx, waitingQuery, date.String()).Scan(&waitingCount); err != nil {
		return domainticket.QueueStatus{}, fmt.Errorf("待機人数の取得に失敗しました: %w", err)
	}

	const callingQuery = `
		SELECT ticket_number
		FROM tickets
		WHERE queue_date = $1
		  AND status = 'called'
		ORDER BY ticket_number ASC
	`
	rows, err := q.Query(ctx, callingQuery, date.String())
	if err != nil {
		return domainticket.QueueStatus{}, fmt.Errorf("呼出中番号の取得に失敗しました: %w", err)
	}
	defer rows.Close()

	callingNumbers := make([]domainticket.TicketNumber, 0)
	for rows.Next() {
		var rawNum int
		if err := rows.Scan(&rawNum); err != nil {
			return domainticket.QueueStatus{}, fmt.Errorf("呼出中番号の読み込みに失敗しました: %w", err)
		}
		num, err := domainticket.NewTicketNumber(rawNum)
		if err != nil {
			return domainticket.QueueStatus{}, err
		}
		callingNumbers = append(callingNumbers, num)
	}
	if err := rows.Err(); err != nil {
		return domainticket.QueueStatus{}, fmt.Errorf("呼出中番号の読み込み中にエラーが発生しました: %w", err)
	}

	var currentNumber *domainticket.TicketNumber
	if len(callingNumbers) > 0 {
		latest := callingNumbers[len(callingNumbers)-1]
		currentNumber = &latest
	}

	return domainticket.QueueStatus{
		QueueDate:      date,
		WaitingCount:   waitingCount,
		CurrentNumber:  currentNumber,
		CallingNumbers: callingNumbers,
	}, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTicket(scanner rowScanner) (*domainticket.Ticket, error) {
	var (
		rawID        string
		rawDate      string
		rawNumber    int
		rawPatientID string
		rawStatus    string
		createdAt    time.Time
		updatedAt    time.Time
	)

	if err := scanner.Scan(
		&rawID,
		&rawDate,
		&rawNumber,
		&rawPatientID,
		&rawStatus,
		&createdAt,
		&updatedAt,
	); err != nil {
		return nil, err
	}

	id, err := domainticket.ParseTicketID(rawID)
	if err != nil {
		return nil, err
	}
	date, err := domainticket.ParseQueueDate(rawDate)
	if err != nil {
		return nil, err
	}
	num, err := domainticket.NewTicketNumber(rawNumber)
	if err != nil {
		return nil, err
	}
	patientID, err := domainticket.ReconstructPatientID(rawPatientID)
	if err != nil {
		return nil, err
	}
	status, err := domainticket.ParseStatus(rawStatus)
	if err != nil {
		return nil, err
	}

	return domainticket.Reconstruct(
		id,
		date,
		num,
		patientID,
		status,
		createdAt.In(clock.JSTLocation),
		updatedAt.In(clock.JSTLocation),
	)
}
