package importer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/store"
	"github.com/kewalaka/recipe-lab/internal/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestIsBlockedAddr(t *testing.T) {
	blocked := []string{
		"0.0.0.0",
		"127.0.0.1",
		"127.255.255.254",
		"10.0.0.1",
		"10.255.255.255",
		"172.16.0.1",
		"172.31.255.254",
		"192.168.0.1",
		"192.168.1.254",
		"169.254.169.254", // AWS/Azure/GCP IMDS
		"169.254.1.1",
		"100.100.100.200", // Alibaba Cloud metadata (in 100.64.0.0/10)
		"100.64.0.1",
		"::1",
		"::",
		"::ffff:127.0.0.1",
		"::ffff:10.0.0.1",
		"::ffff:169.254.169.254",
		"fe80::1",
		"fc00::1",
		"fd00:ec2::254", // AWS IPv6 IMDS
		"ff02::1",
	}
	for _, raw := range blocked {
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			t.Fatalf("ParseAddr(%q): %v", raw, err)
		}
		if !importer.IsBlockedAddr(addr) {
			t.Errorf("expected IsBlockedAddr(%q) = true, got false", raw)
		}
	}

	allowed := []string{
		"93.184.216.34",
		"1.1.1.1",
		"8.8.8.8",
		"2606:2800:220:1:248:1893:25c8:1946",
	}
	for _, raw := range allowed {
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			t.Fatalf("ParseAddr(%q): %v", raw, err)
		}
		if importer.IsBlockedAddr(addr) {
			t.Errorf("expected IsBlockedAddr(%q) = false, got true", raw)
		}
	}
}

