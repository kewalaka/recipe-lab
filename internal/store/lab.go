package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

var ErrVersionConflict = errors.New("recipe version transition conflict")

type CreateExperimentInput struct {
	WhatChanged     string
	Name            string
	ParentVersionID string
	Servings        *float64
	ServingsUnit    *string
	PrepTimeMin     OptionalInt
	CookTimeMin     OptionalInt
	Ingredients     *[]Ingredient
	Steps           *[]Step
	Notes           string
	CreatedBy       string
}

type LabCookLog struct {
	ID           string  `json:"id"`
	MealDate     string  `json:"meal_date"`
	Notes        string  `json:"notes"`
	CookedBy     *string `json:"cooked_by"`
	CookedByName string  `json:"cooked_by_name"`
}

type LabExperimentItem struct {
	RecipeID      string        `json:"recipe_id"`
	RecipeTitle   string        `json:"recipe_title"`
	HeroImageKey  *string       `json:"hero_image_key"`
	Experiment    RecipeVersion `json:"experiment"`
	ActiveVersion RecipeVersion `json:"active_version"`
	CookCount     int           `json:"cook_count"`
	CookLogs      []LabCookLog  `json:"cook_logs"`
	CookNotes     []string      `json:"cook_notes"`
}

var trailingTitleConnectors = map[string]bool{
	"a": true, "an": true, "and": true, "at": true, "but": true,
	"by": true, "for": true, "from": true, "in": true, "into": true,
	"of": true, "on": true, "or": true, "plus": true, "the": true,
	"to": true, "with": true, "without": true,
}

