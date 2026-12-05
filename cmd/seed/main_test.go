package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/media"
	"github.com/kewalaka/recipe-lab/internal/store"
)

type fixtureExtractor struct {
	calls atomic.Int32
}

func (f *fixtureExtractor) ExtractWithModel(_ context.Context, _ string, input importer.ExtractionInput) (importer.ExtractionResult, error) {
	f.calls.Add(1)
	targetURL := strings.ToLower(input.SourceURL + " " + input.PageTitle)

	if strings.Contains(targetURL, "le-gourmet") || strings.Contains(strings.ToLower(input.PageTitle), "restaurant directory") {
		return importer.ExtractionResult{}, &importer.NotRecipeError{
			Reason: "Page is a restaurant listing rather than a recipe.",
		}
	}

	prep := 20
	cook := 45
	qty1 := 1.0
	qty2 := 2.0
	qty300 := 300.0
	qty400 := 400.0
	qty500 := 500.0
	qty800 := 800.0
	switch {
	case strings.Contains(targetURL, "beef-wellington"):
		return importer.ExtractionResult{
			Title:        "Classic Beef Wellington",
			Description:  "Beef fillet wrapped in mushroom duxelles and puff pastry.",
			Servings:     6,
			ServingsUnit: "servings",
			PrepTimeMin:  &prep,
			CookTimeMin:  &cook,
			Ingredients:  []store.Ingredient{{Item: "beef fillet", Qty: &qty1, Unit: "kg"}, {Item: "puff pastry", Qty: &qty500, Unit: "g"}},
			Steps:        []store.Step{{Text: "Sear the beef fillet."}, {Text: "Wrap in pastry and bake until golden."}},
			Notes:        "Rest 10 minutes before carving.",
			Tags:         []string{"beef", "dinner", "british"},
			Model:        "gpt-5.4-mini",
			InputTokens:  410,
			OutputTokens: 185,
			FinishReason: "stop",
			LatencyMs:    120,
		}, nil

	case strings.Contains(targetURL, "dead-404-dauphinoise") || strings.Contains(targetURL, "potato dauphinoise"):
		return importer.ExtractionResult{
			Title:        "Potato Dauphinoise",
			Description:  "Creamy baked potato gratin with garlic and gruyere.",
			Servings:     4,
			ServingsUnit: "servings",
			PrepTimeMin:  &prep,
			CookTimeMin:  &cook,
			Ingredients:  []store.Ingredient{{Item: "potatoes", Qty: &qty1, Unit: "kg"}, {Item: "double cream", Qty: &qty300, Unit: "ml"}},
			Steps:        []store.Step{{Text: "Slice potatoes thinly."}, {Text: "Bake in garlic cream until tender."}},
			Tags:         []string{"side", "vegetarian"},
		}, nil

	case strings.Contains(targetURL, "paywalled-402-duck-confit") || strings.Contains(targetURL, "crispy duck confit"):
		return importer.ExtractionResult{
			Title:        "Crispy Duck Confit",
			Description:  "Slow-cooked duck legs with crispy skin.",
			Servings:     2,
			ServingsUnit: "servings",
			PrepTimeMin:  &prep,
			CookTimeMin:  &cook,
			Ingredients:  []store.Ingredient{{Item: "duck legs", Qty: &qty2}, {Item: "coarse salt", Qty: &qty2, Unit: "tbsp"}},
			Steps:        []store.Step{{Text: "Cure duck legs overnight."}, {Text: "Slow cook in duck fat until tender."}},
			Tags:         []string{"dinner", "slow-cook"},
		}, nil

	case strings.Contains(targetURL, "bbc.example.com/slow-cooker-lamb-tagine"):
		return importer.ExtractionResult{
			Title:        "Slow Cooker Lamb Tagine Recipe",
			Description:  "BBC style spiced Moroccan lamb tagine with apricots.",
			Servings:     4,
			ServingsUnit: "servings",
			PrepTimeMin:  &prep,
			CookTimeMin:  &cook,
			Ingredients:  []store.Ingredient{{Item: "lamb shoulder", Qty: &qty800, Unit: "g"}, {Item: "dried apricots", Qty: &qty300, Unit: "g"}},
			Steps:        []store.Step{{Text: "Brown the lamb."}, {Text: "Slow cook with spices and apricots for 6 hours."}},
			Tags:         []string{"lamb", "slow-cook", "middle-eastern"},
		}, nil

	case strings.Contains(targetURL, "kitchen.example.com/best-slow-cooker-lamb-tagine"):
		return importer.ExtractionResult{
			Title:        "Slow-Cooker Lamb Tagine",
			Description:  "Rich slow-cooked lamb tagine with chickpeas and honey.",
			Servings:     6,
			ServingsUnit: "servings",
			PrepTimeMin:  &prep,
			CookTimeMin:  &cook,
			Ingredients:  []store.Ingredient{{Item: "lamb shoulder", Qty: &qty1, Unit: "kg"}, {Item: "chickpeas", Qty: &qty400, Unit: "g"}},
			Steps:        []store.Step{{Text: "Sear lamb pieces."}, {Text: "Simmer in slow cooker with chickpeas."}},
			Tags:         []string{"lamb", "slow-cook", "dinner"},
		}, nil

	default:
		return importer.ExtractionResult{
			Title:        input.PageTitle,
			Servings:     4,
			ServingsUnit: "servings",
			Ingredients:  []store.Ingredient{{Item: "salt", Qty: &qty1, Unit: "tsp"}},
			Steps:        []store.Step{{Text: "Cook well."}},
			Tags:         []string{"Dinner"},
		}, nil
	}
}

func (f *fixtureExtractor) Extract(ctx context.Context, input importer.ExtractionInput) (importer.ExtractionResult, error) {
	return f.ExtractWithModel(ctx, importer.DefaultFastModel, input)
}

func (f *fixtureExtractor) EditExperimentWithModel(ctx context.Context, model string, input importer.ExperimentEditInput) (importer.ExperimentEditResult, error) {
	return (&importer.DevExtractor{}).EditExperimentWithModel(ctx, model, input)
}

func makeFixturePNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: 210, G: 110, B: 45, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode fixture png: %v", err)
	}
	return buf.Bytes()
}

