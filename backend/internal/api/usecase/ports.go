package usecase

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

// NewUser — поля нового пользователя.
type NewUser struct {
	DisplayName        string
	Role               domain.Role
	Timezone           string
	Locale             string
	DefaultModelPreset string
}

// UserPatch — изменяемые поля пользователя; nil — не менять.
type UserPatch struct {
	DisplayName        *string
	Role               *domain.Role
	Status             *domain.UserStatus
	Timezone           *string
	Locale             *string
	DefaultModelPreset *string
}

// NewSession — поля нового сеанса. Токен в хранилище не попадает, только его хэш.
type NewSession struct {
	UserID    uuid.UUID
	TokenHash []byte
	Client    domain.Client
	Device    domain.Device
	CreatedAt time.Time
	ExpiresAt time.Time
}

// AttemptKind — вид попытки для лимитов.
type AttemptKind string

const (
	AttemptLoginFailed  AttemptKind = "login_failed"
	AttemptRegistration AttemptKind = "registration"
)

// StaleBefore — границы уборки устаревших данных авторизации.
type StaleBefore struct {
	Attempts   time.Time // попытки старше — удалить
	LoginCodes time.Time // погашенные и просроченные коды, созданные раньше
	Sessions   time.Time // сеансы, отозванные или истёкшие раньше
}

// Repo — хранилище сервиса api (реализует adapter/postgres).
// Методы чтения одной сущности возвращают domain.ErrNotFound, если её нет.
type Repo interface {
	// InTx выполняет fn в одной транзакции: ошибка из fn откатывает всё.
	InTx(ctx context.Context, fn func(Repo) error) error

	CreateUser(ctx context.Context, u NewUser) (domain.User, error)
	GetUser(ctx context.Context, id uuid.UUID) (domain.User, error)
	// GetUserForUpdate блокирует строку до конца транзакции.
	GetUserForUpdate(ctx context.Context, id uuid.UUID) (domain.User, error)
	UpdateUser(ctx context.Context, id uuid.UUID, p UserPatch) (domain.User, error)
	// ListUserStats — все пользователи или один (id != nil) с метаданными для админки.
	ListUserStats(ctx context.Context, now time.Time, id *uuid.UUID) ([]domain.UserStats, error)

	// CreateLoginCode возвращает false, если такой хэш уже занят открытым кодом.
	CreateLoginCode(ctx context.Context, userID uuid.UUID, hash []byte, expiresAt time.Time) (bool, error)
	RevokeUserCodes(ctx context.Context, userID uuid.UUID, at time.Time) error
	// UseLoginCode гасит открытый непросроченный код и возвращает владельца; иначе domain.ErrCodeInvalid.
	UseLoginCode(ctx context.Context, hash []byte, now time.Time) (uuid.UUID, error)

	CreateSession(ctx context.Context, s NewSession) (domain.Session, error)
	SessionByTokenHash(ctx context.Context, hash []byte) (domain.Session, domain.User, error)
	TouchSession(ctx context.Context, id uuid.UUID, now, expiresAt time.Time) error
	// RevokeSession отзывает активный сеанс; owner != nil ограничивает поиск сеансами этого пользователя.
	RevokeSession(ctx context.Context, id uuid.UUID, owner *uuid.UUID, at time.Time) (bool, error)
	RevokeUserSessions(ctx context.Context, userID uuid.UUID, at time.Time) error
	ListActiveSessions(ctx context.Context, userID uuid.UUID, now time.Time) ([]domain.Session, error)

	CreateRegistration(ctx context.Context, in domain.RegistrationInput, secretHash []byte) (domain.Registration, error)
	// RegistrationForPoll находит заявку по id и хэшу секрета и блокирует её до конца транзакции.
	RegistrationForPoll(ctx context.Context, id uuid.UUID, secretHash []byte) (domain.Registration, error)
	RegistrationForUpdate(ctx context.Context, id uuid.UUID) (domain.Registration, error)
	ListRegistrations(ctx context.Context, status domain.RegistrationStatus) ([]domain.Registration, error)
	DecideRegistration(ctx context.Context, id uuid.UUID, status domain.RegistrationStatus, userID *uuid.UUID, at time.Time) error
	MarkRegistrationSessionIssued(ctx context.Context, id uuid.UUID, at time.Time) error

	AddAuthAttempt(ctx context.Context, kind AttemptKind, clientKey []byte, at time.Time) error
	// RecentAuthAttempts — число попыток после since и время самой ранней из них.
	RecentAuthAttempts(ctx context.Context, kind AttemptKind, clientKey []byte, since time.Time) (int, time.Time, error)

	DeleteStale(ctx context.Context, before StaleBefore) (int64, error)
}
