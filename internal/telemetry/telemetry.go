package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const (
	// DefaultServiceName is used when OTEL_SERVICE_NAME is not provided.
	DefaultServiceName = "recipelab"

	// AzureMonitorScope is the Entra ID token scope required by Azure Monitor OTLP ingestion endpoints.
	AzureMonitorScope = "https://monitor.azure.com/.default"

	azureMonitorHostSuffix = ".ingest.monitor.azure.com"
)

// OpenTelemetry GenAI semantic convention and user attribution attribute keys.
const (
	AttrGenAISystem                = attribute.Key("gen_ai.system")
	AttrGenAIOperationName         = attribute.Key("gen_ai.operation.name")
	AttrGenAIRequestModel          = attribute.Key("gen_ai.request.model")
	AttrGenAIResponseModel         = attribute.Key("gen_ai.response.model")
	AttrGenAIUsageInputTokens      = attribute.Key("gen_ai.usage.input_tokens")
	AttrGenAIUsageOutputTokens     = attribute.Key("gen_ai.usage.output_tokens")
	AttrGenAIResponseFinishReasons = attribute.Key("gen_ai.response.finish_reasons")
	AttrEndUserID                  = attribute.Key("enduser.id")
)

// Allowed low-cardinality values for the GenAI metric "operation" dimension.
const (
	OperationImport     = "import"
	OperationExperiment = "experiment"
	OperationSeed       = "seed"
)

// Allowed low-cardinality values for the GenAI metric "status" dimension.
const (
	StatusOK    = "ok"
	StatusError = "error"
)

// Metric instrument names.
const (
	MetricGenAITokenUsage        = "gen_ai.client.token.usage"
	MetricGenAIOperationDuration = "gen_ai.client.operation.duration"
)

// Config controls OpenTelemetry initialization. When fields are empty, SetupFromEnv
// populates them from standard OTEL_* environment variables.
type Config struct {
	ServiceName     string
	BaseEndpoint    string
	TracesEndpoint  string
	LogsEndpoint    string
	MetricsEndpoint string
	AzureClientID   string
	Credential      azcore.TokenCredential
	HTTPClient      *http.Client
}

// ConfigFromEnv builds a Config from environment variables, falling back to defaultServiceName
// when OTEL_SERVICE_NAME is unset.
func ConfigFromEnv(defaultServiceName string) Config {
	serviceName := strings.TrimSpace(os.Getenv("OTEL_SERVICE_NAME"))
	if serviceName == "" {
		serviceName = strings.TrimSpace(defaultServiceName)
	}
	if serviceName == "" {
		serviceName = DefaultServiceName
	}

	return Config{
		ServiceName:     serviceName,
		BaseEndpoint:    strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")),
		TracesEndpoint:  strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")),
		LogsEndpoint:    strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT")),
		MetricsEndpoint: strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT")),
		AzureClientID:   strings.TrimSpace(os.Getenv("AZURE_CLIENT_ID")),
	}
}

// Provider holds initialized OpenTelemetry SDK providers and exposes a unified Shutdown hook.
type Provider struct {
	serviceName    string
	enabled        bool
	tracerProvider *sdktrace.TracerProvider
	loggerProvider *sdklog.LoggerProvider
	meterProvider  *sdkmetric.MeterProvider
	propagator     propagation.TextMapPropagator
}

// Enabled reports whether any OTLP exporter was configured.
func (p *Provider) Enabled() bool {
	return p != nil && p.enabled
}

// TracerProvider returns the configured SDK TracerProvider, or the global TracerProvider if nil.
func (p *Provider) TracerProvider() trace.TracerProvider {
	if p != nil && p.tracerProvider != nil {
		return p.tracerProvider
	}
	return otel.GetTracerProvider()
}

// MeterProvider returns the configured SDK MeterProvider, or the global MeterProvider if nil.
func (p *Provider) MeterProvider() metric.MeterProvider {
	if p != nil && p.meterProvider != nil {
		return p.meterProvider
	}
	return otel.GetMeterProvider()
}

// LoggerProvider returns the configured SDK LoggerProvider (may be nil when log export is not enabled).
func (p *Provider) LoggerProvider() *sdklog.LoggerProvider {
	if p == nil {
		return nil
	}
	return p.loggerProvider
}

