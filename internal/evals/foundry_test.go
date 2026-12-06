package evals_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/kewalaka/recipe-lab/internal/evals"
)

type staticTokenCred struct{ token string }

func (s staticTokenCred) GetToken(_ context.Context, _ policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: s.token, ExpiresOn: time.Now().Add(time.Hour)}, nil
}

func TestPublishToFoundryCreatesEvalAndRun(t *testing.T) {
	var createdEval bool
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
	if runItems != 2 {
		t.Fatalf("expected 2 run items, got %d", runItems)
	}
	if res.EvalID != "eval_123" || res.RunID != "evalrun_456" {
		t.Fatalf("unexpected publish result: %+v", res)
	}
}
