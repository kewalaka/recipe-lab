package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"
)

type InstanceSettings struct {
	CookbookTitle string `json:"cookbook_title"`
	Timezone      string `json:"timezone"`
	UpdatedAt     string `json:"updated_at"`
}

type UpdateSettingsInput struct {
	CookbookTitle *string
	Timezone      *string
}

func isValidIANATimezone(tz string) bool {
	if tz == "" || strings.EqualFold(tz, "Local") {
		return false
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return false
	}
	return true
}

func (s *Store) GetSettings(ctx context.Context) (InstanceSettings, error) {
	var cfg InstanceSettings
	err := s.db.QueryRowContext(ctx, `
		SELECT cookbook_title, timezone, updated_at
		FROM instance_config
		WHERE id = 1
	`).Scan(&cfg.CookbookTitle, &cfg.Timezone, &cfg.UpdatedAt)
	if err != nil {
		return InstanceSettings{}, fmt.Errorf("get instance settings: %w", err)
	}
	return cfg, nil
}

func (s *Store) UpdateSettings(ctx context.Context, in UpdateSettingsInput) (InstanceSettings, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return InstanceSettings{}, fmt.Errorf("begin update settings tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var cfg InstanceSettings
	if err := tx.QueryRowContext(ctx, `
		SELECT cookbook_title, timezone, updated_at
		FROM instance_config
		WHERE id = 1
	`).Scan(&cfg.CookbookTitle, &cfg.Timezone, &cfg.UpdatedAt); err != nil {
		return InstanceSettings{}, fmt.Errorf("select instance settings for update: %w", err)
	}

	if in.CookbookTitle != nil {
		title := strings.TrimSpace(*in.CookbookTitle)
		if title == "" {
			return InstanceSettings{}, fmt.Errorf("%w: cookbook_title is required", ErrInvalidInput)
		}
		cfg.CookbookTitle = title
	}

	if in.Timezone != nil {
		tz := strings.TrimSpace(*in.Timezone)
		if !isValidIANATimezone(tz) {
			return InstanceSettings{}, fmt.Errorf("%w: invalid IANA timezone %q", ErrInvalidInput, tz)
		}
		cfg.Timezone = tz
	}

	now := time.Now().UTC().Format(time.RFC3339)
	cfg.UpdatedAt = now
	if _, err := tx.ExecContext(ctx, `
		UPDATE instance_config
		SET cookbook_title = ?, timezone = ?, updated_at = ?
		WHERE id = 1
	`, cfg.CookbookTitle, cfg.Timezone, now); err != nil {
		return InstanceSettings{}, fmt.Errorf("update instance settings: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return InstanceSettings{}, fmt.Errorf("commit update settings tx: %w", err)
	}
	return cfg, nil
}

type ExportedRecipe struct {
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

type ExportedMealEntry struct {
	ID        string  `json:"id"`
	MealDate  string  `json:"meal_date"`
	RecipeID  string  `json:"recipe_id"`
	VersionID string  `json:"version_id"`
	Status    string  `json:"status"`
	Notes     string  `json:"notes"`
	CookedBy  *string `json:"cooked_by"`
	CreatedBy string  `json:"created_by"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

type BackupExport struct {
	ExportedAt     string              `json:"exported_at"`
	InstanceConfig InstanceSettings    `json:"instance_config"`
	Tags           []string            `json:"tags"`
	Recipes        []ExportedRecipe    `json:"recipes"`
	RecipeVersions []RecipeVersion     `json:"recipe_versions"`
	Sources        []RecipeSource      `json:"sources"`
	MealEntries    []ExportedMealEntry `json:"meal_entries"`
}

func (s *Store) ExportBackup(ctx context.Context) (BackupExport, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return BackupExport{}, fmt.Errorf("begin export tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var cfg InstanceSettings
	if err := tx.QueryRowContext(ctx, `
		SELECT cookbook_title, timezone, updated_at
		FROM instance_config
		WHERE id = 1
	`).Scan(&cfg.CookbookTitle, &cfg.Timezone, &cfg.UpdatedAt); err != nil {
		return BackupExport{}, fmt.Errorf("export instance_config: %w", err)
	}

	// All active tags (ordered A-Z)
	tagRows, err := tx.QueryContext(ctx, `SELECT name FROM tags ORDER BY name ASC`)
	if err != nil {
		return BackupExport{}, fmt.Errorf("export tags: %w", err)
	}
	defer func() { _ = tagRows.Close() }()
	tags := []string{}
	for tagRows.Next() {
		var name string
		if err := tagRows.Scan(&name); err != nil {
			return BackupExport{}, fmt.Errorf("scan tag: %w", err)
		}
		tags = append(tags, name)
	}
	if err := tagRows.Err(); err != nil {
		return BackupExport{}, fmt.Errorf("iterate tags: %w", err)
	}

	// All recipe tags mapped by recipe_id
	rtRows, err := tx.QueryContext(ctx, `
		SELECT rt.recipe_id, t.name
		FROM recipe_tags rt
		JOIN tags t ON t.id = rt.tag_id
		ORDER BY rt.recipe_id ASC, t.name ASC
	`)
	if err != nil {
		return BackupExport{}, fmt.Errorf("export recipe_tags: %w", err)
	}
	defer func() { _ = rtRows.Close() }()
	tagsByRecipe := make(map[string][]string)
	for rtRows.Next() {
		var rID, tName string
		if err := rtRows.Scan(&rID, &tName); err != nil {
			return BackupExport{}, fmt.Errorf("scan recipe_tag: %w", err)
		}
		tagsByRecipe[rID] = append(tagsByRecipe[rID], tName)
	}
	if err := rtRows.Err(); err != nil {
		return BackupExport{}, fmt.Errorf("iterate recipe_tags: %w", err)
	}

	// All sources
	srcRows, err := tx.QueryContext(ctx, `
		SELECT id, recipe_id, kind, label, url, canonical_url, sort_order
		FROM recipe_sources
		ORDER BY recipe_id ASC, sort_order ASC, id ASC
	`)
	if err != nil {
		return BackupExport{}, fmt.Errorf("export sources: %w", err)
	}
	defer func() { _ = srcRows.Close() }()
	allSources := []RecipeSource{}
	sourcesByRecipe := make(map[string][]RecipeSource)
	for srcRows.Next() {
		var src RecipeSource
		var recipeID string
		if err := srcRows.Scan(&src.ID, &recipeID, &src.Kind, &src.Label, &src.URL, &src.CanonicalURL, &src.SortOrder); err != nil {
			return BackupExport{}, fmt.Errorf("scan source: %w", err)
		}
		src.RecipeID = recipeID
		allSources = append(allSources, src)
		sourcesByRecipe[recipeID] = append(sourcesByRecipe[recipeID], src)
	}
	if err := srcRows.Err(); err != nil {
		return BackupExport{}, fmt.Errorf("iterate sources: %w", err)
	}

	// All recipe versions (active, variant, experiment, archived)
	vRows, err := tx.QueryContext(ctx, `
		SELECT id, recipe_id, role, name, servings, servings_unit, prep_time_min, cook_time_min,
		       ingredients_json, steps_json, notes, what_changed, parent_version_id,
		       created_by, created_at, updated_at
		FROM recipe_versions
		ORDER BY recipe_id ASC, created_at ASC, id ASC
	`)
	if err != nil {
		return BackupExport{}, fmt.Errorf("export recipe_versions: %w", err)
	}
	defer func() { _ = vRows.Close() }()
	allVersions := []RecipeVersion{}
	versionsByRecipe := make(map[string][]RecipeVersion)
	activeVersionByRecipe := make(map[string]RecipeVersion)
	for vRows.Next() {
		var v RecipeVersion
		var prepTime, cookTime sql.NullInt64
		var parentID sql.NullString
		var ingJSON, stepJSON string
		if err := vRows.Scan(
			&v.ID, &v.RecipeID, &v.Role, &v.Name, &v.Servings, &v.ServingsUnit,
			&prepTime, &cookTime, &ingJSON, &stepJSON, &v.Notes, &v.WhatChanged, &parentID,
			&v.CreatedBy, &v.CreatedAt, &v.UpdatedAt,
		); err != nil {
			return BackupExport{}, fmt.Errorf("scan recipe_version: %w", err)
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
			return BackupExport{}, fmt.Errorf("unmarshal version ingredients: %w", err)
		}
		if v.Ingredients == nil {
			v.Ingredients = []Ingredient{}
		}
		if err := json.Unmarshal([]byte(stepJSON), &v.Steps); err != nil {
			return BackupExport{}, fmt.Errorf("unmarshal version steps: %w", err)
		}
		if v.Steps == nil {
			v.Steps = []Step{}
		}
		allVersions = append(allVersions, v)
		versionsByRecipe[v.RecipeID] = append(versionsByRecipe[v.RecipeID], v)
		if v.Role == "active" {
			activeVersionByRecipe[v.RecipeID] = v
		}
	}
	if err := vRows.Err(); err != nil {
		return BackupExport{}, fmt.Errorf("iterate recipe_versions: %w", err)
	}

	// All recipes
	rRows, err := tx.QueryContext(ctx, `
		SELECT id, title, description, hero_image_key, is_favourite, is_retired, is_tried, in_cook_next,
		       created_by, created_at, updated_at
		FROM recipes
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return BackupExport{}, fmt.Errorf("export recipes: %w", err)
	}
	defer func() { _ = rRows.Close() }()
	recipes := []ExportedRecipe{}
	for rRows.Next() {
		var r ExportedRecipe
		var heroKey sql.NullString
		var fav, retired, tried, cookNext int
		if err := rRows.Scan(
			&r.ID, &r.Title, &r.Description, &heroKey, &fav, &retired, &tried, &cookNext,
			&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return BackupExport{}, fmt.Errorf("scan recipe: %w", err)
		}
		if heroKey.Valid {
			val := heroKey.String
			r.HeroImageKey = &val
		}
		r.IsFavourite = fav != 0
		r.IsRetired = retired != 0
		r.IsTried = tried != 0
		r.InCookNext = cookNext != 0

		if ts, ok := tagsByRecipe[r.ID]; ok {
			r.Tags = ts
		} else {
			r.Tags = []string{}
		}
		if srcs, ok := sourcesByRecipe[r.ID]; ok {
			r.Sources = srcs
		} else {
			r.Sources = []RecipeSource{}
		}
		if vs, ok := versionsByRecipe[r.ID]; ok {
			r.Versions = vs
		} else {
			r.Versions = []RecipeVersion{}
		}
		r.ActiveVersion = activeVersionByRecipe[r.ID]
		recipes = append(recipes, r)
	}
	if err := rRows.Err(); err != nil {
		return BackupExport{}, fmt.Errorf("iterate recipes: %w", err)
	}

	// All meal entries
	mRows, err := tx.QueryContext(ctx, `
		SELECT id, meal_date, recipe_id, version_id, status, notes, cooked_by, created_by, created_at, updated_at
		FROM meal_entries
		ORDER BY meal_date DESC, created_at ASC, id ASC
	`)
	if err != nil {
		return BackupExport{}, fmt.Errorf("export meal_entries: %w", err)
	}
	defer func() { _ = mRows.Close() }()
	mealEntries := []ExportedMealEntry{}
	for mRows.Next() {
		var m ExportedMealEntry
		var cookedBy sql.NullString
		if err := mRows.Scan(
			&m.ID, &m.MealDate, &m.RecipeID, &m.VersionID, &m.Status, &m.Notes,
			&cookedBy, &m.CreatedBy, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return BackupExport{}, fmt.Errorf("scan meal_entry: %w", err)
		}
		if cookedBy.Valid {
			val := cookedBy.String
			m.CookedBy = &val
		}
		mealEntries = append(mealEntries, m)
	}
	if err := mRows.Err(); err != nil {
		return BackupExport{}, fmt.Errorf("iterate meal_entries: %w", err)
	}

	return BackupExport{
		ExportedAt:     time.Now().UTC().Format(time.RFC3339),
		InstanceConfig: cfg,
		Tags:           tags,
		Recipes:        recipes,
		RecipeVersions: allVersions,
		Sources:        allSources,
		MealEntries:    mealEntries,
	}, nil
}
