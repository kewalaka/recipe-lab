package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/media"
	"github.com/kewalaka/recipe-lab/internal/server"
	"github.com/kewalaka/recipe-lab/internal/store"
	"github.com/kewalaka/recipe-lab/internal/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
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

func TestPatchRecipeMetadataTagsSourcesTogglesAndFTS(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// Create initial recipe.
	createReq := httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{
		"title": "Simple Pasta",
		"description": "Original description",
		"sources": [{"kind": "book", "label": "Silver Spoon"}]
	}`))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created store.Recipe
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}

	// Partial PATCH: toggle statuses without clobbering title/description/sources.
	toggleReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID, bytes.NewBufferString(`{
		"is_favourite": true,
		"is_tried": true,
		"in_cook_next": true
	}`))
	toggleRec := httptest.NewRecorder()
	srv.ServeHTTP(toggleRec, toggleReq)
	if toggleRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on toggle patch, got %d: %s", toggleRec.Code, toggleRec.Body.String())
	}
	var toggled store.Recipe
	if err := json.Unmarshal(toggleRec.Body.Bytes(), &toggled); err != nil {
		t.Fatalf("decode toggled: %v", err)
	}
	if !toggled.IsFavourite || !toggled.IsTried || !toggled.InCookNext || toggled.IsRetired {
		t.Fatalf("unexpected toggles: fav=%v tried=%v cookNext=%v retired=%v",
			toggled.IsFavourite, toggled.IsTried, toggled.InCookNext, toggled.IsRetired)
	}
	if toggled.Title != "Simple Pasta" || len(toggled.Sources) != 1 {
		t.Fatalf("partial patch clobbered existing fields: %+v", toggled)
	}

	// Full metadata + tags + sources + retire patch.
	updateReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID, bytes.NewBufferString(`{
		"title": "Garlicky Cacio e Pepe",
		"description": "Updated Roman classic",
		"tags": [" Italian ", "Weeknight", "italian", "quick"],
		"is_retired": true,
		"sources": [
			{"kind": "url", "label": "Serious Eats", "url": "https://example.com/cacio"},
			{"kind": "person", "label": "Nonna"}
		]
	}`))
	updateRec := httptest.NewRecorder()
	srv.ServeHTTP(updateRec, updateReq)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on metadata patch, got %d: %s", updateRec.Code, updateRec.Body.String())
	}
	var updated store.Recipe
	if err := json.Unmarshal(updateRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated: %v", err)
	}
	if updated.Title != "Garlicky Cacio e Pepe" || updated.Description != "Updated Roman classic" || !updated.IsRetired {
		t.Fatalf("unexpected updated metadata: %+v", updated)
	}
	if len(updated.Tags) != 3 || updated.Tags[0] != "italian" || updated.Tags[1] != "quick" || updated.Tags[2] != "weeknight" {
		t.Fatalf("expected normalized sorted unique tags, got %v", updated.Tags)
	}
	if len(updated.Sources) != 2 || updated.Sources[0].Label != "Serious Eats" || updated.Sources[1].Label != "Nonna" {
		t.Fatalf("unexpected updated sources: %+v", updated.Sources)
	}

	// Verify FTS5 reindexed new title, tag, and source, and dropped old title.
	var count int
	if err := s.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM recipes_fts WHERE recipes_fts MATCH 'cacio'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected FTS match for updated title, count=%d err=%v", count, err)
	}
	if err := s.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM recipes_fts WHERE recipes_fts MATCH 'weeknight'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected FTS match for updated tag, count=%d err=%v", count, err)
	}
	if err := s.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM recipes_fts WHERE recipes_fts MATCH 'nonna'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected FTS match for updated source, count=%d err=%v", count, err)
	}

	// Remove tag "quick" and verify unused tag is pruned from tags table.
	pruneReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID, bytes.NewBufferString(`{
		"tags": ["italian"]
	}`))
	pruneRec := httptest.NewRecorder()
	srv.ServeHTTP(pruneRec, pruneReq)
	if pruneRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on tag prune patch, got %d: %s", pruneRec.Code, pruneRec.Body.String())
	}
	var unusedCount int
	if err := s.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM tags WHERE name IN ('quick', 'weeknight')`).Scan(&unusedCount); err != nil || unusedCount != 0 {
		t.Fatalf("expected unused tags pruned, count=%d err=%v", unusedCount, err)
	}

	// Validation: empty title returns 400, unknown recipe returns 404.
	badTitleReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID, bytes.NewBufferString(`{"title":"  "}`))
	badTitleRec := httptest.NewRecorder()
	srv.ServeHTTP(badTitleRec, badTitleReq)
	if badTitleRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank title, got %d", badTitleRec.Code)
	}

	missingReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/does-not-exist", bytes.NewBufferString(`{"is_favourite":true}`))
	missingRec := httptest.NewRecorder()
	srv.ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown recipe, got %d", missingRec.Code)
	}
}

func TestPatchRecipeVersionInPlaceWithoutHistoryAndFTS(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	createReq := httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{
		"title": "Tomato Soup",
		"servings": 4,
		"prep_time_min": 10,
		"cook_time_min": 30,
		"ingredients": [{"qty": 400, "unit": "g", "item": "tomatoes"}],
		"steps": [{"text": "Simmer tomatoes."}],
		"notes": "Original note"
	}`))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created store.Recipe
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}

	// Edit Active version in place, including clearing prep_time_min to null.
	patchBody := `{
		"servings": 6,
		"servings_unit": "bowls",
		"prep_time_min": null,
		"cook_time_min": 45,
		"ingredients": [
			{"qty": 800, "unit": "g", "item": "roasted plum tomatoes"},
			{"qty": 1, "unit": "tbsp", "item": "basil pesto"}
		],
		"steps": [
			{"text": "Roast tomatoes at 200C."},
			{"text": "Blend smooth and swirl in pesto."}
		],
		"notes": "Extra velvety with cream."
	}`
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID+"/versions/"+created.ActiveVersion.ID, bytes.NewBufferString(patchBody))
	patchRec := httptest.NewRecorder()
	srv.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on version patch, got %d: %s", patchRec.Code, patchRec.Body.String())
	}

	var updatedVersion store.RecipeVersion
	if err := json.Unmarshal(patchRec.Body.Bytes(), &updatedVersion); err != nil {
		t.Fatalf("decode updated version: %v", err)
	}
	if updatedVersion.ID != created.ActiveVersion.ID || updatedVersion.Role != "active" {
		t.Fatalf("expected same active version ID %q, got %+v", created.ActiveVersion.ID, updatedVersion)
	}
	if updatedVersion.Servings != 6 || updatedVersion.ServingsUnit != "bowls" {
		t.Fatalf("unexpected servings: %v %q", updatedVersion.Servings, updatedVersion.ServingsUnit)
	}
	if updatedVersion.PrepTimeMin != nil {
		t.Fatalf("expected prep_time_min cleared to nil, got %v", *updatedVersion.PrepTimeMin)
	}
	if updatedVersion.CookTimeMin == nil || *updatedVersion.CookTimeMin != 45 {
		t.Fatalf("expected cook_time_min 45, got %v", updatedVersion.CookTimeMin)
	}
	if len(updatedVersion.Ingredients) != 2 || len(updatedVersion.Steps) != 2 || updatedVersion.Notes != "Extra velvety with cream." {
		t.Fatalf("unexpected updated version content: %+v", updatedVersion)
	}

	// Verify no History (archived) versions were created.
	var totalVersions int
	if err := s.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM recipe_versions WHERE recipe_id = ?`, created.ID).Scan(&totalVersions); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if totalVersions != 1 {
		t.Fatalf("expected exactly 1 version (no history created), got %d", totalVersions)
	}

	// Verify FTS5 reindexed new ingredient and note.
	var matchCount int
	if err := s.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM recipes_fts WHERE recipes_fts MATCH 'pesto'`).Scan(&matchCount); err != nil || matchCount != 1 {
		t.Fatalf("expected FTS match for updated ingredient 'pesto', count=%d err=%v", matchCount, err)
	}
	if err := s.DB().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM recipes_fts WHERE recipes_fts MATCH 'velvety'`).Scan(&matchCount); err != nil || matchCount != 1 {
		t.Fatalf("expected FTS match for updated note 'velvety', count=%d err=%v", matchCount, err)
	}

	// Archived versions are immutable (409 Conflict).
	_, err = s.DB().ExecContext(context.Background(), `
		INSERT INTO recipe_versions (
			id, recipe_id, role, ingredients_json, steps_json, created_by, created_at, updated_at
		) VALUES ('arch-1', ?, 'archived', '[]', '[]', 'stu@example.com', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`, created.ID)
	if err != nil {
		t.Fatalf("insert archived version: %v", err)
	}
	archReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID+"/versions/arch-1", bytes.NewBufferString(`{"notes":"nope"}`))
	archRec := httptest.NewRecorder()
	srv.ServeHTTP(archRec, archReq)
	if archRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for editing archived version, got %d: %s", archRec.Code, archRec.Body.String())
	}

	// Validation: negative servings -> 400, unknown version -> 404.
	negReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID+"/versions/"+created.ActiveVersion.ID, bytes.NewBufferString(`{"servings":-2}`))
	negRec := httptest.NewRecorder()
	srv.ServeHTTP(negRec, negReq)
	if negRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative servings, got %d", negRec.Code)
	}

	missingVerReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID+"/versions/nope", bytes.NewBufferString(`{"notes":"x"}`))
	missingVerRec := httptest.NewRecorder()
	srv.ServeHTTP(missingVerRec, missingVerReq)
	if missingVerRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown version, got %d", missingVerRec.Code)
	}
}