func newSeedFixtureClient(t *testing.T, srv *httptest.Server) *http.Client {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse httptest server URL: %v", err)
	}
	targetAddr := u.Host

	return importer.NewSafeHTTPClient(&importer.SafeHTTPClientOptions{
		LookupNetIP: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, targetAddr)
		},
		AllowSocketIP: func(_ netip.Addr) bool {
			return true
		},
	})
}

func TestSeedPrepareAndIdempotentLoadSeam(t *testing.T) {
	heroPNGBytes := makeFixturePNG(t, 2000, 1200)

	var beefFetchCount atomic.Int32
	var wellingtonImageFetches atomic.Int32
	var transientImageFetches atomic.Int32

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		// 1. Live recipe page (reached directly and via redirect)
		case r.Host == "recipes.example.com" && r.URL.Path == "/beef-wellington":
			beefFetchCount.Add(1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Classic Beef Wellington</title><meta property="og:image" content="http://cdn.example.com/images/wellington-hero.png"></head><body><h1>Classic Beef Wellington</h1><p>Ingredients: 1kg beef fillet, 500g puff pastry.</p></body></html>`)

		// 2. Redirect to the same canonical URL
		case r.Host == "recipes.example.com" && r.URL.Path == "/short/beef-wellington":
			http.Redirect(w, r, "http://recipes.example.com/beef-wellington?utm_medium=redirect", http.StatusMovedPermanently)

		// 3. Non-recipe page (is_recipe == false)
		case r.Host == "recipes.example.com" && r.URL.Path == "/restaurants/le-gourmet":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Restaurant Directory - Le Gourmet</title></head><body><h1>Le Gourmet Restaurant</h1><p>Opening hours and table bookings.</p></body></html>`)

		// 4. Dead 404 URL (recoverable via Wayback Machine)
		case r.Host == "recipes.example.com" && r.URL.Path == "/dead-404-dauphinoise":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "404 Not Found")

		// 5. Paywalled/WAF 402 URL (recoverable via Wayback Machine)
		case r.Host == "recipes.example.com" && r.URL.Path == "/paywalled-402-duck-confit":
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = io.WriteString(w, "402 Subscription Required")

		// 6. Unrecoverable 404 URL (no Wayback snapshot exists)
		case r.Host == "recipes.example.com" && r.URL.Path == "/dead-unrecoverable-kleftiko":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "404 Gone Forever")

		// 7. Cross-site same-dish cluster recipes (two different domains, same NormalizeRecipeTitle)
		case r.Host == "bbc.example.com" && r.URL.Path == "/slow-cooker-lamb-tagine-recipe":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Slow Cooker Lamb Tagine Recipe</title></head><body><h1>Slow Cooker Lamb Tagine Recipe</h1><p>800g lamb shoulder, 100g apricots.</p></body></html>`)

		case r.Host == "kitchen.example.com" && r.URL.Path == "/best-slow-cooker-lamb-tagine":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>The Best Slow-Cooker Lamb Tagine</title></head><body><h1>The Best Slow-Cooker Lamb Tagine</h1><p>1kg lamb shoulder, 400g chickpeas.</p></body></html>`)

		// Wayback Machine Availability API
		case r.URL.Path == "/wayback/available":
			target := r.URL.Query().Get("url")
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.Contains(target, "dead-404-dauphinoise"):
				_, _ = fmt.Fprintf(w, `{"archived_snapshots":{"closest":{"available":true,"status":"200","timestamp":"20230501120000","url":"http://archive.example.com/web/20230501120000/http://recipes.example.com/dead-404-dauphinoise"}}}`)
			case strings.Contains(target, "paywalled-402-duck-confit"):
				_, _ = fmt.Fprintf(w, `{"archived_snapshots":{"closest":{"available":true,"status":"200","timestamp":"20230601120000","url":"http://archive.example.com/web/20230601120000/http://recipes.example.com/paywalled-402-duck-confit"}}}`)
			default:
				_, _ = io.WriteString(w, `{"archived_snapshots":{}}`)
			}

		// Wayback Machine CDX API fallback (empty for unrecoverable URL)
		case r.URL.Path == "/cdx/search/cdx":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `[]`)

		// Wayback Machine Snapshot HTML pages
		case strings.HasPrefix(r.URL.Path, "/web/20230501120000"):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Potato Dauphinoise</title><meta property="og:image" content="http://cdn.example.com/images/broken-404.jpg"></head><body><h1>Potato Dauphinoise</h1><p>1kg potatoes, 300ml double cream.</p></body></html>`)

		case strings.HasPrefix(r.URL.Path, "/web/20230601120000"):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Crispy Duck Confit</title><meta property="og:image" content="http://cdn.example.com/images/corrupt-bytes.jpg"></head><body><h1>Crispy Duck Confit</h1><p>2 duck legs, 2 tbsp coarse salt.</p></body></html>`)

		// Hero image endpoints (1 valid large PNG, 1 transient HTTP 404 that succeeds on retry, 1 corrupt image payload)
		case r.Host == "cdn.example.com" && r.URL.Path == "/images/wellington-hero.png":
			wellingtonImageFetches.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNGBytes)

		case r.Host == "cdn.example.com" && r.URL.Path == "/images/broken-404.jpg":
			if transientImageFetches.Add(1) == 1 {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, "image missing")
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(heroPNGBytes)

		case r.Host == "cdn.example.com" && r.URL.Path == "/images/corrupt-bytes.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = io.WriteString(w, "not-valid-image-bytes")

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	httpClient := newSeedFixtureClient(t, srv)
	ext := &fixtureExtractor{}
	imp := importer.New(importer.ImporterOptions{
		HTTPClient:     httpClient,
		Extractor:      ext,
		WaybackBaseURL: "http://archive.example.com",
	})

	tmpDir := t.TempDir()
	csvPath := filepath.Join(tmpDir, "bookmarks.csv")
	jsonPath := filepath.Join(tmpDir, "prepared_recipes.json")
	reportPath := filepath.Join(tmpDir, "prepare_report.md")

	// Write a stale temp file beforehand to verify crash-artifact cleanup
	staleTmpPath := filepath.Join(tmpDir, ".seed-stale-crash.tmp")
	if err := os.WriteFile(staleTmpPath, []byte("partial-write"), 0o644); err != nil {
		t.Fatalf("write stale temp file: %v", err)
	}

	csvContent := strings.Join([]string{
		"group_key,title,url,description",
		"beef,Classic Beef Wellington,http://recipes.example.com/beef-wellington,Bookmark 1",
		"beef,Beef Wellington Duplicate URL,https://www.recipes.example.com/beef-wellington/?utm_source=bookmarks#wprm-recipe-container-1,Pre-fetch canonical duplicate",
		"beef,Beef Wellington Short Link,http://recipes.example.com/short/beef-wellington,Post-redirect final_url duplicate",
		"misc,Le Gourmet Restaurant,http://recipes.example.com/restaurants/le-gourmet,Non-recipe bookmark",
		"potato,Potato Dauphinoise,http://recipes.example.com/dead-404-dauphinoise,Dead 404 recovered via Wayback",
		"duck,Crispy Duck Confit,http://recipes.example.com/paywalled-402-duck-confit,Paywalled 402 recovered via Wayback",
		"lamb,Lost Lamb Kleftiko,http://recipes.example.com/dead-unrecoverable-kleftiko,Dead URL with no Wayback snapshot",
		"lamb,BBC Slow Cooker Lamb Tagine,http://bbc.example.com/slow-cooker-lamb-tagine-recipe,Same dish cluster item 1",
		"lamb,Kitchen Slow Cooker Lamb Tagine,http://kitchen.example.com/best-slow-cooker-lamb-tagine,Same dish cluster item 2",
	}, "\n") + "\n"

	if err := os.WriteFile(csvPath, []byte(csvContent), 0o644); err != nil {
		t.Fatalf("write fixture CSV: %v", err)
	}

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// --- Step 1: Run `prepare` (concurrency=1 for deterministic redirect ordering) ---
	prepared, err := RunPrepare(ctx, PrepareConfig{
		InputCSV:    csvPath,
		OutputJSON:  jsonPath,
		ReportPath:  reportPath,
		Concurrency: 1,
		Importer:    imp,
		Logger:      logger,
	})
	if err != nil {
		t.Fatalf("RunPrepare failed: %v", err)
	}

	// Verify stale temp file was cleaned up and no new .tmp files remain
	if _, err := os.Stat(staleTmpPath); !os.IsNotExist(err) {
		t.Fatalf("expected stale temp file %q to be removed, stat err=%v", staleTmpPath, err)
	}
	dirEntries, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("readdir tmpDir: %v", err)
	}
	for _, entry := range dirEntries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("unexpected lingering temp file: %s", entry.Name())
		}
	}

	// Verify statistics
	if prepared.Stats.TotalCSVRows != 9 {
		t.Fatalf("TotalCSVRows = %d, want 9", prepared.Stats.TotalCSVRows)
	}
	if prepared.Stats.UniqueCandidateURLs != 8 {
		t.Fatalf("UniqueCandidateURLs = %d, want 8", prepared.Stats.UniqueCandidateURLs)
	}
	if prepared.Stats.DuplicateURLs != 2 {
		t.Fatalf("DuplicateURLs = %d, want 2 (1 pre-fetch + 1 post-redirect); got %+v", prepared.Stats.DuplicateURLs, prepared.DuplicateURLs)
	}
	if prepared.Stats.PreparedRecipes != 5 {
		t.Fatalf("PreparedRecipes = %d, want 5; got %+v", prepared.Stats.PreparedRecipes, prepared.Recipes)
	}
	if prepared.Stats.RecoveredViaWayback != 2 {
		t.Fatalf("RecoveredViaWayback = %d, want 2", prepared.Stats.RecoveredViaWayback)
	}
	if prepared.Stats.SkippedNonRecipes != 1 {
		t.Fatalf("SkippedNonRecipes = %d, want 1; got %+v", prepared.Stats.SkippedNonRecipes, prepared.SkippedNonRecipes)
	}
	if prepared.Stats.UnrecoverableURLs != 1 {
		t.Fatalf("UnrecoverableURLs = %d, want 1; got %+v", prepared.Stats.UnrecoverableURLs, prepared.UnrecoverableURLs)
	}
	if prepared.Stats.SameDishClusterCount != 1 {
		t.Fatalf("SameDishClusterCount = %d, want 1; got %+v", prepared.Stats.SameDishClusterCount, prepared.SameDishClusters)
	}

	// Verify both pre-fetch and post-redirect duplicate stages were recorded
	stages := map[string]bool{}
	for _, d := range prepared.DuplicateURLs {
		stages[d.Stage] = true
		if d.MatchedCanonicalURL != "https://recipes.example.com/beef-wellington" {
			t.Fatalf("duplicate %q matched %q, want https://recipes.example.com/beef-wellington", d.URL, d.MatchedCanonicalURL)
		}
	}
	if !stages["pre_fetch_canonical"] || !stages["post_redirect_final_url"] {
		t.Fatalf("expected both pre_fetch_canonical and post_redirect_final_url duplicate stages, got %+v", stages)
	}

	// Verify non-recipe was excluded and listed in skipped_non_recipes
	if prepared.SkippedNonRecipes[0].CanonicalURL != "https://recipes.example.com/restaurants/le-gourmet" {
		t.Fatalf("unexpected skipped non-recipe: %+v", prepared.SkippedNonRecipes[0])
	}

	// Verify unrecoverable URL was skipped with no title-only stub in recipes
	if prepared.UnrecoverableURLs[0].CanonicalURL != "https://recipes.example.com/dead-unrecoverable-kleftiko" {
		t.Fatalf("unexpected unrecoverable URL: %+v", prepared.UnrecoverableURLs[0])
	}
	for _, r := range prepared.Recipes {
		if strings.Contains(strings.ToLower(r.Title), "kleftiko") || strings.Contains(strings.ToLower(r.Title), "le gourmet") {
			t.Fatalf("excluded/unrecoverable bookmark leaked into prepared recipes: %+v", r)
		}
	}

	// Verify Wayback-recovered recipes record BOTH original URL and Wayback snapshot URL as Sources
	for _, r := range prepared.Recipes {
		if r.Title == "Potato Dauphinoise" || r.Title == "Crispy Duck Confit" {
			if !r.RecoveredWayback {
				t.Fatalf("expected %q to have RecoveredWayback=true", r.Title)
			}
			if len(r.Sources) != 2 {
				t.Fatalf("expected %q to have 2 sources (url + wayback), got %+v", r.Title, r.Sources)
			}
			if r.Sources[0].Kind != "url" || r.Sources[1].Kind != "wayback" {
				t.Fatalf("expected source kinds [url, wayback] for %q, got %+v", r.Title, r.Sources)
			}
			if !strings.Contains(r.Sources[1].URL, "/web/20230") {
				t.Fatalf("expected wayback snapshot URL in second source for %q, got %q", r.Title, r.Sources[1].URL)
			}
		}
	}

	// Verify cross-site same-dish cluster uses NormalizeRecipeTitle
	cluster := prepared.SameDishClusters[0]
	if cluster.NormalizedTitle != "slow cooker lamb tagine" {
		t.Fatalf("cluster.NormalizedTitle = %q, want 'slow cooker lamb tagine'", cluster.NormalizedTitle)
	}
	if len(cluster.Recipes) != 2 {
		t.Fatalf("len(cluster.Recipes) = %d, want 2", len(cluster.Recipes))
	}

	// Verify report file content
	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read prepare report: %v", err)
	}
	reportStr := string(reportBytes)
	for _, expectedSub := range []string{
		"slow cooker lamb tagine",
		"Le Gourmet Restaurant",
		"Lost Lamb Kleftiko",
		"pre_fetch_canonical",
		"post_redirect_final_url",
	} {
		if !strings.Contains(reportStr, expectedSub) {
			t.Fatalf("expected prepare report to contain %q; report:\n%s", expectedSub, reportStr)
		}
	}

	// --- Step 1b: Re-run `prepare` (including with a smaller `--limit`) to verify resumable idempotency & preservation ---
	callsBeforeResume := ext.calls.Load()
	resumed, err := RunPrepare(ctx, PrepareConfig{
		InputCSV:    csvPath,
		OutputJSON:  jsonPath,
		ReportPath:  reportPath,
		Limit:       2,
		Concurrency: 2,
		Importer:    imp,
		Logger:      logger,
	})
	if err != nil {
		t.Fatalf("resumed RunPrepare failed: %v", err)
	}
	callsAfterResume := ext.calls.Load()
	// All 5 recipes and 1 non-recipe were already in the state file; the 1 unrecoverable URL returns 404 before AI extraction.
	if callsAfterResume != callsBeforeResume {
		t.Fatalf("expected 0 new AI extractor calls on resumed prepare run, got %d (before=%d, after=%d)",
			callsAfterResume-callsBeforeResume, callsBeforeResume, callsAfterResume)
	}
	if resumed.Stats.PreparedRecipes != 5 {
		t.Fatalf("resumed PreparedRecipes with --limit 2 = %d, want 5 (prior entries preserved)", resumed.Stats.PreparedRecipes)
	}

	// --- Step 2: Simulate offline rationalization (merge a variant & add a book-only recipe with no URL source) ---
	vQty1 := 1.0
	vQty400 := 400.0
	for i := range resumed.Recipes {
		if resumed.Recipes[i].Title == "Slow Cooker Lamb Tagine Recipe" {
			resumed.Recipes[i].Variants = []SeedVariant{
				{
					Name:         "Kitchen Chickpea Variant",
					Servings:     6,
					ServingsUnit: "servings",
					Ingredients:  []store.Ingredient{{Item: "lamb shoulder", Qty: &vQty1, Unit: "kg"}, {Item: "chickpeas", Qty: &vQty400, Unit: "g"}},
					Steps:        []store.Step{{Text: "Slow cook with chickpeas."}},
					Notes:        "Merged from kitchen.example.com during rationalization.",
					WhatChanged:  "Added chickpeas in place of dried apricots.",
				},
			}
		}
	}
	resumed.Recipes = append(resumed.Recipes, SeedRecipe{
		Title:        "Nana's Shortbread",
		Description:  "Family recipe card with no URL source.",
		Servings:     12,
		ServingsUnit: "pieces",
		Ingredients:  []store.Ingredient{{Item: "butter", Qty: &vQty400, Unit: "g"}},
		Steps:        []store.Step{{Text: "Cream butter and bake until pale golden."}},
		Tags:         []string{"bake", "dessert"},
		Sources: []store.RecipeSourceInput{
			{Kind: "person", Label: "Nana's handwritten recipe box"},
		},
	})
	if err := writePreparedJSONAtomically(jsonPath, resumed); err != nil {
		t.Fatalf("save rationalized JSON: %v", err)
	}

	// Verify re-running `prepare` without --force refuses to overwrite the hand-edited output file
	if _, err := RunPrepare(ctx, PrepareConfig{
		InputCSV:    csvPath,
		OutputJSON:  jsonPath,
		ReportPath:  reportPath,
		Concurrency: 1,
		Importer:    imp,
		Logger:      logger,
	}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected RunPrepare to refuse overwriting hand-edited output without --force, got %v", err)
	}

	// --- Step 3: Execute `load` TWICE against temporary SQLite DB and local media dir ---
	dbPath := filepath.Join(tmpDir, "seed_test.db")
	imagesDir := filepath.Join(tmpDir, "images")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open test sqlite store: %v", err)
	}
	defer func() { _ = st.Close() }()

	localMedia, err := media.NewLocalStore(imagesDir)
	if err != nil {
		t.Fatalf("new local media store: %v", err)
	}

	// First `load` run
	loadRes1, err := RunLoad(ctx, LoadConfig{
		InputJSON:  jsonPath,
		Store:      st,
		Media:      localMedia,
		HTTPClient: httpClient,
		CreatedBy:  "seed-test@example.com",
		Logger:     logger,
	})
	if err != nil {
		t.Fatalf("first RunLoad failed: %v", err)
	}

	if loadRes1.TotalInput != 6 {
		t.Fatalf("loadRes1.TotalInput = %d, want 6", loadRes1.TotalInput)
	}
	if loadRes1.Inserted != 6 {
		t.Fatalf("loadRes1.Inserted = %d, want 6", loadRes1.Inserted)
	}
	if loadRes1.SkippedExisting != 0 {
		t.Fatalf("loadRes1.SkippedExisting = %d, want 0", loadRes1.SkippedExisting)
	}
	// 1 valid hero image (Wellington) succeeded; 2 broken hero images (Dauphinoise transient 404, Duck Confit corrupt bytes) failed non-blockingly
	if loadRes1.ImagesSaved != 1 {
		t.Fatalf("loadRes1.ImagesSaved = %d, want 1", loadRes1.ImagesSaved)
	}
	if loadRes1.ImageFailures != 2 {
		t.Fatalf("loadRes1.ImageFailures = %d, want 2", loadRes1.ImageFailures)
	}

	// Verify recipes in SQLite after first load
	allRecipes, err := st.ListRecipes(ctx, store.ListRecipesFilter{})
	if err != nil {
		t.Fatalf("ListRecipes after first load: %v", err)
	}
	if len(allRecipes) != 6 {
		t.Fatalf("len(allRecipes) = %d, want 6", len(allRecipes))
	}

	byTitle := make(map[string]*store.Recipe, len(allRecipes))
	for _, summary := range allRecipes {
		if summary.IsTried {
			t.Fatalf("expected seed recipe %q to be inserted as Untried (IsTried=false)", summary.Title)
		}
		if summary.InCookNext {
			t.Fatalf("expected seed recipe %q to have InCookNext=false", summary.Title)
		}
		full, err := st.GetRecipe(ctx, summary.ID)
		if err != nil {
			t.Fatalf("GetRecipe(%s): %v", summary.ID, err)
		}
		fullCopy := full
		byTitle[full.Title] = &fullCopy
	}

	// Check Classic Beef Wellington: hero photo succeeded, resized to <= 1600px JPEG, tags & timings present
	wellington := byTitle["Classic Beef Wellington"]
	if wellington == nil {
		t.Fatalf("Classic Beef Wellington not found in SQLite")
	}
	if wellington.HeroImageKey == nil || *wellington.HeroImageKey == "" {
		t.Fatalf("expected Classic Beef Wellington to have HeroImageKey set")
	}
	storedBytes, err := localMedia.Get(ctx, *wellington.HeroImageKey)
	if err != nil {
		t.Fatalf("read stored hero image %q: %v", *wellington.HeroImageKey, err)
	}
	decodedCfg, err := jpeg.DecodeConfig(bytes.NewReader(storedBytes))
	if err != nil {
		t.Fatalf("decode stored JPEG config: %v", err)
	}
	if decodedCfg.Width != media.MaxHeroWidth {
		t.Fatalf("stored hero JPEG width = %d, want %d", decodedCfg.Width, media.MaxHeroWidth)
	}
	if len(wellington.Tags) != 3 {
		t.Fatalf("wellington tags = %+v, want 3 tags", wellington.Tags)
	}
	if wellington.ActiveVersion.Servings != 6 || len(wellington.ActiveVersion.Ingredients) != 2 || len(wellington.ActiveVersion.Steps) != 2 {
		t.Fatalf("unexpected wellington active version: %+v", wellington.ActiveVersion)
	}

	// Check Potato Dauphinoise & Crispy Duck Confit: Wayback sources persisted + image failure did NOT block insertion
	for _, title := range []string{"Potato Dauphinoise", "Crispy Duck Confit"} {
		rec := byTitle[title]
		if rec == nil {
			t.Fatalf("%s missing from SQLite despite non-blocking hero image failure", title)
		}
		if rec.HeroImageKey != nil {
			t.Fatalf("expected %s HeroImageKey to be nil after image failure, got %q", title, *rec.HeroImageKey)
		}
		if len(rec.Sources) != 2 {
			t.Fatalf("expected %s to have 2 sources (url + wayback) in SQLite, got %+v", title, rec.Sources)
		}
		var hasURL, hasWayback bool
		for _, s := range rec.Sources {
			if s.Kind == "url" {
				hasURL = true
			}
			if s.Kind == "wayback" && strings.Contains(s.URL, "/web/20230") {
				hasWayback = true
			}
		}
		if !hasURL || !hasWayback {
			t.Fatalf("expected both url and wayback sources on %s, got %+v", title, rec.Sources)
		}
	}

	// Check Slow Cooker Lamb Tagine Recipe has its rationalized variant persisted
	tagine := byTitle["Slow Cooker Lamb Tagine Recipe"]
	if tagine == nil {
		t.Fatalf("Slow Cooker Lamb Tagine Recipe not found in SQLite")
	}
	var variantCount int
	for _, v := range tagine.Versions {
		if v.Role == "variant" && v.Name == "Kitchen Chickpea Variant" {
			variantCount++
		}
	}
	if variantCount != 1 {
		t.Fatalf("expected 1 variant on Slow Cooker Lamb Tagine Recipe, got versions=%+v", tagine.Versions)
	}

	// Retire one recipe before the second load run to prove retired recipes are also skipped idempotently
	dauphinoise := byTitle["Potato Dauphinoise"]
	retiredTrue := true
	if _, err := st.UpdateRecipe(ctx, dauphinoise.ID, store.UpdateRecipeInput{IsRetired: &retiredTrue}); err != nil {
		t.Fatalf("UpdateRecipe(Potato Dauphinoise, IsRetired=true): %v", err)
	}

	// --- Second `load` run against the EXACT SAME SQLite DB and local media dir ---
	loadRes2, err := RunLoad(ctx, LoadConfig{
		InputJSON:  jsonPath,
		Store:      st,
		Media:      localMedia,
		HTTPClient: httpClient,
		CreatedBy:  "seed-test@example.com",
		Logger:     logger,
	})
	if err != nil {
		t.Fatalf("second RunLoad failed: %v", err)
	}

	if loadRes2.Inserted != 0 {
		t.Fatalf("second RunLoad Inserted = %d, want 0 (idempotent)", loadRes2.Inserted)
	}
	if loadRes2.SkippedExisting != 6 {
		t.Fatalf("second RunLoad SkippedExisting = %d, want 6 (including retired and non-URL person-sourced recipe)", loadRes2.SkippedExisting)
	}
	// Wellington already had hero_image_key set (not re-fetched); Dauphinoise had hero_image_key NULL and self-healed on retry; Duck Confit had hero_image_key NULL and failed non-blockingly
	if wellingtonImageFetches.Load() != 1 {
		t.Fatalf("expected Wellington hero image to be fetched only once across both load runs, got %d", wellingtonImageFetches.Load())
	}
	if loadRes2.ImagesSaved != 1 || loadRes2.ImageFailures != 1 {
		t.Fatalf("second RunLoad should retry only missing hero images (1 saved, 1 failed); got saved=%d failures=%d",
			loadRes2.ImagesSaved, loadRes2.ImageFailures)
	}
	reloadedDauphinoise, err := st.GetRecipe(ctx, dauphinoise.ID)
	if err != nil {
		t.Fatalf("GetRecipe(Potato Dauphinoise) after second load: %v", err)
	}
	if reloadedDauphinoise.HeroImageKey == nil || *reloadedDauphinoise.HeroImageKey == "" {
		t.Fatalf("expected Potato Dauphinoise missing hero_image_key to self-heal on second RunLoad")
	}

	allRecipesAfterSecondRun, err := st.ListRecipes(ctx, store.ListRecipesFilter{})
	if err != nil {
		t.Fatalf("ListRecipes after second load: %v", err)
	}
	if len(allRecipesAfterSecondRun) != 5 {
		t.Fatalf("len(allRecipesAfterSecondRun) = %d, want 5 active recipes (1 retired, zero duplicates)", len(allRecipesAfterSecondRun))
	}
	retiredRecipesAfterSecondRun, err := st.ListRecipes(ctx, store.ListRecipesFilter{Status: "retired"})
	if err != nil {
		t.Fatalf("ListRecipes(Status=retired) after second load: %v", err)
	}
	if len(retiredRecipesAfterSecondRun) != 1 || retiredRecipesAfterSecondRun[0].ID != dauphinoise.ID {
		t.Fatalf("expected Potato Dauphinoise to remain single retired recipe, got %+v", retiredRecipesAfterSecondRun)
	}
}

