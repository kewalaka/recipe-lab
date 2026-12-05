package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/media"
	"github.com/kewalaka/recipe-lab/internal/store"
	"github.com/kewalaka/recipe-lab/internal/telemetry"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

type RecipeImporter interface {
	Import(ctx context.Context, req importer.Request) (importer.Response, error)
}

type ExperimentEditor interface {
	EditExperiment(ctx context.Context, input importer.ExperimentEditInput) (importer.ExperimentEditResult, error)
}

type Store interface {
	Ping(ctx context.Context) error
	GetHouseholdMember(ctx context.Context, email string) (store.HouseholdMember, error)
	UpdateMemberProfile(ctx context.Context, email string, in store.UpdateProfileInput) (store.HouseholdMember, error)
	GetSettings(ctx context.Context) (store.InstanceSettings, error)
	UpdateSettings(ctx context.Context, in store.UpdateSettingsInput) (store.InstanceSettings, error)
	ExportBackup(ctx context.Context) (store.BackupExport, error)
	CreateRecipe(ctx context.Context, in store.CreateRecipeInput) (store.Recipe, error)
	GetRecipe(ctx context.Context, id string) (store.Recipe, error)
	ListRecipes(ctx context.Context, filter store.ListRecipesFilter) ([]store.RecipeSummary, error)
	UpdateRecipe(ctx context.Context, id string, in store.UpdateRecipeInput) (store.Recipe, error)
	UpdateRecipeVersion(ctx context.Context, recipeID, versionID string, in store.UpdateRecipeVersionInput) (store.RecipeVersion, error)
	CreateExperiment(ctx context.Context, recipeID string, in store.CreateExperimentInput) (store.RecipeVersion, error)
	ListLabExperiments(ctx context.Context) ([]store.LabExperimentItem, error)
	MakeVersionActive(ctx context.Context, recipeID, versionID string) (store.RecipeVersion, error)
	KeepVersionAsVariant(ctx context.Context, recipeID, versionID, name string) (store.RecipeVersion, error)
	ArchiveVersion(ctx context.Context, recipeID, versionID, notes string) (store.RecipeVersion, error)
	FindRecipeByCanonicalURL(ctx context.Context, canonicalURL string) (*store.DuplicateRecipe, error)
	FindRecipeByNormalizedTitle(ctx context.Context, title string) (*store.DuplicateRecipe, error)
	SetRecipeHeroImage(ctx context.Context, recipeID string, key *string) (*string, error)
	ListPendingMediaDeletions(ctx context.Context) ([]string, error)
	CompletePendingMediaDeletion(ctx context.Context, key string) error
	ListTags(ctx context.Context) ([]store.TagCount, error)
	CreateMealEntry(ctx context.Context, in store.CreateMealEntryInput) (store.MealEntry, error)
	UpdateMealEntry(ctx context.Context, id string, in store.UpdateMealEntryInput) (store.MealEntry, error)
	DeleteMealEntry(ctx context.Context, id string) error
	ListMeals(ctx context.Context, filter store.ListMealsFilter) ([]store.MealEntry, string, error)
	ListIdeas(ctx context.Context, scope string) ([]store.RecipeSummary, error)
	CreatePreviewRequest(ctx context.Context, in store.CreatePreviewRequestInput) (store.PreviewRequest, error)
	ListPreviewRequests(ctx context.Context) ([]store.PreviewRequest, error)
}

type Config struct {
	AppEnv             string
	PublicBaseURL      string
	DevUserEmail       string
	OriginVerifySecret string
	SessionSecret      string
	AgentAPIToken      string
	AgentUserEmail     string
	OIDC               OIDCAuthenticator
	Importer           RecipeImporter
	ExperimentEditor   ExperimentEditor
	HTTPClient         *http.Client
	Media              media.Store
	Logger             *slog.Logger
	Now                func() time.Time
}

func (c Config) Validate() error {
	if c.AppEnv != "prod" && c.AppEnv != "dev" {
		return fmt.Errorf("APP_ENV must be \"prod\" or \"dev\", got %q", c.AppEnv)
	}
	if c.AppEnv == "prod" {
		if strings.TrimSpace(c.OriginVerifySecret) == "" {
			return errors.New("ORIGIN_VERIFY_SECRET is required when APP_ENV=prod")
		}
		if strings.TrimSpace(c.SessionSecret) == "" {
			return errors.New("SESSION_SECRET is required when APP_ENV=prod")
		}
		u, err := url.Parse(strings.TrimSpace(c.PublicBaseURL))
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
			return errors.New("PUBLIC_BASE_URL must be an https:// URL when APP_ENV=prod")
		}
	}
	if c.OIDC != nil && strings.TrimSpace(c.SessionSecret) == "" {
		return errors.New("SESSION_SECRET is required when Google OIDC is configured")
	}
	return nil
}

