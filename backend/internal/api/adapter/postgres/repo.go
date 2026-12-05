// Package postgres реализует порты usecase поверх Postgres: запросы генерирует sqlc (папка db),
// здесь — транзакции и перевод строк базы в типы domain.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres/db"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

// Repo — хранилище сервиса api.
type Repo struct {
	pool *pgxpool.Pool // nil внутри транзакции
	q    *db.Queries
}

var _ usecase.Repo = (*Repo)(nil)

// New создаёт хранилище поверх пула.
func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool, q: db.New(pool)} }

// InTx выполняет fn в транзакции. Вложенный вызов переиспользует текущую транзакцию.
func (r *Repo) InTx(ctx context.Context, fn func(usecase.Repo) error) error {
	if r.pool == nil {
		return fn(r)
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		return fn(&Repo{q: r.q.WithTx(tx)})
	})
}

// notFound переводит «нет строк» в domain.ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func toUser(u db.User) domain.User {
	return domain.User{
		ID:                 u.ID,
		DisplayName:        u.DisplayName,
		Role:               domain.Role(u.Role),
		Status:             domain.UserStatus(u.Status),
		Timezone:           u.Timezone,
		Locale:             u.Locale,
		DefaultModelPreset: u.DefaultModelPreset,
		CreatedAt:          u.CreatedAt,
	}
}

func toPlatform(p *string) *domain.Platform {
	if p == nil {
		return nil
	}
	v := domain.Platform(*p)
	return &v
}

func fromPlatform(p *domain.Platform) *string {
	if p == nil {
		return nil
	}
	v := string(*p)
	return &v
}

func toSession(s db.Session) domain.Session {
	return domain.Session{
		ID:         s.ID,
		UserID:     s.UserID,
		Client:     domain.Client(s.Client),
		DeviceName: s.DeviceName,
		Platform:   toPlatform(s.Platform),
		CreatedAt:  s.CreatedAt,
		LastUsedAt: s.LastUsedAt,
		ExpiresAt:  s.ExpiresAt,
		RevokedAt:  s.RevokedAt,
	}
}

func toRegistration(r db.Registration) domain.Registration {
	return domain.Registration{
		ID:              r.ID,
		DisplayName:     r.DisplayName,
		Device:          domain.Device{Name: r.DeviceName, Platform: toPlatform(r.Platform)},
		Note:            r.Note,
		Status:          domain.RegistrationStatus(r.Status),
		UserID:          r.UserID,
		CreatedAt:       r.CreatedAt,
		DecidedAt:       r.DecidedAt,
		SessionIssuedAt: r.SessionIssuedAt,
	}
}

func strPtr[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	s := string(*v)
	return &s
}

// ─── пользователи

func (r *Repo) CreateUser(ctx context.Context, u usecase.NewUser) (domain.User, error) {
	row, err := r.q.CreateUser(ctx, db.CreateUserParams{
		DisplayName:        u.DisplayName,
		Role:               string(u.Role),
		Timezone:           u.Timezone,
		Locale:             u.Locale,
		DefaultModelPreset: u.DefaultModelPreset,
	})
	if err != nil {
		return domain.User{}, fmt.Errorf("create user: %w", err)
	}
	return toUser(row), nil
}

func (r *Repo) GetUser(ctx context.Context, id uuid.UUID) (domain.User, error) {
	row, err := r.q.GetUser(ctx, id)
	if err != nil {
		return domain.User{}, notFound(err)
	}
	return toUser(row), nil
}

func (r *Repo) GetUserForUpdate(ctx context.Context, id uuid.UUID) (domain.User, error) {
	row, err := r.q.GetUserForUpdate(ctx, id)
	if err != nil {
		return domain.User{}, notFound(err)
	}
	return toUser(row), nil
}

func (r *Repo) UpdateUser(ctx context.Context, id uuid.UUID, p usecase.UserPatch) (domain.User, error) {
	row, err := r.q.UpdateUser(ctx, db.UpdateUserParams{
		ID:                 id,
		DisplayName:        p.DisplayName,
		Role:               strPtr(p.Role),
		Status:             strPtr(p.Status),
		Timezone:           p.Timezone,
		Locale:             p.Locale,
		DefaultModelPreset: p.DefaultModelPreset,
	})
	if err != nil {
		return domain.User{}, notFound(err)
	}
	return toUser(row), nil
}

