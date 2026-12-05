// Package logger настраивает log/slog: JSON в stdout, одно поле service на всех строках.
//
// Правило для всего кода: в логи пишутся только идентификаторы, этапы, длительности и коды ошибок.
// Тексты записей, расшифровки, разборы, коды входа, токены и строки подключения — никогда.
package logger

import (
	"io"
	"log/slog"
)

// New возвращает JSON-логгер с полем service.
func New(w io.Writer, service string, level slog.Level) *slog.Logger {
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	return slog.New(h).With(slog.String("service", service))
}
