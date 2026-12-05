package domain

import (
	"strings"
	"time"
)

// CodeDigits — длина кода входа.
const CodeDigits = 8

// Пределы срока жизни кода, который выписывает админ.
const (
	DefaultCodeTTL = 24 * time.Hour
	MaxCodeTTL     = 7 * 24 * time.Hour
)

// NormalizeCode убирает пробелы между группами и проверяет, что осталось ровно 8 цифр.
// Неверный формат — та же ошибка, что и неверный код: не подсказываем, что именно не так.
func NormalizeCode(s string) (string, error) {
	digits := strings.ReplaceAll(s, " ", "")
	if len(digits) != CodeDigits {
		return "", ErrCodeInvalid
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return "", ErrCodeInvalid
		}
	}
	return digits, nil
}

// FormatCode показывает код группами по 4 цифры: «4821 0937».
func FormatCode(digits string) string {
	if len(digits) != CodeDigits {
		return digits
	}
	return digits[:4] + " " + digits[4:]
}

// CodeTTL проверяет срок жизни кода в часах (1–168); nil — срок по умолчанию.
func CodeTTL(hours *int) (time.Duration, error) {
	if hours == nil {
		return DefaultCodeTTL, nil
	}
	ttl := time.Duration(*hours) * time.Hour
	if ttl < time.Hour || ttl > MaxCodeTTL {
		return 0, invalid("ttl_hours", "must be between 1 and 168")
	}
	return ttl, nil
}

// IssuedCode — код, показанный админу один раз. В базе хранится только его хэш.
type IssuedCode struct {
	Code      string // с пробелом: «4821 0937»
	ExpiresAt time.Time
}
