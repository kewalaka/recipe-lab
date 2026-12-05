package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
)

type OptionalString struct {
	Set   bool
	Value *string
}

func (o *OptionalString) UnmarshalJSON(data []byte) error {
	o.Set = true
	if strings.TrimSpace(string(data)) == "null" {
		o.Value = nil
		return nil
	}
	var v string
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

type MealEntry struct {
	ID            string  `json:"id"`
	MealDate      string  `json:"meal_date"`
	RecipeID      string  `json:"recipe_id"`
	RecipeTitle   string  `json:"recipe_title"`
	HeroImageKey  *string `json:"hero_image_key"`
	VersionID     string  `json:"version_id"`
	VersionRole   string  `json:"version_role"`
	VersionName   string  `json:"version_name"`
	Status        string  `json:"status"`
	Notes         string  `json:"notes"`
	CookedBy      *string `json:"cooked_by"`
	CookedByName  string  `json:"cooked_by_name"`
	CreatedBy     string  `json:"created_by"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
}

type CreateMealEntryInput struct {
	MealDate  string
	RecipeID  string
	VersionID string
	Status    string
	Notes     string
	CookedBy  OptionalString
	CreatedBy string
}

type UpdateMealEntryInput struct {
	MealDate   *string
	VersionID  *string
	Status     *string
	Notes      *string
	CookedBy   OptionalString
	ActingUser string
}

type ListMealsFilter struct {
	Status   string
	Upcoming bool
	RecipeID string
	Query    string
}

func validMealDate(dateStr string) bool {
	if len(dateStr) != 10 {
		return false
	}
	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return false
	}
	return t.Format("2006-01-02") == dateStr
}

func validMealStatus(status string) bool {
	switch status {
	case "planned", "cooked", "skipped":
		return true
	default:
		return false
	}
}

// resolveCookedByTx resolves an input cooked_by string (email or display name) to a canonical
// lowercase email when it matches a household_member by email or a unique display_name, or
// preserves the trimmed name as-is so custom cook names display without losing capitalization.
func resolveCookedByTx(ctx context.Context, tx *sql.Tx, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	var memberEmail string
	if err := tx.QueryRowContext(ctx, `
		SELECT email FROM household_members WHERE email = LOWER(?)
	`, trimmed).Scan(&memberEmail); err == nil {
		return memberEmail, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("resolve cooked_by by email: %w", err)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT email FROM household_members WHERE LOWER(display_name) = LOWER(?) LIMIT 2
	`, trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve cooked_by by display_name: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var matches []string
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return "", fmt.Errorf("scan cooked_by display_name match: %w", err)
		}
		matches = append(matches, email)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("iterate cooked_by display_name matches: %w", err)
	}
	if len(matches) == 1 {
		return matches[0], nil
	}

	if strings.Contains(trimmed, "@") {
		return strings.ToLower(trimmed), nil
	}
	return trimmed, nil
}

// InstanceToday returns the current calendar date ("YYYY-MM-DD") in instance_config.timezone
// (defaulting to Pacific/Auckland).
func (s *Store) InstanceToday(ctx context.Context) (string, error) {
	var tzName string
	err := s.db.QueryRowContext(ctx, `SELECT timezone FROM instance_config WHERE id = 1`).Scan(&tzName)
	if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(tzName) == "" {
		tzName = "Pacific/Auckland"
	} else if err != nil {
		return "", fmt.Errorf("read instance_config timezone: %w", err)
	}

	loc, err := time.LoadLocation(strings.TrimSpace(tzName))
	if err != nil {
		loc, err = time.LoadLocation("Pacific/Auckland")
		if err != nil {
			loc = time.UTC
		}
	}
	return s.now().In(loc).Format("2006-01-02"), nil
}

