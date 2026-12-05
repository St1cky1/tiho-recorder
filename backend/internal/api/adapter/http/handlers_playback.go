package http

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// PlaybackPath — getPlaybackAudio из контракта. Обработчик написан вручную, а не через strict-сервер:
// ответ — поток из S3, которому нужны свои сроки (телефон на медленной сети качает дольше общего срока запроса).
const PlaybackPath = "/api/v1/recordings/{recording_id}/audio"

// playbackTimeout — сколько может идти один ответ плеера.
const playbackTimeout = 15 * time.Minute

// playback отдаёт копию записи для плеера (AAC в M4A) с поддержкой одного диапазона Range.
// Через api, а не редиректом на S3: плеер прислал бы в S3 и свой Bearer-токен.
func (h *handlers) playback(w http.ResponseWriter, r *http.Request) {
	p, _ := principalFrom(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "recording_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, codeValidation, "Некорректное поле recording_id.")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), playbackTimeout)
	defer cancel()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(playbackTimeout))

	f, err := h.recordings.Playback(ctx, p, id)
	if err != nil {
		h.responseError(w, r, err)
		return
	}
	start, length, partial, ok := parseRange(r.Header.Get("Range"), f.Size)
	if !ok {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", f.Size))
		writeError(w, http.StatusRequestedRangeNotSatisfiable, "range_not_satisfiable", "Неверный диапазон.")
		return
	}
	body, err := h.recordings.OpenPlayback(ctx, f, start, length)
	if err != nil {
		h.responseError(w, r, err)
		return
	}
	defer func() { _ = body.Close() }()

	hdr := w.Header()
	hdr.Set("Content-Type", "audio/mp4")
	hdr.Set("Accept-Ranges", "bytes")
	hdr.Set("Cache-Control", "private, max-age=3600")
	hdr.Set("Content-Length", strconv.FormatInt(length, 10))
	status := http.StatusOK
	if partial {
		hdr.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, start+length-1, f.Size))
		status = http.StatusPartialContent
	}
	w.WriteHeader(status)
	if _, err := io.Copy(w, body); err != nil {
		// Обычно телефон закрыл соединение (перемотка, пауза): это не ошибка сервера.
		h.log.LogAttrs(r.Context(), slog.LevelDebug, "playback stream interrupted",
			slog.String("request_id", RequestID(r.Context())), slog.String("error", err.Error()))
	}
}

// parseRange разбирает заголовок Range для файла размером size. Поддерживается один диапазон:
// bytes=a-b, bytes=a-, bytes=-n. Без заголовка, с несколькими диапазонами или с ошибкой синтаксиса —
// весь файл (RFC 9110 разрешает так делать). ok=false — диапазон за пределами файла (416).
func parseRange(h string, size int64) (start, length int64, partial, ok bool) {
	full := func() (int64, int64, bool, bool) { return 0, size, false, true }
	spec, found := strings.CutPrefix(strings.TrimSpace(h), "bytes=")
	if !found || strings.Contains(spec, ",") {
		return full()
	}
	first, last, found := strings.Cut(strings.TrimSpace(spec), "-")
	if !found {
		return full()
	}
	if first == "" { // последние n байт
		n, err := strconv.ParseInt(last, 10, 64)
		if err != nil || n < 0 {
			return full()
		}
		if n == 0 {
			return 0, 0, false, false
		}
		n = min(n, size)
		return size - n, n, true, true
	}
	a, err := strconv.ParseInt(first, 10, 64)
	if err != nil || a < 0 {
		return full()
	}
	b := size - 1
	if last != "" {
		if b, err = strconv.ParseInt(last, 10, 64); err != nil || b < a {
			return full()
		}
		b = min(b, size-1)
	}
	if a >= size {
		return 0, 0, false, false
	}
	return a, b - a + 1, true, true
}
