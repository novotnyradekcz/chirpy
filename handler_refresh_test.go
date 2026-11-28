package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestHandlerRefresh(t *testing.T) {
	const (
		refreshToken = "known-refresh-token"
		secret       = "test-secret"
	)
	userID := uuid.MustParse("d6b2797e-b0ee-45e6-985f-1c9a57aba969")

	tests := []struct {
		name     string
		queryErr error
		wantCode int
	}{
		{name: "valid refresh token", wantCode: http.StatusOK},
		{name: "unknown token", queryErr: sql.ErrNoRows, wantCode: http.StatusUnauthorized},
		{name: "expired token", queryErr: sql.ErrNoRows, wantCode: http.StatusUnauthorized},
		{name: "revoked token", queryErr: sql.ErrNoRows, wantCode: http.StatusUnauthorized},
		{name: "database error", queryErr: errors.New("database unavailable"), wantCode: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			cfg := apiConfig{jwtSecret: secret, dbQueries: newUserTestQueries(t, func(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
				calls++
				if normalized := strings.Join(strings.Fields(strings.ToLower(query)), " "); !strings.Contains(normalized, "expires_at > now()") || !strings.Contains(normalized, "revoked_at is null") {
					t.Errorf("refresh-token lookup does not exclude expired or revoked tokens: %q", query)
				}
				if len(args) != 1 || args[0].Value != refreshToken {
					t.Errorf("lookup arguments = %v, want refresh token %q", args, refreshToken)
				}
				if tt.queryErr != nil {
					return nil, tt.queryErr
				}
				return &userTestRows{values: []driver.Value{userID.String()}, columns: []string{"id"}}, nil
			})}
			req := httptest.NewRequest(http.MethodPost, "/api/refresh", nil)
			req.Header.Set("Authorization", "Bearer "+refreshToken)
			rec := httptest.NewRecorder()

			cfg.handlerRefresh(rec, req)

			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d; response = %s", rec.Code, tt.wantCode, rec.Body.String())
			}
			if calls != 1 {
				t.Errorf("database query calls = %d, want 1", calls)
			}
			if tt.wantCode != http.StatusOK {
				return
			}

			var response struct {
				Token string `json:"token"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode refresh response: %v", err)
			}
			claims := &jwt.RegisteredClaims{}
			if _, err := jwt.ParseWithClaims(response.Token, claims, func(*jwt.Token) (any, error) {
				return []byte(secret), nil
			}); err != nil {
				t.Fatalf("parse refreshed access token: %v", err)
			}
			if claims.Subject != userID.String() {
				t.Errorf("access-token subject = %q, want %q", claims.Subject, userID)
			}
			if got := claims.ExpiresAt.Sub(claims.IssuedAt.Time); got != time.Hour {
				t.Errorf("access-token lifetime = %v, want %v", got, time.Hour)
			}
		})
	}
}

func TestHandlerRefreshRejectsMissingBearerToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/refresh", nil)
	rec := httptest.NewRecorder()

	(&apiConfig{}).handlerRefresh(rec, req)

	assertUserTestJSON(t, rec, http.StatusUnauthorized, map[string]any{"error": "Unauthorized"})
}

func TestHandlerRevoke(t *testing.T) {
	const refreshToken = "known-refresh-token"
	calls := 0
	cfg := apiConfig{dbQueries: newUserTestQueries(t, func(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
		calls++
		normalized := strings.Join(strings.Fields(strings.ToLower(query)), " ")
		if !strings.Contains(normalized, "update refresh_tokens") || !strings.Contains(normalized, "revoked_at = now()") || !strings.Contains(normalized, "updated_at = now()") {
			t.Errorf("unexpected refresh-token revoke query: %q", query)
		}
		if len(args) != 1 || args[0].Value != refreshToken {
			t.Errorf("revoke arguments = %v, want refresh token %q", args, refreshToken)
		}
		return nil, nil
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/revoke", nil)
	req.Header.Set("Authorization", "Bearer "+refreshToken)
	rec := httptest.NewRecorder()

	cfg.handlerRevoke(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d; response = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("response body = %q, want empty", rec.Body.String())
	}
	if calls != 1 {
		t.Errorf("database query calls = %d, want 1", calls)
	}
}

func TestHandlerRevokeRejectsMissingBearerToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/revoke", nil)
	rec := httptest.NewRecorder()

	(&apiConfig{}).handlerRevoke(rec, req)

	assertUserTestJSON(t, rec, http.StatusUnauthorized, map[string]any{"error": "Unauthorized"})
}
