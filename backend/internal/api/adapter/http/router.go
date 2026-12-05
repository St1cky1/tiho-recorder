package http

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http/oapi"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

// ReadyPath — проверка готовности для Compose и оркестратора. Не входит в публичный контракт:
// это служебный адрес, он отвечает только ok / not_ready, без подробностей.
const ReadyPath = "/readyz"

// Options — зависимости и настройки роутера.
type Options struct {
	Log            *slog.Logger
	System         *usecase.System
	AllowedHosts   []string
	RequestTimeout time.Duration
	MaxBodyBytes   int64
}

// NewRouter собирает HTTP-обработчик сервиса api.
func NewRouter(o Options) http.Handler {
	r := chi.NewRouter()
	r.Use(
		requestID,
		accessLog(o.Log),
		recoverer(o.Log),
		allowHosts(o.AllowedHosts),
		limitBody(o.MaxBodyBytes),
		deadline(o.RequestTimeout),
	)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, codeNotFound, "Не найдено.")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, codeMethodNotAllowed, "Метод не поддерживается.")
	})

	h := &handlers{log: o.Log, system: o.System}
	r.Get(ReadyPath, h.ready)

	strict := oapi.NewStrictHandlerWithOptions(h, nil, oapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  h.requestError,
		ResponseErrorHandlerFunc: h.responseError,
	})
	oapi.HandlerWithOptions(strict, oapi.ChiServerOptions{
		BaseRouter:       r,
		ErrorHandlerFunc: h.requestError,
	})
	return r
}

// handlers реализует oapi.StrictServerInterface: по методу на операцию контракта.
type handlers struct {
	log    *slog.Logger
	system *usecase.System
}

var _ oapi.StrictServerInterface = (*handlers)(nil)

func (h *handlers) GetHealth(_ context.Context, _ oapi.GetHealthRequestObject) (oapi.GetHealthResponseObject, error) {
	info := h.system.Health()
	return oapi.GetHealth200JSONResponse{
		Status:             oapi.GetHealth200JSONResponseBodyStatusOk,
		ApiVersion:         info.APIVersion,
		RegistrationMode:   oapi.GetHealth200JSONResponseBodyRegistrationMode(info.RegistrationMode),
		MaxUploadBytes:     int(info.Limits.MaxUploadBytes),
		MaxDurationSeconds: int(info.Limits.MaxDurationSeconds),
	}, nil
}

func (h *handlers) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.system.Ready(ctx); err != nil {
		h.log.LogAttrs(r.Context(), slog.LevelWarn, "not ready",
			slog.String("request_id", RequestID(r.Context())),
			slog.String("error", err.Error()),
		)
		writeError(w, http.StatusServiceUnavailable, codeNotReady, "Сервер не готов.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// requestError — запрос не прошёл разбор по контракту. Текст ошибки разбора клиенту не отдаём:
// он может процитировать присланные данные.
func (h *handlers) requestError(w http.ResponseWriter, _ *http.Request, err error) {
	if isBodyTooLarge(err) {
		writeError(w, http.StatusRequestEntityTooLarge, codeBodyTooLarge, "Слишком большой запрос.")
		return
	}
	writeError(w, http.StatusBadRequest, codeValidation, "Некорректный запрос.")
}

// responseError — обработчик вернул ошибку, которую не превратил в ответ контракта.
func (h *handlers) responseError(w http.ResponseWriter, r *http.Request, err error) {
	h.log.LogAttrs(r.Context(), slog.LevelError, "handler error",
		slog.String("request_id", RequestID(r.Context())),
		slog.String("error", err.Error()),
	)
	writeError(w, http.StatusInternalServerError, codeInternal, "Внутренняя ошибка сервера.")
}
