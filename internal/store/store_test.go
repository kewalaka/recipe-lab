package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/kewalaka/recipe-lab/internal/store"
)

func TestOpenInitializesSchemaIdempotentlyAndEnforcesConstraints(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "recipelab.db")

	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("first Open failed: %v", err)
	}

	ctx := context.Background()
	if err := s.Ping(ctx); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}

	// Verify schema version is recorded.
	var userVersion int
	if err := s.DB().QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVersion); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if userVersion != 1 {
		t.Fatalf("expected user_version 1, got %d", userVersion)
	}

	// Verify busy_timeout is configured on connections.
	var busyTimeout int
	if err := s.DB().QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("read busy_timeout: %v", err)
	}
	if busyTimeout <= 0 {
		t.Fatalf("expected positive busy_timeout, got %d", busyTimeout)
	}

	// Verify foreign keys are enforced: inserting a recipe_version with a missing recipe_id must fail.
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO recipe_versions (
			id, recipe_id, role, ingredients_json, steps_json, created_by, created_at, updated_at
		) VALUES ('v1', 'missing-recipe', 'active', '[]', '[]', 'stu@example.com', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`)
	if err == nil {
		t.Fatal("expected foreign-key violation when inserting recipe_version for missing recipe, got nil")
	}

	// Verify single-Active partial unique index rejects a second active version for the same recipe.
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO recipes (id, title, created_by, created_at, updated_at)
		VALUES ('r1', 'Toast', 'stu@example.com', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`)
	if err != nil {
		t.Fatalf("insert recipe: %v", err)
	}
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO recipe_versions (
			id, recipe_id, role, ingredients_json, steps_json, created_by, created_at, updated_at
		) VALUES ('v1', 'r1', 'active', '[]', '[]', 'stu@example.com', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`)
	if err != nil {
		t.Fatalf("insert first active version: %v", err)
	}
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO recipe_versions (
			id, recipe_id, role, ingredients_json, steps_json, created_by, created_at, updated_at
		) VALUES ('v2', 'r1', 'active', '[]', '[]', 'stu@example.com', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`)
	if err == nil {
		t.Fatal("expected unique index violation for second active version, got nil")
	}

	// Verify meal_entries allows nullable cooked_by for planned meals.
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO meal_entries (
			id, meal_date, recipe_id, version_id, status, cooked_by, created_by, created_at, updated_at
		) VALUES ('m1', '2026-04-01', 'r1', 'v1', 'planned', NULL, 'stu@example.com', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
	`)
	if err != nil {
		t.Fatalf("insert planned meal_entry with NULL cooked_by: %v", err)
	}

	// Close and re-open the same file to verify idempotent startup preserves existing rows.
	if err := s.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	s2, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	defer s2.Close()

	var title string
	if err := s2.DB().QueryRowContext(ctx, "SELECT title FROM recipes WHERE id = 'r1'").Scan(&title); err != nil {
		t.Fatalf("read recipe after reopen: %v", err)
	}
	if title != "Toast" {
		t.Fatalf("expected Toast after reopen, got %q", title)
	}

	// Verify default instance_config row exists.
	var cookbookTitle, tz string
	if err := s2.DB().QueryRowContext(ctx, "SELECT cookbook_title, timezone FROM instance_config WHERE id = 1").Scan(&cookbookTitle, &tz); err != nil {
		t.Fatalf("read instance_config: %v", err)
	}
	if cookbookTitle != "Recipe Lab" || tz != "Pacific/Auckland" {
		t.Fatalf("unexpected instance_config: %q %q", cookbookTitle, tz)
	}
}

func TestSyncHouseholdMembersIsAuthoritativeAndPreservesProfileFields(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "recipelab.db")
	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	if err := s.SyncHouseholdMembers(ctx, []string{" Stu@Example.com ", "pete@example.com", "stu@example.com"}); err != nil {
		t.Fatalf("first SyncHouseholdMembers: %v", err)
	}

	// Customise stu's display_name and wake_lock_default.
	_, err = s.DB().ExecContext(ctx, `
		UPDATE household_members
		SET display_name = 'Stuart', wake_lock_default = 0
		WHERE email = 'stu@example.com'
	`)
	if err != nil {
		t.Fatalf("update stu profile: %v", err)
	}

	// Re-sync: remove pete, keep stu, add alex.
	if err := s.SyncHouseholdMembers(ctx, []string{"stu@example.com", "alex@example.com"}); err != nil {
		t.Fatalf("second SyncHouseholdMembers: %v", err)
	}

	stu, err := s.GetHouseholdMember(ctx, "STU@example.com")
	if err != nil {
		t.Fatalf("GetHouseholdMember(stu): %v", err)
	}
	if stu.Email != "stu@example.com" || stu.DisplayName != "Stuart" || stu.WakeLockDefault {
		t.Fatalf("expected stu profile preserved, got %+v", stu)
	}

	alex, err := s.GetHouseholdMember(ctx, "alex@example.com")
	if err != nil {
		t.Fatalf("GetHouseholdMember(alex): %v", err)
	}
	if alex.Email != "alex@example.com" || alex.DisplayName == "" || !alex.WakeLockDefault {
		t.Fatalf("unexpected alex member: %+v", alex)
	}

	if _, err := s.GetHouseholdMember(ctx, "pete@example.com"); err != store.ErrNotFound {
		t.Fatalf("expected ErrNotFound for removed member pete, got %v", err)
	}
}

func TestCreateGetRecipeAndTransactionalFTSReindexExcludesArchived(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "recipelab.db")
	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	qty := 500.0
	prep := 30
	cook := 25

	created, err := s.CreateRecipe(ctx, store.CreateRecipeInput{
		Title:        "Sourdough Focaccia",
		Description:  "Overnight tray bake",
		Servings:     8,
		ServingsUnit: "slices",
		PrepTimeMin:  &prep,
		CookTimeMin:  &cook,
		Ingredients: []store.Ingredient{
			{Group: "Dough", Qty: &qty, Unit: "g", Item: "strong bread flour", Note: "high protein"},
		},
		Steps: []store.Step{
			{Section: "Mix", Text: "Whisk flour, water, and starter."},
		},
		Notes: "Use flaky sea salt on top.",
		Sources: []store.RecipeSourceInput{
			{Kind: "url", Label: "Kenji Focaccia", URL: "https://example.com/focaccia"},
		},
		CreatedBy: "stu@example.com",
	})
	if err != nil {
		t.Fatalf("CreateRecipe: %v", err)
	}

	if created.IsTried {
		t.Fatal("expected new recipe to start Untried (is_tried=false)")
	}
	if created.ActiveVersion.Role != "active" {
		t.Fatalf("expected active version role 'active', got %q", created.ActiveVersion.Role)
	}
	if len(created.Sources) != 1 || created.Sources[0].Label != "Kenji Focaccia" {
		t.Fatalf("unexpected sources: %+v", created.Sources)
	}

	got, err := s.GetRecipe(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetRecipe: %v", err)
	}
	if got.Title != "Sourdough Focaccia" || len(got.ActiveVersion.Ingredients) != 1 || len(got.ActiveVersion.Steps) != 1 {
		t.Fatalf("unexpected GetRecipe result: %+v", got)
	}

	// Verify recipes_fts was populated transactionally on CreateRecipe.
	var matchID string
	if err := s.DB().QueryRowContext(ctx, `SELECT recipe_id FROM recipes_fts WHERE recipes_fts MATCH 'focaccia'`).Scan(&matchID); err != nil {
		t.Fatalf("expected recipes_fts match for 'focaccia': %v", err)
	}
	if matchID != created.ID {
		t.Fatalf("expected FTS match %q, got %q", created.ID, matchID)
	}

	// Insert an archived version with a unique ingredient and reindex transactionally;
	// archived versions must NOT appear in recipes_fts.
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO recipe_versions (
			id, recipe_id, role, ingredients_json, steps_json, notes, created_by, created_at, updated_at
		) VALUES (
			'archived-v1', ?, 'archived',
			'[{"item":"secretarchivedspice"}]', '[]', 'archivedonlynote',
			'stu@example.com', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'
		)
	`, created.ID)
	if err != nil {
		t.Fatalf("insert archived version: %v", err)
	}

	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if err := s.ReindexRecipeTx(ctx, tx, created.ID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("ReindexRecipeTx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit tx: %v", err)
	}

	var count int
	if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM recipes_fts WHERE recipes_fts MATCH 'secretarchivedspice'`).Scan(&count); err != nil {
		t.Fatalf("query archived ingredient in FTS: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected archived version excluded from recipes_fts, got %d matches", count)
	}

	if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM recipes_fts WHERE recipes_fts MATCH 'flaky'`).Scan(&count); err != nil {
		t.Fatalf("query active note in FTS: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 match for active note after reindex, got %d", count)
	}
}


