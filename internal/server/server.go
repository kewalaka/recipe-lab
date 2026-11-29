package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/kewalaka/recipe-lab/internal/media"
	"github.com/kewalaka/recipe-lab/internal/store"
)

type Store interface {
	Ping(ctx context.Context) error
	GetHouseholdMember(ctx context.Context, email string) (store.HouseholdMember, error)
	CreateRecipe(ctx context.Context, in store.CreateRecipeInput) (store.Recipe, error)
	GetRecipe(ctx context.Context, id string) (store.Recipe, error)
	ListRecipes(ctx context.Context, filter store.ListRecipesFilter) ([]store.RecipeSummary, error)
	UpdateRecipe(ctx context.Context, id string, in store.UpdateRecipeInput) (store.Recipe, error)
	UpdateRecipeVersion(ctx context.Context, recipeID, versionID string, in store.UpdateRecipeVersionInput) (store.RecipeVersion, error)
	SetRecipeHeroImage(ctx context.Context, recipeID string, key *string) (*string, error)
	ListPendingMediaDeletions(ctx context.Context) ([]string, error)
	CompletePendingMediaDeletion(ctx context.Context, key string) error
	ListTags(ctx context.Context) ([]store.TagCount, error)
}

type Config struct {
	AppEnv       string
	DevUserEmail string
	Media        media.Store
}

type Server struct {
	store    Store
	cfg      Config
	mux      *http.ServeMux
	webFS    fs.FS
	imageSem chan struct{}
}

type contextKey string

const userContextKey contextKey = "authenticated_user"

func New(st Store, cfg Config, webFS fs.FS) *Server {
	s := &Server{
		store:    st,
		cfg:      cfg,
		mux:      http.NewServeMux(),
		webFS:    webFS,
		imageSem: make(chan struct{}, 2),
	}
	s.registerRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)

	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /api/recipes", s.handleListRecipes)
	apiMux.HandleFunc("POST /api/recipes", s.handleCreateRecipe)
	apiMux.HandleFunc("GET /api/recipes/{id}", s.handleGetRecipe)
	apiMux.HandleFunc("PATCH /api/recipes/{id}", s.handlePatchRecipe)
	apiMux.HandleFunc("PATCH /api/recipes/{id}/versions/{vid}", s.handlePatchRecipeVersion)
	apiMux.HandleFunc("POST /api/recipes/{id}/image", s.handleUploadRecipeImage)
	apiMux.HandleFunc("GET /api/recipes/{id}/image", s.handleGetRecipeImage)
	apiMux.HandleFunc("DELETE /api/recipes/{id}/image", s.handleDeleteRecipeImage)
	apiMux.HandleFunc("GET /api/tags", s.handleListTags)

	s.mux.Handle("/api/", s.requireAuth(apiMux))

	if s.webFS != nil {
		s.mux.Handle("/", s.handleSPA())
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.AppEnv == "dev" && strings.TrimSpace(s.cfg.DevUserEmail) != "" {
			member, err := s.store.GetHouseholdMember(r.Context(), s.cfg.DevUserEmail)
			if err == nil {
				ctx := context.WithValue(r.Context(), userContextKey, member)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}
		writeError(w, http.StatusUnauthorized, "unauthorized")
	})
}

func authenticatedUser(ctx context.Context) store.HouseholdMember {
	m, _ := ctx.Value(userContextKey).(store.HouseholdMember)
	return m
}

func (s *Server) handleSPA() http.Handler {
	fileServer := http.FileServer(http.FS(s.webFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}
		if f, err := s.webFS.Open(cleanPath); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		// Fallback to index.html for client-side SPA routes.
		data, err := fs.ReadFile(s.webFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