type flakyExtractor struct {
	failSubstring string
	failEnabled   atomic.Bool
	calls         atomic.Int32
}

func (f *flakyExtractor) ExtractWithModel(_ context.Context, _ string, input importer.ExtractionInput) (importer.ExtractionResult, error) {
	f.calls.Add(1)
	if f.failEnabled.Load() && strings.Contains(strings.ToLower(input.SourceURL), f.failSubstring) {
		return importer.ExtractionResult{}, fmt.Errorf("foundry HTTP 400 Prompt Shields content filter triggered")
	}
	qty := 1.0
	return importer.ExtractionResult{
		Title:        input.PageTitle,
		Servings:     4,
		ServingsUnit: "servings",
		Ingredients:  []store.Ingredient{{Item: "flour", Qty: &qty, Unit: "cup"}},
		Steps:        []store.Step{{Text: "Mix and bake."}},
		Tags:         []string{"bake"},
	}, nil
}

func (f *flakyExtractor) Extract(ctx context.Context, input importer.ExtractionInput) (importer.ExtractionResult, error) {
	return f.ExtractWithModel(ctx, importer.DefaultFastModel, input)
}

func (f *flakyExtractor) EditExperimentWithModel(_ context.Context, _ string, _ importer.ExperimentEditInput) (importer.ExperimentEditResult, error) {
	return importer.ExperimentEditResult{}, nil
}

