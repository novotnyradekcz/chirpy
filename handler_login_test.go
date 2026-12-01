package main

import (
	"context"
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
	"github.com/novotnyradekcz/chirpy/internal/auth"
)

func TestHandlerLogin(t *testing.T) {
	const (
		email    = "user@example.com"
		password = "test password"
	)
	userID := uuid.MustParse("d6b2797e-b0ee-45e6-985f-1c9a57aba969")
	createdAt := time.Date(2026, time.January, 2, 3, 4, 5, 123456000, time.UTC)
	updatedAt := createdAt.Add(time.Minute)
	hashedPassword, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}

	t.Run("valid credentials", func(t *testing.T) {
		calls := 0
		persistedRefreshToken := ""
		cfg := apiConfig{jwtSecret: "test-secret", dbQueries: newUserTestQueries(t, func(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
			calls++
			if strings.Contains(strings.ToLower(query), "insert into refresh_tokens") {
				if len(args) != 3 {
					t.Fatalf("refresh-token insert arguments = %v, want token, user ID, and expiration", args)
				}
				persistedRefreshToken, _ = args[0].Value.(string)
				if args[1].Value != userID.String() {
					t.Errorf("refresh-token user ID = %v, want %v", args[1].Value, userID)
				}
				expiresAt, ok := args[2].Value.(time.Time)
				if !ok || time.Until(expiresAt) < 59*24*time.Hour || time.Until(expiresAt) > 60*24*time.Hour {
					t.Errorf("refresh-token expiration = %v, want about 60 days from now", args[2].Value)
				}
				return &userTestRows{
					values:  []driver.Value{persistedRefreshToken, createdAt, updatedAt, userID.String(), expiresAt, nil},
					columns: []string{"token", "created_at", "updated_at", "user_id", "expires_at", "revoked_at"},
				}, nil
			}
			if !strings.Contains(strings.ToLower(query), "where email = $1") {
				t.Errorf("expected lookup by email, got query %q", query)
			}
			if len(args) != 1 || args[0].Value != email {
				t.Errorf("query arguments = %v, want email %q", args, email)
			}
			return &userTestRows{values: []driver.Value{userID.String(), createdAt, updatedAt, email, hashedPassword, true}}, nil
		})}
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"email":"user@example.com","password":"test password"}`))
		rec := httptest.NewRecorder()

		cfg.handlerLogin(rec, req)

		if calls != 2 {
			t.Errorf("database query calls = %d, want 2", calls)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; response = %s", rec.Code, http.StatusOK, rec.Body.String())
		}
		var got struct {
			ID           uuid.UUID `json:"id"`
			CreatedAt    time.Time `json:"created_at"`
			UpdatedAt    time.Time `json:"updated_at"`
			Email        string    `json:"email"`
			IsChirpyRed  bool      `json:"is_chirpy_red"`
			Token        string    `json:"token"`
			RefreshToken string    `json:"refresh_token"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode login response: %v", err)
		}
		if got.ID != userID || !got.CreatedAt.Equal(createdAt) || !got.UpdatedAt.Equal(updatedAt) || got.Email != email || !got.IsChirpyRed {
			t.Errorf("login response user = %+v, want ID %v and email %q", got, userID, email)
		}
		if got.Token == "" {
			t.Fatal("login response token is empty")
		}
		if got.RefreshToken == "" || got.RefreshToken != persistedRefreshToken {
			t.Errorf("login response refresh token = %q, persisted token = %q", got.RefreshToken, persistedRefreshToken)
		}
		claims := &jwt.RegisteredClaims{}
		if _, err := jwt.ParseWithClaims(got.Token, claims, func(*jwt.Token) (any, error) {
			return []byte(cfg.jwtSecret), nil
		}); err != nil {
			t.Fatalf("parse login access token: %v", err)
		}
		if gotExpiry := claims.ExpiresAt.Sub(claims.IssuedAt.Time); gotExpiry != time.Hour {
			t.Errorf("access-token lifetime = %v, want %v", gotExpiry, time.Hour)
		}
		if tokenUserID, err := auth.ValidateJWT(got.Token, cfg.jwtSecret); err != nil || tokenUserID != userID {
			t.Errorf("login response token user ID = %v, error = %v; want %v", tokenUserID, err, userID)
		}
	})

	tests := []struct {
		name        string
		requestPass string
		storedHash  string
		queryErr    error
	}{
		{name: "incorrect password", requestPass: "wrong password", storedHash: hashedPassword},
		{name: "invalid stored hash", requestPass: password, storedHash: "unset"},
		{name: "user lookup error", requestPass: password, queryErr: errors.New("user not found")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := apiConfig{dbQueries: newUserTestQueries(t, func(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
				if tt.queryErr != nil {
					return nil, tt.queryErr
				}
				return &userTestRows{values: []driver.Value{userID.String(), createdAt, updatedAt, email, tt.storedHash, false}}, nil
			})}
			req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"email":"user@example.com","password":"`+tt.requestPass+`"}`))
			rec := httptest.NewRecorder()

			cfg.handlerLogin(rec, req)

			assertUserTestJSON(t, rec, http.StatusUnauthorized, map[string]any{"error": "Incorrect email or password"})
		})
	}
}

func TestHandlerLoginRejectsMissingCredentials(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"email":"user@example.com"}`))
	rec := httptest.NewRecorder()

	(&apiConfig{}).handlerLogin(rec, req)

	assertUserTestJSON(t, rec, http.StatusBadRequest, map[string]any{"error": "Invalid request body"})
}
