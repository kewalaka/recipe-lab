package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// StarterVocabulary is the 30-tag flat lowercase starter vocabulary from the v1 spec.
var StarterVocabulary = []string{
	// Meal/course
	"breakfast", "lunch", "dinner", "side", "dessert", "baking", "snack", "sauce",
	// Cuisine
	"italian", "asian", "indian", "mexican", "mediterranean", "middle-eastern", "british",
	// Protein/diet
	"chicken", "beef", "pork", "lamb", "seafood", "vegetarian", "vegan", "pasta", "noodles", "rice",
	// Style/equipment
	"weeknight", "quick", "slow-cook", "one-pot", "bbq",
}

type TagCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// NormalizeTag converts a raw tag into a trimmed, lowercase, single-word or hyphenated token.
// Returns "" if the input contains no letters or digits.
func NormalizeTag(raw string) string {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" {
		return ""
	}

	var b strings.Builder
	b.Grow(len(trimmed))
	prevHyphen := true // suppress leading hyphens
	for _, r := range trimmed {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevHyphen = false
		case r == '-' || r == '_' || unicode.IsSpace(r):
			if !prevHyphen {
				b.WriteByte('-')
				prevHyphen = true
			}
		}
	}

	return strings.TrimRight(b.String(), "-")
}

// NormalizeTags normalizes, deduplicates, and sorts a list of raw tags.
func NormalizeTags(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		norm := NormalizeTag(item)
		if norm == "" {
			continue
		}
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	sort.Strings(out)
	return out
}

func setRecipeTagsTx(ctx context.Context, tx *sql.Tx, recipeID string, rawTags []string) ([]string, error) {
	tags := NormalizeTags(rawTags)

	if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_tags WHERE recipe_id = ?`, recipeID); err != nil {
		return nil, fmt.Errorf("clear recipe_tags: %w", err)
	}

	for _, name := range tags {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tags (name) VALUES (?)`, name); err != nil {
			return nil, fmt.Errorf("insert tag %q: %w", name, err)
		}
		var tagID int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE name = ?`, name).Scan(&tagID); err != nil {
			return nil, fmt.Errorf("select tag id %q: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO recipe_tags (recipe_id, tag_id) VALUES (?, ?)`, recipeID, tagID); err != nil {
			return nil, fmt.Errorf("link recipe tag %q: %w", name, err)
		}
	}

	if err := pruneUnusedTagsTx(ctx, tx); err != nil {
		return nil, err
	}
	return tags, nil
}

func pruneUnusedTagsTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM tags
		WHERE NOT EXISTS (
			SELECT 1 FROM recipe_tags rt WHERE rt.tag_id = tags.id
		)
	`); err != nil {
		return fmt.Errorf("prune unused tags: %w", err)
	}
	return nil
}

func (s *Store) ListTags(ctx context.Context) ([]TagCount, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.name, COUNT(rt.recipe_id) AS recipe_count
		FROM tags t
		JOIN recipe_tags rt ON rt.tag_id = t.id
		GROUP BY t.id, t.name
		ORDER BY recipe_count DESC, t.name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []TagCount{}
	for rows.Next() {
		var tc TagCount
		if err := rows.Scan(&tc.Name, &tc.Count); err != nil {
			return nil, fmt.Errorf("scan tag count: %w", err)
		}
		out = append(out, tc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tag counts: %w", err)
	}
	return out, nil
}
