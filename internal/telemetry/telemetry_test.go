package telemetry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

type fakeTokenCredential struct {
	mu         sync.Mutex
	token      string
	err        error
	lastScopes []string
	calls      int
}

func (f *fakeTokenCredential) GetToken(_ context.Context, opts policy.TokenRequestOptions) (azcore.AccessToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastScopes = append([]string(nil), opts.Scopes...)
	if f.err != nil {
		return azcore.AccessToken{}, f.err
	}
	return azcore.AccessToken{
		Token:     f.token,
		ExpiresOn: time.Now().Add(30 * time.Minute),
	}, nil
}

type recordedRequest struct {
	URL  string
	Auth string
}

type mockRoundTripper struct {
	mu       sync.Mutex
	requests []recordedRequest
}

func (m *mockRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	m.mu.Lock()
	m.requests = append(m.requests, recordedRequest{
		URL:  req.URL.String(),
		Auth: req.Header.Get("Authorization"),
	})
	m.mu.Unlock()

	if req.Body != nil {
		_, _ = io.Copy(io.Discard, req.Body)
		_ = req.Body.Close()
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("{}")),
		Request:    req,
	}, nil
}

func TestSetupNoOpWhenUnconfigured(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "")

	ctx := context.Background()
	p, err := SetupFromEnv(ctx, "recipelab-test")
	if err != nil {
		t.Fatalf("SetupFromEnv returned unexpected error: %v", err)
	}
	if p.Enabled() {
		t.Fatalf("expected Provider.Enabled() == false when no OTLP endpoints are configured")
	}
	if err := p.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown returned unexpected error: %v", err)
	}
}

func TestSetupAzureMonitorEndpointsAttachEntraBearerToken(t *testing.T) {
	ctx := context.Background()
	cred := &fakeTokenCredential{token: "entra-monitor-jwt-token"}
	rt := &mockRoundTripper{}

	tracesURL := "https://dce-prod.australiaeast-1.ingest.monitor.azure.com/dataCollectionRules/dcr-abc/streams/Microsoft-OTLP-Traces/otlp/v1/traces"
	logsURL := "https://dce-prod.australiaeast-1.ingest.monitor.azure.com/dataCollectionRules/dcr-abc/streams/Microsoft-OTLP-Logs/otlp/v1/logs"

	p, err := Setup(ctx, Config{
		ServiceName:    "recipelab",
		TracesEndpoint: tracesURL,
		LogsEndpoint:   logsURL,
		Credential:     cred,
		HTTPClient:     &http.Client{Transport: rt},
	})
	if err != nil {
		t.Fatalf("Setup failed: %v", err)
	}
	if !p.Enabled() {
		t.Fatalf("expected Provider.Enabled() == true")
	}

	var logBuf bytes.Buffer
	logger := slog.New(p.WrapSlogHandler(slog.NewJSONHandler(&logBuf, nil)))

	tracer := p.TracerProvider().Tracer("test")
	spanCtx, span := tracer.Start(ctx, "test-span")
	logger.InfoContext(spanCtx, "hello telemetry")
	span.End()

	if err := p.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}

	rt.mu.Lock()
	reqs := append([]recordedRequest(nil), rt.requests...)
	rt.mu.Unlock()

	if len(reqs) < 2 {
		t.Fatalf("expected at least 2 OTLP export requests (traces + logs), got %d: %+v", len(reqs), reqs)
	}
	for _, r := range reqs {
		if r.Auth != "Bearer entra-monitor-jwt-token" {
			t.Fatalf("expected Authorization header 'Bearer entra-monitor-jwt-token' on %s, got %q", r.URL, r.Auth)
		}
	}

	cred.mu.Lock()
	scopes := append([]string(nil), cred.lastScopes...)
	cred.mu.Unlock()
	if len(scopes) != 1 || scopes[0] != AzureMonitorScope {
		t.Fatalf("expected token scope %q, got %v", AzureMonitorScope, scopes)
	}

	// Verify local slog output also received trace_id and span_id enrichment
	logOutput := logBuf.String()
	if !strings.Contains(logOutput, `"trace_id"`) || !strings.Contains(logOutput, `"span_id"`) {
		t.Fatalf("expected slog JSON output to contain trace_id and span_id, got: %s", logOutput)
	}
}

