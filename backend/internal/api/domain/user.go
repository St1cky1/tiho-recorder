package domain

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Role — права пользователя.
type Role string

const (
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

// UserStatus — может ли пользователь входить.
type UserStatus string

const (
	UserActive  UserStatus = "active"
	UserBlocked UserStatus = "blocked"
)

// Categories — пока фиксированный список категорий записей.
var Categories = []string{"Мысли", "Работа", "Личное", "Встречи"}

// User — участник закрытой группы тестеров.
type User struct {
	ID                 uuid.UUID
	DisplayName        string
	Role               Role
	Status             UserStatus
	Timezone           string
	Locale             string
	DefaultModelPreset string
	CreatedAt          time.Time
}

// UserStats — метаданные для админки. Содержимого записей здесь нет и не будет.
type UserStats struct {
	User
	LastSeenAt           *time.Time
	ActiveSessions       int
	RecordingsCount      int
	StorageBytes         int64
	PendingCodeExpiresAt *time.Time
}

// Principal — кто делает запрос: пользователь и его текущий сеанс.
type Principal struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	Role      Role
	Client    Client
}

// IsAdmin сообщает, есть ли у пользователя права админа.
func (p Principal) IsAdmin() bool { return p.Role == RoleAdmin }

// ParseRole проверяет роль.
func ParseRole(s string) (Role, error) {
	switch r := Role(s); r {
	case RoleUser, RoleAdmin:
		return r, nil
	}
	return "", invalid("role", "must be user or admin")
}

// ParseUserStatus проверяет статус.
func ParseUserStatus(s string) (UserStatus, error) {
	switch st := UserStatus(s); st {
	case UserActive, UserBlocked:
		return st, nil
	}
	return "", invalid("status", "must be active or blocked")
}

// CleanDisplayName обрезает пробелы и проверяет длину (1–80 символов).
func CleanDisplayName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 1 || n > 80 {
		return "", invalid("display_name", "must be 1 to 80 characters")
	}
	return s, nil
}

// ValidateTimezone проверяет имя часового пояса IANA (Europe/Berlin).
func ValidateTimezone(tz string) error {
	if tz == "" || tz == "Local" {
		return invalid("timezone", "must be an IANA time zone like Europe/Berlin")
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return invalid("timezone", "must be an IANA time zone like Europe/Berlin")
	}
	return nil
}

var localeRe = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

// ValidateLocale проверяет код языка вида ru или ru-RU.
func ValidateLocale(l string) error {
	if !localeRe.MatchString(l) {
		return invalid("locale", "must look like ru or ru-RU")
	}
	return nil
}

// ValidatePreset проверяет, что пресет модели есть в конфиге сервера.
func ValidatePreset(p string, available []string) error {
	if !slices.Contains(available, p) {
		return invalid("default_model_preset", "unknown model preset")
	}
	return nil
}
