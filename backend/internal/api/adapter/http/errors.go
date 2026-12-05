// Package http — HTTP-адаптер сервиса api: роутер chi, middleware и обработчики поверх
// сгенерированного из контракта кода (пакет oapi).
package http

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

// Коды ошибок, общие для всех ручек. Клиенты решают по code, message показывают человеку.
const (
	codeNotFound         = "not_found"
	codeMethodNotAllowed = "method_not_allowed"
	codeValidation       = "validation_error"
	codeBodyTooLarge     = "body_too_large"
	codeHostNotAllowed   = "host_not_allowed"
	codeOriginForbidden  = "origin_forbidden"
	codeNotReady         = "not_ready"
	codeInternal         = "internal"
)

// domainErrors — ответы на ошибки сценариев. Тексты для человека, без данных пользователя.
var domainErrors = []struct {
	err     error
	status  int
	code    string
	message string
}{
	{domain.ErrUnauthenticated, http.StatusUnauthorized, "unauthenticated", "Нужно войти по коду."},
	{domain.ErrSessionExpired, http.StatusUnauthorized, "session_expired", "Сеанс истёк. Введи новый код."},
	{domain.ErrSessionRevoked, http.StatusUnauthorized, "session_revoked", "Доступ отозван. Введи новый код."},
	{domain.ErrForbidden, http.StatusForbidden, "forbidden", "Недостаточно прав."},
	{domain.ErrOriginRequired, http.StatusForbidden, codeOriginForbidden, "Запрос без Origin отклонён."},
	{domain.ErrCodeInvalid, http.StatusForbidden, "code_invalid", "Код неверный, просрочен или уже использован."},
	{domain.ErrUserBlocked, http.StatusForbidden, "user_blocked", "Доступ заблокирован."},
	{domain.ErrRegistrationClosed, http.StatusForbidden, "registration_closed", "Запросить доступ из приложения нельзя: попроси код у админа."},
	{domain.ErrNotFound, http.StatusNotFound, codeNotFound, "Не найдено."},
	{domain.ErrAlreadyDecided, http.StatusConflict, "already_decided", "По заявке уже принято решение."},
	{domain.ErrCannotModifySelf, http.StatusConflict, "cannot_modify_self", "Свои роль и статус менять нельзя."},
	{domain.ErrInvalidState, http.StatusConflict, "invalid_state", "Действие недоступно в текущем состоянии записи."},
	{domain.ErrNotInTrash, http.StatusConflict, "not_in_trash", "Удалить навсегда можно только запись из корзины."},
	{domain.ErrModelUnavailable, http.StatusConflict, "model_unavailable", "Эта модель сейчас недоступна. Выбери другую или попробуй позже."},
	{domain.ErrNotReady, http.StatusConflict, "not_ready", "Запись ещё не разобрана."},
	{domain.ErrUploadClosed, http.StatusConflict, "upload_closed", "Загрузка отменена, истекла или уже завершена."},
	{domain.ErrUploadIncomplete, http.StatusConflict, "upload_incomplete", "Загружены не все части файла."},
	{domain.ErrFileTooLarge, http.StatusRequestEntityTooLarge, "file_too_large", "Файл больше допустимого размера."},
	{domain.ErrAudioTooLong, http.StatusRequestEntityTooLarge, "audio_too_long", "Запись длиннее допустимого."},
	{domain.ErrUnsupportedMedia, http.StatusUnsupportedMediaType, "unsupported_media", "Можно загружать только аудио."},
}

// writeDomainError отвечает на ошибку сценария. Возвращает false, если ошибка не из домена
// (тогда это внутренняя ошибка, её пишет в лог и превращает в 500 вызывающий код).
func writeDomainError(w http.ResponseWriter, err error) bool {
	var verr *domain.ValidationError
	if errors.As(err, &verr) {
		writeError(w, http.StatusBadRequest, codeValidation, "Некорректное поле "+verr.Field+".")
		return true
	}
	var rerr *domain.RateLimitedError
	if errors.As(err, &rerr) {
		secs := int(math.Ceil(rerr.RetryAfter.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(max(secs, 1)))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много попыток. Попробуй позже.")
		return true
	}
	for _, d := range domainErrors {
		if errors.Is(err, d.err) {
			writeError(w, d.status, d.code, d.message)
			return true
		}
	}
	return false
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeError отвечает в формате контракта: {"error": {"code": "...", "message": "..."}}.
// message — фиксированный текст для человека; внутренние ошибки и данные пользователя сюда не попадают.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
