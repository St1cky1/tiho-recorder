package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"

	pgrepo "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/config"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/postgres"
)

const adminUsage = `api admin — управление пользователями с сервера (первый админ заводится здесь)

  create-user -name NAME [-role user|admin]   завести пользователя и выписать первый код
  issue-code  -user ID [-ttl HOURS]           новый код входа (прежние гаснут)
  list-users                                  пользователи и их устройства
  block       -user ID                        заблокировать: отзывает сеансы и коды
  unblock     -user ID                        разблокировать
  revoke      -user ID                        отозвать все сеансы и коды, не блокируя
  registrations [-status pending|approved|rejected]
  approve     -id ID                          одобрить заявку
  reject      -id ID                          отклонить заявку

В Docker: docker compose -f deploy/compose.yml exec api service admin list-users`

// runAdmin выполняет команду админа теми же сценариями, что и HTTP API, от имени usecase.SystemAdmin.
// Коды входа печатаются только сюда, в терминал админа: в логи они не попадают.
func runAdmin(ctx context.Context, cfg config.Config, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, adminUsage)
		return err
	}
	pool, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	accounts, err := newAccounts(cfg, pgrepo.New(pool))
	if err != nil {
		return err
	}
	return adminCommand(ctx, accounts, args, out)
}

func adminCommand(ctx context.Context, a *usecase.Accounts, args []string, out io.Writer) error {
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet("api admin "+cmd, flag.ContinueOnError)
	fs.SetOutput(out)
	name := fs.String("name", "", "имя пользователя")
	role := fs.String("role", "user", "роль: user или admin")
	userID := fs.String("user", "", "id пользователя")
	ttl := fs.Int("ttl", 24, "срок кода в часах (1–168)")
	regID := fs.String("id", "", "id заявки")
	status := fs.String("status", "pending", "статус заявок")
	if err := fs.Parse(args); err != nil {
		return err
	}
	admin := usecase.SystemAdmin
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	defer func() { _ = w.Flush() }()

	switch cmd {
	case "create-user":
		user, code, err := a.CreateUser(ctx, admin, *name, role)
		if err != nil {
			return err
		}
		printCode(w, user.ID, user.DisplayName, code)
		return nil

	case "issue-code":
		id, err := parseID("user", *userID)
		if err != nil {
			return err
		}
		code, err := a.IssueCode(ctx, admin, id, ttl)
		if err != nil {
			return err
		}
		printCode(w, id, "", code)
		return nil

	case "list-users":
		users, err := a.ListUsers(ctx, admin)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintln(w, "ID\tИМЯ\tРОЛЬ\tСТАТУС\tУСТРОЙСТВ\tБЫЛ\tКОД ДО")
		for _, u := range users {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n",
				u.ID, u.DisplayName, u.Role, u.Status, u.ActiveSessions, fmtTime(u.LastSeenAt), fmtTime(u.PendingCodeExpiresAt))
		}
		return nil

	case "block", "unblock":
		id, err := parseID("user", *userID)
		if err != nil {
			return err
		}
		st := string(domain.UserBlocked)
		if cmd == "unblock" {
			st = string(domain.UserActive)
		}
		u, err := a.PatchUser(ctx, admin, id, usecase.AdminUserPatch{Status: &st})
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", u.ID, u.DisplayName, u.Status)
		return nil

	case "revoke":
		id, err := parseID("user", *userID)
		if err != nil {
			return err
		}
		if err := a.RevokeUser(ctx, admin, id); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(w, "доступ отозван: сеансы и коды погашены")
		return nil

	case "registrations":
		regs, err := a.ListRegistrations(ctx, admin, status)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintln(w, "ID\tИМЯ\tУСТРОЙСТВО\tСТАТУС\tСОЗДАНА")
		for _, r := range regs {
			dev := ""
			if r.Device.Name != nil {
				dev = *r.Device.Name
			}
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.ID, r.DisplayName, dev, r.Status, fmtTime(&r.CreatedAt))
		}
		return nil

	case "approve":
		id, err := parseID("id", *regID)
		if err != nil {
			return err
		}
		u, err := a.ApproveRegistration(ctx, admin, id)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(w, "одобрено: пользователь %s (%s); приложение войдёт при следующем опросе\n", u.ID, u.DisplayName)
		return nil

	case "reject":
		id, err := parseID("id", *regID)
		if err != nil {
			return err
		}
		if err := a.RejectRegistration(ctx, admin, id); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(w, "отклонено")
		return nil
	}
	return fmt.Errorf("unknown admin command %q\n\n%s", cmd, adminUsage)
}

func parseID(flagName, s string) (uuid.UUID, error) {
	if s == "" {
		return uuid.Nil, fmt.Errorf("-%s is required", flagName)
	}
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		return uuid.Nil, errors.New("-" + flagName + " must be a UUID")
	}
	return id, nil
}

func printCode(w io.Writer, id uuid.UUID, name string, code domain.IssuedCode) {
	if name != "" {
		_, _ = fmt.Fprintf(w, "пользователь\t%s (%s)\n", name, id)
	}
	_, _ = fmt.Fprintf(w, "код входа\t%s\n", code.Code)
	_, _ = fmt.Fprintf(w, "действует до\t%s\n", code.ExpiresAt.Local().Format("2006-01-02 15:04 MST"))
}

func fmtTime(t *time.Time) string {
	if t == nil {
		return "—"
	}
	return t.Local().Format("2006-01-02 15:04")
}
