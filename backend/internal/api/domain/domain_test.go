package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNormalizeCode(t *testing.T) {
	for in, want := range map[string]string{"48210937": "48210937", "4821 0937": "48210937", " 4821 0937 ": "48210937"} {
		got, err := NormalizeCode(in)
		if err != nil || got != want {
			t.Errorf("NormalizeCode(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "1234567", "123456789", "1234 567a", "１２３４５６７８"} {
		if _, err := NormalizeCode(in); !errors.Is(err, ErrCodeInvalid) {
			t.Errorf("NormalizeCode(%q) err = %v", in, err)
		}
	}
	if FormatCode("48210937") != "4821 0937" {
		t.Error("FormatCode")
	}
}

func TestCodeTTL(t *testing.T) {
	if d, err := CodeTTL(nil); err != nil || d != 24*time.Hour {
		t.Errorf("default = %v, %v", d, err)
	}
	for _, h := range []int{1, 168} {
		if _, err := CodeTTL(&h); err != nil {
			t.Errorf("%d: %v", h, err)
		}
	}
	for _, h := range []int{0, 169, -1} {
		if _, err := CodeTTL(&h); !errors.Is(err, ErrValidation) {
			t.Errorf("%d: err = %v", h, err)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestParseDevice(t *testing.T) {
	d, err := ParseDevice(ptr("  iPhone Маши  "), ptr("ios"))
	if err != nil || *d.Name != "iPhone Маши" || *d.Platform != PlatformIOS {
		t.Fatalf("d = %+v, %v", d, err)
	}
	if d, err := ParseDevice(ptr("   "), nil); err != nil || d.Name != nil {
		t.Errorf("blank name kept: %+v, %v", d, err)
	}
	if _, err := ParseDevice(ptr(strings.Repeat("я", 81)), nil); !errors.Is(err, ErrValidation) {
		t.Errorf("long name: %v", err)
	}
	if _, err := ParseDevice(nil, ptr("symbian")); !errors.Is(err, ErrValidation) {
		t.Errorf("platform: %v", err)
	}
}

func TestDisplayNameTimezoneLocale(t *testing.T) {
	if n, err := CleanDisplayName("  Маша "); err != nil || n != "Маша" {
		t.Errorf("name = %q, %v", n, err)
	}
	if _, err := CleanDisplayName(strings.Repeat("я", 80)); err != nil {
		t.Errorf("80 runes rejected: %v", err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("я", 81)} {
		if _, err := CleanDisplayName(bad); !errors.Is(err, ErrValidation) {
			t.Errorf("name %q accepted", bad)
		}
	}
	if err := ValidateTimezone("Europe/Berlin"); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"", "Local", "Mars/Olympus", "../etc/passwd"} {
		if err := ValidateTimezone(bad); err == nil {
			t.Errorf("timezone %q accepted", bad)
		}
	}
	for _, ok := range []string{"ru", "en-GB"} {
		if err := ValidateLocale(ok); err != nil {
			t.Errorf("locale %q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "RU", "russian", "ru_RU"} {
		if err := ValidateLocale(bad); err == nil {
			t.Errorf("locale %q accepted", bad)
		}
	}
}

func TestValidationErrorHidesValue(t *testing.T) {
	_, err := ParseRegistration("Маша", nil, nil, ptr(strings.Repeat("секрет", 60)))
	var verr *ValidationError
	if !errors.As(err, &verr) || verr.Field != "note" || strings.Contains(err.Error(), "секрет") {
		t.Fatalf("err = %v", err)
	}
}