func TestSafeHTTPClientBlocksInitialAndRedirectSSRF(t *testing.T) {
	ctx := context.Background()

	// Upstream fixture server pretending to be at public IP 93.184.216.34.
	var mux http.ServeMux
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>Safe Recipe</title></head><body><h1>Safe Recipe</h1></body></html>`))
	})
	mux.HandleFunc("/redirect-loopback", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:8080/secret", http.StatusFound)
	})
	mux.HandleFunc("/redirect-imds", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	})
	mux.HandleFunc("/redirect-private-dns", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://internal.corp.example/admin", http.StatusFound)
	})
	mux.HandleFunc("/oversized", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		chunk := bytes.Repeat([]byte("a"), 64*1024)
		for written := 0; written <= importer.MaxImportBodyBytes+64*1024; written += len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})

	ts := httptest.NewServer(&mux)
	defer ts.Close()
	tsAddr := ts.Listener.Addr().String()

	client := importer.NewSafeHTTPClient(&importer.SafeHTTPClientOptions{
		Timeout: 5 * time.Second,
		LookupNetIP: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			switch host {
			case "recipes.example.com":
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			case "internal.corp.example":
				return []netip.Addr{netip.MustParseAddr("10.24.0.5")}, nil
			case "imds.corp.example":
				return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
			default:
				return nil, errors.New("unknown host")
			}
		},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			// Route validated public IP 93.184.216.34 to our local httptest listener.
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if host != "93.184.216.34" {
				t.Fatalf("unexpected dial to unvalidated host %q", address)
			}
			var d net.Dialer
			return d.DialContext(ctx, "tcp", tsAddr)
		},
	})

	// 1. Public hostname succeeds and canonicalizes scheme, www., tracking params, and fragments.
	page, err := importer.FetchPage(ctx, client, "http://recipes.example.com/ok?utm_source=newsletter&keep=1#wprm-recipe-container-42")
	if err != nil {
		t.Fatalf("expected public fetch to succeed, got error: %v", err)
	}
	if page.CanonicalURL != "https://recipes.example.com/ok?keep=1" {
		t.Fatalf("expected canonical URL without utm_source/fragment, got %q", page.CanonicalURL)
	}

	// 2. Direct literal private/loopback/metadata URLs are blocked on initial dial.
	initialBlockedURLs := []string{
		"http://127.0.0.1/secret",
		"http://localhost:8080/secret",
		"http://[::1]/secret",
		"http://10.0.0.1/secret",
		"http://172.16.10.2/secret",
		"http://192.168.1.1/secret",
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://internal.corp.example/secret",
		"http://imds.corp.example/secret",
	}
	for _, badURL := range initialBlockedURLs {
		_, err := importer.FetchPage(ctx, client, badURL)
		if !errors.Is(err, importer.ErrBlockedAddress) {
			t.Fatalf("expected ErrBlockedAddress for %q, got %v", badURL, err)
		}
	}

	// 3. Redirect hops to loopback, IMDS, or RFC1918 DNS host are blocked.
	redirectBlockedURLs := []string{
		"http://recipes.example.com/redirect-loopback",
		"http://recipes.example.com/redirect-imds",
		"http://recipes.example.com/redirect-private-dns",
	}
	for _, redirectURL := range redirectBlockedURLs {
		_, err := importer.FetchPage(ctx, client, redirectURL)
		if !errors.Is(err, importer.ErrBlockedAddress) {
			t.Fatalf("expected ErrBlockedAddress on redirect %q, got %v", redirectURL, err)
		}
	}

	// 4. Non-HTTP(S) schemes are rejected.
	if _, err := importer.FetchPage(ctx, client, "file:///etc/passwd"); !errors.Is(err, importer.ErrInvalidURL) {
		t.Fatalf("expected ErrInvalidURL for file://, got %v", err)
	}

	// 5. Response body > 5 MB is rejected with ErrBodyTooLarge.
	if _, err := importer.FetchPage(ctx, client, "http://recipes.example.com/oversized"); !errors.Is(err, importer.ErrBodyTooLarge) {
		t.Fatalf("expected ErrBodyTooLarge for >5 MB body, got %v", err)
	}
}

func TestParseHTMLUnquotedJSONLDGraphAndReadableFallback(t *testing.T) {
	// Fixture 1: Unquoted type=application/ld+json with nested @graph and array @type.
	htmlWithGraphJSONLD := `<!doctype html>
<html>
<head>
  <title>Crispy Roast Potatoes | Kitchen Site</title>
  <meta property="og:image" content="/images/og-fallback.jpg">
  <script type=application/ld+json>
  {
    "@context": "https://schema.org",
    "@graph": [
      {
        "@type": "WebPage",
        "name": "Crispy Roast Potatoes"
      },
      {
        "@type": ["Thing", "Recipe"],
        "name": "Pavlova with Kiwifruit",
        "description": "Crisp meringue shell with whipped cream.",
        "image": {
          "@type": "ImageObject",
          "url": "/media/pavlova-hero.jpg"
        },
        "recipeYield": "8 slices",
        "prepTime": "PT20M",
        "cookTime": "PT1H15M",
        "recipeIngredient": [
          "4 large egg whites",
          "1 cup caster sugar",
          "1 cup heavy cream"
        ],
        "recipeInstructions": [
          {"@type": "HowToStep", "text": "Preheat oven to 300°F and line a baking tray."},
          {"@type": "HowToStep", "text": "Whip egg whites to stiff peaks and fold in sugar."}
        ]
      }
    ]
  }
  </script>
</head>
<body>
  <nav>Site Navigation Menu</nav>
  <main>
    <article>
      <h1>Pavlova with Kiwifruit</h1>
      <p>Chef tip: Leave in the closed oven to cool completely so it does not crack.</p>
    </article>
  </main>
  <footer>Copyright 2026</footer>
</body>
</html>`

	parsed, err := importer.ParseHTML(strings.NewReader(htmlWithGraphJSONLD), "https://nzkitchen.example.com/recipes/pavlova")
	if err != nil {
		t.Fatalf("ParseHTML with JSON-LD failed: %v", err)
	}
	if parsed.Title != "Pavlova with Kiwifruit" {
		t.Fatalf("expected recipe title from JSON-LD, got %q", parsed.Title)
	}
	if !strings.Contains(parsed.JSONLD, `"Pavlova with Kiwifruit"`) {
		t.Fatalf("expected flattened Recipe JSON-LD, got %q", parsed.JSONLD)
	}
	if parsed.CandidateImageURL != "https://nzkitchen.example.com/media/pavlova-hero.jpg" {
		t.Fatalf("expected resolved JSON-LD image URL, got %q", parsed.CandidateImageURL)
	}
	if strings.Contains(parsed.ReadableText, "Site Navigation Menu") || strings.Contains(parsed.ReadableText, "Copyright 2026") {
		t.Fatalf("expected <nav> and <footer> stripped from readable text, got %q", parsed.ReadableText)
	}
	if !strings.Contains(parsed.ReadableText, "Leave in the closed oven to cool completely") {
		t.Fatalf("expected article paragraph preserved in readable text, got %q", parsed.ReadableText)
	}

	// Fixture 2: No JSON-LD — falls back to cleaned readable text and og:image.
	htmlWithoutJSONLD := `<!doctype html>
<html>
<head>
  <title>Mum's Anzac Biscuits</title>
  <meta property="og:image" content="https://nzkitchen.example.com/images/anzac.jpg">
  <style>.hidden { display: none; }</style>
</head>
<body>
  <script>console.log("analytics");</script>
  <article>
    <h1>Mum's Anzac Biscuits</h1>
    <h2>Ingredients</h2>
    <ul>
      <li>1 cup rolled oats</li>
      <li>1 cup plain flour</li>
    </ul>
    <h2>Method</h2>
    <p>1. Mix dry ingredients and golden syrup butter mixture.</p>
    <p>2. Bake at 350°F for 12 minutes until golden.</p>
  </article>
</body>
</html>`

	parsedFallback, err := importer.ParseHTML(strings.NewReader(htmlWithoutJSONLD), "https://nzkitchen.example.com/anzac")
	if err != nil {
		t.Fatalf("ParseHTML fallback failed: %v", err)
	}
	if parsedFallback.JSONLD != "" {
		t.Fatalf("expected empty JSONLD on non-JSON-LD page, got %q", parsedFallback.JSONLD)
	}
	if parsedFallback.CandidateImageURL != "https://nzkitchen.example.com/images/anzac.jpg" {
		t.Fatalf("expected og:image fallback URL, got %q", parsedFallback.CandidateImageURL)
	}
	if strings.Contains(parsedFallback.ReadableText, "analytics") || strings.Contains(parsedFallback.ReadableText, "display: none") {
		t.Fatalf("expected script and style stripped, got %q", parsedFallback.ReadableText)
	}
	if !strings.Contains(parsedFallback.ReadableText, "- 1 cup rolled oats") {
		t.Fatalf("expected list items formatted in readable text, got %q", parsedFallback.ReadableText)
	}
}

type fakeTokenCredential struct {
	token      string
	calls      atomic.Int32
	lastScopes []string
}

func (f *fakeTokenCredential) GetToken(_ context.Context, opts policy.TokenRequestOptions) (azcore.AccessToken, error) {
	f.calls.Add(1)
	f.lastScopes = append([]string(nil), opts.Scopes...)
	return azcore.AccessToken{
		Token:     f.token,
		ExpiresOn: time.Now().Add(time.Hour),
	}, nil
}

func TestNormalizeFoundryEndpointAndTokenScope(t *testing.T) {
	cases := []struct {
		raw       string
		wantURL   string
		wantScope string
	}{
		{
			raw:       "https://aif-recipelab-abc.openai.azure.com",
			wantURL:   "https://aif-recipelab-abc.openai.azure.com/openai/v1/",
			wantScope: "https://cognitiveservices.azure.com/.default",
		},
		{
			raw:       "https://aif-recipelab-abc.openai.azure.com/openai/v1/",
			wantURL:   "https://aif-recipelab-abc.openai.azure.com/openai/v1/",
			wantScope: "https://cognitiveservices.azure.com/.default",
		},
		{
			raw:       "https://aigw-recipelab-abc.ai.gateway.azure.com",
			wantURL:   "https://aigw-recipelab-abc.ai.gateway.azure.com/default/models/openai/v1/",
			wantScope: "https://ai.gateway.azure.com/.default",
		},
		{
			raw:       "https://aigw-recipelab-abc.ai.gateway.azure.com/default/models/openai/v1/",
			wantURL:   "https://aigw-recipelab-abc.ai.gateway.azure.com/default/models/openai/v1/",
			wantScope: "https://ai.gateway.azure.com/.default",
		},
	}

	for _, tc := range cases {
		if got := importer.NormalizeFoundryEndpoint(tc.raw); got != tc.wantURL {
			t.Errorf("NormalizeFoundryEndpoint(%q) = %q, want %q", tc.raw, got, tc.wantURL)
		}
		if got := importer.FoundryTokenScope(tc.raw); got != tc.wantScope {
			t.Errorf("FoundryTokenScope(%q) = %q, want %q", tc.raw, got, tc.wantScope)
		}
	}
}

func TestFoundryExtractorNanoToMiniRetryAndManualRetry(t *testing.T) {
	ctx := context.Background()

	var requestedModels []string
	var sawReasoningNone bool
	var sawStrictJSONSchema bool
	var sawBearerToken bool

	foundryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openai/v1/chat/completions" {
			t.Errorf("unexpected path %q, want /openai/v1/chat/completions", r.URL.Path)
		}
		if r.Header.Get("Authorization") == "Bearer test-entra-managed-identity-token" {
			sawBearerToken = true
		}

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode chat completions request: %v", err)
		}
		model, _ := body["model"].(string)
		requestedModels = append(requestedModels, model)

		if body["reasoning_effort"] == "none" {
			sawReasoningNone = true
		}
		if rf, ok := body["response_format"].(map[string]any); ok && rf["type"] == "json_schema" {
			if js, ok := rf["json_schema"].(map[string]any); ok && js["strict"] == true {
				sawStrictJSONSchema = true
			}
		}

		w.Header().Set("Content-Type", "application/json")

		// Simulate gpt-5.4-nano returning empty ingredients on the first call,
		// triggering automatic fallback to gpt-5.4-mini.
		if model == "gpt-5.4-nano" {
			_, _ = w.Write([]byte(`{
				"id": "chatcmpl-nano-1",
				"object": "chat.completion",
				"created": 1700000000,
				"model": "gpt-5.4-nano",
				"choices": [{
					"index": 0,
					"finish_reason": "stop",
					"message": {
						"role": "assistant",
						"content": "{\"is_recipe\":true,\"title\":\"Coriander Lime Chicken Tacos\",\"description\":\"\",\"servings\":4,\"servings_unit\":\"servings\",\"prep_time_min\":15,\"cook_time_min\":10,\"ingredients\":[],\"steps\":[],\"notes\":\"\",\"tags\":[\"mexican\"],\"source_label\":\"Test Kitchen\"}"
					}
				}]
			}`))
			return
		}

		// gpt-5.4-mini returns the complete structured recipe with NZ/UK conversions and original_text.
		_, _ = w.Write([]byte(`{
			"id": "chatcmpl-mini-1",
			"object": "chat.completion",
			"created": 1700000001,
			"model": "gpt-5.4-mini",
			"choices": [{
				"index": 0,
				"finish_reason": "stop",
				"message": {
					"role": "assistant",
					"content": "{\"is_recipe\":true,\"title\":\"Coriander Lime Chicken Tacos\",\"description\":\"Charred chicken thighs with fresh coriander and spring onions.\",\"servings\":4,\"servings_unit\":\"servings\",\"prep_time_min\":15,\"cook_time_min\":12,\"ingredients\":[{\"group\":\"\",\"qty\":680,\"unit\":\"g\",\"item\":\"boneless chicken thighs\",\"note\":\"cut into bite-size pieces\",\"original_text\":\"1.5 lbs boneless chicken thighs\"},{\"group\":\"\",\"qty\":30,\"unit\":\"g\",\"item\":\"fresh coriander\",\"note\":\"chopped\",\"original_text\":\"1/2 cup chopped cilantro\"},{\"group\":\"\",\"qty\":4,\"unit\":\"\",\"item\":\"spring onions\",\"note\":\"thinly sliced\",\"original_text\":\"4 scallions, thinly sliced\"}],\"steps\":[{\"section\":\"\",\"text\":\"Preheat grill or cast-iron pan to 200°C (400°F).\"},{\"section\":\"\",\"text\":\"Sear chicken with lime juice and top with coriander and spring onions.\"}],\"notes\":\"Serve with warm corn tortillas.\",\"tags\":[\"mexican\",\"chicken\",\"dinner\",\"weeknight\",\"quick\"],\"source_label\":\"Test Kitchen\"}"
				}
			}]
		}`))
	}))
	defer foundryServer.Close()

	cred := &fakeTokenCredential{token: "test-entra-managed-identity-token"}
	foundryExt, err := importer.NewFoundryExtractor(importer.FoundryConfig{
		Endpoint:        foundryServer.URL,
		FastModel:       "gpt-5.4-nano",
		SmartModel:      "gpt-5.4-mini",
		TokenCredential: cred,
		HTTPClient:      foundryServer.Client(),
	})
	if err != nil {
		t.Fatalf("NewFoundryExtractor: %v", err)
	}

	imp := importer.New(importer.ImporterOptions{
		Extractor:  foundryExt,
		FastModel:  "gpt-5.4-nano",
		SmartModel: "gpt-5.4-mini",
	})

	// 1. Automatic retry from gpt-5.4-nano -> gpt-5.4-mini when nano returns empty ingredients.
	resp, err := imp.Import(ctx, importer.Request{
		Text: "Coriander Lime Chicken Tacos\n1.5 lbs boneless chicken thighs\n1/2 cup chopped cilantro\n4 scallions\n1. Grill at 400F.",
	})
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	if !resp.RetriedSmarterPass {
		t.Fatal("expected RetriedSmarterPass = true after automatic nano -> mini retry")
	}
	if len(requestedModels) != 2 || requestedModels[0] != "gpt-5.4-nano" || requestedModels[1] != "gpt-5.4-mini" {
		t.Fatalf("expected model sequence [gpt-5.4-nano gpt-5.4-mini], got %v", requestedModels)
	}
	if !sawBearerToken || cred.calls.Load() < 2 {
		t.Fatalf("expected Managed Identity TokenCredential to be used on both requests (sawBearer=%v, calls=%d)", sawBearerToken, cred.calls.Load())
	}
	if !sawReasoningNone {
		t.Fatal("expected reasoning_effort='none' in Chat Completions request")
	}
	if !sawStrictJSONSchema {
		t.Fatal("expected strict json_schema Structured Outputs in Chat Completions request")
	}
	if resp.Draft.Title != "Coriander Lime Chicken Tacos" {
		t.Fatalf("unexpected draft title: %q", resp.Draft.Title)
	}
	if len(resp.Draft.Ingredients) != 3 || resp.Draft.Ingredients[1].Item != "fresh coriander" || resp.Draft.Ingredients[1].OriginalText != "1/2 cup chopped cilantro" {
		t.Fatalf("expected NZ/UK normalized ingredient with original_text preserved, got %+v", resp.Draft.Ingredients)
	}
	if len(resp.Draft.Tags) != 5 {
		t.Fatalf("expected 5 starter vocabulary tags, got %v", resp.Draft.Tags)
	}

	// 2. Manual "Try again" (RetrySmarter: true) calls gpt-5.4-mini directly without calling gpt-5.4-nano.
	requestedModels = nil
	manualResp, err := imp.Import(ctx, importer.Request{
		Text:         "Coriander Lime Chicken Tacos\n1.5 lbs boneless chicken thighs",
		RetrySmarter: true,
	})
	if err != nil {
		t.Fatalf("manual retry Import failed: %v", err)
	}
	if !manualResp.RetriedSmarterPass {
		t.Fatal("expected RetriedSmarterPass = true on manual retry")
	}
	if len(requestedModels) != 1 || requestedModels[0] != "gpt-5.4-mini" {
		t.Fatalf("expected manual retry to call [gpt-5.4-mini] directly, got %v", requestedModels)
	}
}

func TestDevExtractorUnitsAndHTMLContainerFiltering(t *testing.T) {
	ctx := context.Background()
	imp := importer.New(importer.ImporterOptions{})

	resp, err := imp.Import(ctx, importer.Request{
		Text: "Spiced Apple Cake\nIngredients:\n- 1 1/2 cups all-purpose flour\n- 8 fl oz milk\n- 1 stick unsalted butter\n- 2 sticks cinnamon\nMethod:\n1. Mix and bake at 350°F for 35 minutes.",
	})
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	if len(resp.Draft.Ingredients) != 4 {
		t.Fatalf("expected 4 ingredients, got %+v", resp.Draft.Ingredients)
	}
	// 1 1/2 cups all-purpose flour -> 190 g plain flour
	if resp.Draft.Ingredients[0].Qty == nil || *resp.Draft.Ingredients[0].Qty != 190 || resp.Draft.Ingredients[0].Unit != "g" || resp.Draft.Ingredients[0].Item != "plain flour" {
		t.Fatalf("expected 1 1/2 cups flour -> 190 g plain flour, got %+v", resp.Draft.Ingredients[0])
	}
	// 8 fl oz milk -> 235 ml milk
	if resp.Draft.Ingredients[1].Qty == nil || *resp.Draft.Ingredients[1].Qty != 235 || resp.Draft.Ingredients[1].Unit != "ml" || resp.Draft.Ingredients[1].Item != "milk" {
		t.Fatalf("expected 8 fl oz milk -> 235 ml milk, got %+v", resp.Draft.Ingredients[1])
	}
	// 1 stick unsalted butter -> 115 g unsalted butter
	if resp.Draft.Ingredients[2].Qty == nil || *resp.Draft.Ingredients[2].Qty != 115 || resp.Draft.Ingredients[2].Unit != "g" {
		t.Fatalf("expected 1 stick butter -> 115 g, got %+v", resp.Draft.Ingredients[2])
	}
	// 2 sticks cinnamon -> preserved as 2 stick cinnamon (not converted to grams)
	if resp.Draft.Ingredients[3].Qty == nil || *resp.Draft.Ingredients[3].Qty != 2 || resp.Draft.Ingredients[3].Unit != "stick" || resp.Draft.Ingredients[3].Item != "cinnamon" {
		t.Fatalf("expected 2 sticks cinnamon preserved as 2 stick cinnamon, got %+v", resp.Draft.Ingredients[3])
	}

	// Verify boolean hidden attribute and article container selection in ParseHTML
	rawHTML := `<!doctype html><html><head><title>Boilerplate Header Title</title></head><body><div>Unrelated site banner text</div><article><h1>Real Recipe</h1><p hidden>Secret hidden note</p><p hidden="">Empty hidden note</p><p>Visible step text</p></article></body></html>`
	parsed, err := importer.ParseHTML(strings.NewReader(rawHTML), "https://example.com/recipe")
	if err != nil {
		t.Fatalf("ParseHTML: %v", err)
	}
	if strings.Contains(parsed.ReadableText, "Unrelated site banner text") {
		t.Fatalf("expected text outside <article> excluded, got %q", parsed.ReadableText)
	}
	if strings.Contains(parsed.ReadableText, "Secret hidden note") || strings.Contains(parsed.ReadableText, "Empty hidden note") {
		t.Fatalf("expected boolean hidden elements excluded, got %q", parsed.ReadableText)
	}
	if !strings.Contains(parsed.ReadableText, "Visible step text") {
		t.Fatalf("expected visible article text included, got %q", parsed.ReadableText)
	}
}

func TestFoundryEditExperimentNanoToMiniFallback(t *testing.T) {
	ctx := context.Background()

	var requestedModels []string
	var sawExperimentSchema bool

	foundryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		model, _ := body["model"].(string)
		requestedModels = append(requestedModels, model)

		if rf, ok := body["response_format"].(map[string]any); ok && rf["type"] == "json_schema" {
			if js, ok := rf["json_schema"].(map[string]any); ok && js["name"] == "recipe_experiment_edit" && js["strict"] == true {
				sawExperimentSchema = true
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if model == "gpt-5.4-nano" {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"name\":\"\",\"what_changed\":\"\",\"servings\":4,\"servings_unit\":\"servings\",\"prep_time_min\":null,\"cook_time_min\":null,\"ingredients\":[],\"steps\":[],\"notes\":\"\"}"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"name\":\"Brown butter & 2x garlic\",\"what_changed\":\"Swap butter for brown butter, double the garlic, cut bake time by 5 mins\",\"servings\":4,\"servings_unit\":\"servings\",\"prep_time_min\":15,\"cook_time_min\":10,\"ingredients\":[{\"group\":\"\",\"qty\":115,\"unit\":\"g\",\"item\":\"brown butter\",\"note\":\"\",\"original_text\":\"\"},{\"group\":\"\",\"qty\":4,\"unit\":\"cloves\",\"item\":\"garlic\",\"note\":\"minced\",\"original_text\":\"\"}],\"steps\":[{\"section\":\"\",\"text\":\"Toss in brown butter and garlic, then bake at 200°C for 10 minutes.\"}],\"notes\":\"Nutty aroma\"}"}}]}`))
	}))
	defer foundryServer.Close()

	ext, err := importer.NewFoundryExtractor(importer.FoundryConfig{
		Endpoint:   foundryServer.URL,
		APIKey:     "test-api-key",
		HTTPClient: foundryServer.Client(),
	})
	if err != nil {
		t.Fatalf("NewFoundryExtractor: %v", err)
	}
	imp := importer.New(importer.ImporterOptions{Extractor: ext})

	qtyButter := 115.0
	qtyGarlic := 2.0
	prep := 15
	cook := 15
	res, err := imp.EditExperiment(ctx, importer.ExperimentEditInput{
		RecipeTitle: "Garlic Bread",
		WhatChanged: "Swap butter for brown butter, double the garlic, cut bake time by 5 mins",
		BaseVersion: store.RecipeVersion{
			Servings:     4,
			ServingsUnit: "servings",
			PrepTimeMin:  &prep,
			CookTimeMin:  &cook,
			Ingredients: []store.Ingredient{
				{Qty: &qtyButter, Unit: "g", Item: "butter"},
				{Qty: &qtyGarlic, Unit: "cloves", Item: "garlic"},
			},
			Steps: []store.Step{
				{Text: "Bake with butter and garlic for 15 minutes."},
			},
		},
	})
	if err != nil {
		t.Fatalf("EditExperiment failed: %v", err)
	}
	if !sawExperimentSchema {
		t.Fatal("expected strict recipe_experiment_edit json_schema")
	}
	if len(requestedModels) != 2 || requestedModels[0] != "gpt-5.4-nano" || requestedModels[1] != "gpt-5.4-mini" {
		t.Fatalf("expected nano -> mini fallback, got %v", requestedModels)
	}
	if res.Name != "Brown butter & 2x garlic" {
		t.Fatalf("unexpected experiment name %q", res.Name)
	}
	if res.CookTimeMin == nil || *res.CookTimeMin != 10 {
		t.Fatalf("expected cook_time_min=10, got %v", res.CookTimeMin)
	}
	if len(res.Ingredients) != 2 || res.Ingredients[0].Item != "brown butter" || *res.Ingredients[1].Qty != 4 {
		t.Fatalf("unexpected edited ingredients: %+v", res.Ingredients)
	}
	if res.PrepTimeMin == nil || *res.PrepTimeMin != 15 {
		t.Fatalf("expected prep_time_min=15 preserved from base version, got %v", res.PrepTimeMin)
	}

	// Verify DevExtractor word-boundary ingredient matching ("remove salt" must not remove "unsalted butter").
	devExt := importer.NewDevExtractor()
	qtySalt := 5.0
	devRes, err := devExt.EditExperimentWithModel(context.Background(), "dev", importer.ExperimentEditInput{
		RecipeTitle: "Shortbread",
		WhatChanged: "remove salt",
		BaseVersion: store.RecipeVersion{
			Servings:     8,
			ServingsUnit: "pieces",
			PrepTimeMin:  &prep,
			CookTimeMin:  &cook,
			Notes:        "Keep dough cold",
			Ingredients: []store.Ingredient{
				{Qty: &qtyButter, Unit: "g", Item: "unsalted butter"},
				{Qty: &qtySalt, Unit: "g", Item: "flaky sea salt"},
			},
			Steps: []store.Step{{Text: "Bake until pale golden."}},
		},
	})
	if err != nil {
		t.Fatalf("DevExtractor.EditExperimentWithModel failed: %v", err)
	}
	if len(devRes.Ingredients) != 1 || devRes.Ingredients[0].Item != "unsalted butter" {
		t.Fatalf("expected 'unsalted butter' to be kept when removing 'salt', got %+v", devRes.Ingredients)
	}
	if devRes.Notes != "Keep dough cold" {
		t.Fatalf("expected base notes preserved, got %q", devRes.Notes)
	}
}

