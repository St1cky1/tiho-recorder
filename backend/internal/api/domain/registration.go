// Package domain — понятия сервиса api без зависимостей от инфраструктуры.
package domain

import "fmt"

// RegistrationMode — как новые пользователи получают доступ.
type RegistrationMode string

const (
	// RegistrationClosed — только коды, выданные админом.
	RegistrationClosed RegistrationMode = "closed"
	// RegistrationApproval — пользователь может запросить доступ из приложения, админ одобряет.
	RegistrationApproval RegistrationMode = "approval"
)

// ParseRegistrationMode проверяет значение из конфига.
func ParseRegistrationMode(s string) (RegistrationMode, error) {
	switch m := RegistrationMode(s); m {
	case RegistrationClosed, RegistrationApproval:
		return m, nil
	default:
		return "", fmt.Errorf("unknown registration mode %q, want closed or approval", s)
	}
}