func makePNGBytes(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func newImageUploadRequest(t *testing.T, targetURL, fieldName, filename string, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, targetURL, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestRecipeHeroImageUploadResizeServeReplaceDeleteAndErrors(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	mediaStore, err := media.NewLocalStore(filepath.Join(t.TempDir(), "images"))
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
		Media:        mediaStore,
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	createReq := httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{"title":"Roast Chicken"}`))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created store.Recipe
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}

	// GET before upload returns 404.
	noImgReq := httptest.NewRequest(http.MethodGet, "/api/recipes/"+created.ID+"/image", nil)
	noImgRec := httptest.NewRecorder()
	srv.ServeHTTP(noImgRec, noImgReq)
	if noImgRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when no hero image set, got %d", noImgRec.Code)
	}

	// Upload oversized-dimension PNG (2400x1200) -> resized to 1600x800 JPEG.
	largePNG := makePNGBytes(t, 2400, 1200, color.RGBA{R: 220, G: 120, B: 40, A: 255})
	upReq := newImageUploadRequest(t, "/api/recipes/"+created.ID+"/image", "image", "chicken.png", largePNG)
	upRec := httptest.NewRecorder()
	srv.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on image upload, got %d: %s", upRec.Code, upRec.Body.String())
	}
	var afterUpload store.Recipe
	if err := json.Unmarshal(upRec.Body.Bytes(), &afterUpload); err != nil {
		t.Fatalf("decode recipe after upload: %v", err)
	}
	if afterUpload.HeroImageKey == nil || *afterUpload.HeroImageKey == "" {
		t.Fatalf("expected non-empty hero_image_key, got %v", afterUpload.HeroImageKey)
	}
	firstKey := *afterUpload.HeroImageKey

	// Authenticated GET returns JPEG with Cache-Control header and 1600x800 dimensions.
	getImgReq := httptest.NewRequest(http.MethodGet, "/api/recipes/"+created.ID+"/image", nil)
	getImgRec := httptest.NewRecorder()
	srv.ServeHTTP(getImgRec, getImgReq)
	if getImgRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on image GET, got %d: %s", getImgRec.Code, getImgRec.Body.String())
	}
	if ct := getImgRec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("expected Content-Type image/jpeg, got %q", ct)
	}
	if cc := getImgRec.Header().Get("Cache-Control"); cc != "private, max-age=86400" {
		t.Fatalf("expected Cache-Control 'private, max-age=86400', got %q", cc)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(getImgRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("expected valid JPEG response: %v", err)
	}
	if decoded.Bounds().Dx() != 1600 || decoded.Bounds().Dy() != 800 {
		t.Fatalf("expected resized 1600x800 JPEG, got %dx%d", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}

	// Unauthenticated GET returns 401.
	unauthSrv, err := server.New(s, server.Config{
		AppEnv: "dev",
		Media:  mediaStore,
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/recipes/"+created.ID+"/image", nil)
	unauthRec := httptest.NewRecorder()
	unauthSrv.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated image GET, got %d", unauthRec.Code)
	}

	// Replace with smaller PNG (800x600) -> not upscaled, new hero_image_key.
	smallPNG := makePNGBytes(t, 800, 600, color.RGBA{R: 40, G: 160, B: 90, A: 255})
	replaceReq := newImageUploadRequest(t, "/api/recipes/"+created.ID+"/image", "image", "chicken2.png", smallPNG)
	replaceRec := httptest.NewRecorder()
	srv.ServeHTTP(replaceRec, replaceReq)
	if replaceRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on image replace, got %d: %s", replaceRec.Code, replaceRec.Body.String())
	}
	var afterReplace store.Recipe
	if err := json.Unmarshal(replaceRec.Body.Bytes(), &afterReplace); err != nil {
		t.Fatalf("decode recipe after replace: %v", err)
	}
	if afterReplace.HeroImageKey == nil || *afterReplace.HeroImageKey == firstKey {
		t.Fatalf("expected new hero_image_key after replace, got %v (was %q)", afterReplace.HeroImageKey, firstKey)
	}
	getReplacedReq := httptest.NewRequest(http.MethodGet, "/api/recipes/"+created.ID+"/image", nil)
	getReplacedRec := httptest.NewRecorder()
	srv.ServeHTTP(getReplacedRec, getReplacedReq)
	decoded2, err := jpeg.Decode(bytes.NewReader(getReplacedRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode replaced JPEG: %v", err)
	}
	if decoded2.Bounds().Dx() != 800 || decoded2.Bounds().Dy() != 600 {
		t.Fatalf("expected non-upscaled 800x600 JPEG, got %dx%d", decoded2.Bounds().Dx(), decoded2.Bounds().Dy())
	}

	// Corrupt image upload returns 400.
	corruptReq := newImageUploadRequest(t, "/api/recipes/"+created.ID+"/image", "image", "bad.jpg", []byte("not-a-valid-image"))
	corruptRec := httptest.NewRecorder()
	srv.ServeHTTP(corruptRec, corruptReq)
	if corruptRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on corrupt upload, got %d: %s", corruptRec.Code, corruptRec.Body.String())
	}

	// Oversized (>10 MB) upload returns 413.
	oversized := bytes.Repeat([]byte("A"), media.MaxUploadBytes+1024)
	overReq := newImageUploadRequest(t, "/api/recipes/"+created.ID+"/image", "image", "huge.jpg", oversized)
	overRec := httptest.NewRecorder()
	srv.ServeHTTP(overRec, overReq)
	if overRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on oversized upload, got %d: %s", overRec.Code, overRec.Body.String())
	}

	// DELETE removes the hero image and clears hero_image_key.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/recipes/"+created.ID+"/image", nil)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on image delete, got %d: %s", delRec.Code, delRec.Body.String())
	}
	afterDelGetReq := httptest.NewRequest(http.MethodGet, "/api/recipes/"+created.ID+"/image", nil)
	afterDelGetRec := httptest.NewRecorder()
	srv.ServeHTTP(afterDelGetRec, afterDelGetReq)
	if afterDelGetRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after image delete, got %d", afterDelGetRec.Code)
	}
}

type flakyDeleteMediaStore struct {
	inner      media.Store
	failDelete bool
}

func (f *flakyDeleteMediaStore) Put(ctx context.Context, key string, data []byte) error {
	return f.inner.Put(ctx, key, data)
}

func (f *flakyDeleteMediaStore) Get(ctx context.Context, key string) ([]byte, error) {
	return f.inner.Get(ctx, key)
}

func (f *flakyDeleteMediaStore) Delete(ctx context.Context, key string) error {
	if f.failDelete {
		return errors.New("simulated transient delete failure")
	}
	return f.inner.Delete(ctx, key)
}

type failGetAfterHeroCommitStore struct {
	*store.Store
	failAfterSet bool
	failNextGet  bool
}

func (f *failGetAfterHeroCommitStore) SetRecipeHeroImage(ctx context.Context, recipeID string, key *string) (*string, error) {
	prev, err := f.Store.SetRecipeHeroImage(ctx, recipeID, key)
	if err == nil && f.failAfterSet {
		f.failAfterSet = false
		f.failNextGet = true
	}
	return prev, err
}

func (f *failGetAfterHeroCommitStore) GetRecipe(ctx context.Context, id string) (store.Recipe, error) {
	if f.failNextGet {
		f.failNextGet = false
		return store.Recipe{}, errors.New("simulated post-commit read failure")
	}
	return f.Store.GetRecipe(ctx, id)
}

func TestHeroImageFailedDeleteReconcilesDurablyAndPostCommitReadKeepsBlob(t *testing.T) {
	st := newTestStore(t, "stu@example.com")
	localMedia, err := media.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("new local media store: %v", err)
	}
	flakyMedia := &flakyDeleteMediaStore{inner: localMedia, failDelete: true}
	wrappedStore := &failGetAfterHeroCommitStore{Store: st}

	srv, err := server.New(wrappedStore, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
		Media:        flakyMedia,
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// Create recipe.
	createReq := httptest.NewRequest(http.MethodPost, "/api/recipes", strings.NewReader(`{
		"title": "Tomato Soup",
		"ingredients": [{"item": "tomatoes"}],
		"steps": [{"text": "Simmer"}]
	}`))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var created store.Recipe
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode recipe: %v", err)
	}

	// Simulate post-commit GetRecipe failure on upload: handler returns 500,
	// but the committed blob MUST remain intact and servable.
	wrappedStore.failAfterSet = true
	pngBytes := makePNGBytes(t, 400, 300, color.RGBA{R: 200, G: 50, B: 40, A: 255})
	upReq := newImageUploadRequest(t, "/api/recipes/"+created.ID+"/image", "image", "soup.png", pngBytes)
	upRec := httptest.NewRecorder()
	srv.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on post-commit read failure, got %d", upRec.Code)
	}

	reloaded, err := st.GetRecipe(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("reload recipe: %v", err)
	}
	if reloaded.HeroImageKey == nil || *reloaded.HeroImageKey == "" {
		t.Fatal("expected hero_image_key to remain committed")
	}
	firstKey := *reloaded.HeroImageKey
	if _, err := localMedia.Get(context.Background(), firstKey); err != nil {
		t.Fatalf("expected committed blob %q to remain stored, got %v", firstKey, err)
	}

	// Delete image while storage deletion is failing: DB clears hero_image_key and
	// durably records pending_media_deletions for retry.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/recipes/"+created.ID+"/image", nil)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on delete, got %d", delRec.Code)
	}

	pending, err := st.ListPendingMediaDeletions(context.Background())
	if err != nil {
		t.Fatalf("list pending deletions: %v", err)
	}
	if len(pending) != 1 || pending[0] != firstKey {
		t.Fatalf("expected pending deletion [%q], got %v", firstKey, pending)
	}

	// Once storage recovers, reconciliation deletes the blob and clears the pending row.
	flakyMedia.failDelete = false
	srv.ReconcilePendingMediaDeletions(context.Background())

	if _, err := localMedia.Get(context.Background(), firstKey); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("expected blob %q to be deleted after reconciliation, got %v", firstKey, err)
	}
	pending, err = st.ListPendingMediaDeletions(context.Background())
	if err != nil {
		t.Fatalf("list pending deletions after reconcile: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("expected 0 pending deletions after reconcile, got %v", pending)
	}
}

func TestTagsNormalizationStarterVocabAndAutoPruning(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// Create recipe with mixed-case, whitespace, and duplicate tags.
	createReq := httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{
		"title": "Slow Cooker Ragù",
		"tags": ["  Italian ", "ITALIAN", "Slow Cook", "weeknight", "   "]
	}`))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var created store.Recipe
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode recipe: %v", err)
	}
	wantTags := []string{"italian", "slow-cook", "weeknight"}
	if len(created.Tags) != len(wantTags) {
		t.Fatalf("expected tags %v, got %v", wantTags, created.Tags)
	}
	for i := range wantTags {
		if created.Tags[i] != wantTags[i] {
			t.Fatalf("expected tags %v, got %v", wantTags, created.Tags)
		}
	}

	// Create a second recipe sharing "italian" so count is 2.
	createReq2 := httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{
		"title": "Cacio e Pepe",
		"tags": ["Italian", "pasta"]
	}`))
	createRec2 := httptest.NewRecorder()
	srv.ServeHTTP(createRec2, createReq2)
	if createRec2.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec2.Code, createRec2.Body.String())
	}

	// GET /api/tags returns active tags with counts sorted by count desc, name asc, plus 30 starter tags.
	tagsReq := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	tagsRec := httptest.NewRecorder()
	srv.ServeHTTP(tagsRec, tagsReq)
	if tagsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from GET /api/tags, got %d: %s", tagsRec.Code, tagsRec.Body.String())
	}
	var tagsResp struct {
		Tags              []store.TagCount `json:"tags"`
		StarterVocabulary []string         `json:"starter_vocabulary"`
	}
	if err := json.Unmarshal(tagsRec.Body.Bytes(), &tagsResp); err != nil {
		t.Fatalf("decode tags response: %v", err)
	}
	if len(tagsResp.StarterVocabulary) != 30 {
		t.Fatalf("expected 30 starter vocabulary tags, got %d", len(tagsResp.StarterVocabulary))
	}
	if len(tagsResp.Tags) != 4 || tagsResp.Tags[0].Name != "italian" || tagsResp.Tags[0].Count != 2 {
		t.Fatalf("unexpected active tags: %+v", tagsResp.Tags)
	}

	// PATCH /api/recipes/{id} replaces tags and automatically prunes unused 0-recipe tags.
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/recipes/"+created.ID, bytes.NewBufferString(`{
		"tags": ["Italian", "one-pot"]
	}`))
	patchRec := httptest.NewRecorder()
	srv.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from PATCH /api/recipes/{id}, got %d: %s", patchRec.Code, patchRec.Body.String())
	}
	var patched store.Recipe
	if err := json.Unmarshal(patchRec.Body.Bytes(), &patched); err != nil {
		t.Fatalf("decode patched recipe: %v", err)
	}
	if len(patched.Tags) != 2 || patched.Tags[0] != "italian" || patched.Tags[1] != "one-pot" {
		t.Fatalf("expected patched tags [italian one-pot], got %v", patched.Tags)
	}

	// Verify slow-cook and weeknight were pruned from GET /api/tags and the tags table.
	tagsRec2 := httptest.NewRecorder()
	srv.ServeHTTP(tagsRec2, httptest.NewRequest(http.MethodGet, "/api/tags", nil))
	if tagsRec2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", tagsRec2.Code)
	}
	var tagsResp2 struct {
		Tags []store.TagCount `json:"tags"`
	}
	if err := json.Unmarshal(tagsRec2.Body.Bytes(), &tagsResp2); err != nil {
		t.Fatalf("decode tags response 2: %v", err)
	}
	for _, tc := range tagsResp2.Tags {
		if tc.Name == "slow-cook" || tc.Name == "weeknight" {
			t.Fatalf("expected unused tag %q to be pruned, still present in %+v", tc.Name, tagsResp2.Tags)
		}
	}
	var remainingUnused int
	if err := s.DB().QueryRowContext(
		context.Background(),
		`SELECT COUNT(*) FROM tags WHERE name IN ('slow-cook', 'weeknight')`,
	).Scan(&remainingUnused); err != nil {
		t.Fatalf("query tags table for pruned rows: %v", err)
	}
	if remainingUnused != 0 {
		t.Fatalf("expected 0 pruned tag rows in tags table, found %d", remainingUnused)
	}
}

func TestListRecipesStatusTagsAndSorting(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	create := func(payload string) store.Recipe {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(payload)))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create recipe failed (%d): %s", rec.Code, rec.Body.String())
		}
		var r store.Recipe
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatalf("decode recipe: %v", err)
		}
		return r
	}

	patch := func(id, payload string) {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/recipes/"+id, bytes.NewBufferString(payload)))
		if rec.Code != http.StatusOK {
			t.Fatalf("patch recipe failed (%d): %s", rec.Code, rec.Body.String())
		}
	}

	rZiti := create(`{"title":"Ziti Bake","tags":["italian","pasta","weeknight"]}`)
	rAglio := create(`{"title":"Aglio e Olio","tags":["italian","pasta"]}`)
	rCurry := create(`{"title":"Chana Masala","tags":["indian","weeknight"]}`)
	rRetired := create(`{"title":"Old Soup","tags":["italian","pasta"]}`)

	// Set flags: Aglio is tried+favourite, Curry is tried, Ziti stays untried, Old Soup is retired+favourite.
	patch(rAglio.ID, `{"is_tried":true,"is_favourite":true}`)
	patch(rCurry.ID, `{"is_tried":true}`)
	patch(rRetired.ID, `{"is_retired":true,"is_favourite":true}`)

	// Give Ziti and Aglio identical newer timestamps to verify A-Z tie-breaker in recently_added;
	// Curry gets an older timestamp.
	ctx := context.Background()
	_, err = s.DB().ExecContext(ctx, `UPDATE recipes SET created_at = '2026-03-02T10:00:00Z' WHERE id IN (?, ?)`, rZiti.ID, rAglio.ID)
	if err != nil {
		t.Fatalf("set timestamps: %v", err)
	}
	_, err = s.DB().ExecContext(ctx, `UPDATE recipes SET created_at = '2026-03-01T10:00:00Z' WHERE id = ?`, rCurry.ID)
	if err != nil {
		t.Fatalf("set older timestamp: %v", err)
	}

	list := func(rawQuery string) []store.RecipeSummary {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/recipes"+rawQuery, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/recipes%s failed (%d): %s", rawQuery, rec.Code, rec.Body.String())
		}
		var resp struct {
			Recipes []store.RecipeSummary `json:"recipes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode list response: %v", err)
		}
		return resp.Recipes
	}

	titles := func(rs []store.RecipeSummary) []string {
		out := make([]string, len(rs))
		for i, r := range rs {
			out[i] = r.Title
		}
		return out
	}

	// Default (status=all, sort=recently_added): excludes Retired, ties broken A-Z.
	gotAll := titles(list(""))
	wantAll := []string{"Aglio e Olio", "Ziti Bake", "Chana Masala"}
	if len(gotAll) != len(wantAll) || gotAll[0] != wantAll[0] || gotAll[1] != wantAll[1] || gotAll[2] != wantAll[2] {
		t.Fatalf("default list: want %v, got %v", wantAll, gotAll)
	}

	// sort=az: alphabetical excluding Retired.
	gotAZ := titles(list("?sort=az"))
	wantAZ := []string{"Aglio e Olio", "Chana Masala", "Ziti Bake"}
	if len(gotAZ) != len(wantAZ) || gotAZ[0] != wantAZ[0] || gotAZ[1] != wantAZ[1] || gotAZ[2] != wantAZ[2] {
		t.Fatalf("sort=az: want %v, got %v", wantAZ, gotAZ)
	}

	// Status filters.
	if got := titles(list("?status=favourites")); len(got) != 1 || got[0] != "Aglio e Olio" {
		t.Fatalf("status=favourites: want [Aglio e Olio], got %v", got)
	}
	if got := titles(list("?status=untried")); len(got) != 1 || got[0] != "Ziti Bake" {
		t.Fatalf("status=untried: want [Ziti Bake], got %v", got)
	}
	if got := titles(list("?status=tried&sort=az")); len(got) != 2 || got[0] != "Aglio e Olio" || got[1] != "Chana Masala" {
		t.Fatalf("status=tried: want [Aglio e Olio Chana Masala], got %v", got)
	}
	if got := titles(list("?status=retired")); len(got) != 1 || got[0] != "Old Soup" {
		t.Fatalf("status=retired: want [Old Soup], got %v", got)
	}

	// Multi-tag AND filtering (excludes Retired by default).
	if got := titles(list("?tag=italian&tag=pasta&sort=az")); len(got) != 2 || got[0] != "Aglio e Olio" || got[1] != "Ziti Bake" {
		t.Fatalf("tag=italian&tag=pasta: want [Aglio e Olio Ziti Bake], got %v", got)
	}
	if got := titles(list("?tag=italian&tag=weeknight")); len(got) != 1 || got[0] != "Ziti Bake" {
		t.Fatalf("tag=italian&tag=weeknight: want [Ziti Bake], got %v", got)
	}

	// Invalid status or sort returns 400.
	badStatus := httptest.NewRecorder()
	srv.ServeHTTP(badStatus, httptest.NewRequest(http.MethodGet, "/api/recipes?status=unknown", nil))
	if badStatus.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d", badStatus.Code)
	}
	badSort := httptest.NewRecorder()
	srv.ServeHTTP(badSort, httptest.NewRequest(http.MethodGet, "/api/recipes?sort=random", nil))
	if badSort.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid sort, got %d", badSort.Code)
	}
}