type fakeDuplicateFinder struct {
	byURL   map[string]*store.DuplicateRecipe
	byTitle map[string]*store.DuplicateRecipe
}

func (f *fakeDuplicateFinder) FindRecipeByCanonicalURL(_ context.Context, canonicalURL string) (*store.DuplicateRecipe, error) {
	if f == nil || f.byURL == nil {
		return nil, nil
	}
	return f.byURL[importer.CanonicalizeURL(canonicalURL)], nil
}

func (f *fakeDuplicateFinder) FindRecipeByNormalizedTitle(_ context.Context, title string) (*store.DuplicateRecipe, error) {
	if f == nil || f.byTitle == nil {
		return nil, nil
	}
	return f.byTitle[store.NormalizeRecipeTitle(title)], nil
}

func TestCanonicalizeURLAndNormalizeRecipeTitle(t *testing.T) {
	base := "https://seriouseats.com/crispy-roast-potatoes"
	variants := []string{
		"http://www.seriouseats.com/crispy-roast-potatoes/",
		"https://WWW.SeriousEats.com:443/crispy-roast-potatoes/?utm_source=ig&utm_medium=social&fbclid=abc123&gclid=xyz#wprm-recipe-container-99",
		"http://seriouseats.com:80/crispy-roast-potatoes#tasty-recipes-1234",
		"https://seriouseats.com/crispy-roast-potatoes/#recipe",
	}
	for _, v := range variants {
		if got := importer.CanonicalizeURL(v); got != base {
			t.Fatalf("CanonicalizeURL(%q) = %q, want %q", v, got, base)
		}
	}

	if got1, got2 := store.NormalizeRecipeTitle("Spiced Zucchini & Cilantro Fritters Recipe!"), store.NormalizeRecipeTitle("spiced courgette and coriander fritters"); got1 != got2 {
		t.Fatalf("expected normalized US and NZ titles to match: %q vs %q", got1, got2)
	}
}

