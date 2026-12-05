// Сценарии авторизации на настоящем Postgres: проверяют и логику, и SQL сразу.
package usecase_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	pgrepo "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/testenv"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

// clock — управляемые часы теста.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type env struct {
	a     *usecase.Accounts
	clock *clock
	ctx   context.Context
}

func newEnv(t *testing.T, mode domain.RegistrationMode) *env {
	t.Helper()
	pool := testenv.Postgres(t)
	clk := &clock{t: time.Now().UTC()}
	a, err := usecase.NewAccounts(pgrepo.New(pool), usecase.AccountsConfig{
		RegistrationMode: mode,
		SessionTTL:       30 * 24 * time.Hour,
		DefaultTimezone:  "Europe/Berlin",
		DefaultLocale:    "ru",
		ModelPresets:     []string{"fast", "smart"},
		Pepper:           []byte("test-pepper-0123456789abcdef0123456789"),
	}, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	return &env{a: a, clock: clk, ctx: t.Context()}
}

const ip = "203.0.113.7" // адрес из документационного диапазона

func (e *env) user(t *testing.T, name, role string) (domain.UserStats, domain.IssuedCode) {
	t.Helper()
	u, code, err := e.a.CreateUser(e.ctx, usecase.SystemAdmin, name, &role)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u, code
}

func (e *env) login(t *testing.T, code string) usecase.SessionResult {
	t.Helper()
	res, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: code, Client: "native", ClientIP: ip})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	return res
}

func (e *env) principal(t *testing.T, token string) domain.Principal {
	t.Helper()
	res, err := e.a.Authenticate(e.ctx, token)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	return res.Principal
}

func TestLoginWithCode(t *testing.T) {
	e := newEnv(t, domain.RegistrationClosed)
	u, code := e.user(t, "Маша", "user")
	if u.PendingCodeExpiresAt == nil || u.Timezone != "Europe/Berlin" || u.DefaultModelPreset != "fast" {
		t.Fatalf("new user = %+v", u)
	}

	res := e.login(t, code.Code)
	if res.User.ID != u.ID || len(res.Token) < 40 || res.Token[:5] != "tiho_" {
		t.Fatalf("session = %+v", res)
	}
	p := e.principal(t, res.Token)
	if p.UserID != u.ID || p.SessionID != res.Session.ID || p.Role != domain.RoleUser {
		t.Fatalf("principal = %+v", p)
	}

	// Код одноразовый.
	if _, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: code.Code, Client: "native", ClientIP: ip}); !errors.Is(err, domain.ErrCodeInvalid) {
		t.Fatalf("reused code: %v", err)
	}
	if _, err := e.a.Authenticate(e.ctx, "tiho_unknown"); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("unknown token: %v", err)
	}
	if _, err := e.a.Authenticate(e.ctx, ""); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("empty token: %v", err)
	}
}

func TestCodeExpiresAndNewCodeReplacesOld(t *testing.T) {
	e := newEnv(t, domain.RegistrationClosed)
	u, first := e.user(t, "Маша", "user")

	hours := 1
	second, err := e.a.IssueCode(e.ctx, usecase.SystemAdmin, u.ID, &hours)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: first.Code, Client: "native", ClientIP: ip}); !errors.Is(err, domain.ErrCodeInvalid) {
		t.Fatalf("old code after reissue: %v", err)
	}
	e.clock.Add(61 * time.Minute)
	if _, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: second.Code, Client: "native", ClientIP: "198.51.100.1"}); !errors.Is(err, domain.ErrCodeInvalid) {
		t.Fatalf("expired code: %v", err)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t, domain.RegistrationClosed)
	_, code := e.user(t, "Маша", "user")

	for i := range 5 {
		_, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: "0000 0000", Client: "native", ClientIP: ip})
		if !errors.Is(err, domain.ErrCodeInvalid) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	// Шестая попытка с того же адреса отклоняется даже с верным кодом.
	_, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: code.Code, Client: "native", ClientIP: ip})
	var rl *domain.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter <= 0 || rl.RetryAfter > 5*time.Minute {
		t.Fatalf("6th attempt: %v", err)
	}
	// Другой адрес не затронут; неверный формат кода тоже считается попыткой.
	if _, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: "abc", Client: "native", ClientIP: "198.51.100.1"}); !errors.Is(err, domain.ErrCodeInvalid) {
		t.Fatalf("other ip: %v", err)
	}
	e.clock.Add(5*time.Minute + time.Second)
	e.login(t, code.Code)
}

