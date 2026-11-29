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
	"github.com/kewalaka/recipe-lab/internal/media"
	"github.com/kewalaka/recipe-lab/internal/server"
	"github.com/kewalaka/recipe-lab/internal/store"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	appEnv := envOrDefault("APP_ENV", "dev")
	port := envOrDefault("PORT", "8080")
	dbPath := envOrDefault("DB_PATH", "./recipelab.db")
	allowedEmails := store.ParseAllowedEmails(os.Getenv("ALLOWED_EMAILS"))
	devUserEmail := os.Getenv("DEV_USER_EMAIL")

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

	handler := server.New(st, server.Config{
		AppEnv:       appEnv,
		DevUserEmail: devUserEmail,
		Media:        mediaStore,
	}, webFS)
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