func (r *Repo) ListUserStats(ctx context.Context, now time.Time, id *uuid.UUID) ([]domain.UserStats, error) {
	var users []db.User
	if id != nil {
		u, err := r.q.GetUser(ctx, *id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		users = []db.User{u}
	} else {
		var err error
		if users, err = r.q.ListUsers(ctx); err != nil {
			return nil, err
		}
	}
	sessions, err := r.q.SessionStats(ctx, db.SessionStatsParams{Now: now, UserID: id})
	if err != nil {
		return nil, err
	}
	codes, err := r.q.PendingCodeStats(ctx, db.PendingCodeStatsParams{Now: now, UserID: id})
	if err != nil {
		return nil, err
	}
	recs, err := r.q.RecordingStats(ctx, id)
	if err != nil {
		return nil, err
	}
	byRecs := make(map[uuid.UUID]db.RecordingStatsRow, len(recs))
	for _, rs := range recs {
		byRecs[rs.UserID] = rs
	}
	bySession := make(map[uuid.UUID]db.SessionStatsRow, len(sessions))
	for _, s := range sessions {
		bySession[s.UserID] = s
	}
	byCode := make(map[uuid.UUID]time.Time, len(codes))
	for _, c := range codes {
		byCode[c.UserID] = c.ExpiresAt
	}
	out := make([]domain.UserStats, 0, len(users))
	for _, u := range users {
		st := domain.UserStats{User: toUser(u)}
		if rs, ok := byRecs[u.ID]; ok {
			st.RecordingsCount, st.StorageBytes = int(rs.Recordings), rs.Bytes
		}
		if s, ok := bySession[u.ID]; ok {
			seen := s.LastSeenAt
			st.LastSeenAt = &seen
			st.ActiveSessions = int(s.ActiveSessions)
		}
		if exp, ok := byCode[u.ID]; ok {
			st.PendingCodeExpiresAt = &exp
		}
		out = append(out, st)
	}
	return out, nil
}

// ─── коды входа

func (r *Repo) CreateLoginCode(ctx context.Context, userID uuid.UUID, hash []byte, expiresAt time.Time) (bool, error) {
	n, err := r.q.CreateLoginCode(ctx, db.CreateLoginCodeParams{UserID: userID, CodeHash: hash, ExpiresAt: expiresAt})
	if err != nil {
		return false, fmt.Errorf("create login code: %w", err)
	}
	return n == 1, nil
}

func (r *Repo) RevokeUserCodes(ctx context.Context, userID uuid.UUID, at time.Time) error {
	return r.q.RevokeUserCodes(ctx, db.RevokeUserCodesParams{UserID: userID, RevokedAt: &at})
}

func (r *Repo) UseLoginCode(ctx context.Context, hash []byte, now time.Time) (uuid.UUID, error) {
	id, err := r.q.UseLoginCode(ctx, db.UseLoginCodeParams{CodeHash: hash, Now: &now})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.ErrCodeInvalid
	}
	return id, err
}

// ─── сеансы

func (r *Repo) CreateSession(ctx context.Context, s usecase.NewSession) (domain.Session, error) {
	row, err := r.q.CreateSession(ctx, db.CreateSessionParams{
		UserID:     s.UserID,
		TokenHash:  s.TokenHash,
		Client:     string(s.Client),
		DeviceName: s.Device.Name,
		Platform:   fromPlatform(s.Device.Platform),
		CreatedAt:  s.CreatedAt,
		ExpiresAt:  s.ExpiresAt,
	})
	if err != nil {
		return domain.Session{}, fmt.Errorf("create session: %w", err)
	}
	return toSession(row), nil
}

func (r *Repo) SessionByTokenHash(ctx context.Context, hash []byte) (domain.Session, domain.User, error) {
	row, err := r.q.GetSessionByTokenHash(ctx, hash)
	if err != nil {
		return domain.Session{}, domain.User{}, notFound(err)
	}
	return toSession(row.Session), toUser(row.User), nil
}

func (r *Repo) TouchSession(ctx context.Context, id uuid.UUID, now, expiresAt time.Time) error {
	return r.q.TouchSession(ctx, db.TouchSessionParams{ID: id, LastUsedAt: now, ExpiresAt: expiresAt})
}

func (r *Repo) RevokeSession(ctx context.Context, id uuid.UUID, owner *uuid.UUID, at time.Time) (bool, error) {
	n, err := r.q.RevokeSession(ctx, db.RevokeSessionParams{ID: id, UserID: owner, Now: &at})
	return n == 1, err
}

