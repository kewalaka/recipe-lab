package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kewalaka/recipe-lab/internal/server"
	"github.com/kewalaka/recipe-lab/internal/store"
)

func TestMealsLifecycleSideEffectsTimezoneAndFTSReindex(t *testing.T) {
	s := newTestStore(t, "stu@example.com", "pete@example.com")
	ctx := context.Background()

	// Set Pete's display name to verify cooked_by_name resolution.
	if _, err := s.DB().ExecContext(ctx, `UPDATE household_members SET display_name = 'Pete' WHERE email = 'pete@example.com'`); err != nil {
		t.Fatalf("update pete display_name: %v", err)
	}

	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	createRecipe := func(payload string) store.Recipe {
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

	rFocaccia := createRecipe(`{"title":"Rosemary Focaccia","tags":["baking"]}`)
	rTacos := createRecipe(`{"title":"Fish Tacos","tags":["mexican"]}`)

	// Pin both recipes to Cook Next via PATCH /api/recipes/{id}.
	for _, id := range []string{rFocaccia.ID, rTacos.ID} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/recipes/"+id, bytes.NewBufferString(`{"in_cook_next":true}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("pin to cook next failed (%d): %s", rec.Code, rec.Body.String())
		}
		var updated store.Recipe
		if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
			t.Fatalf("decode updated recipe: %v", err)
		}
		if !updated.InCookNext {
			t.Fatalf("expected in_cook_next=true for %s", id)
		}
	}

	// 1. Validation checks on POST /api/meals.
	badDateRec := httptest.NewRecorder()
	srv.ServeHTTP(badDateRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "29-11-2026",
		"recipe_id": "`+rFocaccia.ID+`",
		"status": "planned"
	}`)))
	if badDateRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid meal_date, got %d: %s", badDateRec.Code, badDateRec.Body.String())
	}

	badStatusRec := httptest.NewRecorder()
	srv.ServeHTTP(badStatusRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2026-11-29",
		"recipe_id": "`+rFocaccia.ID+`",
		"status": "burnt"
	}`)))
	if badStatusRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d: %s", badStatusRec.Code, badStatusRec.Body.String())
	}

	missingRecipeRec := httptest.NewRecorder()
	srv.ServeHTTP(missingRecipeRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2026-11-29",
		"recipe_id": "non-existent",
		"status": "planned"
	}`)))
	if missingRecipeRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing recipe, got %d: %s", missingRecipeRec.Code, missingRecipeRec.Body.String())
	}

	// 2. Plan two Meal Entries on the same date: cooked_by is NULL, is_tried stays false, in_cook_next stays true.
	planFocacciaRec := httptest.NewRecorder()
	srv.ServeHTTP(planFocacciaRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2099-05-10",
		"recipe_id": "`+rFocaccia.ID+`",
		"status": "planned",
		"notes": "Make dough in the morning"
	}`)))
	if planFocacciaRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating planned meal, got %d: %s", planFocacciaRec.Code, planFocacciaRec.Body.String())
	}
	var plannedFocaccia store.MealEntry
	if err := json.Unmarshal(planFocacciaRec.Body.Bytes(), &plannedFocaccia); err != nil {
		t.Fatalf("decode planned meal: %v", err)
	}
	if plannedFocaccia.CookedBy != nil {
		t.Fatalf("expected nil cooked_by on planned meal, got %v", *plannedFocaccia.CookedBy)
	}
	if plannedFocaccia.VersionID != rFocaccia.ActiveVersion.ID {
		t.Fatalf("expected version_id to default to active version %q, got %q", rFocaccia.ActiveVersion.ID, plannedFocaccia.VersionID)
	}
	if plannedFocaccia.RecipeTitle != "Rosemary Focaccia" {
		t.Fatalf("expected recipe_title 'Rosemary Focaccia', got %q", plannedFocaccia.RecipeTitle)
	}

	// Multiple Meal Entries on the same date are allowed.
	planTacosSameDateRec := httptest.NewRecorder()
	srv.ServeHTTP(planTacosSameDateRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2099-05-10",
		"recipe_id": "`+rTacos.ID+`",
		"status": "planned"
	}`)))
	if planTacosSameDateRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for second meal on same date, got %d: %s", planTacosSameDateRec.Code, planTacosSameDateRec.Body.String())
	}
	var plannedTacos store.MealEntry
	if err := json.Unmarshal(planTacosSameDateRec.Body.Bytes(), &plannedTacos); err != nil {
		t.Fatalf("decode second planned meal: %v", err)
	}

	// Verify planning did NOT mark Focaccia as tried or clear Cook Next.
	focacciaBeforeCook, err := s.GetRecipe(ctx, rFocaccia.ID)
	if err != nil {
		t.Fatalf("GetRecipe: %v", err)
	}
	if focacciaBeforeCook.IsTried || !focacciaBeforeCook.InCookNext {
		t.Fatalf("expected planned recipe to remain is_tried=false and in_cook_next=true, got tried=%v cook_next=%v",
			focacciaBeforeCook.IsTried, focacciaBeforeCook.InCookNext)
	}

	// 3. Transition planned -> cooked via PATCH /api/meals/{id}:
	// atomically sets is_tried = 1, clears in_cook_next = 0, defaults cooked_by to signed-in user, and reindexes cook_notes in FTS5.
	patchCookedRec := httptest.NewRecorder()
	srv.ServeHTTP(patchCookedRec, httptest.NewRequest(http.MethodPatch, "/api/meals/"+plannedFocaccia.ID, bytes.NewBufferString(`{
		"status": "cooked",
		"notes": "Super crispy crust with extra maldonflakysalt"
	}`)))
	if patchCookedRec.Code != http.StatusOK {
		t.Fatalf("expected 200 patching meal to cooked, got %d: %s", patchCookedRec.Code, patchCookedRec.Body.String())
	}
	var cookedFocaccia store.MealEntry
	if err := json.Unmarshal(patchCookedRec.Body.Bytes(), &cookedFocaccia); err != nil {
		t.Fatalf("decode patched meal: %v", err)
	}
	if cookedFocaccia.Status != "cooked" {
		t.Fatalf("expected status cooked, got %q", cookedFocaccia.Status)
	}
	if cookedFocaccia.CookedBy == nil || *cookedFocaccia.CookedBy != "stu@example.com" {
		t.Fatalf("expected cooked_by defaulted to stu@example.com, got %v", cookedFocaccia.CookedBy)
	}
	if cookedFocaccia.CookedByName != "Stu" {
		t.Fatalf("expected cooked_by_name 'Stu', got %q", cookedFocaccia.CookedByName)
	}

	focacciaAfterCook, err := s.GetRecipe(ctx, rFocaccia.ID)
	if err != nil {
		t.Fatalf("GetRecipe after cook: %v", err)
	}
	if !focacciaAfterCook.IsTried || focacciaAfterCook.InCookNext {
		t.Fatalf("expected cooked transition to set is_tried=true and in_cook_next=false, got tried=%v cook_next=%v",
			focacciaAfterCook.IsTried, focacciaAfterCook.InCookNext)
	}

	// Verify FTS5 reindexed the updated cook_notes.
	ftsRec := httptest.NewRecorder()
	srv.ServeHTTP(ftsRec, httptest.NewRequest(http.MethodGet, "/api/recipes?q=maldonflakysalt", nil))
	if ftsRec.Code != http.StatusOK {
		t.Fatalf("FTS search failed: %d", ftsRec.Code)
	}
	var ftsResp struct {
		Recipes []store.RecipeSummary `json:"recipes"`
	}
	if err := json.Unmarshal(ftsRec.Body.Bytes(), &ftsResp); err != nil {
		t.Fatalf("decode FTS response: %v", err)
	}
	if len(ftsResp.Recipes) != 1 || ftsResp.Recipes[0].ID != rFocaccia.ID {
		t.Fatalf("expected FTS match on updated cook_notes for Focaccia, got %+v", ftsResp.Recipes)
	}

	// 4. Directly creating a cooked Meal Entry with explicit cooked_by also sets is_tried=1, clears in_cook_next=0, and reindexes FTS.
	directCookRec := httptest.NewRecorder()
	srv.ServeHTTP(directCookRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2026-03-15",
		"recipe_id": "`+rTacos.ID+`",
		"status": "cooked",
		"notes": "Added pickledhabanero salsa",
		"cooked_by": "pete@example.com"
	}`)))
	if directCookRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating direct cooked meal, got %d: %s", directCookRec.Code, directCookRec.Body.String())
	}
	var cookedTacos store.MealEntry
	if err := json.Unmarshal(directCookRec.Body.Bytes(), &cookedTacos); err != nil {
		t.Fatalf("decode direct cooked meal: %v", err)
	}
	if cookedTacos.CookedBy == nil || *cookedTacos.CookedBy != "pete@example.com" || cookedTacos.CookedByName != "Pete" {
		t.Fatalf("expected cooked_by pete@example.com ('Pete'), got %+v", cookedTacos)
	}

	tacosAfterCook, err := s.GetRecipe(ctx, rTacos.ID)
	if err != nil {
		t.Fatalf("GetRecipe tacos after cook: %v", err)
	}
	if !tacosAfterCook.IsTried || tacosAfterCook.InCookNext {
		t.Fatalf("expected direct cooked creation to set is_tried=true and in_cook_next=false, got tried=%v cook_next=%v",
			tacosAfterCook.IsTried, tacosAfterCook.InCookNext)
	}

	// 4b. Re-pinning a recipe to Cook Next and then editing an already-cooked Meal Entry's notes
	// must NOT clear in_cook_next again or overwrite cooked_by, while still reindexing FTS5.
	repinRec := httptest.NewRecorder()
	srv.ServeHTTP(repinRec, httptest.NewRequest(http.MethodPatch, "/api/recipes/"+rTacos.ID, bytes.NewBufferString(`{"in_cook_next":true}`)))
	if repinRec.Code != http.StatusOK {
		t.Fatalf("re-pin tacos failed (%d): %s", repinRec.Code, repinRec.Body.String())
	}

	editCookedNotesRec := httptest.NewRecorder()
	srv.ServeHTTP(editCookedNotesRec, httptest.NewRequest(http.MethodPatch, "/api/meals/"+cookedTacos.ID, bytes.NewBufferString(`{
		"notes": "Added pickledhabanero and charredpineapple salsa"
	}`)))
	if editCookedNotesRec.Code != http.StatusOK {
		t.Fatalf("expected 200 editing already-cooked meal notes, got %d: %s", editCookedNotesRec.Code, editCookedNotesRec.Body.String())
	}
	var editedTacosMeal store.MealEntry
	if err := json.Unmarshal(editCookedNotesRec.Body.Bytes(), &editedTacosMeal); err != nil {
		t.Fatalf("decode edited tacos meal: %v", err)
	}
	if editedTacosMeal.CookedBy == nil || *editedTacosMeal.CookedBy != "pete@example.com" {
		t.Fatalf("expected cooked_by to remain pete@example.com after notes edit, got %v", editedTacosMeal.CookedBy)
	}
	tacosAfterNoteEdit, err := s.GetRecipe(ctx, rTacos.ID)
	if err != nil {
		t.Fatalf("GetRecipe tacos after note edit: %v", err)
	}
	if !tacosAfterNoteEdit.InCookNext {
		t.Fatalf("expected in_cook_next to stay true when editing an already-cooked meal entry")
	}

	// 4c. Explicit "cooked_by": null on PATCH clears cooked_by to NULL, and a subsequent notes-only PATCH preserves NULL.
	clearCookedByRec := httptest.NewRecorder()
	srv.ServeHTTP(clearCookedByRec, httptest.NewRequest(http.MethodPatch, "/api/meals/"+cookedTacos.ID, bytes.NewBufferString(`{
		"cooked_by": null
	}`)))
	if clearCookedByRec.Code != http.StatusOK {
		t.Fatalf("expected 200 clearing cooked_by with null, got %d: %s", clearCookedByRec.Code, clearCookedByRec.Body.String())
	}
	var clearedTacosMeal store.MealEntry
	if err := json.Unmarshal(clearCookedByRec.Body.Bytes(), &clearedTacosMeal); err != nil {
		t.Fatalf("decode cleared tacos meal: %v", err)
	}
	if clearedTacosMeal.CookedBy != nil {
		t.Fatalf("expected cooked_by to be nil after PATCH {\"cooked_by\": null}, got %v", *clearedTacosMeal.CookedBy)
	}

	notesAfterClearRec := httptest.NewRecorder()
	srv.ServeHTTP(notesAfterClearRec, httptest.NewRequest(http.MethodPatch, "/api/meals/"+cookedTacos.ID, bytes.NewBufferString(`{
		"notes": "Still unknown cook with charredpineapple"
	}`)))
	if notesAfterClearRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on notes PATCH after clearing cooked_by, got %d", notesAfterClearRec.Code)
	}
	var afterNotesTacosMeal store.MealEntry
	if err := json.Unmarshal(notesAfterClearRec.Body.Bytes(), &afterNotesTacosMeal); err != nil {
		t.Fatalf("decode meal after notes patch: %v", err)
	}
	if afterNotesTacosMeal.CookedBy != nil {
		t.Fatalf("expected cooked_by to remain nil on notes-only PATCH of already-cooked entry, got %v", *afterNotesTacosMeal.CookedBy)
	}

	// Also verify POST with explicit "cooked_by": null on a cooked entry preserves NULL rather than defaulting to current user.
	explicitNullPostRec := httptest.NewRecorder()
	srv.ServeHTTP(explicitNullPostRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2026-03-10",
		"recipe_id": "`+rTacos.ID+`",
		"status": "cooked",
		"cooked_by": null
	}`)))
	if explicitNullPostRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on POST with explicit null cooked_by, got %d: %s", explicitNullPostRec.Code, explicitNullPostRec.Body.String())
	}
	var explicitNullMeal store.MealEntry
	if err := json.Unmarshal(explicitNullPostRec.Body.Bytes(), &explicitNullMeal); err != nil {
		t.Fatalf("decode explicit null meal: %v", err)
	}
	if explicitNullMeal.CookedBy != nil {
		t.Fatalf("expected POST with explicit cooked_by:null to preserve nil, got %v", *explicitNullMeal.CookedBy)
	}
	// Clean up explicitNullMeal so step 5's history count remains 2.
	delNullRec := httptest.NewRecorder()
	srv.ServeHTTP(delNullRec, httptest.NewRequest(http.MethodDelete, "/api/meals/"+explicitNullMeal.ID, nil))
	if delNullRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting explicitNullMeal, got %d", delNullRec.Code)
	}

	// 5. Mark the second planned entry as skipped; History (status=cooked) must exclude skipped entries.
	skipRec := httptest.NewRecorder()
	srv.ServeHTTP(skipRec, httptest.NewRequest(http.MethodPatch, "/api/meals/"+plannedTacos.ID, bytes.NewBufferString(`{"status":"skipped"}`)))
	if skipRec.Code != http.StatusOK {
		t.Fatalf("expected 200 marking meal skipped, got %d", skipRec.Code)
	}

	historyRec := httptest.NewRecorder()
	srv.ServeHTTP(historyRec, httptest.NewRequest(http.MethodGet, "/api/meals?status=cooked", nil))
	if historyRec.Code != http.StatusOK {
		t.Fatalf("expected 200 listing cooked history, got %d: %s", historyRec.Code, historyRec.Body.String())
	}
	var historyResp struct {
		Meals []store.MealEntry `json:"meals"`
	}
	if err := json.Unmarshal(historyRec.Body.Bytes(), &historyResp); err != nil {
		t.Fatalf("decode history response: %v", err)
	}
	if len(historyResp.Meals) != 2 {
		t.Fatalf("expected 2 cooked meals in history (excluding skipped), got %d: %+v", len(historyResp.Meals), historyResp.Meals)
	}
	// Ordered newest-first by meal_date DESC.
	if historyResp.Meals[0].ID != cookedFocaccia.ID || historyResp.Meals[1].ID != cookedTacos.ID {
		t.Fatalf("expected history ordered newest-first [%s, %s], got [%s, %s]",
			cookedFocaccia.ID, cookedTacos.ID, historyResp.Meals[0].ID, historyResp.Meals[1].ID)
	}

	// 6. DELETE /api/meals/{id} removes the entry and reindexes FTS5 so deleted cook_notes no longer match.
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/api/meals/"+cookedFocaccia.ID, nil))
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting meal entry, got %d: %s", delRec.Code, delRec.Body.String())
	}

	ftsAfterDelRec := httptest.NewRecorder()
	srv.ServeHTTP(ftsAfterDelRec, httptest.NewRequest(http.MethodGet, "/api/recipes?q=maldonflakysalt", nil))
	if err := json.Unmarshal(ftsAfterDelRec.Body.Bytes(), &ftsResp); err != nil {
		t.Fatalf("decode FTS after delete: %v", err)
	}
	if len(ftsResp.Recipes) != 0 {
		t.Fatalf("expected 0 FTS matches for deleted cook_notes, got %+v", ftsResp.Recipes)
	}
}

func TestUpcomingPlannedUsesInstanceConfigTimezoneCutoffAndAscendingOrder(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	ctx := context.Background()

	// Fix reference UTC instant to 2026-06-10T10:30:00Z:
	// - In Pacific/Auckland (UTC+12), local date is 2026-06-10 22:30 ("today" = 2026-06-10).
	// - In Pacific/Midway (UTC-11), local date is 2026-06-09 23:30 ("today" = 2026-06-09).
	fixedUTC := time.Date(2026, 6, 10, 10, 30, 0, 0, time.UTC)
	s.SetNowFunc(func() time.Time { return fixedUTC })

	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{"title":"Laksa"}`)))
	var laksa store.Recipe
	_ = json.Unmarshal(rec.Body.Bytes(), &laksa)

	for _, d := range []string{"2026-06-12", "2026-06-09", "2026-06-10"} {
		mRec := httptest.NewRecorder()
		srv.ServeHTTP(mRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
			"meal_date": "`+d+`",
			"recipe_id": "`+laksa.ID+`",
			"status": "planned"
		}`)))
		if mRec.Code != http.StatusCreated {
			t.Fatalf("create meal for %s failed: %d", d, mRec.Code)
		}
	}

	getUpcomingDates := func() (string, []string) {
		t.Helper()
		uRec := httptest.NewRecorder()
		srv.ServeHTTP(uRec, httptest.NewRequest(http.MethodGet, "/api/meals?upcoming=1", nil))
		if uRec.Code != http.StatusOK {
			t.Fatalf("GET /api/meals?upcoming=1 failed (%d): %s", uRec.Code, uRec.Body.String())
		}
		var resp struct {
			Today string            `json:"today"`
			Meals []store.MealEntry `json:"meals"`
		}
		if err := json.Unmarshal(uRec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode upcoming meals: %v", err)
		}
		dates := make([]string, len(resp.Meals))
		for i, m := range resp.Meals {
			dates[i] = m.MealDate
		}
		return resp.Today, dates
	}

	// Default instance_config.timezone is Pacific/Auckland -> today is 2026-06-10, ordered ascending.
	todayNZ, datesNZ := getUpcomingDates()
	if todayNZ != "2026-06-10" {
		t.Fatalf("expected Pacific/Auckland today 2026-06-10, got %q", todayNZ)
	}
	if len(datesNZ) != 2 || datesNZ[0] != "2026-06-10" || datesNZ[1] != "2026-06-12" {
		t.Fatalf("expected upcoming dates [2026-06-10, 2026-06-12] in Pacific/Auckland, got %v", datesNZ)
	}

	// Switch instance_config.timezone to Pacific/Midway (UTC-11) -> today is 2026-06-09, so 2026-06-09 is now included!
	if _, err := s.DB().ExecContext(ctx, `UPDATE instance_config SET timezone = 'Pacific/Midway' WHERE id = 1`); err != nil {
		t.Fatalf("update timezone: %v", err)
	}
	todayMidway, datesMidway := getUpcomingDates()
	if todayMidway != "2026-06-09" {
		t.Fatalf("expected Pacific/Midway today 2026-06-09, got %q", todayMidway)
	}
	if len(datesMidway) != 3 || datesMidway[0] != "2026-06-09" || datesMidway[1] != "2026-06-10" || datesMidway[2] != "2026-06-12" {
		t.Fatalf("expected upcoming dates [2026-06-09, 2026-06-10, 2026-06-12] in Pacific/Midway, got %v", datesMidway)
	}
}

func TestIdeasExcludesRetiredUpcomingPlannedAndCookNextAndSupportsScopes(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	fixedUTC := time.Date(2026, 6, 10, 1, 0, 0, 0, time.UTC) // 2026-06-10 in Pacific/Auckland
	s.SetNowFunc(func() time.Time { return fixedUTC })

	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	create := func(title string, tried, fav, retired, cookNext bool) store.Recipe {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{"title":"`+title+`"}`)))
		var r store.Recipe
		_ = json.Unmarshal(rec.Body.Bytes(), &r)

		patchBody, _ := json.Marshal(map[string]bool{
			"is_tried":     tried,
			"is_favourite": fav,
			"is_retired":   retired,
			"in_cook_next": cookNext,
		})
		pRec := httptest.NewRecorder()
		srv.ServeHTTP(pRec, httptest.NewRequest(http.MethodPatch, "/api/recipes/"+r.ID, bytes.NewBuffer(patchBody)))
		if pRec.Code != http.StatusOK {
			t.Fatalf("patch recipe %s failed: %d", title, pRec.Code)
		}
		_ = json.Unmarshal(pRec.Body.Bytes(), &r)
		return r
	}

	_ = create("Untried Pierogi", false, false, false, false)
	_ = create("Favourite Risotto", true, true, false, false)
	rPastPlannedEligible := create("Past Planned Gnocchi", false, true, false, false)
	rExcludedCookNext := create("Cook Next Ramen", false, true, false, true)
	rExcludedUpcoming := create("Upcoming Paella", false, true, false, false)
	rExcludedRetired := create("Retired Stew", false, true, true, false)

	// Plan rExcludedUpcoming for today (2026-06-10) -> must be excluded.
	srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2026-06-10",
		"recipe_id": "`+rExcludedUpcoming.ID+`",
		"status": "planned"
	}`)))
	// Plan rPastPlannedEligible in the past (2026-06-01) -> NOT upcoming, so must remain eligible.
	srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2026-06-01",
		"recipe_id": "`+rPastPlannedEligible.ID+`",
		"status": "planned"
	}`)))

	getIdeas := func(query string) []store.RecipeSummary {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ideas"+query, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/ideas%s failed (%d): %s", query, rec.Code, rec.Body.String())
		}
		var resp struct {
			Ideas []store.RecipeSummary `json:"ideas"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode ideas: %v", err)
		}
		return resp.Ideas
	}

	// scope=all returns the 3 eligible recipes and none of the excluded ones.
	allIdeas := getIdeas("?scope=all")
	if len(allIdeas) != 3 {
		t.Fatalf("expected 3 eligible ideas for scope=all, got %d: %+v", len(allIdeas), allIdeas)
	}
	for _, idea := range allIdeas {
		if idea.ID == rExcludedCookNext.ID || idea.ID == rExcludedUpcoming.ID || idea.ID == rExcludedRetired.ID {
			t.Fatalf("excluded recipe %q appeared in GET /api/ideas: %+v", idea.Title, allIdeas)
		}
	}

	// scope=untried returns only untried eligible recipes (Untried Pierogi + Past Planned Gnocchi).
	untriedIdeas := getIdeas("?scope=untried")
	if len(untriedIdeas) != 2 {
		t.Fatalf("expected 2 untried ideas, got %d: %+v", len(untriedIdeas), untriedIdeas)
	}
	for _, idea := range untriedIdeas {
		if idea.IsTried {
			t.Fatalf("expected only untried recipes in scope=untried, got %q", idea.Title)
		}
	}

	// scope=favourites returns only favourite eligible recipes (Favourite Risotto + Past Planned Gnocchi).
	favIdeas := getIdeas("?scope=favourites")
	if len(favIdeas) != 2 {
		t.Fatalf("expected 2 favourite ideas, got %d: %+v", len(favIdeas), favIdeas)
	}
	for _, idea := range favIdeas {
		if !idea.IsFavourite {
			t.Fatalf("expected only favourite recipes in scope=favourites, got %q", idea.Title)
		}
	}

	// Add 2 more eligible recipes and verify GET /api/ideas caps results at 3.
	_ = create("Extra Dish 1", false, false, false, false)
	_ = create("Extra Dish 2", false, false, false, false)
	cappedIdeas := getIdeas("")
	if len(cappedIdeas) != 3 {
		t.Fatalf("expected GET /api/ideas to cap at 3 recipes, got %d", len(cappedIdeas))
	}

	// Invalid scope returns 400.
	badScope := httptest.NewRecorder()
	srv.ServeHTTP(badScope, httptest.NewRequest(http.MethodGet, "/api/ideas?scope=invalid", nil))
	if badScope.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid ideas scope, got %d", badScope.Code)
	}
}

func TestCookedByDisplayNameResolutionAndRecipeVersionsInGetRecipe(t *testing.T) {
	s := newTestStore(t, "stu@example.com", "pete@example.com")
	ctx := context.Background()

	if _, err := s.DB().ExecContext(ctx, `UPDATE household_members SET display_name = 'Pete' WHERE email = 'pete@example.com'`); err != nil {
		t.Fatalf("update pete display_name: %v", err)
	}

	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{"title":"Dan Dan Noodles","servings":4}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create recipe failed (%d): %s", rec.Code, rec.Body.String())
	}
	var created store.Recipe
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created recipe: %v", err)
	}

	// Insert a variant Recipe Version and verify GET /api/recipes/{id} returns both active and variant in versions[].
	if _, err := s.DB().ExecContext(ctx, `
		INSERT INTO recipe_versions (
			id, recipe_id, role, name, servings, servings_unit,
			ingredients_json, steps_json, notes, what_changed,
			parent_version_id, created_by, created_at, updated_at
		) VALUES (
			'var-spicy-1', ?, 'variant', 'Extra Mala', 2, 'bowls',
			'[{"qty":2,"unit":"tbsp","item":"chili oil"}]',
			'[{"text":"Toss noodles with chili oil."}]',
			'Double Sichuan peppercorn', 'Added extra mala oil',
			?, 'stu@example.com', '2026-03-01T00:00:00Z', '2026-03-01T00:00:00Z'
		)
	`, created.ID, created.ActiveVersion.ID); err != nil {
		t.Fatalf("insert variant version: %v", err)
	}

	getRec := httptest.NewRecorder()
	srv.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/recipes/"+created.ID, nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/recipes/%s failed (%d): %s", created.ID, getRec.Code, getRec.Body.String())
	}
	var loaded store.Recipe
	if err := json.Unmarshal(getRec.Body.Bytes(), &loaded); err != nil {
		t.Fatalf("decode loaded recipe: %v", err)
	}
	if len(loaded.Versions) != 2 {
		t.Fatalf("expected 2 versions in GET /api/recipes/{id}, got %d: %+v", len(loaded.Versions), loaded.Versions)
	}
	if loaded.Versions[0].ID != created.ActiveVersion.ID || loaded.Versions[1].ID != "var-spicy-1" {
		t.Fatalf("expected [active, variant] versions order, got [%s, %s]", loaded.Versions[0].ID, loaded.Versions[1].ID)
	}

	// Verify POST /api/meals with display_name ("Pete") resolves cooked_by to pete@example.com.
	cookByDisplayRec := httptest.NewRecorder()
	srv.ServeHTTP(cookByDisplayRec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
		"meal_date": "2026-03-20",
		"recipe_id": "`+created.ID+`",
		"version_id": "var-spicy-1",
		"status": "cooked",
		"cooked_by": "Pete"
	}`)))
	if cookByDisplayRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 logging cook by display_name, got %d: %s", cookByDisplayRec.Code, cookByDisplayRec.Body.String())
	}
	var mealByDisplay store.MealEntry
	if err := json.Unmarshal(cookByDisplayRec.Body.Bytes(), &mealByDisplay); err != nil {
		t.Fatalf("decode meal by display: %v", err)
	}
	if mealByDisplay.CookedBy == nil || *mealByDisplay.CookedBy != "pete@example.com" || mealByDisplay.CookedByName != "Pete" {
		t.Fatalf("expected cooked_by resolved to pete@example.com ('Pete'), got %+v", mealByDisplay)
	}
	if mealByDisplay.VersionID != "var-spicy-1" {
		t.Fatalf("expected version_id 'var-spicy-1', got %q", mealByDisplay.VersionID)
	}

	// Verify custom cook string (e.g., "Stu & Pete") preserves casing in both cooked_by and cooked_by_name.
	patchCustomCookRec := httptest.NewRecorder()
	srv.ServeHTTP(patchCustomCookRec, httptest.NewRequest(http.MethodPatch, "/api/meals/"+mealByDisplay.ID, bytes.NewBufferString(`{
		"cooked_by": "Stu & Pete"
	}`)))
	if patchCustomCookRec.Code != http.StatusOK {
		t.Fatalf("expected 200 patching custom cooked_by, got %d: %s", patchCustomCookRec.Code, patchCustomCookRec.Body.String())
	}
	var customCookMeal store.MealEntry
	if err := json.Unmarshal(patchCustomCookRec.Body.Bytes(), &customCookMeal); err != nil {
		t.Fatalf("decode custom cook meal: %v", err)
	}
	if customCookMeal.CookedBy == nil || *customCookMeal.CookedBy != "Stu & Pete" || customCookMeal.CookedByName != "Stu & Pete" {
		t.Fatalf("expected custom cooked_by 'Stu & Pete' preserved, got %+v", customCookMeal)
	}

	// Verify lowercase/multibyte custom names ("de Silva", "Élodie") are returned verbatim without defaultDisplayName corruption.
	for _, customName := range []string{"de Silva", "Élodie"} {
		patchNameRec := httptest.NewRecorder()
		srv.ServeHTTP(patchNameRec, httptest.NewRequest(http.MethodPatch, "/api/meals/"+mealByDisplay.ID, bytes.NewBufferString(`{
			"cooked_by": "`+customName+`"
		}`)))
		if patchNameRec.Code != http.StatusOK {
			t.Fatalf("expected 200 patching custom cooked_by %q, got %d: %s", customName, patchNameRec.Code, patchNameRec.Body.String())
		}
		var namedMeal store.MealEntry
		if err := json.Unmarshal(patchNameRec.Body.Bytes(), &namedMeal); err != nil {
			t.Fatalf("decode named meal: %v", err)
		}
		if namedMeal.CookedBy == nil || *namedMeal.CookedBy != customName || namedMeal.CookedByName != customName {
			t.Fatalf("expected custom cooked_by %q preserved verbatim, got cooked_by=%v cooked_by_name=%q",
				customName, namedMeal.CookedBy, namedMeal.CookedByName)
		}
	}

	// Verify duplicate display_name across members does not arbitrarily resolve to the wrong member's email.
	if _, err := s.DB().ExecContext(ctx, `UPDATE household_members SET display_name = 'Alex' WHERE email IN ('stu@example.com', 'pete@example.com')`); err != nil {
		t.Fatalf("update duplicate display_name: %v", err)
	}
	dupRec := httptest.NewRecorder()
	srv.ServeHTTP(dupRec, httptest.NewRequest(http.MethodPatch, "/api/meals/"+mealByDisplay.ID, bytes.NewBufferString(`{
		"cooked_by": "Alex"
	}`)))
	if dupRec.Code != http.StatusOK {
		t.Fatalf("expected 200 patching ambiguous display_name, got %d: %s", dupRec.Code, dupRec.Body.String())
	}
	var dupMeal store.MealEntry
	if err := json.Unmarshal(dupRec.Body.Bytes(), &dupMeal); err != nil {
		t.Fatalf("decode dupMeal: %v", err)
	}
	if dupMeal.CookedBy == nil || *dupMeal.CookedBy != "Alex" || dupMeal.CookedByName != "Alex" {
		t.Fatalf("expected ambiguous display_name 'Alex' to stay 'Alex' instead of guessing a member email, got %+v", dupMeal)
	}
}

