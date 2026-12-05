package http

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

// SessionCookie — имя cookie сеанса веб-админки.
const SessionCookie = "tiho_session"

// publicRoutes — операции без авторизации. Всё остальное под /api/v1 требует сеанс (запрет по умолчанию):
// новая ручка без записи здесь не станет публичной случайно.
var publicRoutes = map[string]bool{
	"GET /api/v1/health":                               true,
	"POST /api/v1/auth/sessions":                       true,
	"POST /api/v1/auth/registrations":                  true,
	"GET /api/v1/auth/registrations/{registration_id}": true,
}

const adminPrefix = "/api/v1/admin/"

type principalKey struct{}
type clientIPKey struct{}

// principalFrom возвращает пользователя запроса. ok=false только на публичных ручках.
func principalFrom(ctx context.Context) (domain.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(domain.Principal)
	return p, ok
}

func clientIPFrom(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	return ip
}

// remoteIP — адрес TCP-соединения. За обратным прокси (шаг 7) сюда добавится X-Forwarded-For
// от доверенных адресов; заголовку от кого угодно верить нельзя: лимит попыток станет обходимым.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

type authenticator struct {
	accounts     *usecase.Accounts
	cookieSecure bool
}

// sessionCookie собирает cookie сеанса. Пустой token стирает cookie.
func (a *authenticator) sessionCookie(token string, expires time.Time) *http.Cookie {
	// Secure выключается только TIHO_COOKIE_SECURE=false для локальной разработки по HTTP.
	c := &http.Cookie{ //nolint:gosec // G124: Secure задаётся конфигом, HttpOnly и SameSite=Strict всегда
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.cookieSecure,
		SameSite: http.SameSiteStrictMode,
	}
	if token == "" {
		c.MaxAge = -1
	} else {
		c.Expires = expires
	}
	return c
}

// middleware определяет пользователя запроса и проверяет права по шаблону маршрута.
// Bearer-токен (приложение) важнее cookie (админка). Для cookie-запросов, меняющих данные,
// обязателен Origin: его совпадение с адресом сервера уже проверил allowHosts.
func (a *authenticator) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), clientIPKey{}, remoteIP(r))
		route := r.Method + " " + chi.RouteContext(ctx).RoutePattern()
		if publicRoutes[route] {
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		token, fromCookie := bearerToken(r), false
		if token == "" {
			if c, err := r.Cookie(SessionCookie); err == nil {
				token, fromCookie = c.Value, true
			}
		}
		res, err := a.accounts.Authenticate(ctx, token)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		if fromCookie && !isSafeMethod(r.Method) && r.Header.Get("Origin") == "" {
			writeDomainError(w, domain.ErrOriginRequired)
			return
		}
		if strings.HasPrefix(r.URL.Path, adminPrefix) && !res.Principal.IsAdmin() {
			writeDomainError(w, domain.ErrForbidden)
			return
		}
		if fromCookie && res.Extended {
			http.SetCookie(w, a.sessionCookie(token, res.ExpiresAt))
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, principalKey{}, res.Principal)))
	})
}

// bearerToken читает «Authorization: Bearer <token>».
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}
