package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Client — тип клиента: от него зависит, как передаётся токен.
type Client string

const (
	// ClientNative — мобильное приложение: токен в теле ответа, дальше в заголовке Authorization.
	ClientNative Client = "native"
	// ClientWeb — веб-админка: токен только в HttpOnly cookie.
	ClientWeb Client = "web"
)

// Platform — платформа устройства.
type Platform string

const (
	PlatformIOS     Platform = "ios"
	PlatformAndroid Platform = "android"
	PlatformWeb     Platform = "web"
)

// Session — вход с одного устройства.
type Session struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	Client     Client
	DeviceName *string
	Platform   *Platform
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

// Device — что клиент сообщает о себе при входе.
type Device struct {
	Name     *string
	Platform *Platform
}

// ParseClient проверяет тип клиента.
func ParseClient(s string) (Client, error) {
	switch c := Client(s); c {
	case ClientNative, ClientWeb:
		return c, nil
	}
	return "", invalid("client", "must be native or web")
}

// ParseDevice проверяет и нормализует сведения об устройстве. Пустое имя считается отсутствующим.
func ParseDevice(name, platform *string) (Device, error) {
	var d Device
	if name != nil {
		n := strings.TrimSpace(*name)
		if utf8.RuneCountInString(n) > 80 {
			return Device{}, invalid("device_name", "must be at most 80 characters")
		}
		if n != "" {
			d.Name = &n
		}
	}
	if platform != nil {
		switch p := Platform(*platform); p {
		case PlatformIOS, PlatformAndroid, PlatformWeb:
			d.Platform = &p
		default:
			return Device{}, invalid("platform", "must be ios, android or web")
		}
	}
	return d, nil
}