func TestAzureMonitorRoundTripperFailsClosedOnCredentialError(t *testing.T) {
	cred := &fakeTokenCredential{err: errors.New("managed identity unavailable")}
	base := &mockRoundTripper{}
	rt := NewAzureMonitorRoundTripper(base, cred)

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"https://dce.ingest.monitor.azure.com/dataCollectionRules/dcr/streams/Microsoft-OTLP-Traces/otlp/v1/traces",
		strings.NewReader("{}"),
	)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	if _, err := rt.RoundTrip(req); err == nil {
		t.Fatalf("expected RoundTrip to fail closed when token credential returns an error")
	}
	if len(base.requests) != 0 {
		t.Fatalf("expected 0 upstream requests when token acquisition fails, got %d", len(base.requests))
	}

	// Also verify non-HTTPS and non-Azure Monitor destinations are rejected before token acquisition.
	validCred := &fakeTokenCredential{token: "secret-entra-token"}
	strictRT := NewAzureMonitorRoundTripper(base, validCred)
	for _, unsafeURL := range []string{
		"http://dce.ingest.monitor.azure.com/dataCollectionRules/dcr/streams/Microsoft-OTLP-Traces/otlp/v1/traces",
		"https://attacker.example.com/otlp/v1/traces",
	} {
		unsafeReq, err := http.NewRequestWithContext(context.Background(), http.MethodPost, unsafeURL, strings.NewReader("{}"))
		if err != nil {
			t.Fatalf("new unsafe request %q: %v", unsafeURL, err)
		}
		if _, err := strictRT.RoundTrip(unsafeReq); err == nil {
			t.Fatalf("expected RoundTrip to reject unsafe destination %q", unsafeURL)
		}
	}
	if validCred.calls != 0 || len(base.requests) != 0 {
		t.Fatalf("expected 0 token acquisitions and 0 upstream requests for unsafe destinations, got calls=%d reqs=%d", validCred.calls, len(base.requests))
	}
}

func TestSetupNonAzureEndpointDoesNotRequireAzureAuth(t *testing.T) {
	ctx := context.Background()
	rt := &mockRoundTripper{}

	p, err := Setup(ctx, Config{
		ServiceName:  "recipelab-local",
		BaseEndpoint: "http://collector.local:4318",
		HTTPClient:   &http.Client{Transport: rt},
	})
	if err != nil {
		t.Fatalf("Setup with non-Azure collector failed: %v", err)
	}
	tracer := p.TracerProvider().Tracer("test")
	_, span := tracer.Start(ctx, "local-span")
	span.End()

	if err := p.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}

	rt.mu.Lock()
	reqs := append([]recordedRequest(nil), rt.requests...)
	rt.mu.Unlock()
	if len(reqs) == 0 {
		t.Fatalf("expected export requests to local collector")
	}
	for _, r := range reqs {
		if r.Auth != "" {
			t.Fatalf("expected empty Authorization header for non-Azure collector %s, got %q", r.URL, r.Auth)
		}
	}
}

func TestRecordGenAIMetricsStrictlyLowCardinality(t *testing.T) {
	ctx := WithEndUserID(context.Background(), "2f9e2b60-7a1c-5b3f-9d82-112233445566")

	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	defer func() { _ = mp.Shutdown(ctx) }()

	meter := mp.Meter("recipelab-test")
	RecordGenAIMetrics(ctx, meter, GenAIMetricRecord{
		Model:           "gpt-5-mini",
		Operation:       OperationImport,
		Status:          StatusOK,
		InputTokens:     420,
		OutputTokens:    180,
		DurationSeconds: 0.85,
	})

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		t.Fatalf("Collect failed: %v", err)
	}

	allowedDurationKeys := map[attribute.Key]bool{
		attribute.Key("model"):     true,
		attribute.Key("operation"): true,
		attribute.Key("status"):    true,
	}
	allowedTokenKeys := map[attribute.Key]bool{
		attribute.Key("model"):             true,
		attribute.Key("operation"):         true,
		attribute.Key("status"):            true,
		attribute.Key("gen_ai.token.type"): true,
	}

	foundMetrics := map[string]bool{}
	tokenByType := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			foundMetrics[m.Name] = true
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, dp := range data.DataPoints {
					assertLowCardinalityAttrs(t, m.Name, dp.Attributes, allowedTokenKeys)
					tokType, ok := dp.Attributes.Value(attribute.Key("gen_ai.token.type"))
					if !ok {
						t.Fatalf("expected gen_ai.token.type attribute on %s", m.Name)
					}
					tokenByType[tokType.AsString()] = dp.Value
				}
			case metricdata.Histogram[float64]:
				for _, dp := range data.DataPoints {
					assertLowCardinalityAttrs(t, m.Name, dp.Attributes, allowedDurationKeys)
				}
			}
		}
	}

	if tokenByType["input"] != 420 || tokenByType["output"] != 180 {
		t.Fatalf("expected separate input=420 and output=180 token observations, got %+v", tokenByType)
	}

	if !foundMetrics[MetricGenAITokenUsage] || !foundMetrics[MetricGenAIOperationDuration] {
		t.Fatalf("expected metrics %q and %q, got %+v", MetricGenAITokenUsage, MetricGenAIOperationDuration, foundMetrics)
	}
}

func assertLowCardinalityAttrs(t *testing.T, metricName string, set attribute.Set, allowed map[attribute.Key]bool) {
	t.Helper()
	for _, kv := range set.ToSlice() {
		if kv.Key == AttrEndUserID || string(kv.Key) == "enduser.id" {
			t.Fatalf("metric %q MUST NOT contain high-cardinality attribute enduser.id", metricName)
		}
		if !allowed[kv.Key] {
			t.Fatalf("metric %q has unexpected attribute %q=%v (only model, operation, status allowed)", metricName, kv.Key, kv.Value.Emit())
		}
	}
}
