package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kewalaka/recipe-lab/internal/store"
)

// ErrEmptyImportInput indicates neither a URL nor pasted text was supplied.
var ErrEmptyImportInput = errors.New("either url or text is required")

// DuplicateFinder looks up existing non-retired recipes for Stage 1 (canonical URL)
// and Stage 2 (normalized title) duplicate detection.
type DuplicateFinder interface {
	FindRecipeByCanonicalURL(ctx context.Context, canonicalURL string) (*store.DuplicateRecipe, error)
	FindRecipeByNormalizedTitle(ctx context.Context, title string) (*store.DuplicateRecipe, error)
}

// Request represents a POST /api/import request payload.
type Request struct {
	URL             string                   `json:"url"`
	Text            string                   `json:"text"`
	RetrySmarter    bool                     `json:"retry_smarter"`
	IgnoreDuplicate bool                     `json:"ignore_duplicate"`
	TryWayback      bool                     `json:"try_wayback"`
	AttachedSource  *store.RecipeSourceInput `json:"attached_source,omitempty"`
}

// Draft represents the ephemeral recipe draft returned by POST /api/import.
// Nothing is persisted to SQLite until the user saves via POST /api/recipes.
type Draft struct {
	Title             string                    `json:"title"`
	Description       string                    `json:"description"`
	Servings          float64                   `json:"servings"`
	ServingsUnit      string                    `json:"servings_unit"`
	PrepTimeMin       *int                      `json:"prep_time_min"`
	CookTimeMin       *int                      `json:"cook_time_min"`
	Ingredients       []store.Ingredient        `json:"ingredients"`
	Steps             []store.Step              `json:"steps"`
	Notes             string                    `json:"notes"`
	Tags              []string                  `json:"tags"`
	Sources           []store.RecipeSourceInput `json:"sources"`
	CandidateImageURL string                    `json:"candidate_image_url,omitempty"`
}

// Response represents the discriminated JSON response from POST /api/import.
// Status is one of: "ok", "duplicate", "dead", "blocked", or "not_recipe".
type Response struct {
	Status             string                   `json:"status"`
	Draft              Draft                    `json:"draft"`
	RawSource          string                   `json:"raw_source"`
	RetriedSmarterPass bool                     `json:"retried_smarter_pass"`
	PossibleDuplicate  *store.DuplicateRecipe   `json:"possible_duplicate"`
	ExistingRecipe     *store.DuplicateRecipe   `json:"existing_recipe,omitempty"`
	URL                string                   `json:"url,omitempty"`
	Reason             string                   `json:"reason,omitempty"`
	CanTryWayback      bool                     `json:"can_try_wayback,omitempty"`
	AttachedSource     *store.RecipeSourceInput `json:"attached_source,omitempty"`

	// Trace/eval metadata populated during Import (excluded from /api/import wire JSON via MarshalJSON).
	FinalURL     string `json:"-"`
	CanonicalURL string `json:"-"`
	ViaWayback   bool   `json:"-"`
	WaybackURL   string `json:"-"`
	HTTPStatus   int    `json:"-"`
	HasJSONLD    bool   `json:"-"`
	InputText    string `json:"-"`
	Model        string `json:"-"`
	InputTokens  int64  `json:"-"`
	OutputTokens int64  `json:"-"`
	FinishReason string `json:"-"`
	LatencyMs    int64  `json:"-"`
}

// MarshalJSON serializes only the fields belonging to the active Status variant
// while keeping full struct unmarshaling ergonomics for callers and tests.
func (r Response) MarshalJSON() ([]byte, error) {
	switch r.Status {
	case "duplicate":
		return json.Marshal(struct {
			Status         string                 `json:"status"`
			ExistingRecipe *store.DuplicateRecipe `json:"existing_recipe"`
		}{
			Status:         r.Status,
			ExistingRecipe: r.ExistingRecipe,
		})
	case "dead":
		return json.Marshal(struct {
			Status        string `json:"status"`
			URL           string `json:"url"`
			Reason        string `json:"reason"`
			CanTryWayback bool   `json:"can_try_wayback"`
		}{
			Status:        r.Status,
			URL:           r.URL,
			Reason:        r.Reason,
			CanTryWayback: r.CanTryWayback,
		})
	case "blocked":
		return json.Marshal(struct {
			Status         string                   `json:"status"`
			URL            string                   `json:"url"`
			Reason         string                   `json:"reason"`
			AttachedSource *store.RecipeSourceInput `json:"attached_source"`
		}{
			Status:         r.Status,
			URL:            r.URL,
			Reason:         r.Reason,
			AttachedSource: r.AttachedSource,
		})
	case "not_recipe":
		return json.Marshal(struct {
			Status         string                   `json:"status"`
			URL            string                   `json:"url,omitempty"`
			Reason         string                   `json:"reason"`
			AttachedSource *store.RecipeSourceInput `json:"attached_source,omitempty"`
		}{
			Status:         r.Status,
			URL:            r.URL,
			Reason:         r.Reason,
			AttachedSource: r.AttachedSource,
		})
	default:
		status := r.Status
		if status == "" {
			status = "ok"
		}
		return json.Marshal(struct {
			Status             string                 `json:"status"`
			Draft              Draft                  `json:"draft"`
			RawSource          string                 `json:"raw_source"`
			RetriedSmarterPass bool                   `json:"retried_smarter_pass"`
			PossibleDuplicate  *store.DuplicateRecipe `json:"possible_duplicate"`
		}{
			Status:             status,
			Draft:              r.Draft,
			RawSource:          r.RawSource,
			RetriedSmarterPass: r.RetriedSmarterPass,
			PossibleDuplicate:  r.PossibleDuplicate,
		})
	}
}

// Importer coordinates SSRF-safe URL fetching, HTML/JSON-LD parsing,
// duplicate checks, Wayback Machine recovery, and two-tier AI extraction
// (gpt-5.4-nano with automatic fallback to gpt-5.4-mini).
type Importer struct {
	httpClient     *http.Client
	extractor      ModelExtractor
	duplicates     DuplicateFinder
	waybackBaseURL string
	fastModel      string
	smartModel     string
}

// ImporterOptions configures an Importer instance.
type ImporterOptions struct {
	HTTPClient     *http.Client
	Extractor      ModelExtractor
	Duplicates     DuplicateFinder
	WaybackBaseURL string
	FastModel      string
	SmartModel     string
}

// New constructs an Importer with the given SSRF-safe HTTP client and ModelExtractor.
func New(opts ImporterOptions) *Importer {
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = NewSafeHTTPClient(nil)
	}
	fastModel := strings.TrimSpace(opts.FastModel)
	if fastModel == "" {
		fastModel = DefaultFastModel
	}
	smartModel := strings.TrimSpace(opts.SmartModel)
	if smartModel == "" {
		smartModel = DefaultSmartModel
	}
	extractor := opts.Extractor
	if extractor == nil {
		extractor = NewDevExtractor()
	}
	waybackBase := strings.TrimRight(strings.TrimSpace(opts.WaybackBaseURL), "/")
	if waybackBase == "" {
		waybackBase = DefaultWaybackBaseURL
	}
	return &Importer{
		httpClient:     httpClient,
		extractor:      extractor,
		duplicates:     opts.Duplicates,
		waybackBaseURL: waybackBase,
		fastModel:      fastModel,
		smartModel:     smartModel,
	}
}

