package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/kewalaka/recipe-lab/internal/server"
	"github.com/kewalaka/recipe-lab/internal/store"
)

func newTestStore(t *testing.T, allowedEmails ...string) *store.Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "recipelab.db")
	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if len(allowedEmails) > 0 {
		if err := s.SyncHouseholdMembers(context.Background(), allowedEmails); err != nil {
			t.Fatalf("SyncHouseholdMembers: %v", err)
		}
	}
	return s
}

func TestHealthzAndAPIAuthGating(t *testing.T) {
	s := newTestStore(t, "stu@example.com")

	t.Run("healthz returns 200 unauthenticated", func(t *testing.T) {
		srv, err := server.New(s, server.Config{
			AppEnv:             "prod",
			PublicBaseURL:      "https://recipelab.eat",
			OriginVerifySecret: "test-origin-secret",
			SessionSecret:      "session-signing-secret-32-bytes!",
		}, nil)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("api returns 401 in prod even when DEV_USER_EMAIL is set", func(t *testing.T) {
		srv, err := server.New(s, server.Config{
			AppEnv:             "prod",
			PublicBaseURL:      "https://recipelab.eat",
			OriginVerifySecret: "test-origin-secret",
			SessionSecret:      "session-signing-secret-32-bytes!",
			DevUserEmail:       "stu@example.com",
		}, nil)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/recipes/does-not-exist", nil)
		req.Header.Set("X-Origin-Verify", "test-origin-secret")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode error json: %v", err)
		}
		if body["error"] == "" {
			t.Fatalf("expected non-empty error field, got %v", body)
		}
	})

	t.Run("api returns 401 in dev when DEV_USER_EMAIL is unset", func(t *testing.T) {
		srv, err := server.New(s, server.Config{AppEnv: "dev"}, nil)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/recipes/does-not-exist", nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("api authenticates in dev when DEV_USER_EMAIL is set", func(t *testing.T) {
		srv, err := server.New(s, server.Config{
			AppEnv:       "dev",
			DevUserEmail: "stu@example.com",
		}, nil)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/recipes/does-not-exist", nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 after passing dev auth, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}

func TestCreateAndGetRecipeHTTP(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	webFS := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><html><body>Recipe Lab SPA</body></html>")},
	}
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, webFS)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// Validation: missing title returns 400.
	badReq := httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{"title":"   "}`))
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty title, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// Validation: invalid source kind returns 400.
	badSrcReq := httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{
		"title": "Toast",
		"sources": [{"kind": "invalid", "label": "Blog"}]
	}`))
	badSrcRec := httptest.NewRecorder()
	srv.ServeHTTP(badSrcRec, badSrcReq)
	if badSrcRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid source kind, got %d: %s", badSrcRec.Code, badSrcRec.Body.String())
	}

	// Happy path: POST /api/recipes creates an Untried recipe with active version and sources.
	payload := `{
		"title": "Weeknight Miso Salmon",
		"description": "Quick glazed tray bake",
		"servings": 2,
		"servings_unit": "fillets",
		"prep_time_min": 10,
		"cook_time_min": 15,
		"ingredients": [
			{"qty": 2, "unit": "fillets", "item": "salmon"},
			{"qty": 2, "unit": "tbsp", "item": "white miso"}
		],
		"steps": [
			{"text": "Whisk miso glaze and brush over salmon."},
			{"text": "Bake at 200C for 15 minutes."}
		],
		"notes": "Serve with steamed rice.",
		"sources": [
			{"kind": "url", "label": "NZ Herald", "url": "https://example.com/miso-salmon"}
		]
	}`
	createReq := httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(payload))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)

	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}

	var created store.Recipe
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created recipe: %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected non-empty recipe ID")
	}
	if created.IsTried {
		t.Fatal("expected created recipe to start Untried")
	}
	if created.CreatedBy != "stu@example.com" {
		t.Fatalf("expected created_by stu@example.com, got %q", created.CreatedBy)
	}
	if created.ActiveVersion.Role != "active" || len(created.ActiveVersion.Ingredients) != 2 || len(created.ActiveVersion.Steps) != 2 {
		t.Fatalf("unexpected active version: %+v", created.ActiveVersion)
	}
	if len(created.Sources) != 1 || created.Sources[0].Label != "NZ Herald" {
		t.Fatalf("unexpected sources: %+v", created.Sources)
	}

	// GET /api/recipes/{id} returns the persisted recipe.
	getReq := httptest.NewRequest(http.MethodGet, "/api/recipes/"+created.ID, nil)
	getRec := httptest.NewRecorder()
	srv.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", getRec.Code, getRec.Body.String())
	}
	var fetched store.Recipe
	if err := json.Unmarshal(getRec.Body.Bytes(), &fetched); err != nil {
		t.Fatalf("decode fetched recipe: %v", err)
	}
	if fetched.ID != created.ID || fetched.Title != "Weeknight Miso Salmon" || fetched.ActiveVersion.ID != created.ActiveVersion.ID {
		t.Fatalf("fetched recipe mismatch: %+v", fetched)
	}

	// SPA fallback serves index.html for client-side routes.
	spaReq := httptest.NewRequest(http.MethodGet, "/recipes/"+created.ID, nil)
	spaRec := httptest.NewRecorder()
	srv.ServeHTTP(spaRec, spaReq)
	if spaRec.Code != http.StatusOK || !bytes.Contains(spaRec.Body.Bytes(), []byte("Recipe Lab SPA")) {
		t.Fatalf("expected SPA index.html fallback, got %d: %s", spaRec.Code, spaRec.Body.String())
	}
}