// GenerateExperimentTitle derives a concise, editable short title from a
// freeform "what changed" note when an explicit title is not supplied.
func GenerateExperimentTitle(whatChanged string) string {
	s := strings.TrimSpace(whatChanged)
	if s == "" {
		return "Experiment"
	}

	if idx := strings.IndexAny(s, "\r\n;"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	for _, sep := range []string{". ", "! ", "? "} {
		if idx := strings.Index(s, sep); idx > 0 {
			s = strings.TrimSpace(s[:idx])
		}
	}

	words := strings.Fields(s)
	for i := range words {
		words[i] = strings.TrimRight(words[i], ".,;:!?-")
	}

	filtered := make([]string, 0, len(words))
	for _, w := range words {
		if w != "" {
			filtered = append(filtered, w)
		}
	}
	if len(filtered) == 0 {
		return "Experiment"
	}

	const maxWords = 5
	truncated := false
	if len(filtered) > maxWords {
		filtered = filtered[:maxWords]
		truncated = true
	}
	if truncated && len(filtered) > 1 {
		lastLower := strings.ToLower(filtered[len(filtered)-1])
		if trailingTitleConnectors[lastLower] {
			filtered = filtered[:len(filtered)-1]
		}
	}

	title := strings.Join(filtered, " ")
	r, size := utf8.DecodeRuneInString(title)
	if r == utf8.RuneError || size == 0 {
		return "Experiment"
	}
	return string(unicode.ToUpper(r)) + title[size:]
}

func (s *Store) CreateExperiment(ctx context.Context, recipeID string, in CreateExperimentInput) (RecipeVersion, error) {
	whatChanged := strings.TrimSpace(in.WhatChanged)
	if whatChanged == "" {
		return RecipeVersion{}, fmt.Errorf("%w: what_changed is required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("begin create experiment tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM recipes WHERE id = ?`, recipeID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RecipeVersion{}, ErrNotFound
		}
		return RecipeVersion{}, fmt.Errorf("check recipe exists: %w", err)
	}

	var parent RecipeVersion
	parentID := strings.TrimSpace(in.ParentVersionID)
	if parentID == "" {
		row := tx.QueryRowContext(ctx, `
			SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
			       ingredients_json, steps_json, notes, what_changed, parent_version_id,
			       created_by, created_at, updated_at
			FROM recipe_versions
			WHERE recipe_id = ? AND role = 'active'
		`, recipeID)
		parent, err = scanRecipeVersionRow(row)
		if err != nil {
			return RecipeVersion{}, fmt.Errorf("load active version to fork: %w", err)
		}
	} else {
		row := tx.QueryRowContext(ctx, `
			SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
			       ingredients_json, steps_json, notes, what_changed, parent_version_id,
			       created_by, created_at, updated_at
			FROM recipe_versions
			WHERE id = ? AND recipe_id = ?
		`, parentID, recipeID)
		parent, err = scanRecipeVersionRow(row)
		if errors.Is(err, sql.ErrNoRows) {
			return RecipeVersion{}, fmt.Errorf("%w: parent_version_id not found", ErrInvalidInput)
		}
		if err != nil {
			return RecipeVersion{}, fmt.Errorf("load parent version to fork: %w", err)
		}
		if parent.Role != "active" && parent.Role != "variant" {
			return RecipeVersion{}, fmt.Errorf("%w: experiment must fork from an active or variant version", ErrInvalidInput)
		}
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = GenerateExperimentTitle(whatChanged)
	}
	notes := strings.TrimSpace(in.Notes)
	if notes == "" {
		notes = parent.Notes
	}

	servings := parent.Servings
	if in.Servings != nil && *in.Servings > 0 {
		servings = *in.Servings
	}
	servingsUnit := parent.ServingsUnit
	if in.ServingsUnit != nil && strings.TrimSpace(*in.ServingsUnit) != "" {
		servingsUnit = strings.TrimSpace(*in.ServingsUnit)
	}
	prepTimeMin := parent.PrepTimeMin
	if in.PrepTimeMin.Set {
		prepTimeMin = in.PrepTimeMin.Value
	}
	cookTimeMin := parent.CookTimeMin
	if in.CookTimeMin.Set {
		cookTimeMin = in.CookTimeMin.Value
	}
	ingredients := parent.Ingredients
	if in.Ingredients != nil {
		ingredients = *in.Ingredients
	}
	if ingredients == nil {
		ingredients = []Ingredient{}
	}
	steps := parent.Steps
	if in.Steps != nil {
		steps = *in.Steps
	}
	if steps == nil {
		steps = []Step{}
	}

	ingBytes, err := json.Marshal(ingredients)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("marshal experiment ingredients: %w", err)
	}
	stepBytes, err := json.Marshal(steps)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("marshal experiment steps: %w", err)
	}

	now := s.now().UTC().Format(time.RFC3339)
	expID := uuid.NewString()
	sourceVersionID := parent.ID

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO recipe_versions (
			id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
			ingredients_json, steps_json, notes, what_changed, parent_version_id,
			created_by, created_at, updated_at
		) VALUES (?, ?, 'experiment', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		expID, recipeID, name, servings, servingsUnit,
		prepTimeMin, cookTimeMin, string(ingBytes), string(stepBytes),
		notes, whatChanged, sourceVersionID, in.CreatedBy, now, now,
	); err != nil {
		return RecipeVersion{}, fmt.Errorf("insert experiment version: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE recipes SET updated_at = ? WHERE id = ?`, now, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("touch recipe updated_at: %w", err)
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("reindex recipe on create experiment: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return RecipeVersion{}, fmt.Errorf("commit create experiment tx: %w", err)
	}

	return RecipeVersion{
		ID:              expID,
		RecipeID:        recipeID,
		Role:            "experiment",
		Name:            name,
		Servings:        servings,
		ServingsUnit:    servingsUnit,
		PrepTimeMin:     prepTimeMin,
		CookTimeMin:     cookTimeMin,
		Ingredients:     ingredients,
		Steps:           steps,
		Notes:           notes,
		WhatChanged:     whatChanged,
		ParentVersionID: &sourceVersionID,
		CreatedBy:       in.CreatedBy,
		CreatedAt:       now,
		UpdatedAt:       now,
	}, nil
}

func (s *Store) ListLabExperiments(ctx context.Context) ([]LabExperimentItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT rv.id, rv.recipe_id, rv.role, rv.name, rv.servings, rv.servings_unit,
		       rv.prep_time_min, rv.cook_time_min, rv.ingredients_json, rv.steps_json,
		       rv.notes, rv.what_changed, rv.parent_version_id,
		       rv.created_by, rv.created_at, rv.updated_at,
		       r.title, r.hero_image_key,
		       av.id, av.recipe_id, av.role, av.name, av.servings, av.servings_unit,
		       av.prep_time_min, av.cook_time_min, av.ingredients_json, av.steps_json,
		       av.notes, av.what_changed, av.parent_version_id,
		       av.created_by, av.created_at, av.updated_at
		FROM recipe_versions rv
		JOIN recipes r ON r.id = rv.recipe_id
		JOIN recipe_versions av ON av.recipe_id = r.id AND av.role = 'active'
		WHERE rv.role = 'experiment' AND r.is_retired = 0
		ORDER BY rv.updated_at DESC, rv.created_at DESC, rv.id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list lab experiments: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := []LabExperimentItem{}
	expIDs := []string{}
	idxByExpID := map[string]int{}

	for rows.Next() {
		var exp, active RecipeVersion
		var expPrep, expCook, actPrep, actCook sql.NullInt64
		var expParent, actParent, heroKey sql.NullString
		var expIngJSON, expStepJSON, actIngJSON, actStepJSON string
		var recipeTitle string

		if err := rows.Scan(
			&exp.ID, &exp.RecipeID, &exp.Role, &exp.Name, &exp.Servings, &exp.ServingsUnit,
			&expPrep, &expCook, &expIngJSON, &expStepJSON,
			&exp.Notes, &exp.WhatChanged, &expParent,
			&exp.CreatedBy, &exp.CreatedAt, &exp.UpdatedAt,
			&recipeTitle, &heroKey,
			&active.ID, &active.RecipeID, &active.Role, &active.Name, &active.Servings, &active.ServingsUnit,
			&actPrep, &actCook, &actIngJSON, &actStepJSON,
			&active.Notes, &active.WhatChanged, &actParent,
			&active.CreatedBy, &active.CreatedAt, &active.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan lab experiment row: %w", err)
		}

		if expPrep.Valid {
			v := int(expPrep.Int64)
			exp.PrepTimeMin = &v
		}
		if expCook.Valid {
			v := int(expCook.Int64)
			exp.CookTimeMin = &v
		}
		if expParent.Valid {
			v := expParent.String
			exp.ParentVersionID = &v
		}
		if err := json.Unmarshal([]byte(expIngJSON), &exp.Ingredients); err != nil {
			return nil, fmt.Errorf("unmarshal experiment ingredients: %w", err)
		}
		if exp.Ingredients == nil {
			exp.Ingredients = []Ingredient{}
		}
		if err := json.Unmarshal([]byte(expStepJSON), &exp.Steps); err != nil {
			return nil, fmt.Errorf("unmarshal experiment steps: %w", err)
		}
		if exp.Steps == nil {
			exp.Steps = []Step{}
		}

		if actPrep.Valid {
			v := int(actPrep.Int64)
			active.PrepTimeMin = &v
		}
		if actCook.Valid {
			v := int(actCook.Int64)
			active.CookTimeMin = &v
		}
		if actParent.Valid {
			v := actParent.String
			active.ParentVersionID = &v
		}
		if err := json.Unmarshal([]byte(actIngJSON), &active.Ingredients); err != nil {
			return nil, fmt.Errorf("unmarshal active ingredients: %w", err)
		}
		if active.Ingredients == nil {
			active.Ingredients = []Ingredient{}
		}
		if err := json.Unmarshal([]byte(actStepJSON), &active.Steps); err != nil {
			return nil, fmt.Errorf("unmarshal active steps: %w", err)
		}
		if active.Steps == nil {
			active.Steps = []Step{}
		}

		var heroPtr *string
		if heroKey.Valid {
			v := heroKey.String
			heroPtr = &v
		}

		idxByExpID[exp.ID] = len(items)
		expIDs = append(expIDs, exp.ID)
		items = append(items, LabExperimentItem{
			RecipeID:      exp.RecipeID,
			RecipeTitle:   recipeTitle,
			HeroImageKey:  heroPtr,
			Experiment:    exp,
			ActiveVersion: active,
			CookCount:     0,
			CookLogs:      []LabCookLog{},
			CookNotes:     []string{},
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate lab experiment rows: %w", err)
	}

	if len(expIDs) == 0 {
		return items, nil
	}

	placeholders := make([]string, len(expIDs))
	args := make([]any, len(expIDs))
	for i, id := range expIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	logRows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.version_id, m.meal_date, m.notes, m.cooked_by, COALESCE(hm.display_name, '')
		FROM meal_entries m
		LEFT JOIN household_members hm ON hm.email = LOWER(m.cooked_by)
		WHERE m.status = 'cooked' AND m.version_id IN (`+strings.Join(placeholders, ",")+`)
		ORDER BY m.meal_date DESC, m.created_at DESC, m.id ASC
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("load lab experiment cook logs: %w", err)
	}
	defer func() { _ = logRows.Close() }()

	for logRows.Next() {
		var log LabCookLog
		var versionID, memberName string
		var cookedBy sql.NullString
		if err := logRows.Scan(&log.ID, &versionID, &log.MealDate, &log.Notes, &cookedBy, &memberName); err != nil {
			return nil, fmt.Errorf("scan lab cook log: %w", err)
		}
		if cookedBy.Valid {
			v := cookedBy.String
			log.CookedBy = &v
			if memberName != "" {
				log.CookedByName = memberName
			} else {
				log.CookedByName = defaultDisplayName(v)
			}
		}
		if idx, ok := idxByExpID[versionID]; ok {
			items[idx].CookCount++
			items[idx].CookLogs = append(items[idx].CookLogs, log)
			if trimmed := strings.TrimSpace(log.Notes); trimmed != "" {
				items[idx].CookNotes = append(items[idx].CookNotes, trimmed)
			}
		}
	}
	if err := logRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate lab cook logs: %w", err)
	}

	return items, nil
}

func (s *Store) MakeVersionActive(ctx context.Context, recipeID, versionID string) (RecipeVersion, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("begin make version active tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `
		SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
		       ingredients_json, steps_json, notes, what_changed, parent_version_id,
		       created_by, created_at, updated_at
		FROM recipe_versions
		WHERE id = ? AND recipe_id = ?
	`, versionID, recipeID)
	target, err := scanRecipeVersionRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return RecipeVersion{}, ErrNotFound
	}
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("load target version: %w", err)
	}

	switch target.Role {
	case "archived":
		return RecipeVersion{}, fmt.Errorf("%w: archived recipe versions cannot be made active", ErrImmutableVersion)
	case "active":
		return RecipeVersion{}, fmt.Errorf("%w: recipe version is already active", ErrVersionConflict)
	case "experiment", "variant":
	default:
		return RecipeVersion{}, fmt.Errorf("%w: invalid version role %q", ErrVersionConflict, target.Role)
	}

	now := s.now().UTC().Format(time.RFC3339)

	// Demote the current Active version first so the partial unique index
	// idx_recipe_versions_one_active ON recipe_versions(recipe_id) WHERE role = 'active'
	// is respected throughout the transaction.
	if _, err := tx.ExecContext(ctx, `
		UPDATE recipe_versions
		SET role = 'archived',
		    name = CASE WHEN TRIM(name) = '' THEN 'Previous Active' ELSE name END,
		    updated_at = ?
		WHERE recipe_id = ? AND role = 'active'
	`, now, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("demote current active version: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE recipe_versions
		SET role = 'active', updated_at = ?
		WHERE id = ? AND recipe_id = ?
	`, now, versionID, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("promote version to active: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE recipes SET updated_at = ? WHERE id = ?`, now, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("touch recipe updated_at: %w", err)
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("reindex recipe on make active: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return RecipeVersion{}, fmt.Errorf("commit make version active tx: %w", err)
	}

	target.Role = "active"
	target.UpdatedAt = now
	return target, nil
}

func (s *Store) KeepVersionAsVariant(ctx context.Context, recipeID, versionID, name string) (RecipeVersion, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("begin keep as variant tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `
		SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
		       ingredients_json, steps_json, notes, what_changed, parent_version_id,
		       created_by, created_at, updated_at
		FROM recipe_versions
		WHERE id = ? AND recipe_id = ?
	`, versionID, recipeID)
	target, err := scanRecipeVersionRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return RecipeVersion{}, ErrNotFound
	}
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("load target version: %w", err)
	}

	if target.Role == "archived" {
		return RecipeVersion{}, fmt.Errorf("%w: archived recipe versions cannot be modified", ErrImmutableVersion)
	}
	if target.Role != "experiment" {
		return RecipeVersion{}, fmt.Errorf("%w: only open experiments can be kept as a variant", ErrVersionConflict)
	}

	finalName := strings.TrimSpace(name)
	if finalName == "" {
		finalName = strings.TrimSpace(target.Name)
	}
	if finalName == "" {
		return RecipeVersion{}, fmt.Errorf("%w: variant name is required", ErrInvalidInput)
	}

	now := s.now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		UPDATE recipe_versions
		SET role = 'variant', name = ?, updated_at = ?
		WHERE id = ? AND recipe_id = ?
	`, finalName, now, versionID, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("update experiment to variant: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE recipes SET updated_at = ? WHERE id = ?`, now, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("touch recipe updated_at: %w", err)
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("reindex recipe on keep as variant: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return RecipeVersion{}, fmt.Errorf("commit keep as variant tx: %w", err)
	}

	target.Role = "variant"
	target.Name = finalName
	target.UpdatedAt = now
	return target, nil
}

func (s *Store) ArchiveVersion(ctx context.Context, recipeID, versionID, notes string) (RecipeVersion, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("begin archive version tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `
		SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
		       ingredients_json, steps_json, notes, what_changed, parent_version_id,
		       created_by, created_at, updated_at
		FROM recipe_versions
		WHERE id = ? AND recipe_id = ?
	`, versionID, recipeID)
	target, err := scanRecipeVersionRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return RecipeVersion{}, ErrNotFound
	}
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("load target version: %w", err)
	}

	switch target.Role {
	case "active":
		return RecipeVersion{}, fmt.Errorf("%w: active recipe version cannot be archived", ErrVersionConflict)
	case "archived":
		return RecipeVersion{}, fmt.Errorf("%w: recipe version is already archived", ErrVersionConflict)
	case "experiment", "variant":
	default:
		return RecipeVersion{}, fmt.Errorf("%w: invalid version role %q", ErrVersionConflict, target.Role)
	}

	extraNotes := strings.TrimSpace(notes)
	updatedNotes := target.Notes
	if extraNotes != "" {
		if strings.TrimSpace(updatedNotes) == "" || updatedNotes == extraNotes {
			updatedNotes = extraNotes
		} else {
			updatedNotes = updatedNotes + "\n" + extraNotes
		}
	}

	now := s.now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		UPDATE recipe_versions
		SET role = 'archived', notes = ?, updated_at = ?
		WHERE id = ? AND recipe_id = ?
	`, updatedNotes, now, versionID, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("archive recipe version: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE recipes SET updated_at = ? WHERE id = ?`, now, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("touch recipe updated_at: %w", err)
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("reindex recipe on archive version: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return RecipeVersion{}, fmt.Errorf("commit archive version tx: %w", err)
	}

	target.Role = "archived"
	target.Notes = updatedNotes
	target.UpdatedAt = now
	return target, nil
}