func (s *Store) CreateMealEntry(ctx context.Context, in CreateMealEntryInput) (MealEntry, error) {
	mealDate := strings.TrimSpace(in.MealDate)
	if !validMealDate(mealDate) {
		return MealEntry{}, fmt.Errorf("%w: meal_date must be YYYY-MM-DD", ErrInvalidInput)
	}

	recipeID := strings.TrimSpace(in.RecipeID)
	if recipeID == "" {
		return MealEntry{}, fmt.Errorf("%w: recipe_id is required", ErrInvalidInput)
	}

	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "planned"
	}
	if !validMealStatus(status) {
		return MealEntry{}, fmt.Errorf("%w: status must be one of planned, cooked, skipped", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MealEntry{}, fmt.Errorf("begin create meal entry tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Verify recipe exists and resolve version_id (defaulting to the recipe's active version).
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM recipes WHERE id = ?`, recipeID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MealEntry{}, ErrNotFound
		}
		return MealEntry{}, fmt.Errorf("check recipe exists: %w", err)
	}

	versionID := strings.TrimSpace(in.VersionID)
	if versionID == "" {
		if err := tx.QueryRowContext(ctx, `
			SELECT id FROM recipe_versions WHERE recipe_id = ? AND role = 'active'
		`, recipeID).Scan(&versionID); err != nil {
			return MealEntry{}, fmt.Errorf("find active recipe version: %w", err)
		}
	} else {
		var vRecipeID string
		if err := tx.QueryRowContext(ctx, `
			SELECT recipe_id FROM recipe_versions WHERE id = ?
		`, versionID).Scan(&vRecipeID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return MealEntry{}, fmt.Errorf("%w: version_id not found", ErrInvalidInput)
			}
			return MealEntry{}, fmt.Errorf("check version_id: %w", err)
		}
		if vRecipeID != recipeID {
			return MealEntry{}, fmt.Errorf("%w: version_id does not belong to recipe_id", ErrInvalidInput)
		}
	}

	var cookedBy sql.NullString
	if in.CookedBy.Set {
		if in.CookedBy.Value != nil && strings.TrimSpace(*in.CookedBy.Value) != "" {
			resolved, err := resolveCookedByTx(ctx, tx, *in.CookedBy.Value)
			if err != nil {
				return MealEntry{}, err
			}
			cookedBy = sql.NullString{String: resolved, Valid: true}
		}
	} else if status == "cooked" {
		if who := strings.TrimSpace(in.CreatedBy); who != "" {
			cookedBy = sql.NullString{String: strings.ToLower(who), Valid: true}
		}
	}

	now := s.now().UTC().Format(time.RFC3339)
	mealID := uuid.NewString()
	notes := strings.TrimSpace(in.Notes)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO meal_entries (
			id, meal_date, recipe_id, version_id, status, notes, cooked_by, created_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, mealID, mealDate, recipeID, versionID, status, notes, cookedBy, in.CreatedBy, now, now); err != nil {
		return MealEntry{}, fmt.Errorf("insert meal entry: %w", err)
	}

	if status == "cooked" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE recipes
			SET is_tried = 1, in_cook_next = 0, updated_at = ?
			WHERE id = ?
		`, now, recipeID); err != nil {
			return MealEntry{}, fmt.Errorf("update recipe cooked flags: %w", err)
		}
	}

	if status == "cooked" || notes != "" {
		if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
			return MealEntry{}, fmt.Errorf("reindex recipe on create meal: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return MealEntry{}, fmt.Errorf("commit create meal entry tx: %w", err)
	}

	return s.GetMealEntry(ctx, mealID)
}

func (s *Store) UpdateMealEntry(ctx context.Context, id string, in UpdateMealEntryInput) (MealEntry, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MealEntry{}, fmt.Errorf("begin update meal entry tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var mealDate, recipeID, versionID, status, notes string
	var cookedBy sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT meal_date, recipe_id, version_id, status, notes, cooked_by
		FROM meal_entries
		WHERE id = ?
	`, id).Scan(&mealDate, &recipeID, &versionID, &status, &notes, &cookedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return MealEntry{}, ErrNotFound
	}
	if err != nil {
		return MealEntry{}, fmt.Errorf("select meal entry for update: %w", err)
	}

	if in.MealDate != nil {
		d := strings.TrimSpace(*in.MealDate)
		if !validMealDate(d) {
			return MealEntry{}, fmt.Errorf("%w: meal_date must be YYYY-MM-DD", ErrInvalidInput)
		}
		mealDate = d
	}

	if in.VersionID != nil {
		vid := strings.TrimSpace(*in.VersionID)
		var vRecipeID string
		if err := tx.QueryRowContext(ctx, `SELECT recipe_id FROM recipe_versions WHERE id = ?`, vid).Scan(&vRecipeID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return MealEntry{}, fmt.Errorf("%w: version_id not found", ErrInvalidInput)
			}
			return MealEntry{}, fmt.Errorf("check version_id: %w", err)
		}
		if vRecipeID != recipeID {
			return MealEntry{}, fmt.Errorf("%w: version_id does not belong to recipe_id", ErrInvalidInput)
		}
		versionID = vid
	}

	prevStatus := status
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		if !validMealStatus(st) {
			return MealEntry{}, fmt.Errorf("%w: status must be one of planned, cooked, skipped", ErrInvalidInput)
		}
		status = st
	}

	if in.Notes != nil {
		notes = strings.TrimSpace(*in.Notes)
	}

	transitionedToCooked := status == "cooked" && prevStatus != "cooked"

	if in.CookedBy.Set {
		if in.CookedBy.Value != nil && strings.TrimSpace(*in.CookedBy.Value) != "" {
			resolved, err := resolveCookedByTx(ctx, tx, *in.CookedBy.Value)
			if err != nil {
				return MealEntry{}, err
			}
			cookedBy = sql.NullString{String: resolved, Valid: true}
		} else {
			cookedBy = sql.NullString{}
		}
	} else if transitionedToCooked && !cookedBy.Valid && strings.TrimSpace(in.ActingUser) != "" {
		cookedBy = sql.NullString{String: strings.ToLower(strings.TrimSpace(in.ActingUser)), Valid: true}
	} else if status == "planned" && prevStatus != "planned" {
		cookedBy = sql.NullString{}
	}

	now := s.now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		UPDATE meal_entries
		SET meal_date = ?, version_id = ?, status = ?, notes = ?, cooked_by = ?, updated_at = ?
		WHERE id = ?
	`, mealDate, versionID, status, notes, cookedBy, now, id); err != nil {
		return MealEntry{}, fmt.Errorf("update meal entry: %w", err)
	}

	if transitionedToCooked {
		if _, err := tx.ExecContext(ctx, `
			UPDATE recipes
			SET is_tried = 1, in_cook_next = 0, updated_at = ?
			WHERE id = ?
		`, now, recipeID); err != nil {
			return MealEntry{}, fmt.Errorf("update recipe cooked flags: %w", err)
		}
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return MealEntry{}, fmt.Errorf("reindex recipe on update meal: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return MealEntry{}, fmt.Errorf("commit update meal entry tx: %w", err)
	}

	return s.GetMealEntry(ctx, id)
}

func (s *Store) DeleteMealEntry(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete meal entry tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var recipeID string
	err = tx.QueryRowContext(ctx, `SELECT recipe_id FROM meal_entries WHERE id = ?`, id).Scan(&recipeID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("select meal entry for delete: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM meal_entries WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete meal entry: %w", err)
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return fmt.Errorf("reindex recipe on delete meal: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete meal entry tx: %w", err)
	}
	return nil
}

const mealEntrySelectColumns = `
	m.id, m.meal_date, m.recipe_id, r.title, r.hero_image_key,
	m.version_id, v.role, v.name, m.status, m.notes,
	m.cooked_by, COALESCE(hm.display_name, ''),
	m.created_by, m.created_at, m.updated_at
`

const mealEntryJoins = `
	FROM meal_entries m
	JOIN recipes r ON r.id = m.recipe_id
	JOIN recipe_versions v ON v.id = m.version_id
	LEFT JOIN household_members hm ON hm.email = LOWER(m.cooked_by)
`

func scanMealEntry(scanner interface{ Scan(dest ...any) error }) (MealEntry, error) {
	var m MealEntry
	var heroKey, cookedBy sql.NullString
	var memberDisplayName string
	if err := scanner.Scan(
		&m.ID, &m.MealDate, &m.RecipeID, &m.RecipeTitle, &heroKey,
		&m.VersionID, &m.VersionRole, &m.VersionName, &m.Status, &m.Notes,
		&cookedBy, &memberDisplayName,
		&m.CreatedBy, &m.CreatedAt, &m.UpdatedAt,
	); err != nil {
		return MealEntry{}, err
	}
	if heroKey.Valid {
		v := heroKey.String
		m.HeroImageKey = &v
	}
	if cookedBy.Valid {
		v := cookedBy.String
		m.CookedBy = &v
		if memberDisplayName != "" {
			m.CookedByName = memberDisplayName
		} else if strings.Contains(v, "@") {
			m.CookedByName = defaultDisplayName(v)
		} else {
			m.CookedByName = v
		}
	}
	return m, nil
}

func (s *Store) GetMealEntry(ctx context.Context, id string) (MealEntry, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+mealEntrySelectColumns+mealEntryJoins+` WHERE m.id = ?`, id)
	m, err := scanMealEntry(row)
	if errors.Is(err, sql.ErrNoRows) {
		return MealEntry{}, ErrNotFound
	}
	if err != nil {
		return MealEntry{}, fmt.Errorf("get meal entry: %w", err)
	}
	return m, nil
}

func (s *Store) ListMeals(ctx context.Context, filter ListMealsFilter) ([]MealEntry, string, error) {
	today, err := s.InstanceToday(ctx)
	if err != nil {
		return nil, "", err
	}

	where := []string{"1=1"}
	args := []any{}

	if filter.Upcoming {
		where = append(where, "m.status = 'planned'", "m.meal_date >= ?")
		args = append(args, today)
	} else if filter.Status != "" {
		if !validMealStatus(filter.Status) {
			return nil, "", fmt.Errorf("%w: status must be one of planned, cooked, skipped", ErrInvalidInput)
		}
		where = append(where, "m.status = ?")
		args = append(args, filter.Status)
	}

	if strings.TrimSpace(filter.RecipeID) != "" {
		where = append(where, "m.recipe_id = ?")
		args = append(args, strings.TrimSpace(filter.RecipeID))
	}

	if q := strings.ToLower(strings.TrimSpace(filter.Query)); q != "" {
		like := "%" + q + "%"
		where = append(where, `(
			LOWER(r.title) LIKE ?
			OR LOWER(m.notes) LIKE ?
			OR LOWER(COALESCE(hm.display_name, '')) LIKE ?
			OR LOWER(COALESCE(m.cooked_by, '')) LIKE ?
		)`)
		args = append(args, like, like, like, like)
	}

	orderBy := "m.meal_date DESC, m.created_at DESC, m.id ASC"
	if filter.Upcoming {
		orderBy = "m.meal_date ASC, m.created_at ASC, m.id ASC"
	}

	query := `SELECT ` + mealEntrySelectColumns + mealEntryJoins +
		` WHERE ` + strings.Join(where, " AND ") +
		` ORDER BY ` + orderBy

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("list meals: %w", err)
	}
	defer func() { _ = rows.Close() }()

	meals := []MealEntry{}
	for rows.Next() {
		m, err := scanMealEntry(rows)
		if err != nil {
			return nil, "", fmt.Errorf("scan meal entry: %w", err)
		}
		meals = append(meals, m)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("iterate meal entries: %w", err)
	}
	return meals, today, nil
}

