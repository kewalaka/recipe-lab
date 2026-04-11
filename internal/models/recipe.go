package models

import (
	"encoding/json"
	"time"
)

type Recipe struct {
	ID          string          `json:"id"`
	ParentID    *string         `json:"parentId,omitempty"`
	Title       string          `json:"title"`
	Summary     string          `json:"summary"`
	Influences  []Link          `json:"influences"`
	Ingredients []string        `json:"ingredients"`
	Method      []Step          `json:"method"`
	Metadata    json.RawMessage `json:"metadata"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

type Link struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Type  string `json:"type"` // e.g. "inspiration", "fork"
}

type Step struct {
	Order       int    `json:"order"`
	Instruction string `json:"instruction"`
	Duration    string `json:"duration,omitempty"` // e.g. "20m"
}

type Experiment struct {
	ID       string          `json:"id"`
	RecipeID string          `json:"recipeId"`
	Notes    string          `json:"notes"`
	Changes  json.RawMessage `json:"changes"` // Structured diff or description
	Rating   int             `json:"rating"`
	Verdict  string          `json:"verdict,omitempty"` // e.g. "Better", "Worse"
	Date     time.Time       `json:"date"`
	Tags     []string        `json:"tags"`
}
