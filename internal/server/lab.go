package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/store"
	"github.com/kewalaka/recipe-lab/internal/telemetry"
)

type createExperimentRequest struct {
	WhatChanged     string `json:"what_changed"`
	Name            string `json:"name"`
	ParentVersionID string `json:"parent_version_id"`
	Notes           string `json:"notes"`
}

type keepAsVariantRequest struct {
	Name string `json:"name"`
}

type archiveVersionRequest struct {
	Notes string `json:"notes"`
}

func (s *Server) handleGetLab(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListLabExperiments(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list lab experiments")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"experiments": items,
		"count":       len(items),
	})
}

func (s *Server) handleCreateExperiment(w http.ResponseWriter, r *http.Request) {
	recipeID := r.PathValue("id")

	var req createExperimentRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if strings.TrimSpace(req.WhatChanged) == "" {
		writeError(w, http.StatusBadRequest, "what_changed is required")
		return
	}

	recipe, err := s.store.GetRecipe(r.Context(), recipeID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load recipe")
		return
	}

	parentVersion := recipe.ActiveVersion
	if parentID := strings.TrimSpace(req.ParentVersionID); parentID != "" {
		found := false
		for _, v := range recipe.Versions {
			if v.ID == parentID {
				parentVersion = v
				found = true
				break
			}
		}
		if !found {
			writeError(w, http.StatusBadRequest, "parent_version_id not found")
			return
		}
		if parentVersion.Role != "active" && parentVersion.Role != "variant" {
			writeError(w, http.StatusBadRequest, "experiment must fork from an active or variant version")
			return
		}
	}

	if s.experimentEditor == nil {
		writeError(w, http.StatusServiceUnavailable, "experiment AI editor is not configured")
		return
	}

	ctx := telemetry.WithOperation(r.Context(), telemetry.OperationExperiment)
	edited, err := s.experimentEditor.EditExperiment(ctx, importer.ExperimentEditInput{
		RecipeTitle: recipe.Title,
		BaseVersion: parentVersion,
		WhatChanged: req.WhatChanged,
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

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = edited.Name
	}
	prepMin := edited.PrepTimeMin
	if prepMin == nil {
		prepMin = parentVersion.PrepTimeMin
	}
	cookMin := edited.CookTimeMin
	if cookMin == nil {
		cookMin = parentVersion.CookTimeMin
	}
	notes := strings.TrimSpace(req.Notes)
	if notes == "" {
		notes = strings.TrimSpace(edited.Notes)
	}
	if notes == "" {
		notes = parentVersion.Notes
	}

	user := authenticatedUser(r.Context())
	version, err := s.store.CreateExperiment(r.Context(), recipeID, store.CreateExperimentInput{
		WhatChanged:     edited.WhatChanged,
		Name:            name,
		ParentVersionID: parentVersion.ID,
		Servings:        &edited.Servings,
		ServingsUnit:    &edited.ServingsUnit,
		PrepTimeMin:     store.OptionalInt{Set: true, Value: prepMin},
		CookTimeMin:     store.OptionalInt{Set: true, Value: cookMin},
		Ingredients:     &edited.Ingredients,
		Steps:           &edited.Steps,
		Notes:           notes,
		CreatedBy:       user.Email,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe not found")
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if errors.Is(err, store.ErrImmutableVersion) || errors.Is(err, store.ErrVersionConflict) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create experiment")
		return
	}

	writeJSON(w, http.StatusCreated, version)
}

func (s *Server) handleMakeVersionActive(w http.ResponseWriter, r *http.Request) {
	recipeID := r.PathValue("id")
	versionID := r.PathValue("vid")

	version, err := s.store.MakeVersionActive(r.Context(), recipeID, versionID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe version not found")
		return
	}
	if errors.Is(err, store.ErrImmutableVersion) || errors.Is(err, store.ErrVersionConflict) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to promote recipe version")
		return
	}

	writeJSON(w, http.StatusOK, version)
}

func (s *Server) handleKeepVersionAsVariant(w http.ResponseWriter, r *http.Request) {
	recipeID := r.PathValue("id")
	versionID := r.PathValue("vid")

	var req keepAsVariantRequest
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}

	version, err := s.store.KeepVersionAsVariant(r.Context(), recipeID, versionID, req.Name)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe version not found")
		return
	}
	if errors.Is(err, store.ErrImmutableVersion) || errors.Is(err, store.ErrVersionConflict) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to keep experiment as variant")
		return
	}

	writeJSON(w, http.StatusOK, version)
}

func (s *Server) handleArchiveVersion(w http.ResponseWriter, r *http.Request) {
	recipeID := r.PathValue("id")
	versionID := r.PathValue("vid")

	var req archiveVersionRequest
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}

	version, err := s.store.ArchiveVersion(r.Context(), recipeID, versionID, req.Notes)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "recipe version not found")
		return
	}
	if errors.Is(err, store.ErrImmutableVersion) || errors.Is(err, store.ErrVersionConflict) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to archive recipe version")
		return
	}

	writeJSON(w, http.StatusOK, version)
}