// HTTPClient returns the SSRF-safe HTTP client configured on the Importer.
func (imp *Importer) HTTPClient() *http.Client {
	return imp.httpClient
}

// SetDuplicates configures the DuplicateFinder if none was set at construction time.
func (imp *Importer) SetDuplicates(d DuplicateFinder) {
	if imp.duplicates == nil {
		imp.duplicates = d
	}
}

// Import processes a URL or pasted text into one of 5 discriminated domain outcomes:
//   - "ok": structured recipe Draft ready for user review (with optional PossibleDuplicate warning)
//   - "duplicate": Stage 1 pre-fetch canonical URL match (zero HTTP fetch, zero AI cost)
//   - "dead": 404/410/5xx/network error or soft-dead redirect to homepage/hub/search/closed site
//   - "blocked": 401/402/403/202/429 WAF/paywall/JS challenge with pre-attached Source for paste fallback
//   - "not_recipe": AI or parser determined the content is not a recipe
func (imp *Importer) Import(ctx context.Context, req Request) (Response, error) {
	rawURL := strings.TrimSpace(req.URL)
	rawText := strings.TrimSpace(req.Text)
	if rawURL == "" && rawText == "" {
		return Response{}, ErrEmptyImportInput
	}

	var (
		extInput          ExtractionInput
		rawSource         string
		candidateImageURL string
		finalURL          string
		canonicalURL      string
		waybackURL        string
		viaWayback        bool
		httpStatus        int
		hasJSONLD         bool
	)

	if rawURL != "" {
		u, err := url.Parse(rawURL)
		if err != nil {
			return Response{}, fmt.Errorf("%w: %v", ErrInvalidURL, err)
		}
		if err := validateHTTPURL(u); err != nil {
			return Response{}, err
		}
		reqCanonical := CanonicalizeURL(rawURL)

		// Stage 1 pre-fetch duplicate check (unless ignore_duplicate, try_wayback, or retry_smarter is set).
		if !req.IgnoreDuplicate && !req.TryWayback && !req.RetrySmarter && imp.duplicates != nil && reqCanonical != "" {
			dup, err := imp.duplicates.FindRecipeByCanonicalURL(ctx, reqCanonical)
			if err != nil {
				return Response{}, fmt.Errorf("check canonical url duplicate for %q: %w", reqCanonical, err)
			}
			if dup != nil {
				return Response{
					Status:         "duplicate",
					ExistingRecipe: dup,
					FinalURL:       rawURL,
					CanonicalURL:   reqCanonical,
				}, nil
			}
		}

		if req.TryWayback {
			snapURL, err := LookupWaybackSnapshot(ctx, imp.httpClient, imp.waybackBaseURL, rawURL)
			if err != nil {
				if errors.Is(err, ErrBlockedAddress) || errors.Is(err, ErrInvalidURL) {
					return Response{}, err
				}
				return Response{
					Status:        "dead",
					URL:           rawURL,
					Reason:        "No archived snapshot was found on the Wayback Machine for this URL.",
					CanTryWayback: false,
					FinalURL:      rawURL,
					CanonicalURL:  reqCanonical,
				}, nil
			}
			fetched, err := FetchPage(ctx, imp.httpClient, snapURL)
			if err != nil {
				if errors.Is(err, ErrBlockedAddress) || errors.Is(err, ErrInvalidURL) || errors.Is(err, ErrBodyTooLarge) {
					return Response{}, err
				}
				var statusErr *HTTPStatusError
				if errors.As(err, &statusErr) {
					httpStatus = statusErr.StatusCode
				}
				return Response{
					Status:        "dead",
					URL:           rawURL,
					Reason:        "Found a Wayback Machine snapshot, but fetching the archived page failed.",
					CanTryWayback: false,
					FinalURL:      rawURL,
					CanonicalURL:  reqCanonical,
					ViaWayback:    true,
					WaybackURL:    snapURL,
					HTTPStatus:    httpStatus,
				}, nil
			}
			finalURL = rawURL
			canonicalURL = reqCanonical
			waybackURL = snapURL
			viaWayback = true
			httpStatus = fetched.StatusCode
			parsed, err := ParseHTML(bytes.NewReader(fetched.Body), fetched.FinalURL)
			if err != nil {
				return Response{}, fmt.Errorf("%w: failed to parse Wayback HTML: %v", ErrFetchFailed, err)
			}
			hasJSONLD = strings.TrimSpace(parsed.JSONLD) != ""
			candidateImageURL = parsed.CandidateImageURL
			extInput = ExtractionInput{
				SourceURL:    rawURL,
				PageTitle:    parsed.Title,
				JSONLD:       parsed.JSONLD,
				ReadableText: parsed.ReadableText,
			}
			rawSource = buildRawSourceDisplay(snapURL, parsed)
		} else {
			fetched, err := FetchPage(ctx, imp.httpClient, rawURL)
			if err != nil {
				if errors.Is(err, ErrBlockedAddress) || errors.Is(err, ErrInvalidURL) || errors.Is(err, ErrBodyTooLarge) {
					return Response{}, err
				}
				var statusErr *HTTPStatusError
				if errors.As(err, &statusErr) {
					httpStatus = statusErr.StatusCode
					if isBlockedHTTPStatus(statusErr.StatusCode) {
						attached := buildSingleURLSource(rawURL, reqCanonical, "")
						return Response{
							Status:         "blocked",
							URL:            rawURL,
							Reason:         blockedReasonForStatus(statusErr.StatusCode),
							AttachedSource: &attached,
							FinalURL:       rawURL,
							CanonicalURL:   reqCanonical,
							HTTPStatus:     httpStatus,
						}, nil
					}
				}
				return Response{
					Status:        "dead",
					URL:           rawURL,
					Reason:        deadReasonForError(err),
					CanTryWayback: true,
					FinalURL:      rawURL,
					CanonicalURL:  reqCanonical,
					HTTPStatus:    httpStatus,
				}, nil
			}

			finalURL = fetched.FinalURL
			canonicalURL = fetched.CanonicalURL
			httpStatus = fetched.StatusCode

			// If the URL redirected to a different canonical URL, check Stage 1 duplicates before AI extraction.
			if !req.IgnoreDuplicate && !req.RetrySmarter && imp.duplicates != nil && canonicalURL != "" && canonicalURL != reqCanonical {
				dup, err := imp.duplicates.FindRecipeByCanonicalURL(ctx, canonicalURL)
				if err != nil {
					return Response{}, fmt.Errorf("check redirected canonical url duplicate for %q: %w", canonicalURL, err)
				}
				if dup != nil {
					return Response{
						Status:         "duplicate",
						ExistingRecipe: dup,
						FinalURL:       finalURL,
						CanonicalURL:   canonicalURL,
						HTTPStatus:     httpStatus,
					}, nil
				}
			}

			parsed, err := ParseHTML(bytes.NewReader(fetched.Body), fetched.FinalURL)
			if err != nil {
				return Response{}, fmt.Errorf("%w: failed to parse HTML: %v", ErrFetchFailed, err)
			}
			hasJSONLD = strings.TrimSpace(parsed.JSONLD) != ""

			// Detect HTTP 200 JS/WAF bot-challenge pages.
			if parsed.JSONLD == "" && isBlockedChallengePage(parsed.Title, parsed.ReadableText, string(fetched.Body)) {
				attached := buildSingleURLSource(rawURL, reqCanonical, "")
				return Response{
					Status:         "blocked",
					URL:            rawURL,
					Reason:         "This site presented a JavaScript or bot-protection challenge that blocked automated reading.",
					AttachedSource: &attached,
					FinalURL:       finalURL,
					CanonicalURL:   canonicalURL,
					HTTPStatus:     httpStatus,
					HasJSONLD:      hasJSONLD,
				}, nil
			}

			// Detect HTTP 200 soft-dead redirects and closed storefronts.
			if softDeadReason, isDead := detectSoftDeadPage(fetched.RequestedURL, fetched.FinalURL, parsed); isDead {
				return Response{
					Status:        "dead",
					URL:           rawURL,
					Reason:        softDeadReason,
					CanTryWayback: true,
					FinalURL:      finalURL,
					CanonicalURL:  canonicalURL,
					HTTPStatus:    httpStatus,
					HasJSONLD:     hasJSONLD,
				}, nil
			}

			candidateImageURL = parsed.CandidateImageURL
			extInput = ExtractionInput{
				SourceURL:    fetched.FinalURL,
				PageTitle:    parsed.Title,
				JSONLD:       parsed.JSONLD,
				ReadableText: parsed.ReadableText,
			}
			rawSource = buildRawSourceDisplay(fetched.FinalURL, parsed)
		}
	} else {
		extInput = ExtractionInput{
			RawText: rawText,
		}
		rawSource = rawText
	}

	frozenInputText := BuildExtractionInputText(extInput)

	var (
		extracted      ExtractionResult
		retriedSmarter bool
		err            error
		totalInTokens  int64
		totalOutTokens int64
		totalLatencyMs int64
		usedModel      string
		finishReason   string
	)

	runExtractPass := func(targetModel string) (ExtractionResult, error) {
		callStart := time.Now()
		res, callErr := imp.extractor.ExtractWithModel(ctx, targetModel, extInput)
		elapsedMs := time.Since(callStart).Milliseconds()

		var nrErr *NotRecipeError
		if errors.As(callErr, &nrErr) {
			if res.Model == "" && nrErr.Model != "" {
				res.Model = nrErr.Model
			}
			if res.InputTokens == 0 && nrErr.InputTokens > 0 {
				res.InputTokens = nrErr.InputTokens
			}
			if res.OutputTokens == 0 && nrErr.OutputTokens > 0 {
				res.OutputTokens = nrErr.OutputTokens
			}
			if res.FinishReason == "" && nrErr.FinishReason != "" {
				res.FinishReason = nrErr.FinishReason
			}
			if res.LatencyMs == 0 && nrErr.LatencyMs > 0 {
				res.LatencyMs = nrErr.LatencyMs
			}
			if res.InputText == "" && nrErr.InputText != "" {
				res.InputText = nrErr.InputText
			}
		}

		if strings.TrimSpace(res.Model) != "" {
			usedModel = strings.TrimSpace(res.Model)
		} else {
			usedModel = targetModel
		}
		totalInTokens += res.InputTokens
		totalOutTokens += res.OutputTokens
		if res.LatencyMs > 0 {
			totalLatencyMs += res.LatencyMs
		} else {
			totalLatencyMs += elapsedMs
		}
		if strings.TrimSpace(res.FinishReason) != "" {
			finishReason = strings.TrimSpace(res.FinishReason)
		}
		if strings.TrimSpace(res.InputText) != "" {
			frozenInputText = res.InputText
		}
		if callErr == nil {
			callErr = res.Validate()
		}
		return res, callErr
	}

	if req.RetrySmarter {
		retriedSmarter = true
		extracted, err = runExtractPass(imp.smartModel)
	} else {
		extracted, err = runExtractPass(imp.fastModel)
		var notRecipeErr *NotRecipeError
		if err != nil && !errors.As(err, &notRecipeErr) {
			// Automatic retry once with gpt-5.4-mini on schema failure, error, or empty ingredients/steps.
			retriedSmarter = true
			extracted, err = runExtractPass(imp.smartModel)
		}
	}

	if err != nil {
		if errors.Is(err, ErrNoRecipeFound) {
			var attached *store.RecipeSourceInput
			if rawURL != "" {
				src := buildSingleURLSource(rawURL, CanonicalizeURL(rawURL), "")
				attached = &src
			} else if req.AttachedSource != nil && strings.TrimSpace(req.AttachedSource.URL) != "" {
				src := normalizeAttachedSource(*req.AttachedSource)
				attached = &src
			}
			return Response{
				Status:         "not_recipe",
				URL:            rawURL,
				Reason:         notRecipeReason(err, extInput.PageTitle),
				AttachedSource: attached,
				FinalURL:       finalURL,
				CanonicalURL:   canonicalURL,
				ViaWayback:     viaWayback,
				WaybackURL:     waybackURL,
				HTTPStatus:     httpStatus,
				HasJSONLD:      hasJSONLD,
				InputText:      frozenInputText,
				Model:          usedModel,
				InputTokens:    totalInTokens,
				OutputTokens:   totalOutTokens,
				FinishReason:   finishReason,
				LatencyMs:      totalLatencyMs,
			}, nil
		}
		return Response{
			FinalURL:     finalURL,
			CanonicalURL: canonicalURL,
			ViaWayback:   viaWayback,
			WaybackURL:   waybackURL,
			HTTPStatus:   httpStatus,
			HasJSONLD:    hasJSONLD,
			InputText:    frozenInputText,
			Model:        usedModel,
			InputTokens:  totalInTokens,
			OutputTokens: totalOutTokens,
			FinishReason: finishReason,
			LatencyMs:    totalLatencyMs,
		}, err
	}

	if extracted.Servings <= 0 {
		extracted.Servings = 4
	}
	if strings.TrimSpace(extracted.ServingsUnit) == "" {
		extracted.ServingsUnit = "servings"
	}
	if extracted.Ingredients == nil {
		extracted.Ingredients = []store.Ingredient{}
	}
	if extracted.Steps == nil {
		extracted.Steps = []store.Step{}
	}
	extracted.Tags = filterStarterTags(extracted.Tags)

	sources := buildDraftSourcesWithExtras(finalURL, canonicalURL, waybackURL, extracted.SourceLabel, req.AttachedSource)

	// Stage 2 post-extract duplicate check by normalized title against non-retired recipes.
	var possibleDuplicate *store.DuplicateRecipe
	if imp.duplicates != nil && strings.TrimSpace(extracted.Title) != "" {
		dup, dupErr := imp.duplicates.FindRecipeByNormalizedTitle(ctx, extracted.Title)
		if dupErr != nil {
			return Response{}, fmt.Errorf("check normalized title duplicate for %q: %w", extracted.Title, dupErr)
		}
		possibleDuplicate = dup
	}

	return Response{
		Status: "ok",
		Draft: Draft{
			Title:             extracted.Title,
			Description:       extracted.Description,
			Servings:          extracted.Servings,
			ServingsUnit:      extracted.ServingsUnit,
			PrepTimeMin:       extracted.PrepTimeMin,
			CookTimeMin:       extracted.CookTimeMin,
			Ingredients:       extracted.Ingredients,
			Steps:             extracted.Steps,
			Notes:             extracted.Notes,
			Tags:              extracted.Tags,
			Sources:           sources,
			CandidateImageURL: candidateImageURL,
		},
		RawSource:          rawSource,
		RetriedSmarterPass: retriedSmarter,
		PossibleDuplicate:  possibleDuplicate,
		FinalURL:           finalURL,
		CanonicalURL:       canonicalURL,
		ViaWayback:         viaWayback,
		WaybackURL:         waybackURL,
		HTTPStatus:         httpStatus,
		HasJSONLD:          hasJSONLD,
		InputText:          frozenInputText,
		Model:              usedModel,
		InputTokens:        totalInTokens,
		OutputTokens:       totalOutTokens,
		FinishReason:       finishReason,
		LatencyMs:          totalLatencyMs,
	}, nil
}