func TestSessionSlidingExpiry(t *testing.T) {
	e := newEnv(t, domain.RegistrationClosed)
	_, code := e.user(t, "Маша", "user")
	res := e.login(t, code.Code)

	e.clock.Add(29 * 24 * time.Hour)
	ar, err := e.a.Authenticate(e.ctx, res.Token)
	if err != nil || !ar.Extended {
		t.Fatalf("day 29: %+v, %v", ar, err)
	}
	// Без продления за минуту запись в базу не идёт.
	e.clock.Add(30 * time.Second)
	if ar, err := e.a.Authenticate(e.ctx, res.Token); err != nil || ar.Extended {
		t.Fatalf("touch throttling: %+v, %v", ar, err)
	}
	e.clock.Add(29 * 24 * time.Hour) // день 58: сеанс жив благодаря продлению
	if _, err := e.a.Authenticate(e.ctx, res.Token); err != nil {
		t.Fatalf("day 58: %v", err)
	}
	e.clock.Add(31 * 24 * time.Hour)
	if _, err := e.a.Authenticate(e.ctx, res.Token); !errors.Is(err, domain.ErrSessionExpired) {
		t.Fatalf("after 31 idle days: %v", err)
	}
}

func TestRevokeAndBlock(t *testing.T) {
	e := newEnv(t, domain.RegistrationClosed)
	u, code := e.user(t, "Маша", "user")
	res := e.login(t, code.Code)

	if err := e.a.RevokeUser(e.ctx, usecase.SystemAdmin, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Authenticate(e.ctx, res.Token); !errors.Is(err, domain.ErrSessionRevoked) {
		t.Fatalf("after revoke: %v", err)
	}

	code2, err := e.a.IssueCode(e.ctx, usecase.SystemAdmin, u.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	blocked := "blocked"
	stats, err := e.a.PatchUser(e.ctx, usecase.SystemAdmin, u.ID, usecase.AdminUserPatch{Status: &blocked})
	if err != nil || stats.Status != domain.UserBlocked || stats.PendingCodeExpiresAt != nil {
		t.Fatalf("block: %+v, %v", stats, err)
	}
	if _, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: code2.Code, Client: "native", ClientIP: ip}); !errors.Is(err, domain.ErrCodeInvalid) {
		t.Fatalf("code after block: %v", err)
	}
	if _, err := e.a.IssueCode(e.ctx, usecase.SystemAdmin, u.ID, nil); !errors.Is(err, domain.ErrUserBlocked) {
		t.Fatalf("issue to blocked: %v", err)
	}
	if err := e.a.RevokeUser(e.ctx, usecase.SystemAdmin, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("revoke unknown: %v", err)
	}
}

func TestAdminGuards(t *testing.T) {
	e := newEnv(t, domain.RegistrationClosed)
	_, adminCode := e.user(t, "Админ", "admin")
	_, userCode := e.user(t, "Маша", "user")
	admin := e.principal(t, e.login(t, adminCode.Code).Token)
	user := e.principal(t, e.login(t, userCode.Code).Token)

	if _, err := e.a.ListUsers(e.ctx, user); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("user lists users: %v", err)
	}
	role := "user"
	if _, err := e.a.PatchUser(e.ctx, admin, admin.UserID, usecase.AdminUserPatch{Role: &role}); !errors.Is(err, domain.ErrCannotModifySelf) {
		t.Fatalf("admin demotes self: %v", err)
	}
	name := "Главный админ"
	if u, err := e.a.PatchUser(e.ctx, admin, admin.UserID, usecase.AdminUserPatch{DisplayName: &name}); err != nil || u.DisplayName != name {
		t.Fatalf("admin renames self: %+v, %v", u, err)
	}
	if _, err := e.a.PatchUser(e.ctx, admin, user.UserID, usecase.AdminUserPatch{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("empty patch: %v", err)
	}
	users, err := e.a.ListUsers(e.ctx, admin)
	if err != nil || len(users) != 2 || users[0].ActiveSessions != 1 || users[0].LastSeenAt == nil {
		t.Fatalf("list users: %+v, %v", users, err)
	}
}

func TestMeAndOwnSessions(t *testing.T) {
	e := newEnv(t, domain.RegistrationClosed)
	_, c1 := e.user(t, "Маша", "user")
	_, c2 := e.user(t, "Петя", "user")
	masha := e.principal(t, e.login(t, c1.Code).Token)
	petya := e.principal(t, e.login(t, c2.Code).Token)

	tz, preset := "Asia/Tbilisi", "smart"
	u, err := e.a.PatchMe(e.ctx, masha, usecase.MePatch{Timezone: &tz, DefaultModelPreset: &preset})
	if err != nil || u.Timezone != tz || u.DefaultModelPreset != preset || u.DisplayName != "Маша" {
		t.Fatalf("patch me: %+v, %v", u, err)
	}
	bad := "gpt-9"
	if _, err := e.a.PatchMe(e.ctx, masha, usecase.MePatch{DefaultModelPreset: &bad}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown preset: %v", err)
	}
	if _, err := e.a.PatchMe(e.ctx, masha, usecase.MePatch{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("empty patch: %v", err)
	}

	// Чужое устройство не находится (404, а не 403); своё отключается.
	if err := e.a.DeleteMySession(e.ctx, masha, petya.SessionID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("delete foreign session: %v", err)
	}
	list, err := e.a.ListMySessions(e.ctx, masha)
	if err != nil || len(list) != 1 || list[0].ID != masha.SessionID {
		t.Fatalf("my sessions: %+v, %v", list, err)
	}
	if err := e.a.DeleteMySession(e.ctx, masha, masha.SessionID); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.a.ListMySessions(e.ctx, masha); len(list) != 0 {
		t.Fatalf("sessions after delete: %+v", list)
	}
}

func TestOneCodeOneSessionUnderRace(t *testing.T) {
	e := newEnv(t, domain.RegistrationClosed)
	_, code := e.user(t, "Маша", "user")

	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := range 8 {
		wg.Go(func() {
			_, err := e.a.CreateSession(e.ctx, usecase.LoginInput{Code: code.Code, Client: "native", ClientIP: "198.51.100." + string(rune('1'+i))})
			results <- err
		})
	}
	wg.Wait()
	close(results)
	ok := 0
	for err := range results {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, domain.ErrCodeInvalid):
			t.Errorf("unexpected: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d sessions from one code", ok)
	}
}