type Server struct {
	store            Store
	importer         RecipeImporter
	experimentEditor ExperimentEditor
	httpClient       *http.Client
	cfg              Config
	logger           *slog.Logger
	now              func() time.Time
	mux              *http.ServeMux
	webFS            fs.FS
	imageSem         chan struct{}
	previewLimiter   *previewRateLimiter
}

type contextKey string

const userContextKey contextKey = "authenticated_user"

func New(st Store, cfg Config, webFS fs.FS) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	imp := cfg.Importer
	if imp == nil && cfg.AppEnv == "dev" {
		imp = importer.New(importer.ImporterOptions{
			HTTPClient: cfg.HTTPClient,
			Duplicates: st,
		})
	} else if dupSetter, ok := imp.(interface{ SetDuplicates(importer.DuplicateFinder) }); ok {
		dupSetter.SetDuplicates(st)
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		if hcProvider, ok := imp.(interface{ HTTPClient() *http.Client }); ok {
			httpClient = hcProvider.HTTPClient()
		}
	}
	if httpClient == nil {
		httpClient = importer.NewSafeHTTPClient(nil)
	}
	expEditor := cfg.ExperimentEditor
	if expEditor == nil {
		if ee, ok := imp.(ExperimentEditor); ok {
			expEditor = ee
		}
	}
	s := &Server{
		store:            st,
		importer:         imp,
		experimentEditor: expEditor,
		httpClient:       httpClient,
		cfg:              cfg,
		logger:           logger,
		now:              nowFn,
		mux:              http.NewServeMux(),
		webFS:            webFS,
		imageSem:         make(chan struct{}, 2),
		previewLimiter:   newPreviewRateLimiter(),
	}
	s.registerRoutes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.cfg.OriginVerifySecret != "" && !(r.Method == http.MethodGet && r.URL.Path == "/healthz") {
		provided := r.Header.Get("X-Origin-Verify")
		if subtle.ConstantTimeCompare([]byte(provided), []byte(s.cfg.OriginVerifySecret)) != 1 {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
	}
	handler := otelhttp.NewHandler(
		s.mux,
		r.Method+" "+r.URL.Path,
		otelhttp.WithTracerProvider(otel.GetTracerProvider()),
		otelhttp.WithMeterProvider(otel.GetMeterProvider()),
		otelhttp.WithPropagators(otel.GetTextMapPropagator()),
	)
	handler.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /privacy", s.handlePrivacyPolicy)
	s.mux.HandleFunc("GET /terms", s.handleTermsOfService)
	s.mux.HandleFunc("GET /api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("GET /api/auth/callback", s.handleAuthCallback)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("POST /api/preview-requests", s.handleCreatePreviewRequest)

	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /api/me", s.handleMe)
	apiMux.HandleFunc("GET /api/preview-requests", s.handleListPreviewRequests)
	apiMux.HandleFunc("PATCH /api/me/profile", s.handlePatchProfile)
	apiMux.HandleFunc("GET /api/settings", s.handleGetSettings)
	apiMux.HandleFunc("PATCH /api/settings", s.handlePatchSettings)
	apiMux.HandleFunc("GET /api/export", s.handleExportBackup)
	apiMux.HandleFunc("POST /api/import", s.handleImport)
	apiMux.HandleFunc("GET /api/recipes", s.handleListRecipes)
	apiMux.HandleFunc("POST /api/recipes", s.handleCreateRecipe)
	apiMux.HandleFunc("GET /api/recipes/{id}", s.handleGetRecipe)
	apiMux.HandleFunc("PATCH /api/recipes/{id}", s.handlePatchRecipe)
	apiMux.HandleFunc("POST /api/recipes/{id}/experiments", s.handleCreateExperiment)
	apiMux.HandleFunc("PATCH /api/recipes/{id}/versions/{vid}", s.handlePatchRecipeVersion)
	apiMux.HandleFunc("POST /api/recipes/{id}/versions/{vid}/make-active", s.handleMakeVersionActive)
	apiMux.HandleFunc("POST /api/recipes/{id}/versions/{vid}/keep-as-variant", s.handleKeepVersionAsVariant)
	apiMux.HandleFunc("POST /api/recipes/{id}/versions/{vid}/archive", s.handleArchiveVersion)
	apiMux.HandleFunc("GET /api/lab", s.handleGetLab)
	apiMux.HandleFunc("POST /api/recipes/{id}/image", s.handleUploadRecipeImage)
	apiMux.HandleFunc("GET /api/recipes/{id}/image", s.handleGetRecipeImage)
	apiMux.HandleFunc("DELETE /api/recipes/{id}/image", s.handleDeleteRecipeImage)
	apiMux.HandleFunc("GET /api/tags", s.handleListTags)
	apiMux.HandleFunc("GET /api/meals", s.handleListMeals)
	apiMux.HandleFunc("POST /api/meals", s.handleCreateMeal)
	apiMux.HandleFunc("PATCH /api/meals/{id}", s.handlePatchMeal)
	apiMux.HandleFunc("DELETE /api/meals/{id}", s.handleDeleteMeal)
	apiMux.HandleFunc("GET /api/ideas", s.handleListIdeas)

	s.mux.Handle("/api/", s.requireAuth(apiMux))

	if s.webFS != nil {
		s.mux.Handle("/", s.handleSPA())
	}
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, authenticatedUser(r.Context()))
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
		// 1. Static Bearer Token (fail closed — never fall back to cookie or dev bypass).
		if authValues := r.Header.Values("Authorization"); len(authValues) > 0 {
			if len(authValues) != 1 {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			member, ok := s.authenticateBearer(r.Context(), authValues[0])
			if !ok {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			s.serveAuthenticated(w, r, next, member, "bearer")
			return
		}

		// 2. Rolling signed session cookie (re-checks household_members on every request).
		if cookie, err := r.Cookie(sessionCookieName); err == nil {
			claims, ok := s.verifySession(cookie.Value, s.now())
			if !ok {
				s.clearSessionCookie(w)
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			member, err := s.store.GetHouseholdMember(r.Context(), claims.Email)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					s.clearSessionCookie(w)
					writeError(w, http.StatusUnauthorized, "unauthorized")
					return
				}
				s.logger.Error("failed to verify household membership", "error", err)
				writeError(w, http.StatusServiceUnavailable, "database unavailable")
				return
			}
			if !s.verifyCSRF(r) {
				writeError(w, http.StatusForbidden, "csrf check failed")
				return
			}
			_ = s.setSessionCookie(w, member.Email)
			s.serveAuthenticated(w, r, next, member, "cookie")
			return
		}

		// 3. Local dev bypass (strictly gated to APP_ENV=dev).
		if s.cfg.AppEnv == "dev" && strings.TrimSpace(s.cfg.DevUserEmail) != "" {
			member, err := s.store.GetHouseholdMember(r.Context(), s.cfg.DevUserEmail)
			if err == nil {
				s.serveAuthenticated(w, r, next, member, "dev")
				return
			}
		}
		writeError(w, http.StatusUnauthorized, "unauthorized")
	})
}

