package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/media"
	"github.com/kewalaka/recipe-lab/internal/store"
	"github.com/kewalaka/recipe-lab/internal/telemetry"
)

const (
	defaultInputCSV   = "seed/recipes_from_bookmarks.csv"
	defaultOutputJSON = "seed/prepared_recipes.json"
	defaultReportPath = "seed/prepare_report.md"
	defaultDBPath     = "./recipelab.db"
	defaultImagesDir  = "./data/images"
	defaultCreatedBy  = "seed-migration"
	tempFilePrefix    = ".seed-"
)

// SeedVariant represents an optional alternative Recipe Version merged during interactive rationalization.
type SeedVariant = store.CreateRecipeVariantInput

// SeedRecipe represents a single extracted and normalized recipe in the intermediate JSON file.
type SeedRecipe struct {
	Title                string                    `json:"title"`
	NormalizedTitle      string                    `json:"normalized_title,omitempty"`
	Description          string                    `json:"description"`
	Servings             float64                   `json:"servings"`
	ServingsUnit         string                    `json:"servings_unit"`
	PrepTimeMin          *int                      `json:"prep_time_min"`
	CookTimeMin          *int                      `json:"cook_time_min"`
	Ingredients          []store.Ingredient        `json:"ingredients"`
	Steps                []store.Step              `json:"steps"`
	Notes                string                    `json:"notes"`
	Tags                 []string                  `json:"tags"`
	Sources              []store.RecipeSourceInput `json:"sources"`
	CandidateImageURL    string                    `json:"candidate_image_url,omitempty"`
	Variants             []SeedVariant             `json:"variants,omitempty"`
	BookmarkTitle        string                    `json:"bookmark_title,omitempty"`
	OriginalCanonicalURL string                    `json:"original_canonical_url,omitempty"`
	RecoveredWayback     bool                      `json:"recovered_via_wayback,omitempty"`
}

// SkippedNonRecipe records a bookmark URL excluded because is_recipe == false.
type SkippedNonRecipe struct {
	URL           string `json:"url"`
	CanonicalURL  string `json:"canonical_url"`
	BookmarkTitle string `json:"bookmark_title,omitempty"`
	Reason        string `json:"reason"`
}

// UnrecoverableURL records a dead/WAF/paywalled bookmark URL that could not be recovered via Wayback Machine.
type UnrecoverableURL struct {
	URL           string `json:"url"`
	CanonicalURL  string `json:"canonical_url"`
	BookmarkTitle string `json:"bookmark_title,omitempty"`
	Reason        string `json:"reason"`
}

// ExtractionFailure records a bookmark URL whose page was fetched but AI extraction failed.
// Extraction failures are reported and retried on subsequent prepare runs.
type ExtractionFailure struct {
	URL           string `json:"url"`
	CanonicalURL  string `json:"canonical_url"`
	BookmarkTitle string `json:"bookmark_title,omitempty"`
	Reason        string `json:"reason"`
}

// DuplicateURLEntry records a bookmark row collapsed due to pre-fetch canonicalization or post-redirect final_url convergence.
type DuplicateURLEntry struct {
	URL                 string `json:"url"`
	CanonicalURL        string `json:"canonical_url"`
	MatchedCanonicalURL string `json:"matched_canonical_url"`
	BookmarkTitle       string `json:"bookmark_title,omitempty"`
	Stage               string `json:"stage"`
}

// SameDishClusterItem represents one recipe inside a cross-site same-dish cluster.
type SameDishClusterItem struct {
	Title        string `json:"title"`
	URL          string `json:"url"`
	CanonicalURL string `json:"canonical_url"`
	SourceLabel  string `json:"source_label"`
}

// SameDishCluster groups 2 or more prepared recipes that share the same NormalizeRecipeTitle.
type SameDishCluster struct {
	NormalizedTitle string                `json:"normalized_title"`
	Recipes         []SameDishClusterItem `json:"recipes"`
}

// PrepareStats summarizes counts from a prepare run.
type PrepareStats struct {
	TotalCSVRows         int `json:"total_csv_rows"`
	UniqueCandidateURLs  int `json:"unique_candidate_urls"`
	DuplicateURLs        int `json:"duplicate_urls"`
	PreparedRecipes      int `json:"prepared_recipes"`
	RecoveredViaWayback  int `json:"recovered_via_wayback"`
	SkippedNonRecipes    int `json:"skipped_non_recipes"`
	UnrecoverableURLs    int `json:"unrecoverable_urls"`
	ExtractionFailures   int `json:"extraction_failures"`
	SameDishClusterCount int `json:"same_dish_cluster_count"`
}

// PreparedSeedFile is the top-level JSON structure written by prepare and read by load.
type PreparedSeedFile struct {
	Stats              PrepareStats        `json:"stats"`
	Recipes            []SeedRecipe        `json:"recipes"`
	SameDishClusters   []SameDishCluster   `json:"same_dish_clusters"`
	SkippedNonRecipes  []SkippedNonRecipe  `json:"skipped_non_recipes"`
	UnrecoverableURLs  []UnrecoverableURL  `json:"unrecoverable_urls"`
	ExtractionFailures []ExtractionFailure `json:"extraction_failures,omitempty"`
	DuplicateURLs      []DuplicateURLEntry `json:"duplicate_urls"`
}

// PrepareTraceRecord represents one JSONL eval trace entry written when --trace-jsonl is set on seed prepare.
type PrepareTraceRecord struct {
	URL           string      `json:"url"`
	CanonicalURL  string      `json:"canonical_url"`
	FinalURL      string      `json:"final_url"`
	BookmarkTitle string      `json:"bookmark_title"`
	ViaWayback    bool        `json:"via_wayback"`
	WaybackURL    string      `json:"wayback_url,omitempty"`
	HTTPStatus    int         `json:"http_status"`
	HasJSONLD     bool        `json:"has_json_ld"`
	InputText     string      `json:"input_text"`
	Model         string      `json:"model"`
	InputTokens   int64       `json:"input_tokens"`
	OutputTokens  int64       `json:"output_tokens"`
	LatencyMs     int64       `json:"latency_ms"`
	FinishReason  string      `json:"finish_reason"`
	Outcome       string      `json:"outcome"`
	Recipe        *SeedRecipe `json:"recipe,omitempty"`
	ErrorReason   string      `json:"error_reason,omitempty"`
}

// PrepareConfig configures the prepare subcommand.
type PrepareConfig struct {
	InputCSV       string
	OutputJSON     string
	StateJSON      string
	ReportPath     string
	TraceJSONL     string
	Limit          int
	Concurrency    int
	Force          bool
	WaybackBaseURL string
	Importer       *importer.Importer
	Logger         *slog.Logger
}

// LoadConfig configures the load subcommand.
type LoadConfig struct {
	InputJSON  string
	DBPath     string
	ImagesDir  string
	CreatedBy  string
	Store      *store.Store
	Media      media.Store
	HTTPClient *http.Client
	Logger     *slog.Logger
}

