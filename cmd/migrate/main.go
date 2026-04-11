package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

func main() {
	connStr := os.Getenv("DATABASE_URL")
	if connStr == "" {
		connStr = "postgres://user:password@localhost:5432/recipelab"
	}

	conn, err := pgx.Connect(context.Background(), connStr)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v", err)
	}
	defer conn.Close(context.Background())

	schema, err := os.ReadFile("internal/store/schema.sql")
	if err != nil {
		log.Fatalf("Unable to read schema file: %v", err)
	}

	// Split by semi-colon to basic statement splitting?
	// Or just run it? schema.sql might contain multiple statements.
	// pgx.Exec can can execute multiple statements if they are simple.

	_, err = conn.Exec(context.Background(), string(schema))
	if err != nil {
		// Ignore "already exists" for idempotency if simple
		if strings.Contains(err.Error(), "already exists") {
			fmt.Println("Schema might already exist:", err)
		} else {
			log.Fatalf("Failed to execute schema: %v", err)
		}
	}

	fmt.Println("Schema applied successfully.")
}
