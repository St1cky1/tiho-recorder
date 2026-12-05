package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

// Лимиты попыток из контракта.
const (
	loginFailLimit     = 5
	loginFailWindow    = 5 * time.Minute
	registrationLimit  = 3
	registrationWindow = time.Hour
	// Сеанс продлевается не чаще раза в минуту, чтобы не писать в базу на каждый запрос.
	touchInterval = time.Minute
)

// AccountsConfig — настройки сценариев авторизации и пользователей.
type AccountsConfig struct {
	RegistrationMode domain.RegistrationMode
	SessionTTL       time.Duration
	DefaultTimezone  string
	DefaultLocale    string
	ModelPresets     []string // первый — пресет по умолчанию для новых пользователей
	Pepper           []byte   // секрет сервера для HMAC кодов входа и IP
}

// Accounts — вход по коду, сеансы, заявки, профиль и админские действия над пользователями.
type Accounts struct {
	repo    Repo
	cfg     AccountsConfig
	secrets secrets
	now     func() time.Time
}

// NewAccounts создаёт сценарии. now == nil — системные часы.
func NewAccounts(repo Repo, cfg AccountsConfig, now func() time.Time) (*Accounts, error) {
	if len(cfg.Pepper) < 32 {
		return nil, errors.New("accounts: pepper must be at least 32 bytes")
	}
	if len(cfg.ModelPresets) == 0 {
		return nil, errors.New("accounts: at least one model preset is required")
	}
	if cfg.SessionTTL <= 0 {
		return nil, errors.New("accounts: session TTL must be positive")
	}
	if now == nil {
		now = time.Now
	}
	return &Accounts{repo: repo, cfg: cfg, secrets: secrets{pepper: cfg.Pepper}, now: now}, nil
}

// clock возвращает текущее время с точностью Postgres (микросекунды), чтобы сравнения сходились.
func (a *Accounts) clock() time.Time { return a.now().UTC().Truncate(time.Microsecond) }

// checkLimit возвращает *domain.RateLimitedError, если с этого клиента уже limit попыток за окно.
func (a *Accounts) checkLimit(ctx context.Context, kind AttemptKind, key []byte, limit int, window time.Duration) error {
	now := a.clock()
	n, oldest, err := a.repo.RecentAuthAttempts(ctx, kind, key, now.Add(-window))
	if err != nil {
		return fmt.Errorf("check rate limit: %w", err)
	}
	if n < limit {
		return nil
	}
	retry := max(oldest.Add(window).Sub(now).Round(time.Second), time.Second)
	return &domain.RateLimitedError{RetryAfter: retry}
}

// issueCode гасит прежние открытые коды пользователя и выписывает новый. Вызывать внутри транзакции.
func (a *Accounts) issueCode(ctx context.Context, repo Repo, userID uuid.UUID, ttl time.Duration) (domain.IssuedCode, error) {
	now := a.clock()
	if err := repo.RevokeUserCodes(ctx, userID, now); err != nil {
		return domain.IssuedCode{}, err
	}
	expires := now.Add(ttl)
	for range 5 {
		digits := a.secrets.newCode()
		ok, err := repo.CreateLoginCode(ctx, userID, a.secrets.codeHash(digits), expires)
		if err != nil {
			return domain.IssuedCode{}, err
		}
		if ok {
			return domain.IssuedCode{Code: domain.FormatCode(digits), ExpiresAt: expires}, nil
		}
	}
	return domain.IssuedCode{}, errors.New("issue code: could not find a free code")
}

// newSession создаёт сеанс и возвращает его вместе с токеном (токен показывается один раз).
func (a *Accounts) newSession(ctx context.Context, repo Repo, user domain.User, client domain.Client, dev domain.Device) (SessionResult, error) {
	now := a.clock()
	token, hash := a.secrets.newToken()
	s, err := repo.CreateSession(ctx, NewSession{
		UserID:    user.ID,
		TokenHash: hash,
		Client:    client,
		Device:    dev,
		CreatedAt: now,
		ExpiresAt: now.Add(a.cfg.SessionTTL),
	})
	if err != nil {
		return SessionResult{}, err
	}
	return SessionResult{Session: s, User: user, Token: token}, nil
}

// Cleanup удаляет устаревшие попытки, погашенные коды и давно отозванные или истёкшие сеансы.
// Безопасно вызывать одновременно из нескольких копий api.
func (a *Accounts) Cleanup(ctx context.Context) (int64, error) {
	now := a.clock()
	return a.repo.DeleteStale(ctx, StaleBefore{
		Attempts:   now.Add(-24 * time.Hour),
		LoginCodes: now.Add(-7 * 24 * time.Hour),
		Sessions:   now.Add(-30 * 24 * time.Hour),
	})
}
