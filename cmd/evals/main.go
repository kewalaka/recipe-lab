package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kewalaka/recipe-lab/internal/evals"
	"github.com/kewalaka/recipe-lab/internal/importer"
)

func main() {
	var (
		model                  = flag.String("model", envOr("AZURE_OPENAI_FAST_MODEL", importer.DefaultFastModel), "Model deployment or AI Gateway alias to evaluate")
		category               = flag.String("category", "", "Optional category filter: extraction, conversion, experiment, safety")
		concurrency            = flag.Int("concurrency", 4, "Concurrent eval workers")
		outPath                = flag.String("out", "", "Optional path to write JSON eval report")
		foundryProjectEndpoint = flag.String("foundry-project-endpoint", strings.TrimSpace(os.Getenv("AZURE_FOUNDRY_PROJECT_ENDPOINT")), "Optional Microsoft Foundry Project endpoint to publish the eval run")
		timeout                = flag.Duration("timeout", 5*time.Minute, "Overall eval suite timeout")
	)
	flag.Parse()

	endpoint := strings.TrimSpace(os.Getenv("AZURE_OPENAI_ENDPOINT"))
	if endpoint == "" {
		fmt.Fprintln(os.Stderr, "error: AZURE_OPENAI_ENDPOINT is required")
		os.Exit(2)
	}

	extractor, err := importer.NewFoundryExtractor(importer.FoundryConfig{
		Endpoint:   endpoint,
		FastModel:  *model,
		SmartModel: envOr("AZURE_OPENAI_SMART_MODEL", importer.DefaultSmartModel),
		APIKey:     os.Getenv("AZURE_OPENAI_API_KEY"),
		ClientID:   os.Getenv("AZURE_MANAGED_IDENTITY_CLIENT_ID"),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: initialize FoundryExtractor: %v\n", err)
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	report := evals.Run(ctx, extractor, evals.DefaultSuite(), evals.RunOptions{
		Model:       *model,
		Category:    evals.Category(strings.ToLower(strings.TrimSpace(*category))),
		Concurrency: *concurrency,
	})

	printReport(report)

	if *outPath != "" {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: marshal report: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*outPath, data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "error: write report %s: %v\n", *outPath, err)
			os.Exit(1)
		}
		fmt.Printf("\nWrote JSON report to %s\n", *outPath)
	}

	if *foundryProjectEndpoint != "" {
		pub, err := evals.PublishToFoundry(ctx, evals.FoundryPublishConfig{
			ProjectEndpoint: *foundryProjectEndpoint,
			ClientID:        os.Getenv("AZURE_MANAGED_IDENTITY_CLIENT_ID"),
		}, report)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: publish eval run to Foundry: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("\nPublished to Microsoft Foundry: eval=%s run=%s status=%s\n", pub.EvalID, pub.RunID, pub.Status)
		if pub.ReportURL != "" {
			fmt.Printf("Foundry report URL: %s\n", pub.ReportURL)
		}
	}

	if report.Failed > 0 {
		os.Exit(1)
	}
}

func printReport(r evals.Report) {
	fmt.Printf("=== Recipe Lab AI Evals (model=%s) ===\n", r.Model)
	fmt.Printf("Passed: %d/%d (%.1f%%) | Tokens: %d\n\n", r.Passed, r.Total, r.PassRate, r.TotalTokens)
	fmt.Println("By category:")
	for _, cat := range []evals.Category{
		evals.CategoryExtraction,
		evals.CategoryConversion,
		evals.CategoryExperiment,
		evals.CategorySafety,
	} {
		if st, ok := r.ByCategory[cat]; ok {
			fmt.Printf("  %-12s %d/%d passed\n", cat, st.Passed, st.Total)
		}
	}
	fmt.Println("\nCase results:")
	for _, c := range r.Results {
		mark := "PASS"
		if !c.Passed {
			mark = "FAIL"
		}
		fmt.Printf("  [%s] %-32s (%-10s) %4dms  in=%-5d out=%-4d\n",
			mark, c.ID, c.Category, c.LatencyMs, c.InputTokens, c.OutputTokens)
		if c.Error != "" {
			fmt.Printf("         error: %s\n", c.Error)
		}
		for _, f := range c.Failures {
			fmt.Printf("         - %s\n", f)
		}
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