// WrapSlogHandler wraps base so log records are enriched with trace_id/span_id from context
// and bridged to the OTel LoggerProvider when OTLP log export is active.
func (p *Provider) WrapSlogHandler(base slog.Handler) slog.Handler {
	if base == nil {
		base = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	}
	var handlers []slog.Handler
	handlers = append(handlers, &traceContextSlogHandler{next: base})
	if p != nil && p.loggerProvider != nil {
		name := p.serviceName
		if name == "" {
			name = DefaultServiceName
		}
		handlers = append(handlers, otelslog.NewHandler(name, otelslog.WithLoggerProvider(p.loggerProvider)))
	}
	if len(handlers) == 1 {
		return handlers[0]
	}
	return &fanoutSlogHandler{handlers: handlers}
}

// Shutdown flushes and shuts down all active OpenTelemetry providers.
func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil || !p.enabled {
		return nil
	}
	var errs []error
	if p.tracerProvider != nil {
		if err := p.tracerProvider.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown tracer provider: %w", err))
		}
	}
	if p.meterProvider != nil {
		if err := p.meterProvider.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown meter provider: %w", err))
		}
	}
	if p.loggerProvider != nil {
		if err := p.loggerProvider.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown logger provider: %w", err))
		}
	}
	return errors.Join(errs...)
}

// NewPropagator returns the composite W3C TraceContext + Baggage propagator.
func NewPropagator() propagation.TextMapPropagator {
	return propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	)
}

// SetupFromEnv initializes OpenTelemetry from environment variables.
// When no OTLP endpoint environment variables are set, it configures the W3C propagator
// and returns a zero-overhead no-op Provider.
func SetupFromEnv(ctx context.Context, defaultServiceName string) (*Provider, error) {
	return Setup(ctx, ConfigFromEnv(defaultServiceName))
}

// Setup initializes OpenTelemetry traces, logs, and metrics according to cfg.
// When no OTLP endpoints are configured, Setup installs the W3C propagator and returns
// a no-op Provider that makes zero network calls.
func Setup(ctx context.Context, cfg Config) (*Provider, error) {
	serviceName := strings.TrimSpace(cfg.ServiceName)
	if serviceName == "" {
		serviceName = DefaultServiceName
	}

	prop := NewPropagator()
	otel.SetTextMapPropagator(prop)

	tracesEndpoint, logsEndpoint, metricsEndpoint, err := resolveEndpoints(cfg)
	if err != nil {
		return nil, err
	}

	if tracesEndpoint == "" && logsEndpoint == "" && metricsEndpoint == "" {
		return &Provider{
			serviceName: serviceName,
			enabled:     false,
			propagator:  prop,
		}, nil
	}

	res, err := resource.Merge(
		resource.Default(),
		resource.NewSchemaless(attribute.String("service.name", serviceName)),
	)
	if err != nil {
		return nil, fmt.Errorf("telemetry: build resource: %w", err)
	}

	var cred azcore.TokenCredential
	if IsAzureMonitorEndpoint(tracesEndpoint) || IsAzureMonitorEndpoint(logsEndpoint) || IsAzureMonitorEndpoint(metricsEndpoint) {
		cred = cfg.Credential
		if cred == nil {
			cred, err = newAzureMonitorCredential(cfg.AzureClientID)
			if err != nil {
				return nil, err
			}
		}
	}

	provider := &Provider{
		serviceName: serviceName,
		enabled:     true,
		propagator:  prop,
	}

	if tracesEndpoint != "" {
		httpClient := buildOTLPHTTPClient(cfg.HTTPClient, tracesEndpoint, cred)
		traceExp, err := otlptracehttp.New(
			ctx,
			otlptracehttp.WithEndpointURL(tracesEndpoint),
			otlptracehttp.WithHTTPClient(httpClient),
		)
		if err != nil {
			return nil, fmt.Errorf("telemetry: create OTLP trace exporter: %w", err)
		}
		tp := sdktrace.NewTracerProvider(
			sdktrace.WithResource(res),
			sdktrace.WithBatcher(traceExp),
		)
		provider.tracerProvider = tp
		otel.SetTracerProvider(tp)
	}

	if logsEndpoint != "" {
		httpClient := buildOTLPHTTPClient(cfg.HTTPClient, logsEndpoint, cred)
		logExp, err := otlploghttp.New(
			ctx,
			otlploghttp.WithEndpointURL(logsEndpoint),
			otlploghttp.WithHTTPClient(httpClient),
		)
		if err != nil {
			_ = provider.Shutdown(ctx)
			return nil, fmt.Errorf("telemetry: create OTLP log exporter: %w", err)
		}
		lp := sdklog.NewLoggerProvider(
			sdklog.WithResource(res),
			sdklog.WithProcessor(sdklog.NewBatchProcessor(logExp)),
		)
		provider.loggerProvider = lp
		global.SetLoggerProvider(lp)
	}

	if metricsEndpoint != "" {
		httpClient := buildOTLPHTTPClient(cfg.HTTPClient, metricsEndpoint, cred)
		metricExp, err := otlpmetrichttp.New(
			ctx,
			otlpmetrichttp.WithEndpointURL(metricsEndpoint),
			otlpmetrichttp.WithHTTPClient(httpClient),
		)
		if err != nil {
			_ = provider.Shutdown(ctx)
			return nil, fmt.Errorf("telemetry: create OTLP metric exporter: %w", err)
		}
		mp := sdkmetric.NewMeterProvider(
			sdkmetric.WithResource(res),
			sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp)),
		)
		provider.meterProvider = mp
		otel.SetMeterProvider(mp)
	}

	return provider, nil
}

