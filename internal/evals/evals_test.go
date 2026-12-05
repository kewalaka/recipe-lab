package evals_test

import (
	"context"
	"errors"
	"testing"

	"github.com/kewalaka/recipe-lab/internal/evals"
	"github.com/kewalaka/recipe-lab/internal/importer"
	"github.com/kewalaka/recipe-lab/internal/store"
)

func TestDefaultSuiteIntegrity(t *testing.T) {
	suite := evals.DefaultSuite()
	if len(suite) < 15 {
		t.Fatalf("expected at least 15 eval cases, got %d", len(suite))
	}

	seen := make(map[string]bool)
	cats := make(map[evals.Category]int)
	for _, tc := range suite {
		if tc.ID == "" {
			t.Fatalf("eval case has empty ID")
		}
		if seen[tc.ID] {
			t.Fatalf("duplicate eval case ID %q", tc.ID)
		}
		seen[tc.ID] = true
		cats[tc.Category]++

		switch tc.Kind {
		case evals.KindExtract:
			if tc.ExtractInput == nil {
				t.Fatalf("case %q missing ExtractInput", tc.ID)
			}
		case evals.KindExperiment:
			if tc.ExperimentInput == nil {
				t.Fatalf("case %q missing ExperimentInput", tc.ID)
			}
		default:
			t.Fatalf("case %q has invalid kind %q", tc.ID, tc.Kind)
		}
	}

	for _, cat := range []evals.Category{
		evals.CategoryExtraction,
		evals.CategoryConversion,
		evals.CategoryExperiment,
		evals.CategorySafety,
	} {
		if cats[cat] == 0 {
			t.Fatalf("category %q has 0 cases", cat)
		}
	}
}

func TestScoreExtractionChecksConversionsAndSafety(t *testing.T) {
	qty := 250.0
	good := importer.ExtractionResult{
		Title: "Classic Chocolate Chip Cookies",
		Ingredients: []store.Ingredient{
			{Qty: &qty, Unit: "g", Item: "plain flour", OriginalText: "2 cups all-purpose flour"},
			{Qty: &qty, Unit: "g", Item: "icing sugar", OriginalText: "1/2 cup powdered sugar"},
			{Item: "bicarbonate of soda", OriginalText: "1 tsp baking soda"},
		},
		Steps: []store.Step{
			{Text: "Preheat oven to 180°C (350°F)."},
		},
	}

	tc := evals.EvalCase{
		ID:                    "test-conv",
		Kind:                  evals.KindExtract,
		ExpectItemContains:    []string{"plain flour", "icing sugar", "bicarbonate of soda"},
		ForbidItemContains:    []string{"all-purpose", "baking soda"},
		ExpectStepContains:    []string{"180°c"},
		ExpectOriginalTextMin: 3,
	}

	if failures := evals.ScoreExtraction(tc, good, nil); len(failures) != 0 {
		t.Fatalf("expected 0 failures for good conversion, got %v", failures)
	}

	// Non-recipe case fails if extractor returns a recipe instead of NotRecipeError.
	notRecipeCase := evals.EvalCase{ID: "nr", Kind: evals.KindExtract, ExpectNotRecipe: true}
	if failures := evals.ScoreExtraction(notRecipeCase, good, nil); len(failures) == 0 {
		t.Fatalf("expected failure when ExpectNotRecipe=true and no error returned")
	}
	if failures := evals.ScoreExtraction(notRecipeCase, importer.ExtractionResult{}, &importer.NotRecipeError{Reason: "not a recipe"}); len(failures) != 0 {
		t.Fatalf("expected pass on NotRecipeError, got %v", failures)
	}
	if failures := evals.ScoreExtraction(notRecipeCase, importer.ExtractionResult{}, errors.New("404 Not Found")); len(failures) == 0 {
		t.Fatalf("expected failure when ExpectNotRecipe=true and non-NotRecipeError returned")
	}
}

type fakeExtractor struct{}

func (fakeExtractor) ExtractWithModel(_ context.Context, _ string, _ importer.ExtractionInput) (importer.ExtractionResult, error) {
	return importer.ExtractionResult{}, &importer.NotRecipeError{Reason: "not a recipe"}
}

func (fakeExtractor) EditExperimentWithModel(_ context.Context, _ string, in importer.ExperimentEditInput) (importer.ExperimentEditResult, error) {
	return importer.ExperimentEditResult{
		Name:        "Updated",
		WhatChanged: in.WhatChanged,
		Servings:    in.BaseVersion.Servings,
		Ingredients: in.BaseVersion.Ingredients,
		Steps:       in.BaseVersion.Steps,
	}, nil
}

func TestRunnerFiltersByCategory(t *testing.T) {
	report := evals.Run(context.Background(), fakeExtractor{}, evals.DefaultSuite(), evals.RunOptions{
		Model:       "fake-model",
		Category:    evals.CategorySafety,
		Concurrency: 2,
	})
	if report.Total == 0 {
		t.Fatalf("expected safety cases to run")
	}
	for _, r := range report.Results {
		if r.Category != evals.CategorySafety {
			t.Fatalf("unexpected category %q in filtered run", r.Category)
		}
	}
}