func TestRunPreparePerURLExtractorFailureAndRetry(t *testing.T) {
	var waybackHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "archive.example.com" {
			waybackHits.Add(1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/flaky" {
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Flaky Souffle</title></head><body><p>1 cup flour</p></body></html>`)
			return
		}
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>Steady Scones</title></head><body><p>1 cup flour</p></body></html>`)
	}))
	defer srv.Close()

	httpClient := newSeedFixtureClient(t, srv)
	ext := &flakyExtractor{failSubstring: "/flaky"}
	ext.failEnabled.Store(true)
	imp := importer.New(importer.ImporterOptions{
		HTTPClient:     httpClient,
		Extractor:      ext,
		WaybackBaseURL: "http://archive.example.com",
	})

	tmpDir := t.TempDir()
	csvPath := filepath.Join(tmpDir, "bookmarks.csv")
	jsonPath := filepath.Join(tmpDir, "out.json")
	reportPath := filepath.Join(tmpDir, "report.md")
	csvContent := "group_key,title,url,description\nbake,Flaky Souffle,http://recipes.example.com/flaky,\nbake,Steady Scones,http://recipes.example.com/steady,\n"
	if err := os.WriteFile(csvPath, []byte(csvContent), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// First run: /flaky fails extraction, /steady succeeds; entire run does NOT abort
	res1, err := RunPrepare(context.Background(), PrepareConfig{
		InputCSV:    csvPath,
		OutputJSON:  jsonPath,
		ReportPath:  reportPath,
		Concurrency: 1,
		Importer:    imp,
		Logger:      logger,
	})
	if err != nil {
		t.Fatalf("first RunPrepare unexpectedly aborted: %v", err)
	}
	if res1.Stats.PreparedRecipes != 1 || res1.Stats.ExtractionFailures != 1 {
		t.Fatalf("expected 1 prepared recipe and 1 extraction failure, got stats=%+v", res1.Stats)
	}
	if len(res1.ExtractionFailures) != 1 || !strings.Contains(res1.ExtractionFailures[0].Reason, "Prompt Shields") {
		t.Fatalf("unexpected extraction failures: %+v", res1.ExtractionFailures)
	}
	if waybackHits.Load() != 0 {
		t.Fatalf("expected 0 Wayback requests on extractor error, got %d", waybackHits.Load())
	}

	// Second run: /steady is resumed from state file without calling extractor; /flaky is retried and succeeds
	ext.failEnabled.Store(false)
	callsBeforeRetry := ext.calls.Load()
	res2, err := RunPrepare(context.Background(), PrepareConfig{
		InputCSV:    csvPath,
		OutputJSON:  jsonPath,
		ReportPath:  reportPath,
		Concurrency: 1,
		Importer:    imp,
		Logger:      logger,
	})
	if err != nil {
		t.Fatalf("second RunPrepare failed: %v", err)
	}
	if res2.Stats.PreparedRecipes != 2 || res2.Stats.ExtractionFailures != 0 {
		t.Fatalf("expected 2 prepared recipes and 0 extraction failures on retry, got stats=%+v", res2.Stats)
	}
	// Only /flaky should have been extracted on the second run (1 fast-model call)
	if got := ext.calls.Load() - callsBeforeRetry; got != 1 {
		t.Fatalf("expected 1 extractor call on retry run (/steady cached, /flaky retried), got %d", got)
	}
}

