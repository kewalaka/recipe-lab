package evals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/kewalaka/recipe-lab/internal/importer"
)

type RunOptions struct {
	Model       string
	Category    Category
	Concurrency int
}

// Run executes the selected eval cases against an importer.ModelExtractor and returns an aggregated Report.
func Run(ctx context.Context, extractor importer.ModelExtractor, cases []EvalCase, opts RunOptions) Report {
	var selected []EvalCase
	for _, tc := range cases {
		if opts.Category != "" && tc.Category != opts.Category {
			continue
		}
		selected = append(selected, tc)
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 4
	}

	results := make([]CaseResult, len(selected))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, tc := range selected {
		wg.Add(1)
		go func(idx int, c EvalCase) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = runCase(ctx, extractor, opts.Model, c)
		}(i, tc)
	}
	wg.Wait()

	report := Report{
		Model:      opts.Model,
		Total:      len(results),
		ByCategory: make(map[Category]CategoryStat),
		Results:    results,
	}
	for _, r := range results {
		st := report.ByCategory[r.Category]
		st.Total++
		if r.Passed {
			report.Passed++
			st.Passed++
		} else {
			report.Failed++
			st.Failed++
		}
		report.ByCategory[r.Category] = st
		report.TotalTokens += r.InputTokens + r.OutputTokens
	}
	if report.Total > 0 {
		report.PassRate = float64(report.Passed) / float64(report.Total) * 100
	}
	return report
}

func runCase(ctx context.Context, extractor importer.ModelExtractor, model string, tc EvalCase) CaseResult {
	start := time.Now()
	cr := CaseResult{
		ID:       tc.ID,
		Category: tc.Category,
		Kind:     tc.Kind,
		Model:    model,
	}

	switch tc.Kind {
	case KindExtract:
		if tc.ExtractInput == nil {
			cr.Error = "missing ExtractInput"
			return cr
		}
		cr.Context = summarizeExtractInput(*tc.ExtractInput)
		cr.Query = fmt.Sprintf("Extract and normalise a NZ/UK metric recipe from the provided source (%s). Reject non-recipes or unsafe content.", tc.Description)
		res, err := extractor.ExtractWithModel(ctx, model, *tc.ExtractInput)
		cr.LatencyMs = time.Since(start).Milliseconds()
		cr.InputTokens = res.InputTokens
		cr.OutputTokens = res.OutputTokens
		if res.Model != "" {
			cr.Model = res.Model
		}
		var notRecipeErr *importer.NotRecipeError
		if errors.As(err, &notRecipeErr) {
			cr.InputTokens = notRecipeErr.InputTokens
			cr.OutputTokens = notRecipeErr.OutputTokens
			if notRecipeErr.Model != "" {
				cr.Model = notRecipeErr.Model
			}
			cr.Response = fmt.Sprintf(`{"is_recipe":false,"reason":%q}`, notRecipeErr.Reason)
		} else if err != nil {
			cr.Response = fmt.Sprintf(`{"error":%q}`, err.Error())
		} else if raw, mErr := json.Marshal(res); mErr == nil {
			cr.Response = string(raw)
		}
		cr.Failures = ScoreExtraction(tc, res, err)
		cr.Passed = len(cr.Failures) == 0

	case KindExperiment:
		if tc.ExperimentInput == nil {
			cr.Error = "missing ExperimentInput"
			return cr
		}
		cr.Query = fmt.Sprintf("Apply kitchen experiment tweak to %q: %s", tc.ExperimentInput.RecipeTitle, tc.ExperimentInput.WhatChanged)
		if rawBase, mErr := json.Marshal(tc.ExperimentInput.BaseVersion); mErr == nil {
			cr.Context = string(rawBase)
		}
		res, err := extractor.EditExperimentWithModel(ctx, model, *tc.ExperimentInput)
		cr.LatencyMs = time.Since(start).Milliseconds()
		if err != nil {
			cr.Response = fmt.Sprintf(`{"error":%q}`, err.Error())
		} else if raw, mErr := json.Marshal(res); mErr == nil {
			cr.Response = string(raw)
		}
		cr.Failures = ScoreExperiment(tc, res, err)
		cr.Passed = len(cr.Failures) == 0
	}

	return cr
}

func summarizeExtractInput(in importer.ExtractionInput) string {
	var parts []string
	if strings.TrimSpace(in.PageTitle) != "" {
		parts = append(parts, "Title: "+strings.TrimSpace(in.PageTitle))
	}
	if strings.TrimSpace(in.SourceURL) != "" {
		parts = append(parts, "URL: "+strings.TrimSpace(in.SourceURL))
	}
	if strings.TrimSpace(in.JSONLD) != "" {
		parts = append(parts, "JSON-LD:\n"+strings.TrimSpace(in.JSONLD))
	}
	if strings.TrimSpace(in.ReadableText) != "" {
		parts = append(parts, strings.TrimSpace(in.ReadableText))
	}
	if strings.TrimSpace(in.RawText) != "" {
		parts = append(parts, strings.TrimSpace(in.RawText))
	}
	return strings.Join(parts, "\n\n")
}