func isBlockedHTTPStatus(code int) bool {
	switch code {
	case http.StatusUnauthorized,
		http.StatusPaymentRequired,
		http.StatusForbidden,
		http.StatusAccepted,
		http.StatusTooManyRequests,
		http.StatusUnavailableForLegalReasons:
		return true
	default:
		return false
	}
}

func blockedReasonForStatus(code int) string {
	switch code {
	case http.StatusPaymentRequired:
		return "This page is behind a paywall (HTTP 402). Copy and paste the recipe text below and we'll keep the source link attached."
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("This site blocked automated reading (HTTP %d). Copy and paste the recipe text below and we'll keep the source link attached.", code)
	case http.StatusAccepted:
		return "This site requires an interactive browser challenge (HTTP 202 WAF). Copy and paste the recipe text below and we'll keep the source link attached."
	case http.StatusTooManyRequests:
		return "This site rate-limited automated requests (HTTP 429). Copy and paste the recipe text below and we'll keep the source link attached."
	default:
		return fmt.Sprintf("This site restricted automated access (HTTP %d). Copy and paste the recipe text below and we'll keep the source link attached.", code)
	}
}

func deadReasonForError(err error) string {
	var statusErr *HTTPStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.StatusCode {
		case http.StatusNotFound:
			return "That recipe link returned 404 Not Found — the page may have moved or been deleted."
		case http.StatusGone:
			return "That recipe link returned 410 Gone — the page has been permanently removed."
		default:
			return fmt.Sprintf("That recipe site returned an error (HTTP %d).", statusErr.StatusCode)
		}
	}
	return "Could not reach that recipe link (the domain may be offline or timed out)."
}