// LoadResult reports the outcome of an idempotent load run.
type LoadResult struct {
	TotalInput      int      `json:"total_input"`
	Inserted        int      `json:"inserted"`
	SkippedExisting int      `json:"skipped_existing"`
	ImagesSaved     int      `json:"images_saved"`
	ImageFailures   int      `json:"image_failures"`
	InsertedIDs     []string `json:"inserted_ids"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	baseHandler := slog.NewTextHandler(os.Stderr, nil)
	otelProvider, err := telemetry.SetupFromEnv(ctx, "recipelab-seed")
	if err != nil {
		slog.New(baseHandler).Error("failed to initialize opentelemetry", "error", err)
		os.Exit(1)
	}
	logger := slog.New(otelProvider.WrapSlogHandler(baseHandler))
	slog.SetDefault(logger)

	runErr := runCLI(ctx, os.Args[1:], os.Stdout, logger)
	if runErr != nil {
		logger.Error("seed command failed", "error", runErr)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if shutdownErr := otelProvider.Shutdown(shutdownCtx); shutdownErr != nil {
		logger.Error("opentelemetry shutdown failed", "error", shutdownErr)
	}
	cancel()

	if runErr != nil {
		os.Exit(1)
	}
}

func runCLI(ctx context.Context, args []string, stdout io.Writer, logger *slog.Logger) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: seed <prepare|load> [flags]")
	}

	subcmd := strings.TrimSpace(args[0])
	subArgs := args[1:]

	switch subcmd {
	case "prepare":
		fs := flag.NewFlagSet("prepare", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		inputCSV := fs.String("input", defaultInputCSV, "Path to input bookmarks CSV")
		outputJSON := fs.String("output", defaultOutputJSON, "Path to output prepared JSON file")
		stateJSON := fs.String("state", "", "Path to prepare resume state file (defaults to <output>.state.json)")
		reportPath := fs.String("report", defaultReportPath, "Path to output Markdown summary report")
		traceJSONL := fs.String("trace-jsonl", "", "Optional path to write replayable JSONL eval traces")
		limit := fs.Int("limit", 0, "Optional maximum number of unique candidate URLs to process (0 = all)")
		concurrency := fs.Int("concurrency", 4, "Number of concurrent extraction workers")
		force := fs.Bool("force", false, "Overwrite output file even if it was hand-edited outside prepare")
		waybackURL := fs.String("wayback-url", envOrDefault("WAYBACK_BASE_URL", importer.DefaultWaybackBaseURL), "Wayback Machine base URL")
		if err := fs.Parse(subArgs); err != nil {
			return fmt.Errorf("parse prepare flags: %w", err)
		}

		imp, err := buildDefaultImporter(*waybackURL, logger)
		if err != nil {
			return err
		}

		res, err := RunPrepare(ctx, PrepareConfig{
			InputCSV:       *inputCSV,
			OutputJSON:     *outputJSON,
			StateJSON:      *stateJSON,
			ReportPath:     *reportPath,
			TraceJSONL:     *traceJSONL,
			Limit:          *limit,
			Concurrency:    *concurrency,
			Force:          *force,
			WaybackBaseURL: *waybackURL,
			Importer:       imp,
			Logger:         logger,
		})
		if err != nil {
			return err
		}

		_, _ = fmt.Fprintf(stdout,
			"prepare complete: %d recipes (%d via Wayback), %d duplicates collapsed, %d non-recipes skipped, %d unrecoverable, %d extraction failures, %d same-dish clusters\n",
			res.Stats.PreparedRecipes,
			res.Stats.RecoveredViaWayback,
			res.Stats.DuplicateURLs,
			res.Stats.SkippedNonRecipes,
			res.Stats.UnrecoverableURLs,
			res.Stats.ExtractionFailures,
			res.Stats.SameDishClusterCount,
		)
		return nil

	case "load":
		fs := flag.NewFlagSet("load", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		inputJSON := fs.String("input", defaultOutputJSON, "Path to rationalized seed JSON file")
		dbPath := fs.String("db", envOrDefault("DB_PATH", defaultDBPath), "Path to SQLite database")
		defaultImgDir := envOrDefault("IMAGES_DIR", envOrDefault("LOCAL_IMAGES_DIR", defaultImagesDir))
		imagesDir := fs.String("images-dir", defaultImgDir, "Path to local images directory")
		createdBy := fs.String("created-by", defaultSeedCreatedBy(), "Creator email or label for imported recipes")
		if err := fs.Parse(subArgs); err != nil {
			return fmt.Errorf("parse load flags: %w", err)
		}

		var explicitImagesDir bool
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "images-dir" {
				explicitImagesDir = true
			}
		})

		mediaStore, err := buildSeedMediaStore(explicitImagesDir, *imagesDir)
		if err != nil {
			return err
		}

		res, err := RunLoad(ctx, LoadConfig{
			InputJSON: *inputJSON,
			DBPath:    *dbPath,
			ImagesDir: *imagesDir,
			CreatedBy: *createdBy,
			Media:     mediaStore,
			Logger:    logger,
		})
		if err != nil {
			return err
		}

		_, _ = fmt.Fprintf(stdout,
			"load complete: %d inserted, %d skipped (existing canonical URL), %d hero images saved, %d image failures\n",
			res.Inserted,
			res.SkippedExisting,
			res.ImagesSaved,
			res.ImageFailures,
		)
		return nil

	default:
		return fmt.Errorf("unknown subcommand %q (expected 'prepare' or 'load')", subcmd)
	}
}

func buildDefaultImporter(waybackBaseURL string, logger *slog.Logger) (*importer.Importer, error) {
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
			return nil, fmt.Errorf("initialize azure foundry extractor: %w", err)
		}
		return importer.New(importer.ImporterOptions{
			Extractor:      foundryExt,
			WaybackBaseURL: waybackBaseURL,
			FastModel:      fastModel,
			SmartModel:     smartModel,
		}), nil
	}

	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "prod") {
		return nil, fmt.Errorf("AZURE_OPENAI_ENDPOINT is required when APP_ENV=prod")
	}

	if logger != nil {
		logger.Info("AZURE_OPENAI_ENDPOINT not set; using deterministic DevExtractor")
	}
	return importer.New(importer.ImporterOptions{
		WaybackBaseURL: waybackBaseURL,
		FastModel:      fastModel,
		SmartModel:     smartModel,
	}), nil
}

func buildSeedMediaStore(explicitImagesDir bool, imagesDir string) (media.Store, error) {
	azureAccount := strings.TrimSpace(os.Getenv("AZURE_STORAGE_ACCOUNT"))
	if !explicitImagesDir && azureAccount != "" {
		container := envOrDefault("AZURE_IMAGES_CONTAINER", "images")
		clientID := os.Getenv("AZURE_CLIENT_ID")
		return media.NewAzureBlobStore(azureAccount, container, clientID)
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "prod") && !explicitImagesDir {
		return nil, fmt.Errorf("AZURE_STORAGE_ACCOUNT or --images-dir is required when APP_ENV=prod")
	}
	return media.NewLocalStore(imagesDir)
}

func defaultSeedCreatedBy() string {
	if v := strings.TrimSpace(os.Getenv("SEED_CREATED_BY")); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("AGENT_USER_EMAIL")); v != "" {
		return v
	}
	if emails := store.ParseAllowedEmails(os.Getenv("ALLOWED_EMAILS")); len(emails) > 0 {
		return emails[0]
	}
	if v := strings.TrimSpace(os.Getenv("DEV_USER_EMAIL")); v != "" {
		return v
	}
	return defaultCreatedBy
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

type csvBookmarkRow struct {
	GroupKey     string
	Title        string
	URL          string
	CanonicalURL string
	Description  string
}

type prepareDuplicateTracker struct {
	mu          sync.RWMutex
	byCanonical map[string]*store.DuplicateRecipe
}

func newPrepareDuplicateTracker() *prepareDuplicateTracker {
	return &prepareDuplicateTracker{
		byCanonical: make(map[string]*store.DuplicateRecipe),
	}
}

func (t *prepareDuplicateTracker) FindRecipeByCanonicalURL(_ context.Context, canonicalURL string) (*store.DuplicateRecipe, error) {
	norm := importer.CanonicalizeURL(canonicalURL)
	if norm == "" {
		return nil, nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if dup, ok := t.byCanonical[norm]; ok {
		cp := *dup
		return &cp, nil
	}
	return nil, nil
}

func (t *prepareDuplicateTracker) FindRecipeByNormalizedTitle(_ context.Context, _ string) (*store.DuplicateRecipe, error) {
	return nil, nil
}

func (t *prepareDuplicateTracker) Record(title string, canonicalURLs ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, raw := range canonicalURLs {
		norm := importer.CanonicalizeURL(raw)
		if norm == "" {
			continue
		}
		if _, exists := t.byCanonical[norm]; !exists {
			t.byCanonical[norm] = &store.DuplicateRecipe{
				ID:    norm,
				Title: title,
			}
		}
	}
}

type candidateOutcome struct {
	done           bool
	row            csvBookmarkRow
	kind           string // "recipe", "duplicate", "not_recipe", "unrecoverable", "extraction_failed"
	recipe         SeedRecipe
	duplicateMatch string
	reason         string
	trace          PrepareTraceRecord
}

func loadExistingTraceRecords(path string, force bool) (map[string]PrepareTraceRecord, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || force {
		return nil, nil
	}
	data, err := os.ReadFile(trimmed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read existing trace jsonl %q: %w", trimmed, err)
	}
	records := make(map[string]PrepareTraceRecord)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec PrepareTraceRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return nil, fmt.Errorf("parse existing trace jsonl %q: %w", trimmed, err)
		}
		if rec.CanonicalURL != "" {
			records[rec.CanonicalURL] = rec
		}
		if rec.URL != "" {
			records[rec.URL] = rec
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan existing trace jsonl %q: %w", trimmed, err)
	}
	return records, nil
}

func writeTraceJSONLAtomically(path string, records []PrepareTraceRecord) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil
	}
	var buf bytes.Buffer
	for _, rec := range records {
		line, err := json.Marshal(rec)
		if err != nil {
			return fmt.Errorf("marshal trace jsonl record: %w", err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return writeFileAtomically(trimmed, buf.Bytes())
}

// prepareStateFile stores checkpointed extraction state separately from the editable output JSON.
type prepareStateFile struct {
	OutputSHA256      string             `json:"output_sha256,omitempty"`
	Recipes           []SeedRecipe       `json:"recipes"`
	SkippedNonRecipes []SkippedNonRecipe `json:"skipped_non_recipes"`
}

func resolvePrepareStatePath(cfg PrepareConfig) string {
	if s := strings.TrimSpace(cfg.StateJSON); s != "" {
		return s
	}
	return cfg.OutputJSON + ".state.json"
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(bytes.TrimSpace(data))
	return hex.EncodeToString(sum[:])
}

// RunPrepare reads the bookmarks CSV, collapses pre-fetch and post-redirect URL duplicates,
// excludes non-recipes, auto-recovers dead/WAF/paywalled links via Wayback Machine,
// computes cross-site same-dish clusters, and atomically writes the JSON file and Markdown report.
func RunPrepare(ctx context.Context, cfg PrepareConfig) (*PreparedSeedFile, error) {
	ctx = telemetry.WithOperation(ctx, telemetry.OperationSeed)

	if strings.TrimSpace(cfg.InputCSV) == "" {
		cfg.InputCSV = defaultInputCSV
	}
	if strings.TrimSpace(cfg.OutputJSON) == "" {
		cfg.OutputJSON = defaultOutputJSON
	}
	statePath := resolvePrepareStatePath(cfg)
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 4
	}
	if cfg.Limit < 0 {
		return nil, fmt.Errorf("limit must not be negative")
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	imp := cfg.Importer
	if imp == nil {
		var err error
		imp, err = buildDefaultImporter(cfg.WaybackBaseURL, logger)
		if err != nil {
			return nil, err
		}
	}

	if err := cleanupStaleTempFiles(cfg.OutputJSON); err != nil {
		return nil, err
	}
	if statePath != cfg.OutputJSON {
		if err := cleanupStaleTempFiles(statePath); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(cfg.ReportPath) != "" {
		if err := cleanupStaleTempFiles(cfg.ReportPath); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(cfg.TraceJSONL) != "" {
		if err := cleanupStaleTempFiles(cfg.TraceJSONL); err != nil {
			return nil, err
		}
	}

	rows, err := readBookmarksCSV(cfg.InputCSV)
	if err != nil {
		return nil, err
	}

	resumeRecipes, resumeNonRecipes, prevOutputSHA, err := loadExistingPrepareState(statePath, cfg.OutputJSON, cfg.Force)
	if err != nil {
		return nil, err
	}

	existingTraces, err := loadExistingTraceRecords(cfg.TraceJSONL, cfg.Force)
	if err != nil {
		return nil, err
	}

	seenPreFetch := make(map[string]string, len(rows))
	var candidates []csvBookmarkRow
	var preFetchDuplicates []DuplicateURLEntry
	selectedCount := 0

	for _, row := range rows {
		if _, exists := seenPreFetch[row.CanonicalURL]; exists {
			preFetchDuplicates = append(preFetchDuplicates, DuplicateURLEntry{
				URL:                 row.URL,
				CanonicalURL:        row.CanonicalURL,
				MatchedCanonicalURL: row.CanonicalURL,
				BookmarkTitle:       row.Title,
				Stage:               "pre_fetch_canonical",
			})
			continue
		}
		seenPreFetch[row.CanonicalURL] = row.URL
		_, hasRec := resumeRecipes[row.CanonicalURL]
		_, hasSkip := resumeNonRecipes[row.CanonicalURL]
		if cfg.Limit > 0 && selectedCount >= cfg.Limit && !hasRec && !hasSkip {
			continue
		}
		selectedCount++
		candidates = append(candidates, row)
	}

	dupTracker := newPrepareDuplicateTracker()
	imp.SetDuplicates(dupTracker)

	outcomes := make([]candidateOutcome, len(candidates))
	var outcomesMu sync.Mutex

	type workItem struct {
		idx int
		row csvBookmarkRow
	}
	workCh := make(chan workItem, len(candidates))
	for i, cand := range candidates {
		if existingRec, ok := resumeRecipes[cand.CanonicalURL]; ok {
			recordRecipeInTracker(dupTracker, cand.CanonicalURL, existingRec)
			recCopy := existingRec
			traceRec, hasPrevTrace := existingTraces[cand.CanonicalURL]
			if !hasPrevTrace {
				traceRec, hasPrevTrace = existingTraces[cand.URL]
			}
			if hasPrevTrace {
				traceRec.URL = cand.URL
				traceRec.CanonicalURL = cand.CanonicalURL
				traceRec.BookmarkTitle = cand.Title
				traceRec.Outcome = "prepared"
				traceRec.Recipe = &recCopy
				traceRec.ErrorReason = ""
			} else {
				traceRec = PrepareTraceRecord{
					URL:           cand.URL,
					CanonicalURL:  cand.CanonicalURL,
					FinalURL:      cand.URL,
					BookmarkTitle: cand.Title,
					ViaWayback:    existingRec.RecoveredWayback,
					Outcome:       "prepared",
					Recipe:        &recCopy,
				}
			}
			outcomes[i] = candidateOutcome{
				done:   true,
				row:    cand,
				kind:   "recipe",
				recipe: existingRec,
				trace:  traceRec,
			}
			continue
		}
		if existingSkip, ok := resumeNonRecipes[cand.CanonicalURL]; ok {
			traceRec, hasPrevTrace := existingTraces[cand.CanonicalURL]
			if !hasPrevTrace {
				traceRec, hasPrevTrace = existingTraces[cand.URL]
			}
			if hasPrevTrace {
				traceRec.URL = cand.URL
				traceRec.CanonicalURL = cand.CanonicalURL
				traceRec.BookmarkTitle = cand.Title
				traceRec.Outcome = "not_recipe"
				traceRec.Recipe = nil
				traceRec.ErrorReason = existingSkip.Reason
			} else {
				traceRec = PrepareTraceRecord{
					URL:           cand.URL,
					CanonicalURL:  cand.CanonicalURL,
					FinalURL:      cand.URL,
					BookmarkTitle: cand.Title,
					Outcome:       "not_recipe",
					ErrorReason:   existingSkip.Reason,
				}
			}
			outcomes[i] = candidateOutcome{
				done:   true,
				row:    cand,
				kind:   "not_recipe",
				reason: existingSkip.Reason,
				trace:  traceRec,
			}
			continue
		}
		workCh <- workItem{idx: i, row: cand}
	}
	close(workCh)

	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()

	var firstErr error
	workers := min(cfg.Concurrency, max(1, len(candidates)))
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for item := range workCh {
				if workCtx.Err() != nil {
					return
				}
				out, candErr := processCandidate(workCtx, imp, dupTracker, item.row, resumeRecipes, resumeNonRecipes, logger)
				if candErr != nil {
					outcomesMu.Lock()
					if firstErr == nil {
						firstErr = candErr
						cancelWork()
					}
					outcomesMu.Unlock()
					return
				}
				out.done = true
				outcomesMu.Lock()
				outcomes[item.idx] = out
				snapshot, snapshotTraces := assemblePreparedFileAndTraces(len(rows), len(candidates), preFetchDuplicates, outcomes)
				if cpErr := writePrepareStateAtomically(statePath, &prepareStateFile{
					OutputSHA256:      prevOutputSHA,
					Recipes:           snapshot.Recipes,
					SkippedNonRecipes: snapshot.SkippedNonRecipes,
				}); cpErr != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("checkpoint prepare state %q: %w", statePath, cpErr)
						cancelWork()
					}
					outcomesMu.Unlock()
					return
				}
				if trErr := writeTraceJSONLAtomically(cfg.TraceJSONL, snapshotTraces); trErr != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("write trace jsonl %q: %w", cfg.TraceJSONL, trErr)
						cancelWork()
					}
					outcomesMu.Unlock()
					return
				}
				outcomesMu.Unlock()
			}
		}()
	}
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("prepare interrupted: %w", err)
	}

	result, finalTraces := assemblePreparedFileAndTraces(len(rows), len(candidates), preFetchDuplicates, outcomes)
	if err := writeTraceJSONLAtomically(cfg.TraceJSONL, finalTraces); err != nil {
		return nil, fmt.Errorf("write trace jsonl %q: %w", cfg.TraceJSONL, err)
	}
	outputBytes, err := marshalPreparedJSON(result)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomically(cfg.OutputJSON, outputBytes); err != nil {
		return nil, fmt.Errorf("write prepared seed JSON %q: %w", cfg.OutputJSON, err)
	}
	if err := writePrepareStateAtomically(statePath, &prepareStateFile{
		OutputSHA256:      sha256Hex(outputBytes),
		Recipes:           result.Recipes,
		SkippedNonRecipes: result.SkippedNonRecipes,
	}); err != nil {
		return nil, fmt.Errorf("write prepare state %q: %w", statePath, err)
	}

	if strings.TrimSpace(cfg.ReportPath) != "" {
		reportText := formatPrepareReport(result)
		if err := writeFileAtomically(cfg.ReportPath, []byte(reportText)); err != nil {
			return nil, fmt.Errorf("write prepare report %q: %w", cfg.ReportPath, err)
		}
	}

	return result, nil
}

func assemblePreparedFile(
	totalCSVRows int,
	uniqueCandidateCount int,
	preFetchDuplicates []DuplicateURLEntry,
	outcomes []candidateOutcome,
) *PreparedSeedFile {
	res, _ := assemblePreparedFileAndTraces(totalCSVRows, uniqueCandidateCount, preFetchDuplicates, outcomes)
	return res
}

func assemblePreparedFileAndTraces(
	totalCSVRows int,
	uniqueCandidateCount int,
	preFetchDuplicates []DuplicateURLEntry,
	outcomes []candidateOutcome,
) (*PreparedSeedFile, []PrepareTraceRecord) {
	duplicates := make([]DuplicateURLEntry, 0, len(preFetchDuplicates))
	duplicates = append(duplicates, preFetchDuplicates...)
	traces := make([]PrepareTraceRecord, 0, len(preFetchDuplicates)+len(outcomes))
	for _, dup := range preFetchDuplicates {
		traces = append(traces, PrepareTraceRecord{
			URL:           dup.URL,
			CanonicalURL:  dup.CanonicalURL,
			FinalURL:      dup.URL,
			BookmarkTitle: dup.BookmarkTitle,
			Outcome:       "duplicate",
			ErrorReason:   "pre_fetch_canonical duplicate of " + dup.MatchedCanonicalURL,
		})
	}

	seenFinalCanonical := make(map[string]string, len(outcomes)*2)
	recipes := make([]SeedRecipe, 0, len(outcomes))
	skippedNonRecipes := make([]SkippedNonRecipe, 0)
	unrecoverableURLs := make([]UnrecoverableURL, 0)
	extractionFailures := make([]ExtractionFailure, 0)
	waybackRecoveredCount := 0

	for _, out := range outcomes {
		if !out.done {
			continue
		}
		reqCan := out.row.CanonicalURL
		traceRec := out.trace
		if traceRec.URL == "" {
			traceRec.URL = out.row.URL
		}
		if traceRec.CanonicalURL == "" {
			traceRec.CanonicalURL = reqCan
		}
		if traceRec.FinalURL == "" {
			traceRec.FinalURL = out.row.URL
		}
		if traceRec.BookmarkTitle == "" {
			traceRec.BookmarkTitle = out.row.Title
		}

		switch out.kind {
		case "duplicate":
			matched := out.duplicateMatch
			if matched == "" {
				matched = reqCan
			}
			duplicates = append(duplicates, DuplicateURLEntry{
				URL:                 out.row.URL,
				CanonicalURL:        reqCan,
				MatchedCanonicalURL: matched,
				BookmarkTitle:       out.row.Title,
				Stage:               "post_redirect_final_url",
			})
			traceRec.Outcome = "duplicate"
			traceRec.Recipe = nil
			if traceRec.ErrorReason == "" {
				traceRec.ErrorReason = "duplicate of " + matched
			}
			traces = append(traces, traceRec)

		case "not_recipe":
			if _, exists := seenFinalCanonical[reqCan]; !exists {
				seenFinalCanonical[reqCan] = out.row.URL
			}
			skippedNonRecipes = append(skippedNonRecipes, SkippedNonRecipe{
				URL:           out.row.URL,
				CanonicalURL:  reqCan,
				BookmarkTitle: out.row.Title,
				Reason:        out.reason,
			})
			traceRec.Outcome = "not_recipe"
			traceRec.Recipe = nil
			traceRec.ErrorReason = out.reason
			traces = append(traces, traceRec)

		case "unrecoverable":
			unrecoverableURLs = append(unrecoverableURLs, UnrecoverableURL{
				URL:           out.row.URL,
				CanonicalURL:  reqCan,
				BookmarkTitle: out.row.Title,
				Reason:        out.reason,
			})
			traceRec.Outcome = "unrecoverable"
			traceRec.Recipe = nil
			traceRec.ErrorReason = out.reason
			traces = append(traces, traceRec)

		case "extraction_failed":
			extractionFailures = append(extractionFailures, ExtractionFailure{
				URL:           out.row.URL,
				CanonicalURL:  reqCan,
				BookmarkTitle: out.row.Title,
				Reason:        out.reason,
			})
			traceRec.Outcome = "extraction_failed"
			traceRec.Recipe = nil
			traceRec.ErrorReason = out.reason
			traces = append(traces, traceRec)

		case "recipe":
			rec := out.recipe
			var matchedCanonical string
			if _, exists := seenFinalCanonical[reqCan]; exists {
				matchedCanonical = reqCan
			}
			if matchedCanonical == "" {
				for _, src := range rec.Sources {
					can := src.CanonicalURL
					if can == "" && src.URL != "" {
						can = importer.CanonicalizeURL(src.URL)
					}
					if can != "" {
						if _, exists := seenFinalCanonical[can]; exists {
							matchedCanonical = can
							break
						}
					}
				}
			}
			if matchedCanonical != "" {
				duplicates = append(duplicates, DuplicateURLEntry{
					URL:                 out.row.URL,
					CanonicalURL:        reqCan,
					MatchedCanonicalURL: matchedCanonical,
					BookmarkTitle:       out.row.Title,
					Stage:               "post_redirect_final_url",
				})
				traceRec.Outcome = "duplicate"
				traceRec.Recipe = nil
				traceRec.ErrorReason = "post_redirect_final_url duplicate of " + matchedCanonical
				traces = append(traces, traceRec)
				continue
			}

			seenFinalCanonical[reqCan] = out.row.URL
			for _, src := range rec.Sources {
				can := src.CanonicalURL
				if can == "" && src.URL != "" {
					can = importer.CanonicalizeURL(src.URL)
				}
				if can != "" {
					seenFinalCanonical[can] = src.URL
				}
			}
			if rec.RecoveredWayback {
				waybackRecoveredCount++
			}
			recipes = append(recipes, rec)
			recCopy := rec
			traceRec.Outcome = "prepared"
			traceRec.Recipe = &recCopy
			traceRec.ErrorReason = ""
			traces = append(traces, traceRec)
		}
	}

	clusters := buildSameDishClusters(recipes)

	return &PreparedSeedFile{
		Stats: PrepareStats{
			TotalCSVRows:         totalCSVRows,
			UniqueCandidateURLs:  uniqueCandidateCount,
			DuplicateURLs:        len(duplicates),
			PreparedRecipes:      len(recipes),
			RecoveredViaWayback:  waybackRecoveredCount,
			SkippedNonRecipes:    len(skippedNonRecipes),
			UnrecoverableURLs:    len(unrecoverableURLs),
			ExtractionFailures:   len(extractionFailures),
			SameDishClusterCount: len(clusters),
		},
		Recipes:            recipes,
		SameDishClusters:   clusters,
		SkippedNonRecipes:  skippedNonRecipes,
		UnrecoverableURLs:  unrecoverableURLs,
		ExtractionFailures: extractionFailures,
		DuplicateURLs:      duplicates,
	}, traces
}

func marshalPreparedJSON(file *PreparedSeedFile) ([]byte, error) {
	jsonBytes, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal prepared seed JSON: %w", err)
	}
	return append(jsonBytes, '\n'), nil
}

func writePreparedJSONAtomically(path string, file *PreparedSeedFile) error {
	jsonBytes, err := marshalPreparedJSON(file)
	if err != nil {
		return err
	}
	return writeFileAtomically(path, jsonBytes)
}

func writePrepareStateAtomically(path string, state *prepareStateFile) error {
	jsonBytes, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal prepare state JSON: %w", err)
	}
	jsonBytes = append(jsonBytes, '\n')
	return writeFileAtomically(path, jsonBytes)
}

func isBookmarkInputError(err error) bool {
	return errors.Is(err, importer.ErrInvalidURL) ||
		errors.Is(err, importer.ErrBlockedAddress) ||
		errors.Is(err, importer.ErrBodyTooLarge)
}

func buildTraceFromResponse(row csvBookmarkRow, resp importer.Response, outcome string, rec *SeedRecipe, errReason string) PrepareTraceRecord {
	finalURL := strings.TrimSpace(resp.FinalURL)
	if finalURL == "" {
		finalURL = row.URL
	}
	return PrepareTraceRecord{
		URL:           row.URL,
		CanonicalURL:  row.CanonicalURL,
		FinalURL:      finalURL,
		BookmarkTitle: row.Title,
		ViaWayback:    resp.ViaWayback,
		WaybackURL:    resp.WaybackURL,
		HTTPStatus:    resp.HTTPStatus,
		HasJSONLD:     resp.HasJSONLD,
		InputText:     resp.InputText,
		Model:         resp.Model,
		InputTokens:   resp.InputTokens,
		OutputTokens:  resp.OutputTokens,
		LatencyMs:     resp.LatencyMs,
		FinishReason:  resp.FinishReason,
		Outcome:       outcome,
		Recipe:        rec,
		ErrorReason:   errReason,
	}
}

func processCandidate(
	ctx context.Context,
	imp *importer.Importer,
	dupTracker *prepareDuplicateTracker,
	row csvBookmarkRow,
	resumeRecipes map[string]SeedRecipe,
	resumeNonRecipes map[string]SkippedNonRecipe,
	logger *slog.Logger,
) (candidateOutcome, error) {
	reqCan := row.CanonicalURL

	if existingRec, ok := resumeRecipes[reqCan]; ok {
		recordRecipeInTracker(dupTracker, reqCan, existingRec)
		recCopy := existingRec
		return candidateOutcome{
			row:    row,
			kind:   "recipe",
			recipe: existingRec,
			trace: PrepareTraceRecord{
				URL:           row.URL,
				CanonicalURL:  reqCan,
				FinalURL:      row.URL,
				BookmarkTitle: row.Title,
				ViaWayback:    existingRec.RecoveredWayback,
				Outcome:       "prepared",
				Recipe:        &recCopy,
			},
		}, nil
	}

	if existingSkip, ok := resumeNonRecipes[reqCan]; ok {
		return candidateOutcome{
			row:    row,
			kind:   "not_recipe",
			reason: existingSkip.Reason,
			trace: PrepareTraceRecord{
				URL:           row.URL,
				CanonicalURL:  reqCan,
				FinalURL:      row.URL,
				BookmarkTitle: row.Title,
				Outcome:       "not_recipe",
				ErrorReason:   existingSkip.Reason,
			},
		}, nil
	}

	if existingDup, _ := dupTracker.FindRecipeByCanonicalURL(ctx, reqCan); existingDup != nil {
		return candidateOutcome{
			row:            row,
			kind:           "duplicate",
			duplicateMatch: reqCan,
			trace: PrepareTraceRecord{
				URL:           row.URL,
				CanonicalURL:  reqCan,
				FinalURL:      row.URL,
				BookmarkTitle: row.Title,
				Outcome:       "duplicate",
				ErrorReason:   "duplicate of " + reqCan,
			},
		}, nil
	}

	resp, err := imp.Import(ctx, importer.Request{URL: row.URL})
	if err != nil {
		if ctx.Err() != nil {
			return candidateOutcome{}, ctx.Err()
		}
		if isBookmarkInputError(err) {
			return candidateOutcome{
				row:    row,
				kind:   "unrecoverable",
				reason: err.Error(),
				trace:  buildTraceFromResponse(row, resp, "unrecoverable", nil, err.Error()),
			}, nil
		}
		if errors.Is(err, importer.ErrFetchFailed) {
			resp = importer.Response{
				Status:        "dead",
				URL:           row.URL,
				Reason:        err.Error(),
				CanTryWayback: true,
				FinalURL:      resp.FinalURL,
				CanonicalURL:  resp.CanonicalURL,
				HTTPStatus:    resp.HTTPStatus,
			}
		} else {
			logger.Warn("recipe extraction failed; recording for retry on next run", "url", row.URL, "error", err)
			return candidateOutcome{
				row:    row,
				kind:   "extraction_failed",
				reason: err.Error(),
				trace:  buildTraceFromResponse(row, resp, "extraction_failed", nil, err.Error()),
			}, nil
		}
	}

	switch resp.Status {
	case "duplicate":
		matched := reqCan
		if resp.ExistingRecipe != nil && resp.ExistingRecipe.ID != "" {
			matched = resp.ExistingRecipe.ID
		}
		return candidateOutcome{
			row:            row,
			kind:           "duplicate",
			duplicateMatch: matched,
			trace:          buildTraceFromResponse(row, resp, "duplicate", nil, "duplicate of "+matched),
		}, nil

	case "not_recipe":
		return candidateOutcome{
			row:    row,
			kind:   "not_recipe",
			reason: resp.Reason,
			trace:  buildTraceFromResponse(row, resp, "not_recipe", nil, resp.Reason),
		}, nil

	case "ok":
		rec := draftToSeedRecipe(resp.Draft, row, false)
		recordRecipeInTracker(dupTracker, reqCan, rec)
		recCopy := rec
		return candidateOutcome{
			row:    row,
			kind:   "recipe",
			recipe: rec,
			trace:  buildTraceFromResponse(row, resp, "prepared", &recCopy, ""),
		}, nil

	case "dead", "blocked":
		initialReason := strings.TrimSpace(resp.Reason)
		initialHTTPStatus := resp.HTTPStatus
		initialFinalURL := resp.FinalURL
		wbResp, wbErr := imp.Import(ctx, importer.Request{
			URL:             row.URL,
			TryWayback:      true,
			IgnoreDuplicate: true,
		})
		if wbResp.HTTPStatus == 0 && initialHTTPStatus != 0 {
			wbResp.HTTPStatus = initialHTTPStatus
		}
		if strings.TrimSpace(wbResp.FinalURL) == "" && strings.TrimSpace(initialFinalURL) != "" {
			wbResp.FinalURL = initialFinalURL
		}
		if wbErr != nil {
			if ctx.Err() != nil {
				return candidateOutcome{}, ctx.Err()
			}
			combined := combineReasons(initialReason, wbErr.Error())
			if errors.Is(wbErr, importer.ErrFetchFailed) || isBookmarkInputError(wbErr) {
				logger.Warn("wayback recovery fetch failed", "url", row.URL, "error", wbErr)
				return candidateOutcome{
					row:    row,
					kind:   "unrecoverable",
					reason: combined,
					trace:  buildTraceFromResponse(row, wbResp, "unrecoverable", nil, combined),
				}, nil
			}
			logger.Warn("wayback extraction failed; recording for retry on next run", "url", row.URL, "error", wbErr)
			return candidateOutcome{
				row:    row,
				kind:   "extraction_failed",
				reason: combined,
				trace:  buildTraceFromResponse(row, wbResp, "extraction_failed", nil, combined),
			}, nil
		}

		switch wbResp.Status {
		case "ok":
			rec := draftToSeedRecipe(wbResp.Draft, row, true)
			recordRecipeInTracker(dupTracker, reqCan, rec)
			recCopy := rec
			return candidateOutcome{
				row:    row,
				kind:   "recipe",
				recipe: rec,
				trace:  buildTraceFromResponse(row, wbResp, "prepared", &recCopy, ""),
			}, nil
		case "not_recipe":
			return candidateOutcome{
				row:    row,
				kind:   "not_recipe",
				reason: wbResp.Reason,
				trace:  buildTraceFromResponse(row, wbResp, "not_recipe", nil, wbResp.Reason),
			}, nil
		default:
			combined := combineReasons(initialReason, wbResp.Reason)
			return candidateOutcome{
				row:    row,
				kind:   "unrecoverable",
				reason: combined,
				trace:  buildTraceFromResponse(row, wbResp, "unrecoverable", nil, combined),
			}, nil
		}

	default:
		reason := fmt.Sprintf("unexpected import status %q", resp.Status)
		return candidateOutcome{
			row:    row,
			kind:   "unrecoverable",
			reason: reason,
			trace:  buildTraceFromResponse(row, resp, "unrecoverable", nil, reason),
		}, nil
	}
}

func draftToSeedRecipe(d importer.Draft, row csvBookmarkRow, recoveredWayback bool) SeedRecipe {
	sources := make([]store.RecipeSourceInput, 0, len(d.Sources))
	for _, s := range d.Sources {
		src := s
		src.Kind = strings.TrimSpace(src.Kind)
		if src.Kind == "" {
			src.Kind = "url"
		}
		src.URL = strings.TrimSpace(src.URL)
		src.CanonicalURL = strings.TrimSpace(src.CanonicalURL)
		if src.CanonicalURL == "" && src.URL != "" {
			src.CanonicalURL = importer.CanonicalizeURL(src.URL)
		}
		src.Label = strings.TrimSpace(src.Label)
		if src.Label == "" {
			src.Label = hostFromURL(src.URL)
			if src.Label == "" {
				src.Label = "Web Import"
			}
		}
		sources = append(sources, src)
	}
	if len(sources) == 0 && strings.TrimSpace(row.URL) != "" {
		sources = append(sources, store.RecipeSourceInput{
			Kind:         "url",
			Label:        hostFromURL(row.URL),
			URL:          row.URL,
			CanonicalURL: row.CanonicalURL,
		})
	}

	ingredients := d.Ingredients
	if ingredients == nil {
		ingredients = []store.Ingredient{}
	}
	steps := d.Steps
	if steps == nil {
		steps = []store.Step{}
	}
	tags := store.NormalizeTags(d.Tags)

	return SeedRecipe{
		Title:                strings.TrimSpace(d.Title),
		NormalizedTitle:      store.NormalizeRecipeTitle(d.Title),
		Description:          strings.TrimSpace(d.Description),
		Servings:             d.Servings,
		ServingsUnit:         strings.TrimSpace(d.ServingsUnit),
		PrepTimeMin:          d.PrepTimeMin,
		CookTimeMin:          d.CookTimeMin,
		Ingredients:          ingredients,
		Steps:                steps,
		Notes:                strings.TrimSpace(d.Notes),
		Tags:                 tags,
		Sources:              sources,
		CandidateImageURL:    strings.TrimSpace(d.CandidateImageURL),
		BookmarkTitle:        row.Title,
		OriginalCanonicalURL: row.CanonicalURL,
		RecoveredWayback:     recoveredWayback,
	}
}

func recordRecipeInTracker(dupTracker *prepareDuplicateTracker, reqCan string, rec SeedRecipe) {
	canonicals := make([]string, 0, len(rec.Sources)+1)
	if reqCan != "" {
		canonicals = append(canonicals, reqCan)
	}
	for _, src := range rec.Sources {
		if src.CanonicalURL != "" {
			canonicals = append(canonicals, src.CanonicalURL)
		} else if src.URL != "" {
			canonicals = append(canonicals, importer.CanonicalizeURL(src.URL))
		}
	}
	dupTracker.Record(rec.Title, canonicals...)
}

func combineReasons(primary, secondary string) string {
	p := strings.TrimSpace(primary)
	s := strings.TrimSpace(secondary)
	switch {
	case p != "" && s != "" && p != s:
		return p + " (Wayback: " + s + ")"
	case p != "":
		return p
	case s != "":
		return s
	default:
		return "unreachable and no Wayback Machine snapshot available"
	}
}

func buildSameDishClusters(recipes []SeedRecipe) []SameDishCluster {
	var order []string
	grouped := make(map[string][]SameDishClusterItem)

	for _, rec := range recipes {
		norm := store.NormalizeRecipeTitle(rec.Title)
		if norm == "" {
			continue
		}
		if _, exists := grouped[norm]; !exists {
			order = append(order, norm)
		}
		var primaryURL, primaryCanonical, primaryLabel string
		if len(rec.Sources) > 0 {
			primaryURL = rec.Sources[0].URL
			primaryCanonical = rec.Sources[0].CanonicalURL
			primaryLabel = rec.Sources[0].Label
		}
		grouped[norm] = append(grouped[norm], SameDishClusterItem{
			Title:        rec.Title,
			URL:          primaryURL,
			CanonicalURL: primaryCanonical,
			SourceLabel:  primaryLabel,
		})
	}

	sort.Strings(order)
	clusters := make([]SameDishCluster, 0)
	for _, norm := range order {
		items := grouped[norm]
		if len(items) < 2 {
			continue
		}
		clusters = append(clusters, SameDishCluster{
			NormalizedTitle: norm,
			Recipes:         items,
		})
	}
	return clusters
}

func formatPrepareReport(file *PreparedSeedFile) string {
	var b strings.Builder
	b.WriteString("# Seed Prepare Summary Report\n\n")
	b.WriteString("## Summary Statistics\n\n")
	fmt.Fprintf(&b, "- **Total CSV rows read**: %d\n", file.Stats.TotalCSVRows)
	fmt.Fprintf(&b, "- **Unique candidate URLs**: %d\n", file.Stats.UniqueCandidateURLs)
	fmt.Fprintf(&b, "- **Duplicate URL rows collapsed**: %d\n", file.Stats.DuplicateURLs)
	fmt.Fprintf(&b, "- **Prepared recipes**: %d (%d recovered via Wayback Machine)\n", file.Stats.PreparedRecipes, file.Stats.RecoveredViaWayback)
	fmt.Fprintf(&b, "- **Skipped non-recipes (`is_recipe == false`)**: %d\n", file.Stats.SkippedNonRecipes)
	fmt.Fprintf(&b, "- **Unrecoverable URLs (needs manual import)**: %d\n", file.Stats.UnrecoverableURLs)
	fmt.Fprintf(&b, "- **Extraction failures (retryable on next run)**: %d\n", file.Stats.ExtractionFailures)
	fmt.Fprintf(&b, "- **Cross-site same-dish clusters**: %d\n\n", file.Stats.SameDishClusterCount)

	b.WriteString("## Cross-Site Same-Dish Clusters\n\n")
	if len(file.SameDishClusters) == 0 {
		b.WriteString("None.\n\n")
	} else {
		for _, cl := range file.SameDishClusters {
			fmt.Fprintf(&b, "### `%s` (%d recipes)\n", cl.NormalizedTitle, len(cl.Recipes))
			for _, item := range cl.Recipes {
				fmt.Fprintf(&b, "- **%s** (%s) — %s\n", item.Title, item.SourceLabel, item.URL)
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("## Skipped Non-Recipes\n\n")
	if len(file.SkippedNonRecipes) == 0 {
		b.WriteString("None.\n\n")
	} else {
		for _, nr := range file.SkippedNonRecipes {
			fmt.Fprintf(&b, "- **%s** (%s): %s\n", nonEmpty(nr.BookmarkTitle, nr.URL), nr.URL, nr.Reason)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Unrecoverable URLs (Needs Manual Import)\n\n")
	if len(file.UnrecoverableURLs) == 0 {
		b.WriteString("None.\n\n")
	} else {
		for _, ur := range file.UnrecoverableURLs {
			fmt.Fprintf(&b, "- **%s** (%s): %s\n", nonEmpty(ur.BookmarkTitle, ur.URL), ur.URL, ur.Reason)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Extraction Failures (Retryable)\n\n")
	if len(file.ExtractionFailures) == 0 {
		b.WriteString("None.\n\n")
	} else {
		for _, ef := range file.ExtractionFailures {
			fmt.Fprintf(&b, "- **%s** (%s): %s\n", nonEmpty(ef.BookmarkTitle, ef.URL), ef.URL, ef.Reason)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Collapsed URL Duplicates\n\n")
	if len(file.DuplicateURLs) == 0 {
		b.WriteString("None.\n")
	} else {
		for _, dup := range file.DuplicateURLs {
			fmt.Fprintf(&b, "- `%s` -> `%s` (%s)\n", dup.URL, dup.MatchedCanonicalURL, dup.Stage)
		}
	}

	return b.String()
}

func nonEmpty(primary, fallback string) string {
	if strings.TrimSpace(primary) != "" {
		return strings.TrimSpace(primary)
	}
	return strings.TrimSpace(fallback)
}

func readBookmarksCSV(path string) ([]csvBookmarkRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open bookmarks CSV %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1

	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read bookmarks CSV %q: %w", path, err)
	}
	if len(records) == 0 {
		return nil, nil
	}

	groupIdx, titleIdx, urlIdx, descIdx := 0, 1, 2, 3
	startRow := 0
	header := records[0]
	for i, col := range header {
		switch strings.ToLower(strings.TrimSpace(strings.TrimPrefix(col, "\ufeff"))) {
		case "group_key":
			groupIdx = i
			startRow = 1
		case "title":
			titleIdx = i
			startRow = 1
		case "url":
			urlIdx = i
			startRow = 1
		case "description":
			descIdx = i
			startRow = 1
		}
	}

	rows := make([]csvBookmarkRow, 0, max(0, len(records)-startRow))
	for _, rec := range records[startRow:] {
		rawURL := strings.TrimSpace(cellAt(rec, urlIdx))
		if rawURL == "" {
			continue
		}
		canonical := importer.CanonicalizeURL(rawURL)
		if canonical == "" {
			continue
		}
		rows = append(rows, csvBookmarkRow{
			GroupKey:     strings.TrimSpace(cellAt(rec, groupIdx)),
			Title:        strings.TrimSpace(cellAt(rec, titleIdx)),
			URL:          rawURL,
			CanonicalURL: canonical,
			Description:  strings.TrimSpace(cellAt(rec, descIdx)),
		})
	}
	return rows, nil
}

func cellAt(row []string, idx int) string {
	if idx >= 0 && idx < len(row) {
		return row[idx]
	}
	return ""
}

func loadExistingPrepareState(statePath, outputPath string, force bool) (map[string]SeedRecipe, map[string]SkippedNonRecipe, string, error) {
	recipesByCanonical := make(map[string]SeedRecipe)
	nonRecipesByCanonical := make(map[string]SkippedNonRecipe)

	var state prepareStateFile
	var stateExists bool
	stateBytes, err := os.ReadFile(statePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, "", fmt.Errorf("read prepare state file %q: %w", statePath, err)
	}
	if err == nil && len(bytes.TrimSpace(stateBytes)) > 0 {
		if err := json.Unmarshal(stateBytes, &state); err != nil {
			return nil, nil, "", fmt.Errorf("parse prepare state file %q: %w", statePath, err)
		}
		stateExists = true
	}

	outputBytes, outErr := os.ReadFile(outputPath)
	if outErr != nil && !errors.Is(outErr, os.ErrNotExist) {
		return nil, nil, "", fmt.Errorf("read existing prepare output %q: %w", outputPath, outErr)
	}
	outputExists := outErr == nil && len(bytes.TrimSpace(outputBytes)) > 0

	if outputExists && !force {
		if !stateExists {
			return nil, nil, "", fmt.Errorf("output file %q already exists without state file %q (likely hand-edited); pass --force to overwrite", outputPath, statePath)
		}
		currentSHA := sha256Hex(outputBytes)
		if state.OutputSHA256 != "" && currentSHA != state.OutputSHA256 {
			return nil, nil, "", fmt.Errorf("output file %q has been hand-edited or rationalized outside prepare; pass --force to overwrite", outputPath)
		}
	}

	for _, rec := range state.Recipes {
		if c := importer.CanonicalizeURL(rec.OriginalCanonicalURL); c != "" {
			recipesByCanonical[c] = rec
		}
		for _, src := range rec.Sources {
			c := strings.TrimSpace(src.CanonicalURL)
			if c == "" && src.URL != "" {
				c = importer.CanonicalizeURL(src.URL)
			} else if c != "" {
				c = importer.CanonicalizeURL(c)
			}
			if c != "" {
				if _, exists := recipesByCanonical[c]; !exists {
					recipesByCanonical[c] = rec
				}
			}
		}
	}
	for _, nr := range state.SkippedNonRecipes {
		c := nr.CanonicalURL
		if c == "" {
			c = importer.CanonicalizeURL(nr.URL)
		}
		if c != "" {
			nonRecipesByCanonical[c] = nr
		}
	}
	return recipesByCanonical, nonRecipesByCanonical, state.OutputSHA256, nil
}

// RunLoad reads the rationalized JSON file, skips any Recipe whose canonical Source URL
// already exists in SQLite, inserts new Recipes as Untried with AI tags and Sources,
// and non-blockingly fetches, resizes/encodes, and stores available JPEG hero photos.
func RunLoad(ctx context.Context, cfg LoadConfig) (*LoadResult, error) {
	if strings.TrimSpace(cfg.InputJSON) == "" {
		cfg.InputJSON = defaultOutputJSON
	}
	createdBy := strings.TrimSpace(cfg.CreatedBy)
	if createdBy == "" {
		createdBy = defaultSeedCreatedBy()
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	recipes, err := readSeedRecipesJSON(cfg.InputJSON)
	if err != nil {
		return nil, err
	}

	st := cfg.Store
	if st == nil {
		dbPath := strings.TrimSpace(cfg.DBPath)
		if dbPath == "" {
			dbPath = defaultDBPath
		}
		opened, err := store.Open(dbPath)
		if err != nil {
			return nil, fmt.Errorf("open sqlite store %q: %w", dbPath, err)
		}
		defer func() { _ = opened.Close() }()
		st = opened
	}

	mediaStore := cfg.Media
	if mediaStore == nil && strings.TrimSpace(cfg.ImagesDir) != "" {
		ms, err := media.NewLocalStore(cfg.ImagesDir)
		if err != nil {
			return nil, fmt.Errorf("initialize local media store %q: %w", cfg.ImagesDir, err)
		}
		mediaStore = ms
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = importer.NewSafeHTTPClient(nil)
	}

	result := &LoadResult{
		TotalInput:  len(recipes),
		InsertedIDs: []string{},
	}

	for _, rec := range recipes {
		if err := ctx.Err(); err != nil {
			return result, fmt.Errorf("load interrupted: %w", err)
		}

		title := strings.TrimSpace(rec.Title)
		if title == "" {
			return result, fmt.Errorf("seed recipe is missing required title")
		}

		sources := normalizeSeedSources(rec.Sources)

		existing, err := findExistingSeedRecipe(ctx, st, title, sources)
		if err != nil {
			return result, err
		}
		if existing != nil {
			result.SkippedExisting++
			logger.Info("skipping existing seed recipe",
				"title", title,
				"existing_id", existing.ID,
				"existing_title", existing.Title,
			)
			if (existing.HeroImageKey == nil || strings.TrimSpace(*existing.HeroImageKey) == "") && mediaStore != nil {
				if candidateImg := strings.TrimSpace(rec.CandidateImageURL); candidateImg != "" {
					if err := attachSeedHeroImage(ctx, st, mediaStore, httpClient, existing.ID, candidateImg, logger); err != nil {
						result.ImageFailures++
						logger.Warn("seed hero image retry failed; keeping existing recipe without photo",
							"recipe_id", existing.ID,
							"title", existing.Title,
							"image_url", candidateImg,
							"error", err,
						)
					} else {
						result.ImagesSaved++
					}
				}
			}
			continue
		}

		servings := rec.Servings
		if servings <= 0 {
			servings = 4
		}
		servingsUnit := strings.TrimSpace(rec.ServingsUnit)
		if servingsUnit == "" {
			servingsUnit = "servings"
		}

		created, err := st.CreateRecipe(ctx, store.CreateRecipeInput{
			Title:        title,
			Description:  strings.TrimSpace(rec.Description),
			Servings:     servings,
			ServingsUnit: servingsUnit,
			PrepTimeMin:  rec.PrepTimeMin,
			CookTimeMin:  rec.CookTimeMin,
			Ingredients:  rec.Ingredients,
			Steps:        rec.Steps,
			Notes:        strings.TrimSpace(rec.Notes),
			Sources:      sources,
			Tags:         rec.Tags,
			Variants:     rec.Variants,
			InCookNext:   false,
			CreatedBy:    createdBy,
		})
		if err != nil {
			return result, fmt.Errorf("insert seed recipe %q: %w", title, err)
		}

		if candidateImg := strings.TrimSpace(rec.CandidateImageURL); candidateImg != "" && mediaStore != nil {
			if err := attachSeedHeroImage(ctx, st, mediaStore, httpClient, created.ID, candidateImg, logger); err != nil {
				result.ImageFailures++
				logger.Warn("seed hero image failed; keeping recipe without photo",
					"recipe_id", created.ID,
					"title", created.Title,
					"image_url", candidateImg,
					"error", err,
				)
			} else {
				result.ImagesSaved++
			}
		}

		result.Inserted++
		result.InsertedIDs = append(result.InsertedIDs, created.ID)
	}

	return result, nil
}

func readSeedRecipesJSON(path string) ([]SeedRecipe, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read seed JSON %q: %w", path, err)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("seed JSON %q is empty", path)
	}

	if trimmed[0] == '[' {
		var list []SeedRecipe
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, fmt.Errorf("unmarshal seed recipes array from %q: %w", path, err)
		}
		return list, nil
	}

	var file PreparedSeedFile
	if err := json.Unmarshal(trimmed, &file); err != nil {
		return nil, fmt.Errorf("unmarshal prepared seed file %q: %w", path, err)
	}
	return file.Recipes, nil
}

func normalizeSeedSources(in []store.RecipeSourceInput) []store.RecipeSourceInput {
	out := make([]store.RecipeSourceInput, 0, len(in))
	for _, src := range in {
		kind := strings.TrimSpace(src.Kind)
		switch kind {
		case "url", "wayback", "book", "person":
		default:
			kind = "url"
		}
		rawURL := strings.TrimSpace(src.URL)
		canonical := strings.TrimSpace(src.CanonicalURL)
		if canonical == "" && rawURL != "" {
			canonical = importer.CanonicalizeURL(rawURL)
		} else if canonical != "" {
			canonical = importer.CanonicalizeURL(canonical)
		}
		label := strings.TrimSpace(src.Label)
		if label == "" {
			label = hostFromURL(rawURL)
			if label == "" {
				label = "Seed Import"
			}
		}
		out = append(out, store.RecipeSourceInput{
			Kind:         kind,
			Label:        label,
			URL:          rawURL,
			CanonicalURL: canonical,
		})
	}
	return out
}

type existingSeedRecipe struct {
	ID           string
	Title        string
	HeroImageKey *string
}

func findExistingSeedRecipe(ctx context.Context, st *store.Store, title string, sources []store.RecipeSourceInput) (*existingSeedRecipe, error) {
	hasCanonicalSource := false
	for _, src := range sources {
		canonical := importer.CanonicalizeURL(src.CanonicalURL)
		if canonical == "" && src.URL != "" {
			canonical = importer.CanonicalizeURL(src.URL)
		}
		if canonical == "" {
			continue
		}
		hasCanonicalSource = true

		var id, existingTitle string
		var heroKey sql.NullString
		err := st.DB().QueryRowContext(ctx, `
			SELECT r.id, r.title, r.hero_image_key
			FROM recipe_sources rs
			JOIN recipes r ON r.id = rs.recipe_id
			WHERE rs.canonical_url = ?
			ORDER BY r.created_at DESC, r.id ASC
			LIMIT 1
		`, canonical).Scan(&id, &existingTitle, &heroKey)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("check canonical source URL %q: %w", canonical, err)
		}
		var heroPtr *string
		if heroKey.Valid && strings.TrimSpace(heroKey.String) != "" {
			val := heroKey.String
			heroPtr = &val
		}
		return &existingSeedRecipe{
			ID:           id,
			Title:        existingTitle,
			HeroImageKey: heroPtr,
		}, nil
	}

	if hasCanonicalSource {
		return nil, nil
	}

	normTitle := store.NormalizeRecipeTitle(title)
	if normTitle == "" {
		return nil, fmt.Errorf("seed recipe %q has no URL source and empty normalized title", title)
	}

	rows, err := st.DB().QueryContext(ctx, `
		SELECT id, title, hero_image_key
		FROM recipes
		ORDER BY created_at DESC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query existing recipes by normalized title: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id, existingTitle string
		var heroKey sql.NullString
		if err := rows.Scan(&id, &existingTitle, &heroKey); err != nil {
			return nil, fmt.Errorf("scan existing recipe for normalized title match: %w", err)
		}
		if store.NormalizeRecipeTitle(existingTitle) == normTitle {
			var heroPtr *string
			if heroKey.Valid && strings.TrimSpace(heroKey.String) != "" {
				val := heroKey.String
				heroPtr = &val
			}
			return &existingSeedRecipe{
				ID:           id,
				Title:        existingTitle,
				HeroImageKey: heroPtr,
			}, nil
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recipes for normalized title match: %w", err)
	}
	return nil, nil
}

