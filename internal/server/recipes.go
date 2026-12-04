package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/kewalaka/recipe-lab/internal/store"
)

type createRecipeRequest struct {
	Title        string                    `json:"title"`
	Description  string                    `json:"description"`
	Servings     float64                   `json:"servings"`
	ServingsUnit string                    `json:"servings_unit"`
	PrepTimeMin  *int                      `json:"prep_time_min"`
	CookTimeMin  *int                      `json:"cook_time_min"`
	Ingredients  []store.Ingredient        `json:"ingredients"`
	Steps        []store.Step              `json:"steps"`
	Notes        string                    `json:"notes"`
	Sources      []store.RecipeSourceInput `json:"sources"`
	Tags         []string                  `json:"tags"`
}

type patchRecipeRequest struct {
	IsFavourite *bool     `json:"is_favourite"`
	IsRetired   *bool     `json:"is_retired"`
	IsTried     *bool     `json:"is_tried"`
	InCookNext  *bool     `json:"in_cook_next"`
	Tags        *[]string `json:"tags"`
}

func validSourceKind(kind string) bool {
	switch kind {
	case "url", "wayback", "book", "person":
		return true
	default:
		return false
	}
}

func (s *Server) handleCreateRecipe(w http.ResponseWriter, r *http.Request) {
	var req createRecipeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if strings.TrimSpace(req.Title) == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	if req.Servings < 0 {
		writeError(w, http.StatusBadRequest, "servings must not be negative")
		return
	}
	if req.PrepTimeMin != nil && *req.PrepTimeMin < 0 {
		writeError(w, http.StatusBadRequest, "prep_time_min must not be negative")
		return
	}
	if req.CookTimeMin != nil && *req.CookTimeMin < 0 {
		writeError(w, http.StatusBadRequest, "cook_time_min must not be negative")
		return
	}
	for _, src := range req.Sources {
		if !validSourceKind(strings.TrimSpace(src.Kind)) {
			writeError(w, http.StatusBadRequest, "source kind must be one of url, wayback, book, person")
			return
		}
		if strings.TrimSpace(src.Label) == "" {
			writeError(w, http.StatusBadRequest, "source label is required")
			return
		}
	}

	user := authenticatedUser(r.Context())
	recipe, err := s.store.CreateRecipe(r.Context(), store.CreateRecipeInput{
		Title:        req.Title,
		Description:  req.Description,
		Servings:     req.Servings,
		ServingsUnit: req.ServingsUnit,
		PrepTimeMin:  req.PrepTimeMin,
		CookTimeMin:  req.CookTimeMin,
		Ingredients:  req.Ingredients,
		Steps:        req.Steps,
		Notes:        req.Notes,
		Sources:      req.Sources,
		Tags:         req.Tags,
		CreatedBy:    user.Email,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create recipe")
		return
	}

	writeJSON(w, http.StatusCreated, recipe)
}

func (s *Server) handleListRecipes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	var rawTags []string
	for _, v := range q["tag"] {
		for _, part := range strings.Split(v, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				rawTags = append(rawTags, trimmed)
			}
		}
	}

	var inCookNext *bool
	switch strings.ToLower(strings.TrimSpace(q.Get("in_cook_next"))) {
	case "":
	case "1", "true":
		v := true
		inCookNext = &v
	case "0", "false":
		v := false
		inCookNext = &v
	default:
		writeError(w, http.StatusBadRequest, "invalid in_cook_next parameter")
		return
	}

	recipes, err := s.store.ListRecipes(r.Context(), store.ListRecipesFilter{
		Status:     strings.TrimSpace(q.Get("status")),
		Tags:       rawTags,
		Sort:       strings.TrimSpace(q.Get("sort")),
		Query:      strings.TrimSpace(q.Get("q")),
		InCookNext: inCookNext,
	})
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list recipes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": recipes})
}

func (s *Server) handleGetRecipe(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	recipe, err := s.store.GetRecipe(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load recipe")
		return
	}
	writeJSON(w, http.StatusOK, recipe)
}

func (s *Server) handlePatchRecipe(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req patchRecipeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	recipe, err := s.store.UpdateRecipe(r.Context(), id, store.UpdateRecipeInput{
		IsFavourite: req.IsFavourite,
		IsRetired:   req.IsRetired,
		IsTried:     req.IsTried,
		InCookNext:  req.InCookNext,
		Tags:        req.Tags,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe not found")
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update recipe")
		return
	}
	writeJSON(w, http.StatusOK, recipe)
}

func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.store.ListTags(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list tags")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tags":               tags,
		"starter_vocabulary": store.StarterVocabulary,
	})
}
