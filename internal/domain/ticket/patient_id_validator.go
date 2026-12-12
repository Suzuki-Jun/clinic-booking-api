package ticket

import (
	"fmt"
	"strings"
)

const maxPatientIDStorageLength = 64

// PatientIDValidator はクリニックごとの診察券番号（patient_id）形式を
// 検証・正規化するためのドメインポリシーインターフェース。
type PatientIDValidator interface {
	Validate(raw string) (string, error)
}

// NumericPatientIDValidator は半角数字のみ（minLen〜maxLen桁）を許可するバリデータ実装。
type NumericPatientIDValidator struct {
	minLen int
	maxLen int
}

// NewNumericPatientIDValidator は指定桁数範囲の半角数字バリデータを生成する。
func NewNumericPatientIDValidator(minLen, maxLen int) (*NumericPatientIDValidator, error) {
	if minLen < 1 || maxLen < minLen || maxLen > maxPatientIDStorageLength {
		return nil, fmt.Errorf("診察券番号の桁数範囲が不正です: min=%d max=%d", minLen, maxLen)
	}
	return &NumericPatientIDValidator{
		minLen: minLen,
		maxLen: maxLen,
	}, nil
}

// DefaultPatientIDValidator は標準ポリシー（半角数字 1〜20桁）を返す。
func DefaultPatientIDValidator() PatientIDValidator {
	return &NumericPatientIDValidator{
		minLen: 1,
		maxLen: 20,
	}
}

// Validate は前後空白を除去した文字列が minLen〜maxLen 桁の半角数字であることを検証する。
func (v *NumericPatientIDValidator) Validate(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < v.minLen || len(trimmed) > v.maxLen {
		return "", fmt.Errorf("%w: %d〜%d桁の半角数字で入力してください", ErrInvalidPatientID, v.minLen, v.maxLen)
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < '0' || trimmed[i] > '9' {
			return "", fmt.Errorf("%w: 半角数字のみで入力してください", ErrInvalidPatientID)
		}
	}
	return trimmed, nil
}
