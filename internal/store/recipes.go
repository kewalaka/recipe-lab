package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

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
	RecipeID     string `json:"recipe_id,omitempty"`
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
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	Description   string          `json:"description"`
	HeroImageKey  *string         `json:"hero_image_key"`
	IsFavourite   bool            `json:"is_favourite"`
	IsRetired     bool            `json:"is_retired"`
	IsTried       bool            `json:"is_tried"`
	InCookNext    bool            `json:"in_cook_next"`
	CreatedBy     string          `json:"created_by"`
	CreatedAt     string          `json:"created_at"`
	UpdatedAt     string          `json:"updated_at"`
	Tags          []string        `json:"tags"`
	Sources       []RecipeSource  `json:"sources"`
	ActiveVersion RecipeVersion   `json:"active_version"`
	Versions      []RecipeVersion `json:"versions"`
}

type RecipeSourceInput struct {
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	URL          string `json:"url"`
	CanonicalURL string `json:"canonical_url,omitempty"`
}

type CreateRecipeVariantInput struct {
	Name         string       `json:"name"`
	Servings     float64      `json:"servings"`
	ServingsUnit string       `json:"servings_unit"`
	PrepTimeMin  *int         `json:"prep_time_min"`
	CookTimeMin  *int         `json:"cook_time_min"`
	Ingredients  []Ingredient `json:"ingredients"`
	Steps        []Step       `json:"steps"`
	Notes        string       `json:"notes"`
	WhatChanged  string       `json:"what_changed,omitempty"`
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
	Tags         []string
	Variants     []CreateRecipeVariantInput
	InCookNext   bool
	CreatedBy    string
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

type RecipeSummary struct {
	ID                  string   `json:"id"`
	Title               string   `json:"title"`
	Description         string   `json:"description"`
	HeroImageKey        *string  `json:"hero_image_key"`
	IsFavourite         bool     `json:"is_favourite"`
	IsRetired           bool     `json:"is_retired"`
	IsTried             bool     `json:"is_tried"`
	InCookNext          bool     `json:"in_cook_next"`
	InTheLab            bool     `json:"in_the_lab"`
	OpenExperimentCount int      `json:"open_experiment_count"`
	VariantCount        int      `json:"variant_count"`
	CreatedBy           string   `json:"created_by"`
	CreatedAt           string   `json:"created_at"`
	UpdatedAt           string   `json:"updated_at"`
	Tags                []string `json:"tags"`
	Servings            float64  `json:"servings"`
	ServingsUnit        string   `json:"servings_unit"`
	PrepTimeMin         *int     `json:"prep_time_min"`
	CookTimeMin         *int     `json:"cook_time_min"`
}

type ListRecipesFilter struct {
	Status     string
	Tags       []string
	Sort       string
	Query      string
	InCookNext *bool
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
		) VALUES (?, ?, ?, 0, 0, 0, ?, ?, ?, ?)
	`, recipeID, title, strings.TrimSpace(in.Description), boolToInt(in.InCookNext), in.CreatedBy, now, now); err != nil {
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

	variantVersions := make([]RecipeVersion, 0, len(in.Variants))
	for i, v := range in.Variants {
		varID := uuid.NewString()
		vName := strings.TrimSpace(v.Name)
		if vName == "" {
			vName = fmt.Sprintf("Variant %d", i+1)
		}
		vServings := v.Servings
		if vServings <= 0 {
			vServings = servings
		}
		vServingsUnit := strings.TrimSpace(v.ServingsUnit)
		if vServingsUnit == "" {
			vServingsUnit = strings.TrimSpace(in.ServingsUnit)
		}
		vIngs := v.Ingredients
		if vIngs == nil {
			vIngs = []Ingredient{}
		}
		vSteps := v.Steps
		if vSteps == nil {
			vSteps = []Step{}
		}
		vIngBytes, err := json.Marshal(vIngs)
		if err != nil {
			return Recipe{}, fmt.Errorf("marshal variant ingredients: %w", err)
		}
		vStepBytes, err := json.Marshal(vSteps)
		if err != nil {
			return Recipe{}, fmt.Errorf("marshal variant steps: %w", err)
		}
		vNotes := strings.TrimSpace(v.Notes)
		vWhatChanged := strings.TrimSpace(v.WhatChanged)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO recipe_versions (
				id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
				ingredients_json, steps_json, notes, what_changed, created_by, created_at, updated_at
			) VALUES (?, ?, 'variant', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			varID, recipeID, vName, vServings, vServingsUnit,
			v.PrepTimeMin, v.CookTimeMin, string(vIngBytes), string(vStepBytes),
			vNotes, vWhatChanged, in.CreatedBy, now, now,
		); err != nil {
			return Recipe{}, fmt.Errorf("insert variant %q: %w", vName, err)
		}
		variantVersions = append(variantVersions, RecipeVersion{
			ID:           varID,
			RecipeID:     recipeID,
			Role:         "variant",
			Name:         vName,
			Servings:     vServings,
			ServingsUnit: vServingsUnit,
			PrepTimeMin:  v.PrepTimeMin,
			CookTimeMin:  v.CookTimeMin,
			Ingredients:  vIngs,
			Steps:        vSteps,
			Notes:        vNotes,
			WhatChanged:  vWhatChanged,
			CreatedBy:    in.CreatedBy,
			CreatedAt:    now,
			UpdatedAt:    now,
		})
	}

	sources := make([]RecipeSource, 0, len(in.Sources))
	for i, src := range in.Sources {
		srcID := uuid.NewString()
		kind := strings.TrimSpace(src.Kind)
		label := strings.TrimSpace(src.Label)
		rawURL := strings.TrimSpace(src.URL)
		canonicalURL := strings.TrimSpace(src.CanonicalURL)
		if canonicalURL == "" && rawURL != "" {
			canonicalURL = CanonicalizeURL(rawURL)
		} else if canonicalURL != "" {
			canonicalURL = CanonicalizeURL(canonicalURL)
		}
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

	tags, err := setRecipeTagsTx(ctx, tx, recipeID, in.Tags)
	if err != nil {
		return Recipe{}, err
	}

	if err := s.ReindexRecipeTx(ctx, tx, recipeID); err != nil {
		return Recipe{}, fmt.Errorf("reindex recipe: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Recipe{}, fmt.Errorf("commit create recipe tx: %w", err)
	}

	activeVer := RecipeVersion{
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
	}

	allVersions := make([]RecipeVersion, 0, 1+len(variantVersions))
	allVersions = append(allVersions, activeVer)
	allVersions = append(allVersions, variantVersions...)

	return Recipe{
		ID:            recipeID,
		Title:         title,
		Description:   strings.TrimSpace(in.Description),
		IsFavourite:   false,
		IsRetired:     false,
		IsTried:       false,
		InCookNext:    in.InCookNext,
		CreatedBy:     in.CreatedBy,
		CreatedAt:     now,
		UpdatedAt:     now,
		Tags:          tags,
		Sources:       sources,
		ActiveVersion: activeVer,
		Versions:      allVersions,
	}, nil
}

func scanRecipeVersionRow(scanner interface{ Scan(dest ...any) error }) (RecipeVersion, error) {
	var rv RecipeVersion
	var prepTime, cookTime sql.NullInt64
	var parentID sql.NullString
	var ingJSON, stepJSON string

	if err := scanner.Scan(
		&rv.ID, &rv.RecipeID, &rv.Role, &rv.Name, &rv.Servings, &rv.ServingsUnit,
		&prepTime, &cookTime, &ingJSON, &stepJSON, &rv.Notes, &rv.WhatChanged, &parentID,
		&rv.CreatedBy, &rv.CreatedAt, &rv.UpdatedAt,
	); err != nil {
		return RecipeVersion{}, err
	}
	if prepTime.Valid {
		v := int(prepTime.Int64)
		rv.PrepTimeMin = &v
	}
	if cookTime.Valid {
		v := int(cookTime.Int64)
		rv.CookTimeMin = &v
	}
	if parentID.Valid {
		v := parentID.String
		rv.ParentVersionID = &v
	}
	if err := json.Unmarshal([]byte(ingJSON), &rv.Ingredients); err != nil {
		return RecipeVersion{}, fmt.Errorf("unmarshal ingredients: %w", err)
	}
	if rv.Ingredients == nil {
		rv.Ingredients = []Ingredient{}
	}
	if err := json.Unmarshal([]byte(stepJSON), &rv.Steps); err != nil {
		return RecipeVersion{}, fmt.Errorf("unmarshal steps: %w", err)
	}
	if rv.Steps == nil {
		rv.Steps = []Step{}
	}
	return rv, nil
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

	vRows, err := s.db.QueryContext(ctx, `
		SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
		       ingredients_json, steps_json, notes, what_changed, parent_version_id,
		       created_by, created_at, updated_at
		FROM recipe_versions
		WHERE recipe_id = ?
		ORDER BY CASE role
			WHEN 'active' THEN 0
			WHEN 'variant' THEN 1
			WHEN 'experiment' THEN 2
			ELSE 3
		END ASC, created_at ASC, id ASC
	`, id)
	if err != nil {
		return Recipe{}, fmt.Errorf("get recipe versions: %w", err)
	}
	defer func() { _ = vRows.Close() }()

	r.Versions = []RecipeVersion{}
	hasActive := false
	for vRows.Next() {
		rv, err := scanRecipeVersionRow(vRows)
		if err != nil {
			return Recipe{}, fmt.Errorf("scan recipe version: %w", err)
		}
		if rv.Role == "active" {
			r.ActiveVersion = rv
			hasActive = true
		}
		r.Versions = append(r.Versions, rv)
	}
	if err := vRows.Err(); err != nil {
		return Recipe{}, fmt.Errorf("iterate recipe versions: %w", err)
	}
	if !hasActive {
		return Recipe{}, fmt.Errorf("get active recipe version: %w", sql.ErrNoRows)
	}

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

	tagsByRecipe, err := s.tagsForRecipes(ctx, []string{id})
	if err != nil {
		return Recipe{}, err
	}
	if ts, ok := tagsByRecipe[id]; ok {
		r.Tags = ts
	} else {
		r.Tags = []string{}
	}

	return r, nil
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
			return Recipe{}, fmt.Errorf("%w: title is required", ErrInvalidInput)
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

	now := s.now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		UPDATE recipes
		SET title = ?, description = ?, is_favourite = ?, is_retired = ?, is_tried = ?, in_cook_next = ?, updated_at = ?
		WHERE id = ?
	`, title, description, fav, retired, tried, cookNext, now, id); err != nil {
		return Recipe{}, fmt.Errorf("update recipe: %w", err)
	}

	if in.Tags != nil {
		if _, err := setRecipeTagsTx(ctx, tx, id, *in.Tags); err != nil {
			return Recipe{}, err
		}
	}

	if in.Sources != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_sources WHERE recipe_id = ?`, id); err != nil {
			return Recipe{}, fmt.Errorf("clear recipe sources: %w", err)
		}
		for i, src := range *in.Sources {
			srcID := uuid.NewString()
			rawURL := strings.TrimSpace(src.URL)
			canonicalURL := strings.TrimSpace(src.CanonicalURL)
			if canonicalURL == "" && rawURL != "" {
				canonicalURL = CanonicalizeURL(rawURL)
			} else if canonicalURL != "" {
				canonicalURL = CanonicalizeURL(canonicalURL)
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO recipe_sources (id, recipe_id, kind, label, url, canonical_url, sort_order)
				VALUES (?, ?, ?, ?, ?, ?, ?)
			`, srcID, id, strings.TrimSpace(src.Kind), strings.TrimSpace(src.Label), rawURL, canonicalURL, i); err != nil {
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

func (s *Store) ListRecipes(ctx context.Context, filter ListRecipesFilter) ([]RecipeSummary, error) {
	where := []string{}
	args := []any{}

	switch filter.Status {
	case "", "all":
		where = append(where, "r.is_retired = 0")
	case "favourites":
		where = append(where, "r.is_retired = 0 AND r.is_favourite = 1")
	case "untried":
		where = append(where, "r.is_retired = 0 AND r.is_tried = 0")
	case "tried":
		where = append(where, "r.is_retired = 0 AND r.is_tried = 1")
	case "in_the_lab":
		where = append(where, `r.is_retired = 0 AND EXISTS (
			SELECT 1 FROM recipe_versions rv_exp
			WHERE rv_exp.recipe_id = r.id AND rv_exp.role = 'experiment'
		)`)
	case "retired":
		where = append(where, "r.is_retired = 1")
	default:
		return nil, fmt.Errorf("%w: status must be one of all, favourites, untried, tried, in_the_lab, retired", ErrInvalidInput)
	}

	if filter.InCookNext != nil {
		where = append(where, "r.in_cook_next = ?")
		args = append(args, boolToInt(*filter.InCookNext))
	}

	for _, tag := range NormalizeTags(filter.Tags) {
		where = append(where, `EXISTS (
			SELECT 1 FROM recipe_tags rt
			JOIN tags tg ON tg.id = rt.tag_id
			WHERE rt.recipe_id = r.id AND tg.name = ?
		)`)
		args = append(args, tag)
	}

	ftsQuery := buildFTSQuery(filter.Query)
	ftsJoin := ""
	if ftsQuery != "" {
		ftsJoin = "JOIN recipes_fts ON recipes_fts.recipe_id = r.id"
		where = append(where, "recipes_fts MATCH ?")
		args = append(args, ftsQuery)
	}

	var orderBy string
	switch filter.Sort {
	case "":
		if ftsQuery != "" {
			orderBy = "bm25(recipes_fts, 0.0, 10.0, 6.0, 4.0, 3.0, 2.0, 1.5) ASC, LOWER(r.title) ASC, r.id ASC"
		} else {
			orderBy = "r.created_at DESC, LOWER(r.title) ASC, r.id ASC"
		}
	case "recently_added":
		orderBy = "r.created_at DESC, LOWER(r.title) ASC, r.id ASC"
	case "az":
		orderBy = "LOWER(r.title) ASC, r.created_at DESC, r.id ASC"
	case "recently_cooked":
		orderBy = `(SELECT MAX(m.meal_date) FROM meal_entries m WHERE m.recipe_id = r.id AND m.status = 'cooked') IS NULL ASC, ` +
			`(SELECT MAX(m.meal_date) FROM meal_entries m WHERE m.recipe_id = r.id AND m.status = 'cooked') DESC, ` +
			`LOWER(r.title) ASC, r.id ASC`
	case "least_recently_cooked":
		orderBy = `(SELECT MAX(m.meal_date) FROM meal_entries m WHERE m.recipe_id = r.id AND m.status = 'cooked') IS NOT NULL ASC, ` +
			`(SELECT MAX(m.meal_date) FROM meal_entries m WHERE m.recipe_id = r.id AND m.status = 'cooked') ASC, ` +
			`LOWER(r.title) ASC, r.id ASC`
	default:
		return nil, fmt.Errorf("%w: sort must be one of recently_added, az, recently_cooked, least_recently_cooked", ErrInvalidInput)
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
		` + ftsJoin + `
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY ` + orderBy

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list recipes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	recipes := []RecipeSummary{}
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
			return nil, fmt.Errorf("scan recipe summary: %w", err)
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
		recipes = append(recipes, r)
		ids = append(ids, r.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recipe summaries: %w", err)
	}

	if len(ids) == 0 {
		return recipes, nil
	}

	tagsByRecipe, err := s.tagsForRecipes(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range recipes {
		if ts, ok := tagsByRecipe[recipes[i].ID]; ok {
			recipes[i].Tags = ts
		}
	}
	return recipes, nil
}

func (s *Store) tagsForRecipes(ctx context.Context, recipeIDs []string) (map[string][]string, error) {
	placeholders := make([]string, len(recipeIDs))
	args := make([]any, len(recipeIDs))
	for i, id := range recipeIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT rt.recipe_id, t.name
		FROM recipe_tags rt
		JOIN tags t ON t.id = rt.tag_id
		WHERE rt.recipe_id IN (`+strings.Join(placeholders, ",")+`)
		ORDER BY t.name ASC
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("load tags for recipes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string][]string, len(recipeIDs))
	for rows.Next() {
		var recipeID, name string
		if err := rows.Scan(&recipeID, &name); err != nil {
			return nil, fmt.Errorf("scan recipe tag row: %w", err)
		}
		out[recipeID] = append(out[recipeID], name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recipe tag rows: %w", err)
	}
	return out, nil
}

// DuplicateRecipe identifies an existing Recipe matched during Stage 1 or Stage 2 duplicate checks.
type DuplicateRecipe struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

var trackingQueryParams = map[string]bool{
	"fbclid":  true,
	"gclid":   true,
	"dclid":   true,
	"gbraid":  true,
	"wbraid":  true,
	"msclkid": true,
	"twclid":  true,
	"yclid":   true,
	"igshid":  true,
	"mc_cid":  true,
	"mc_eid":  true,
	"ref":     true,
	"_ga":     true,
	"_gl":     true,
	"srsltid": true,
}

// CanonicalizeURL normalizes a recipe URL for attribution and Stage 1 deduplication:
// normalizes http/https scheme to https, lowercases host, strips default ports and leading "www.",
// removes URL fragments (including #wprm, #tasty, #recipe) and tracking query parameters,
// and strips trailing slashes.
func CanonicalizeURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return trimmed
	}

	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	port := strings.TrimSpace(u.Port())
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	host = strings.TrimPrefix(host, "www.")
	if port != "" {
		u.Host = net.JoinHostPort(host, port)
	} else {
		u.Host = host
	}
	u.Scheme = "https"
	u.Fragment = ""
	u.RawFragment = ""

	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			lk := strings.ToLower(k)
			if strings.HasPrefix(lk, "utm_") || trackingQueryParams[lk] {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
	}

	escaped := u.EscapedPath()
	trimmedEscaped := strings.TrimRight(escaped, "/")
	if trailingSlashes := len(escaped) - len(trimmedEscaped); trailingSlashes > 0 {
		u.Path = u.Path[:len(u.Path)-trailingSlashes]
		if u.RawPath != "" {
			u.RawPath = trimmedEscaped
		}
	}
	return u.String()
}

var titleTermNormalizers = []struct {
	re          *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(?i)\bcilantro\b`), "coriander"},
	{regexp.MustCompile(`(?i)\bscallions?\b`), "spring onions"},
	{regexp.MustCompile(`(?i)\bgreen onions?\b`), "spring onions"},
	{regexp.MustCompile(`(?i)\ball[- ]purpose flour\b`), "plain flour"},
	{regexp.MustCompile(`(?i)\bheavy(?:\s+whipping)?\s+cream\b`), "cream"},
	{regexp.MustCompile(`(?i)\b(?:powdered|confectioners'?)\s+sugar\b`), "icing sugar"},
	{regexp.MustCompile(`(?i)\bbell peppers?\b`), "capsicum"},
	{regexp.MustCompile(`(?i)\bzucchinis?\b`), "courgette"},
	{regexp.MustCompile(`(?i)\beggplants?\b`), "aubergine"},
	{regexp.MustCompile(`(?i)\barugula\b`), "rocket"},
	{regexp.MustCompile(`(?i)\bcornstarch\b`), "cornflour"},
	{regexp.MustCompile(`(?i)\bground beef\b`), "beef mince"},
	{regexp.MustCompile(`(?i)\bground pork\b`), "pork mince"},
	{regexp.MustCompile(`(?i)\bground lamb\b`), "lamb mince"},
}

