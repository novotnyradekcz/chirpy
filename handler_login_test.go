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
		cfg := apiConfig{jwtSecret: "test-secret", dbQueries: newUserTestQueries(t, func(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
			calls++
			if !strings.Contains(strings.ToLower(query), "where email = $1") {
				t.Errorf("expected lookup by email, got query %q", query)
			}
			if len(args) != 1 || args[0].Value != email {
				t.Errorf("query arguments = %v, want email %q", args, email)
			}
			return &userTestRows{values: []driver.Value{userID.String(), createdAt, updatedAt, email, hashedPassword}}, nil
		})}
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"email":"user@example.com","password":"test password"}`))
		rec := httptest.NewRecorder()

		cfg.handlerLogin(rec, req)

		if calls != 1 {
			t.Errorf("database query calls = %d, want 1", calls)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; response = %s", rec.Code, http.StatusOK, rec.Body.String())
		}
		var got struct {
			ID        uuid.UUID `json:"id"`
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
			Email     string    `json:"email"`
			Token     string    `json:"token"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode login response: %v", err)
		}
		if got.ID != userID || !got.CreatedAt.Equal(createdAt) || !got.UpdatedAt.Equal(updatedAt) || got.Email != email {
			t.Errorf("login response user = %+v, want ID %v and email %q", got, userID, email)
		}
		if got.Token == "" {
			t.Fatal("login response token is empty")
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
				return &userTestRows{values: []driver.Value{userID.String(), createdAt, updatedAt, email, tt.storedHash}}, nil
			})}
			req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"email":"user@example.com","password":"`+tt.requestPass+`"}`))
			rec := httptest.NewRecorder()

			cfg.handlerLogin(rec, req)

			assertUserTestJSON(t, rec, http.StatusUnauthorized, map[string]any{"error": "Incorrect email or password"})
		})
	}
}

func TestHandlerLoginExpiration(t *testing.T) {
	const (
		email    = "user@example.com"
		password = "test password"
		secret   = "test-secret"
	)
	userID := uuid.MustParse("d6b2797e-b0ee-45e6-985f-1c9a57aba969")
	hashedPassword, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}

	tests := []struct {
		name       string
		body       string
		wantExpiry time.Duration
	}{
		{name: "default expiration", body: `{"email":"user@example.com","password":"test password"}`, wantExpiry: time.Hour},
		{name: "specified expiration", body: `{"email":"user@example.com","password":"test password","expires_in_seconds":2}`, wantExpiry: 2 * time.Second},
		{name: "expiration capped at one hour", body: `{"email":"user@example.com","password":"test password","expires_in_seconds":7200}`, wantExpiry: time.Hour},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := apiConfig{jwtSecret: secret, dbQueries: newUserTestQueries(t, func(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
				return &userTestRows{values: []driver.Value{userID.String(), time.Now(), time.Now(), email, hashedPassword}}, nil
			})}
			req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()

			cfg.handlerLogin(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d; response = %s", rec.Code, http.StatusOK, rec.Body.String())
			}
			var response struct {
				Token string `json:"token"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode login response: %v", err)
			}
			claims := &jwt.RegisteredClaims{}
			if _, err := jwt.ParseWithClaims(response.Token, claims, func(*jwt.Token) (any, error) {
				return []byte(secret), nil
			}); err != nil {
				t.Fatalf("parse login token: %v", err)
			}
			if got := claims.ExpiresAt.Sub(claims.IssuedAt.Time); got != tt.wantExpiry {
				t.Errorf("token lifetime = %v, want %v", got, tt.wantExpiry)
			}
		})
	}
}

func TestHandlerLoginRejectsMissingCredentials(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"email":"user@example.com"}`))
	rec := httptest.NewRecorder()

	(&apiConfig{}).handlerLogin(rec, req)

	assertUserTestJSON(t, rec, http.StatusBadRequest, map[string]any{"error": "Invalid request body"})
}
