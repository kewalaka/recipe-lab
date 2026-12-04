package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/kewalaka/recipe-lab/internal/store"
)

type createMealRequest struct {
	MealDate  string               `json:"meal_date"`
	RecipeID  string               `json:"recipe_id"`
	VersionID string               `json:"version_id"`
	Status    string               `json:"status"`
	Notes     string               `json:"notes"`
	CookedBy  store.OptionalString `json:"cooked_by"`
}

type patchMealRequest struct {
	MealDate  *string              `json:"meal_date"`
	VersionID *string              `json:"version_id"`
	Status    *string              `json:"status"`
	Notes     *string              `json:"notes"`
	CookedBy  store.OptionalString `json:"cooked_by"`
}

func (s *Server) handleListMeals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	var upcoming bool
	switch strings.ToLower(strings.TrimSpace(q.Get("upcoming"))) {
	case "", "0", "false":
		upcoming = false
	case "1", "true":
		upcoming = true
	default:
		writeError(w, http.StatusBadRequest, "invalid upcoming parameter")
		return
	}

	meals, today, err := s.store.ListMeals(r.Context(), store.ListMealsFilter{
		Status:   strings.TrimSpace(q.Get("status")),
		Upcoming: upcoming,
		RecipeID: strings.TrimSpace(q.Get("recipe_id")),
		Query:    strings.TrimSpace(q.Get("q")),
	})
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list meals")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"meals": meals,
		"today": today,
	})
}

func (s *Server) handleCreateMeal(w http.ResponseWriter, r *http.Request) {
	var req createMealRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	user := authenticatedUser(r.Context())
	entry, err := s.store.CreateMealEntry(r.Context(), store.CreateMealEntryInput{
		MealDate:  req.MealDate,
		RecipeID:  req.RecipeID,
		VersionID: req.VersionID,
		Status:    req.Status,
		Notes:     req.Notes,
		CookedBy:  req.CookedBy,
		CreatedBy: user.Email,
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
		writeError(w, http.StatusInternalServerError, "failed to create meal entry")
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

func (s *Server) handlePatchMeal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req patchMealRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	user := authenticatedUser(r.Context())
	entry, err := s.store.UpdateMealEntry(r.Context(), id, store.UpdateMealEntryInput{
		MealDate:   req.MealDate,
		VersionID:  req.VersionID,
		Status:     req.Status,
		Notes:      req.Notes,
		CookedBy:   req.CookedBy,
		ActingUser: user.Email,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "meal entry not found")
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update meal entry")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleDeleteMeal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DeleteMealEntry(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "meal entry not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete meal entry")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListIdeas(w http.ResponseWriter, r *http.Request) {
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	ideas, err := s.store.ListIdeas(r.Context(), scope)
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list ideas")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ideas": ideas})
}
