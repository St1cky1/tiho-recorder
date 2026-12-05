package http

import (
	"context"
	"errors"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http/oapi"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

func (h *handlers) AdminListUsers(ctx context.Context, _ oapi.AdminListUsersRequestObject) (oapi.AdminListUsersResponseObject, error) {
	p, _ := principalFrom(ctx)
	list, err := h.accounts.ListUsers(ctx, p)
	if err != nil {
		return nil, err
	}
	return oapi.AdminListUsers200JSONResponse{Items: toAdminUsers(list)}, nil
}

func (h *handlers) AdminCreateUser(ctx context.Context, req oapi.AdminCreateUserRequestObject) (oapi.AdminCreateUserResponseObject, error) {
	p, _ := principalFrom(ctx)
	user, code, err := h.accounts.CreateUser(ctx, p, req.Body.DisplayName, enumPtr(req.Body.Role))
	if err != nil {
		return nil, err
	}
	return oapi.AdminCreateUser201JSONResponse{User: toAdminUser(user), Code: toIssuedCode(code)}, nil
}

func (h *handlers) AdminPatchUser(ctx context.Context, req oapi.AdminPatchUserRequestObject) (oapi.AdminPatchUserResponseObject, error) {
	p, _ := principalFrom(ctx)
	b := req.Body
	user, err := h.accounts.PatchUser(ctx, p, req.UserId, usecase.AdminUserPatch{
		DisplayName: b.DisplayName,
		Role:        enumPtr(b.Role),
		Status:      enumPtr(b.Status),
	})
	if err != nil {
		return nil, err
	}
	return oapi.AdminPatchUser200JSONResponse(toAdminUser(user)), nil
}

func (h *handlers) AdminIssueCode(ctx context.Context, req oapi.AdminIssueCodeRequestObject) (oapi.AdminIssueCodeResponseObject, error) {
	p, _ := principalFrom(ctx)
	var ttl *int
	if req.Body != nil {
		ttl = req.Body.TtlHours
	}
	code, err := h.accounts.IssueCode(ctx, p, req.UserId, ttl)
	if errors.Is(err, domain.ErrUserBlocked) {
		// Здесь контракт отвечает 409, а не 403, как при входе: запрос админа корректен, мешает состояние.
		var body oapi.AdminIssueCode409JSONResponse
		body.Error.Code = "user_blocked"
		body.Error.Message = "Пользователь заблокирован: сначала разблокируй его."
		return body, nil
	}
	if err != nil {
		return nil, err
	}
	return oapi.AdminIssueCode201JSONResponse(toIssuedCode(code)), nil
}

func (h *handlers) AdminRevokeUser(ctx context.Context, req oapi.AdminRevokeUserRequestObject) (oapi.AdminRevokeUserResponseObject, error) {
	p, _ := principalFrom(ctx)
	if err := h.accounts.RevokeUser(ctx, p, req.UserId); err != nil {
		return nil, err
	}
	return oapi.AdminRevokeUser204Response{}, nil
}

func (h *handlers) AdminListUserSessions(ctx context.Context, req oapi.AdminListUserSessionsRequestObject) (oapi.AdminListUserSessionsResponseObject, error) {
	p, _ := principalFrom(ctx)
	list, err := h.accounts.ListUserSessions(ctx, p, req.UserId)
	if err != nil {
		return nil, err
	}
	return oapi.AdminListUserSessions200JSONResponse{Items: toDeviceSessions(list, p)}, nil
}

func (h *handlers) AdminDeleteSession(ctx context.Context, req oapi.AdminDeleteSessionRequestObject) (oapi.AdminDeleteSessionResponseObject, error) {
	p, _ := principalFrom(ctx)
	if err := h.accounts.DeleteSession(ctx, p, req.SessionId); err != nil {
		return nil, err
	}
	return oapi.AdminDeleteSession204Response{}, nil
}

func (h *handlers) AdminListRegistrations(ctx context.Context, req oapi.AdminListRegistrationsRequestObject) (oapi.AdminListRegistrationsResponseObject, error) {
	p, _ := principalFrom(ctx)
	list, err := h.accounts.ListRegistrations(ctx, p, enumPtr(req.Params.Status))
	if err != nil {
		return nil, err
	}
	return oapi.AdminListRegistrations200JSONResponse{Items: toAdminRegistrations(list)}, nil
}

func (h *handlers) AdminApproveRegistration(ctx context.Context, req oapi.AdminApproveRegistrationRequestObject) (oapi.AdminApproveRegistrationResponseObject, error) {
	p, _ := principalFrom(ctx)
	user, err := h.accounts.ApproveRegistration(ctx, p, req.RegistrationId)
	if err != nil {
		return nil, err
	}
	u := toAdminUser(user)
	return oapi.AdminApproveRegistration200JSONResponse{User: &u}, nil
}

func (h *handlers) AdminRejectRegistration(ctx context.Context, req oapi.AdminRejectRegistrationRequestObject) (oapi.AdminRejectRegistrationResponseObject, error) {
	p, _ := principalFrom(ctx)
	if err := h.accounts.RejectRegistration(ctx, p, req.RegistrationId); err != nil {
		return nil, err
	}
	return oapi.AdminRejectRegistration200JSONResponse{}, nil
}
