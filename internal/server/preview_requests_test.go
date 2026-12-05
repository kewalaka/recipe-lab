package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/kewalaka/recipe-lab/internal/server"
	"github.com/kewalaka/recipe-lab/internal/store"
	_ "modernc.org/sqlite"
)

func newPreviewTestServer(t *testing.T, nowFn func() time.Time) (*server.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if err := st.SyncHouseholdMembers(context.Background(), []string{"alice@example.com"}); err != nil {
		t.Fatalf("sync household members: %v", err)
	}

	srv, err := server.New(st, server.Config{
		AppEnv:             "prod",
		PublicBaseURL:      "https://recipelab.eat",
		OriginVerifySecret: "origin-secret",
		SessionSecret:      "session-secret-at-least-32-bytes-long",
		AgentAPIToken:      "agent-token-123",
		AgentUserEmail:     "alice@example.com",
		Now:                nowFn,
	}, nil)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	return srv, st
}

func TestPreviewRequestsFlowAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	srv, _ := newPreviewTestServer(t, func() time.Time { return now })

	// 1. Unauthenticated POST succeeds with CSRF header.
	body := `{"name":"Sam Cook","email":"Sam@Example.com","referral_code":"BETA-42"}`
	req := httptest.NewRequest(http.MethodPost, "/api/preview-requests", bytes.NewBufferString(body))
	req.Header.Set("X-Origin-Verify", "origin-secret")
	req.Header.Set("X-Requested-With", "fetch")
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/preview-requests = %d (%s), want 201", rec.Code, rec.Body.String())
	}

	// 2. Honeypot submission returns 201 without persisting.
	hpBody := `{"name":"Bot","email":"bot@example.com","website":"https://spam.example"}`
	req = httptest.NewRequest(http.MethodPost, "/api/preview-requests", bytes.NewBufferString(hpBody))
	req.Header.Set("X-Origin-Verify", "origin-secret")
	req.Header.Set("X-Requested-With", "fetch")
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.11:12345"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("honeypot POST = %d, want 201", rec.Code)
	}

	// 3. Invalid email returns 400.
	badBody := `{"name":"Sam","email":"not-an-email"}`
	req = httptest.NewRequest(http.MethodPost, "/api/preview-requests", bytes.NewBufferString(badBody))
	req.Header.Set("X-Origin-Verify", "origin-secret")
	req.Header.Set("X-Requested-With", "fetch")
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.12:12345"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid email POST = %d, want 400", rec.Code)
	}

	// 4. Missing CSRF header returns 403.
	req = httptest.NewRequest(http.MethodPost, "/api/preview-requests", bytes.NewBufferString(body))
	req.Header.Set("X-Origin-Verify", "origin-secret")
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.13:12345"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF POST = %d, want 403", rec.Code)
	}

	// 5. GET /api/preview-requests requires auth.
	req = httptest.NewRequest(http.MethodGet, "/api/preview-requests", nil)
	req.Header.Set("X-Origin-Verify", "origin-secret")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/preview-requests = %d, want 401", rec.Code)
	}

	// 6. Authenticated GET returns only the legitimate saved entry (not honeypot).
	req = httptest.NewRequest(http.MethodGet, "/api/preview-requests", nil)
	req.Header.Set("X-Origin-Verify", "origin-secret")
	req.Header.Set("Authorization", "Bearer agent-token-123")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated GET /api/preview-requests = %d (%s), want 200", rec.Code, rec.Body.String())
	}

	var listResp struct {
		PreviewRequests []store.PreviewRequest `json:"preview_requests"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listResp.PreviewRequests) != 1 {
		t.Fatalf("len(preview_requests) = %d, want 1", len(listResp.PreviewRequests))
	}
	got := listResp.PreviewRequests[0]
	if got.Name != "Sam Cook" || got.Email != "sam@example.com" || got.ReferralCode != "BETA-42" {
		t.Fatalf("unexpected saved preview request: %+v", got)
	}
}

func TestPreviewRequestsRateLimit(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	srv, _ := newPreviewTestServer(t, func() time.Time { return now })

	send := func() int {
		body := `{"name":"Sam","email":"sam@example.com"}`
		req := httptest.NewRequest(http.MethodPost, "/api/preview-requests", bytes.NewBufferString(body))
		req.Header.Set("X-Origin-Verify", "origin-secret")
		req.Header.Set("X-Requested-With", "fetch")
		req.Header.Set("CF-Connecting-IP", "198.51.100.42")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec.Code
	}

	for i := range 5 {
		if code := send(); code != http.StatusCreated {
			t.Fatalf("request %d = %d, want 201", i+1, code)
		}
	}
	if code := send(); code != http.StatusTooManyRequests {
		t.Fatalf("6th request = %d, want 429", code)
	}

	// Advancing past the 15-minute window allows new requests.
	now = now.Add(16 * time.Minute)
	if code := send(); code != http.StatusCreated {
		t.Fatalf("request after window = %d, want 201", code)
	}
}

func TestStoreMigratesV1ToV2PreviewRequests(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v1.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE household_members (
			id TEXT NOT NULL DEFAULT '',
			email TEXT PRIMARY KEY,
			display_name TEXT NOT NULL,
			wake_lock_default INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		PRAGMA user_version = 1;
	`)
	if err != nil {
		t.Fatalf("seed v1 db: %v", err)
	}
	_ = rawDB.Close()

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open v1 db: %v", err)
	}
	defer func() { _ = st.Close() }()

	created, err := st.CreatePreviewRequest(context.Background(), store.CreatePreviewRequestInput{
		Name:         "Alex",
		Email:        "alex@example.com",
		ReferralCode: "FRIEND",
	})
	if err != nil {
		t.Fatalf("CreatePreviewRequest after migration: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("expected non-empty ID")
	}
}
