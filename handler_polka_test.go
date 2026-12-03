package main

import (
	"context"
	"database/sql/driver"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const polkaTestAPIKey = "test-api-key"

func setPolkaTestAPIKey(req *http.Request) {
	req.Header.Set("Authorization", "ApiKey "+polkaTestAPIKey)
}

func TestHandlerPolkaWebhookIgnoresOtherEvents(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/polka/webhooks", strings.NewReader(`{"event":"chirp.created","data":{"user_id":"not-a-uuid"}}`))
	setPolkaTestAPIKey(req)
	rec := httptest.NewRecorder()

	(&apiConfig{polkaKey: polkaTestAPIKey}).handlerPolkaWebhook(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d; response = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("response body = %q, want empty body", rec.Body.String())
	}
}

func TestHandlerPolkaWebhookUpgradesUser(t *testing.T) {
	userID := uuid.MustParse("3311741c-680c-4546-99f3-fc9efac2036c")
	calls := 0
	cfg := apiConfig{polkaKey: polkaTestAPIKey, dbQueries: newUserTestQueries(t, func(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
		calls++
		normalized := strings.Join(strings.Fields(strings.ToLower(query)), " ")
		if !strings.Contains(normalized, "update users") || !strings.Contains(normalized, "is_chirpy_red = true") {
			t.Errorf("expected Chirpy Red upgrade query, got %q", query)
		}
		if len(args) != 1 || args[0].Value != userID.String() {
			t.Errorf("query arguments = %v, want user ID %q", args, userID)
		}
		return &userTestRows{values: []driver.Value{userID.String()}, columns: []string{"id"}}, nil
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/polka/webhooks", strings.NewReader(`{"event":"user.upgraded","data":{"user_id":"3311741c-680c-4546-99f3-fc9efac2036c"}}`))
	setPolkaTestAPIKey(req)
	rec := httptest.NewRecorder()

	cfg.handlerPolkaWebhook(rec, req)

	if calls != 1 {
		t.Errorf("database query calls = %d, want 1", calls)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d; response = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("response body = %q, want empty body", rec.Body.String())
	}
}

func TestHandlerPolkaWebhookUserNotFound(t *testing.T) {
	userID := uuid.MustParse("3311741c-680c-4546-99f3-fc9efac2036c")
	cfg := apiConfig{polkaKey: polkaTestAPIKey, dbQueries: newUserTestQueries(t, func(_ context.Context, _ string, args []driver.NamedValue) (driver.Rows, error) {
		if len(args) != 1 || args[0].Value != userID.String() {
			t.Errorf("query arguments = %v, want user ID %q", args, userID)
		}
		return &userTestRows{columns: []string{"id"}}, nil
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/polka/webhooks", strings.NewReader(`{"event":"user.upgraded","data":{"user_id":"3311741c-680c-4546-99f3-fc9efac2036c"}}`))
	setPolkaTestAPIKey(req)
	rec := httptest.NewRecorder()

	cfg.handlerPolkaWebhook(rec, req)

	assertUserTestJSON(t, rec, http.StatusNotFound, map[string]any{"error": "User not found"})
}

func TestHandlerPolkaWebhookRejectsInvalidAPIKey(t *testing.T) {
	for _, tt := range []struct {
		name   string
		header string
	}{
		{name: "missing API key"},
		{name: "malformed scheme", header: "Bearer test-api-key"},
		{name: "incorrect API key", header: "ApiKey wrong-key"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/polka/webhooks", strings.NewReader(`{"event":"user.upgraded","data":{"user_id":"3311741c-680c-4546-99f3-fc9efac2036c"}}`))
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()

			(&apiConfig{polkaKey: polkaTestAPIKey}).handlerPolkaWebhook(rec, req)

			assertUserTestJSON(t, rec, http.StatusUnauthorized, map[string]any{"error": "Unauthorized"})
		})
	}
}

func TestHandlerPolkaWebhookRejectsInvalidRequest(t *testing.T) {
	for _, tt := range []struct {
		payload string
		want    string
	}{
		{payload: `{"event":`, want: "Invalid request body"},
		{payload: `{"event":"user.upgraded","data":{"user_id":"not-a-uuid"}}`, want: "Invalid user ID"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/polka/webhooks", strings.NewReader(tt.payload))
		setPolkaTestAPIKey(req)
		rec := httptest.NewRecorder()

		(&apiConfig{polkaKey: polkaTestAPIKey}).handlerPolkaWebhook(rec, req)

		assertUserTestJSON(t, rec, http.StatusBadRequest, map[string]any{"error": tt.want})
	}
}
