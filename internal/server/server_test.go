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

	"github.com/kewalaka/recipe-lab/internal/importer"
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