func TestImporterDiscriminatedOutcomesWaybackAndDuplicates(t *testing.T) {
	ctx := context.Background()

	var upstreamHits atomic.Int32
	var aiHits atomic.Int32

	var mux http.ServeMux
	mux.HandleFunc("/recipes/existing-pavlova", func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Pavlova</title></head><body><h1>Pavlova</h1><h2>Ingredients</h2><ul><li>4 egg whites</li><li>200 g caster sugar</li></ul><h2>Method</h2><p>1. Bake at 150°C.</p></body></html>`))
	})
	mux.HandleFunc("/recipes/missing-404", func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		http.Error(w, "not found", http.StatusNotFound)
	})
	mux.HandleFunc("/recipes/gone-410", func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		http.Error(w, "gone", http.StatusGone)
	})
	mux.HandleFunc("/recipes/redirect-home", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>NZ Food Magazine</title></head><body><h1>Welcome to NZ Food Magazine</h1></body></html>`))
	})
	mux.HandleFunc("/recipes/redirect-hub", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/eatwell", http.StatusFound)
	})
	mux.HandleFunc("/eatwell", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Eatwell Hub</title></head><body><h1>Browse Recipes</h1></body></html>`))
	})
	mux.HandleFunc("/recipes/redirect-search", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/search?keyword=lamingtons", http.StatusFound)
	})
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Search Results</title></head><body><h1>Search Results for lamingtons</h1></body></html>`))
	})
	mux.HandleFunc("/recipes/closed-storefront", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>This website is closed</title></head><body><p>This website is closed.</p></body></html>`))
	})
	mux.HandleFunc("/recipes/paywalled-403", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<html><body>Forbidden</body></html>`))
	})
	mux.HandleFunc("/recipes/waf-202", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("/articles/cast-iron-seasoning", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>How to Season Cast Iron</title></head><body><article><h1>How to Season Cast Iron</h1><p>Polymerized oil protects your skillet from rust.</p></article></body></html>`))
	})
	mux.HandleFunc("/2019/05/chocolate-cake", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/chocolate-cake", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/chocolate-cake", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Chocolate Cake</title></head><body><article><h1>Chocolate Cake</h1><h2>Ingredients</h2><ul><li>200 g plain flour</li><li>150 g sugar</li></ul><h2>Method</h2><p>1. Bake at 180°C for 30 minutes.</p></article></body></html>`))
	})
	mux.HandleFunc("/recipes/desserts/pavlova", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/recipes/existing-pavlova", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/wayback/available", func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Query().Get("url")
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(target, "missing-404") || strings.Contains(target, "redirect-hub") {
			_, _ = w.Write([]byte(`{
				"archived_snapshots": {
					"closest": {
						"available": true,
						"status": "200",
						"timestamp": "20230615120000",
						"url": "http://web.archive.org/web/20230615120000id_/http://recipes.example.com/recipes/missing-404"
					}
				}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{"archived_snapshots":{}}`))
	})
	mux.HandleFunc("/web/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>Archived Ginger Crunch</title><meta property="og:image" content="http://recipes.example.com/images/ginger-crunch.jpg"></head><body><article><h1>Ginger Crunch</h1><h2>Ingredients</h2><ul><li>150 g butter</li><li>1 cup plain flour</li></ul><h2>Method</h2><p>1. Bake base at 350°F for 20 minutes and pour over hot ginger icing.</p></article></body></html>`))
	})

	ts := httptest.NewServer(&mux)
	defer ts.Close()
	tsAddr := ts.Listener.Addr().String()

	safeClient := importer.NewSafeHTTPClient(&importer.SafeHTTPClientOptions{
		Timeout: 5 * time.Second,
		LookupNetIP: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			switch host {
			case "recipes.example.com", "www.recipes.example.com", "archive.org", "web.archive.org":
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			default:
				return nil, errors.New("unknown host: " + host)
			}
		},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", tsAddr)
		},
	})

	dups := &fakeDuplicateFinder{
		byURL: map[string]*store.DuplicateRecipe{
			"https://recipes.example.com/recipes/existing-pavlova": {
				ID:    "rec-pavlova-1",
				Title: "Kiwi Pavlova",
			},
		},
		byTitle: map[string]*store.DuplicateRecipe{
			store.NormalizeRecipeTitle("Ginger Crunch"): {
				ID:    "rec-ginger-1",
				Title: "Nana's Ginger Crunch",
			},
		},
	}

	// Custom extractor that delegates to DevExtractor while counting AI calls and returning NotRecipeError on the cast-iron article.
	devExt := importer.NewDevExtractor()
	countingExt := extractorFunc(func(ctx context.Context, model string, input importer.ExtractionInput) (importer.ExtractionResult, error) {
		aiHits.Add(1)
		if strings.Contains(input.PageTitle, "Cast Iron") {
			return importer.ExtractionResult{}, &importer.NotRecipeError{
				Reason: "This looks like an article about cast-iron seasoning rather than a recipe.",
			}
		}
		return devExt.ExtractWithModel(ctx, model, input)
	})

	imp := importer.New(importer.ImporterOptions{
		HTTPClient:     safeClient,
		Extractor:      countingExt,
		Duplicates:     dups,
		WaybackBaseURL: "http://archive.org",
	})

	// 1. Stage 1 duplicate check matches across http/https, www., trailing /, tracking params, and #wprm fragment with ZERO HTTP fetch and ZERO AI calls.
	dupResp, err := imp.Import(ctx, importer.Request{
		URL: "https://www.recipes.example.com/recipes/existing-pavlova/?utm_source=pinterest&fbclid=xyz#wprm-recipe-container-77",
	})
	if err != nil {
		t.Fatalf("Stage 1 duplicate Import failed: %v", err)
	}
	if dupResp.Status != "duplicate" || dupResp.ExistingRecipe == nil || dupResp.ExistingRecipe.ID != "rec-pavlova-1" {
		t.Fatalf("expected status='duplicate' with existing_recipe='rec-pavlova-1', got %+v", dupResp)
	}
	if upstreamHits.Load() != 0 || aiHits.Load() != 0 {
		t.Fatalf("expected 0 HTTP fetches and 0 AI calls on Stage 1 duplicate, got upstream=%d ai=%d", upstreamHits.Load(), aiHits.Load())
	}

	// 1b. ignore_duplicate: true or retry_smarter: true bypasses Stage 1 duplicate check and extracts normally.
	ignoreResp, err := imp.Import(ctx, importer.Request{
		URL:             "http://recipes.example.com/recipes/existing-pavlova",
		IgnoreDuplicate: true,
	})
	if err != nil {
		t.Fatalf("IgnoreDuplicate Import failed: %v", err)
	}
	if ignoreResp.Status != "ok" || ignoreResp.Draft.Title != "Pavlova" {
		t.Fatalf("expected status='ok' when ignore_duplicate=true, got %+v", ignoreResp)
	}

	retryDupResp, err := imp.Import(ctx, importer.Request{
		URL:          "http://recipes.example.com/recipes/existing-pavlova",
		RetrySmarter: true,
	})
	if err != nil {
		t.Fatalf("RetrySmarter on duplicate URL failed: %v", err)
	}
	if retryDupResp.Status != "ok" || !retryDupResp.RetriedSmarterPass {
		t.Fatalf("expected status='ok' with retried_smarter_pass=true when retry_smarter=true, got %+v", retryDupResp)
	}

	// 1c. CanonicalizeURL preserves escaped path separators (%2F) while trimming literal trailing slashes.
	if store.CanonicalizeURL("https://recipes.example.com/recipes/a%2Fb/") == store.CanonicalizeURL("https://recipes.example.com/recipes/a/b/") {
		t.Fatalf("expected escaped separator /recipes/a%%2Fb/ to remain distinct from /recipes/a/b/")
	}

	// 2. Dead URLs: 404, 410, homepage redirect, generic hub redirect, search redirect, and closed storefront all return status="dead" with can_try_wayback=true.
	deadURLs := []string{
		"http://recipes.example.com/recipes/missing-404",
		"http://recipes.example.com/recipes/gone-410",
		"http://recipes.example.com/recipes/redirect-home",
		"http://recipes.example.com/recipes/redirect-hub",
		"http://recipes.example.com/recipes/redirect-search",
		"http://recipes.example.com/recipes/closed-storefront",
	}
	for _, deadURL := range deadURLs {
		resp, err := imp.Import(ctx, importer.Request{URL: deadURL})
		if err != nil {
			t.Fatalf("expected HTTP 200 domain outcome for dead URL %q, got error: %v", deadURL, err)
		}
		if resp.Status != "dead" || !resp.CanTryWayback || resp.Reason == "" {
			t.Fatalf("expected status='dead' with can_try_wayback=true for %q, got %+v", deadURL, resp)
		}
	}

	// 2b. Valid restructured permalink redirects (/2019/05/chocolate-cake -> /chocolate-cake and /recipes/desserts/pavlova -> /recipes/existing-pavlova) are NOT flagged as dead.
	restructuredResp, err := imp.Import(ctx, importer.Request{
		URL: "http://recipes.example.com/2019/05/chocolate-cake",
	})
	if err != nil {
		t.Fatalf("restructured permalink redirect failed: %v", err)
	}
	if restructuredResp.Status != "ok" || restructuredResp.Draft.Title != "Chocolate Cake" {
		t.Fatalf("expected status='ok' for restructured permalink redirect, got %+v", restructuredResp)
	}
	restructuredCatResp, err := imp.Import(ctx, importer.Request{
		URL:             "http://recipes.example.com/recipes/desserts/pavlova",
		IgnoreDuplicate: true,
	})
	if err != nil {
		t.Fatalf("restructured category redirect failed: %v", err)
	}
	if restructuredCatResp.Status != "ok" || restructuredCatResp.Draft.Title != "Pavlova" {
		t.Fatalf("expected status='ok' for restructured category redirect, got %+v", restructuredCatResp)
	}

	// 3. Wayback Machine recovery (try_wayback: true) recovers the recipe, attaches BOTH url and wayback sources, and runs Stage 2 title duplicate check.
	waybackResp, err := imp.Import(ctx, importer.Request{
		URL:        "http://recipes.example.com/recipes/missing-404",
		TryWayback: true,
	})
	if err != nil {
		t.Fatalf("Wayback recovery failed: %v", err)
	}
	if waybackResp.Status != "ok" {
		t.Fatalf("expected status='ok' from Wayback recovery, got %+v", waybackResp)
	}
	if len(waybackResp.Draft.Sources) != 2 {
		t.Fatalf("expected 2 sources (url + wayback) on Wayback draft, got %+v", waybackResp.Draft.Sources)
	}
	if waybackResp.Draft.Sources[0].Kind != "url" || waybackResp.Draft.Sources[0].URL != "http://recipes.example.com/recipes/missing-404" {
		t.Fatalf("expected first source to be original URL, got %+v", waybackResp.Draft.Sources[0])
	}
	if waybackResp.Draft.Sources[1].Kind != "wayback" || !strings.Contains(waybackResp.Draft.Sources[1].URL, "web.archive.org/web/20230615120000id_") {
		t.Fatalf("expected second source to be wayback snapshot URL, got %+v", waybackResp.Draft.Sources[1])
	}
	if waybackResp.PossibleDuplicate == nil || waybackResp.PossibleDuplicate.ID != "rec-ginger-1" {
		t.Fatalf("expected Stage 2 possible_duplicate warning for 'Ginger Crunch', got %+v", waybackResp.PossibleDuplicate)
	}

	// 4. Blocked URLs (403 and 202 WAF) return status="blocked" with pre-attached Source, and subsequent paste-text import preserves that Source.
	for _, blockedURL := range []string{
		"http://recipes.example.com/recipes/paywalled-403?utm_source=email",
		"http://recipes.example.com/recipes/waf-202",
	} {
		bResp, err := imp.Import(ctx, importer.Request{URL: blockedURL})
		if err != nil {
			t.Fatalf("blocked URL %q returned error: %v", blockedURL, err)
		}
		if bResp.Status != "blocked" || bResp.AttachedSource == nil || bResp.AttachedSource.Kind != "url" {
			t.Fatalf("expected status='blocked' with attached_source for %q, got %+v", blockedURL, bResp)
		}
	}

	blockedResp, _ := imp.Import(ctx, importer.Request{URL: "http://recipes.example.com/recipes/paywalled-403?utm_source=email"})
	pasteAfterBlocked, err := imp.Import(ctx, importer.Request{
		Text:           "Paywalled Roast Chicken\nIngredients:\n- 1.5 kg whole chicken\n- 2 tbsp olive oil\nMethod:\n1. Roast at 400°F for 60 minutes.",
		AttachedSource: blockedResp.AttachedSource,
	})
	if err != nil {
		t.Fatalf("paste after blocked failed: %v", err)
	}
	if pasteAfterBlocked.Status != "ok" || len(pasteAfterBlocked.Draft.Sources) != 1 || pasteAfterBlocked.Draft.Sources[0].CanonicalURL != "https://recipes.example.com/recipes/paywalled-403" {
		t.Fatalf("expected pasted draft to preserve pre-attached URL source, got %+v", pasteAfterBlocked.Draft.Sources)
	}

	// 5. Not-a-recipe (is_recipe == false) returns status="not_recipe" with plain-English reason and does NOT retry smart model.
	beforeAI := aiHits.Load()
	notRecResp, err := imp.Import(ctx, importer.Request{
		URL: "http://recipes.example.com/articles/cast-iron-seasoning",
	})
	if err != nil {
		t.Fatalf("not_recipe URL returned error: %v", err)
	}
	if notRecResp.Status != "not_recipe" || !strings.Contains(notRecResp.Reason, "cast-iron seasoning") {
		t.Fatalf("expected status='not_recipe' with reason, got %+v", notRecResp)
	}
	if aiHits.Load()-beforeAI != 1 {
		t.Fatalf("expected NotRecipeError to not retry smart model (1 AI call), got %d calls", aiHits.Load()-beforeAI)
	}

	// 6. Quantity-free bulleted ingredients without an explicit Ingredients heading are recognized.
	bulletSaladResp, err := imp.Import(ctx, importer.Request{
		Text: "Garden Salad\n- cos lettuce\n- ripe tomatoes\nMethod:\n1. Toss together with olive oil.",
	})
	if err != nil {
		t.Fatalf("bulleted ingredients without heading failed: %v", err)
	}
	if bulletSaladResp.Status != "ok" || len(bulletSaladResp.Draft.Ingredients) != 2 {
		t.Fatalf("expected 2 bulleted ingredients in draft, got %+v", bulletSaladResp)
	}
}