func resolveEndpoints(cfg Config) (tracesURL, logsURL, metricsURL string, err error) {
	base := strings.TrimSpace(cfg.BaseEndpoint)
	tracesURL = strings.TrimSpace(cfg.TracesEndpoint)
	logsURL = strings.TrimSpace(cfg.LogsEndpoint)
	metricsURL = strings.TrimSpace(cfg.MetricsEndpoint)

	if base != "" {
		parsedBase, parseErr := validateEndpointURL("OTEL_EXPORTER_OTLP_ENDPOINT", base)
		if parseErr != nil {
			return "", "", "", parseErr
		}
		trimmedBase := strings.TrimRight(parsedBase.String(), "/")
		if tracesURL == "" {
			tracesURL = trimmedBase + "/v1/traces"
		}
		if logsURL == "" {
			logsURL = trimmedBase + "/v1/logs"
		}
		if metricsURL == "" {
			metricsURL = trimmedBase + "/v1/metrics"
		}
	}

	if tracesURL != "" {
		if _, err := validateEndpointURL("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", tracesURL); err != nil {
			return "", "", "", err
		}
	}
	if logsURL != "" {
		if _, err := validateEndpointURL("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", logsURL); err != nil {
			return "", "", "", err
		}
	}
	if metricsURL != "" {
		if _, err := validateEndpointURL("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", metricsURL); err != nil {
			return "", "", "", err
		}
	}

	return tracesURL, logsURL, metricsURL, nil
}

func validateEndpointURL(envName, raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("telemetry: invalid %s %q: must be a full http/https URL", envName, raw)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("telemetry: invalid %s scheme %q: must be http or https", envName, parsed.Scheme)
	}
	if isAzureMonitorHost(parsed.Hostname()) && scheme != "https" {
		return nil, fmt.Errorf("telemetry: invalid %s %q: Azure Monitor endpoints must use https", envName, raw)
	}
	return parsed, nil
}

func isAzureMonitorHost(host string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(host)), azureMonitorHostSuffix)
}

// IsAzureMonitorEndpoint reports whether endpointURL targets an HTTPS Azure Monitor Data Collection Endpoint
// (https://*.ingest.monitor.azure.com).
func IsAzureMonitorEndpoint(endpointURL string) bool {
	if strings.TrimSpace(endpointURL) == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(endpointURL))
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Scheme, "https") && isAzureMonitorHost(u.Hostname())
}

func newAzureMonitorCredential(clientID string) (azcore.TokenCredential, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID != "" {
		cred, err := azidentity.NewManagedIdentityCredential(&azidentity.ManagedIdentityCredentialOptions{
			ID: azidentity.ClientID(clientID),
		})
		if err != nil {
			return nil, fmt.Errorf("telemetry: create managed identity credential for Azure Monitor: %w", err)
		}
		return cred, nil
	}
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("telemetry: create default azure credential for Azure Monitor: %w", err)
	}
	return cred, nil
}

func buildOTLPHTTPClient(baseClient *http.Client, endpointURL string, cred azcore.TokenCredential) *http.Client {
	var clientCopy http.Client
	if baseClient != nil {
		clientCopy = *baseClient
	}
	if clientCopy.Timeout <= 0 {
		clientCopy.Timeout = 15 * time.Second
	}
	var baseTransport http.RoundTripper = http.DefaultTransport
	if clientCopy.Transport != nil {
		baseTransport = clientCopy.Transport
	}

	transport := baseTransport
	if IsAzureMonitorEndpoint(endpointURL) && cred != nil {
		transport = NewAzureMonitorRoundTripper(baseTransport, cred)
	}
	clientCopy.Transport = transport

	return &clientCopy
}

