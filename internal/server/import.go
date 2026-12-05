package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/telemetry"
)

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	if s.importer == nil {
		writeError(w, http.StatusServiceUnavailable, "recipe import is not configured")
		return
	}
	var req importer.Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if strings.TrimSpace(req.URL) == "" && strings.TrimSpace(req.Text) == "" {
		writeError(w, http.StatusBadRequest, "either url or text is required")
		return
	}

	ctx := telemetry.WithOperation(r.Context(), telemetry.OperationImport)
	resp, err := s.importer.Import(ctx, req)
	if err != nil {
		switch {
		case errors.Is(err, importer.ErrEmptyImportInput), errors.Is(err, importer.ErrInvalidURL):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, importer.ErrBlockedAddress):
			writeError(w, http.StatusBadRequest, "blocked non-public URL")
		case errors.Is(err, importer.ErrBodyTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		case errors.Is(err, importer.ErrNoRecipeFound):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, importer.ErrFetchFailed):
			writeError(w, http.StatusBadGateway, err.Error())
		default:
			s.logger.Error("recipe import failed", "error", err)
			writeError(w, http.StatusBadGateway, "failed to extract recipe")
		}
		return
	}

	writeJSON(w, http.StatusOK, resp)
}
