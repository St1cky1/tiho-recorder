package http

import (
	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http/oapi"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

func toMe(u domain.User) oapi.Me {
	return oapi.Me{
		Id:                 u.ID,
		DisplayName:        u.DisplayName,
		Role:               oapi.MeRole(u.Role),
		Timezone:           u.Timezone,
		Locale:             u.Locale,
		DefaultModelPreset: u.DefaultModelPreset,
		Categories:         domain.Categories,
	}
}

func toAdminUser(s domain.UserStats) oapi.AdminUser {
	return oapi.AdminUser{
		Id:                   s.ID,
		DisplayName:          s.DisplayName,
		Role:                 oapi.AdminUserRole(s.Role),
		Status:               oapi.AdminUserStatus(s.Status),
		CreatedAt:            s.CreatedAt,
		LastSeenAt:           s.LastSeenAt,
		ActiveSessions:       s.ActiveSessions,
		RecordingsCount:      s.RecordingsCount,
		StorageBytes:         int(s.StorageBytes),
		PendingCodeExpiresAt: s.PendingCodeExpiresAt,
	}
}

func toAdminUsers(list []domain.UserStats) []oapi.AdminUser {
	out := make([]oapi.AdminUser, len(list))
	for i, s := range list {
		out[i] = toAdminUser(s)
	}
	return out
}

func toDeviceSessions(list []domain.Session, current domain.Principal) []oapi.DeviceSession {
	out := make([]oapi.DeviceSession, len(list))
	for i, s := range list {
		d := oapi.DeviceSession{
			Id:         s.ID,
			DeviceName: s.DeviceName,
			CreatedAt:  s.CreatedAt,
			LastUsedAt: s.LastUsedAt,
			Current:    s.ID == current.SessionID,
		}
		if s.Platform != nil {
			p := oapi.DeviceSessionPlatform(*s.Platform)
			d.Platform = &p
		}
		out[i] = d
	}
	return out
}

func toSessionCreated(res usecase.SessionResult, withToken bool) oapi.SessionCreated {
	sc := oapi.SessionCreated{
		SessionId: res.Session.ID,
		ExpiresAt: res.Session.ExpiresAt,
		User:      toMe(res.User),
	}
	if withToken {
		t := res.Token
		sc.Token = &t
	}
	return sc
}

func toIssuedCode(c domain.IssuedCode) oapi.IssuedCode {
	return oapi.IssuedCode{Code: c.Code, ExpiresAt: c.ExpiresAt}
}

func toAdminRegistrations(list []domain.Registration) []oapi.AdminRegistration {
	out := make([]oapi.AdminRegistration, len(list))
	for i, r := range list {
		out[i] = oapi.AdminRegistration{
			Id:          r.ID,
			DisplayName: r.DisplayName,
			DeviceName:  r.Device.Name,
			Note:        r.Note,
			Status:      oapi.AdminRegistrationStatus(r.Status),
			CreatedAt:   r.CreatedAt,
		}
		if r.Device.Platform != nil {
			p := string(*r.Device.Platform)
			out[i].Platform = &p
		}
	}
	return out
}

// enumPtr переводит необязательное поле-enum из запроса в *string для usecase.
func enumPtr[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	s := string(*v)
	return &s
}
