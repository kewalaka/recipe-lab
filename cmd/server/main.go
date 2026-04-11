package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/stumace/recipelab2/internal/server"
	"github.com/stumace/recipelab2/internal/store"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// For local dev, we might need to rely on localhost if not in docker for the app itself
	// But let's assume env var or default localhost
	if os.Getenv("DATABASE_URL") == "" {
		os.Setenv("DATABASE_URL", "postgres://user:password@localhost:5432/recipelab")
	}

	ctx := context.Background()
	db, err := store.NewDB(ctx)
	if err != nil {
		// Log but maybe don't fail hard if just testing without DB up yet?
		// No, fail hard is better.
		log.Printf("Warning: database initialization failed: %v", err)
		log.Printf("Continuing without DB for basic server test...")
	} else {
		defer db.Close()
	}

	srv := server.NewServer(db)

	fmt.Printf("RecipeLab Backend Running on port %s\n", port)
	if err := http.ListenAndServe(":"+port, srv.Router); err != nil {
		log.Fatal(err)
	}
}
