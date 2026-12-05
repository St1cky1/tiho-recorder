package http

import (
	"context"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http/oapi"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

func (h *handlers) GetMe(ctx context.Context, _ oapi.GetMeRequestObject) (oapi.GetMeResponseObject, error) {
	p, _ := principalFrom(ctx)
	u, err := h.accounts.GetMe(ctx, p)
	if err != nil {
		return nil, err
	}
	return oapi.GetMe200JSONResponse(toMe(u)), nil
}

func (h *handlers) PatchMe(ctx context.Context, req oapi.PatchMeRequestObject) (oapi.PatchMeResponseObject, error) {
	p, _ := principalFrom(ctx)
	b := req.Body
	u, err := h.accounts.PatchMe(ctx, p, usecase.MePatch{
		DisplayName:        b.DisplayName,
		DefaultModelPreset: b.DefaultModelPreset,
		Timezone:           b.Timezone,
		Locale:             b.Locale,
	})
	if err != nil {
		return nil, err
	}
	return oapi.PatchMe200JSONResponse(toMe(u)), nil
}

func (h *handlers) ListMySessions(ctx context.Context, _ oapi.ListMySessionsRequestObject) (oapi.ListMySessionsResponseObject, error) {
	p, _ := principalFrom(ctx)
	list, err := h.accounts.ListMySessions(ctx, p)
	if err != nil {
		return nil, err
	}
	return oapi.ListMySessions200JSONResponse{Items: toDeviceSessions(list, p)}, nil
}

func (h *handlers) DeleteMySession(ctx context.Context, req oapi.DeleteMySessionRequestObject) (oapi.DeleteMySessionResponseObject, error) {
	p, _ := principalFrom(ctx)
	if err := h.accounts.DeleteMySession(ctx, p, req.SessionId); err != nil {
		return nil, err
	}
	return oapi.DeleteMySession204Response{}, nil
}
