package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/kewalaka/recipe-lab/internal/store"
)

type patchSettingsRequest struct {
	CookbookTitle *string `json:"cookbook_title"`
	Timezone      *string `json:"timezone"`
}

type patchProfileRequest struct {
	DisplayName     *string `json:"display_name"`
	WakeLockDefault *bool   `json:"wake_lock_default"`
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	var req patchSettingsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	settings, err := s.store.UpdateSettings(r.Context(), store.UpdateSettingsInput{
		CookbookTitle: req.CookbookTitle,
		Timezone:      req.Timezone,
	})
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handlePatchProfile(w http.ResponseWriter, r *http.Request) {
	var req patchProfileRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	user := authenticatedUser(r.Context())
	member, err := s.store.UpdateMemberProfile(r.Context(), user.Email, store.UpdateProfileInput{
		DisplayName:     req.DisplayName,
		WakeLockDefault: req.WakeLockDefault,
	})
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update profile")
		return
	}
	writeJSON(w, http.StatusOK, member)
}

func (s *Server) handleExportBackup(w http.ResponseWriter, r *http.Request) {
	backup, err := s.store.ExportBackup(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to export backup")
		return
	}

	dateStr := s.now().UTC().Format("2006-01-02")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="recipe-lab-backup-`+dateStr+`.json"`)
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(backup)
}
