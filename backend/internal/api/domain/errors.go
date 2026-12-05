package domain

import (
	"errors"
	"fmt"
	"time"
)

// Ошибки сценариев. HTTP-адаптер превращает их в ответы контракта по коду, CLI — в текст.
var (
	ErrNotFound           = errors.New("not found")
	ErrUnauthenticated    = errors.New("unauthenticated")
	ErrSessionExpired     = errors.New("session expired")
	ErrSessionRevoked     = errors.New("session revoked")
	ErrForbidden          = errors.New("forbidden")
	ErrCodeInvalid        = errors.New("login code is invalid, expired or used")
	ErrUserBlocked        = errors.New("user is blocked")
	ErrRegistrationClosed = errors.New("registration is closed")
	ErrAlreadyDecided     = errors.New("registration is already decided")
	ErrCannotModifySelf   = errors.New("admin cannot change own role or status")
	ErrOriginRequired     = errors.New("origin header required for cookie-authenticated changes")
	// ErrValidation — общий признак *ValidationError для errors.Is.
	ErrValidation = errors.New("validation error")
	// ErrRateLimited — общий признак *RateLimitedError для errors.Is.
	ErrRateLimited = errors.New("rate limited")
)

// ValidationError — поле запроса не прошло проверку. Message безопасно показывать клиенту:
// в нём нет присланного значения.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Message) }

// Is позволяет проверять errors.Is(err, ErrValidation).
func (e *ValidationError) Is(target error) bool { return target == ErrValidation }

func invalid(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

// RateLimitedError — превышен лимит попыток; повторить можно через RetryAfter.
type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("rate limited, retry after %s", e.RetryAfter)
}

// Is позволяет проверять errors.Is(err, ErrRateLimited).
func (e *RateLimitedError) Is(target error) bool { return target == ErrRateLimited }
