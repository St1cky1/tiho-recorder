package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

func newTestRouter(t *testing.T, db usecase.Pinger, logs io.Writer) http.Handler {
	t.Helper()
	if logs == nil {
		logs = io.Discard
	}
	return NewRouter(Options{
		Log:            slog.New(slog.NewJSONHandler(logs, nil)),
		System:         usecase.NewSystem(db, domain.RegistrationClosed, usecase.Limits{MaxUploadBytes: 104857600, MaxDurationSeconds: 2700}),
		AllowedHosts:   []string{"localhost", "tiho.example.com", "::1"},
		RequestTimeout: time.Second,
		MaxBodyBytes:   16,
	})
}

func do(h http.Handler, method, target string, body io.Reader, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, body)
	req.Host = "localhost:8080"
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorDetail {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	if body.Error.Message == "" {
		t.Errorf("empty message")
	}
	return body.Error
}

func TestHealthMatchesContract(t *testing.T) {
	rec := do(newTestRouter(t, fakeDB{}, nil), http.MethodGet, "/api/v1/health", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"status":               "ok",
		"api_version":          "1",
		"registration_mode":    "closed",
		"max_upload_bytes":     float64(104857600),
		"max_duration_seconds": float64(2700),
	}
	if len(got) != len(want) {
		t.Errorf("fields = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestHealthDoesNotNeedDatabase(t *testing.T) {
	rec := do(newTestRouter(t, fakeDB{err: errors.New("down")}, nil), http.MethodGet, "/api/v1/health", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestReady(t *testing.T) {
	rec := do(newTestRouter(t, fakeDB{}, nil), http.MethodGet, ReadyPath, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	rec = do(newTestRouter(t, fakeDB{err: errors.New("connection refused")}, nil), http.MethodGet, ReadyPath, nil, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
	if e := decodeError(t, rec); e.Code != codeNotReady {
		t.Errorf("code = %q", e.Code)
	}
	if strings.Contains(rec.Body.String(), "connection refused") {
		t.Errorf("internal error leaked to client: %s", rec.Body)
	}
}

func TestHostCheck(t *testing.T) {
	h := newTestRouter(t, fakeDB{}, nil)
	for _, host := range []string{"localhost", "LOCALHOST:8080", "tiho.example.com", "[::1]:8080"} {
		if rec := do(h, http.MethodGet, "/api/v1/health", nil, map[string]string{"Host": host}); rec.Code != http.StatusOK {
			t.Errorf("Host %q: status = %d", host, rec.Code)
		}
	}
	for _, host := range []string{"evil.example.com", "tiho.example.com.evil.net", "127.0.0.1"} {
		rec := do(h, http.MethodGet, "/api/v1/health", nil, map[string]string{"Host": host})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("Host %q: status = %d", host, rec.Code)
			continue
		}
		if e := decodeError(t, rec); e.Code != codeHostNotAllowed {
			t.Errorf("Host %q: code = %q", host, e.Code)
		}
	}
}

func TestOriginCheck(t *testing.T) {
	h := newTestRouter(t, fakeDB{}, nil)
	if rec := do(h, http.MethodGet, "/api/v1/health", nil, map[string]string{"Origin": "https://tiho.example.com"}); rec.Code != http.StatusOK {
		t.Errorf("same origin: status = %d", rec.Code)
	}
	for _, origin := range []string{"https://evil.example.com", "null", "not a url"} {
		rec := do(h, http.MethodGet, "/api/v1/health", nil, map[string]string{"Origin": origin})
		if rec.Code != http.StatusForbidden {
			t.Errorf("Origin %q: status = %d", origin, rec.Code)
			continue
		}
		if e := decodeError(t, rec); e.Code != codeOriginForbidden {
			t.Errorf("Origin %q: code = %q", origin, e.Code)
		}
	}
}

func TestNoCORSHeaders(t *testing.T) {
	rec := do(newTestRouter(t, fakeDB{}, nil), http.MethodOptions, "/api/v1/health", nil, map[string]string{
		"Origin":                        "https://tiho.example.com",
		"Access-Control-Request-Method": "GET",
	})
	for k := range rec.Header() {
		if strings.HasPrefix(k, "Access-Control-") {
			t.Errorf("unexpected CORS header %s", k)
		}
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	h := newTestRouter(t, fakeDB{}, nil)

	rec := do(h, http.MethodGet, "/api/v1/nope", nil, nil)
	if rec.Code != http.StatusNotFound || decodeError(t, rec).Code != codeNotFound {
		t.Errorf("not found: %d %s", rec.Code, rec.Body)
	}

	rec = do(h, http.MethodPost, "/api/v1/health", nil, nil)
	if rec.Code != http.StatusMethodNotAllowed || decodeError(t, rec).Code != codeMethodNotAllowed {
		t.Errorf("method not allowed: %d %s", rec.Code, rec.Body)
	}
}

func TestBodyLimit(t *testing.T) {
	rec := do(newTestRouter(t, fakeDB{}, nil), http.MethodPost, "/api/v1/health", strings.NewReader(strings.Repeat("x", 17)), nil)
	if rec.Code != http.StatusRequestEntityTooLarge || decodeError(t, rec).Code != codeBodyTooLarge {
		t.Errorf("status = %d, body %s", rec.Code, rec.Body)
	}
}

func TestRequestID(t *testing.T) {
	h := newTestRouter(t, fakeDB{}, nil)

	rec := do(h, http.MethodGet, "/api/v1/health", nil, nil)
	if id := rec.Header().Get(requestIDHeader); len(id) != 24 {
		t.Errorf("generated id = %q", id)
	}

	rec = do(h, http.MethodGet, "/api/v1/health", nil, map[string]string{requestIDHeader: "client-trace-0001"})
	if id := rec.Header().Get(requestIDHeader); id != "client-trace-0001" {
		t.Errorf("echoed id = %q", id)
	}

	rec = do(h, http.MethodGet, "/api/v1/health", nil, map[string]string{requestIDHeader: "bad id\nwith newline"})
	if id := rec.Header().Get(requestIDHeader); id == "bad id\nwith newline" || len(id) != 24 {
		t.Errorf("unsafe id accepted: %q", id)
	}
}

func TestAccessLogHasNoQueryOrBody(t *testing.T) {
	var logs bytes.Buffer
	h := newTestRouter(t, fakeDB{}, &logs)
	do(h, http.MethodGet, "/api/v1/health?token=secret-value", nil, nil)

	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &line); err != nil {
		t.Fatalf("log line %q: %v", logs.String(), err)
	}
	if line["route"] != "/api/v1/health" || line["status"] != float64(200) || line["method"] != "GET" {
		t.Errorf("log line = %v", line)
	}
	if strings.Contains(logs.String(), "secret-value") {
		t.Errorf("query leaked into logs: %s", logs.String())
	}
}

func TestRecovererReturnsContractError(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	r := chi.NewRouter()
	r.Use(requestID, recoverer(log))
	r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })

	rec := do(r, http.MethodGet, "/boom", nil, nil)
	if rec.Code != http.StatusInternalServerError || decodeError(t, rec).Code != codeInternal {
		t.Errorf("status = %d, body %s", rec.Code, rec.Body)
	}
	if !strings.Contains(logs.String(), "panic in handler") {
		t.Errorf("panic not logged: %s", logs.String())
	}
}
