package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// buildFTSQuery turns a freeform user search string into a safe FTS5 MATCH expression
// with prefix matching on the final token. Returns "" when no searchable tokens exist.
func buildFTSQuery(raw string) string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()

	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, len(tokens))
	for i, tok := range tokens {
		if i == len(tokens)-1 {
			parts[i] = `"` + tok + `"*`
		} else {
			parts[i] = `"` + tok + `"`
		}
	}
	return strings.Join(parts, " ")
}

// ReindexRecipeTx rebuilds the recipes_fts row for recipeID inside an existing transaction.
// Archived versions are excluded from search indexing.
func (s *Store) ReindexRecipeTx(ctx context.Context, tx *sql.Tx, recipeID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM recipes_fts WHERE recipe_id = ?`, recipeID); err != nil {
		return fmt.Errorf("delete recipes_fts row: %w", err)
	}

	var title, description string
	err := tx.QueryRowContext(ctx, `SELECT title, description FROM recipes WHERE id = ?`, recipeID).Scan(&title, &description)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("select recipe for fts: %w", err)
	}

	tagParts, err := queryStringsTx(ctx, tx, `
		SELECT t.name
		FROM tags t
		JOIN recipe_tags rt ON rt.tag_id = t.id
		WHERE rt.recipe_id = ?
		ORDER BY t.name
	`, recipeID)
	if err != nil {
		return fmt.Errorf("select tags for fts: %w", err)
	}

	var ingredientParts []string
	var noteParts []string
	if strings.TrimSpace(description) != "" {
		noteParts = append(noteParts, description)
	}

	vRows, err := tx.QueryContext(ctx, `
		SELECT name, ingredients_json, notes, what_changed
		FROM recipe_versions
		WHERE recipe_id = ? AND role != 'archived'
	`, recipeID)
	if err != nil {
		return fmt.Errorf("select versions for fts: %w", err)
	}
	for vRows.Next() {
		var name, ingJSON, notes, whatChanged string
		if err := vRows.Scan(&name, &ingJSON, &notes, &whatChanged); err != nil {
			_ = vRows.Close()
			return fmt.Errorf("scan version for fts: %w", err)
		}
		var ings []Ingredient
		if err := json.Unmarshal([]byte(ingJSON), &ings); err == nil {
			for _, ing := range ings {
				for _, part := range []string{ing.Group, ing.Item, ing.Note, ing.OriginalText} {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						ingredientParts = append(ingredientParts, trimmed)
					}
				}
			}
		}
		for _, part := range []string{name, notes, whatChanged} {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				noteParts = append(noteParts, trimmed)
			}
		}
	}
	if err := vRows.Err(); err != nil {
		_ = vRows.Close()
		return fmt.Errorf("iterate versions for fts: %w", err)
	}
	_ = vRows.Close()

	var sourceParts []string
	sRows, err := tx.QueryContext(ctx, `
		SELECT label, url
		FROM recipe_sources
		WHERE recipe_id = ?
		ORDER BY sort_order, id
	`, recipeID)
	if err != nil {
		return fmt.Errorf("select sources for fts: %w", err)
	}
	for sRows.Next() {
		var label, rawURL string
		if err := sRows.Scan(&label, &rawURL); err != nil {
			_ = sRows.Close()
			return fmt.Errorf("scan source for fts: %w", err)
		}
		if trimmed := strings.TrimSpace(label); trimmed != "" {
			sourceParts = append(sourceParts, trimmed)
		}
		if trimmed := strings.TrimSpace(rawURL); trimmed != "" {
			sourceParts = append(sourceParts, trimmed)
		}
	}
	if err := sRows.Err(); err != nil {
		_ = sRows.Close()
		return fmt.Errorf("iterate sources for fts: %w", err)
	}
	_ = sRows.Close()

	cookNoteParts, err := queryStringsTx(ctx, tx, `
		SELECT notes
		FROM meal_entries
		WHERE recipe_id = ? AND notes != ''
	`, recipeID)
	if err != nil {
		return fmt.Errorf("select cook notes for fts: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO recipes_fts (recipe_id, title, tags, ingredients, sources, notes, cook_notes)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`,
		recipeID,
		title,
		strings.Join(tagParts, " "),
		strings.Join(ingredientParts, " "),
		strings.Join(sourceParts, " "),
		strings.Join(noteParts, " "),
		strings.Join(cookNoteParts, " "),
	)
	if err != nil {
		return fmt.Errorf("insert recipes_fts row: %w", err)
	}
	return nil
}

func queryStringsTx(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []string
	for rows.Next() {
		var val string
		if err := rows.Scan(&val); err != nil {
			return nil, err
		}
		if trimmed := strings.TrimSpace(val); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