// NormalizeRecipeTitle normalizes a recipe title for Stage 2 duplicate comparison:
// lowercases, normalizes US culinary terms to NZ/UK equivalents, replaces punctuation with spaces,
// collapses whitespace, and strips a trailing "recipe" suffix.
func NormalizeRecipeTitle(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "&", " and ")
	for _, rule := range titleTermNormalizers {
		s = rule.re.ReplaceAllString(s, rule.replacement)
	}
	var b strings.Builder
	inSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			inSpace = false
		} else if !inSpace {
			b.WriteByte(' ')
			inSpace = true
		}
	}
	norm := strings.TrimSpace(b.String())
	if strings.HasSuffix(norm, " recipe") && len(norm) > len(" recipe") {
		norm = strings.TrimSpace(strings.TrimSuffix(norm, " recipe"))
	}
	return norm
}

// FindRecipeByCanonicalURL looks up an existing non-Retired Recipe whose Source matches
// the canonicalized form of rawOrCanonicalURL (Stage 1 pre-fetch duplicate check).
func (s *Store) FindRecipeByCanonicalURL(ctx context.Context, rawOrCanonicalURL string) (*DuplicateRecipe, error) {
	canonical := CanonicalizeURL(rawOrCanonicalURL)
	if canonical == "" {
		return nil, nil
	}

	var dup DuplicateRecipe
	err := s.db.QueryRowContext(ctx, `
		SELECT r.id, r.title
		FROM recipe_sources rs
		JOIN recipes r ON r.id = rs.recipe_id
		WHERE r.is_retired = 0
		  AND rs.canonical_url = ?
		ORDER BY r.created_at DESC, r.id ASC
		LIMIT 1
	`, canonical).Scan(&dup.ID, &dup.Title)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find recipe by canonical url: %w", err)
	}
	return &dup, nil
}

// FindRecipeByNormalizedTitle looks up an existing non-Retired Recipe whose normalized
// title matches the normalized form of title (Stage 2 post-extract duplicate check).
func (s *Store) FindRecipeByNormalizedTitle(ctx context.Context, title string) (*DuplicateRecipe, error) {
	target := NormalizeRecipeTitle(title)
	if target == "" {
		return nil, nil
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, title
		FROM recipes
		WHERE is_retired = 0
		ORDER BY created_at DESC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query recipes for title duplicate check: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id, existingTitle string
		if err := rows.Scan(&id, &existingTitle); err != nil {
			return nil, fmt.Errorf("scan recipe for title duplicate check: %w", err)
		}
		if NormalizeRecipeTitle(existingTitle) == target {
			return &DuplicateRecipe{ID: id, Title: existingTitle}, nil
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recipes for title duplicate check: %w", err)
	}
	return nil, nil
}
