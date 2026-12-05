// Package config — разбор переменных окружения, общий для всех Go-сервисов.
// Глобального состояния нет: каждый сервис собирает свою структуру настроек через Env.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"
)

// Env читает переменные и копит ошибки, чтобы показать все сразу, а не чинить конфиг по одной.
// Значения переменных в текст ошибок не попадают только для Required: остальные безопасно показывать.
type Env struct {
	getenv func(string) string
	errs   []error
}

// NewEnv принимает функцию чтения переменных: os.Getenv в проде, словарь в тестах.
func NewEnv(getenv func(string) string) *Env { return &Env{getenv: getenv} }

// Err возвращает все накопленные ошибки или nil.
func (e *Env) Err() error { return errors.Join(e.errs...) }

// Fail добавляет ошибку проверки, найденную вызывающим кодом.
func (e *Env) Fail(key string, err error) { e.errs = append(e.errs, fmt.Errorf("%s: %w", key, err)) }

// String возвращает значение или def, если переменная пустая.
func (e *Env) String(key, def string) string {
	if v := strings.TrimSpace(e.getenv(key)); v != "" {
		return v
	}
	return def
}

// Required возвращает значение или запоминает ошибку, если переменной нет.
func (e *Env) Required(key string) string {
	v := strings.TrimSpace(e.getenv(key))
	if v == "" {
		e.errs = append(e.errs, fmt.Errorf("%s is required", key))
	}
	return v
}

// Duration разбирает положительную длительность вида 15s.
func (e *Env) Duration(key string, def time.Duration) time.Duration {
	s := e.String(key, "")
	if s == "" {
		return def
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		e.errs = append(e.errs, fmt.Errorf("%s: want a positive duration like 15s, got %q", key, s))
		return def
	}
	return d
}

// PositiveInt разбирает целое больше нуля.
func (e *Env) PositiveInt(key string, def int64) int64 {
	s := e.String(key, "")
	if s == "" {
		return def
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		e.errs = append(e.errs, fmt.Errorf("%s: want a positive integer, got %q", key, s))
		return def
	}
	return n
}

// LogLevel разбирает debug, info, warn или error.
func (e *Env) LogLevel(key string, def slog.Level) slog.Level {
	s := e.String(key, "")
	if s == "" {
		return def
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(s)); err != nil {
		e.errs = append(e.errs, fmt.Errorf("%s: want debug, info, warn or error, got %q", key, s))
		return def
	}
	return l
}

// Hosts разбирает список имён хостов через запятую, в нижнем регистре.
// Схема и порт не указываются: сравнение идёт только по имени. IPv6 пишется без скобок.
func (e *Env) Hosts(key, def string) []string {
	var out []string
	for h := range strings.SplitSeq(e.String(key, def), ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		if strings.ContainsAny(h, "/:[]") && net.ParseIP(h) == nil {
			e.errs = append(e.errs, fmt.Errorf("%s: %q must be a bare host name without scheme or port", key, h))
			continue
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		e.errs = append(e.errs, fmt.Errorf("%s must list at least one host", key))
	}
	return out
}

// Bool разбирает true/false (а также 1/0).
func (e *Env) Bool(key string, def bool) bool {
	s := e.String(key, "")
	if s == "" {
		return def
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		e.errs = append(e.errs, fmt.Errorf("%s: want true or false, got %q", key, s))
		return def
	}
	return b
}

// List разбирает непустой список через запятую, без пустых элементов.
func (e *Env) List(key, def string) []string {
	var out []string
	for v := range strings.SplitSeq(e.String(key, def), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		e.errs = append(e.errs, fmt.Errorf("%s must list at least one value", key))
	}
	return out
}

// Secret читает обязательный секрет не короче minLen байт. Значение в ошибки не попадает.
func (e *Env) Secret(key string, minLen int) []byte {
	v := e.Required(key)
	if v != "" && len(v) < minLen {
		e.errs = append(e.errs, fmt.Errorf("%s must be at least %d bytes", key, minLen))
	}
	return []byte(v)
}
