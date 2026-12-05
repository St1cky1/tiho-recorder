package postgres

import (
	"strings"
	"testing"
)

func TestConnectInvalidURLDoesNotLeakPassword(t *testing.T) {
	_, err := Connect(t.Context(), "postgres://tiho:secret-password@db:notaport/tiho")
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), "secret-password") {
		t.Fatalf("password leaked: %v", err)
	}
}