func (r *Repo) RevokeUserSessions(ctx context.Context, userID uuid.UUID, at time.Time) error {
	return r.q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: userID, RevokedAt: &at})
}

func (r *Repo) ListActiveSessions(ctx context.Context, userID uuid.UUID, now time.Time) ([]domain.Session, error) {
	rows, err := r.q.ListActiveSessions(ctx, db.ListActiveSessionsParams{UserID: userID, ExpiresAt: now})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Session, len(rows))
	for i, s := range rows {
		out[i] = toSession(s)
	}
	return out, nil
}

// ─── заявки

func (r *Repo) CreateRegistration(ctx context.Context, in domain.RegistrationInput, secretHash []byte) (domain.Registration, error) {
	row, err := r.q.CreateRegistration(ctx, db.CreateRegistrationParams{
		DisplayName:    in.DisplayName,
		DeviceName:     in.Device.Name,
		Platform:       fromPlatform(in.Device.Platform),
		Note:           in.Note,
		PollSecretHash: secretHash,
	})
	if err != nil {
		return domain.Registration{}, fmt.Errorf("create registration: %w", err)
	}
	return toRegistration(row), nil
}

func (r *Repo) RegistrationForPoll(ctx context.Context, id uuid.UUID, secretHash []byte) (domain.Registration, error) {
	row, err := r.q.GetRegistrationForPoll(ctx, db.GetRegistrationForPollParams{ID: id, PollSecretHash: secretHash})
	if err != nil {
		return domain.Registration{}, notFound(err)
	}
	return toRegistration(row), nil
}

func (r *Repo) RegistrationForUpdate(ctx context.Context, id uuid.UUID) (domain.Registration, error) {
	row, err := r.q.GetRegistrationForUpdate(ctx, id)
	if err != nil {
		return domain.Registration{}, notFound(err)
	}
	return toRegistration(row), nil
}

func (r *Repo) ListRegistrations(ctx context.Context, status domain.RegistrationStatus) ([]domain.Registration, error) {
	rows, err := r.q.ListRegistrations(ctx, string(status))
	if err != nil {
		return nil, err
	}
	out := make([]domain.Registration, len(rows))
	for i, row := range rows {
		out[i] = toRegistration(row)
	}
	return out, nil
}

func (r *Repo) DecideRegistration(ctx context.Context, id uuid.UUID, status domain.RegistrationStatus, userID *uuid.UUID, at time.Time) error {
	return r.q.DecideRegistration(ctx, db.DecideRegistrationParams{ID: id, Status: string(status), UserID: userID, DecidedAt: &at})
}

func (r *Repo) MarkRegistrationSessionIssued(ctx context.Context, id uuid.UUID, at time.Time) error {
	return r.q.MarkRegistrationSessionIssued(ctx, db.MarkRegistrationSessionIssuedParams{ID: id, SessionIssuedAt: &at})
}

// ─── попытки и уборка

func (r *Repo) AddAuthAttempt(ctx context.Context, kind usecase.AttemptKind, clientKey []byte, at time.Time) error {
	return r.q.AddAuthAttempt(ctx, db.AddAuthAttemptParams{Kind: string(kind), ClientKey: clientKey, CreatedAt: at})
}

func (r *Repo) RecentAuthAttempts(ctx context.Context, kind usecase.AttemptKind, clientKey []byte, since time.Time) (int, time.Time, error) {
	row, err := r.q.RecentAuthAttempts(ctx, db.RecentAuthAttemptsParams{Kind: string(kind), ClientKey: clientKey, Since: since})
	if err != nil {
		return 0, time.Time{}, err
	}
	return int(row.Attempts), row.Oldest, nil
}

func (r *Repo) DeleteStale(ctx context.Context, before usecase.StaleBefore) (int64, error) {
	var total int64
	err := r.InTx(ctx, func(repo usecase.Repo) error {
		q := repo.(*Repo).q
		for _, del := range []func() (int64, error){
			func() (int64, error) { return q.DeleteOldAuthAttempts(ctx, before.Attempts) },
			func() (int64, error) { return q.DeleteOldLoginCodes(ctx, before.LoginCodes) },
			func() (int64, error) { return q.DeleteOldSessions(ctx, before.Sessions) },
		} {
			n, err := del()
			if err != nil {
				return err
			}
			total += n
		}
		return nil
	})
	return total, err
}