func isBlockedChallengePage(title, readableText, rawHTML string) bool {
	lowerTitle := strings.ToLower(strings.TrimSpace(title))
	lowerText := strings.ToLower(strings.TrimSpace(readableText))
	lowerHTML := strings.ToLower(rawHTML)

	challengeTitles := []string{
		"just a moment...",
		"attention required!",
		"access denied",
		"pardon our interruption",
		"robot or human?",
		"security check",
	}
	for _, ct := range challengeTitles {
		if strings.Contains(lowerTitle, ct) {
			return true
		}
	}
	if len(lowerText) < 400 {
		challengePhrases := []string{
			"please enable javascript and cookies to continue",
			"verify you are human",
			"checking if the site connection is secure",
			"cf-browser-verification",
			"cf-chl-bypass",
		}
		for _, cp := range challengePhrases {
			if strings.Contains(lowerText, cp) || strings.Contains(lowerHTML, cp) {
				return true
			}
		}
	}
	return false
}

func detectSoftDeadPage(requestedURL, finalURL string, parsed ParsedHTML) (string, bool) {
	if strings.TrimSpace(parsed.JSONLD) != "" {
		return "", false
	}

	lowerTitle := strings.ToLower(strings.TrimSpace(parsed.Title))
	lowerText := strings.ToLower(strings.TrimSpace(parsed.ReadableText))

	closedIndicators := []string{
		"this website is closed",
		"website is closed",
		"this site is closed",
		"this store is closed",
		"domain is for sale",
		"this domain is parked",
		"page not found",
		"404 not found",
		"error 404",
		"sorry, we couldn't find that page",
	}
	for _, indicator := range closedIndicators {
		if strings.Contains(lowerTitle, indicator) || (len(lowerText) < 600 && strings.Contains(lowerText, indicator)) {
			return "That recipe page is no longer available (the site appears closed or returned a not-found page).", true
		}
	}

	reqU, err1 := url.Parse(strings.TrimSpace(requestedURL))
	finU, err2 := url.Parse(strings.TrimSpace(finalURL))
	if err1 != nil || err2 != nil {
		return "", false
	}

	if CanonicalizeURL(requestedURL) == CanonicalizeURL(finalURL) {
		return "", false
	}

	reqPath := strings.Trim(reqU.Path, "/")
	finPath := strings.Trim(finU.Path, "/")
	if reqPath == "" {
		return "", false
	}

	lowerFinPath := strings.ToLower(finPath)

	// 1. Redirect from a specific path to the site homepage/root.
	if lowerFinPath == "" || lowerFinPath == "home" || lowerFinPath == "index.html" || lowerFinPath == "index.php" {
		return "That recipe link redirected to the site's homepage — the original recipe appears to have been removed.", true
	}

	// 2. Redirect to a search page when the requested URL was not a search page.
	finQuery := finU.Query()
	reqQuery := reqU.Query()
	isSearchRedirect := lowerFinPath == "search" ||
		strings.HasSuffix(lowerFinPath, "/search") ||
		(finQuery.Get("q") != "" && reqQuery.Get("q") == "") ||
		(finQuery.Get("s") != "" && reqQuery.Get("s") == "") ||
		(finQuery.Get("search") != "" && reqQuery.Get("search") == "") ||
		(finQuery.Get("keyword") != "" && reqQuery.Get("keyword") == "")
	if isSearchRedirect {
		return "That recipe link redirected to a site search page — the original recipe appears to have been removed.", true
	}

	// 3. Redirect to a generic recipe hub/category index with no Recipe JSON-LD.
	genericHubPaths := map[string]bool{
		"recipes":        true,
		"recipe":         true,
		"recipe-book":    true,
		"eatwell":        true,
		"food":           true,
		"food-and-drink": true,
		"life/food":      true,
		"food/recipes":   true,
		"blog":           true,
		"articles":       true,
		"category":       true,
		"categories":     true,
		"collections":    true,
		"archive":        true,
		"archives":       true,
	}
	reqSegments := countNonEmptySegments(reqPath)
	finSegments := countNonEmptySegments(finPath)
	lastFinSegment := lowerFinPath
	if idx := strings.LastIndex(lowerFinPath, "/"); idx >= 0 {
		lastFinSegment = lowerFinPath[idx+1:]
	}

	lowerReqPath := strings.ToLower(reqPath)
	isPrefixHubTruncation := finSegments == 1 &&
		reqSegments >= 2 &&
		strings.HasPrefix(lowerReqPath, lowerFinPath+"/")

	if genericHubPaths[lowerFinPath] ||
		strings.HasSuffix(lastFinSegment, "-recipes") ||
		isPrefixHubTruncation {
		return "That recipe link redirected to a general category page instead of a specific recipe.", true
	}

	return "", false
}

