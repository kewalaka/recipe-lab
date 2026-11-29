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
