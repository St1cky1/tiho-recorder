package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

// SystemAdmin — действующее лицо для CLI админа на сервере: права admin, своего пользователя нет.
var SystemAdmin = domain.Principal{Role: domain.RoleAdmin}

// Админские сценарии повторно проверяют роль: HTTP-слой тоже проверяет, но usecase не полагается на него.
func requireAdmin(p domain.Principal) error {
	if !p.IsAdmin() {
		return domain.ErrForbidden
	}
	return nil
}

// ListUsers — пользователи с метаданными. Содержимого записей здесь нет.
func (a *Accounts) ListUsers(ctx context.Context, p domain.Principal) ([]domain.UserStats, error) {
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	return a.repo.ListUserStats(ctx, a.clock(), nil)
}

func (a *Accounts) userStats(ctx context.Context, repo Repo, id uuid.UUID) (domain.UserStats, error) {
	stats, err := repo.ListUserStats(ctx, a.clock(), &id)
	if err != nil {
		return domain.UserStats{}, err
	}
	if len(stats) == 0 {
		return domain.UserStats{}, domain.ErrNotFound
	}
	return stats[0], nil
}

func (a *Accounts) newUser(name string, role domain.Role) NewUser {
	return NewUser{
		DisplayName:        name,
		Role:               role,
		Timezone:           a.cfg.DefaultTimezone,
		Locale:             a.cfg.DefaultLocale,
		DefaultModelPreset: a.cfg.ModelPresets[0],
	}
}

// CreateUser заводит пользователя и сразу выписывает первый код входа.
func (a *Accounts) CreateUser(ctx context.Context, p domain.Principal, displayName string, role *string) (domain.UserStats, domain.IssuedCode, error) {
	if err := requireAdmin(p); err != nil {
		return domain.UserStats{}, domain.IssuedCode{}, err
	}
	name, err := domain.CleanDisplayName(displayName)
	if err != nil {
		return domain.UserStats{}, domain.IssuedCode{}, err
	}
	r := domain.RoleUser
	if role != nil {
		if r, err = domain.ParseRole(*role); err != nil {
			return domain.UserStats{}, domain.IssuedCode{}, err
		}
	}
	var (
		stats domain.UserStats
		code  domain.IssuedCode
	)
	err = a.repo.InTx(ctx, func(repo Repo) error {
		user, err := repo.CreateUser(ctx, a.newUser(name, r))
		if err != nil {
			return err
		}
		if code, err = a.issueCode(ctx, repo, user.ID, domain.DefaultCodeTTL); err != nil {
			return err
		}
		stats, err = a.userStats(ctx, repo, user.ID)
		return err
	})
	return stats, code, err
}

// AdminUserPatch — что админ меняет у пользователя; nil — не менять.
type AdminUserPatch struct {
	DisplayName *string
	Role        *string
	Status      *string
}

// PatchUser переименовывает, блокирует или меняет роль. Блокировка отзывает сеансы и коды.
// Свои роль и статус админ не меняет: так нельзя случайно остаться без админа.
func (a *Accounts) PatchUser(ctx context.Context, p domain.Principal, id uuid.UUID, in AdminUserPatch) (domain.UserStats, error) {
	if err := requireAdmin(p); err != nil {
		return domain.UserStats{}, err
	}
	var patch UserPatch
	if in.DisplayName != nil {
		name, err := domain.CleanDisplayName(*in.DisplayName)
		if err != nil {
			return domain.UserStats{}, err
		}
		patch.DisplayName = &name
	}
	if in.Role != nil {
		r, err := domain.ParseRole(*in.Role)
		if err != nil {
			return domain.UserStats{}, err
		}
		patch.Role = &r
	}
	if in.Status != nil {
		s, err := domain.ParseUserStatus(*in.Status)
		if err != nil {
			return domain.UserStats{}, err
		}
		patch.Status = &s
	}
	if patch == (UserPatch{}) {
		return domain.UserStats{}, &domain.ValidationError{Field: "body", Message: "at least one field is required"}
	}
	if id == p.UserID && (patch.Role != nil || patch.Status != nil) {
		return domain.UserStats{}, domain.ErrCannotModifySelf
	}

	var stats domain.UserStats
	err := a.repo.InTx(ctx, func(repo Repo) error {
		if _, err := repo.GetUserForUpdate(ctx, id); err != nil {
			return err
		}
		if _, err := repo.UpdateUser(ctx, id, patch); err != nil {
			return err
		}
		if patch.Status != nil && *patch.Status == domain.UserBlocked {
			if err := a.revokeAccess(ctx, repo, id); err != nil {
				return err
			}
		}
		var err error
		stats, err = a.userStats(ctx, repo, id)
		return err
	})
	return stats, err
}

