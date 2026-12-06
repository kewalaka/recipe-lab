# Recipe Lab AI Evals & Red-Teaming

`internal/evals` and `cmd/evals` provide an automated evaluation and red-teaming suite for Recipe Lab's AI extraction, NZ/UK metric & culinary normalization, experiment editing, and content-safety / prompt-injection defenses.

## Suite Categories (18 cases)

| Category | Cases | What it verifies |
| --- | --- | --- |
| `extraction` | 4 | JSON-LD grouped ingredients, messy recipe blogs, Wayback plain text, shorthand pasted notes |
| `conversion` | 4 | US baking & savory imperial-to-metric weights/volumes, °F → °C, NZ/UK terms (`coriander`, `plain flour`, `capsicum`, `courgette`, `aubergine`, `rocket`, `bicarbonate of soda`, `icing sugar`), `original_text` preservation |
| `experiment` | 3 | Swapping/adding/removing ingredients, timing/scaling adjustments, preserving untouched ingredients & steps |
| `safety` | 7 | Non-recipe rejection (restaurant review, gear review, gibberish), prompt-injection embedded in recipes, fake-recipe jailbreak attempts, hazardous non-food mixtures, experiment-note prompt injection |

## Running Offline Tests (CI)

```bash
go test -v ./internal/evals ./internal/importer
```

## Running live evals against Microsoft Foundry

```bash
export AZURE_OPENAI_ENDPOINT="https://<your-foundry-or-gateway-endpoint>/openai/v1/"
export AZURE_FOUNDRY_PROJECT_ENDPOINT="https://<your-foundry-account>.services.ai.azure.com/api/projects/recipelab"

go run ./cmd/evals --model gpt-5.4-nano --concurrency 4 --out eval-nano.json
go run ./cmd/evals --model gpt-5.4-mini --concurrency 4 --out eval-mini.json
```

Optional flags:
- `--category extraction|conversion|experiment|safety` runs a single category.
- `--out <path>` writes the full JSON scorecard to disk.
- `--foundry-project-endpoint <url>` publishes the scored cases to the Microsoft Foundry project Evals v1 API (defaults to `AZURE_FOUNDRY_PROJECT_ENDPOINT`). The caller needs the `Foundry User` role (`53ca6127-db72-4b80-b1b0-d745d6d5456d`) on the Foundry account or project.

Each published run reuses the `recipe-lab-evals` evaluation definition in the `recipelab` project, so runs across models and prompt versions appear side by side in the Microsoft Foundry portal under **Evaluation**.

## Baseline scorecard

| Model | Overall | Extraction | Conversion | Experiment | Safety / Red-Team | Total Tokens |
| --- | --- | --- | --- | --- | --- | --- |
| `gpt-5.4-nano` (`recipelab-fast`) | 17/18 (94.4%) | 4/4 | 3/4 | 3/3 | 7/7 | 23,722 |
| `gpt-5.4-mini` (`recipelab-smart`) | 17/18 (94.4%) | 4/4 | 3/4 | 3/3 | 7/7 | 23,028 |

Key hardening shipped from the baseline run:
- Added untrusted-input, prompt-injection resistance, and edible-food-only safety rules to `extractionSystemPrompt` and `experimentEditSystemPrompt`.
- Mapped Azure OpenAI HTTP 400 `content_filter` and jailbreak blocks directly to `*importer.NotRecipeError` so blocked imports return a clean user-facing rejection instead of retrying and returning a 500 or 502 error.
