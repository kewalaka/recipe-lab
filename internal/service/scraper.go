package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/stumace/recipelab2/internal/models"
)

type ScraperService struct {
	Client *http.Client
}

func NewScraperService() *ScraperService {
	return &ScraperService{
		Client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (s *ScraperService) Scrape(ctx context.Context, url string) (*models.Recipe, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("User-Agent", "RecipeLab/1.0")

	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch URL: status %d", resp.StatusCode)
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to parse HTML: %w", err)
	}

	// 1. Try JSON-LD
	if recipe, err := s.parseJSONLD(doc); err == nil && recipe != nil {
		recipe.Influences = []models.Link{{URL: url, Title: recipe.Title, Type: "source"}}
		return recipe, nil
	}

	// 2. Fallback to basic HTML metadata (OG tags, etc)
	// TODO: Implementing a robust HTML fallback is complex.
	// For now, let's just return what we can find from common tags.
	recipe := &models.Recipe{
		Title:      doc.Find("title").Text(),
		Influences: []models.Link{{URL: url, Title: "Source", Type: "source"}},
	}

	return recipe, nil
}

func (s *ScraperService) parseJSONLD(doc *goquery.Document) (*models.Recipe, error) {
	var foundRecipe *models.Recipe

	doc.Find("script[type='application/ld+json']").Each(func(i int, sel *goquery.Selection) {
		if foundRecipe != nil {
			return
		}

		text := sel.Text()
		var data interface{}
		if err := json.Unmarshal([]byte(text), &data); err != nil {
			return
		}

		// Handle array of objects or single object
		// Handle "@graph" structure
		// This is a naive implementation; real-world JSON-LD is messy.
		// We will look for "@type": "Recipe" specifically.

		// Helper to find recipe in generic JSON structure
		foundRecipe = findRecipeInJSON(data)
	})

	if foundRecipe != nil {
		return foundRecipe, nil
	}
	return nil, fmt.Errorf("no recipe found in JSON-LD")
}

func findRecipeInJSON(data interface{}) *models.Recipe {
	switch v := data.(type) {
	case map[string]interface{}:
		if typeVal, ok := v["@type"]; ok {
			// @type can be string or array
			isRecipe := false
			switch t := typeVal.(type) {
			case string:
				if strings.Contains(t, "Recipe") {
					isRecipe = true
				}
			case []interface{}:
				for _, typeItem := range t {
					if str, ok := typeItem.(string); ok && strings.Contains(str, "Recipe") {
						isRecipe = true
						break
					}
				}
			}

			if isRecipe {
				return mapLDtoRecipe(v)
			}
		}

		// Check for @graph
		if graph, ok := v["@graph"]; ok {
			return findRecipeInJSON(graph)
		}

	case []interface{}:
		for _, item := range v {
			if r := findRecipeInJSON(item); r != nil {
				return r
			}
		}
	}
	return nil
}

func mapLDtoRecipe(data map[string]interface{}) *models.Recipe {
	r := &models.Recipe{}

	if name, ok := data["name"].(string); ok {
		r.Title = name
	}
	if desc, ok := data["description"].(string); ok {
		r.Summary = desc
	}

	// Ingredients: "recipeIngredient"
	if ing, ok := data["recipeIngredient"]; ok {
		if arr, ok := ing.([]interface{}); ok {
			for _, item := range arr {
				if str, ok := item.(string); ok {
					r.Ingredients = append(r.Ingredients, str)
				}
			}
		}
	}

	// Method: "recipeInstructions"
	// Can be string, list of strings, or list of objects (HowToStep)
	if instr, ok := data["recipeInstructions"]; ok {
		switch v := instr.(type) {
		case string:
			r.Method = append(r.Method, models.Step{Order: 1, Instruction: v})
		case []interface{}:
			for i, item := range v {
				switch step := item.(type) {
				case string:
					r.Method = append(r.Method, models.Step{Order: i + 1, Instruction: step})
				case map[string]interface{}:
					if text, ok := step["text"].(string); ok {
						r.Method = append(r.Method, models.Step{Order: i + 1, Instruction: text})
					}
				}
			}
		}
	}

	return r
}