// ListIdeas returns up to 3 random non-Retired Recipes excluding any currently in
// Upcoming Planned (status='planned' and meal_date >= today in instance_config.timezone)
// or Cook Next (in_cook_next = 1). Supports scope in ("all", "untried", "favourites").
func (s *Store) ListIdeas(ctx context.Context, scope string) ([]RecipeSummary, error) {
	today, err := s.InstanceToday(ctx)
	if err != nil {
		return nil, err
	}

	where := []string{
		"r.is_retired = 0",
		"r.in_cook_next = 0",
		`NOT EXISTS (
			SELECT 1 FROM meal_entries m
			WHERE m.recipe_id = r.id AND m.status = 'planned' AND m.meal_date >= ?
		)`,
	}
	args := []any{today}

	switch scope {
	case "", "all":
	case "untried":
		where = append(where, "r.is_tried = 0")
	case "favourites":
		where = append(where, "r.is_favourite = 1")
	default:
		return nil, fmt.Errorf("%w: scope must be one of all, untried, favourites", ErrInvalidInput)
	}

	query := `
		SELECT r.id, r.title, r.description, r.hero_image_key,
		       r.is_favourite, r.is_retired, r.is_tried, r.in_cook_next,
		       (SELECT COUNT(1) FROM recipe_versions rv WHERE rv.recipe_id = r.id AND rv.role = 'experiment') AS open_experiment_count,
		       (SELECT COUNT(1) FROM recipe_versions rv WHERE rv.recipe_id = r.id AND rv.role = 'variant') AS variant_count,
		       r.created_by, r.created_at, r.updated_at,
		       v.servings, v.servings_unit, v.prep_time_min, v.cook_time_min
		FROM recipes r
		JOIN recipe_versions v ON v.recipe_id = r.id AND v.role = 'active'
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY RANDOM()
		LIMIT 3
	`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list ideas: %w", err)
	}
	defer func() { _ = rows.Close() }()

	ideas := []RecipeSummary{}
	ids := []string{}
	for rows.Next() {
		var r RecipeSummary
		var heroKey sql.NullString
		var fav, retired, tried, cookNext int
		var prepTime, cookTime sql.NullInt64

		if err := rows.Scan(
			&r.ID, &r.Title, &r.Description, &heroKey,
			&fav, &retired, &tried, &cookNext,
			&r.OpenExperimentCount, &r.VariantCount,
			&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
			&r.Servings, &r.ServingsUnit, &prepTime, &cookTime,
		); err != nil {
			return nil, fmt.Errorf("scan idea summary: %w", err)
		}
		if heroKey.Valid {
			v := heroKey.String
			r.HeroImageKey = &v
		}
		r.IsFavourite = fav != 0
		r.IsRetired = retired != 0
		r.IsTried = tried != 0
		r.InCookNext = cookNext != 0
		r.InTheLab = r.OpenExperimentCount > 0
		if prepTime.Valid {
			v := int(prepTime.Int64)
			r.PrepTimeMin = &v
		}
		if cookTime.Valid {
			v := int(cookTime.Int64)
			r.CookTimeMin = &v
		}
		r.Tags = []string{}
		ideas = append(ideas, r)
		ids = append(ids, r.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate idea summaries: %w", err)
	}

	if len(ids) == 0 {
		return ideas, nil
	}

	tagsByRecipe, err := s.tagsForRecipes(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range ideas {
		if ts, ok := tagsByRecipe[ideas[i].ID]; ok {
			ideas[i].Tags = ts
		}
	}
	return ideas, nil
}
