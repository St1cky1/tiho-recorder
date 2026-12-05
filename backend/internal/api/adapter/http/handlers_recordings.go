package http

import (
	"context"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http/oapi"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

// ─── загрузки

func (h *handlers) CreateUpload(ctx context.Context, req oapi.CreateUploadRequestObject) (oapi.CreateUploadResponseObject, error) {
	p, _ := principalFrom(ctx)
	b := req.Body
	v, created, err := h.recordings.CreateUpload(ctx, p, req.Params.IdempotencyKey, domain.UploadRequest{
		Filename:        b.Filename,
		ContentType:     b.ContentType,
		Bytes:           int64(b.Bytes),
		SHA256:          b.Sha256,
		DurationSeconds: b.DurationSeconds,
		RecordedAt:      b.RecordedAt,
		Source:          enumPtr(b.Source),
		ModelPreset:     b.ModelPreset,
	})
	if err != nil {
		return nil, err
	}
	if created {
		return oapi.CreateUpload201JSONResponse(toUpload(v)), nil
	}
	return oapi.CreateUpload200JSONResponse(toUpload(v)), nil
}

func (h *handlers) GetUpload(ctx context.Context, req oapi.GetUploadRequestObject) (oapi.GetUploadResponseObject, error) {
	p, _ := principalFrom(ctx)
	v, err := h.recordings.GetUpload(ctx, p, req.UploadId)
	if err != nil {
		return nil, err
	}
	return oapi.GetUpload200JSONResponse(toUpload(v)), nil
}

func (h *handlers) AbortUpload(ctx context.Context, req oapi.AbortUploadRequestObject) (oapi.AbortUploadResponseObject, error) {
	p, _ := principalFrom(ctx)
	if err := h.recordings.AbortUpload(ctx, p, req.UploadId); err != nil {
		return nil, err
	}
	return oapi.AbortUpload204Response{}, nil
}

func (h *handlers) CompleteUpload(ctx context.Context, req oapi.CompleteUploadRequestObject) (oapi.CompleteUploadResponseObject, error) {
	p, _ := principalFrom(ctx)
	v, created, err := h.recordings.CompleteUpload(ctx, p, req.UploadId)
	if err != nil {
		return nil, err
	}
	if created {
		return oapi.CompleteUpload201JSONResponse(toUpload(v)), nil
	}
	return oapi.CompleteUpload200JSONResponse(toUpload(v)), nil
}

// ─── записи

func (h *handlers) ListRecordings(ctx context.Context, req oapi.ListRecordingsRequestObject) (oapi.ListRecordingsResponseObject, error) {
	p, _ := principalFrom(ctx)
	q := req.Params
	page, err := h.recordings.List(ctx, p, usecase.ListInput{
		Trash:        q.Trash != nil && *q.Trash,
		UpdatedSince: q.UpdatedSince,
		Category:     q.Category,
		Favorite:     q.Favorite,
		Status:       enumPtr(q.Status),
		Query:        q.Q,
		Cursor:       q.Cursor,
		Limit:        q.Limit,
	})
	if err != nil {
		return nil, err
	}
	items := make([]oapi.RecordingSummary, len(page.Items))
	for i, r := range page.Items {
		items[i] = toRecordingSummary(r)
		if ex, ok := page.Extras[r.ID]; ok {
			items[i].SummaryPreview, items[i].TaskCounts = ex.SummaryPreview, taskCounts(ex.Suggested, ex.Accepted)
		}
	}
	return oapi.ListRecordings200JSONResponse{Items: items, NextCursor: page.NextCursor, ServerTime: &page.ServerTime}, nil
}

func (h *handlers) GetRecording(ctx context.Context, req oapi.GetRecordingRequestObject) (oapi.GetRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	r, err := h.recordings.Get(ctx, p, req.RecordingId)
	if err != nil {
		return nil, err
	}
	return oapi.GetRecording200JSONResponse(toRecordingDetail(r)), nil
}

func (h *handlers) PatchRecording(ctx context.Context, req oapi.PatchRecordingRequestObject) (oapi.PatchRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	b := req.Body
	r, err := h.recordings.Patch(ctx, p, req.RecordingId, domain.RecordingPatch{Title: b.Title, Category: b.Category, Favorite: b.Favorite})
	if err != nil {
		return nil, err
	}
	return oapi.PatchRecording200JSONResponse(toRecordingDetail(r)), nil
}

func (h *handlers) DeleteRecording(ctx context.Context, req oapi.DeleteRecordingRequestObject) (oapi.DeleteRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	if err := h.recordings.Delete(ctx, p, req.RecordingId); err != nil {
		return nil, err
	}
	return oapi.DeleteRecording204Response{}, nil
}

func (h *handlers) TrashRecording(ctx context.Context, req oapi.TrashRecordingRequestObject) (oapi.TrashRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	r, err := h.recordings.Trash(ctx, p, req.RecordingId)
	if err != nil {
		return nil, err
	}
	return oapi.TrashRecording200JSONResponse(toRecordingDetail(r)), nil
}

func (h *handlers) RestoreRecording(ctx context.Context, req oapi.RestoreRecordingRequestObject) (oapi.RestoreRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	r, err := h.recordings.Restore(ctx, p, req.RecordingId)
	if err != nil {
		return nil, err
	}
	return oapi.RestoreRecording200JSONResponse(toRecordingDetail(r)), nil
}

func (h *handlers) CancelRecording(ctx context.Context, req oapi.CancelRecordingRequestObject) (oapi.CancelRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	r, err := h.recordings.Cancel(ctx, p, req.RecordingId)
	if err != nil {
		return nil, err
	}
	return oapi.CancelRecording200JSONResponse(toRecordingDetail(r)), nil
}

func (h *handlers) RetryRecording(ctx context.Context, req oapi.RetryRecordingRequestObject) (oapi.RetryRecordingResponseObject, error) {
	p, _ := principalFrom(ctx)
	r, err := h.recordings.Retry(ctx, p, req.RecordingId)
	if err != nil {
		return nil, err
	}
	return oapi.RetryRecording200JSONResponse(toRecordingDetail(r)), nil
}

func (h *handlers) GetOriginalAudio(ctx context.Context, req oapi.GetOriginalAudioRequestObject) (oapi.GetOriginalAudioResponseObject, error) {
	p, _ := principalFrom(ctx)
	url, err := h.recordings.OriginalURL(ctx, p, req.RecordingId)
	if err != nil {
		return nil, err
	}
	return oapi.GetOriginalAudio302Response{Headers: oapi.GetOriginalAudio302ResponseHeaders{Location: &url}}, nil
}

// ─── преобразования

func toUpload(v usecase.UploadView) oapi.Upload {
	u := v.Upload
	out := oapi.Upload{
		Id:           u.ID,
		Status:       oapi.UploadStatus(v.Status),
		Bytes:        int(u.Bytes),
		PartSize:     int(u.PartSize),
		ExpiresAt:    u.ExpiresAt,
		UrlsExpireAt: v.URLsExpireAt,
		Duplicate:    u.Duplicate,
	}
	if v.Parts != nil {
		parts := make([]oapi.UploadPart, len(v.Parts))
		for i, p := range v.Parts {
			parts[i] = oapi.UploadPart{Number: p.Number, Url: p.URL, Uploaded: p.Uploaded}
		}
		out.Parts = &parts
	}
	if v.Recording != nil {
		s := toRecordingSummary(*v.Recording)
		out.Recording = &s
	}
	return out
}

func toRecordingSummary(r domain.Recording) oapi.RecordingSummary {
	bytes := int(r.Bytes)
	filename := r.Filename
	source := oapi.RecordingSummarySource(r.Source)
	peaks := r.Peaks
	if peaks == nil {
		peaks = []float32{}
	}
	return oapi.RecordingSummary{
		Id:              r.ID,
		Title:           r.Title,
		Category:        r.Category,
		Status:          oapi.RecordingStatus(r.Status),
		Favorite:        r.Favorite,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
		DeletedAt:       r.DeletedAt,
		RecordedAt:      r.RecordedAt,
		Version:         r.Version,
		AudioReady:      r.PlaybackKey != nil,
		Peaks:           peaks,
		Progress:        r.Progress,
		DurationSeconds: r.DurationSeconds,
		Bytes:           &bytes,
		Filename:        &filename,
		Source:          &source,
		Error:           toProcessingError(r),
	}
}

func toRecordingDetail(d domain.RecordingDetail) oapi.RecordingDetail {
	s := toRecordingSummary(d.Recording)
	source := oapi.RecordingDetailSource(d.Source)
	out := oapi.RecordingDetail{
		Id:                 s.Id,
		Title:              s.Title,
		Category:           s.Category,
		Status:             s.Status,
		Progress:           s.Progress,
		Favorite:           s.Favorite,
		CreatedAt:          s.CreatedAt,
		UpdatedAt:          s.UpdatedAt,
		DeletedAt:          s.DeletedAt,
		RecordedAt:         s.RecordedAt,
		Version:            s.Version,
		AudioReady:         s.AudioReady,
		Peaks:              s.Peaks,
		DurationSeconds:    s.DurationSeconds,
		Bytes:              s.Bytes,
		Filename:           s.Filename,
		Source:             &source,
		Error:              s.Error,
		Transcript:         "",
		Segments:           []oapi.Segment{},
		Tasks:              make([]oapi.Task, len(d.Tasks)),
		PendingModelPreset: d.PendingPreset(),
	}
	var suggested, accepted int
	for i, t := range d.Tasks {
		out.Tasks[i] = toTask(t)
		switch t.Status {
		case domain.TaskSuggested:
			suggested++
		case domain.TaskAccepted:
			accepted++
		}
	}
	if a := d.Analysis; a != nil {
		out.Analysis = toAnalysis(*a)
		preview := string([]rune(a.Summary)[:min(len([]rune(a.Summary)), 300)])
		out.SummaryPreview, out.TaskCounts = &preview, taskCounts(suggested, accepted)
	}
	if t := d.Transcript; t != nil {
		out.Transcript = t.Text
		if t.Language != "" {
			lang := t.Language
			out.Language = &lang
		}
		out.Segments = make([]oapi.Segment, len(t.Segments))
		for i, seg := range t.Segments {
			out.Segments[i] = oapi.Segment{Start: float32(seg.Start), End: float32(seg.End), Text: seg.Text}
		}
	}
	return out
}

func toProcessingError(r domain.Recording) *oapi.ProcessingError {
	if r.ErrorCode == nil {
		return nil
	}
	msg := ""
	if r.ErrorMessage != nil {
		msg = *r.ErrorMessage
	}
	out := &oapi.ProcessingError{Code: oapi.ProcessingErrorCode(*r.ErrorCode), Message: msg}
	if *r.ErrorCode == domain.ErrorAnalysisFailed {
		available := true // разбор начинается только с готовой расшифровкой
		out.TranscriptAvailable = &available
	}
	return out
}

// taskCounts — счётчики задач карточки (тип ответа — анонимная структура контракта).
func taskCounts(suggested, accepted int) *struct {
	Accepted  *int `json:"accepted,omitempty"`
	Suggested *int `json:"suggested,omitempty"`
} {
	return &struct {
		Accepted  *int `json:"accepted,omitempty"`
		Suggested *int `json:"suggested,omitempty"`
	}{Accepted: &accepted, Suggested: &suggested}
}