func TestRunPrepareCheckpointWriteFailureFailsFast(t *testing.T) {
	tmpDir := t.TempDir()
	statePath := filepath.Join(tmpDir, "out.json.state.json")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Create a directory at statePath right before extraction finishes so atomic rename in checkpoint fails
		_ = os.MkdirAll(statePath, 0o755)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>Test Recipe</title></head><body><p>1 cup flour</p></body></html>`)
	}))
	defer srv.Close()

	httpClient := newSeedFixtureClient(t, srv)
	imp := importer.New(importer.ImporterOptions{
		HTTPClient: httpClient,
		Extractor:  &fixtureExtractor{},
	})

	csvPath := filepath.Join(tmpDir, "bookmarks.csv")
	if err := os.WriteFile(csvPath, []byte("group_key,title,url,description\nbake,Test,http://recipes.example.com/test,\n"), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	_, err := RunPrepare(context.Background(), PrepareConfig{
		InputCSV:    csvPath,
		OutputJSON:  filepath.Join(tmpDir, "out.json"),
		StateJSON:   statePath,
		Concurrency: 1,
		Importer:    imp,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err == nil || !strings.Contains(err.Error(), "checkpoint prepare state") {
		t.Fatalf("expected RunPrepare to fail fast on checkpoint write error, got %v", err)
	}
}

type failingDeleteMediaStore struct {
	media.Store
	deleteErr error
}

func (m *failingDeleteMediaStore) Delete(_ context.Context, _ string) error {
	return m.deleteErr
}

func TestAttachSeedHeroImageLogsDeleteFailure(t *testing.T) {
	tmpDir := t.TempDir()
	heroPNG := makeFixturePNG(t, 800, 600)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(heroPNG)
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	localMedia, err := media.NewLocalStore(filepath.Join(tmpDir, "images"))
	if err != nil {
		t.Fatalf("new local media store: %v", err)
	}
	wrappedMedia := &failingDeleteMediaStore{
		Store:     localMedia,
		deleteErr: fmt.Errorf("simulated blob delete failure"),
	}

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	err = attachSeedHeroImage(
		context.Background(),
		st,
		wrappedMedia,
		newSeedFixtureClient(t, srv),
		"non-existent-recipe-id",
		"http://cdn.example.com/hero.png",
		logger,
	)
	if err == nil {
		t.Fatalf("expected attachSeedHeroImage to fail for non-existent recipe ID")
	}
	if !strings.Contains(logBuf.String(), "simulated blob delete failure") {
		t.Fatalf("expected delete error to be logged, got logs: %q", logBuf.String())
	}
}

func TestRunCLISubcommands(t *testing.T) {
	tmpDir := t.TempDir()
	csvPath := filepath.Join(tmpDir, "empty.csv")
	jsonPath := filepath.Join(tmpDir, "out.json")
	reportPath := filepath.Join(tmpDir, "report.md")
	dbPath := filepath.Join(tmpDir, "cli.db")
	imagesDir := filepath.Join(tmpDir, "imgs")

	if err := os.WriteFile(csvPath, []byte("group_key,title,url,description\n"), 0o644); err != nil {
		t.Fatalf("write empty csv: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var out bytes.Buffer

	if err := runCLI(context.Background(), []string{
		"prepare",
		"--input", csvPath,
		"--output", jsonPath,
		"--report", reportPath,
		"--limit", "10",
		"--concurrency", "2",
	}, &out, logger); err != nil {
		t.Fatalf("runCLI prepare failed: %v", err)
	}
	if !strings.Contains(out.String(), "prepare complete: 0 recipes") {
		t.Fatalf("unexpected prepare CLI output: %q", out.String())
	}

	// Also verify load accepts a plain JSON array of recipes
	prep := 10
	sliceQty := 1.0
	plainArray := []SeedRecipe{
		{
			Title:        "Simple Toast",
			Description:  "Buttered toast.",
			Servings:     1,
			ServingsUnit: "slice",
			PrepTimeMin:  &prep,
			Ingredients:  []store.Ingredient{{Item: "bread", Qty: &sliceQty, Unit: "slice"}},
			Steps:        []store.Step{{Text: "Toast bread and butter it."}},
			Tags:         []string{"Breakfast"},
			Sources: []store.RecipeSourceInput{
				{Kind: "url", Label: "toast.example.com", URL: "https://toast.example.com/simple"},
			},
		},
	}
	plainBytes, err := json.Marshal(plainArray)
	if err != nil {
		t.Fatalf("marshal plain array: %v", err)
	}
	plainPath := filepath.Join(tmpDir, "plain.json")
	if err := os.WriteFile(plainPath, plainBytes, 0o644); err != nil {
		t.Fatalf("write plain array json: %v", err)
	}

	out.Reset()
	if err := runCLI(context.Background(), []string{
		"load",
		"--input", plainPath,
		"--db", dbPath,
		"--images-dir", imagesDir,
		"--created-by", "cli-test@example.com",
	}, &out, logger); err != nil {
		t.Fatalf("runCLI load (run 1) failed: %v", err)
	}
	if !strings.Contains(out.String(), "load complete: 1 inserted, 0 skipped") {
		t.Fatalf("unexpected load CLI run 1 output: %q", out.String())
	}

	out.Reset()
	if err := runCLI(context.Background(), []string{
		"load",
		"--input", plainPath,
		"--db", dbPath,
		"--images-dir", imagesDir,
		"--created-by", "cli-test@example.com",
	}, &out, logger); err != nil {
		t.Fatalf("runCLI load (run 2) failed: %v", err)
	}
	if !strings.Contains(out.String(), "load complete: 0 inserted, 1 skipped") {
		t.Fatalf("unexpected load CLI run 2 output: %q", out.String())
	}
}

func TestRunPrepareTraceJSONLCapture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "archive.example.com" && r.URL.Path == "/wayback/available":
			q := r.URL.Query().Get("url")
			w.Header().Set("Content-Type", "application/json")
			if strings.Contains(q, "dead-404-dauphinoise") {
				_, _ = fmt.Fprintf(w, `{"archived_snapshots":{"closest":{"available":true,"status":"200","timestamp":"20230501120000","url":"http://archive.example.com/web/20230501120000id_/%s"}}}`, q)
				return
			}
			_, _ = io.WriteString(w, `{"archived_snapshots":{}}`)

		case r.Host == "archive.example.com" && strings.HasPrefix(r.URL.Path, "/web/"):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Potato Dauphinoise</title></head><body><h1>Potato Dauphinoise</h1><p>1 kg potatoes, 300 ml double cream. Bake until tender.</p></body></html>`)

		case r.URL.Path == "/beef-wellington":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Classic Beef Wellington</title><script type="application/ld+json">{"@context":"https://schema.org","@type":"Recipe","name":"Classic Beef Wellington","recipeIngredient":["1 kg beef fillet","500 g puff pastry"],"recipeInstructions":["Sear the beef fillet.","Wrap in pastry and bake until golden."]}</script></head><body><h1>Classic Beef Wellington</h1></body></html>`)

		case r.URL.Path == "/le-gourmet":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><html><head><title>Le Gourmet Restaurant Directory</title></head><body><p>Book a table tonight.</p></body></html>`)

		default:
			http.Error(w, "404 Not Found", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	httpClient := newSeedFixtureClient(t, srv)
	imp := importer.New(importer.ImporterOptions{
		HTTPClient:     httpClient,
		Extractor:      &fixtureExtractor{},
		WaybackBaseURL: "http://archive.example.com",
	})

	tmpDir := t.TempDir()
	csvPath := filepath.Join(tmpDir, "bookmarks.csv")
	jsonPath := filepath.Join(tmpDir, "out.json")
	tracePath := filepath.Join(tmpDir, "traces", "prepare-eval.jsonl")

	csvLines := strings.Join([]string{
		"group_key,title,url,description",
		"dinner,Classic Beef Wellington,http://recipes.example.com/beef-wellington,",
		"dinner,Wellington Duplicate,http://www.recipes.example.com/beef-wellington/?utm_source=test,",
		"sides,Potato Dauphinoise,http://recipes.example.com/dead-404-dauphinoise,",
		"places,Le Gourmet Bistro,http://places.example.com/le-gourmet,",
		"gone,Forever Gone Tart,http://recipes.example.com/gone-forever-404,",
	}, "\n") + "\n"
	if err := os.WriteFile(csvPath, []byte(csvLines), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := RunPrepare(context.Background(), PrepareConfig{
		InputCSV:       csvPath,
		OutputJSON:     jsonPath,
		TraceJSONL:     tracePath,
		Concurrency:    3,
		WaybackBaseURL: "http://archive.example.com",
		Importer:       imp,
		Logger:         logger,
	}); err != nil {
		t.Fatalf("RunPrepare with TraceJSONL failed: %v", err)
	}

	rawTrace, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatalf("read trace jsonl %q: %v", tracePath, err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawTrace)), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 JSONL records (one per bookmark row), got %d:\n%s", len(lines), string(rawTrace))
	}

	byURL := make(map[string]PrepareTraceRecord, len(lines))
	for i, line := range lines {
		var rec PrepareTraceRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("unmarshal line %d: %v (%s)", i, err, line)
		}
		byURL[rec.URL] = rec
	}

	wellington := byURL["http://recipes.example.com/beef-wellington"]
	if wellington.Outcome != "prepared" || wellington.Recipe == nil || wellington.Recipe.Title != "Classic Beef Wellington" {
		t.Fatalf("unexpected wellington trace record: %+v", wellington)
	}
	if !wellington.HasJSONLD || wellington.HTTPStatus != http.StatusOK || !strings.Contains(wellington.InputText, "--- schema.org/Recipe JSON-LD ---") {
		t.Fatalf("expected frozen InputText and HasJSONLD=true on wellington trace, got %+v", wellington)
	}
	if wellington.Model != "gpt-5.4-mini" || wellington.InputTokens != 410 || wellington.OutputTokens != 185 || wellington.FinishReason != "stop" || wellington.LatencyMs <= 0 {
		t.Fatalf("expected model/token/latency/finish_reason metadata on wellington trace, got %+v", wellington)
	}

	dup := byURL["http://www.recipes.example.com/beef-wellington/?utm_source=test"]
	if dup.Outcome != "duplicate" || dup.ErrorReason == "" {
		t.Fatalf("expected duplicate trace record, got %+v", dup)
	}

	dauphinoise := byURL["http://recipes.example.com/dead-404-dauphinoise"]
	if dauphinoise.Outcome != "prepared" || !dauphinoise.ViaWayback || !strings.Contains(dauphinoise.WaybackURL, "archive.example.com/web/20230501120000id_") {
		t.Fatalf("expected Wayback-recovered trace record for dauphinoise, got %+v", dauphinoise)
	}
	if !strings.Contains(dauphinoise.InputText, "1 kg potatoes") {
		t.Fatalf("expected frozen Wayback InputText on dauphinoise trace, got %q", dauphinoise.InputText)
	}

	notRec := byURL["http://places.example.com/le-gourmet"]
	if notRec.Outcome != "not_recipe" || !strings.Contains(notRec.ErrorReason, "restaurant") {
		t.Fatalf("expected not_recipe trace record, got %+v", notRec)
	}

	gone := byURL["http://recipes.example.com/gone-forever-404"]
	if gone.Outcome != "unrecoverable" || gone.HTTPStatus != http.StatusNotFound {
		t.Fatalf("expected unrecoverable trace record with HTTPStatus=404, got %+v", gone)
	}

	// Resume RunPrepare without --force and verify replayable trace metadata (InputText, Model, tokens) is preserved
	if _, err := RunPrepare(context.Background(), PrepareConfig{
		InputCSV:       csvPath,
		OutputJSON:     jsonPath,
		TraceJSONL:     tracePath,
		Concurrency:    3,
		WaybackBaseURL: "http://archive.example.com",
		Importer:       imp,
		Logger:         logger,
	}); err != nil {
		t.Fatalf("resumed RunPrepare with TraceJSONL failed: %v", err)
	}
	resumedRaw, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatalf("read resumed trace jsonl: %v", err)
	}
	resumedLines := strings.Split(strings.TrimSpace(string(resumedRaw)), "\n")
	if len(resumedLines) != 5 {
		t.Fatalf("expected 5 JSONL records after resume, got %d", len(resumedLines))
	}
	resumedByURL := make(map[string]PrepareTraceRecord, len(resumedLines))
	for _, line := range resumedLines {
		var rec PrepareTraceRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("unmarshal resumed line: %v", err)
		}
		resumedByURL[rec.URL] = rec
	}
	resumedWellington := resumedByURL["http://recipes.example.com/beef-wellington"]
	if !resumedWellington.HasJSONLD || resumedWellington.Model != "gpt-5.4-mini" || resumedWellington.InputTokens != 410 || !strings.Contains(resumedWellington.InputText, "--- schema.org/Recipe JSON-LD ---") {
		t.Fatalf("expected resumed trace record to preserve frozen InputText and model/token metadata, got %+v", resumedWellington)
	}
}

