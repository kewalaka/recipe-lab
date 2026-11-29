package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Ingredient struct {
	Group        string   `json:"group,omitempty"`
	Qty          *float64 `json:"qty,omitempty"`
	Unit         string   `json:"unit,omitempty"`
	Item         string   `json:"item"`
	Note         string   `json:"note,omitempty"`
	OriginalText string   `json:"original_text,omitempty"`
}

type Step struct {
	Section string `json:"section,omitempty"`
	Text    string `json:"text"`
}

type RecipeSource struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	URL          string `json:"url"`
	CanonicalURL string `json:"canonical_url"`
	SortOrder    int    `json:"sort_order"`
}

type RecipeVersion struct {
	ID              string       `json:"id"`
	RecipeID        string       `json:"recipe_id"`
	Role            string       `json:"role"`
	Name            string       `json:"name"`
	Servings        float64      `json:"servings"`
	ServingsUnit    string       `json:"servings_unit"`
	PrepTimeMin     *int         `json:"prep_time_min"`
	CookTimeMin     *int         `json:"cook_time_min"`
	Ingredients     []Ingredient `json:"ingredients"`
	Steps           []Step       `json:"steps"`
	Notes           string       `json:"notes"`
	WhatChanged     string       `json:"what_changed"`
	ParentVersionID *string      `json:"parent_version_id"`
	CreatedBy       string       `json:"created_by"`
	CreatedAt       string       `json:"created_at"`
	UpdatedAt       string       `json:"updated_at"`
}