// azureMonitorRoundTripper injects Entra ID Bearer tokens for https://monitor.azure.com/.default
// on requests sent to *.ingest.monitor.azure.com endpoints.
type azureMonitorRoundTripper struct {
	base        http.RoundTripper
	cred        azcore.TokenCredential
	mu          sync.Mutex
	cachedToken azcore.AccessToken
}

// NewAzureMonitorRoundTripper wraps base with dynamic Entra ID bearer token injection for Azure Monitor OTLP ingestion.
func NewAzureMonitorRoundTripper(base http.RoundTripper, cred azcore.TokenCredential) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &azureMonitorRoundTripper{
		base: base,
		cred: cred,
	}
}

func (rt *azureMonitorRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, errors.New("telemetry: nil http request")
	}
	if req.URL == nil || !strings.EqualFold(req.URL.Scheme, "https") || !isAzureMonitorHost(req.URL.Hostname()) {
		return nil, errors.New("telemetry: refusing to attach Azure Monitor bearer token to non-HTTPS or non-Azure Monitor destination")
	}
	if rt.cred == nil {
		return nil, errors.New("telemetry: missing Azure credential for Azure Monitor OTLP export")
	}

	token, err := rt.getToken(req.Context())
	if err != nil {
		return nil, fmt.Errorf("telemetry: acquire Azure Monitor bearer token: %w", err)
	}

	cloned := req.Clone(req.Context())
	cloned.Header.Set("Authorization", "Bearer "+token)
	return rt.base.RoundTrip(cloned)
}

func (rt *azureMonitorRoundTripper) getToken(ctx context.Context) (string, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	now := time.Now()
	if rt.cachedToken.Token != "" && rt.cachedToken.ExpiresOn.After(now.Add(2*time.Minute)) {
		return rt.cachedToken.Token, nil
	}

	tok, err := rt.cred.GetToken(ctx, policy.TokenRequestOptions{
		Scopes: []string{AzureMonitorScope},
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(tok.Token) == "" {
		return "", errors.New("empty bearer token returned by credential")
	}

	rt.cachedToken = tok
	return tok.Token, nil
}

type endUserIDContextKey struct{}
type operationContextKey struct{}

// WithEndUserID stores an opaque user UUID in ctx so downstream spans (such as GenAI client spans)
// can attribute work to enduser.id without exposing PII.
func WithEndUserID(ctx context.Context, opaqueUserID string) context.Context {
	opaqueUserID = strings.TrimSpace(opaqueUserID)
	if opaqueUserID == "" {
		return ctx
	}
	return context.WithValue(ctx, endUserIDContextKey{}, opaqueUserID)
}

// EndUserIDFromContext retrieves the opaque user UUID from ctx, or returns "" if none is present.
func EndUserIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	val, _ := ctx.Value(endUserIDContextKey{}).(string)
	return strings.TrimSpace(val)
}

// SetEndUserIDOnSpan attaches the enduser.id attribute to span when opaqueUserID is non-empty.
func SetEndUserIDOnSpan(span trace.Span, opaqueUserID string) {
	opaqueUserID = strings.TrimSpace(opaqueUserID)
	if span == nil || opaqueUserID == "" {
		return
	}
	span.SetAttributes(AttrEndUserID.String(opaqueUserID))
}

// WithOperation tags ctx with a low-cardinality GenAI operation name ("import", "experiment", or "seed").
func WithOperation(ctx context.Context, operation string) context.Context {
	operation = normalizeOperation(operation)
	return context.WithValue(ctx, operationContextKey{}, operation)
}

// OperationFromContext returns the low-cardinality operation stored in ctx, or normalized fallback.
func OperationFromContext(ctx context.Context, fallback string) string {
	if ctx != nil {
		if val, ok := ctx.Value(operationContextKey{}).(string); ok && strings.TrimSpace(val) != "" {
			return normalizeOperation(val)
		}
	}
	return normalizeOperation(fallback)
}

func normalizeOperation(op string) string {
	switch strings.ToLower(strings.TrimSpace(op)) {
	case OperationImport:
		return OperationImport
	case OperationExperiment:
		return OperationExperiment
	case OperationSeed:
		return OperationSeed
	default:
		return OperationImport
	}
}

func normalizeStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case StatusOK:
		return StatusOK
	default:
		return StatusError
	}
}