func TestWeightedFTS5SearchPrefixAndExclusions(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	create := func(payload string) store.Recipe {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(payload)))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create recipe failed (%d): %s", rec.Code, rec.Body.String())
		}
		var r store.Recipe
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatalf("decode recipe: %v", err)
		}
		return r
	}

	rTitle := create(`{"title":"Cardamom Buns","tags":["baking"]}`)
	rTag := create(`{"title":"Swedish Rolls","tags":["cardamom"]}`)
	rIngredient := create(`{"title":"Spiced Cake","ingredients":[{"item":"ground cardamom"}]}`)
	rSource := create(`{"title":"Morning Loaf","sources":[{"kind":"book","label":"Cardamom Kitchen"}]}`)
	rNotes := create(`{"title":"Winter Porridge","notes":"Sprinkle cardamom on top"}`)
	rCookNotes := create(`{"title":"Sunday Pancakes"}`)
	rRetired := create(`{"title":"Retired Cardamom Tart"}`)
	rArchivedOnly := create(`{"title":"Plain Toast"}`)

	// Mark rRetired as retired.
	retireRec := httptest.NewRecorder()
	srv.ServeHTTP(retireRec, httptest.NewRequest(http.MethodPatch, "/api/recipes/"+rRetired.ID, bytes.NewBufferString(`{"is_retired":true}`)))
	if retireRec.Code != http.StatusOK {
		t.Fatalf("retire recipe failed: %d", retireRec.Code)
	}

	// Add a Meal Entry with cook notes for rCookNotes and an archived version for rArchivedOnly, then reindex.
	ctx := context.Background()
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO meal_entries (id, meal_date, recipe_id, version_id, status, notes, cooked_by, created_by, created_at, updated_at)
		VALUES ('m-cook', '2026-03-01', ?, ?, 'cooked', 'Loved adding cardamom to the batter', 'stu@example.com', 'stu@example.com', '2026-03-01T00:00:00Z', '2026-03-01T00:00:00Z')
	`, rCookNotes.ID, rCookNotes.ActiveVersion.ID)
	if err != nil {
		t.Fatalf("insert meal entry: %v", err)
	}
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO recipe_versions (id, recipe_id, role, ingredients_json, steps_json, notes, created_by, created_at, updated_at)
		VALUES ('arch-1', ?, 'archived', '[{"item":"cardamom"}]', '[]', 'cardamom archived note', 'stu@example.com', '2026-03-01T00:00:00Z', '2026-03-01T00:00:00Z')
	`, rArchivedOnly.ID)
	if err != nil {
		t.Fatalf("insert archived version: %v", err)
	}
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	for _, id := range []string{rCookNotes.ID, rArchivedOnly.ID} {
		if err := s.ReindexRecipeTx(ctx, tx, id); err != nil {
			_ = tx.Rollback()
			t.Fatalf("ReindexRecipeTx(%s): %v", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit reindex: %v", err)
	}

	search := func(rawQuery string) []string {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/recipes"+rawQuery, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/recipes%s failed (%d): %s", rawQuery, rec.Code, rec.Body.String())
		}
		var resp struct {
			Recipes []store.RecipeSummary `json:"recipes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode search response: %v", err)
		}
		out := make([]string, len(resp.Recipes))
		for i, r := range resp.Recipes {
			out[i] = r.Title
		}
		return out
	}

	// Weighted ranking: title > tags > ingredients > sources > notes > cook_notes,
	// excluding Retired and archived History.
	gotRanked := search("?q=cardamom")
	wantRanked := []string{
		rTitle.Title,
		rTag.Title,
		rIngredient.Title,
		rSource.Title,
		rNotes.Title,
		rCookNotes.Title,
	}
	if len(gotRanked) != len(wantRanked) {
		t.Fatalf("weighted search count mismatch: want %v, got %v", wantRanked, gotRanked)
	}
	for i := range wantRanked {
		if gotRanked[i] != wantRanked[i] {
			t.Fatalf("weighted search rank mismatch at %d: want %v, got %v", i, wantRanked, gotRanked)
		}
	}

	// Prefix matching on final token.
	gotPrefix := search("?q=carda")
	if len(gotPrefix) != 6 || gotPrefix[0] != rTitle.Title {
		t.Fatalf("prefix search ?q=carda: want 6 results starting with %q, got %v", rTitle.Title, gotPrefix)
	}

	// Multi-token prefix matching.
	gotMulti := search("?q=ground+carda")
	if len(gotMulti) != 1 || gotMulti[0] != rIngredient.Title {
		t.Fatalf("multi-token prefix ?q=ground+carda: want [%q], got %v", rIngredient.Title, gotMulti)
	}

	// Retired recipe is returned when status=retired is explicitly requested.
	gotRetired := search("?q=carda&status=retired")
	if len(gotRetired) != 1 || gotRetired[0] != rRetired.Title {
		t.Fatalf("retired search: want [%q], got %v", rRetired.Title, gotRetired)
	}

	// Search combined with tag filter.
	gotTagFiltered := search("?q=carda&tag=baking")
	if len(gotTagFiltered) != 1 || gotTagFiltered[0] != rTitle.Title {
		t.Fatalf("search + tag filter: want [%q], got %v", rTitle.Title, gotTagFiltered)
	}

	// Punctuation-only or FTS syntax characters do not error.
	if got := search("?q=***"); len(got) != 7 {
		t.Fatalf("punctuation-only query should behave as empty query (all non-retired = 7), got %d: %v", len(got), got)
	}
}

func TestQuickImportEphemeralDraftAndSave(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// 1. POST /api/import with pasted US recipe text returns an ephemeral draft with NZ/UK metric & term conversions.
	importReq := httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"text": "Spiced Zucchini & Cilantro Fritters\n\nIngredients:\n- 1 lb zucchini, grated\n- 1/2 cup chopped cilantro\n- 4 scallions, sliced\n- 1 cup all-purpose flour\n\nMethod:\n1. Preheat oven to 400°F.\n2. Squeeze excess liquid from grated zucchini, fold in cilantro, scallions, and flour, and shallow-fry until golden."
	}`))
	importRec := httptest.NewRecorder()
	srv.ServeHTTP(importRec, importReq)
	if importRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from POST /api/import, got %d: %s", importRec.Code, importRec.Body.String())
	}

	var importResp importer.Response
	if err := json.Unmarshal(importRec.Body.Bytes(), &importResp); err != nil {
		t.Fatalf("decode import response: %v", err)
	}
	if importResp.Status != "ok" {
		t.Fatalf("expected status='ok', got %+v", importResp)
	}
	if importResp.Draft.Title != "Spiced Courgette & Coriander Fritters" {
		t.Fatalf("expected NZ/UK normalized title, got %q", importResp.Draft.Title)
	}
	if len(importResp.Draft.Ingredients) < 4 {
		t.Fatalf("expected at least 4 ingredients, got %+v", importResp.Draft.Ingredients)
	}
	firstIng := importResp.Draft.Ingredients[0]
	if firstIng.Unit != "g" || firstIng.OriginalText == "" {
		t.Fatalf("expected first ingredient converted to grams with original_text preserved, got %+v", firstIng)
	}
	if len(importResp.Draft.Tags) < 3 || len(importResp.Draft.Tags) > 5 {
		t.Fatalf("expected 3-5 starter tags on draft, got %v", importResp.Draft.Tags)
	}

	// 2. Verify ephemeral draft contract: POST /api/import MUST NOT write to SQLite.
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/api/recipes", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/recipes failed (%d): %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listResp.Recipes) != 0 {
		t.Fatalf("expected 0 recipes in SQLite before explicit save, got %d", len(listResp.Recipes))
	}

	// 3. SSRF-blocked URL on POST /api/import returns 400 Bad Request.
	ssrfRec := httptest.NewRecorder()
	srv.ServeHTTP(ssrfRec, httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"url": "http://169.254.169.254/latest/meta-data/"
	}`)))
	if ssrfRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for SSRF metadata IP, got %d: %s", ssrfRec.Code, ssrfRec.Body.String())
	}

	// 4. Saving the reviewed draft via POST /api/recipes with in_cook_next=true persists as Untried + Cook Next.
	savePayload, err := json.Marshal(map[string]any{
		"title":          importResp.Draft.Title,
		"description":    importResp.Draft.Description,
		"servings":       importResp.Draft.Servings,
		"servings_unit":  importResp.Draft.ServingsUnit,
		"prep_time_min":  importResp.Draft.PrepTimeMin,
		"cook_time_min":  importResp.Draft.CookTimeMin,
		"ingredients":    importResp.Draft.Ingredients,
		"steps":          importResp.Draft.Steps,
		"notes":          importResp.Draft.Notes,
		"tags":           importResp.Draft.Tags,
		"sources":        importResp.Draft.Sources,
		"in_cook_next":   true,
	})
	if err != nil {
		t.Fatalf("marshal save payload: %v", err)
	}
	saveRec := httptest.NewRecorder()
	srv.ServeHTTP(saveRec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBuffer(savePayload)))
	if saveRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 from POST /api/recipes, got %d: %s", saveRec.Code, saveRec.Body.String())
	}
	var saved store.Recipe
	if err := json.Unmarshal(saveRec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode saved recipe: %v", err)
	}
	if saved.IsTried {
		t.Fatal("expected newly imported recipe to start Untried (is_tried=false)")
	}
	if !saved.InCookNext {
		t.Fatal("expected newly imported recipe with in_cook_next=true to have InCookNext=true")
	}
	if len(saved.ActiveVersion.Ingredients) == 0 || saved.ActiveVersion.Ingredients[0].OriginalText == "" {
		t.Fatalf("expected saved recipe active version to preserve ingredient original_text, got %+v", saved.ActiveVersion)
	}
}

func TestSettingsProfileAndExportSeam(t *testing.T) {
	s := newTestStore(t, "stu@example.com", "pete@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:        "dev",
		PublicBaseURL: "http://localhost:8080",
		SessionSecret: "session-signing-secret-32-bytes!",
		DevUserEmail:  "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// 1. GET /api/settings returns seeded defaults.
	getSettingsRec := httptest.NewRecorder()
	srv.ServeHTTP(getSettingsRec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if getSettingsRec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings failed (%d): %s", getSettingsRec.Code, getSettingsRec.Body.String())
	}
	var initialSettings store.InstanceSettings
	if err := json.Unmarshal(getSettingsRec.Body.Bytes(), &initialSettings); err != nil {
		t.Fatalf("decode initial settings: %v", err)
	}
	if initialSettings.CookbookTitle != "Recipe Lab" || initialSettings.Timezone != "Pacific/Auckland" {
		t.Fatalf("unexpected initial settings: %+v", initialSettings)
	}

	// 2. PATCH /api/settings rejects empty cookbook_title or invalid IANA timezone with 400.
	badTitleRec := httptest.NewRecorder()
	srv.ServeHTTP(badTitleRec, httptest.NewRequest(http.MethodPatch, "/api/settings", bytes.NewBufferString(`{"cookbook_title":"   "}`)))
	if badTitleRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty cookbook_title, got %d: %s", badTitleRec.Code, badTitleRec.Body.String())
	}

	for _, badTZ := range []string{"", "Not/A_Timezone", "Local", "GMT+99"} {
		badTZRec := httptest.NewRecorder()
		body, _ := json.Marshal(map[string]string{"timezone": badTZ})
		srv.ServeHTTP(badTZRec, httptest.NewRequest(http.MethodPatch, "/api/settings", bytes.NewBuffer(body)))
		if badTZRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid timezone %q, got %d: %s", badTZ, badTZRec.Code, badTZRec.Body.String())
		}
	}

	// 3. PATCH /api/settings updates cookbook_title and IANA timezone.
	patchSettingsRec := httptest.NewRecorder()
	srv.ServeHTTP(patchSettingsRec, httptest.NewRequest(http.MethodPatch, "/api/settings", bytes.NewBufferString(`{
		"cookbook_title": "The Mace Kitchen",
		"timezone": "Australia/Sydney"
	}`)))
	if patchSettingsRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/settings failed (%d): %s", patchSettingsRec.Code, patchSettingsRec.Body.String())
	}
	var updatedSettings store.InstanceSettings
	if err := json.Unmarshal(patchSettingsRec.Body.Bytes(), &updatedSettings); err != nil {
		t.Fatalf("decode updated settings: %v", err)
	}
	if updatedSettings.CookbookTitle != "The Mace Kitchen" || updatedSettings.Timezone != "Australia/Sydney" {
		t.Fatalf("unexpected updated settings: %+v", updatedSettings)
	}

	// 4. PATCH /api/me/profile validates display_name and updates signed-in member's profile.
	badProfileRec := httptest.NewRecorder()
	srv.ServeHTTP(badProfileRec, httptest.NewRequest(http.MethodPatch, "/api/me/profile", bytes.NewBufferString(`{"display_name":"  "}`)))
	if badProfileRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty display_name, got %d: %s", badProfileRec.Code, badProfileRec.Body.String())
	}

	patchProfileRec := httptest.NewRecorder()
	srv.ServeHTTP(patchProfileRec, httptest.NewRequest(http.MethodPatch, "/api/me/profile", bytes.NewBufferString(`{
		"display_name": "Stuart Mace",
		"wake_lock_default": false
	}`)))
	if patchProfileRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/me/profile failed (%d): %s", patchProfileRec.Code, patchProfileRec.Body.String())
	}
	var updatedProfile store.HouseholdMember
	if err := json.Unmarshal(patchProfileRec.Body.Bytes(), &updatedProfile); err != nil {
		t.Fatalf("decode updated profile: %v", err)
	}
	if updatedProfile.Email != "stu@example.com" || updatedProfile.DisplayName != "Stuart Mace" || updatedProfile.WakeLockDefault {
		t.Fatalf("unexpected updated profile: %+v", updatedProfile)
	}

	// Verify GET /api/me reflects the updated profile and other members are untouched.
	meRec := httptest.NewRecorder()
	srv.ServeHTTP(meRec, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	var me store.HouseholdMember
	if err := json.Unmarshal(meRec.Body.Bytes(), &me); err != nil {
		t.Fatalf("decode /api/me: %v", err)
	}
	if me.DisplayName != "Stuart Mace" || me.WakeLockDefault {
		t.Fatalf("GET /api/me did not reflect profile update: %+v", me)
	}
	pete, err := s.GetHouseholdMember(context.Background(), "pete@example.com")
	if err != nil || pete.DisplayName != "Pete" || !pete.WakeLockDefault {
		t.Fatalf("expected pete untouched, got %+v (err=%v)", pete, err)
	}

	// 5. Seed recipes, versions (active, variant, experiment, archived), sources, tags, and meal entries, then verify GET /api/export completeness.
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{
		"title": "Focaccia al Rosmarino",
		"description": "Crispy tray bake",
		"servings": 6,
		"servings_unit": "pieces",
		"prep_time_min": 20,
		"cook_time_min": 25,
		"ingredients": [{"group":"Dough","qty":500,"unit":"g","item":"bread flour","note":"strong"}],
		"steps": [{"section":"Bake","text":"Bake until golden brown."}],
		"notes": "Generous olive oil.",
		"sources": [
			{"kind":"url","label":"Serious Eats","url":"https://example.com/focaccia"},
			{"kind":"book","label":"Salt Fat Acid Heat","url":""}
		],
		"tags": ["italian", "baking"]
	}`)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create recipe failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var createdRecipe store.Recipe
	if err := json.Unmarshal(createRec.Body.Bytes(), &createdRecipe); err != nil {
		t.Fatalf("decode created recipe: %v", err)
	}

	ctx := context.Background()
	for _, role := range []string{"variant", "experiment", "archived"} {
		_, err := s.DB().ExecContext(ctx, `
			INSERT INTO recipe_versions (
				id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
				ingredients_json, steps_json, notes, what_changed, parent_version_id,
				created_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, 6, 'pieces', 15, 25, '[{"item":"rosemary"}]', '[{"text":"Test step"}]', ?, 'Adjusted hydration', ?, 'stu@example.com', '2026-03-02T00:00:00Z', '2026-03-02T00:00:00Z')
		`, "ver-"+role, createdRecipe.ID, role, role+" name", role+" note", createdRecipe.ActiveVersion.ID)
		if err != nil {
			t.Fatalf("insert %s version: %v", role, err)
		}
	}

	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO meal_entries (
			id, meal_date, recipe_id, version_id, status, notes, cooked_by, created_by, created_at, updated_at
		) VALUES
			('meal-cooked', '2026-03-05', ?, ?, 'cooked', 'Turned out great', 'stu@example.com', 'stu@example.com', '2026-03-05T18:00:00Z', '2026-03-05T18:00:00Z'),
			('meal-planned', '2026-03-10', ?, 'ver-experiment', 'planned', 'Try extra rosemary', NULL, 'stu@example.com', '2026-03-06T10:00:00Z', '2026-03-06T10:00:00Z')
	`, createdRecipe.ID, createdRecipe.ActiveVersion.ID, createdRecipe.ID)
	if err != nil {
		t.Fatalf("insert meal entries: %v", err)
	}

	exportRec := httptest.NewRecorder()
	srv.ServeHTTP(exportRec, httptest.NewRequest(http.MethodGet, "/api/export", nil))
	if exportRec.Code != http.StatusOK {
		t.Fatalf("GET /api/export failed (%d): %s", exportRec.Code, exportRec.Body.String())
	}
	if cd := exportRec.Header().Get("Content-Disposition"); !bytes.Contains([]byte(cd), []byte("attachment; filename=\"recipe-lab-backup-")) {
		t.Fatalf("expected attachment Content-Disposition header, got %q", cd)
	}
	if cc := exportRec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control 'no-store' on /api/export, got %q", cc)
	}

	var backup store.BackupExport
	if err := json.Unmarshal(exportRec.Body.Bytes(), &backup); err != nil {
		t.Fatalf("decode export backup: %v", err)
	}
	if backup.InstanceConfig.CookbookTitle != "The Mace Kitchen" || backup.InstanceConfig.Timezone != "Australia/Sydney" {
		t.Fatalf("unexpected exported instance_config: %+v", backup.InstanceConfig)
	}
	if len(backup.Tags) != 2 || backup.Tags[0] != "baking" || backup.Tags[1] != "italian" {
		t.Fatalf("unexpected exported tags: %v", backup.Tags)
	}
	if len(backup.Recipes) != 1 || backup.Recipes[0].Title != "Focaccia al Rosmarino" {
		t.Fatalf("unexpected exported recipes: %+v", backup.Recipes)
	}
	if len(backup.Recipes[0].Versions) != 4 || len(backup.RecipeVersions) != 4 {
		t.Fatalf("expected 4 exported recipe versions (active, variant, experiment, archived), got recipe.versions=%d top-level=%d", len(backup.Recipes[0].Versions), len(backup.RecipeVersions))
	}
	if len(backup.Recipes[0].Sources) != 2 || len(backup.Sources) != 2 {
		t.Fatalf("expected 2 exported sources, got recipe.sources=%d top-level=%d", len(backup.Recipes[0].Sources), len(backup.Sources))
	}
	if len(backup.MealEntries) != 2 {
		t.Fatalf("expected 2 exported meal entries, got %d: %+v", len(backup.MealEntries), backup.MealEntries)
	}
	if backup.MealEntries[0].ID != "meal-planned" || backup.MealEntries[0].CookedBy != nil {
		t.Fatalf("expected planned meal entry with nil cooked_by first, got %+v", backup.MealEntries[0])
	}
	if backup.MealEntries[1].ID != "meal-cooked" || backup.MealEntries[1].CookedBy == nil || *backup.MealEntries[1].CookedBy != "stu@example.com" {
		t.Fatalf("expected cooked meal entry with cooked_by=stu@example.com, got %+v", backup.MealEntries[1])
	}
}

func TestQuickImportPart2AllOutcomesAndHeroPhotoOnSave(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	mediaStore, err := media.NewLocalStore(filepath.Join(t.TempDir(), "images"))
	if err != nil {
		t.Fatalf("media.NewLocalStore: %v", err)
	}

	// Build a valid 300x200 PNG hero image for candidate_image_url tests.
	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			img.Set(x, y, color.RGBA{R: 210, G: 95, B: 45, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	validPNG := pngBuf.Bytes()

	var upstreamHits atomic.Int32
	var mux http.ServeMux
	mux.HandleFunc("/recipes/hokey-pokey", func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>Hokey Pokey Biscuits</title><meta property="og:image" content="http://recipes.example.com/media/hokey-pokey.png"></head><body><article><h1>Hokey Pokey Biscuits</h1><h2>Ingredients</h2><ul><li>150 g butter</li><li>1 cup plain flour</li><li>2 tbsp golden syrup</li></ul><h2>Method</h2><p>1. Cream butter and golden syrup, fold in flour, and bake at 350°F for 14 minutes.</p></article></body></html>`))
	})
	mux.HandleFunc("/media/hokey-pokey.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(validPNG)
	})
	mux.HandleFunc("/media/corrupt.jpg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("not-a-valid-image-stream"))
	})
	mux.HandleFunc("/recipes/dead-404", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	})
	mux.HandleFunc("/recipes/soft-dead-hub", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/recipes", http.StatusFound)
	})
	mux.HandleFunc("/recipes", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>All Recipes</title></head><body><h1>Browse All Recipes</h1></body></html>`))
	})
	mux.HandleFunc("/recipes/blocked-403", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	})
	mux.HandleFunc("/articles/knife-sharpening", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Knife Sharpening Guide</title></head><body><article><h1>Knife Sharpening Guide</h1><p>Use a 1000-grit whetstone at a 15-degree angle.</p></article></body></html>`))
	})
	mux.HandleFunc("/wayback/available", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"archived_snapshots": {
				"closest": {
					"available": true,
					"status": "200",
					"timestamp": "20240101000000",
					"url": "http://web.archive.org/web/20240101000000id_/http://recipes.example.com/recipes/dead-404"
				}
			}
		}`))
	})
	mux.HandleFunc("/web/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>Archived Louise Cake</title></head><body><article><h1>Louise Cake</h1><h2>Ingredients</h2><ul><li>150 g butter</li><li>150 g raspberry jam</li><li>1 cup plain flour</li></ul><h2>Method</h2><p>1. Spread jam and coconut meringue over shortcake base and bake at 350°F for 25 minutes.</p></article></body></html>`))
	})

	ts := httptest.NewServer(&mux)
	defer ts.Close()
	tsAddr := ts.Listener.Addr().String()

	safeClient := importer.NewSafeHTTPClient(&importer.SafeHTTPClientOptions{
		Timeout: 5 * time.Second,
		LookupNetIP: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			switch host {
			case "recipes.example.com", "www.recipes.example.com", "archive.org", "web.archive.org":
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			default:
				return nil, errors.New("unknown host: " + host)
			}
		},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", tsAddr)
		},
	})

	imp := importer.New(importer.ImporterOptions{
		HTTPClient:     safeClient,
		Duplicates:     s,
		WaybackBaseURL: "http://archive.org",
	})

	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
		Media:        mediaStore,
		Importer:     imp,
		HTTPClient:   safeClient,
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// 1. Import Hokey Pokey Biscuits (status="ok" with candidate_image_url) and save with candidate_image_url.
	rec1 := httptest.NewRecorder()
	srv.ServeHTTP(rec1, httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"url": "http://recipes.example.com/recipes/hokey-pokey"
	}`)))
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on ok import, got %d: %s", rec1.Code, rec1.Body.String())
	}
	var resp1 importer.Response
	if err := json.Unmarshal(rec1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("unmarshal ok import: %v", err)
	}
	if resp1.Status != "ok" || resp1.Draft.CandidateImageURL != "http://recipes.example.com/media/hokey-pokey.png" {
		t.Fatalf("expected status='ok' with candidate_image_url, got %+v", resp1)
	}

	saveBody1, _ := json.Marshal(map[string]any{
		"title":               resp1.Draft.Title,
		"description":         resp1.Draft.Description,
		"servings":            resp1.Draft.Servings,
		"servings_unit":       resp1.Draft.ServingsUnit,
		"ingredients":         resp1.Draft.Ingredients,
		"steps":               resp1.Draft.Steps,
		"sources":             resp1.Draft.Sources,
		"tags":                resp1.Draft.Tags,
		"candidate_image_url": resp1.Draft.CandidateImageURL,
	})
	saveRec1 := httptest.NewRecorder()
	srv.ServeHTTP(saveRec1, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBuffer(saveBody1)))
	if saveRec1.Code != http.StatusCreated {
		t.Fatalf("expected 201 on save with candidate_image_url, got %d: %s", saveRec1.Code, saveRec1.Body.String())
	}
	var saved1 store.Recipe
	if err := json.Unmarshal(saveRec1.Body.Bytes(), &saved1); err != nil {
		t.Fatalf("decode saved1: %v", err)
	}
	if saved1.HeroImageKey == nil || *saved1.HeroImageKey == "" {
		t.Fatalf("expected hero_image_key to be populated from candidate_image_url, got %+v", saved1)
	}
	imgRec := httptest.NewRecorder()
	srv.ServeHTTP(imgRec, httptest.NewRequest(http.MethodGet, "/api/recipes/"+saved1.ID+"/image", nil))
	if imgRec.Code != http.StatusOK || imgRec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("expected 200 image/jpeg from GET /api/recipes/%s/image, got %d (%s)", saved1.ID, imgRec.Code, imgRec.Header().Get("Content-Type"))
	}

	// 2. Stage 1 duplicate check on canonicalized https + www. + trailing / + tracking params + #wprm fragment returns HTTP 200 status="duplicate" with ZERO upstream hits.
	hitsBeforeDup := upstreamHits.Load()
	dupRec := httptest.NewRecorder()
	srv.ServeHTTP(dupRec, httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"url": "https://www.recipes.example.com/recipes/hokey-pokey/?utm_source=fb&gclid=123#wprm-recipe-container-1"
	}`)))
	if dupRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on duplicate check, got %d: %s", dupRec.Code, dupRec.Body.String())
	}
	var dupResp importer.Response
	if err := json.Unmarshal(dupRec.Body.Bytes(), &dupResp); err != nil {
		t.Fatalf("decode duplicate response: %v", err)
	}
	if dupResp.Status != "duplicate" || dupResp.ExistingRecipe == nil || dupResp.ExistingRecipe.ID != saved1.ID {
		t.Fatalf("expected status='duplicate' pointing to %q, got %+v", saved1.ID, dupResp)
	}
	if upstreamHits.Load() != hitsBeforeDup {
		t.Fatalf("expected 0 upstream hits on Stage 1 duplicate, got %d", upstreamHits.Load()-hitsBeforeDup)
	}

	// 3. Stage 2 post-extract duplicate check attaches possible_duplicate when pasted recipe shares normalized title.
	stage2Rec := httptest.NewRecorder()
	srv.ServeHTTP(stage2Rec, httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"text": "Hokey-Pokey Biscuits Recipe!\nIngredients:\n- 150 g butter\n- 1 cup plain flour\nMethod:\n1. Bake at 180°C."
	}`)))
	if stage2Rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on stage 2 import, got %d: %s", stage2Rec.Code, stage2Rec.Body.String())
	}
	var stage2Resp importer.Response
	if err := json.Unmarshal(stage2Rec.Body.Bytes(), &stage2Resp); err != nil {
		t.Fatalf("decode stage 2 response: %v", err)
	}
	if stage2Resp.Status != "ok" || stage2Resp.PossibleDuplicate == nil || stage2Resp.PossibleDuplicate.ID != saved1.ID {
		t.Fatalf("expected status='ok' with possible_duplicate=%q, got %+v", saved1.ID, stage2Resp)
	}

	// 4. Dead (404 & soft-dead redirect) and Wayback recovery with dual Sources persisted on POST /api/recipes.
	for _, deadURL := range []string{
		"http://recipes.example.com/recipes/dead-404",
		"http://recipes.example.com/recipes/soft-dead-hub",
	} {
		dRec := httptest.NewRecorder()
		srv.ServeHTTP(dRec, httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{"url":"`+deadURL+`"}`)))
		if dRec.Code != http.StatusOK {
			t.Fatalf("expected 200 for dead URL %q, got %d: %s", deadURL, dRec.Code, dRec.Body.String())
		}
		var dResp importer.Response
		if err := json.Unmarshal(dRec.Body.Bytes(), &dResp); err != nil {
			t.Fatalf("decode dead response: %v", err)
		}
		if dResp.Status != "dead" || !dResp.CanTryWayback {
			t.Fatalf("expected status='dead' with can_try_wayback=true for %q, got %+v", deadURL, dResp)
		}
	}

	wbRec := httptest.NewRecorder()
	srv.ServeHTTP(wbRec, httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"url": "http://recipes.example.com/recipes/dead-404",
		"try_wayback": true
	}`)))
	if wbRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on Wayback recovery, got %d: %s", wbRec.Code, wbRec.Body.String())
	}
	var wbResp importer.Response
	if err := json.Unmarshal(wbRec.Body.Bytes(), &wbResp); err != nil {
		t.Fatalf("decode Wayback response: %v", err)
	}
	if wbResp.Status != "ok" || len(wbResp.Draft.Sources) != 2 {
		t.Fatalf("expected status='ok' with 2 sources (url + wayback), got %+v", wbResp)
	}

	// 5. Blocked (403) and Not-a-recipe outcomes both return HTTP 200.
	blkRec := httptest.NewRecorder()
	srv.ServeHTTP(blkRec, httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"url": "http://recipes.example.com/recipes/blocked-403"
	}`)))
	if blkRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on blocked URL, got %d: %s", blkRec.Code, blkRec.Body.String())
	}
	var blkResp importer.Response
	if err := json.Unmarshal(blkRec.Body.Bytes(), &blkResp); err != nil || blkResp.Status != "blocked" || blkResp.AttachedSource == nil {
		t.Fatalf("expected status='blocked' with attached_source, got %+v (err=%v)", blkResp, err)
	}

	nrRec := httptest.NewRecorder()
	srv.ServeHTTP(nrRec, httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"url": "http://recipes.example.com/articles/knife-sharpening"
	}`)))
	if nrRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on not_recipe URL, got %d: %s", nrRec.Code, nrRec.Body.String())
	}
	var nrResp importer.Response
	if err := json.Unmarshal(nrRec.Body.Bytes(), &nrResp); err != nil || nrResp.Status != "not_recipe" || nrResp.Reason == "" {
		t.Fatalf("expected status='not_recipe' with reason, got %+v (err=%v)", nrResp, err)
	}

	// 6. Non-blocking candidate hero image failures (corrupt image, 404 image, or SSRF-blocked image URL) MUST NOT block saving the recipe.
	for _, badImgURL := range []string{
		"http://recipes.example.com/media/corrupt.jpg",
		"http://recipes.example.com/media/missing-404.jpg",
		"http://169.254.169.254/latest/meta-data/",
	} {
		saveBadImg, _ := json.Marshal(map[string]any{
			"title":               wbResp.Draft.Title,
			"description":         wbResp.Draft.Description,
			"servings":            wbResp.Draft.Servings,
			"servings_unit":       wbResp.Draft.ServingsUnit,
			"ingredients":         wbResp.Draft.Ingredients,
			"steps":               wbResp.Draft.Steps,
			"sources":             wbResp.Draft.Sources,
			"tags":                wbResp.Draft.Tags,
			"candidate_image_url": badImgURL,
		})
		badImgRec := httptest.NewRecorder()
		srv.ServeHTTP(badImgRec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBuffer(saveBadImg)))
		if badImgRec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created even when candidate_image_url=%q fails, got %d: %s", badImgURL, badImgRec.Code, badImgRec.Body.String())
		}
		var savedNoImg store.Recipe
		if err := json.Unmarshal(badImgRec.Body.Bytes(), &savedNoImg); err != nil {
			t.Fatalf("decode savedNoImg: %v", err)
		}
		if savedNoImg.HeroImageKey != nil {
			t.Fatalf("expected nil hero_image_key when candidate_image_url=%q fails, got %v", badImgURL, *savedNoImg.HeroImageKey)
		}
		if len(savedNoImg.Sources) != 2 || savedNoImg.Sources[0].Kind != "url" || savedNoImg.Sources[1].Kind != "wayback" {
			t.Fatalf("expected both url and wayback sources persisted on saved recipe, got %+v", savedNoImg.Sources)
		}
	}
}

type contextCapturingExtractor struct {
	lastEndUserID atomic.Value
	lastOperation atomic.Value
}

func (c *contextCapturingExtractor) ExtractWithModel(ctx context.Context, model string, input importer.ExtractionInput) (importer.ExtractionResult, error) {
	c.lastEndUserID.Store(telemetry.EndUserIDFromContext(ctx))
	c.lastOperation.Store(telemetry.OperationFromContext(ctx, ""))
	return (&importer.DevExtractor{}).ExtractWithModel(ctx, model, input)
}

func (c *contextCapturingExtractor) EditExperimentWithModel(ctx context.Context, model string, input importer.ExperimentEditInput) (importer.ExperimentEditResult, error) {
	c.lastEndUserID.Store(telemetry.EndUserIDFromContext(ctx))
	c.lastOperation.Store(telemetry.OperationFromContext(ctx, ""))
	return (&importer.DevExtractor{}).EditExperimentWithModel(ctx, model, input)
}

func (c *contextCapturingExtractor) EditExperiment(ctx context.Context, input importer.ExperimentEditInput) (importer.ExperimentEditResult, error) {
	return c.EditExperimentWithModel(ctx, importer.DefaultSmartModel, input)
}

func TestServerOTelSpanAndOpaqueEndUserID(t *testing.T) {
	spanExp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spanExp))
	prevTP := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		otel.SetTracerProvider(prevTP)
	})

	s := newTestStore(t, "stu@example.com")
	member, err := s.GetHouseholdMember(context.Background(), "stu@example.com")
	if err != nil {
		t.Fatalf("GetHouseholdMember: %v", err)
	}
	expectedOpaqueID := member.OpaqueID()
	if expectedOpaqueID == "" || strings.Contains(expectedOpaqueID, "@") || strings.Contains(expectedOpaqueID, "stu") {
		t.Fatalf("expected opaque UUID without email PII, got %q", expectedOpaqueID)
	}

	capturingExt := &contextCapturingExtractor{}
	imp := importer.New(importer.ImporterOptions{
		Extractor:  capturingExt,
		Duplicates: s,
	})

	srv, err := server.New(s, server.Config{
		AppEnv:           "dev",
		DevUserEmail:     "stu@example.com",
		Importer:         imp,
		ExperimentEditor: capturingExt,
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewBufferString(`{
		"text": "Cheese Toastie\nIngredients:\n- 2 slices sourdough\n- 80 g cheddar\nMethod:\n1. Toast until melted."
	}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/import failed (%d): %s", rec.Code, rec.Body.String())
	}

	if gotUser, _ := capturingExt.lastEndUserID.Load().(string); gotUser != expectedOpaqueID {
		t.Fatalf("downstream ctx enduser.id = %q, want opaque UUID %q", gotUser, expectedOpaqueID)
	}
	if gotOp, _ := capturingExt.lastOperation.Load().(string); gotOp != telemetry.OperationImport {
		t.Fatalf("downstream ctx operation = %q, want %q", gotOp, telemetry.OperationImport)
	}

	spans := spanExp.GetSpans()
	if len(spans) == 0 {
		t.Fatalf("expected HTTP server span to be recorded")
	}
	var foundOpaqueID bool
	for _, sp := range spans {
		for _, kv := range sp.Attributes {
			if strings.Contains(kv.Value.Emit(), "stu@example.com") {
				t.Fatalf("raw email leaked into span %q attribute %s=%s", sp.Name, kv.Key, kv.Value.Emit())
			}
			if kv.Key == attribute.Key("enduser.id") && kv.Value.AsString() == expectedOpaqueID {
				foundOpaqueID = true
			}
		}
	}
	if !foundOpaqueID {
		t.Fatalf("expected HTTP span to carry enduser.id=%q, got spans=%+v", expectedOpaqueID, spans)
	}
}