type Recipe struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	Description   string         `json:"description"`
	HeroImageKey  *string        `json:"hero_image_key"`
	IsFavourite   bool           `json:"is_favourite"`
	IsRetired     bool           `json:"is_retired"`
	IsTried       bool           `json:"is_tried"`
	InCookNext    bool           `json:"in_cook_next"`
	CreatedBy     string         `json:"created_by"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
	Tags          []string       `json:"tags"`
	Sources       []RecipeSource `json:"sources"`
	ActiveVersion RecipeVersion  `json:"active_version"`
}

type RecipeSourceInput struct {
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	URL          string `json:"url"`
	CanonicalURL string `json:"canonical_url,omitempty"`
}

type CreateRecipeInput struct {
	Title        string
	Description  string
	Servings     float64
	ServingsUnit string
	PrepTimeMin  *int
	CookTimeMin  *int
	Ingredients  []Ingredient
	Steps        []Step
	Notes        string
	Sources      []RecipeSourceInput
	CreatedBy    string
}

func (s *Store) CreateRecipe(ctx context.Context, in CreateRecipeInput) (Recipe, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Recipe{}, fmt.Errorf("title is required")
	}

	servings := in.Servings
	if servings == 0 {
		servings = 4
	}
	if servings < 0 {
		return Recipe{}, fmt.Errorf("servings must be positive")
	}

	ingredients := in.Ingredients
	if ingredients == nil {
		ingredients = []Ingredient{}
	}
	steps := in.Steps
	if steps == nil {
		steps = []Step{}
	}

	ingBytes, err := json.Marshal(ingredients)
	if err != nil {
		return Recipe{}, fmt.Errorf("marshal ingredients: %w", err)
	}
	stepBytes, err := json.Marshal(steps)
	if err != nil {
		return Recipe{}, fmt.Errorf("marshal steps: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	recipeID := uuid.NewString()
	versionID := uuid.NewString()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Recipe{}, fmt.Errorf("begin create recipe tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO recipes (
			id, title, description, is_favourite, is_retired, is_tried, in_cook_next,
			created_by, created_at, updated_at
		) VALUES (?, ?, ?, 0, 0, 0, 0, ?, ?, ?)
	`, recipeID, title, strings.TrimSpace(in.Description), in.CreatedBy, now, now); err != nil {
		return Recipe{}, fmt.Errorf("insert recipe: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO recipe_versions (
			id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
			ingredients_json, steps_json, notes, what_changed, created_by, created_at, updated_at
		) VALUES (?, ?, 'active', '', ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?)
	`,
		versionID, recipeID, servings, strings.TrimSpace(in.ServingsUnit),
		in.PrepTimeMin, in.CookTimeMin, string(ingBytes), string(stepBytes),
		strings.TrimSpace(in.Notes), in.CreatedBy, now, now,
	); err != nil {
		return Recipe{}, fmt.Errorf("insert active recipe version: %w", err)
	}

	sources := make([]RecipeSource, 0, len(in.Sources))
	for i, src := range in.Sources {
		srcID := uuid.NewString()
		kind := strings.TrimSpace(src.Kind)
		label := strings.TrimSpace(src.Label)
		rawURL := strings.TrimSpace(src.URL)
		canonicalURL := strings.TrimSpace(src.CanonicalURL)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO recipe_sources (id, recipe_id, kind, label, url, canonical_url, sort_order)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, srcID, recipeID, kind, label, rawURL, canonicalURL, i); err != nil {
			return Recipe{}, fmt.Errorf("insert recipe source: %w", err)
		}
		sources = append(sources, RecipeSource{
			ID:           srcID,
			Kind:         kind,
			Label:        label,
			URL:          rawURL,
			CanonicalURL: canonicalURL,
			SortOrder:    i,
		})
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return Recipe{}, fmt.Errorf("reindex recipe: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Recipe{}, fmt.Errorf("commit create recipe tx: %w", err)
	}

	return Recipe{
		ID:          recipeID,
		Title:       title,
		Description: strings.TrimSpace(in.Description),
		IsFavourite: false,
		IsRetired:   false,
		IsTried:     false,
		InCookNext:  false,
		CreatedBy:   in.CreatedBy,
		CreatedAt:   now,
		UpdatedAt:   now,
		Tags:        []string{},
		Sources:     sources,
		ActiveVersion: RecipeVersion{
			ID:           versionID,
			RecipeID:     recipeID,
			Role:         "active",
			Name:         "",
			Servings:     servings,
			ServingsUnit: strings.TrimSpace(in.ServingsUnit),
			PrepTimeMin:  in.PrepTimeMin,
			CookTimeMin:  in.CookTimeMin,
			Ingredients:  ingredients,
			Steps:        steps,
			Notes:        strings.TrimSpace(in.Notes),
			WhatChanged:  "",
			CreatedBy:    in.CreatedBy,
			CreatedAt:    now,
			UpdatedAt:    now,
		},
	}, nil
}

func (s *Store) GetRecipe(ctx context.Context, id string) (Recipe, error) {
	var r Recipe
	var heroKey sql.NullString
	var fav, retired, tried, cookNext int

	err := s.db.QueryRowContext(ctx, `
		SELECT id, title, description, hero_image_key, is_favourite, is_retired, is_tried, in_cook_next,
		       created_by, created_at, updated_at
		FROM recipes
		WHERE id = ?
	`, id).Scan(
		&r.ID, &r.Title, &r.Description, &heroKey, &fav, &retired, &tried, &cookNext,
		&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Recipe{}, ErrNotFound
	}
	if err != nil {
		return Recipe{}, fmt.Errorf("get recipe: %w", err)
	}
	if heroKey.Valid {
		v := heroKey.String
		r.HeroImageKey = &v
	}
	r.IsFavourite = fav != 0
	r.IsRetired = retired != 0
	r.IsTried = tried != 0
	r.InCookNext = cookNext != 0

	var av RecipeVersion
	var prepTime, cookTime sql.NullInt64
	var parentID sql.NullString
	var ingJSON, stepJSON string

	err = s.db.QueryRowContext(ctx, `
		SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
		       ingredients_json, steps_json, notes, what_changed, parent_version_id,
		       created_by, created_at, updated_at
		FROM recipe_versions
		WHERE recipe_id = ? AND role = 'active'
	`, id).Scan(
		&av.ID, &av.RecipeID, &av.Role, &av.Name, &av.Servings, &av.ServingsUnit,
		&prepTime, &cookTime, &ingJSON, &stepJSON, &av.Notes, &av.WhatChanged, &parentID,
		&av.CreatedBy, &av.CreatedAt, &av.UpdatedAt,
	)
	if err != nil {
		return Recipe{}, fmt.Errorf("get active recipe version: %w", err)
	}
	if prepTime.Valid {
		v := int(prepTime.Int64)
		av.PrepTimeMin = &v
	}
	if cookTime.Valid {
		v := int(cookTime.Int64)
		av.CookTimeMin = &v
	}
	if parentID.Valid {
		v := parentID.String
		av.ParentVersionID = &v
	}
	if err := json.Unmarshal([]byte(ingJSON), &av.Ingredients); err != nil {
		return Recipe{}, fmt.Errorf("unmarshal ingredients: %w", err)
	}
	if av.Ingredients == nil {
		av.Ingredients = []Ingredient{}
	}
	if err := json.Unmarshal([]byte(stepJSON), &av.Steps); err != nil {
		return Recipe{}, fmt.Errorf("unmarshal steps: %w", err)
	}
	if av.Steps == nil {
		av.Steps = []Step{}
	}
	r.ActiveVersion = av

	r.Sources = []RecipeSource{}
	sRows, err := s.db.QueryContext(ctx, `
		SELECT id, kind, label, url, canonical_url, sort_order
		FROM recipe_sources
		WHERE recipe_id = ?
		ORDER BY sort_order, id
	`, id)
	if err != nil {
		return Recipe{}, fmt.Errorf("get recipe sources: %w", err)
	}
	defer func() { _ = sRows.Close() }()
	for sRows.Next() {
		var src RecipeSource
		if err := sRows.Scan(&src.ID, &src.Kind, &src.Label, &src.URL, &src.CanonicalURL, &src.SortOrder); err != nil {
			return Recipe{}, fmt.Errorf("scan recipe source: %w", err)
		}
		r.Sources = append(r.Sources, src)
	}
	if err := sRows.Err(); err != nil {
		return Recipe{}, fmt.Errorf("iterate recipe sources: %w", err)
	}

	r.Tags = []string{}
	tRows, err := s.db.QueryContext(ctx, `
		SELECT t.name
		FROM tags t
		JOIN recipe_tags rt ON rt.tag_id = t.id
		WHERE rt.recipe_id = ?
		ORDER BY t.name
	`, id)
	if err != nil {
		return Recipe{}, fmt.Errorf("get recipe tags: %w", err)
	}
	defer func() { _ = tRows.Close() }()
	for tRows.Next() {
		var name string
		if err := tRows.Scan(&name); err != nil {
			return Recipe{}, fmt.Errorf("scan recipe tag: %w", err)
		}
		r.Tags = append(r.Tags, name)
	}
	if err := tRows.Err(); err != nil {
		return Recipe{}, fmt.Errorf("iterate recipe tags: %w", err)
	}

	return r, nil
}

type UpdateRecipeInput struct {
	Title       *string
	Description *string
	IsFavourite *bool
	IsRetired   *bool
	IsTried     *bool
	InCookNext  *bool
	Tags        *[]string
	Sources     *[]RecipeSourceInput
}

func normalizeTags(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, t := range raw {
		fields := strings.Fields(strings.ToLower(strings.TrimSpace(t)))
		if len(fields) == 0 {
			continue
		}
		norm := strings.Join(fields, "-")
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) UpdateRecipe(ctx context.Context, id string, in UpdateRecipeInput) (Recipe, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Recipe{}, fmt.Errorf("begin update recipe tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var title, description string
	var fav, retired, tried, cookNext int
	err = tx.QueryRowContext(ctx, `
		SELECT title, description, is_favourite, is_retired, is_tried, in_cook_next
		FROM recipes
		WHERE id = ?
	`, id).Scan(&title, &description, &fav, &retired, &tried, &cookNext)
	if errors.Is(err, sql.ErrNoRows) {
		return Recipe{}, ErrNotFound
	}
	if err != nil {
		return Recipe{}, fmt.Errorf("select recipe for update: %w", err)
	}

	if in.Title != nil {
		trimmed := strings.TrimSpace(*in.Title)
		if trimmed == "" {
			return Recipe{}, fmt.Errorf("title is required")
		}
		title = trimmed
	}
	if in.Description != nil {
		description = strings.TrimSpace(*in.Description)
	}
	if in.IsFavourite != nil {
		fav = boolToInt(*in.IsFavourite)
	}
	if in.IsRetired != nil {
		retired = boolToInt(*in.IsRetired)
	}
	if in.IsTried != nil {
		tried = boolToInt(*in.IsTried)
	}
	if in.InCookNext != nil {
		cookNext = boolToInt(*in.InCookNext)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		UPDATE recipes
		SET title = ?, description = ?, is_favourite = ?, is_retired = ?, is_tried = ?, in_cook_next = ?, updated_at = ?
		WHERE id = ?
	`, title, description, fav, retired, tried, cookNext, now, id); err != nil {
		return Recipe{}, fmt.Errorf("update recipe: %w", err)
	}

	if in.Tags != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_tags WHERE recipe_id = ?`, id); err != nil {
			return Recipe{}, fmt.Errorf("clear recipe tags: %w", err)
		}
		for _, tagName := range normalizeTags(*in.Tags) {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tags (name) VALUES (?)`, tagName); err != nil {
				return Recipe{}, fmt.Errorf("insert tag: %w", err)
			}
			var tagID int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE name = ?`, tagName).Scan(&tagID); err != nil {
				return Recipe{}, fmt.Errorf("select tag id: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO recipe_tags (recipe_id, tag_id) VALUES (?, ?)`, id, tagID); err != nil {
				return Recipe{}, fmt.Errorf("insert recipe tag: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tags WHERE id NOT IN (SELECT DISTINCT tag_id FROM recipe_tags)`); err != nil {
			return Recipe{}, fmt.Errorf("prune unused tags: %w", err)
		}
	}

	if in.Sources != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_sources WHERE recipe_id = ?`, id); err != nil {
			return Recipe{}, fmt.Errorf("clear recipe sources: %w", err)
		}
		for i, src := range *in.Sources {
			srcID := uuid.NewString()
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO recipe_sources (id, recipe_id, kind, label, url, canonical_url, sort_order)
				VALUES (?, ?, ?, ?, ?, ?, ?)
			`, srcID, id, strings.TrimSpace(src.Kind), strings.TrimSpace(src.Label), strings.TrimSpace(src.URL), strings.TrimSpace(src.CanonicalURL), i); err != nil {
				return Recipe{}, fmt.Errorf("insert recipe source: %w", err)
			}
		}
	}

	if err := s.ReindexRecipeTx(ctx, tx, id); err != nil {
		return Recipe{}, fmt.Errorf("reindex recipe: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Recipe{}, fmt.Errorf("commit update recipe tx: %w", err)
	}

	return s.GetRecipe(ctx, id)
}

