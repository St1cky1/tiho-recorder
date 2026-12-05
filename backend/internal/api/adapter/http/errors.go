// Package http — HTTP-адаптер сервиса api: роутер chi, middleware и обработчики поверх
// сгенерированного из контракта кода (пакет oapi).
package http

import (
	"encoding/json"
	"net/http"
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