func (s *Server) authenticateBearer(ctx context.Context, authHeader string) (store.HouseholdMember, bool) {
	if s.cfg.AgentAPIToken == "" || strings.TrimSpace(s.cfg.AgentUserEmail) == "" {
		return store.HouseholdMember{}, false
	}
	token, ok := strings.CutPrefix(authHeader, "Bearer ")
	if !ok || token == "" {
		return store.HouseholdMember{}, false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.AgentAPIToken)) != 1 {
		return store.HouseholdMember{}, false
	}
	member, err := s.store.GetHouseholdMember(ctx, s.cfg.AgentUserEmail)
	if err != nil {
		return store.HouseholdMember{}, false
	}
	return member, true
}

func (s *Server) serveAuthenticated(w http.ResponseWriter, r *http.Request, next http.Handler, member store.HouseholdMember, authMethod string) {
	opaqueID := member.OpaqueID()
	telemetry.SetEndUserIDOnSpan(trace.SpanFromContext(r.Context()), opaqueID)
	ctx := telemetry.WithEndUserID(r.Context(), opaqueID)
	ctx = context.WithValue(ctx, userContextKey, member)
	s.logger.InfoContext(ctx, "authenticated request",
		"method", r.Method,
		"path", r.URL.Path,
		"auth_method", authMethod,
		"enduser.id", opaqueID,
	)
	next.ServeHTTP(w, r.WithContext(ctx))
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
