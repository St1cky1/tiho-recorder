package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

// MePatch — что пользователь меняет в своих настройках; nil — не менять.
type MePatch struct {
	DisplayName        *string
	DefaultModelPreset *string
	Timezone           *string
	Locale             *string
}

// GetMe возвращает текущего пользователя.
func (a *Accounts) GetMe(ctx context.Context, p domain.Principal) (domain.User, error) {
	return a.repo.GetUser(ctx, p.UserID)
}

// PatchMe меняет настройки текущего пользователя.
func (a *Accounts) PatchMe(ctx context.Context, p domain.Principal, in MePatch) (domain.User, error) {
	var patch UserPatch
	if in.DisplayName != nil {
		name, err := domain.CleanDisplayName(*in.DisplayName)
		if err != nil {
			return domain.User{}, err
		}
		patch.DisplayName = &name
	}
	if in.DefaultModelPreset != nil {
		if err := domain.ValidatePreset(*in.DefaultModelPreset, a.cfg.ModelPresets); err != nil {
			return domain.User{}, err
		}
		patch.DefaultModelPreset = in.DefaultModelPreset
	}
	if in.Timezone != nil {
		if err := domain.ValidateTimezone(*in.Timezone); err != nil {
			return domain.User{}, err
		}
		patch.Timezone = in.Timezone
	}
	if in.Locale != nil {
		if err := domain.ValidateLocale(*in.Locale); err != nil {
			return domain.User{}, err
		}
		patch.Locale = in.Locale
	}
	if patch == (UserPatch{}) {
		return domain.User{}, &domain.ValidationError{Field: "body", Message: "at least one field is required"}
	}
	return a.repo.UpdateUser(ctx, p.UserID, patch)
}

// ListMySessions — активные сеансы текущего пользователя.
func (a *Accounts) ListMySessions(ctx context.Context, p domain.Principal) ([]domain.Session, error) {
	return a.repo.ListActiveSessions(ctx, p.UserID, a.clock())
}

// DeleteMySession отключает одно своё устройство. Чужой сеанс даёт ErrNotFound.
func (a *Accounts) DeleteMySession(ctx context.Context, p domain.Principal, id uuid.UUID) error {
	ok, err := a.repo.RevokeSession(ctx, id, &p.UserID, a.clock())
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return nil
}
