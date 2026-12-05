package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/media"
	"github.com/kewalaka/recipe-lab/internal/store"
)

type createRecipeRequest struct {
	Title             string                    `json:"title"`
	Description       string                    `json:"description"`
	Servings          float64                   `json:"servings"`
	ServingsUnit      string                    `json:"servings_unit"`
	PrepTimeMin       *int                      `json:"prep_time_min"`
	CookTimeMin       *int                      `json:"cook_time_min"`
	Ingredients       []store.Ingredient        `json:"ingredients"`
	Steps             []store.Step              `json:"steps"`
	Notes             string                    `json:"notes"`
	Sources           []store.RecipeSourceInput `json:"sources"`
	Tags              []string                  `json:"tags"`
	InCookNext        bool                      `json:"in_cook_next"`
	CandidateImageURL string                    `json:"candidate_image_url"`
}

type patchRecipeRequest struct {
	Title       *string                    `json:"title"`
	Description *string                    `json:"description"`
	IsFavourite *bool                      `json:"is_favourite"`
	IsRetired   *bool                      `json:"is_retired"`
	IsTried     *bool                      `json:"is_tried"`
	InCookNext  *bool                      `json:"in_cook_next"`
	Tags        *[]string                  `json:"tags"`
	Sources     *[]store.RecipeSourceInput `json:"sources"`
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
	for i := range req.Sources {
		src := &req.Sources[i]
		if !validSourceKind(strings.TrimSpace(src.Kind)) {
			writeError(w, http.StatusBadRequest, "source kind must be one of url, wayback, book, person")
			return
		}
		if strings.TrimSpace(src.Label) == "" {
			writeError(w, http.StatusBadRequest, "source label is required")
			return
		}
		if strings.TrimSpace(src.URL) != "" && strings.TrimSpace(src.CanonicalURL) == "" {
			src.CanonicalURL = importer.CanonicalizeURL(src.URL)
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
		InCookNext:   req.InCookNext,
		CreatedBy:    user.Email,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create recipe")
		return
	}

	if candidateImageURL := strings.TrimSpace(req.CandidateImageURL); candidateImageURL != "" && s.cfg.Media != nil {
		if updated, ok := s.attachCandidateHeroImage(r.Context(), recipe.ID, candidateImageURL); ok {
			recipe = updated
		}
	}

	writeJSON(w, http.StatusCreated, recipe)
}

func (s *Server) attachCandidateHeroImage(ctx context.Context, recipeID, imageURL string) (store.Recipe, bool) {
	select {
	case s.imageSem <- struct{}{}:
		defer func() { <-s.imageSem }()
	case <-ctx.Done():
		s.logger.Warn("candidate hero image skipped due to canceled context", "recipe_id", recipeID, "image_url", imageURL)
		return store.Recipe{}, false
	}

	rawBytes, err := importer.FetchImage(ctx, s.httpClient, imageURL, media.MaxUploadBytes)
	if err != nil {
		s.logger.Warn("candidate hero image fetch failed; saving recipe without hero photo",
			"recipe_id", recipeID,
			"image_url", imageURL,
			"error", err,
		)
		return store.Recipe{}, false
	}

	jpegBytes, err := media.ProcessHeroImage(bytes.NewReader(rawBytes))
	if err != nil {
		s.logger.Warn("candidate hero image processing failed; saving recipe without hero photo",
			"recipe_id", recipeID,
			"image_url", imageURL,
			"error", err,
		)
		return store.Recipe{}, false
	}

	key := fmt.Sprintf("recipes/%s/%s.jpg", recipeID, uuid.NewString())
	if err := s.cfg.Media.Put(ctx, key, jpegBytes); err != nil {
		s.logger.Warn("candidate hero image storage failed; saving recipe without hero photo",
			"recipe_id", recipeID,
			"image_url", imageURL,
			"error", err,
		)
		return store.Recipe{}, false
	}

	if _, err := s.store.SetRecipeHeroImage(ctx, recipeID, &key); err != nil {
		_ = s.cfg.Media.Delete(context.Background(), key)
		s.logger.Warn("candidate hero image db update failed; saving recipe without hero photo",
			"recipe_id", recipeID,
			"image_url", imageURL,
			"error", err,
		)
		return store.Recipe{}, false
	}

	s.ReconcilePendingMediaDeletions(ctx)

	updated, err := s.store.GetRecipe(ctx, recipeID)
	if err != nil {
		s.logger.Warn("failed to reload recipe after candidate hero image update",
			"recipe_id", recipeID,
			"error", err,
		)
		return store.Recipe{}, false
	}
	return updated, true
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

	if req.Title != nil && strings.TrimSpace(*req.Title) == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	if req.Sources != nil {
		sources := *req.Sources
		for i := range sources {
			src := &sources[i]
			if !validSourceKind(strings.TrimSpace(src.Kind)) {
				writeError(w, http.StatusBadRequest, "source kind must be one of url, wayback, book, person")
				return
			}
			if strings.TrimSpace(src.Label) == "" {
				writeError(w, http.StatusBadRequest, "source label is required")
				return
			}
			if strings.TrimSpace(src.URL) != "" && strings.TrimSpace(src.CanonicalURL) == "" {
				src.CanonicalURL = importer.CanonicalizeURL(src.URL)
			}
		}
		req.Sources = &sources
	}

	recipe, err := s.store.UpdateRecipe(r.Context(), id, store.UpdateRecipeInput{
		Title:       req.Title,
		Description: req.Description,
		IsFavourite: req.IsFavourite,
		IsRetired:   req.IsRetired,
		IsTried:     req.IsTried,
		InCookNext:  req.InCookNext,
		Tags:        req.Tags,
		Sources:     req.Sources,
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

type patchRecipeVersionRequest struct {
	Name         *string             `json:"name"`
	Servings     *float64            `json:"servings"`
	ServingsUnit *string             `json:"servings_unit"`
	PrepTimeMin  store.OptionalInt   `json:"prep_time_min"`
	CookTimeMin  store.OptionalInt   `json:"cook_time_min"`
	Ingredients  *[]store.Ingredient `json:"ingredients"`
	Steps        *[]store.Step       `json:"steps"`
	Notes        *string             `json:"notes"`
	WhatChanged  *string             `json:"what_changed"`
}

func (s *Server) handlePatchRecipeVersion(w http.ResponseWriter, r *http.Request) {
	recipeID := r.PathValue("id")
	versionID := r.PathValue("vid")

	var req patchRecipeVersionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if req.Servings != nil && *req.Servings < 0 {
		writeError(w, http.StatusBadRequest, "servings must not be negative")
		return
	}
	if req.PrepTimeMin.Set && req.PrepTimeMin.Value != nil && *req.PrepTimeMin.Value < 0 {
		writeError(w, http.StatusBadRequest, "prep_time_min must not be negative")
		return
	}
	if req.CookTimeMin.Set && req.CookTimeMin.Value != nil && *req.CookTimeMin.Value < 0 {
		writeError(w, http.StatusBadRequest, "cook_time_min must not be negative")
		return
	}

	// When iterating an open Experiment via its freeform what_changed text box
	// (without manual ingredient/step arrays), apply the new tweak directly
	// to the current Experiment version using the AI editor.
	if req.WhatChanged != nil && req.Ingredients == nil && req.Steps == nil {
		recipe, err := s.store.GetRecipe(r.Context(), recipeID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "recipe version not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load recipe")
			return
		}
		var target *store.RecipeVersion
		for i := range recipe.Versions {
			if recipe.Versions[i].ID == versionID {
				target = &recipe.Versions[i]
				break
			}
		}
		if target == nil {
			writeError(w, http.StatusNotFound, "recipe version not found")
			return
		}
		if target.Role == "archived" {
			writeError(w, http.StatusConflict, "archived recipe versions cannot be edited")
			return
		}
		if target.Role == "experiment" {
			if strings.TrimSpace(*req.WhatChanged) == "" {
				writeError(w, http.StatusBadRequest, "what_changed is required")
				return
			}
			if s.experimentEditor == nil {
				writeError(w, http.StatusServiceUnavailable, "experiment AI editor is not configured")
				return
			}
			edited, err := s.experimentEditor.EditExperiment(r.Context(), importer.ExperimentEditInput{
				RecipeTitle: recipe.Title,
				BaseVersion: *target,
				WhatChanged: *req.WhatChanged,
			})
			if err != nil {
				if errors.Is(err, importer.ErrExperimentEditFailed) {
					writeError(w, http.StatusUnprocessableEntity, err.Error())
					return
				}
				s.logger.Error("experiment AI edit failed", "error", err)
				writeError(w, http.StatusBadGateway, "failed to apply experiment changes")
				return
			}
			if req.Servings == nil && edited.Servings > 0 {
				req.Servings = &edited.Servings
			}
			if req.ServingsUnit == nil && strings.TrimSpace(edited.ServingsUnit) != "" {
				req.ServingsUnit = &edited.ServingsUnit
			}
			if !req.PrepTimeMin.Set && edited.PrepTimeMin != nil {
				req.PrepTimeMin = store.OptionalInt{Set: true, Value: edited.PrepTimeMin}
			}
			if !req.CookTimeMin.Set && edited.CookTimeMin != nil {
				req.CookTimeMin = store.OptionalInt{Set: true, Value: edited.CookTimeMin}
			}
			req.Ingredients = &edited.Ingredients
			req.Steps = &edited.Steps
			combinedWhatChanged := strings.TrimSpace(edited.WhatChanged)
			if combinedWhatChanged == "" {
				combinedWhatChanged = strings.TrimSpace(*req.WhatChanged)
			}
			if prev := strings.TrimSpace(target.WhatChanged); prev != "" && !strings.Contains(strings.ToLower(combinedWhatChanged), strings.ToLower(prev)) {
				combinedWhatChanged = prev + "; " + combinedWhatChanged
			}
			req.WhatChanged = &combinedWhatChanged
			if req.Notes == nil && strings.TrimSpace(edited.Notes) != "" {
				req.Notes = &edited.Notes
			}
			if req.Name == nil && strings.TrimSpace(target.Name) == "" {
				req.Name = &edited.Name
			}
		}
	}

	version, err := s.store.UpdateRecipeVersion(r.Context(), recipeID, versionID, store.UpdateRecipeVersionInput{
		Name:         req.Name,
		Servings:     req.Servings,
		ServingsUnit: req.ServingsUnit,
		PrepTimeMin:  req.PrepTimeMin,
		CookTimeMin:  req.CookTimeMin,
		Ingredients:  req.Ingredients,
		Steps:        req.Steps,
		Notes:        req.Notes,
		WhatChanged:  req.WhatChanged,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe version not found")
		return
	}
	if errors.Is(err, store.ErrImmutableVersion) {
		writeError(w, http.StatusConflict, "archived recipe versions cannot be edited")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update recipe version")
		return
	}
	writeJSON(w, http.StatusOK, version)
}

func (s *Server) handleUploadRecipeImage(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Media == nil {
		writeError(w, http.StatusServiceUnavailable, "image storage unavailable")
		return
	}
	recipeID := r.PathValue("id")
	if _, err := s.store.GetRecipe(r.Context(), recipeID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load recipe")
		return
	}

	// Allow small multipart framing overhead; ProcessHeroImage enforces the exact 10 MB file limit.
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxUploadBytes+512*1024)
	if err := r.ParseMultipartForm(media.MaxUploadBytes); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "image exceeds 10 MB limit")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, _, err := r.FormFile("image")
	if err != nil {
		writeError(w, http.StatusBadRequest, "image file is required")
		return
	}
	defer func() { _ = file.Close() }()

	select {
	case s.imageSem <- struct{}{}:
		defer func() { <-s.imageSem }()
	case <-r.Context().Done():
		return
	}

	jpegBytes, err := media.ProcessHeroImage(file)
	if errors.Is(err, media.ErrTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "image exceeds 10 MB limit")
		return
	}
	if errors.Is(err, media.ErrInvalidImage) {
		writeError(w, http.StatusBadRequest, "unsupported or corrupt image; upload a JPEG, PNG, or WebP file")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to process image")
		return
	}

	key := fmt.Sprintf("recipes/%s/%s.jpg", recipeID, uuid.NewString())
	if err := s.cfg.Media.Put(r.Context(), key, jpegBytes); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store image")
		return
	}

	if _, err := s.store.SetRecipeHeroImage(r.Context(), recipeID, &key); err != nil {
		// Persistence did not commit, so it is safe to delete the newly uploaded blob.
		_ = s.cfg.Media.Delete(context.Background(), key)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "recipe not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to save recipe image")
		return
	}

	s.ReconcilePendingMediaDeletions(r.Context())

	updated, err := s.store.GetRecipe(r.Context(), recipeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load updated recipe")
		return
	}

	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleGetRecipeImage(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Media == nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	recipeID := r.PathValue("id")
	recipe, err := s.store.GetRecipe(r.Context(), recipeID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load recipe")
		return
	}
	if recipe.HeroImageKey == nil || *recipe.HeroImageKey == "" {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}

	data, err := s.cfg.Media.Get(r.Context(), *recipe.HeroImageKey)
	if errors.Is(err, media.ErrNotFound) {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load image")
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleDeleteRecipeImage(w http.ResponseWriter, r *http.Request) {
	recipeID := r.PathValue("id")
	if _, err := s.store.SetRecipeHeroImage(r.Context(), recipeID, nil); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "recipe not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to remove recipe image")
		return
	}
	s.ReconcilePendingMediaDeletions(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// ReconcilePendingMediaDeletions retries deleting any previously replaced or
// removed media keys recorded in SQLite, clearing each row once storage deletion succeeds.
func (s *Server) ReconcilePendingMediaDeletions(ctx context.Context) {
	if s.cfg.Media == nil {
		return
	}
	keys, err := s.store.ListPendingMediaDeletions(ctx)
	if err != nil {
		return
	}
	for _, key := range keys {
		if err := s.cfg.Media.Delete(ctx, key); err != nil {
			continue
		}
		_ = s.store.CompletePendingMediaDeletion(ctx, key)
	}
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
