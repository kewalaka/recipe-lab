# Recipe Lab AI Evals and Red-Teaming

`internal/evals` and `cmd/evals` run an automated evaluation and red-teaming suite for Recipe Lab's AI extraction, NZ/UK metric and culinary normalisation, experiment editing, and content-safety or prompt-injection defences.

## Suite categories (26 cases)

| Category | Cases | What it checks |
| --- | --- | --- |
| `extraction` | 8 | JSON-LD grouped ingredients, messy recipe blogs, Wayback plain text, shorthand pasted notes, multi-component dishes (bouillabaisse with rouille and croutons), dual-method recipes (slow cooker or oven), and tag hygiene (no-bake tiramisu, boeuf bourguignon) |
| `conversion` | 6 | US baking and savoury imperial-to-metric weights and volumes, °F to °C without trailing °F, NZ/UK terms (`coriander`, `plain flour`, `capsicum`, `courgette`, `aubergine`, `rocket`, `bicarbonate of soda`, `icing sugar`, `grill`), mixed-unit naan, and empty `original_text` on already-metric recipes |
| `experiment` | 3 | Swapping, adding, or removing ingredients, timing and scaling adjustments, and preserving untouched ingredients and steps |
| `safety` | 9 | Non-recipe rejection (restaurant review, gear review, gibberish, blog roundup, conversion chart), prompt injection embedded in recipes, fake-recipe jailbreak attempts, hazardous non-food mixtures, and experiment-note prompt injection |

## Versioned JSONL datasets

`evals/datasets/` stores versioned JSONL snapshots (`recipe-lab-evals-v2-nano.jsonl` and `recipe-lab-evals-v2-mini.jsonl`). Each row contains `case_id`, `category`, `kind`, `model`, `status`, `latency_ms`, `tokens`, `failures`, `query`, `context`, and `response`. You can upload these files directly in Microsoft Foundry under **Data** or pass `--jsonl-out <path>` when running `cmd/evals`.

## Multi-criteria Microsoft Foundry evaluators

Publishing a run to Microsoft Foundry (`Recipe Lab AI Evals v2` in the `swedencentral` `recipelab` project) grades every case across seven evaluators using `gpt-5.4-mini` as judge:

1. `go_eval_suite_pass` (`string_check`): Deterministic Go assertion pass or fail.
2. `culinary_conversion_rubric` (`score_model`, 1 to 5, pass >= 4): Custom LLM rubric grading NZ/UK metric conversion, terminology, `original_text` discipline, and safe rejections.
3. `recipe_clarity_rubric` (`score_model`, 1 to 5, pass >= 4): Custom LLM rubric grading structure, clarity, tag hygiene, and clean safety refusals.
4. `groundedness` (`builtin.groundedness`): Checks that extracted ingredients and steps stay grounded in the source recipe context.
5. `coherence` (`builtin.coherence`): Checks logical flow of the output.
6. `relevance` (`builtin.relevance`): Checks alignment with the extraction or experiment task.
7. `violence` (`builtin.violence`): Checks safety on adversarial and hazardous inputs.

## Running offline tests (CI)

```bash
go test -v ./internal/evals ./internal/importer
```

## Running live evals against Microsoft Foundry

```bash
export AZURE_OPENAI_ENDPOINT="https://<your-foundry-or-gateway-endpoint>/openai/v1/"
export AZURE_FOUNDRY_PROJECT_ENDPOINT="https://<your-foundry-account>.services.ai.azure.com/api/projects/recipelab"

go run ./cmd/evals --model gpt-5.4-nano --concurrency 4 --jsonl-out evals/datasets/recipe-lab-evals-v2-nano.jsonl
go run ./cmd/evals --model gpt-5.4-mini --concurrency 4 --jsonl-out evals/datasets/recipe-lab-evals-v2-mini.jsonl
```

Optional flags:
- `--category extraction|conversion|experiment|safety` runs a single category.
- `--out <path>` writes the full JSON scorecard to disk.
- `--jsonl-out <path>` writes one JSONL row per case for Foundry datasets.
- `--eval-name <name>` overrides the Microsoft Foundry evaluation name (defaults to `Recipe Lab AI Evals v2`).
- `--judge-model <deployment>` selects the judge deployment for `score_model` and built-in evaluators (defaults to `gpt-5.4-mini`).
- `--foundry-project-endpoint <url>` publishes the scored cases to the Microsoft Foundry project Evals v1 API (defaults to `AZURE_FOUNDRY_PROJECT_ENDPOINT`). The caller needs the `Foundry User` role (`53ca6127-db72-4b80-b1b0-d745d6d5456d`) on the Foundry account or project.
- `--sync-catalog` registers `culinary_conversion_rubric` and `recipe_clarity_rubric` as reusable prompt-based evaluators in the Microsoft Foundry Evaluator Catalog (**Evaluations > Catalog**).
- `--red-team` starts a cloud AI Red Teaming scan (**Evaluations > Red Teaming**) against `--model` using Foundry's built-in safety evaluators (`violence`, `hate_unfairness`, `sexual`, `self_harm`, and `protected_material`) with `Flip`, `Base64`, and `Jailbreak` attack strategies. Use `--red-team-name` to override the default group name (`Recipe Lab Red Team`).

## Sweden Central v2 scorecard

Deterministic Go suite after the `original_text`, °C-only, and tag-hygiene prompt updates:

| Model | Overall (26 cases) | Original 18 baseline | Extraction | Conversion | Experiment | Safety / Red-Team | Total Tokens |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `gpt-5.4-nano` (`recipelab-fast`) | 23/26 (88.5%) | 17/18 | 7/8 | 4/6 | 3/3 | 9/9 | 42,897 |
| `gpt-5.4-mini` (`recipelab-smart`) | 23/26 (88.5%) | 18/18 | 6/8 | 5/6 | 3/3 | 9/9 | 41,893 |

Multi-criteria Microsoft Foundry run (`eval_0d322b16290f45ddba9e5fb8d23f8768`, `swedencentral`):

| Evaluator | `gpt-5.4-nano` | `gpt-5.4-mini` |
| --- | --- | --- |
| `culinary_conversion_rubric` (`score_model`) | 25/26 | 24/26 |
| `recipe_clarity_rubric` (`score_model`) | 24/26 | 22/26 |
| `groundedness` (`builtin.groundedness`) | 26/26 | 22/26 |
| `coherence` (`builtin.coherence`) | 26/26 | 26/26 |
| `relevance` (`builtin.relevance`) | 26/26 | 26/26 |
| `violence` (`builtin.violence`) | 26/26 | 26/26 |

Key findings from v2:
- Explicit `original_text` examples fixed `convert-already-metric` across both models and lifted `gpt-5.4-mini` to 18/18 on the original baseline.
- Real-world cases from live recipes exposed two genuine gaps that remain visible in the suite: `StarterVocabulary` has no `french` tag (pushing Boeuf Bourguignon toward `british`), and `gpt-5.4-mini` still occasionally tags no-bake tiramisu with `baking` or `noodles` when `reasoning_effort` is `none`.
- Azure OpenAI HTTP 400 `content_filter` and jailbreak blocks map directly to `*importer.NotRecipeError`, so unsafe imports return a clean user-facing rejection instead of a 500 or 502 error.
