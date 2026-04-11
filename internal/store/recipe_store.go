package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stumace/recipelab2/internal/models"
)

type RecipeStore struct {
	db *pgxpool.Pool
}

func NewRecipeStore(db *pgxpool.Pool) *RecipeStore {
	return &RecipeStore{db: db}
}

func (s *RecipeStore) Create(ctx context.Context, r *models.Recipe) error {
	query := `
		INSERT INTO recipes (title, summary, influences, ingredients, method, metadata)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at
	`
	// Handle nil slices for JSONB (pgx might handle them, but safer to start with what we have)
	// We might need to marshal slices to JSON before sending if using []string directly with JSONB column type?
	// pgx usually handles serialization if the struct fields match.
	// But our struct has specific JSON types. Let's rely on pgx's native support for now if registered,
	// or perform manual marshaling if needed. For simplicity, let's marshal to []byte/string if automatic mapping fails.

	// Actually, pgx/v5 with Scan/Exec can handle basic types. However, for JSONB columns and Go structs/slices,
	// passing them directly often requires them to implement Valuer or be marshaled.
	// A common pattern is to just Marshal them here.

	influencesJSON, _ := json.Marshal(r.Influences)
	ingredientsJSON, _ := json.Marshal(r.Ingredients)
	methodJSON, _ := json.Marshal(r.Method)

	err := s.db.QueryRow(ctx, query,
		r.Title,
		r.Summary,
		influencesJSON,
		ingredientsJSON,
		methodJSON,
		r.Metadata,
	).Scan(&r.ID, &r.CreatedAt, &r.UpdatedAt)

	return err
}

func (s *RecipeStore) List(ctx context.Context) ([]models.Recipe, error) {
	query := `
		SELECT id, title, summary, influences, ingredients, method, metadata, created_at, updated_at
		FROM recipes
		ORDER BY created_at DESC
	`
	rows, err := s.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var recipes []models.Recipe
	for rows.Next() {
		var r models.Recipe
		var influences, ingredients, method []byte

		err := rows.Scan(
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

		// Unmarshal JSONB fields back to structs
		if len(influences) > 0 {
			json.Unmarshal(influences, &r.Influences)
		}
		if len(ingredients) > 0 {
			json.Unmarshal(ingredients, &r.Ingredients)
		}
		if len(method) > 0 {
			json.Unmarshal(method, &r.Method)
		}

		recipes = append(recipes, r)
	}

	return recipes, nil
}
