package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

// LoginInput — обмен кода входа на сеанс.
type LoginInput struct {
	Code     string
	Client   string
	Device   domain.Device
	ClientIP string // только для лимита попыток; в базе хранится HMAC
}

// SessionResult — созданный сеанс. Token показывается клиенту один раз и нигде не хранится.
type SessionResult struct {
	Session domain.Session
	User    domain.User
	Token   string
}

// CreateSession меняет код входа на сеанс устройства.
func (a *Accounts) CreateSession(ctx context.Context, in LoginInput) (SessionResult, error) {
	client, err := domain.ParseClient(in.Client)
	if err != nil {
		return SessionResult{}, err
	}
	key := a.secrets.clientKey(in.ClientIP)
	if err := a.checkLimit(ctx, AttemptLoginFailed, key, loginFailLimit, loginFailWindow); err != nil {
		return SessionResult{}, err
	}

	var res SessionResult
	digits, err := domain.NormalizeCode(in.Code)
	if err == nil {
		err = a.repo.InTx(ctx, func(repo Repo) error {
			userID, err := repo.UseLoginCode(ctx, a.secrets.codeHash(digits), a.clock())
			if err != nil {
				return err
			}
			user, err := repo.GetUser(ctx, userID)
			if err != nil {
				return err
			}
			if user.Status != domain.UserActive {
				return domain.ErrUserBlocked
			}
			res, err = a.newSession(ctx, repo, user, client, in.Device)
			return err
		})
	}
	if errors.Is(err, domain.ErrCodeInvalid) {
		if aerr := a.repo.AddAuthAttempt(ctx, AttemptLoginFailed, key, a.clock()); aerr != nil {
			return SessionResult{}, errors.Join(err, aerr)
		}
	}
	return res, err
}

// AuthResult — проверенный сеанс запроса.
type AuthResult struct {
	Principal domain.Principal
	ExpiresAt time.Time
	// Extended — срок сеанса только что продлён (веб-клиенту стоит обновить cookie).
	Extended bool
}

// Authenticate проверяет токен и продлевает сеанс (скользящий срок).
func (a *Accounts) Authenticate(ctx context.Context, token string) (AuthResult, error) {
	if token == "" {
		return AuthResult{}, domain.ErrUnauthenticated
	}
	s, user, err := a.repo.SessionByTokenHash(ctx, a.secrets.tokenHash(token))
	if errors.Is(err, domain.ErrNotFound) {
		return AuthResult{}, domain.ErrUnauthenticated
	}
	if err != nil {
		return AuthResult{}, err
	}
	now := a.clock()
	switch {
	case s.RevokedAt != nil, user.Status != domain.UserActive:
		return AuthResult{}, domain.ErrSessionRevoked
	case !now.Before(s.ExpiresAt):
		return AuthResult{}, domain.ErrSessionExpired
	}
	res := AuthResult{
		Principal: domain.Principal{UserID: user.ID, SessionID: s.ID, Role: user.Role, Client: s.Client},
		ExpiresAt: s.ExpiresAt,
	}
	if now.Sub(s.LastUsedAt) >= touchInterval {
		res.ExpiresAt = now.Add(a.cfg.SessionTTL)
		if err := a.repo.TouchSession(ctx, s.ID, now, res.ExpiresAt); err != nil {
			return AuthResult{}, err
		}
		res.Extended = true
	}
	return res, nil
}

// Logout отзывает текущий сеанс.
func (a *Accounts) Logout(ctx context.Context, p domain.Principal) error {
	_, err := a.repo.RevokeSession(ctx, p.SessionID, nil, a.clock())
	return err
}

// RegistrationRequest — заявка на доступ из приложения.
type RegistrationRequest struct {
	DisplayName string
	DeviceName  *string
	Platform    *string
	Note        *string
	ClientIP    string
}

// CreateRegistration создаёт заявку и возвращает её с секретом опроса (показывается один раз).
func (a *Accounts) CreateRegistration(ctx context.Context, in RegistrationRequest) (domain.Registration, string, error) {
	if a.cfg.RegistrationMode != domain.RegistrationApproval {
		return domain.Registration{}, "", domain.ErrRegistrationClosed
	}
	req, err := domain.ParseRegistration(in.DisplayName, in.DeviceName, in.Platform, in.Note)
	if err != nil {
		return domain.Registration{}, "", err
	}
	key := a.secrets.clientKey(in.ClientIP)
	if err := a.checkLimit(ctx, AttemptRegistration, key, registrationLimit, registrationWindow); err != nil {
		return domain.Registration{}, "", err
	}
	secret, hash := a.secrets.newPollSecret()
	var reg domain.Registration
	err = a.repo.InTx(ctx, func(repo Repo) error {
		var err error
		if reg, err = repo.CreateRegistration(ctx, req, hash); err != nil {
			return err
		}
		return repo.AddAuthAttempt(ctx, AttemptRegistration, key, a.clock())
	})
	if err != nil {
		return domain.Registration{}, "", err
	}
	return reg, secret, nil
}

// PollRegistration возвращает статус заявки. Первый опрос после одобрения создаёт сеанс устройства
// и возвращает токен; повторные — только статус. Неверный секрет неотличим от несуществующей заявки.
func (a *Accounts) PollRegistration(ctx context.Context, id uuid.UUID, secret string) (domain.Registration, *SessionResult, error) {
	var (
		reg     domain.Registration
		session *SessionResult
	)
	err := a.repo.InTx(ctx, func(repo Repo) error {
		var err error
		reg, err = repo.RegistrationForPoll(ctx, id, a.secrets.pollSecretHash(secret))
		if err != nil {
			return err
		}
		if reg.Status != domain.RegistrationApproved || reg.SessionIssuedAt != nil || reg.UserID == nil {
			return nil
		}
		user, err := repo.GetUser(ctx, *reg.UserID)
		if err != nil {
			return err
		}
		if user.Status != domain.UserActive {
			return nil
		}
		res, err := a.newSession(ctx, repo, user, domain.ClientNative, reg.Device)
		if err != nil {
			return err
		}
		if err := repo.MarkRegistrationSessionIssued(ctx, reg.ID, a.clock()); err != nil {
			return err
		}
		session = &res
		return nil
	})
	return reg, session, err
}
