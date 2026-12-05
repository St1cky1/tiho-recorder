package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// RegistrationStatus — состояние заявки на доступ.
type RegistrationStatus string

const (
	RegistrationPending  RegistrationStatus = "pending"
	RegistrationApproved RegistrationStatus = "approved"
	RegistrationRejected RegistrationStatus = "rejected"
)

// ParseRegistrationStatus проверяет фильтр статуса.
func ParseRegistrationStatus(s string) (RegistrationStatus, error) {
	switch st := RegistrationStatus(s); st {
	case RegistrationPending, RegistrationApproved, RegistrationRejected:
		return st, nil
	}
	return "", invalid("status", "must be pending, approved or rejected")
}

// Registration — заявка на доступ из приложения (registration_mode=approval).
type Registration struct {
	ID              uuid.UUID
	DisplayName     string
	Device          Device
	Note            *string
	Status          RegistrationStatus
	UserID          *uuid.UUID
	CreatedAt       time.Time
	DecidedAt       *time.Time
	SessionIssuedAt *time.Time
}

// RegistrationInput — проверенные поля новой заявки.
type RegistrationInput struct {
	DisplayName string
	Device      Device
	Note        *string
}

// ParseRegistration проверяет поля заявки.
func ParseRegistration(displayName string, deviceName, platform, note *string) (RegistrationInput, error) {
	name, err := CleanDisplayName(displayName)
	if err != nil {
		return RegistrationInput{}, err
	}
	dev, err := ParseDevice(deviceName, platform)
	if err != nil {
		return RegistrationInput{}, err
	}
	in := RegistrationInput{DisplayName: name, Device: dev}
	if note != nil {
		n := strings.TrimSpace(*note)
		if utf8.RuneCountInString(n) > 300 {
			return RegistrationInput{}, invalid("note", "must be at most 300 characters")
		}
		if n != "" {
			in.Note = &n
		}
	}
	return in, nil
}