func TestRegistrationFlow(t *testing.T) {
	closed := newEnv(t, domain.RegistrationClosed)
	if _, _, err := closed.a.CreateRegistration(closed.ctx, usecase.RegistrationRequest{DisplayName: "Маша", ClientIP: ip}); !errors.Is(err, domain.ErrRegistrationClosed) {
		t.Fatalf("closed mode: %v", err)
	}

	e := newEnv(t, domain.RegistrationApproval)
	dev, platform := "Pixel Маши", "android"
	reg, secret, err := e.a.CreateRegistration(e.ctx, usecase.RegistrationRequest{
		DisplayName: "Маша", DeviceName: &dev, Platform: &platform, ClientIP: ip,
	})
	if err != nil || reg.Status != domain.RegistrationPending || secret == "" {
		t.Fatalf("create: %+v, %v", reg, err)
	}
	if _, _, err := e.a.PollRegistration(e.ctx, reg.ID, "wrong-secret"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("wrong secret: %v", err)
	}
	if r, s, err := e.a.PollRegistration(e.ctx, reg.ID, secret); err != nil || r.Status != domain.RegistrationPending || s != nil {
		t.Fatalf("pending poll: %+v, %v, %v", r, s, err)
	}

	user, err := e.a.ApproveRegistration(e.ctx, usecase.SystemAdmin, reg.ID)
	if err != nil || user.DisplayName != "Маша" || user.Role != domain.RoleUser {
		t.Fatalf("approve: %+v, %v", user, err)
	}
	if _, err := e.a.ApproveRegistration(e.ctx, usecase.SystemAdmin, reg.ID); !errors.Is(err, domain.ErrAlreadyDecided) {
		t.Fatalf("approve twice: %v", err)
	}

	// Первый опрос после одобрения выдаёт сеанс, второй — только статус.
	_, s, err := e.a.PollRegistration(e.ctx, reg.ID, secret)
	if err != nil || s == nil || s.Token == "" || s.User.ID != user.ID || *s.Session.DeviceName != dev {
		t.Fatalf("approved poll: %+v, %v", s, err)
	}
	if p := e.principal(t, s.Token); p.UserID != user.ID {
		t.Fatalf("principal = %+v", p)
	}
	if r, s2, err := e.a.PollRegistration(e.ctx, reg.ID, secret); err != nil || r.Status != domain.RegistrationApproved || s2 != nil {
		t.Fatalf("second poll: %+v, %v, %v", r, s2, err)
	}

	reg2, secret2, err := e.a.CreateRegistration(e.ctx, usecase.RegistrationRequest{DisplayName: "Спамер", ClientIP: "198.51.100.9"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.a.RejectRegistration(e.ctx, usecase.SystemAdmin, reg2.ID); err != nil {
		t.Fatal(err)
	}
	if r, s, err := e.a.PollRegistration(e.ctx, reg2.ID, secret2); err != nil || r.Status != domain.RegistrationRejected || s != nil {
		t.Fatalf("rejected poll: %+v, %v, %v", r, s, err)
	}
	pending := "pending"
	if list, err := e.a.ListRegistrations(e.ctx, usecase.SystemAdmin, &pending); err != nil || len(list) != 0 {
		t.Fatalf("pending list: %+v, %v", list, err)
	}
}

func TestRegistrationRateLimitAndCleanup(t *testing.T) {
	e := newEnv(t, domain.RegistrationApproval)
	for i := range 3 {
		if _, _, err := e.a.CreateRegistration(e.ctx, usecase.RegistrationRequest{DisplayName: "Маша", ClientIP: ip}); err != nil {
			t.Fatalf("registration %d: %v", i, err)
		}
	}
	if _, _, err := e.a.CreateRegistration(e.ctx, usecase.RegistrationRequest{DisplayName: "Маша", ClientIP: ip}); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("4th registration: %v", err)
	}

	e.clock.Add(25 * time.Hour)
	n, err := e.a.Cleanup(e.ctx)
	if err != nil || n != 3 {
		t.Fatalf("cleanup: deleted %d, %v", n, err)
	}
	if _, _, err := e.a.CreateRegistration(e.ctx, usecase.RegistrationRequest{DisplayName: "Маша", ClientIP: ip}); err != nil {
		t.Fatalf("after window: %v", err)
	}
}
