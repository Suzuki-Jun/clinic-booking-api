package application

import "context"

// TransactionManager はユースケース単位のトランザクション境界を抽象化するインターフェース。
// 具体的なトランザクション制御は infrastructure 層で実装する。
type TransactionManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}
