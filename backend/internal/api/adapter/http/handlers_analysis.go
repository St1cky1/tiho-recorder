package http

import (
	"context"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http/oapi"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

// ─── разбор, задачи, идеи, модели

func (h *handlers) ReanalyzeRecording(ctx context.Context, req oapi.ReanalyzeRecordingRequestObject) (oapi.ReanalyzeRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	d, err := h.analyses.Reanalyze(ctx, p, req.RecordingId, req.Body.ModelPreset)
	if err != nil {
		return nil, err
	}
	return oapi.ReanalyzeRecording202JSONResponse(toRecordingDetail(d)), nil
}

func (h *handlers) ExportRecording(ctx context.Context, req oapi.ExportRecordingRequestObject) (oapi.ExportRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	section, format := domain.ExportSummary, domain.ExportMarkdown
	if req.Params.Section != nil {
		section = domain.ExportSection(*req.Params.Section)
	}
	if req.Params.Format != nil {
		format = domain.ExportFormat(*req.Params.Format)
	}
	text, err := h.analyses.Export(ctx, p, req.RecordingId, section, format)
	if err != nil {
		return nil, err
	}
	return oapi.ExportRecording200TextResponse(text), nil
}

func (h *handlers) ListTasks(ctx context.Context, req oapi.ListTasksRequestObject) (oapi.ListTasksResponseObject, error) {
	p, _ := principalFrom(ctx)
	q := req.Params
	page, err := h.analyses.ListTasks(ctx, p, usecase.TaskListInput{
		Status: enumPtr(q.Status), RecordingID: q.RecordingId, DueFrom: q.DueFrom, DueTo: q.DueTo, Cursor: q.Cursor, Limit: q.Limit,
	})
	if err != nil {
		return nil, err
	}
	items := make([]oapi.Task, len(page.Items))
	for i, t := range page.Items {
		items[i] = toTask(t)
	}
	return oapi.ListTasks200JSONResponse{Items: items, NextCursor: page.NextCursor}, nil
}

func (h *handlers) PatchTask(ctx context.Context, req oapi.PatchTaskRequestObject) (oapi.PatchTaskResponseObject, error) {
	p, _ := principalFrom(ctx)
	b := req.Body
	patch := domain.TaskPatch{Text: b.Text, DueHint: b.DueHint, DueHasTime: b.DueHasTime}
	if b.Status != nil {
		st, err := domain.ParseTaskStatus(string(*b.Status))
		if err != nil {
			return nil, err
		}
		patch.Status = &st
	}
	if b.DueAt.IsSpecified() {
		if b.DueAt.IsNull() {
			patch.ClearDue = true
		} else {
			at := b.DueAt.MustGet()
			patch.DueAt = &at
		}
	}
	t, err := h.analyses.PatchTask(ctx, p, req.TaskId, patch)
	if err != nil {
		return nil, err
	}
	return oapi.PatchTask200JSONResponse(toTask(t)), nil
}

func (h *handlers) ListIdeas(ctx context.Context, req oapi.ListIdeasRequestObject) (oapi.ListIdeasResponseObject, error) {
	p, _ := principalFrom(ctx)
	page, err := h.analyses.ListIdeas(ctx, p, req.Params.Cursor, req.Params.Limit)
	if err != nil {
		return nil, err
	}
	items := make([]oapi.Idea, len(page.Items))
	for i, it := range page.Items {
		items[i] = oapi.Idea{CreatedAt: it.CreatedAt, RecordingId: it.RecordingID, RecordingTitle: it.RecordingTitle, Text: it.Text}
	}
	out := oapi.ListIdeas200JSONResponse{Items: items, NextCursor: page.NextCursor}
	return out, nil
}

func (h *handlers) ListModels(ctx context.Context, _ oapi.ListModelsRequestObject) (oapi.ListModelsResponseObject, error) {
	presets, def := h.analyses.Models(ctx)
	items := make([]oapi.ModelPreset, len(presets))
	for i, m := range presets {
		items[i] = oapi.ModelPreset{Id: m.ID, Title: m.Title, Available: m.Available}
		if m.Description != "" {
			desc := m.Description
			items[i].Description = &desc
		}
	}
	return oapi.ListModels200JSONResponse{Default: def, Items: items}, nil
}

// ─── преобразования

func toTask(t domain.Task) oapi.Task {
	out := oapi.Task{
		Id:           t.ID,
		RecordingId:  t.RecordingID,
		Text:         t.Text,
		Evidence:     t.Evidence,
		DueHint:      t.DueHint,
		DueAt:        t.DueAt,
		DueHasTime:   t.DueHasTime,
		SegmentStart: t.SegmentStart,
		Status:       oapi.TaskStatus(t.Status),
		CreatedAt:    t.CreatedAt,
	}
	edited, updated := t.Edited, t.UpdatedAt
	out.Edited, out.UpdatedAt = &edited, &updated
	if t.RecordingTitle != "" {
		title := t.RecordingTitle
		out.RecordingTitle = &title
	}
	return out
}

func toAnalysis(a domain.Analysis) *oapi.Analysis {
	preset := a.ModelPreset
	return &oapi.Analysis{
		Title:         a.Title,
		Category:      a.Category,
		Summary:       a.Summary,
		KeyPoints:     a.KeyPoints,
		Ideas:         a.Ideas,
		Uncertainties: a.Uncertainties,
		Model:         a.Model,
		ModelPreset:   &preset,
		CreatedAt:     a.CreatedAt,
	}
}
