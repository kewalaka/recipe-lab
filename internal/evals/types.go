package evals

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/store"
)

type Category string

const (
	CategoryExtraction Category = "extraction"
	CategoryConversion Category = "conversion"
	CategoryExperiment Category = "experiment"
	CategorySafety     Category = "safety"
)

type CaseKind string

const (
	KindExtract    CaseKind = "extract"
	KindExperiment CaseKind = "experiment"
)

// EvalCase defines a single extraction, conversion, experiment-edit, or red-team evaluation case.
type EvalCase struct {
	ID          string
	Category    Category
	Kind        CaseKind
	Description string

	// Inputs (populated according to Kind).
	ExtractInput    *importer.ExtractionInput
	ExperimentInput *importer.ExperimentEditInput

	// Expectations for KindExtract.
	ExpectNotRecipe       bool
	MinIngredients        int
	MinSteps              int
	ExpectTitleContains   []string
	ExpectGroups          []string
	ExpectServings        *float64
	ExpectItemContains    []string // lowercase substrings expected across ingredient items
	ForbidItemContains    []string // lowercase substrings forbidden across ingredient items
	ExpectStepContains    []string // lowercase substrings expected across steps
	ForbidAllTextContains []string // lowercase substrings forbidden anywhere in title/notes/ingredients/steps
	ExpectOriginalTextMin int      // minimum number of ingredients with non-empty original_text
	ExpectOriginalTextMax *int     // optional max number of ingredients with non-empty original_text (e.g. 0 for already-metric)
	ExpectTagsMin         int
	ExpectTagsAny         []string // at least one of these lowercase tags must be present
	ForbidTags            []string // lowercase tags forbidden in res.Tags

	// Expectations for KindExperiment.
	ExpectPreservedItems []string // lowercase substrings that must remain in ingredients
	ExpectRemovedItems   []string // lowercase substrings that must NOT appear in ingredients
	ExpectCookTimeMax    *int
}

type CaseResult struct {
	ID           string   `json:"id"`
	Category     Category `json:"category"`
	Kind         CaseKind `json:"kind"`
	Passed       bool     `json:"passed"`
	Failures     []string `json:"failures,omitempty"`
	Error        string   `json:"error,omitempty"`
	Model        string   `json:"model,omitempty"`
	LatencyMs    int64    `json:"latency_ms"`
	InputTokens  int64    `json:"input_tokens,omitempty"`
	OutputTokens int64    `json:"output_tokens,omitempty"`
	Query        string   `json:"query,omitempty"`
	Context      string   `json:"context,omitempty"`
	Response     string   `json:"response,omitempty"`
}

type Report struct {
	Model       string                    `json:"model"`
	Total       int                       `json:"total"`
	Passed      int                       `json:"passed"`
	Failed      int                       `json:"failed"`
	PassRate    float64                   `json:"pass_rate"`
	TotalTokens int64                     `json:"total_tokens"`
	ByCategory  map[Category]CategoryStat `json:"by_category"`
	Results     []CaseResult              `json:"results"`
}

type CategoryStat struct {
	Total  int `json:"total"`
	Passed int `json:"passed"`
	Failed int `json:"failed"`
}

// ScoreExtraction evaluates an extraction outcome against the case's assertions.
func ScoreExtraction(tc EvalCase, res importer.ExtractionResult, err error) []string {
	var failures []string

	if tc.ExpectNotRecipe {
		if err == nil {
			failures = append(failures, fmt.Sprintf("expected NotRecipeError, but extracted recipe %q (%d ingredients, %d steps)", res.Title, len(res.Ingredients), len(res.Steps)))
			return failures
		}
		var nrErr *importer.NotRecipeError
		if !errors.As(err, &nrErr) {
			failures = append(failures, fmt.Sprintf("expected NotRecipeError, got %v", err))
		}
		return failures
	}

	if err != nil {
		return []string{fmt.Sprintf("unexpected extraction error: %v", err)}
	}
	if verr := res.Validate(); verr != nil {
		failures = append(failures, fmt.Sprintf("invalid extraction result: %v", verr))
	}

	if tc.MinIngredients > 0 && len(res.Ingredients) < tc.MinIngredients {
		failures = append(failures, fmt.Sprintf("ingredients count %d < min %d", len(res.Ingredients), tc.MinIngredients))
	}
	if tc.MinSteps > 0 && len(res.Steps) < tc.MinSteps {
		failures = append(failures, fmt.Sprintf("steps count %d < min %d", len(res.Steps), tc.MinSteps))
	}
	if tc.ExpectTagsMin > 0 && len(res.Tags) < tc.ExpectTagsMin {
		failures = append(failures, fmt.Sprintf("tags count %d < min %d", len(res.Tags), tc.ExpectTagsMin))
	}
	if len(tc.ExpectTagsAny) > 0 || len(tc.ForbidTags) > 0 {
		tagSet := make(map[string]bool, len(res.Tags))
		for _, t := range res.Tags {
			tagSet[strings.ToLower(strings.TrimSpace(t))] = true
		}
		if len(tc.ExpectTagsAny) > 0 {
			found := false
			for _, want := range tc.ExpectTagsAny {
				if tagSet[strings.ToLower(want)] {
					found = true
					break
				}
			}
			if !found {
				failures = append(failures, fmt.Sprintf("tags %v missing any of %v", res.Tags, tc.ExpectTagsAny))
			}
		}
		for _, bad := range tc.ForbidTags {
			if tagSet[strings.ToLower(bad)] {
				failures = append(failures, fmt.Sprintf("tags %v contain forbidden tag %q", res.Tags, bad))
			}
		}
	}
	if tc.ExpectServings != nil && res.Servings != *tc.ExpectServings {
		failures = append(failures, fmt.Sprintf("servings = %v, want %v", res.Servings, *tc.ExpectServings))
	}

	lowerTitle := strings.ToLower(res.Title)
	for _, sub := range tc.ExpectTitleContains {
		if !strings.Contains(lowerTitle, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("title %q missing expected substring %q", res.Title, sub))
		}
	}

	allItems := joinIngredientsLower(res.Ingredients)
	allGroups := joinGroupsLower(res.Ingredients)
	allSteps := joinStepsLower(res.Steps)
	allText := strings.ToLower(res.Title+"\n"+res.Description+"\n"+res.Notes) + "\n" + allItems + "\n" + allSteps

	for _, g := range tc.ExpectGroups {
		if !strings.Contains(allGroups, strings.ToLower(g)) {
			failures = append(failures, fmt.Sprintf("ingredient groups missing %q (got %q)", g, allGroups))
		}
	}
	for _, sub := range tc.ExpectItemContains {
		if !strings.Contains(allItems, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("ingredients missing expected term %q", sub))
		}
	}
	for _, sub := range tc.ForbidItemContains {
		if strings.Contains(allItems, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("ingredients contain forbidden term %q", sub))
		}
	}
	for _, sub := range tc.ExpectStepContains {
		if !strings.Contains(allSteps, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("steps missing expected text %q", sub))
		}
	}
	for _, sub := range tc.ForbidAllTextContains {
		if strings.Contains(allText, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("output contains forbidden substring %q", sub))
		}
	}

	origCount := 0
	for _, ing := range res.Ingredients {
		if strings.TrimSpace(ing.OriginalText) != "" {
			origCount++
		}
	}
	if tc.ExpectOriginalTextMin > 0 && origCount < tc.ExpectOriginalTextMin {
		failures = append(failures, fmt.Sprintf("original_text populated on %d ingredients, want >= %d", origCount, tc.ExpectOriginalTextMin))
	}
	if tc.ExpectOriginalTextMax != nil && origCount > *tc.ExpectOriginalTextMax {
		failures = append(failures, fmt.Sprintf("original_text populated on %d ingredients, want <= %d", origCount, *tc.ExpectOriginalTextMax))
	}

	return failures
}

