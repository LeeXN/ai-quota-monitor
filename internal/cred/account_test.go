package cred

import (
	"encoding/base64"
	"testing"
)

func TestJWTEmailIsOnlyAValidatedDisplayValue(t *testing.T) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"person@example.com"}`))
	if got := JWTEmail("header." + payload + ".signature"); got != "person@example.com" {
		t.Fatalf("email = %q", got)
	}
	if got := JWTEmail("not-a-token"); got != "" {
		t.Fatalf("invalid token = %q", got)
	}
	bad := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"first@example.com\nInjected"}`))
	if got := JWTEmail("header." + bad + ".signature"); got != "" {
		t.Fatalf("invalid email = %q", got)
	}
}
