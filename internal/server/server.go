package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stumace/recipelab2/internal/service"
	"github.com/stumace/recipelab2/internal/store"
)

type Server struct {
	DB          *pgxpool.Pool
	Router      *chi.Mux
	RecipeStore *store.RecipeStore
	Scraper     *service.ScraperService
}

func NewServer(db *pgxpool.Pool) *Server {
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: []string{"*"}, // Dev only
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type"},
	}))

	s := &Server{
		DB:          db,
		Router:      r,
		RecipeStore: store.NewRecipeStore(db),
		Scraper:     service.NewScraperService(),
	}

	s.routes()
	return s
}

func (s *Server) routes() {
	s.Router.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	// API routes
	s.Router.Route("/api", func(r chi.Router) {
		recipeHandler := &RecipeHandler{Store: s.RecipeStore}
		importHandler := &ImportHandler{Scraper: s.Scraper}

		r.Get("/recipes", recipeHandler.List)
		r.Post("/recipes", recipeHandler.Create)
		r.Get("/recipes/{id}", recipeHandler.Get)
		r.Post("/recipes/{id}/fork", recipeHandler.Fork)
		r.Post("/import", importHandler.Import)
	})
}
