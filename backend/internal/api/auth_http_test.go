package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	httpadapter "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http"
	pgrepo "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/testenv"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

// syncBuffer — буфер логов, безопасный для параллельной записи из обработчиков.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type apiClient struct {
	t        *testing.T
	srv      *httptest.Server
	accounts *usecase.Accounts
	logs     *syncBuffer
}

func newAPI(t *testing.T, mode domain.RegistrationMode) *apiClient {
	t.Helper()
	return newAPIWith(t, mode, testenv.Postgres(t), nil)
}

// newAPIWith собирает сервер поверх готовой базы; recordings == nil — без ручек записей.
func newAPIWith(t *testing.T, mode domain.RegistrationMode, pool *pgxpool.Pool, recordings *usecase.Recordings) *apiClient {
	t.Helper()
	accounts, err := usecase.NewAccounts(pgrepo.New(pool), usecase.AccountsConfig{
		RegistrationMode: mode,
		SessionTTL:       30 * 24 * time.Hour,
		DefaultTimezone:  "Europe/Berlin",
		DefaultLocale:    "ru",
		ModelPresets:     []string{"fast", "smart"},
		Pepper:           []byte("test-pepper-0123456789abcdef0123456789"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	srv := httptest.NewServer(httpadapter.NewRouter(httpadapter.Options{
		Log:            slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		System:         usecase.NewSystem(pool, mode, usecase.Limits{MaxUploadBytes: 1, MaxDurationSeconds: 1}),
		Accounts:       accounts,
		Recordings:     recordings,
		AllowedHosts:   []string{"127.0.0.1"},
		RequestTimeout: 5 * time.Second,
		MaxBodyBytes:   1 << 16,
		CookieSecure:   true,
	}))
	t.Cleanup(srv.Close)
	return &apiClient{t: t, srv: srv, accounts: accounts, logs: logs}
}

type resp struct {
	status int
	header http.Header
	body   map[string]any
	raw    string
}

func (r resp) errCode() string {
	e, _ := r.body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func (c *apiClient) do(method, path string, body any, hdr map[string]string) resp {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(c.t.Context(), method, c.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.srv.Client().Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	r := resp{status: res.StatusCode, header: res.Header, raw: string(raw)}
	_ = json.Unmarshal(raw, &r.body)
	return r
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// adminToken заводит админа через CLI-сценарий (так появляется первый админ) и входит по его коду.
func (c *apiClient) adminToken() string {
	c.t.Helper()
	role := "admin"
	_, code, err := c.accounts.CreateUser(c.t.Context(), usecase.SystemAdmin, "Админ", &role)
	if err != nil {
		c.t.Fatal(err)
	}
	r := c.do("POST", "/api/v1/auth/sessions", map[string]any{"code": code.Code, "client": "native", "device_name": "Mac", "platform": "ios"}, nil)
	if r.status != http.StatusCreated {
		c.t.Fatalf("admin login: %d %s", r.status, r.raw)
	}
	return r.body["token"].(string)
}

func TestAuthHTTPNativeFlow(t *testing.T) {
	c := newAPI(t, domain.RegistrationClosed)
	admin := c.adminToken()

	// Админ заводит пользователя и получает код один раз.
	r := c.do("POST", "/api/v1/admin/users", map[string]any{"display_name": "Маша"}, bearer(admin))
	if r.status != http.StatusCreated {
		t.Fatalf("create user: %d %s", r.status, r.raw)
	}
	code := r.body["code"].(map[string]any)["code"].(string)
	userID := r.body["user"].(map[string]any)["id"].(string)
	if len(code) != 9 || code[4] != ' ' {
		t.Fatalf("code format %q", code)
	}

	r = c.do("POST", "/api/v1/auth/sessions", map[string]any{"code": code, "client": "native", "platform": "android"}, nil)
	if r.status != http.StatusCreated || r.header.Get("Set-Cookie") != "" {
		t.Fatalf("login: %d %s %v", r.status, r.raw, r.header)
	}
	token := r.body["token"].(string)
	if u := r.body["user"].(map[string]any); u["display_name"] != "Маша" || u["role"] != "user" || len(u["categories"].([]any)) != 4 {
		t.Fatalf("session user: %v", u)
	}

	r = c.do("GET", "/api/v1/me", nil, bearer(token))
	if r.status != http.StatusOK || r.body["timezone"] != "Europe/Berlin" {
		t.Fatalf("me: %d %s", r.status, r.raw)
	}
	r = c.do("PATCH", "/api/v1/me", map[string]any{"timezone": "Europe/Riga", "locale": "ru"}, bearer(token))
	if r.status != http.StatusOK || r.body["timezone"] != "Europe/Riga" {
		t.Fatalf("patch me: %d %s", r.status, r.raw)
	}
	r = c.do("PATCH", "/api/v1/me", map[string]any{"display_name": ""}, bearer(token))
	if r.status != http.StatusBadRequest || r.errCode() != "validation_error" || !strings.Contains(r.raw, "display_name") {
		t.Fatalf("bad patch: %d %s", r.status, r.raw)
	}
	r = c.do("GET", "/api/v1/me/sessions", nil, bearer(token))
	if items := r.body["items"].([]any); len(items) != 1 || items[0].(map[string]any)["current"] != true {
		t.Fatalf("my sessions: %s", r.raw)
	}

	// Обычный пользователь не админ.
	if r = c.do("GET", "/api/v1/admin/users", nil, bearer(token)); r.status != http.StatusForbidden || r.errCode() != "forbidden" {
		t.Fatalf("user on admin route: %d %s", r.status, r.raw)
	}
	// Без токена — 401 даже при некорректном id в пути: авторизация раньше разбора.
	if r = c.do("POST", "/api/v1/admin/users/not-a-uuid/revoke", nil, nil); r.status != http.StatusUnauthorized || r.errCode() != "unauthenticated" {
		t.Fatalf("no token: %d %s", r.status, r.raw)
	}

	r = c.do("GET", "/api/v1/admin/users", nil, bearer(admin))
	if r.status != http.StatusOK || len(r.body["items"].([]any)) != 2 {
		t.Fatalf("admin list: %d %s", r.status, r.raw)
	}
	if r = c.do("POST", "/api/v1/admin/users/"+userID+"/codes", map[string]any{"ttl_hours": 500}, bearer(admin)); r.status != http.StatusBadRequest {
		t.Fatalf("bad ttl: %d %s", r.status, r.raw)
	}
	if r = c.do("POST", "/api/v1/admin/users/"+userID+"/codes", nil, bearer(admin)); r.status != http.StatusCreated {
		t.Fatalf("issue code without body: %d %s", r.status, r.raw)
	}

	// Отзыв: приложение получает 401 session_revoked и возвращается к вводу кода.
	if r = c.do("POST", "/api/v1/admin/users/"+userID+"/revoke", nil, bearer(admin)); r.status != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", r.status, r.raw)
	}
	if r = c.do("GET", "/api/v1/me", nil, bearer(token)); r.status != http.StatusUnauthorized || r.errCode() != "session_revoked" {
		t.Fatalf("after revoke: %d %s", r.status, r.raw)
	}

	// Блокировка заблокированного: выдача кода — 409 user_blocked; себя админ не блокирует.
	c.do("PATCH", "/api/v1/admin/users/"+userID, map[string]any{"status": "blocked"}, bearer(admin))
	if r = c.do("POST", "/api/v1/admin/users/"+userID+"/codes", nil, bearer(admin)); r.status != http.StatusConflict || r.errCode() != "user_blocked" {
		t.Fatalf("code for blocked: %d %s", r.status, r.raw)
	}
	r = c.do("GET", "/api/v1/me", nil, bearer(admin))
	if r = c.do("PATCH", "/api/v1/admin/users/"+r.body["id"].(string), map[string]any{"status": "blocked"}, bearer(admin)); r.status != http.StatusConflict || r.errCode() != "cannot_modify_self" {
		t.Fatalf("block self: %d %s", r.status, r.raw)
	}

	// Выход.
	if r = c.do("DELETE", "/api/v1/auth/session", nil, bearer(admin)); r.status != http.StatusNoContent {
		t.Fatalf("logout: %d %s", r.status, r.raw)
	}
	if r = c.do("GET", "/api/v1/me", nil, bearer(admin)); r.status != http.StatusUnauthorized {
		t.Fatalf("after logout: %d", r.status)
	}

	// Коды и токены не попадают в журнал.
	logs := c.logs.String()
	for _, secret := range []string{code, strings.ReplaceAll(code, " ", ""), token, admin} {
		if strings.Contains(logs, secret) {
			t.Fatalf("secret leaked into logs")
		}
	}
}

func TestAuthHTTPWebCookie(t *testing.T) {
	c := newAPI(t, domain.RegistrationClosed)
	role := "admin"
	_, code, err := c.accounts.CreateUser(t.Context(), usecase.SystemAdmin, "Админ", &role)
	if err != nil {
		t.Fatal(err)
	}
	r := c.do("POST", "/api/v1/auth/sessions", map[string]any{"code": code.Code, "client": "web"}, nil)
	if r.status != http.StatusCreated {
		t.Fatalf("web login: %d %s", r.status, r.raw)
	}
	if _, ok := r.body["token"]; ok {
		t.Fatal("web login returned token in body")
	}
	set := r.header.Get("Set-Cookie")
	for _, attr := range []string{"tiho_session=tiho_", "HttpOnly", "Secure", "SameSite=Strict", "Path=/", "Expires="} {
		if !strings.Contains(set, attr) {
			t.Fatalf("cookie %q lacks %s", set, attr)
		}
	}
	cookie := strings.SplitN(set, ";", 2)[0]
	origin := c.srv.URL

	if r = c.do("GET", "/api/v1/me", nil, map[string]string{"Cookie": cookie}); r.status != http.StatusOK {
		t.Fatalf("me by cookie: %d %s", r.status, r.raw)
	}
	// Изменяющий запрос по cookie без Origin — отказ (CSRF); с Origin своего адреса — проходит.
	body := map[string]any{"display_name": "Маша"}
	if r = c.do("POST", "/api/v1/admin/users", body, map[string]string{"Cookie": cookie}); r.status != http.StatusForbidden || r.errCode() != "origin_forbidden" {
		t.Fatalf("cookie without origin: %d %s", r.status, r.raw)
	}
	if r = c.do("POST", "/api/v1/admin/users", body, map[string]string{"Cookie": cookie, "Origin": "https://evil.example"}); r.status != http.StatusForbidden {
		t.Fatalf("foreign origin: %d %s", r.status, r.raw)
	}
	if r = c.do("POST", "/api/v1/admin/users", body, map[string]string{"Cookie": cookie, "Origin": origin}); r.status != http.StatusCreated {
		t.Fatalf("cookie with origin: %d %s", r.status, r.raw)
	}

	r = c.do("DELETE", "/api/v1/auth/session", nil, map[string]string{"Cookie": cookie, "Origin": origin})
	if r.status != http.StatusNoContent || !strings.Contains(r.header.Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("web logout: %d %v", r.status, r.header)
	}
}

func TestAuthHTTPRateLimitAndRegistration(t *testing.T) {
	c := newAPI(t, domain.RegistrationApproval)
	admin := c.adminToken() // до неудачных попыток: лимит общий для адреса
	for range 5 {
		if r := c.do("POST", "/api/v1/auth/sessions", map[string]any{"code": "0000 0000", "client": "native"}, nil); r.errCode() != "code_invalid" {
			t.Fatalf("bad code: %d %s", r.status, r.raw)
		}
	}
	r := c.do("POST", "/api/v1/auth/sessions", map[string]any{"code": "0000 0000", "client": "native"}, nil)
	if r.status != http.StatusTooManyRequests || r.errCode() != "rate_limited" || r.header.Get("Retry-After") == "" {
		t.Fatalf("rate limit: %d %s %v", r.status, r.raw, r.header)
	}

	r = c.do("POST", "/api/v1/auth/registrations", map[string]any{"display_name": "Маша", "device_name": "iPhone", "platform": "ios"}, nil)
	if r.status != http.StatusCreated || r.body["status"] != "pending" {
		t.Fatalf("registration: %d %s", r.status, r.raw)
	}
	regID, secret := r.body["registration_id"].(string), r.body["poll_secret"].(string)
	poll := func(s string) resp {
		return c.do("GET", "/api/v1/auth/registrations/"+regID, nil, map[string]string{"X-Poll-Secret": s})
	}
	if r = poll("wrong"); r.status != http.StatusNotFound {
		t.Fatalf("wrong secret: %d %s", r.status, r.raw)
	}

	r = c.do("GET", "/api/v1/admin/registrations", nil, bearer(admin))
	if items := r.body["items"].([]any); len(items) != 1 || items[0].(map[string]any)["platform"] != "ios" {
		t.Fatalf("admin registrations: %s", r.raw)
	}
	if r = c.do("POST", "/api/v1/admin/registrations/"+regID+"/approve", nil, bearer(admin)); r.status != http.StatusOK {
		t.Fatalf("approve: %d %s", r.status, r.raw)
	}
	if r = c.do("POST", "/api/v1/admin/registrations/"+regID+"/reject", nil, bearer(admin)); r.status != http.StatusConflict || r.errCode() != "already_decided" {
		t.Fatalf("reject decided: %d %s", r.status, r.raw)
	}
	r = poll(secret)
	session, _ := r.body["session"].(map[string]any)
	if r.status != http.StatusOK || r.body["status"] != "approved" || session["token"] == nil {
		t.Fatalf("approved poll: %d %s", r.status, r.raw)
	}
	if r = c.do("GET", "/api/v1/me", nil, bearer(session["token"].(string))); r.status != http.StatusOK || r.body["display_name"] != "Маша" {
		t.Fatalf("me after approval: %d %s", r.status, r.raw)
	}
	if r = poll(secret); r.body["session"] != nil {
		t.Fatalf("token issued twice: %s", r.raw)
	}
}