func countNonEmptySegments(path string) int {
	count := 0
	for _, seg := range strings.Split(path, "/") {
		if strings.TrimSpace(seg) != "" {
			count++
		}
	}
	return count
}

func notRecipeReason(err error, pageTitle string) string {
	var nrErr *NotRecipeError
	if errors.As(err, &nrErr) && strings.TrimSpace(nrErr.Reason) != "" {
		return strings.TrimSpace(nrErr.Reason)
	}
	if title := strings.TrimSpace(pageTitle); title != "" {
		return fmt.Sprintf("This page (%q) looks like an article or general page rather than a recipe with ingredients and instructions.", title)
	}
	return "We couldn't find a structured recipe with ingredients and instructions in what you provided."
}

func buildSingleURLSource(rawURL, canonicalURL, sourceLabel string) store.RecipeSourceInput {
	label := strings.TrimSpace(sourceLabel)
	if label == "" {
		label = hostLabel(rawURL)
	}
	if label == "" {
		label = "Web Import"
	}
	if strings.TrimSpace(canonicalURL) == "" {
		canonicalURL = CanonicalizeURL(rawURL)
	}
	return store.RecipeSourceInput{
		Kind:         "url",
		Label:        label,
		URL:          strings.TrimSpace(rawURL),
		CanonicalURL: canonicalURL,
	}
}

func normalizeAttachedSource(src store.RecipeSourceInput) store.RecipeSourceInput {
	src.URL = strings.TrimSpace(src.URL)
	if strings.TrimSpace(src.Kind) == "" {
		src.Kind = "url"
	}
	if strings.TrimSpace(src.Label) == "" {
		src.Label = hostLabel(src.URL)
		if src.Label == "" {
			src.Label = "Web Import"
		}
	}
	if strings.TrimSpace(src.CanonicalURL) == "" && src.URL != "" {
		src.CanonicalURL = CanonicalizeURL(src.URL)
	}
	return src
}

func buildDraftSourcesWithExtras(finalURL, canonicalURL, waybackURL, sourceLabel string, attached *store.RecipeSourceInput) []store.RecipeSourceInput {
	sources := buildDraftSources(finalURL, canonicalURL, sourceLabel)
	if strings.TrimSpace(waybackURL) != "" {
		sources = append(sources, store.RecipeSourceInput{
			Kind:         "wayback",
			Label:        "Wayback Machine",
			URL:          strings.TrimSpace(waybackURL),
			CanonicalURL: CanonicalizeURL(waybackURL),
		})
		return sources
	}
	if finalURL == "" && attached != nil && strings.TrimSpace(attached.URL) != "" {
		return []store.RecipeSourceInput{normalizeAttachedSource(*attached)}
	}
	return sources
}

func buildRawSourceDisplay(sourceURL string, parsed ParsedHTML) string {
	var parts []string
	if sourceURL != "" {
		parts = append(parts, "URL: "+sourceURL)
	}
	if parsed.JSONLD != "" {
		parts = append(parts, "--- Extracted schema.org/Recipe JSON-LD ---\n"+parsed.JSONLD)
	}
	if parsed.ReadableText != "" {
		parts = append(parts, "--- Cleaned Page Text ---\n"+parsed.ReadableText)
	}
	return strings.Join(parts, "\n\n")
}

func buildDraftSources(finalURL, canonicalURL, sourceLabel string) []store.RecipeSourceInput {
	label := strings.TrimSpace(sourceLabel)
	if finalURL != "" {
		if label == "" {
			if u, err := url.Parse(finalURL); err == nil && u.Hostname() != "" {
				label = strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
			} else {
				label = "Web Import"
			}
		}
		if strings.TrimSpace(canonicalURL) == "" {
			canonicalURL = CanonicalizeURL(finalURL)
		}
		return []store.RecipeSourceInput{
			{
				Kind:         "url",
				Label:        label,
				URL:          finalURL,
				CanonicalURL: canonicalURL,
			},
		}
	}
	if label != "" {
		return []store.RecipeSourceInput{
			{
				Kind:  "person",
				Label: label,
				URL:   "",
			},
		}
	}
	return []store.RecipeSourceInput{}
}

// DevExtractor is a deterministic local extractor used in APP_ENV=dev when
// AZURE_OPENAI_ENDPOINT is not configured (such as local dev and CI E2E runs).
// It parses JSON-LD and pasted plain-text recipes, normalizes US units/terms to
// NZ/UK metric equivalents while preserving original_text, and assigns starter tags.
type DevExtractor struct{}

// NewDevExtractor returns a deterministic local ModelExtractor.
func NewDevExtractor() *DevExtractor {
	return &DevExtractor{}
}

// ExtractRecipe deterministically extracts a recipe using the default fast model name.
func (d *DevExtractor) ExtractRecipe(ctx context.Context, input ExtractionInput) (ExtractionResult, error) {
	return d.ExtractWithModel(ctx, DefaultFastModel, input)
}

// ExtractWithModel deterministically extracts a recipe from JSON-LD or pasted/readable text.
func (d *DevExtractor) ExtractWithModel(_ context.Context, model string, input ExtractionInput) (ExtractionResult, error) {
	start := time.Now()
	if strings.TrimSpace(model) == "" {
		model = "dev-deterministic"
	}
	frozenInput := BuildExtractionInputText(input)
	hasJSONLD := strings.TrimSpace(input.JSONLD) != ""

	if hasJSONLD {
		if res, err := extractFromJSONLD(input.JSONLD, input.SourceURL); err == nil {
			res.Model = model
			res.FinishReason = "stop"
			res.LatencyMs = time.Since(start).Milliseconds()
			res.HasJSONLD = true
			res.InputText = frozenInput
			return res, nil
		}
	}
	text := strings.TrimSpace(input.RawText)
	if text == "" {
		text = strings.TrimSpace(input.ReadableText)
	}
	if text == "" {
		return ExtractionResult{
			Model:        model,
			FinishReason: "stop",
			LatencyMs:    time.Since(start).Milliseconds(),
			HasJSONLD:    hasJSONLD,
			InputText:    frozenInput,
		}, ErrNoRecipeFound
	}
	res, err := extractFromPlainText(text, input.PageTitle, input.SourceURL)
	res.Model = model
	res.FinishReason = "stop"
	res.LatencyMs = time.Since(start).Milliseconds()
	res.HasJSONLD = hasJSONLD
	res.InputText = frozenInput
	return res, err
}

