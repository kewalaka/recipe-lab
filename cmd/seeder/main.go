package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stumace/recipelab2/internal/service"
	"github.com/stumace/recipelab2/internal/store"
)

func main() {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://user:password@localhost:5432/recipelab?sslmode=disable"
	}

	db, err := pgxpool.New(context.Background(), dbURL)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v", err)
	}
	defer db.Close()

	recipeStore := store.NewRecipeStore(db)
	scraper := service.NewScraperService()

	file, err := os.Open("seed/recipes_from_bookmarks.csv")
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()

	reader := csv.NewReader(file)
	records, err := reader.ReadAll()
	if err != nil {
		log.Fatal(err)
	}

	// Map to track potential duplicates/experiments
	// Key: Title (normalized), Value: RecipeID
	seenRecipies := make(map[string]string)

	stats := struct {
		Processsed  int
		Imported    int
		Skipped     int
		Experiments int
		Errors      int
	}{}

	log.Printf("Starting import of %d records...", len(records))

	// Skip header
	for i, record := range records {
		if i == 0 {
			continue
		}
		stats.Processsed++

		title := strings.TrimSpace(record[1])
		url := strings.TrimSpace(record[2])

		if url == "" {
			continue
		}

		// Simple filter for known restaurant sites if desired, but user said "unless link includes recipe"
		// We will rely on ScraperService detecting ingredients.

		fmt.Printf("[%d/%d] Processing: %s (%s)\n", i, len(records), title, url)

		// Scrape
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		scrapedRecipe, err := scraper.Scrape(ctx, url)
		cancel()

		if err != nil {
			log.Printf("  -> Failed to scrape: %v (Skipping)", err)
			stats.Skipped++
			continue
		}

		// Validation: Must have ingredients to be considered a 'Recipe' for this import
		if len(scrapedRecipe.Ingredients) == 0 {
			log.Printf("  -> No ingredients found. Likely a restaurant or blog home page. (Skipping)")
			stats.Skipped++
			continue
		}

		// Check for duplicates/lineage
		normalizedTitle := strings.ToLower(strings.TrimSpace(scrapedRecipe.Title))
		if normalizedTitle == "" {
			normalizedTitle = strings.ToLower(title)
			scrapedRecipe.Title = title // Use CSV title if scraper failed to get one
		}

		parentID, exists := seenRecipies[normalizedTitle]

		if exists {
			log.Printf("  -> Duplicate found! treating as Experiment/Fork of %s", parentID)
			scrapedRecipe.ParentID = &parentID
			scrapedRecipe.Summary = fmt.Sprintf("Variation from %s", url)
			stats.Experiments++
		} else {
			stats.Imported++
		}

		// Save
		if err := recipeStore.Create(context.Background(), scrapedRecipe); err != nil {
			log.Printf("  -> Failed to save to DB: %v", err)
			stats.Errors++
			continue
		}

		// If it was a new recipe, add to seen map
		if !exists {
			seenRecipies[normalizedTitle] = scrapedRecipe.ID
		}

		// Rate limit slightly to be polite
		time.Sleep(500 * time.Millisecond)
	}

	log.Printf("Import Completed!")
	log.Printf("Processed: %d", stats.Processsed)
	log.Printf("Imported: %d", stats.Imported)
	log.Printf("Experiments (Duplicates): %d", stats.Experiments)
	log.Printf("Skipped (No ingredients/Error): %d", stats.Skipped)
	log.Printf("Errors: %d", stats.Errors)
}
