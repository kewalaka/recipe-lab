package evals

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
)

const (
	foundryTokenScope = "https://ai.azure.com/.default"
	defaultEvalName   = "Recipe Lab AI Evals"
)

// FoundryPublishConfig configures publishing an eval Report to a Microsoft Foundry Project.
type FoundryPublishConfig struct {
	ProjectEndpoint string // e.g. https://aif-recipelab-xxx.services.ai.azure.com/api/projects/recipelab
	EvalName        string // defaults to "Recipe Lab AI Evals"
	RunName         string // optional; defaults to "<model> (<passed>/<total>)"
	ClientID        string // optional managed identity client ID
	TokenCredential azcore.TokenCredential
	HTTPClient      *http.Client
}

// FoundryPublishResult describes the created Foundry evaluation run.
type FoundryPublishResult struct {
	EvalID    string `json:"eval_id"`
	RunID     string `json:"run_id"`
	Status    string `json:"status"`
	ReportURL string `json:"report_url,omitempty"`
}

// PublishToFoundry creates (or reuses) a Foundry Project evaluation and submits a run
// containing every case result from report so it is visible in the Microsoft Foundry portal.
func PublishToFoundry(ctx context.Context, cfg FoundryPublishConfig, report Report) (FoundryPublishResult, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.ProjectEndpoint), "/")
	if baseURL == "" {
		return FoundryPublishResult{}, fmt.Errorf("foundry project endpoint is required")
	}

	cred := cfg.TokenCredential
	if cred == nil {
		var err error
		if clientID := strings.TrimSpace(cfg.ClientID); clientID != "" {
			cred, err = azidentity.NewManagedIdentityCredential(&azidentity.ManagedIdentityCredentialOptions{
				ID: azidentity.ClientID(clientID),
			})
		} else {
			cred, err = azidentity.NewDefaultAzureCredential(nil)
		}
		if err != nil {
			return FoundryPublishResult{}, fmt.Errorf("initialize Azure credential: %w", err)
		}
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}

	tk, err := cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{foundryTokenScope}})
	if err != nil {
		return FoundryPublishResult{}, fmt.Errorf("acquire Foundry token: %w", err)
	}

	evalName := strings.TrimSpace(cfg.EvalName)
	if evalName == "" {
		evalName = defaultEvalName
	}

	evalID, err := findOrCreateFoundryEval(ctx, httpClient, baseURL, tk.Token, evalName)
	if err != nil {
		return FoundryPublishResult{}, err
	}

	runName := strings.TrimSpace(cfg.RunName)
	if runName == "" {
		runName = fmt.Sprintf("%s (%d/%d passed)", report.Model, report.Passed, report.Total)
	}

	content := make([]map[string]any, 0, len(report.Results))
	for _, r := range report.Results {
		status := "pass"
		if !r.Passed {
			status = "fail"
		}
		failures := strings.Join(r.Failures, "; ")
		if r.Error != "" {
			if failures != "" {
				failures += "; "
			}
			failures += r.Error
		}
		content = append(content, map[string]any{
			"item": map[string]any{
				"case_id":    r.ID,
				"category":   string(r.Category),
				"kind":       string(r.Kind),
				"model":      r.Model,
				"status":     status,
				"latency_ms": r.LatencyMs,
				"tokens":     r.InputTokens + r.OutputTokens,
				"failures":   failures,
			},
		})
	}

	runBody := map[string]any{
		"name": runName,
		"metadata": map[string]string{
			"model":     report.Model,
			"pass_rate": fmt.Sprintf("%.1f%%", report.PassRate),
			"passed":    fmt.Sprintf("%d", report.Passed),
			"total":     fmt.Sprintf("%d", report.Total),
		},
		"data_source": map[string]any{
			"type": "jsonl",
			"source": map[string]any{
				"type":    "file_content",
				"content": content,
			},
		},
	}

	var runResp struct {
		ID        string `json:"id"`
		Status    string `json:"status"`
		ReportURL string `json:"report_url"`
	}
	if err := foundryJSONRequest(ctx, httpClient, http.MethodPost, baseURL+"/openai/v1/evals/"+evalID+"/runs", tk.Token, runBody, &runResp); err != nil {
		return FoundryPublishResult{}, fmt.Errorf("create Foundry eval run: %w", err)
	}

	return FoundryPublishResult{
		EvalID:    evalID,
		RunID:     runResp.ID,
		Status:    runResp.Status,
		ReportURL: runResp.ReportURL,
	}, nil
}

func findOrCreateFoundryEval(ctx context.Context, client *http.Client, baseURL, token, evalName string) (string, error) {
	var listResp struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := foundryJSONRequest(ctx, client, http.MethodGet, baseURL+"/openai/v1/evals?limit=50&order=desc", token, nil, &listResp); err == nil {
		for _, ev := range listResp.Data {
			if ev.Name == evalName && ev.ID != "" {
				return ev.ID, nil
			}
		}
	}

	createBody := map[string]any{
		"name": evalName,
		"data_source_config": map[string]any{
			"type": "custom",
			"item_schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"case_id":    map[string]any{"type": "string"},
					"category":   map[string]any{"type": "string"},
					"kind":       map[string]any{"type": "string"},
					"model":      map[string]any{"type": "string"},
					"status":     map[string]any{"type": "string"},
					"latency_ms": map[string]any{"type": "integer"},
					"tokens":     map[string]any{"type": "integer"},
					"failures":   map[string]any{"type": "string"},
				},
				"required": []string{"case_id", "category", "status"},
			},
		},
		"testing_criteria": []map[string]any{
			{
				"type":      "string_check",
				"name":      "go_eval_suite_pass",
				"input":     "{{item.status}}",
				"operation": "eq",
				"reference": "pass",
			},
		},
	}

	var createResp struct {
		ID string `json:"id"`
	}
	if err := foundryJSONRequest(ctx, client, http.MethodPost, baseURL+"/openai/v1/evals", token, createBody, &createResp); err != nil {
		return "", fmt.Errorf("create Foundry eval: %w", err)
	}
	return createResp.ID, nil
}

func foundryJSONRequest(ctx context.Context, client *http.Client, method, url, token string, body any, out any) error {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
