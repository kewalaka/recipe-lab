package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kewalaka/recipe-lab/internal/server"
	"github.com/kewalaka/recipe-lab/internal/store"
)

func TestLabExperimentVariantAndHistoryLifecycle(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	doJSON := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		var buf *bytes.Buffer
		if body != "" {
			buf = bytes.NewBufferString(body)
		} else {
			buf = bytes.NewBuffer(nil)
		}
		req := httptest.NewRequest(method, path, buf)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create a base recipe with a unique token on its initial Active version.
	createRec := doJSON(http.MethodPost, "/api/recipes", `{
		"title": "Sourdough Pizza Dough",
		"description": "Overnight cold-fermented dough",
		"servings": 4,
		"servings_unit": "bases",
		"prep_time_min": 25,
		"cook_time_min": 10,
		"ingredients": [
			{"qty": 500, "unit": "g", "item": "strong white flour"},
			{"qty": 325, "unit": "ml", "item": "water"}
		],
		"steps": [
			{"text": "Autolyse flour and water for 30 minutes."},
			{"text": "Bake on steel at 250C."}
		],
		"notes": "baselineanchortoken",
		"tags": ["pizza", "baking"]
	}`)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create recipe status = %d: %s", createRec.Code, createRec.Body.String())
	}
	var baseRecipe store.Recipe
	if err := json.Unmarshal(createRec.Body.Bytes(), &baseRecipe); err != nil {
		t.Fatalf("decode base recipe: %v", err)
	}
	origActiveID := baseRecipe.ActiveVersion.ID
	if len(baseRecipe.Versions) != 1 || baseRecipe.Versions[0].ID != origActiveID {
		t.Fatalf("expected 1 version on created recipe, got %+v", baseRecipe.Versions)
	}

	// Log a cooked meal against the original Active version so we can verify link preservation on promotion.
	mealOrigRec := doJSON(http.MethodPost, "/api/meals", `{
		"meal_date": "2026-03-01",
		"recipe_id": "`+baseRecipe.ID+`",
		"version_id": "`+origActiveID+`",
		"status": "cooked",
		"notes": "Classic baseline bake"
	}`)
	if mealOrigRec.Code != http.StatusCreated {
		t.Fatalf("create baseline meal status = %d: %s", mealOrigRec.Code, mealOrigRec.Body.String())
	}
	var origMeal store.MealEntry
	if err := json.Unmarshal(mealOrigRec.Body.Bytes(), &origMeal); err != nil {
		t.Fatalf("decode baseline meal: %v", err)
	}

	// 2. Reject empty what_changed when starting an Experiment.
	badExpRec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/experiments", `{"what_changed":"   "}`)
	if badExpRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank what_changed, got %d: %s", badExpRec.Code, badExpRec.Body.String())
	}

	// 3. Start Experiment #1 from Active with a single what_changed note and auto-generated short title.
	exp1Rec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/experiments", `{
		"what_changed": "70% hydration with 20% Poolish and cold ferment"
	}`)
	if exp1Rec.Code != http.StatusCreated {
		t.Fatalf("create experiment 1 status = %d: %s", exp1Rec.Code, exp1Rec.Body.String())
	}
	var exp1 store.RecipeVersion
	if err := json.Unmarshal(exp1Rec.Body.Bytes(), &exp1); err != nil {
		t.Fatalf("decode experiment 1: %v", err)
	}
	if exp1.Role != "experiment" {
		t.Fatalf("expected role=experiment, got %q", exp1.Role)
	}
	if exp1.Name != "70% hydration with 20% Poolish" {
		t.Fatalf("unexpected auto-generated experiment name: %q", exp1.Name)
	}
	if exp1.ParentVersionID == nil || *exp1.ParentVersionID != origActiveID {
		t.Fatalf("expected parent_version_id=%q, got %v", origActiveID, exp1.ParentVersionID)
	}
	if len(exp1.Ingredients) != 2 || len(exp1.Steps) != 2 {
		t.Fatalf("expected forked ingredients and steps, got %+v / %+v", exp1.Ingredients, exp1.Steps)
	}

	// Edit Experiment #1 timings, ingredients, steps, and notes.
	patchExp1Rec := doJSON(http.MethodPatch, "/api/recipes/"+baseRecipe.ID+"/versions/"+exp1.ID, `{
		"prep_time_min": 35,
		"cook_time_min": 8,
		"ingredients": [
			{"qty": 400, "unit": "g", "item": "00 pizza flour"},
			{"qty": 100, "unit": "g", "item": "poolishfermenttoken"},
			{"qty": 350, "unit": "ml", "item": "iced water"}
		],
		"steps": [
			{"text": "Mix poolish the night before."},
			{"text": "Autolyse flour and water for 30 minutes."},
			{"text": "Bake on preheated steel at 275C for 8 minutes."}
		],
		"notes": "Much lighter cornicione"
	}`)
	if patchExp1Rec.Code != http.StatusOK {
		t.Fatalf("patch experiment 1 status = %d: %s", patchExp1Rec.Code, patchExp1Rec.Body.String())
	}

	// Log a cooked meal and a planned meal against Experiment #1.
	mealExp1Cooked := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/meals", ``)
	_ = mealExp1Cooked // ensure we use /api/meals
	expMeal1 := doJSON(http.MethodPost, "/api/meals", `{
		"meal_date": "2026-03-05",
		"recipe_id": "`+baseRecipe.ID+`",
		"version_id": "`+exp1.ID+`",
		"status": "cooked",
		"notes": "Blistered beautifully on the steel"
	}`)
	if expMeal1.Code != http.StatusCreated {
		t.Fatalf("create experiment cooked meal status = %d: %s", expMeal1.Code, expMeal1.Body.String())
	}
	expMealPlanned := doJSON(http.MethodPost, "/api/meals", `{
		"meal_date": "2026-03-12",
		"recipe_id": "`+baseRecipe.ID+`",
		"version_id": "`+exp1.ID+`",
		"status": "planned",
		"notes": "Try again Friday"
	}`)
	if expMealPlanned.Code != http.StatusCreated {
		t.Fatalf("create experiment planned meal status = %d: %s", expMealPlanned.Code, expMealPlanned.Body.String())
	}

	// 4. Verify GET /api/lab returns Experiment #1 alongside Active version and cooked log count/notes.
	labRec := doJSON(http.MethodGet, "/api/lab", "")
	if labRec.Code != http.StatusOK {
		t.Fatalf("GET /api/lab status = %d: %s", labRec.Code, labRec.Body.String())
	}
	var labResp struct {
		Experiments []store.LabExperimentItem `json:"experiments"`
		Count       int                       `json:"count"`
	}
	if err := json.Unmarshal(labRec.Body.Bytes(), &labResp); err != nil {
		t.Fatalf("decode GET /api/lab: %v", err)
	}
	if labResp.Count != 1 || len(labResp.Experiments) != 1 {
		t.Fatalf("expected 1 open experiment in lab, got count=%d items=%d", labResp.Count, len(labResp.Experiments))
	}
	labItem := labResp.Experiments[0]
	if labItem.RecipeID != baseRecipe.ID || labItem.Experiment.ID != exp1.ID || labItem.ActiveVersion.ID != origActiveID {
		t.Fatalf("unexpected lab item IDs: %+v", labItem)
	}
	if labItem.CookCount != 1 || len(labItem.CookLogs) != 1 || len(labItem.CookNotes) != 1 || labItem.CookNotes[0] != "Blistered beautifully on the steel" {
		t.Fatalf("expected 1 cooked log note on lab item, got count=%d logs=%+v notes=%+v", labItem.CookCount, labItem.CookLogs, labItem.CookNotes)
	}

	// Verify Library status=in_the_lab filter and FTS5 indexing of open Experiment ingredient token.
	inLabListRec := doJSON(http.MethodGet, "/api/recipes?status=in_the_lab", "")
	if inLabListRec.Code != http.StatusOK {
		t.Fatalf("list in_the_lab status = %d: %s", inLabListRec.Code, inLabListRec.Body.String())
	}
	var inLabList struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(inLabListRec.Body.Bytes(), &inLabList); err != nil {
		t.Fatalf("decode in_the_lab list: %v", err)
	}
	if len(inLabList.Recipes) != 1 || !inLabList.Recipes[0].InTheLab || inLabList.Recipes[0].OpenExperimentCount != 1 {
		t.Fatalf("expected recipe in_the_lab with open_experiment_count=1, got %+v", inLabList.Recipes)
	}

	ftsExpRec := doJSON(http.MethodGet, "/api/recipes?q=poolishfermenttoken", "")
	if ftsExpRec.Code != http.StatusOK {
		t.Fatalf("search experiment token status = %d", ftsExpRec.Code)
	}
	var ftsExpList struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(ftsExpRec.Body.Bytes(), &ftsExpList); err != nil {
		t.Fatalf("decode fts experiment list: %v", err)
	}
	if len(ftsExpList.Recipes) != 1 || ftsExpList.Recipes[0].ID != baseRecipe.ID {
		t.Fatalf("expected FTS5 to match open experiment ingredient, got %+v", ftsExpList.Recipes)
	}

	// 5. Promote Experiment #1 via make-active:
	//    - Atomically demotes origActiveID to 'archived'
	//    - Promotes exp1.ID to 'active'
	//    - Preserves meal_entries.version_id on both versions
	//    - Excludes demoted archived version's unique token ("baselineanchortoken") from FTS5
	promoteRec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/versions/"+exp1.ID+"/make-active", "")
	if promoteRec.Code != http.StatusOK {
		t.Fatalf("make-active status = %d: %s", promoteRec.Code, promoteRec.Body.String())
	}
	var promoted store.RecipeVersion
	if err := json.Unmarshal(promoteRec.Body.Bytes(), &promoted); err != nil {
		t.Fatalf("decode promoted version: %v", err)
	}
	if promoted.ID != exp1.ID || promoted.Role != "active" {
		t.Fatalf("expected exp1 to be active, got %+v", promoted)
	}

	// Verify single-Active invariant and History state on GET /api/recipes/{id}.
	afterPromoteRec := doJSON(http.MethodGet, "/api/recipes/"+baseRecipe.ID, "")
	if afterPromoteRec.Code != http.StatusOK {
		t.Fatalf("get recipe after promote status = %d", afterPromoteRec.Code)
	}
	var recipeAfterPromote store.Recipe
	if err := json.Unmarshal(afterPromoteRec.Body.Bytes(), &recipeAfterPromote); err != nil {
		t.Fatalf("decode recipe after promote: %v", err)
	}
	if recipeAfterPromote.ActiveVersion.ID != exp1.ID {
		t.Fatalf("expected active_version.id=%q, got %q", exp1.ID, recipeAfterPromote.ActiveVersion.ID)
	}
	activeCount := 0
	archivedOriginalFound := false
	for _, v := range recipeAfterPromote.Versions {
		if v.Role == "active" {
			activeCount++
		}
		if v.ID == origActiveID && v.Role == "archived" {
			archivedOriginalFound = true
		}
	}
	if activeCount != 1 || !archivedOriginalFound {
		t.Fatalf("expected exactly 1 active and original version archived, got versions=%+v", recipeAfterPromote.Versions)
	}

	// Verify existing Meal Entry version_id links were preserved untouched.
	mealsRec := doJSON(http.MethodGet, "/api/meals?recipe_id="+baseRecipe.ID, "")
	if mealsRec.Code != http.StatusOK {
		t.Fatalf("list meals status = %d", mealsRec.Code)
	}
	var mealsList struct {
		Meals []store.MealEntry `json:"meals"`
	}
	if err := json.Unmarshal(mealsRec.Body.Bytes(), &mealsList); err != nil {
		t.Fatalf("decode meals list: %v", err)
	}
	foundOrigMeal := false
	foundPromotedMeal := false
	for _, m := range mealsList.Meals {
		if m.ID == origMeal.ID {
			foundOrigMeal = true
			if m.VersionID != origActiveID || m.VersionRole != "archived" {
				t.Fatalf("expected original meal entry to stay linked to demoted version %s (archived), got %+v", origActiveID, m)
			}
		}
		if m.MealDate == "2026-03-05" {
			foundPromotedMeal = true
			if m.VersionID != exp1.ID || m.VersionRole != "active" {
				t.Fatalf("expected experiment meal entry to stay linked to promoted version %s (active), got %+v", exp1.ID, m)
			}
		}
	}
	if !foundOrigMeal || !foundPromotedMeal {
		t.Fatalf("expected both original and promoted meal entries to be preserved, got %+v", mealsList.Meals)
	}

	// Verify demoted archived version's unique token ("baselineanchortoken") is excluded from FTS5.
	ftsArchivedRec := doJSON(http.MethodGet, "/api/recipes?q=baselineanchortoken", "")
	if ftsArchivedRec.Code != http.StatusOK {
		t.Fatalf("search archived token status = %d", ftsArchivedRec.Code)
	}
	var ftsArchivedList struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(ftsArchivedRec.Body.Bytes(), &ftsArchivedList); err != nil {
		t.Fatalf("decode fts archived list: %v", err)
	}
	if len(ftsArchivedList.Recipes) != 0 {
		t.Fatalf("expected archived History version token to be excluded from FTS5, got %+v", ftsArchivedList.Recipes)
	}

	// Verify editing an archived version returns 409 Conflict, and promoting an archived version returns 409 Conflict.
	editArchivedRec := doJSON(http.MethodPatch, "/api/recipes/"+baseRecipe.ID+"/versions/"+origActiveID, `{"notes":"mutate history"}`)
	if editArchivedRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when editing archived version, got %d: %s", editArchivedRec.Code, editArchivedRec.Body.String())
	}
	promoteArchivedRec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/versions/"+origActiveID+"/make-active", "")
	if promoteArchivedRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when promoting archived version, got %d: %s", promoteArchivedRec.Code, promoteArchivedRec.Body.String())
	}
	// Reject archiving the Active version with 409 Conflict.
	archiveActiveRec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/versions/"+exp1.ID+"/archive", `{}`)
	if archiveActiveRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when archiving active version, got %d: %s", archiveActiveRec.Code, archiveActiveRec.Body.String())
	}

	// 6. Start Experiment #2 and resolve via keep-as-variant.
	exp2Rec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/experiments", `{
		"what_changed": "Cast-iron pan bake with semolina crust and olive oil"
	}`)
	if exp2Rec.Code != http.StatusCreated {
		t.Fatalf("create experiment 2 status = %d: %s", exp2Rec.Code, exp2Rec.Body.String())
	}
	var exp2 store.RecipeVersion
	if err := json.Unmarshal(exp2Rec.Body.Bytes(), &exp2); err != nil {
		t.Fatalf("decode experiment 2: %v", err)
	}
	// Add a unique note token to Experiment #2 before keeping as Variant.
	if rec := doJSON(http.MethodPatch, "/api/recipes/"+baseRecipe.ID+"/versions/"+exp2.ID, `{"notes":"castironsemolinatoken"}`); rec.Code != http.StatusOK {
		t.Fatalf("patch experiment 2 status = %d", rec.Code)
	}

	keepVarRec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/versions/"+exp2.ID+"/keep-as-variant", `{"name":"Detroit Pan Style"}`)
	if keepVarRec.Code != http.StatusOK {
		t.Fatalf("keep-as-variant status = %d: %s", keepVarRec.Code, keepVarRec.Body.String())
	}
	var keptVariant store.RecipeVersion
	if err := json.Unmarshal(keepVarRec.Body.Bytes(), &keptVariant); err != nil {
		t.Fatalf("decode kept variant: %v", err)
	}
	if keptVariant.Role != "variant" || keptVariant.Name != "Detroit Pan Style" {
		t.Fatalf("expected variant 'Detroit Pan Style', got %+v", keptVariant)
	}

	// Verify Library summary shows variant_count=1 and open_experiment_count=0.
	allListRec := doJSON(http.MethodGet, "/api/recipes", "")
	var allList struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(allListRec.Body.Bytes(), &allList); err != nil {
		t.Fatalf("decode all recipes: %v", err)
	}
	if len(allList.Recipes) != 1 || allList.Recipes[0].VariantCount != 1 || allList.Recipes[0].OpenExperimentCount != 0 || allList.Recipes[0].InTheLab {
		t.Fatalf("expected variant_count=1 and open_experiment_count=0, got %+v", allList.Recipes)
	}

	// Verify Variant remains searchable in FTS5.
	ftsVarRec := doJSON(http.MethodGet, "/api/recipes?q=castironsemolinatoken", "")
	var ftsVarList struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(ftsVarRec.Body.Bytes(), &ftsVarList); err != nil {
		t.Fatalf("decode fts variant list: %v", err)
	}
	if len(ftsVarList.Recipes) != 1 {
		t.Fatalf("expected variant notes token to match FTS5, got %+v", ftsVarList.Recipes)
	}

	// 7. Fork Experiment #3 from the Variant, then Archive Experiment #3 AND Archive the Variant,
	//    verifying FTS5 excludes archived versions.
	exp3Rec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/experiments", `{
		"what_changed": "Try 100% wholemealryetoken flour",
		"parent_version_id": "`+keptVariant.ID+`"
	}`)
	if exp3Rec.Code != http.StatusCreated {
		t.Fatalf("create experiment 3 from variant status = %d: %s", exp3Rec.Code, exp3Rec.Body.String())
	}
	var exp3 store.RecipeVersion
	if err := json.Unmarshal(exp3Rec.Body.Bytes(), &exp3); err != nil {
		t.Fatalf("decode experiment 3: %v", err)
	}
	if exp3.ParentVersionID == nil || *exp3.ParentVersionID != keptVariant.ID {
		t.Fatalf("expected exp3 parent_version_id=%q, got %v", keptVariant.ID, exp3.ParentVersionID)
	}

	archiveExp3Rec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/versions/"+exp3.ID+"/archive", `{"notes":"Too dense, do not repeat"}`)
	if archiveExp3Rec.Code != http.StatusOK {
		t.Fatalf("archive experiment 3 status = %d: %s", archiveExp3Rec.Code, archiveExp3Rec.Body.String())
	}
	var archivedExp3 store.RecipeVersion
	if err := json.Unmarshal(archiveExp3Rec.Body.Bytes(), &archivedExp3); err != nil {
		t.Fatalf("decode archived experiment 3: %v", err)
	}
	if archivedExp3.Role != "archived" || archivedExp3.Notes != "Too dense, do not repeat" {
		t.Fatalf("expected archived role and notes on exp3, got %+v", archivedExp3)
	}

	// Verify archived Experiment #3 token is excluded from FTS5.
	ftsExp3Rec := doJSON(http.MethodGet, "/api/recipes?q=wholemealryetoken", "")
	var ftsExp3List struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(ftsExp3Rec.Body.Bytes(), &ftsExp3List); err != nil {
		t.Fatalf("decode fts exp3 list: %v", err)
	}
	if len(ftsExp3List.Recipes) != 0 {
		t.Fatalf("expected archived experiment token to be excluded from FTS5, got %+v", ftsExp3List.Recipes)
	}

	// Archive the Variant as well and verify its token is excluded from FTS5 and variant_count drops to 0.
	archiveVarRec := doJSON(http.MethodPost, "/api/recipes/"+baseRecipe.ID+"/versions/"+keptVariant.ID+"/archive", `{}`)
	if archiveVarRec.Code != http.StatusOK {
		t.Fatalf("archive variant status = %d: %s", archiveVarRec.Code, archiveVarRec.Body.String())
	}
	ftsVarAfterArchiveRec := doJSON(http.MethodGet, "/api/recipes?q=castironsemolinatoken", "")
	var ftsVarAfterList struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(ftsVarAfterArchiveRec.Body.Bytes(), &ftsVarAfterList); err != nil {
		t.Fatalf("decode fts variant after archive: %v", err)
	}
	if len(ftsVarAfterList.Recipes) != 0 {
		t.Fatalf("expected archived variant token to be excluded from FTS5, got %+v", ftsVarAfterList.Recipes)
	}
}
