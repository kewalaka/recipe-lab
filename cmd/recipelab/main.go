package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kewalaka/recipe-lab/frontend"
	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/media"
	"github.com/kewalaka/recipe-lab/internal/server"
	"github.com/kewalaka/recipe-lab/internal/store"
	"github.com/kewalaka/recipe-lab/internal/telemetry"
)

func main() {
	appEnv := os.Getenv("APP_ENV")
	var baseHandler slog.Handler
	if appEnv == "prod" {
		baseHandler = slog.NewJSONHandler(os.Stdout, nil)
	} else {
		baseHandler = slog.NewTextHandler(os.Stdout, nil)
	}

	otelProvider, err := telemetry.SetupFromEnv(context.Background(), telemetry.DefaultServiceName)
	if err != nil {
		slog.New(baseHandler).Error("failed to initialize opentelemetry", "error", err)
		os.Exit(1)
	}
	logger := slog.New(otelProvider.WrapSlogHandler(baseHandler))
	slog.SetDefault(logger)

	port := envOrDefault("PORT", "8080")
	publicBaseURL := os.Getenv("PUBLIC_BASE_URL")
	if appEnv == "dev" && strings.TrimSpace(publicBaseURL) == "" {
		publicBaseURL = "http://localhost:" + port
	}
	dbPath := envOrDefault("DB_PATH", "./recipelab.db")
	allowedEmails := store.ParseAllowedEmails(os.Getenv("ALLOWED_EMAILS"))
	devUserEmail := os.Getenv("DEV_USER_EMAIL")
	originVerifySecret := os.Getenv("ORIGIN_VERIFY_SECRET")
	sessionSecret := os.Getenv("SESSION_SECRET")
	agentAPIToken := os.Getenv("AGENT_API_TOKEN")
	agentUserEmail := os.Getenv("AGENT_USER_EMAIL")
	googleClientID := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	googleClientSecret := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET"))

	cfg := server.Config{
		AppEnv:             appEnv,
		PublicBaseURL:      publicBaseURL,
		DevUserEmail:       devUserEmail,
		OriginVerifySecret: originVerifySecret,
		SessionSecret:      sessionSecret,
		AgentAPIToken:      agentAPIToken,
		AgentUserEmail:     agentUserEmail,
		Logger:             logger,
	}
	if err := cfg.Validate(); err != nil {
		logger.Error("invalid server configuration", "error", err)
		os.Exit(1)
	}

	st, err := store.Open(dbPath)
	if err != nil {
		logger.Error("failed to open sqlite store", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := st.Close(); err != nil {
			logger.Error("failed to close sqlite store", "error", err)
		}
	}()

	if err := st.SyncHouseholdMembers(context.Background(), allowedEmails); err != nil {
		logger.Error("failed to sync household members", "error", err)
		os.Exit(1)
	}

	webFS, err := frontend.DistFS()
	if err != nil {
		logger.Error("failed to load embedded frontend", "error", err)
		os.Exit(1)
	}

	mediaStore, err := initMediaStore(
		appEnv,
		os.Getenv("AZURE_STORAGE_ACCOUNT"),
		envOrDefault("AZURE_IMAGES_CONTAINER", "images"),
		os.Getenv("AZURE_CLIENT_ID"),
		envOrDefault("LOCAL_IMAGES_DIR", "./data/images"),
	)
	if err != nil {
		logger.Error("failed to initialize image store", "error", err)
		os.Exit(1)
	}
	cfg.Media = mediaStore

	if googleClientID != "" || googleClientSecret != "" {
		if googleClientID == "" || googleClientSecret == "" {
			logger.Error("both GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET must be set when configuring Google OIDC")
			os.Exit(1)
		}
		oidcCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		redirectURL := strings.TrimRight(publicBaseURL, "/") + "/api/auth/callback"
		oidcAuth, err := server.NewGoogleOIDCAuthenticator(oidcCtx, googleClientID, googleClientSecret, redirectURL)
		cancel()
		if err != nil {
			logger.Error("failed to initialize google oidc authenticator", "error", err)
			os.Exit(1)
		}
		cfg.OIDC = oidcAuth
	}

	azureEndpoint := strings.TrimSpace(os.Getenv("AZURE_OPENAI_ENDPOINT"))
	fastModel := envOrDefault("AZURE_OPENAI_MODEL_FAST", importer.DefaultFastModel)
	smartModel := envOrDefault("AZURE_OPENAI_MODEL_SMART", importer.DefaultSmartModel)
	if azureEndpoint != "" {
		foundryExt, err := importer.NewFoundryExtractor(importer.FoundryConfig{
			Endpoint:   azureEndpoint,
			FastModel:  fastModel,
			SmartModel: smartModel,
			APIKey:     os.Getenv("AZURE_OPENAI_API_KEY"),
			ClientID:   os.Getenv("AZURE_CLIENT_ID"),
		})
		if err != nil {
			logger.Error("failed to initialize azure foundry extractor", "error", err)
			os.Exit(1)
		}
		cfg.Importer = importer.New(importer.ImporterOptions{
			Extractor:  foundryExt,
			Duplicates: st,
			FastModel:  fastModel,
			SmartModel: smartModel,
		})
	} else if cfg.AppEnv == "dev" {
		cfg.Importer = importer.New(importer.ImporterOptions{
			Duplicates: st,
			FastModel:  fastModel,
			SmartModel: smartModel,
		})
	} else {
		logger.Warn("AZURE_OPENAI_ENDPOINT is not configured; recipe import is disabled in production")
	}

	handler, err := server.New(st, cfg, webFS)
	if err != nil {
		logger.Error("invalid server configuration", "error", err)
		os.Exit(1)
	}
	handler.ReconcilePendingMediaDeletions(context.Background())

	httpServer := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("starting recipe-lab server", "addr", httpServer.Addr, "env", appEnv)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server exited with error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down recipe-lab server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
	otelShutdownCtx, cancelOTel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelOTel()
	if err := otelProvider.Shutdown(otelShutdownCtx); err != nil {
		logger.Error("opentelemetry shutdown failed", "error", err)
	}
}

func initMediaStore(appEnv, azureAccount, azureContainer, azureClientID, localDir string) (media.Store, error) {
	if strings.TrimSpace(azureAccount) != "" {
		return media.NewAzureBlobStore(azureAccount, azureContainer, azureClientID)
	}
	if strings.EqualFold(strings.TrimSpace(appEnv), "prod") {
		return nil, fmt.Errorf("AZURE_STORAGE_ACCOUNT is required when APP_ENV=prod")
	}
	return media.NewLocalStore(localDir)
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
