package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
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

	var mediaStore media.Store
	if azureAccount := os.Getenv("AZURE_STORAGE_ACCOUNT"); azureAccount != "" {
		azureContainer := envOrDefault("AZURE_IMAGES_CONTAINER", "images")
		azureClientID := os.Getenv("AZURE_CLIENT_ID")
		mediaStore, err = media.NewAzureBlobStore(azureAccount, azureContainer, azureClientID)
		if err != nil {
			logger.Error("failed to initialize azure blob image store", "error", err)
			os.Exit(1)
		}
	} else {
		localDir := envOrDefault("LOCAL_IMAGES_DIR", "./data/images")
		mediaStore, err = media.NewLocalStore(localDir)
		if err != nil {
			logger.Error("failed to initialize local image store", "error", err)
			os.Exit(1)
		}
	}

	handler := server.New(st, server.Config{
		AppEnv:       appEnv,
		DevUserEmail: devUserEmail,
		Media:        mediaStore,
	}, webFS)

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

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