// GenAIMetricRecord holds values for recording strictly low-cardinality GenAI client metrics.
type GenAIMetricRecord struct {
	Model           string
	Operation       string
	Status          string
	InputTokens     int64
	OutputTokens    int64
	DurationSeconds float64
}

// RecordGenAIMetrics records GenAI token usage and operation duration with strictly low-cardinality
// attributes: {model, operation, status} (plus gen_ai.token.type="input"|"output" on token usage).
// High-cardinality identifiers such as enduser.id are never attached to metrics.
func RecordGenAIMetrics(ctx context.Context, meter metric.Meter, rec GenAIMetricRecord) {
	if meter == nil {
		meter = otel.GetMeterProvider().Meter(DefaultServiceName)
	}

	modelName := strings.TrimSpace(rec.Model)
	if modelName == "" {
		modelName = "unknown"
	}
	opName := normalizeOperation(rec.Operation)
	statusName := normalizeStatus(rec.Status)

	baseAttrs := metric.WithAttributeSet(attribute.NewSet(
		attribute.String("model", modelName),
		attribute.String("operation", opName),
		attribute.String("status", statusName),
	))

	inputTokens := rec.InputTokens
	if inputTokens < 0 {
		inputTokens = 0
	}
	outputTokens := rec.OutputTokens
	if outputTokens < 0 {
		outputTokens = 0
	}
	if tokenCounter, err := meter.Int64Counter(
		MetricGenAITokenUsage,
		metric.WithDescription("Input and output tokens consumed by GenAI client operations"),
		metric.WithUnit("{token}"),
	); err == nil {
		inputAttrs := metric.WithAttributeSet(attribute.NewSet(
			attribute.String("model", modelName),
			attribute.String("operation", opName),
			attribute.String("status", statusName),
			attribute.String("gen_ai.token.type", "input"),
		))
		outputAttrs := metric.WithAttributeSet(attribute.NewSet(
			attribute.String("model", modelName),
			attribute.String("operation", opName),
			attribute.String("status", statusName),
			attribute.String("gen_ai.token.type", "output"),
		))
		tokenCounter.Add(ctx, inputTokens, inputAttrs)
		tokenCounter.Add(ctx, outputTokens, outputAttrs)
	}

	duration := rec.DurationSeconds
	if duration < 0 {
		duration = 0
	}
	if durationHist, err := meter.Float64Histogram(
		MetricGenAIOperationDuration,
		metric.WithDescription("Duration of GenAI client operations in seconds"),
		metric.WithUnit("s"),
	); err == nil {
		durationHist.Record(ctx, duration, baseAttrs)
	}
}

type traceContextSlogHandler struct {
	next slog.Handler
}

func (h *traceContextSlogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *traceContextSlogHandler) Handle(ctx context.Context, record slog.Record) error {
	if ctx != nil {
		spanCtx := trace.SpanContextFromContext(ctx)
		if spanCtx.IsValid() {
			cloned := record.Clone()
			cloned.AddAttrs(
				slog.String("trace_id", spanCtx.TraceID().String()),
				slog.String("span_id", spanCtx.SpanID().String()),
			)
			return h.next.Handle(ctx, cloned)
		}
	}
	return h.next.Handle(ctx, record)
}

func (h *traceContextSlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &traceContextSlogHandler{next: h.next.WithAttrs(attrs)}
}

func (h *traceContextSlogHandler) WithGroup(name string) slog.Handler {
	return &traceContextSlogHandler{next: h.next.WithGroup(name)}
}

type fanoutSlogHandler struct {
	handlers []slog.Handler
}

func (f *fanoutSlogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, h := range f.handlers {
		if h.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (f *fanoutSlogHandler) Handle(ctx context.Context, record slog.Record) error {
	var errs []error
	for _, h := range f.handlers {
		if h.Enabled(ctx, record.Level) {
			if err := h.Handle(ctx, record.Clone()); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (f *fanoutSlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := make([]slog.Handler, len(f.handlers))
	for i, h := range f.handlers {
		next[i] = h.WithAttrs(attrs)
	}
	return &fanoutSlogHandler{handlers: next}
}

func (f *fanoutSlogHandler) WithGroup(name string) slog.Handler {
	next := make([]slog.Handler, len(f.handlers))
	for i, h := range f.handlers {
		next[i] = h.WithGroup(name)
	}
	return &fanoutSlogHandler{handlers: next}
}