func attachSeedHeroImage(ctx context.Context, st *store.Store, mediaStore media.Store, httpClient *http.Client, recipeID, imageURL string, logger *slog.Logger) error {
	rawBytes, err := importer.FetchImage(ctx, httpClient, imageURL, media.MaxUploadBytes)
	if err != nil {
		return fmt.Errorf("fetch image: %w", err)
	}
	jpegBytes, err := media.ProcessHeroImage(bytes.NewReader(rawBytes))
	if err != nil {
		return fmt.Errorf("process hero image: %w", err)
	}
	key := fmt.Sprintf("recipes/%s/%s.jpg", recipeID, uuid.NewString())
	if err := mediaStore.Put(ctx, key, jpegBytes); err != nil {
		return fmt.Errorf("store hero image: %w", err)
	}
	if _, err := st.SetRecipeHeroImage(ctx, recipeID, &key); err != nil {
		if delErr := mediaStore.Delete(context.Background(), key); delErr != nil && logger != nil {
			logger.Warn("failed to delete orphaned hero image after database failure",
				"recipe_id", recipeID,
				"image_key", key,
				"error", delErr,
			)
		}
		return fmt.Errorf("set recipe hero_image_key: %w", err)
	}
	return nil
}

func hostFromURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func cleanupStaleTempFiles(targetPath string) error {
	dir := filepath.Dir(targetPath)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read directory %q for stale temp cleanup: %w", dir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasPrefix(name, tempFilePrefix) && strings.HasSuffix(name, ".tmp") {
			if rmErr := os.Remove(filepath.Join(dir, name)); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				return fmt.Errorf("remove stale temp file %q: %w", filepath.Join(dir, name), rmErr)
			}
		}
	}
	return nil
}

func writeFileAtomically(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create parent directory %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, tempFilePrefix+"*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file in %q: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file %q: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file %q: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file %q: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return fmt.Errorf("rename temp file %q to %q: %w", tmpName, targetPath, err)
	}
	cleanup = false
	return nil
}