type extractorFunc func(ctx context.Context, model string, input importer.ExtractionInput) (importer.ExtractionResult, error)

func (fn extractorFunc) ExtractWithModel(ctx context.Context, model string, input importer.ExtractionInput) (importer.ExtractionResult, error) {
	return fn(ctx, model, input)
}

func (fn extractorFunc) EditExperimentWithModel(ctx context.Context, model string, input importer.ExperimentEditInput) (importer.ExperimentEditResult, error) {
	return (&importer.DevExtractor{}).EditExperimentWithModel(ctx, model, input)
}

func TestFoundryExtractorGenAISpansTraceparentAndMetrics(t *testing.T) {
	spanExp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spanExp))
	metricReader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(metricReader))

	prevTP := otel.GetTracerProvider()
	prevMP := otel.GetMeterProvider()
	prevProp := otel.GetTextMapPropagator()
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		_ = mp.Shutdown(context.Background())
		otel.SetTracerProvider(prevTP)
		otel.SetMeterProvider(prevMP)
		otel.SetTextMapPropagator(prevProp)
	})

	var receivedTraceparent atomic.Value
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedTraceparent.Store(r.Header.Get("Traceparent"))
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"model": "gpt-5.4-mini-2026-03-01",
			"choices": []map[string]any{
				{
					"finish_reason": "stop",
					"message": map[string]any{
						"content": `{
							"is_recipe": true,
							"not_recipe_reason": "",
							"title": "ANZAC Biscuits",
							"description": "Crisp golden oat biscuits.",
							"servings": 12,
							"servings_unit": "biscuits",
							"prep_time_min": 15,
							"cook_time_min": 12,
							"ingredients": [
								{"group": "", "qty": 1, "unit": "cup", "item": "rolled oats", "note": ""},
								{"group": "", "qty": 100, "unit": "g", "item": "butter", "note": "melted"}
							],
							"steps": [
								{"section": "", "text": "Mix dry ingredients."},
								{"section": "", "text": "Fold in melted butter and golden syrup, then bake at 160°C for 12 minutes."}
							],
							"notes": "",
							"tags": ["baking", "anzac"],
							"what_changed": "Doubled golden syrup"
						}`,
					},
				},
			},
			"usage": map[string]any{
				"prompt_tokens":     312,
				"completion_tokens": 148,
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer aiServer.Close()

	pageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>ANZAC Biscuits</title><script type="application/ld+json">{"@context":"https://schema.org","@type":"Recipe","name":"ANZAC Biscuits","recipeIngredient":["1 cup rolled oats","100 g butter"],"recipeInstructions":["Mix dry ingredients.","Bake at 160C."]}</script></head><body><h1>ANZAC Biscuits</h1></body></html>`))
	}))
	defer pageServer.Close()
	pageAddr := pageServer.Listener.Addr().String()

	safeClient := importer.NewSafeHTTPClient(&importer.SafeHTTPClientOptions{
		Timeout: 5 * time.Second,
		LookupNetIP: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", pageAddr)
		},
	})

	ext, err := importer.NewFoundryExtractor(importer.FoundryConfig{
		Endpoint:   aiServer.URL,
		APIKey:     "secret-foundry-api-key",
		FastModel:  "gpt-5.4-mini",
		SmartModel: "gpt-5.4",
		HTTPClient: aiServer.Client(),
	})
	if err != nil {
		t.Fatalf("NewFoundryExtractor: %v", err)
	}

	imp := importer.New(importer.ImporterOptions{
		HTTPClient: safeClient,
		Extractor:  ext,
		FastModel:  "gpt-5.4-mini",
		SmartModel: "gpt-5.4",
	})

	opaqueUserUUID := "a59268eb-4c93-5c0c-85a1-8bf4488e2541"
	ctx := telemetry.WithEndUserID(context.Background(), opaqueUserUUID)
	ctx = telemetry.WithOperation(ctx, telemetry.OperationImport)

	importResp, err := imp.Import(ctx, importer.Request{
		URL: "http://recipes.example.com/anzac-biscuits",
	})
	if err != nil {
		t.Fatalf("imp.Import failed: %v", err)
	}
	if importResp.Status != "ok" {
		t.Fatalf("expected status='ok', got %+v", importResp)
	}
	if importResp.Model != "gpt-5.4-mini-2026-03-01" || importResp.InputTokens != 312 || importResp.OutputTokens != 148 || importResp.FinishReason != "stop" {
		t.Fatalf("expected extraction metadata on importer.Response, got model=%q in=%d out=%d finish=%q",
			importResp.Model, importResp.InputTokens, importResp.OutputTokens, importResp.FinishReason)
	}
	if !importResp.HasJSONLD || importResp.HTTPStatus != http.StatusOK || !strings.Contains(importResp.InputText, "--- schema.org/Recipe JSON-LD ---") {
		t.Fatalf("expected HasJSONLD=true, HTTPStatus=200, and frozen InputText, got has_json_ld=%v status=%d input=%q",
			importResp.HasJSONLD, importResp.HTTPStatus, importResp.InputText)
	}

	tpHeader, _ := receivedTraceparent.Load().(string)
	if !strings.HasPrefix(tpHeader, "00-") {
		t.Fatalf("expected outgoing Foundry HTTP request to carry W3C traceparent header, got %q", tpHeader)
	}

	spans := spanExp.GetSpans()
	var genAISpan *tracetest.SpanStub
	for i := range spans {
		if strings.HasPrefix(spans[i].Name, "chat ") {
			genAISpan = &spans[i]
			break
		}
	}
	if genAISpan == nil {
		t.Fatalf("expected GenAI 'chat <model>' span, got spans: %+v", spans)
	}

	attrMap := make(map[string]attribute.Value, len(genAISpan.Attributes))
	for _, kv := range genAISpan.Attributes {
		attrMap[string(kv.Key)] = kv.Value
	}

	if got := attrMap["gen_ai.system"].AsString(); got != "azure.ai.openai" {
		t.Fatalf("gen_ai.system = %q, want azure.ai.openai", got)
	}
	if got := attrMap["gen_ai.operation.name"].AsString(); got != "chat" {
		t.Fatalf("gen_ai.operation.name = %q, want chat", got)
	}
	if got := attrMap["gen_ai.request.model"].AsString(); got != "gpt-5.4-mini" {
		t.Fatalf("gen_ai.request.model = %q, want gpt-5.4-mini", got)
	}
	if got := attrMap["gen_ai.response.model"].AsString(); got != "gpt-5.4-mini-2026-03-01" {
		t.Fatalf("gen_ai.response.model = %q, want gpt-5.4-mini-2026-03-01", got)
	}
	if got := attrMap["gen_ai.usage.input_tokens"].AsInt64(); got != 312 {
		t.Fatalf("gen_ai.usage.input_tokens = %d, want 312", got)
	}
	if got := attrMap["gen_ai.usage.output_tokens"].AsInt64(); got != 148 {
		t.Fatalf("gen_ai.usage.output_tokens = %d, want 148", got)
	}
	if reasons := attrMap["gen_ai.response.finish_reasons"].AsStringSlice(); len(reasons) != 1 || reasons[0] != "stop" {
		t.Fatalf("gen_ai.response.finish_reasons = %v, want [stop]", reasons)
	}
	if got := attrMap["enduser.id"].AsString(); got != opaqueUserUUID {
		t.Fatalf("enduser.id = %q, want %q", got, opaqueUserUUID)
	}

	// Verify low-cardinality metrics do NOT contain enduser.id
	var rm metricdata.ResourceMetrics
	if err := metricReader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("metricReader.Collect: %v", err)
	}
	var metricCount int
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			metricCount++
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, dp := range data.DataPoints {
					for _, kv := range dp.Attributes.ToSlice() {
						if string(kv.Key) == "enduser.id" {
							t.Fatalf("high-cardinality enduser.id leaked onto metric %s", m.Name)
						}
					}
				}
			case metricdata.Histogram[float64]:
				for _, dp := range data.DataPoints {
					for _, kv := range dp.Attributes.ToSlice() {
						if string(kv.Key) == "enduser.id" {
							t.Fatalf("high-cardinality enduser.id leaked onto metric %s", m.Name)
						}
					}
				}
			}
		}
	}
	if metricCount == 0 {
		t.Fatalf("expected GenAI metrics to be recorded")
	}
}


