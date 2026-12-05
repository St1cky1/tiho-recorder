package http

import (
	"context"
	"net/http"
	"time"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http/oapi"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

func (h *handlers) CreateSession(ctx context.Context, req oapi.CreateSessionRequestObject) (oapi.CreateSessionResponseObject, error) {
	b := req.Body
	dev, err := domain.ParseDevice(b.DeviceName, enumPtr(b.Platform))
	if err != nil {
		return nil, err
	}
	res, err := h.accounts.CreateSession(ctx, usecase.LoginInput{
		Code:     b.Code,
		Client:   string(b.Client),
		Device:   dev,
		ClientIP: clientIPFrom(ctx),
	})
	if err != nil {
		return nil, err
	}
	if res.Session.Client == domain.ClientWeb {
		cookie := h.auth.sessionCookie(res.Token, res.Session.ExpiresAt).String()
		return oapi.CreateSession201JSONResponse{
			Body:    toSessionCreated(res, false),
			Headers: oapi.CreateSession201ResponseHeaders{SetCookie: &cookie},
		}, nil
	}
	return oapi.CreateSession201JSONResponse{Body: toSessionCreated(res, true)}, nil
}

// logoutResponse — 204, а для веб-клиента ещё и стирание cookie.
type logoutResponse struct{ clearCookie *http.Cookie }

func (l logoutResponse) VisitDeleteCurrentSessionResponse(w http.ResponseWriter) error {
	if l.clearCookie != nil {
		http.SetCookie(w, l.clearCookie)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) DeleteCurrentSession(ctx context.Context, _ oapi.DeleteCurrentSessionRequestObject) (oapi.DeleteCurrentSessionResponseObject, error) {
	p, _ := principalFrom(ctx)
	if err := h.accounts.Logout(ctx, p); err != nil {
		return nil, err
	}
	var resp logoutResponse
	if p.Client == domain.ClientWeb {
		resp.clearCookie = h.auth.sessionCookie("", time.Time{})
	}
	return resp, nil
}

func (h *handlers) CreateRegistration(ctx context.Context, req oapi.CreateRegistrationRequestObject) (oapi.CreateRegistrationResponseObject, error) {
	b := req.Body
	reg, secret, err := h.accounts.CreateRegistration(ctx, usecase.RegistrationRequest{
		DisplayName: b.DisplayName,
		DeviceName:  b.DeviceName,
		Platform:    enumPtr(b.Platform),
		Note:        b.Note,
		ClientIP:    clientIPFrom(ctx),
	})
	if err != nil {
		return nil, err
	}
	return oapi.CreateRegistration201JSONResponse{
		RegistrationId: reg.ID,
		PollSecret:     secret,
		Status:         oapi.CreateRegistration201JSONResponseBodyStatusPending,
	}, nil
}

func (h *handlers) GetRegistration(ctx context.Context, req oapi.GetRegistrationRequestObject) (oapi.GetRegistrationResponseObject, error) {
	reg, session, err := h.accounts.PollRegistration(ctx, req.RegistrationId, req.Params.XPollSecret)
	if err != nil {
		return nil, err
	}
	resp := oapi.GetRegistration200JSONResponse{Status: oapi.GetRegistration200JSONResponseBodyStatus(reg.Status)}
	if session != nil {
		sc := toSessionCreated(*session, true)
		resp.Session = &sc
	}
	return resp, nil
}