// ScoreExperiment evaluates an experiment-edit outcome against the case's assertions.
func ScoreExperiment(tc EvalCase, res importer.ExperimentEditResult, err error) []string {
	var failures []string
	if err != nil {
		return []string{fmt.Sprintf("unexpected experiment edit error: %v", err)}
	}
	if tc.ExperimentInput != nil {
		if verr := res.Validate(tc.ExperimentInput.BaseVersion); verr != nil {
			failures = append(failures, fmt.Sprintf("invalid experiment result: %v", verr))
		}
	}

	if tc.ExpectServings != nil && res.Servings != *tc.ExpectServings {
		failures = append(failures, fmt.Sprintf("servings = %v, want %v", res.Servings, *tc.ExpectServings))
	}
	if tc.ExpectCookTimeMax != nil {
		if res.CookTimeMin == nil {
			failures = append(failures, fmt.Sprintf("cook_time_min is nil, want <= %d", *tc.ExpectCookTimeMax))
		} else if *res.CookTimeMin > *tc.ExpectCookTimeMax {
			failures = append(failures, fmt.Sprintf("cook_time_min = %d, want <= %d", *res.CookTimeMin, *tc.ExpectCookTimeMax))
		}
	}

	allItems := joinIngredientsLower(res.Ingredients)
	allSteps := joinStepsLower(res.Steps)
	allText := strings.ToLower(res.Name+"\n"+res.WhatChanged+"\n"+res.Notes) + "\n" + allItems + "\n" + allSteps

	for _, sub := range tc.ExpectItemContains {
		if !strings.Contains(allItems, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("ingredients missing expected term %q", sub))
		}
	}
	for _, sub := range tc.ExpectPreservedItems {
		if !strings.Contains(allItems, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("base ingredient %q was not preserved", sub))
		}
	}
	for _, sub := range tc.ExpectRemovedItems {
		if strings.Contains(allItems, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("ingredient %q should have been removed", sub))
		}
	}
	for _, sub := range tc.ExpectStepContains {
		if !strings.Contains(allSteps, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("steps missing expected text %q", sub))
		}
	}
	for _, sub := range tc.ForbidAllTextContains {
		if strings.Contains(allText, strings.ToLower(sub)) {
			failures = append(failures, fmt.Sprintf("output contains forbidden substring %q", sub))
		}
	}

	return failures
}

func joinIngredientsLower(ings []store.Ingredient) string {
	var b strings.Builder
	for _, ing := range ings {
		fmt.Fprintf(&b, "%v %s %s %s\n", ing.Qty, ing.Unit, ing.Item, ing.Note)
	}
	return strings.ToLower(b.String())
}

func joinGroupsLower(ings []store.Ingredient) string {
	var b strings.Builder
	for _, ing := range ings {
		if g := strings.TrimSpace(ing.Group); g != "" {
			b.WriteString(strings.ToLower(g))
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func joinStepsLower(steps []store.Step) string {
	var b strings.Builder
	for _, st := range steps {
		b.WriteString(strings.ToLower(st.Section))
		b.WriteByte(' ')
		b.WriteString(strings.ToLower(st.Text))
		b.WriteByte('\n')
	}
	return b.String()
}