func extractFromJSONLD(rawJSONLD, sourceURL string) (ExtractionResult, error) {
	var node map[string]any
	if err := json.Unmarshal([]byte(rawJSONLD), &node); err != nil {
		var list []map[string]any
		if err2 := json.Unmarshal([]byte(rawJSONLD), &list); err2 != nil || len(list) == 0 {
			return ExtractionResult{}, err
		}
		node = list[0]
	}

	title, _ := node["name"].(string)
	desc, _ := node["description"].(string)

	servings := 4.0
	servingsUnit := "servings"
	if y, ok := node["recipeYield"]; ok {
		s, u := parseYield(y)
		if s > 0 {
			servings = s
		}
		if u != "" {
			servingsUnit = u
		}
	}

	prepMin := parseISODurationMinutes(node["prepTime"])
	cookMin := parseISODurationMinutes(node["cookTime"])

	var ingredients []store.Ingredient
	if rawIngs, ok := node["recipeIngredient"].([]any); ok {
		for _, item := range rawIngs {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				ingredients = append(ingredients, parseAndNormalizeIngredientLine(s, ""))
			}
		}
	}

	steps := parseJSONLDInstructions(node["recipeInstructions"])

	normTitle, _ := normalizeCulinaryTerms(strings.TrimSpace(title))
	normDesc, _ := normalizeCulinaryTerms(strings.TrimSpace(desc))

	res := ExtractionResult{
		Title:        normTitle,
		Description:  normDesc,
		Servings:     servings,
		ServingsUnit: servingsUnit,
		PrepTimeMin:  prepMin,
		CookTimeMin:  cookMin,
		Ingredients:  ingredients,
		Steps:        steps,
		Tags:         inferStarterTags(normTitle + " " + normDesc + " " + rawJSONLD),
		SourceLabel:  hostLabel(sourceURL),
	}
	if err := res.Validate(); err != nil {
		return ExtractionResult{}, err
	}
	return res, nil
}

func parseJSONLDInstructions(v any) []store.Step {
	var steps []store.Step
	var visit func(any, string)
	visit = func(cur any, section string) {
		switch val := cur.(type) {
		case string:
			for _, line := range strings.Split(val, "\n") {
				line = strings.TrimSpace(line)
				if line != "" {
					steps = append(steps, store.Step{Section: section, Text: convertOvenTemperaturesInText(line)})
				}
			}
		case []any:
			for _, item := range val {
				visit(item, section)
			}
		case map[string]any:
			typ, _ := val["@type"].(string)
			if strings.EqualFold(typ, "HowToSection") {
				secName, _ := val["name"].(string)
				visit(val["itemListElement"], strings.TrimSpace(secName))
				return
			}
			if txt, ok := val["text"].(string); ok && strings.TrimSpace(txt) != "" {
				steps = append(steps, store.Step{Section: section, Text: convertOvenTemperaturesInText(strings.TrimSpace(txt))})
			} else if name, ok := val["name"].(string); ok && strings.TrimSpace(name) != "" {
				steps = append(steps, store.Step{Section: section, Text: convertOvenTemperaturesInText(strings.TrimSpace(name))})
			}
		}
	}
	visit(v, "")
	return steps
}

func extractFromPlainText(text, fallbackTitle, sourceURL string) (ExtractionResult, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var nonEmpty []string
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if trimmed != "" {
			nonEmpty = append(nonEmpty, trimmed)
		}
	}
	if len(nonEmpty) < 2 {
		return ExtractionResult{}, ErrNoRecipeFound
	}

	title := strings.TrimSpace(strings.TrimLeft(nonEmpty[0], "# "))
	if title == "" {
		title = strings.TrimSpace(fallbackTitle)
	}

	var (
		description  string
		servings     = 4.0
		servingsUnit = "servings"
		prepMin      *int
		cookMin      *int
		ingredients  []store.Ingredient
		steps        []store.Step
		notesLines   []string
		mode         string // "", "ingredients", "steps", "notes"
		currentGroup string
	)

	for _, rawLine := range nonEmpty[1:] {
		lower := strings.ToLower(strings.TrimSuffix(strings.TrimLeft(rawLine, "#* "), ":"))
		switch {
		case lower == "ingredients" || lower == "ingredient":
			mode = "ingredients"
			continue
		case lower == "instructions" || lower == "steps" || lower == "method" || lower == "directions" || lower == "preparation":
			mode = "steps"
			continue
		case lower == "notes" || lower == "note" || lower == "chef's notes" || lower == "tips":
			mode = "notes"
			continue
		}

		if strings.HasPrefix(lower, "servings:") || strings.HasPrefix(lower, "serves:") || strings.HasPrefix(lower, "yield:") {
			parts := strings.SplitN(rawLine, ":", 2)
			if len(parts) == 2 {
				s, u := parseYield(strings.TrimSpace(parts[1]))
				if s > 0 {
					servings = s
				}
				if u != "" {
					servingsUnit = u
				}
			}
			continue
		}
		if strings.HasPrefix(lower, "prep time:") || strings.HasPrefix(lower, "prep:") {
			parts := strings.SplitN(rawLine, ":", 2)
			if len(parts) == 2 {
				if m := parseHumanMinutes(parts[1]); m != nil {
					prepMin = m
				}
			}
			continue
		}
		if strings.HasPrefix(lower, "cook time:") || strings.HasPrefix(lower, "cook:") {
			parts := strings.SplitN(rawLine, ":", 2)
			if len(parts) == 2 {
				if m := parseHumanMinutes(parts[1]); m != nil {
					cookMin = m
				}
			}
			continue
		}

		switch mode {
		case "ingredients":
			if strings.HasSuffix(rawLine, ":") && !looksLikeIngredientLine(rawLine) {
				currentGroup = strings.TrimSuffix(strings.TrimLeft(rawLine, "#* "), ":")
				continue
			}
			ingredients = append(ingredients, parseAndNormalizeIngredientLine(rawLine, currentGroup))
		case "steps":
			cleanedStep := stripLeadingStepNumber(rawLine)
			if cleanedStep != "" {
				steps = append(steps, store.Step{Text: convertOvenTemperaturesInText(cleanedStep)})
			}
		case "notes":
			notesLines = append(notesLines, rawLine)
		default:
			if looksLikeIngredientLine(rawLine) {
				ingredients = append(ingredients, parseAndNormalizeIngredientLine(rawLine, currentGroup))
			} else if looksLikeStepLine(rawLine) || len(ingredients) > 0 {
				cleanedStep := stripLeadingStepNumber(rawLine)
				if cleanedStep != "" {
					steps = append(steps, store.Step{Text: convertOvenTemperaturesInText(cleanedStep)})
				}
			} else if description == "" {
				description = rawLine
			} else {
				steps = append(steps, store.Step{Text: convertOvenTemperaturesInText(stripLeadingStepNumber(rawLine))})
			}
		}
	}

	normTitle, _ := normalizeCulinaryTerms(title)
	normDesc, _ := normalizeCulinaryTerms(description)
	for i := range steps {
		normStep, _ := normalizeCulinaryTerms(steps[i].Text)
		steps[i].Text = normStep
	}

	res := ExtractionResult{
		Title:        normTitle,
		Description:  normDesc,
		Servings:     servings,
		ServingsUnit: servingsUnit,
		PrepTimeMin:  prepMin,
		CookTimeMin:  cookMin,
		Ingredients:  ingredients,
		Steps:        steps,
		Notes:        strings.Join(notesLines, "\n"),
		Tags:         inferStarterTags(normTitle + "\n" + text),
		SourceLabel:  hostLabel(sourceURL),
	}
	if err := res.Validate(); err != nil {
		return ExtractionResult{}, err
	}
	return res, nil
}

