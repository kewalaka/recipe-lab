package server

import (
	"encoding/json"
	"net/http"

	"github.com/stumace/recipelab2/internal/service"
)

type ImportHandler struct {
	Scraper *service.ScraperService
}

func (h *ImportHandler) Import(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	recipe, err := h.Scraper.Scrape(r.Context(), req.URL)
	if err != nil {
		http.Error(w, "Failed to scrape recipe: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(recipe)
}
