package auth

import (
	"encoding/hex"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMakeRefreshToken(t *testing.T) {
	token := MakeRefreshToken()
	decoded, err := hex.DecodeString(token)
	if err != nil {
		t.Fatalf("MakeRefreshToken() returned invalid hex: %v", err)
	}
	if len(decoded) != 32 {
		t.Errorf("decoded token length = %d, want 32 bytes", len(decoded))
	}
	if got := len(token); got != 64 {
		t.Errorf("token string length = %d, want 64 characters", got)
	}
}

func TestGetBearerToken(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		want          string
		wantErr       bool
	}{
		{name: "bearer token", authorization: "Bearer token-value", want: "token-value"},
		{name: "trim surrounding whitespace", authorization: "  Bearer   token-value  ", want: "token-value"},
		{name: "case-insensitive scheme", authorization: "bearer token-value", want: "token-value"},
		{name: "missing header", wantErr: true},
		{name: "wrong scheme", authorization: "Basic token-value", wantErr: true},
		{name: "missing token", authorization: "Bearer", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := make(http.Header)
			if tt.authorization != "" {
				headers.Set("Authorization", tt.authorization)
			}

			got, err := GetBearerToken(headers)
			if (err != nil) != tt.wantErr {
				t.Fatalf("GetBearerToken() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Errorf("GetBearerToken() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGetAPIKey(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		want          string
		wantErr       bool
	}{
		{name: "api key", authorization: "ApiKey key-value", want: "key-value"},
		{name: "trim surrounding whitespace", authorization: "  ApiKey   key-value  ", want: "key-value"},
		{name: "case-insensitive scheme", authorization: "apikey key-value", want: "key-value"},
		{name: "missing header", wantErr: true},
		{name: "wrong scheme", authorization: "Bearer key-value", wantErr: true},
		{name: "missing key", authorization: "ApiKey", wantErr: true},
		{name: "extra fields", authorization: "ApiKey key-value extra", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := make(http.Header)
			if tt.authorization != "" {
				headers.Set("Authorization", tt.authorization)
			}

			got, err := GetAPIKey(headers)
			if (err != nil) != tt.wantErr {
				t.Fatalf("GetAPIKey() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Errorf("GetAPIKey() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMakeJWTAndValidateJWT(t *testing.T) {
	userID := uuid.New()
	const secret = "test-secret"

	token, err := MakeJWT(userID, secret, time.Hour)
	if err != nil {
		t.Fatalf("MakeJWT() error = %v", err)
	}

	gotUserID, err := ValidateJWT(token, secret)
	if err != nil {
		t.Fatalf("ValidateJWT() error = %v", err)
	}
	if gotUserID != userID {
		t.Errorf("ValidateJWT() user ID = %v, want %v", gotUserID, userID)
	}
}

func TestValidateJWTRejectsExpiredToken(t *testing.T) {
	token, err := MakeJWT(uuid.New(), "test-secret", -time.Second)
	if err != nil {
		t.Fatalf("MakeJWT() error = %v", err)
	}

	if _, err := ValidateJWT(token, "test-secret"); err == nil {
		t.Fatal("ValidateJWT() error = nil for an expired token")
	}
}

func TestValidateJWTRejectsWrongSecret(t *testing.T) {
	token, err := MakeJWT(uuid.New(), "correct-secret", time.Hour)
	if err != nil {
		t.Fatalf("MakeJWT() error = %v", err)
	}

	if _, err := ValidateJWT(token, "wrong-secret"); err == nil {
		t.Fatal("ValidateJWT() error = nil for a token signed with a different secret")
	}
}