func TestLibraryCookedRecencySorts(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	srv, err := server.New(s, server.Config{
		AppEnv:       "dev",
		DevUserEmail: "stu@example.com",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	create := func(title string) store.Recipe {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/recipes", bytes.NewBufferString(`{"title":"`+title+`"}`)))
		var r store.Recipe
		_ = json.Unmarshal(rec.Body.Bytes(), &r)
		return r
	}

	logMeal := func(recipeID, date, status string) {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/meals", bytes.NewBufferString(`{
			"meal_date": "`+date+`",
			"recipe_id": "`+recipeID+`",
			"status": "`+status+`"
		}`)))
		if rec.Code != http.StatusCreated {
			t.Fatalf("log meal failed (%d): %s", rec.Code, rec.Body.String())
		}
	}

	rNewest := create("Pad Thai")
	rMiddle := create("Beef Rendang")
	rOldest := create("Roast Chicken")
	rNeverB := create("Banana Bread")
	rNeverA := create("Apple Crumble")

	// Log cooked dates; also log a later planned/skipped entry on Roast Chicken to verify only status='cooked' counts.
	logMeal(rOldest.ID, "2026-01-10", "cooked")
	logMeal(rOldest.ID, "2026-05-01", "planned")
	logMeal(rOldest.ID, "2026-05-02", "skipped")
	logMeal(rMiddle.ID, "2026-02-15", "cooked")
	logMeal(rNewest.ID, "2026-01-01", "cooked")
	logMeal(rNewest.ID, "2026-03-20", "cooked")

	listTitles := func(sortParam string) []string {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/recipes?sort="+sortParam, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/recipes?sort=%s failed (%d): %s", sortParam, rec.Code, rec.Body.String())
		}
		var resp struct {
			Recipes []store.RecipeSummary `json:"recipes"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		titles := make([]string, len(resp.Recipes))
		for i, r := range resp.Recipes {
			titles[i] = r.Title
		}
		return titles
	}

	// recently_cooked: most recently cooked first, never-cooked last (broken A-Z).
	gotRecent := listTitles("recently_cooked")
	wantRecent := []string{
		"Pad Thai",
		"Beef Rendang",
		"Roast Chicken",
		"Apple Crumble",
		"Banana Bread",
	}
	if len(gotRecent) != len(wantRecent) {
		t.Fatalf("recently_cooked length mismatch: want %v, got %v", wantRecent, gotRecent)
	}
	for i := range wantRecent {
		if gotRecent[i] != wantRecent[i] {
			t.Fatalf("recently_cooked mismatch at %d: want %v, got %v", i, wantRecent, gotRecent)
		}
	}

	// least_recently_cooked: never-cooked first (broken A-Z), then oldest cooked first.
	gotLeast := listTitles("least_recently_cooked")
	wantLeast := []string{
		"Apple Crumble",
		"Banana Bread",
		"Roast Chicken",
		"Beef Rendang",
		"Pad Thai",
	}
	if len(gotLeast) != len(wantLeast) {
		t.Fatalf("least_recently_cooked length mismatch: want %v, got %v", wantLeast, gotLeast)
	}
	for i := range wantLeast {
		if gotLeast[i] != wantLeast[i] {
			t.Fatalf("least_recently_cooked mismatch at %d: want %v, got %v", i, wantLeast, gotLeast)
		}
	}

	_ = rNeverA
	_ = rNeverB
}