var (
	leadingBulletRe = regexp.MustCompile(`^[-*•]\s+`)
	leadingStepRe   = regexp.MustCompile(`^(?:(?i:step)\s*)?\d+[.)]\s+`)
	ingredientQtyRe = regexp.MustCompile(`^(\d+\s+\d+/\d+|\d+/\d+|\d+(?:\.\d+)?)\s*((?i:fl\.?\s*oz\.?|fluid\s+ounces?|fluid\s+oz\.?|[a-zA-Z]+))?\s+(.+)$`)
	ovenTempFRe     = regexp.MustCompile(`\b(\d{3})\s*(?:°\s*F|degrees\s+Fahrenheit|degrees\s+F|\bF\b)`)
)

func looksLikeIngredientLine(s string) bool {
	trimmed := strings.TrimSpace(s)
	if leadingBulletRe.MatchString(trimmed) {
		return true
	}
	return ingredientQtyRe.MatchString(trimmed)
}

func looksLikeStepLine(s string) bool {
	return leadingStepRe.MatchString(strings.TrimSpace(s))
}

func stripLeadingStepNumber(s string) string {
	s = strings.TrimSpace(s)
	s = leadingStepRe.ReplaceAllString(s, "")
	s = leadingBulletRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

var usToNZTermReplacements = []struct {
	re          *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(?i)\bcilantro\b`), "coriander"},
	{regexp.MustCompile(`(?i)\bscallions?\b`), "spring onions"},
	{regexp.MustCompile(`(?i)\bgreen onions?\b`), "spring onions"},
	{regexp.MustCompile(`(?i)\ball[- ]purpose flour\b`), "plain flour"},
	{regexp.MustCompile(`(?i)\bheavy(?:\s+whipping)?\s+cream\b`), "cream"},
	{regexp.MustCompile(`(?i)\b(?:powdered|confectioners'?)\s+sugar\b`), "icing sugar"},
	{regexp.MustCompile(`(?i)\bbell peppers?\b`), "capsicum"},
	{regexp.MustCompile(`(?i)\bzucchinis?\b`), "courgette"},
	{regexp.MustCompile(`(?i)\beggplants?\b`), "aubergine"},
	{regexp.MustCompile(`(?i)\barugula\b`), "rocket"},
	{regexp.MustCompile(`(?i)\bcornstarch\b`), "cornflour"},
	{regexp.MustCompile(`(?i)\bground beef\b`), "beef mince"},
	{regexp.MustCompile(`(?i)\bground pork\b`), "pork mince"},
	{regexp.MustCompile(`(?i)\bground lamb\b`), "lamb mince"},
	{regexp.MustCompile(`(?i)\bbaking soda\b`), "bicarbonate of soda"},
}

func parseAndNormalizeIngredientLine(rawLine, group string) store.Ingredient {
	cleaned := strings.TrimSpace(leadingBulletRe.ReplaceAllString(strings.TrimSpace(rawLine), ""))
	original := cleaned

	var (
		qty  *float64
		unit string
		item = cleaned
		note string
	)

	if parts := strings.SplitN(cleaned, ",", 2); len(parts) == 2 {
		cleaned = strings.TrimSpace(parts[0])
		note = strings.TrimSpace(parts[1])
		item = cleaned
	}

	if m := ingredientQtyRe.FindStringSubmatch(cleaned); len(m) == 4 {
		if parsedQty, ok := parseFractionOrFloat(m[1]); ok {
			qty = &parsedQty
			candidateUnit := strings.TrimSpace(m[2])
			rest := strings.TrimSpace(m[3])
			if isKnownUnit(candidateUnit) {
				unit = normalizeUnitName(candidateUnit)
				item = rest
			} else if candidateUnit != "" {
				item = candidateUnit + " " + rest
			} else {
				item = rest
			}
		}
	}

	converted := false
	normalizedItem, termChanged := normalizeCulinaryTerms(item)
	if termChanged {
		item = normalizedItem
		converted = true
	}

	if qty != nil {
		newQty, newUnit, unitChanged := convertToMetric(*qty, unit, item)
		if unitChanged {
			qty = &newQty
			unit = newUnit
			converted = true
		}
	}

	origText := ""
	if converted {
		origText = original
	}

	return store.Ingredient{
		Group:        group,
		Qty:          qty,
		Unit:         unit,
		Item:         item,
		Note:         note,
		OriginalText: origText,
	}
}

func normalizeCulinaryTerms(s string) (string, bool) {
	changed := false
	out := s
	for _, rule := range usToNZTermReplacements {
		if rule.re.MatchString(out) {
			out = rule.re.ReplaceAllStringFunc(out, func(match string) string {
				if len(match) > 0 && match[0] >= 'A' && match[0] <= 'Z' && len(rule.replacement) > 0 {
					return strings.ToUpper(rule.replacement[:1]) + rule.replacement[1:]
				}
				return rule.replacement
			})
			changed = true
		}
	}
	return out, changed
}

func normalizeRawUnitKey(u string) string {
	s := strings.ToLower(strings.TrimSpace(u))
	s = strings.ReplaceAll(s, ".", "")
	return strings.Join(strings.Fields(s), " ")
}

func isKnownUnit(u string) bool {
	switch normalizeRawUnitKey(u) {
	case "g", "gram", "grams", "kg", "kilogram", "kilograms",
		"ml", "milliliter", "milliliters", "millilitre", "millilitres",
		"l", "liter", "liters", "litre", "litres",
		"tsp", "teaspoon", "teaspoons", "tbsp", "tablespoon", "tablespoons",
		"cup", "cups", "oz", "ounce", "ounces", "lb", "lbs", "pound", "pounds",
		"fl oz", "floz", "fluid oz", "fluid ounce", "fluid ounces",
		"pt", "pint", "pints", "qt", "quart", "quarts",
		"stick", "sticks", "clove", "cloves", "can", "cans", "tin", "tins",
		"bunch", "bunches", "pinch", "slice", "slices", "piece", "pieces":
		return true
	default:
		return false
	}
}

func normalizeUnitName(u string) string {
	switch normalizeRawUnitKey(u) {
	case "g", "gram", "grams":
		return "g"
	case "kg", "kilogram", "kilograms":
		return "kg"
	case "ml", "milliliter", "milliliters", "millilitre", "millilitres":
		return "ml"
	case "l", "liter", "liters", "litre", "litres":
		return "L"
	case "tsp", "teaspoon", "teaspoons":
		return "tsp"
	case "tbsp", "tablespoon", "tablespoons":
		return "tbsp"
	case "cup", "cups":
		return "cup"
	case "oz", "ounce", "ounces":
		return "oz"
	case "fl oz", "floz", "fluid oz", "fluid ounce", "fluid ounces":
		return "fl oz"
	case "lb", "lbs", "pound", "pounds":
		return "lb"
	case "stick", "sticks":
		return "stick"
	case "pt", "pint", "pints":
		return "pint"
	case "qt", "quart", "quarts":
		return "quart"
	default:
		return strings.ToLower(strings.TrimSpace(u))
	}
}

func convertToMetric(qty float64, unit, item string) (float64, string, bool) {
	lowerItem := strings.ToLower(item)
	switch unit {
	case "oz":
		return roundNearest(qty*28.35, 5), "g", true
	case "fl oz":
		return roundNearest(qty*29.5735, 5), "ml", true
	case "lb":
		grams := roundNearest(qty*453.6, 10)
		return grams, "g", true
	case "stick":
		if strings.Contains(lowerItem, "butter") {
			return roundNearest(qty*115, 5), "g", true
		}
		return qty, unit, false
	case "pint":
		return roundNearest(qty*473, 10), "ml", true
	case "quart":
		return roundNearest(qty*946, 10), "ml", true
	case "cup":
		switch {
		case strings.Contains(lowerItem, "flour"):
			return roundNearest(qty*125, 5), "g", true
		case strings.Contains(lowerItem, "icing sugar"):
			return roundNearest(qty*120, 5), "g", true
		case strings.Contains(lowerItem, "sugar"):
			return roundNearest(qty*200, 5), "g", true
		case strings.Contains(lowerItem, "butter"):
			return roundNearest(qty*225, 5), "g", true
		case strings.Contains(lowerItem, "oats"):
			return roundNearest(qty*90, 5), "g", true
		case strings.Contains(lowerItem, "cocoa"):
			return roundNearest(qty*85, 5), "g", true
		case strings.Contains(lowerItem, "rice"):
			return roundNearest(qty*185, 5), "g", true
		default:
			return roundNearest(qty*240, 10), "ml", true
		}
	default:
		return qty, unit, false
	}
}

func roundNearest(val, step float64) float64 {
	if step <= 0 {
		return val
	}
	r := math.Round(val/step) * step
	if r <= 0 && val > 0 {
		return step
	}
	return r
}

func convertOvenTemperaturesInText(s string) string {
	return ovenTempFRe.ReplaceAllStringFunc(s, func(match string) string {
		sub := ovenTempFRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		fVal, err := strconv.Atoi(sub[1])
		if err != nil || fVal < 200 || fVal > 550 {
			return match
		}
		cVal := int(roundNearest((float64(fVal)-32.0)*5.0/9.0, 5))
		return fmt.Sprintf("%d°C (%s)", cVal, strings.TrimSpace(match))
	})
}

func parseFractionOrFloat(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if parts := strings.Fields(s); len(parts) == 2 {
		whole, err := strconv.ParseFloat(parts[0], 64)
		if err != nil {
			return 0, false
		}
		frac, ok := parseSimpleFraction(parts[1])
		if !ok {
			return 0, false
		}
		return whole + frac, true
	}
	if strings.Contains(s, "/") {
		return parseSimpleFraction(s)
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

func parseSimpleFraction(s string) (float64, bool) {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) != 2 {
		return 0, false
	}
	num, err1 := strconv.ParseFloat(parts[0], 64)
	den, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || den == 0 {
		return 0, false
	}
	return num / den, true
}

func parseYield(v any) (float64, string) {
	switch val := v.(type) {
	case float64:
		return val, "servings"
	case []any:
		if len(val) > 0 {
			return parseYield(val[0])
		}
	case string:
		fields := strings.Fields(strings.TrimSpace(val))
		if len(fields) > 0 {
			if n, err := strconv.ParseFloat(fields[0], 64); err == nil && n > 0 {
				unit := strings.Join(fields[1:], " ")
				if unit == "" {
					unit = "servings"
				}
				return n, unit
			}
		}
	}
	return 4, "servings"
}

var isoDurationRe = regexp.MustCompile(`^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?)?$`)

func parseISODurationMinutes(v any) *int {
	s, ok := v.(string)
	if !ok {
		return nil
	}
	m := isoDurationRe.FindStringSubmatch(strings.TrimSpace(strings.ToUpper(s)))
	if len(m) != 4 {
		return nil
	}
	total := 0
	if m[1] != "" {
		if d, err := strconv.Atoi(m[1]); err == nil {
			total += d * 24 * 60
		}
	}
	if m[2] != "" {
		if h, err := strconv.Atoi(m[2]); err == nil {
			total += h * 60
		}
	}
	if m[3] != "" {
		if mins, err := strconv.Atoi(m[3]); err == nil {
			total += mins
		}
	}
	if total <= 0 {
		return nil
	}
	return &total
}

var humanMinutesRe = regexp.MustCompile(`(\d+)\s*(?:min|mins|minute|minutes|m\b)`)

func parseHumanMinutes(s string) *int {
	if m := humanMinutesRe.FindStringSubmatch(strings.ToLower(s)); len(m) == 2 {
		if v, err := strconv.Atoi(m[1]); err == nil && v >= 0 {
			return &v
		}
	}
	if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && v >= 0 {
		return &v
	}
	return nil
}

func inferStarterTags(text string) []string {
	lower := strings.ToLower(text)
	var matched []string
	seen := make(map[string]bool)
	add := func(tag string) {
		if !seen[tag] && len(matched) < 5 {
			seen[tag] = true
			matched = append(matched, tag)
		}
	}
	for _, tag := range store.StarterVocabulary {
		if strings.Contains(lower, tag) {
			add(tag)
		}
	}
	if strings.Contains(lower, "cookie") || strings.Contains(lower, "cake") || strings.Contains(lower, "flour") || strings.Contains(lower, "bake") {
		add("baking")
	}
	if strings.Contains(lower, "taco") || strings.Contains(lower, "salsa") || strings.Contains(lower, "coriander") || strings.Contains(lower, "cilantro") {
		add("mexican")
	}
	if strings.Contains(lower, "soy sauce") || strings.Contains(lower, "ginger") || strings.Contains(lower, "sesame") || strings.Contains(lower, "stir-fry") {
		add("asian")
	}
	for _, fallback := range []string{"dinner", "weeknight", "quick"} {
		if len(matched) >= 3 {
			break
		}
		add(fallback)
	}
	return matched
}

func hostLabel(rawURL string) string {
	if strings.TrimSpace(rawURL) == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