func (a *Accounts) revokeAccess(ctx context.Context, repo Repo, userID uuid.UUID) error {
	now := a.clock()
	if err := repo.RevokeUserSessions(ctx, userID, now); err != nil {
		return err
	}
	return repo.RevokeUserCodes(ctx, userID, now)
}

// IssueCode выписывает новый код и гасит прежние неиспользованные. Сеансы не трогает.
func (a *Accounts) IssueCode(ctx context.Context, p domain.Principal, id uuid.UUID, ttlHours *int) (domain.IssuedCode, error) {
	if err := requireAdmin(p); err != nil {
		return domain.IssuedCode{}, err
	}
	ttl, err := domain.CodeTTL(ttlHours)
	if err != nil {
		return domain.IssuedCode{}, err
	}
	var code domain.IssuedCode
	err = a.repo.InTx(ctx, func(repo Repo) error {
		user, err := repo.GetUserForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if user.Status != domain.UserActive {
			return domain.ErrUserBlocked
		}
		code, err = a.issueCode(ctx, repo, id, ttl)
		return err
	})
	return code, err
}

// RevokeUser отзывает все сеансы и неиспользованные коды. Данные пользователя сохраняются.
func (a *Accounts) RevokeUser(ctx context.Context, p domain.Principal, id uuid.UUID) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	return a.repo.InTx(ctx, func(repo Repo) error {
		if _, err := repo.GetUserForUpdate(ctx, id); err != nil {
			return err
		}
		return a.revokeAccess(ctx, repo, id)
	})
}

// ListUserSessions — активные устройства пользователя.
func (a *Accounts) ListUserSessions(ctx context.Context, p domain.Principal, id uuid.UUID) ([]domain.Session, error) {
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	return a.repo.ListActiveSessions(ctx, id, a.clock())
}

// DeleteSession отключает одно устройство любого пользователя.
func (a *Accounts) DeleteSession(ctx context.Context, p domain.Principal, id uuid.UUID) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	ok, err := a.repo.RevokeSession(ctx, id, nil, a.clock())
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return nil
}

// ListRegistrations — заявки с указанным статусом (по умолчанию pending).
func (a *Accounts) ListRegistrations(ctx context.Context, p domain.Principal, status *string) ([]domain.Registration, error) {
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	st := domain.RegistrationPending
	if status != nil {
		var err error
		if st, err = domain.ParseRegistrationStatus(*status); err != nil {
			return nil, err
		}
	}
	return a.repo.ListRegistrations(ctx, st)
}

// ApproveRegistration создаёт пользователя по заявке. Сеанс приложение получит при следующем опросе.
func (a *Accounts) ApproveRegistration(ctx context.Context, p domain.Principal, id uuid.UUID) (domain.UserStats, error) {
	if err := requireAdmin(p); err != nil {
		return domain.UserStats{}, err
	}
	var stats domain.UserStats
	err := a.repo.InTx(ctx, func(repo Repo) error {
		reg, err := repo.RegistrationForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if reg.Status != domain.RegistrationPending {
			return domain.ErrAlreadyDecided
		}
		user, err := repo.CreateUser(ctx, a.newUser(reg.DisplayName, domain.RoleUser))
		if err != nil {
			return err
		}
		if err := repo.DecideRegistration(ctx, id, domain.RegistrationApproved, &user.ID, a.clock()); err != nil {
			return err
		}
		stats, err = a.userStats(ctx, repo, user.ID)
		return err
	})
	return stats, err
}

// RejectRegistration отклоняет заявку.
func (a *Accounts) RejectRegistration(ctx context.Context, p domain.Principal, id uuid.UUID) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	return a.repo.InTx(ctx, func(repo Repo) error {
		reg, err := repo.RegistrationForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if reg.Status != domain.RegistrationPending {
			return domain.ErrAlreadyDecided
		}
		return repo.DecideRegistration(ctx, id, domain.RegistrationRejected, nil, a.clock())
	})
}
