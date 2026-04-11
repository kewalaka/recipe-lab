package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/stumace/recipelab2/internal/models"
)

func (s *RecipeStore) Fork(ctx context.Context, parentID string, title string) (*models.Recipe, error) {
	// 1. Fetch parent
	// For simplicity, we can do this in one SQL transaction or fetching in Go.
	// Let's do it in SQL to be atomic-ish.

	// Wait, we need the parent's content to copy.
	// Let's fetch the parent first.
	parent, err := s.Get(ctx, parentID)
	if err != nil {
		return nil, fmt.Errorf("failed to get parent recipe: %w", err)
	}

	// 2. Create new recipe
	newRecipe := &models.Recipe{
		ParentID:    &parentID,
		Title:       title,
		Summary:     fmt.Sprintf("Fork of %s", parent.Title),
		Influences:  parent.Influences, // Copy or Append? Maybe append the parent as influence?
		Ingredients: parent.Ingredients,
		Method:      parent.Method,
		Metadata:    parent.Metadata,
	}

	// Add parent to influences
	newRecipe.Influences = append(newRecipe.Influences, models.Link{
		URL:   fmt.Sprintf("/recipes/%s", parentID), // Internal link
		Title: parent.Title,
		Type:  "fork_parent",
	})

	if err := s.Create(ctx, newRecipe); err != nil {
		return nil, err
	}

	return newRecipe, nil
}

func (s *RecipeStore) Get(ctx context.Context, id string) (*models.Recipe, error) {
	query := `
		SELECT id, title, summary, influences, ingredients, method, metadata, created_at, updated_at
		FROM recipes
		WHERE id = $1
	`
	var r models.Recipe
	var influences, ingredients, method []byte

	err := s.db.QueryRow(ctx, query, id).Scan(
		&r.ID,
		&r.Title,
		&r.Summary,
		&influences,
		&ingredients,
		&method,
		&r.Metadata,
		&r.CreatedAt,
		&r.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	if len(influences) > 0 {
		json.Unmarshal(influences, &r.Influences)
	}
	if len(ingredients) > 0 {
		json.Unmarshal(ingredients, &r.Ingredients)
	}
	if len(method) > 0 {
		json.Unmarshal(method, &r.Method)
	}

	return &r, nil
}
