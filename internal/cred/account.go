package cred

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

// JWTEmail decodes an already locally stored ID token for display only.
// Its contents must never be used for authorization decisions.
func JWTEmail(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) < 2 || len(parts[1]) > 65536 {
		return ""
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Email   string `json:"email"`
		Profile struct {
			Email string `json:"email"`
		} `json:"https://api.openai.com/profile"`
	}
	if json.Unmarshal(data, &claims) != nil {
		return ""
	}
	if email := EmailForDisplay(claims.Email); email != "" {
		return email
	}
	return EmailForDisplay(claims.Profile.Email)
}

func EmailForDisplay(value string) string {
	value = strings.TrimSpace(value)
	if len(value) == 0 || len(value) > 254 || strings.ContainsAny(value, "\r\n\t ") || strings.Count(value, "@") != 1 {
		return ""
	}
	parts := strings.Split(value, "@")
	if parts[0] == "" || !strings.Contains(parts[1], ".") {
		return ""
	}
	return value
}
