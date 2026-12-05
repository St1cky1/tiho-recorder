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
	Accounts       *usecase.Accounts
	Recordings     *usecase.Recordings
	Analyses       *usecase.Analyses
	AllowedHosts   []string
	RequestTimeout time.Duration
	MaxBodyBytes   int64
	CookieSecure   bool // Secure у cookie сеанса; выключается только для локальной разработки по HTTP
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

	auth := &authenticator{accounts: o.Accounts, cookieSecure: o.CookieSecure}
	h := &handlers{log: o.Log, system: o.System, accounts: o.Accounts, recordings: o.Recordings, analyses: o.Analyses, auth: auth}
	r.Get(ReadyPath, h.ready)
	r.With(auth.middleware).Get(PlaybackPath, h.playback)

	strict := oapi.NewStrictHandlerWithOptions(h, nil, oapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  h.requestError,
		ResponseErrorHandlerFunc: h.responseError,
	})
	// Авторизация навешана на маршруты контракта до разбора параметров и тела: без сеанса — сразу 401.
	oapi.HandlerWithOptions(strict, oapi.ChiServerOptions{
		BaseRouter:       r.With(auth.middleware),
		ErrorHandlerFunc: h.requestError,
	})
	return r
}

// handlers реализует oapi.StrictServerInterface: по методу на операцию контракта.
type handlers struct {
	log        *slog.Logger
	system     *usecase.System
	accounts   *usecase.Accounts
	recordings *usecase.Recordings
	analyses   *usecase.Analyses
	auth       *authenticator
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

// responseError — обработчик вернул ошибку. Ошибки сценариев становятся ответами контракта,
// остальное — 500 с записью в лог (в тексте ошибок нет содержимого записей: это правило для всего кода).
func (h *handlers) responseError(w http.ResponseWriter, r *http.Request, err error) {
	if writeDomainError(w, err) {
		return
	}
	h.log.LogAttrs(r.Context(), slog.LevelError, "handler error",
		slog.String("request_id", RequestID(r.Context())),
		slog.String("error", err.Error()),
	)
	writeError(w, http.StatusInternalServerError, codeInternal, "Внутренняя ошибка сервера.")
}
