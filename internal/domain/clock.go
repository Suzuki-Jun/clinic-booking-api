package domain

import "time"

// Clock は現在時刻を取得するためのドメインインターフェース。
// テスト時に時刻を固定できるよう抽象化している。
type Clock interface {
	Now() time.Time
}