var ErrImmutableVersion = errors.New("archived version is immutable")

type OptionalInt struct {
	Set   bool
	Value *int
}

func (o *OptionalInt) UnmarshalJSON(data []byte) error {
	o.Set = true
	if strings.TrimSpace(string(data)) == "null" {
		o.Value = nil
		return nil
	}
	var v int
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

type UpdateRecipeVersionInput struct {
	Name         *string
	Servings     *float64
	ServingsUnit *string
	PrepTimeMin  OptionalInt
	CookTimeMin  OptionalInt
	Ingredients  *[]Ingredient
	Steps        *[]Step
	Notes        *string
	WhatChanged  *string
}

func (s *Store) UpdateRecipeVersion(ctx context.Context, recipeID, versionID string, in UpdateRecipeVersionInput) (RecipeVersion, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("begin update version tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var v RecipeVersion
	var prepTime, cookTime sql.NullInt64
	var parentID sql.NullString
	var ingJSON, stepJSON string

	err = tx.QueryRowContext(ctx, `
		SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
		       ingredients_json, steps_json, notes, what_changed, parent_version_id,
		       created_by, created_at, updated_at
		FROM recipe_versions
		WHERE id = ? AND recipe_id = ?
	`, versionID, recipeID).Scan(
		&v.ID, &v.RecipeID, &v.Role, &v.Name, &v.Servings, &v.ServingsUnit,
		&prepTime, &cookTime, &ingJSON, &stepJSON, &v.Notes, &v.WhatChanged, &parentID,
		&v.CreatedBy, &v.CreatedAt, &v.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return RecipeVersion{}, ErrNotFound
	}
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("select recipe version: %w", err)
	}
	if v.Role == "archived" {
		return RecipeVersion{}, ErrImmutableVersion
	}

	if prepTime.Valid {
		val := int(prepTime.Int64)
		v.PrepTimeMin = &val
	}
	if cookTime.Valid {
		val := int(cookTime.Int64)
		v.CookTimeMin = &val
	}
	if parentID.Valid {
		val := parentID.String
		v.ParentVersionID = &val
	}
	if err := json.Unmarshal([]byte(ingJSON), &v.Ingredients); err != nil {
		return RecipeVersion{}, fmt.Errorf("unmarshal ingredients: %w", err)
	}
	if v.Ingredients == nil {
		v.Ingredients = []Ingredient{}
	}
	if err := json.Unmarshal([]byte(stepJSON), &v.Steps); err != nil {
		return RecipeVersion{}, fmt.Errorf("unmarshal steps: %w", err)
	}
	if v.Steps == nil {
		v.Steps = []Step{}
	}

	if in.Name != nil {
		v.Name = strings.TrimSpace(*in.Name)
	}
	if in.Servings != nil {
		if *in.Servings < 0 {
			return RecipeVersion{}, fmt.Errorf("servings must not be negative")
		}
		if *in.Servings == 0 {
			v.Servings = 4
		} else {
			v.Servings = *in.Servings
		}
	}
	if in.ServingsUnit != nil {
		v.ServingsUnit = strings.TrimSpace(*in.ServingsUnit)
	}
	if in.PrepTimeMin.Set {
		v.PrepTimeMin = in.PrepTimeMin.Value
	}
	if in.CookTimeMin.Set {
		v.CookTimeMin = in.CookTimeMin.Value
	}
	if in.Ingredients != nil {
		v.Ingredients = *in.Ingredients
		if v.Ingredients == nil {
			v.Ingredients = []Ingredient{}
		}
	}
	if in.Steps != nil {
		v.Steps = *in.Steps
		if v.Steps == nil {
			v.Steps = []Step{}
		}
	}
	if in.Notes != nil {
		v.Notes = strings.TrimSpace(*in.Notes)
	}
	if in.WhatChanged != nil {
		v.WhatChanged = strings.TrimSpace(*in.WhatChanged)
	}

	newIngBytes, err := json.Marshal(v.Ingredients)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("marshal ingredients: %w", err)
	}
	newStepBytes, err := json.Marshal(v.Steps)
	if err != nil {
		return RecipeVersion{}, fmt.Errorf("marshal steps: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	v.UpdatedAt = now

	if _, err := tx.ExecContext(ctx, `
		UPDATE recipe_versions
		SET name = ?, servings = ?, servings_unit = ?, prep_time_min = ?, cook_time_min = ?,
		    ingredients_json = ?, steps_json = ?, notes = ?, what_changed = ?, updated_at = ?
		WHERE id = ? AND recipe_id = ?
	`,
		v.Name, v.Servings, v.ServingsUnit, v.PrepTimeMin, v.CookTimeMin,
		string(newIngBytes), string(newStepBytes), v.Notes, v.WhatChanged, now,
		versionID, recipeID,
	); err != nil {
		return RecipeVersion{}, fmt.Errorf("update recipe version: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE recipes SET updated_at = ? WHERE id = ?`, now, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("touch recipe updated_at: %w", err)
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return RecipeVersion{}, fmt.Errorf("reindex recipe: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return RecipeVersion{}, fmt.Errorf("commit update version tx: %w", err)
	}

	return v, nil
}

func (s *Store) SetRecipeHeroImage(ctx context.Context, recipeID string, key *string) (*string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin set hero image tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var prev sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT hero_image_key FROM recipes WHERE id = ?`, recipeID).Scan(&prev)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("select hero_image_key: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `UPDATE recipes SET hero_image_key = ?, updated_at = ? WHERE id = ?`, key, now, recipeID); err != nil {
		return nil, fmt.Errorf("update hero_image_key: %w", err)
	}

	var prevKey *string
	if prev.Valid && prev.String != "" {
		v := prev.String
		prevKey = &v
		if key == nil || *key != v {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO pending_media_deletions (key, created_at) VALUES (?, ?)
			`, v, now); err != nil {
				return nil, fmt.Errorf("record pending media deletion: %w", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit set hero image tx: %w", err)
	}

	return prevKey, nil
}

func (s *Store) ListPendingMediaDeletions(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key FROM pending_media_deletions ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("list pending media deletions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("scan pending media deletion: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending media deletions: %w", err)
	}
	return keys, nil
}

func (s *Store) CompletePendingMediaDeletion(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM pending_media_deletions WHERE key = ?`, key); err != nil {
		return fmt.Errorf("complete pending media deletion: %w", err)
	}
	return nil
}
