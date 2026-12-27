package session

import (
	"context"

	"clinic-booking-api/internal/domain"
)

// Repository は ReceptionSession 集約の永続化・検索を抽象化するドメインリポジトリ。
type Repository interface {
	// Save は新しい ReceptionSession を永続化する（INSERT）。
	// 同時リクエストで同一区分が既に作成された場合は ErrSessionAlreadyOpen、
	// 同日に別の診療区分が既に open の場合は ErrAnotherSessionAlreadyOpen を返す。
	Save(ctx context.Context, s *ReceptionSession) error

	// Update は既存 ReceptionSession の状態変更を永続化する（UPDATE）。
	// 同日に別の診療区分が既に open の場合は ErrAnotherSessionAlreadyOpen を返す。
	Update(ctx context.Context, s *ReceptionSession) error

	// FindByDate は指定日の永続化済み ReceptionSession 一覧を返す。
	FindByDate(ctx context.Context, date domain.QueueDate) ([]*ReceptionSession, error)

	// FindByDateAndType は指定日・診療区分の ReceptionSession を返す。
	// 存在しない場合は ErrSessionNotFound を返す。
	FindByDateAndType(ctx context.Context, date domain.QueueDate, sessionType SessionType) (*ReceptionSession, error)

	// FindByDateAndTypeForShare は共有ロック付きで指定日・診療区分の ReceptionSession を返す。
	// 存在しない場合は ErrSessionNotFound を返す。
	FindByDateAndTypeForShare(ctx context.Context, date domain.QueueDate, sessionType SessionType) (*ReceptionSession, error)

	// FindByDateAndTypeForUpdate は更新用ロック付きで指定日・診療区分の ReceptionSession を返す。
	// 存在しない場合は ErrSessionNotFound を返す。
	FindByDateAndTypeForUpdate(ctx context.Context, date domain.QueueDate, sessionType SessionType) (*ReceptionSession, error)

	// FindOpenByDate は指定日に現在 open 状態の ReceptionSession を返す。
	// 存在しない場合は ErrNoOpenSession を返す。
	FindOpenByDate(ctx context.Context, date domain.QueueDate) (*ReceptionSession, error)

	// FindOpenByDateForShare は共有ロック付きで指定日に現在 open 状態の ReceptionSession を返す。
	// 存在しない場合は ErrNoOpenSession を返す。
	FindOpenByDateForShare(ctx context.Context, date domain.QueueDate) (*ReceptionSession, error)

	// FindLatestByDate は指定日に最も最近更新された ReceptionSession を返す。
	// 1件も存在しない場合は ErrSessionNotFound を返す。
	FindLatestByDate(ctx context.Context, date domain.QueueDate) (*ReceptionSession, error)
}
