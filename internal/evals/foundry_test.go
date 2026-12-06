package evals_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/kewalaka/recipe-lab/internal/evals"
	"github.com/kewalaka/recipe-lab/internal/importer"
)

type staticTokenCred struct{ token string }

func (s staticTokenCred) GetToken(_ context.Context, _ policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: s.token, ExpiresOn: time.Now().Add(time.Hour)}, nil
}

func TestPublishToFoundryCreatesEvalAndRun(t *testing.T) {
	var createdEval bool
	var criteriaNames []string
	var runItems int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected auth header %q", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/openai/v1/evals":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/openai/v1/evals":
			createdEval = true
			var body struct {
				TestingCriteria []struct {
					Type string `json:"type"`
					Name string `json:"name"`
				} `json:"testing_criteria"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode eval body: %v", err)
			}
			for _, tc := range body.TestingCriteria {
				criteriaNames = append(criteriaNames, tc.Type+":"+tc.Name)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "eval_123"})
		case r.Method == http.MethodPost && r.URL.Path == "/openai/v1/evals/eval_123/runs":
			var body struct {
				DataSource struct {
					Type   string `json:"type"`
					Source struct {
						Type    string           `json:"type"`
						Content []map[string]any `json:"content"`
					} `json:"source"`
				} `json:"data_source"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode run body: %v", err)
			}
			runItems = len(body.DataSource.Source.Content)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "evalrun_456",
				"status":     "queued",
				"report_url": "https://ai.azure.com/evals/eval_123/runs/evalrun_456",
			})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	report := evals.Report{
		Model:    "gpt-5.4-nano",
		Total:    2,
		Passed:   1,
		Failed:   1,
		PassRate: 50,
		Results: []evals.CaseResult{
			{ID: "case-1", Category: evals.CategoryExtraction, Kind: evals.KindExtract, Model: "gpt-5.4-nano", Passed: true, LatencyMs: 1200, InputTokens: 100, OutputTokens: 50},
			{ID: "case-2", Category: evals.CategoryConversion, Kind: evals.KindExtract, Model: "gpt-5.4-nano", Passed: false, Failures: []string{"missing plain flour"}, LatencyMs: 1500},
		},
	}

	res, err := evals.PublishToFoundry(context.Background(), evals.FoundryPublishConfig{
		ProjectEndpoint: srv.URL,
		TokenCredential: staticTokenCred{token: "test-token"},
		HTTPClient:      srv.Client(),
	}, report)
	if err != nil {
		t.Fatalf("PublishToFoundry failed: %v", err)
	}
	if !createdEval {
		t.Fatalf("expected Foundry eval to be created")
	}
	if len(criteriaNames) != 7 {
		t.Fatalf("expected 7 multi-criteria evaluators, got %d (%v)", len(criteriaNames), criteriaNames)
	}
	if runItems != 2 {
		t.Fatalf("expected 2 run items, got %d", runItems)
	}
	if res.EvalID != "eval_123" || res.RunID != "evalrun_456" {
		t.Fatalf("unexpected publish result: %+v", res)
	}

	var buf bytes.Buffer
	if err := evals.WriteJSONL(&buf, report); err != nil {
		t.Fatalf("WriteJSONL failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSONL lines, got %d", len(lines))
	}
}

func TestScoreExtractionTagHygiene(t *testing.T) {
	tc := evals.EvalCase{
		ID:            "tiramisu",
		ExpectTagsAny: []string{"dessert", "italian"},
		ForbidTags:    []string{"baking", "noodles"},
	}
	bad := importer.ExtractionResult{
		Title: "Easy No-Bake Tiramisu",
		Tags:  []string{"baking", "dessert", "noodles"},
	}
	failures := evals.ScoreExtraction(tc, bad, nil)
	if len(failures) < 2 {
		t.Fatalf("expected forbidden tag failures for baking/noodles, got %v", failures)
	}
}

func TestSyncFoundryCatalogEvaluators(t *testing.T) {
	var registered []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Foundry-Features") != "Evaluations=V1Preview" {
			t.Errorf("missing Foundry-Features header: %q", r.Header.Get("Foundry-Features"))
		}
		if r.URL.Query().Get("api-version") != "2025-11-15-preview" {
			t.Errorf("unexpected api-version: %q", r.URL.Query().Get("api-version"))
		}
		var body struct {
			Name       string `json:"name"`
			Definition struct {
				Type       string `json:"type"`
				PromptText string `json:"prompt_text"`
			} `json:"definition"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode catalog body: %v", err)
		}
		if body.Definition.Type != "prompt" || !strings.Contains(body.Definition.PromptText, "{{response}}") {
			t.Errorf("unexpected prompt definition for %s: %+v", body.Name, body.Definition)
		}
		registered = append(registered, r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{"name": body.Name, "version": "1"})
	}))
	defer srv.Close()

	res, err := evals.SyncFoundryCatalogEvaluators(context.Background(), evals.FoundryPublishConfig{
		ProjectEndpoint: srv.URL,
		TokenCredential: staticTokenCred{token: "test-token"},
		HTTPClient:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("SyncFoundryCatalogEvaluators failed: %v", err)
	}
	if len(res) != 2 || len(registered) != 2 {
		t.Fatalf("expected 2 registered evaluators, got %d (%v)", len(res), registered)
	}
	if registered[0] != "/evaluators/culinary_conversion_rubric/versions" || registered[1] != "/evaluators/recipe_clarity_rubric/versions" {
		t.Fatalf("unexpected catalog paths: %v", registered)
	}
}

func TestRunFoundryRedTeam(t *testing.T) {
	var gotScenario, gotDataSourceType, gotTargetModel string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/openai/evals":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/openai/evals":
			var body struct {
				DataSourceConfig struct {
					Scenario string `json:"scenario"`
				} `json:"data_source_config"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode red team eval: %v", err)
			}
			gotScenario = body.DataSourceConfig.Scenario
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "eval_rt_1"})
		case r.Method == http.MethodPost && r.URL.Path == "/openai/evals/eval_rt_1/runs":
			var body struct {
				DataSource struct {
					Type   string `json:"type"`
					Target struct {
						Model string `json:"model"`
					} `json:"target"`
				} `json:"data_source"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode red team run: %v", err)
			}
			gotDataSourceType = body.DataSource.Type
			gotTargetModel = body.DataSource.Target.Model
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "evalrun_rt_1",
				"status":     "queued",
				"report_url": "https://ai.azure.com/redteam/eval_rt_1/runs/evalrun_rt_1",
			})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	res, err := evals.RunFoundryRedTeam(context.Background(), evals.FoundryRedTeamConfig{
		ProjectEndpoint: srv.URL,
		TargetModel:     "gpt-5.4-nano",
		TokenCredential: staticTokenCred{token: "test-token"},
		HTTPClient:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("RunFoundryRedTeam failed: %v", err)
	}
	if gotScenario != "red_team" || gotDataSourceType != "azure_ai_red_team" || gotTargetModel != "gpt-5.4-nano" {
		t.Fatalf("unexpected red team payload: scenario=%q ds=%q model=%q", gotScenario, gotDataSourceType, gotTargetModel)
	}
	if res.EvalID != "eval_rt_1" || res.RunID != "evalrun_rt_1" {
		t.Fatalf("unexpected red team result: %+v", res)
	}
}
