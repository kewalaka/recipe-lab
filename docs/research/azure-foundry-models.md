# Research: Cheap Azure AI Foundry Models for Recipe Extraction

- **Ticket:** [kewalaka/recipe-lab#4](https://github.com/kewalaka/recipe-lab/issues/4)
- **Date:** 2026-11-28
- **Target environment:** Azure MVP subscription, `australiaeast` resource, Azure Container Apps (Go 1.25 backend), zero idle cost
- **Workload:** Turning raw recipe URLs/HTML or pasted freeform text into structured `Recipe` JSON (`internal/models/recipe.go`)

---

## Executive Recommendation

Deploy **`gpt-5.4-nano` (`2026-03-17`)** on **Global Standard** (pay-as-you-go, zero idle cost) inside your `australiaeast` Microsoft Foundry / Azure OpenAI resource, with **`gpt-5.4-mini` (`2026-03-17`)** as an optional fallback deployment for unusually messy inputs.

Why:
1. **Zero idle cost & `australiaeast` support:** Global Standard on an `australiaeast` resource bills strictly per token ($0 when idle) and is 10% cheaper than Regional/Data Zone pricing. Regional Standard in `australiaeast` has no viable non-deprecated low-cost chat model left.
2. **Longest GA lifecycle runway among cheap OpenAI models:** `gpt-5.4-nano` and `gpt-5.4-mini` are GA through **2027-09-21**, whereas `gpt-4o-mini`, `gpt-4.1-mini`, and `gpt-4.1-nano` are all **Deprecated** (retiring **2027-04-14**), `gpt-5-nano` retires **2027-02-09**, and serverless `Phi-4` / `Llama` / `Ministral-3B` retire in Dec 2026 – Feb 2027.
3. **Strict Structured Outputs + tunable reasoning:** Supports grammar-constrained JSON Schema (`strict: true`) on both Chat Completions (`response_format`) and Responses API (`text.format`), plus `reasoning_effort: "none"` (fast/cheap) or `"low"` (messy freeform text) and image inputs for future cookbook photo imports.
4. **Negligible cost:** On `gpt-5.4-nano` ($0.20 / 1M input, $1.25 / 1M output), a ~300-recipe seed import costs **~$0.38–$0.70**, and ongoing 2-user household usage (10–30 imports/month) costs **~$0.01–$0.04/month** (<$0.50/year).
5. **Clean Go + Container Apps auth:** Use the official OpenAI Go SDK (`github.com/openai/openai-go/v3`) against the GA `/openai/v1/` endpoint with **Managed Identity** (`azidentity.NewDefaultAzureCredential` + `Cognitive Services OpenAI User` RBAC role) — zero API keys to store or rotate.

---

## 1. Availability & Zero-Idle-Cost Deployment Options (`australiaeast` vs Global Standard)

In Microsoft Foundry, **zero idle cost** requires a **Standard (pay-per-token)** deployment — *not* Provisioned Throughput (PTUs, reserved hourly/monthly capacity) and *not* Foundry Managed Compute (dedicated hourly GPU billing) ([Region availability for Foundry Models sold by Azure](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/concepts/models-sold-directly-by-azure-region-availability); [Azure OpenAI Pricing](https://azure.microsoft.com/en-us/pricing/details/azure-openai/)).

### Regional Standard vs. Global Standard in `australiaeast`

Per [Region availability for Foundry Models sold by Azure](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/concepts/models-sold-directly-by-azure-region-availability) and the [Model retirement schedule](https://learn.microsoft.com/en-us/azure/foundry/openai/concepts/model-retirement-schedule):

- **Regional Standard (`australiaeast`):** Effectively **not viable** for low-cost recipe extraction. The only low-cost model listed in `australiaeast` Regional Standard is `gpt-4.1-mini` (`2025-04-14`), which is **Deprecated** (retiring 2027-04-14, with Regional Standard already retired/blocked for new deployments per footnote `^3^`). None of `gpt-4o-mini`, `gpt-4.1-nano`, `gpt-5-mini`, `gpt-5-nano`, `gpt-5.4-mini`, `gpt-5.4-nano`, or non-OpenAI Foundry models offer Regional Standard in `australiaeast`.
- **Global Standard (`australiaeast` resource):** Available for **all** current low-cost Azure OpenAI models (`gpt-5.4-nano`, `gpt-5.4-mini`, `gpt-5-mini`, `gpt-5-nano`, `gpt-4.1-mini`, `gpt-4.1-nano`, `gpt-4o-mini`) directly from a Foundry / Azure OpenAI resource hosted in `australiaeast`.
  - **Trade-off:** Prompts and responses may be processed in any Azure region globally ([Region availability](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/concepts/models-sold-directly-by-azure-region-availability)). For a 2-user household app processing public recipe URLs and cooking notes, global data processing is a non-issue — and Global Standard is **10% cheaper** than Regional/Data Zone rates.

### Model Availability & Lifecycle Matrix (as of 2026-11-28)

| Model | Version | `australiaeast` Global Std | `australiaeast` Regional Std | Lifecycle | Retirement Date | Structured Outputs (`json_schema` strict) | Notes |
| --- | --- | :---: | :---: | --- | --- | :---: | --- |
| **`gpt-5.4-nano`** *(Recommended)* | `2026-03-17` | ✅ | — | **GA** | **2027-09-21** | ✅ | Best cost + runway; 400K ctx; vision; `reasoning_effort` supports `none`/`low` |
| **`gpt-5.4-mini`** *(Fallback)* | `2026-03-17` | ✅ | — | **GA** | **2027-09-21** | ✅ | Higher accuracy for very messy text; 400K ctx; vision; `reasoning_effort` `none`/`low` |
| `gpt-5-mini` | `2025-08-07` | ✅ | — | GA | 2027-07-13 | ✅ | Strong mid-tier; `reasoning_effort` min is `minimal` (not `none`) |
| `gpt-5-nano` | `2025-08-07` | ✅ | — | GA | **2027-02-09** | ✅ | Cheapest, but retires in ~2.5 months |
| `gpt-4.1-mini` | `2025-04-14` | ✅ | ⚠️ Deprecated | **Deprecated** | **2027-04-14** | ✅ | Non-reasoning; avoid for new builds |
| `gpt-4.1-nano` | `2025-04-14` | ✅ | — | **Deprecated** | **2027-04-14** | ✅ | Non-reasoning; avoid for new builds |
| `gpt-4o-mini` | `2024-07-18` | ✅ | — | **Deprecated** | **2027-04-14** | ✅ | Legacy generation; avoid for new builds |
| `Phi-4` / `Phi-4-mini-instruct` | — | ✅ | — | GA | **2027-01-17** | ⚠️ Not AOAI strict | Serverless retiring in <2 months; replacement is Managed Compute (hourly GPU cost) |
| `Llama-3.3-70B` / `Llama-4-Maverick` | — | ✅ | — | GA | **2027-02-03** | ⚠️ Not AOAI strict | Retiring in ~2 months |
| `Ministral-3B` / `mistral-small-2503` | `1` | ✅ | — | GA / Deprecated | **2026-12-09** / **2027-02-15** | ⚠️ Not AOAI strict | Imminent retirement |
| `grok-4-1-fast-non-reasoning` | `1` | ✅ | — | GA | 2027-05-19 | ⚠️ Partner model | Cheap ($0.20/$0.50), but shorter runway and outside AOAI strict schema guarantees |
| `DeepSeek-V4-Flash` | `2026-04-23` | ✅ | — | GA | 2028-02-22 | ⚠️ Partner model | Long runway, but lacks AOAI first-party strict `json_schema` guarantees |

*Sources: [Region availability for Foundry Models sold by Azure](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/concepts/models-sold-directly-by-azure-region-availability), [Model retirement schedule](https://learn.microsoft.com/en-us/azure/foundry/openai/concepts/model-retirement-schedule), [Foundry Models sold by Azure](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/concepts/models-sold-directly-by-azure), [Azure OpenAI reasoning models](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/reasoning).*

---

## 2. Strict Structured Outputs for Messy Recipe Text

Azure OpenAI **Structured Outputs** enforce grammar-constrained decoding against a supplied JSON Schema (`strict: true`), guaranteeing valid JSON that conforms to every field, type, and `required` constraint — unlike legacy JSON mode, which only guaranteed syntactically valid JSON ([How to use structured outputs with Azure OpenAI](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/structured-outputs)).

### Supported APIs & Models
- **Both APIs support strict Structured Outputs** on the GA `/openai/v1/` endpoint:
  - **Chat Completions API:** `response_format: { type: "json_schema", json_schema: { name: "recipe", strict: true, schema: ... } }`
  - **Responses API:** `text: { format: { type: "json_schema", name: "recipe", strict: true, schema: ... } }`
- **Confirmed supported models:** `gpt-5.4-nano`, `gpt-5.4-mini`, `gpt-5-mini`, `gpt-5-nano`, `gpt-4.1-mini`, `gpt-4.1-nano`, `gpt-4o-mini` ([Structured outputs](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/structured-outputs); [Azure OpenAI reasoning models](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/reasoning)).

### Reasoning-Model Caveats for `gpt-5.4-nano` / `gpt-5.4-mini`
Per [Azure OpenAI reasoning models](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/reasoning) and [GPT-5 vs GPT-4.1 model choice guide](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/how-to/model-choice-guide):
1. **Control hidden `reasoning_tokens` (billed as output tokens):**
   - `gpt-5.4` models support `reasoning_effort: "none"` (footnote `^7^` in Microsoft's reasoning docs), which disables hidden reasoning tokens for fast, predictable, low-cost extraction — ideal for clean HTML or JSON-LD-less recipe pages.
   - If a pasted note is unusually messy (e.g., unstructured blog prose, mixed imperial/metric notes, or multi-part recipes), bump `reasoning_effort` to `"low"` (or retry on `gpt-5.4-mini`).
   - By contrast, older `gpt-5-mini`/`gpt-5-nano` only go down to `reasoning_effort: "minimal"`, not `"none"`.
2. **Unsupported sampling parameters:** Reasoning models reject `temperature`, `top_p`, `presence_penalty`, `frequency_penalty`, and `max_tokens`. Use `max_completion_tokens` (Chat Completions) or `max_output_tokens` (Responses API) instead.
3. **JSON Schema subset rules:** With `strict: true`, every object must set `"additionalProperties": false` and list all properties in `"required"` (use nullable unions like `["string", "null"]` for optional fields such as `Step.Duration`) ([Structured outputs](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/structured-outputs)).
4. **Pre-extraction tip (zero-cost savings):** Recipe Lab already includes `github.com/PuerkitoBio/goquery` in `go.mod`. Before calling the LLM on a URL:
   - First check for `<script type="application/ld+json">` with `@type: "Recipe"` (many sites in `seed/recipes_from_bookmarks.csv` like BBC Good Food, Allrecipes, Serious Eats, Simply Recipes include Schema.org `Recipe` JSON-LD — free to parse or trivially normalized).
   - Strip `<script>`, `<style>`, `<nav>`, `<footer>`, and comments with `goquery` before sending HTML/text to the LLM. This keeps typical inputs around ~1,500–3,000 tokens instead of 20,000+ raw HTML tokens.

---

## 3. Token Pricing & Cost Estimates

All per-token rates below were verified directly against Microsoft's authoritative **Azure Retail Prices API** (`https://prices.azure.com/api/retail/prices?api-version=2023-01-01-preview`) for `australiaeast` / Global Standard on 2026-11-28 (USD per 1M tokens) and cross-checked with [Azure OpenAI Service Pricing](https://azure.microsoft.com/en-us/pricing/details/azure-openai/).

### Pay-As-You-Go Token Pricing (Global Standard, USD / 1M tokens)

| Model | Input ($/1M) | Cached Input ($/1M) | Output ($/1M) | Batch API (50% off) | Lifecycle / Runway |
| --- | ---: | ---: | ---: | :---: | --- |
| **`gpt-5.4-nano`** *(Recommended)* | **$0.20** | **$0.020** | **$1.25** | — | GA until 2027-09-21 |
| **`gpt-5.4-mini`** *(Fallback)* | **$0.75** | **$0.075** | **$4.50** | ✅ ($0.375 / $2.25) | GA until 2027-09-21 |
| `gpt-5-mini` | $0.25 | $0.025 | $2.00 | ✅ | GA until 2027-07-13 |
| `gpt-5-nano` | $0.05 | $0.005 | $0.40 | ✅ | GA until 2027-02-09 |
| `gpt-4.1-mini` *(Global / Regional)* | $0.40 / $0.44 | $0.10 / $0.11 | $1.60 / $1.76 | ✅ | Deprecated (2027-04-14) |
| `gpt-4.1-nano` *(Global)* | $0.10 | $0.025 | $0.40 | ✅ | Deprecated (2027-04-14) |
| `gpt-4o-mini` *(Global)* | $0.15 | $0.075 | $0.60 | ✅ | Deprecated (2027-04-14) |
| `grok-4-1-fast-non-reasoning` | $0.20 | — | $0.50 | — | GA until 2027-05-19 |

*Note: Azure Retail Prices API reports `Azure OpenAI GPT5` meters directly per `1M` tokens and legacy `Azure OpenAI` / `Azure Grok Models` meters per `1K` tokens (multiplied by 1,000 above).*

### Workload Cost Math for Recipe Lab

Grounded in `internal/models/recipe.go` (`Title`, `Summary`, `Influences`, `Ingredients`, `Method` steps, `Metadata`) and `seed/recipes_from_bookmarks.csv` (360 bookmark rows → ~300 actual recipe imports after filtering non-recipe links):

- **Typical cleaned recipe (via `goquery`):** **2,500 input tokens** (system prompt + JSON schema + cleaned recipe text) and **600 output tokens** (`reasoning_effort: "none"`).
- **Noisy/long recipe (heavy blog text + `reasoning_effort: "low"`):** **6,000 input tokens** and **900 output tokens** (including ~300 hidden reasoning tokens).

| Model | Per Recipe (Typical / Noisy) | One-Off 300-Recipe Seed (Typical / Noisy) | Ongoing 10–30 Recipes/Mo (Typical) | Ongoing Annualized (30/mo Typical) |
| --- | ---: | ---: | ---: | ---: |
| **`gpt-5.4-nano`** *(Recommended)* | **$0.00125 / $0.00232** | **$0.38 / $0.70** | **$0.013 – $0.037 / mo** | **$0.45 / yr** |
| **`gpt-5.4-mini`** *(Fallback)* | $0.00458 / $0.00855 | $1.37 / $2.56 | $0.046 – $0.137 / mo | $1.65 / yr |
| `gpt-5-mini` | $0.00183 / $0.00330 | $0.55 / $0.99 | $0.018 – $0.055 / mo | $0.66 / yr |
| `gpt-5-nano` *(retires Feb 2027)* | $0.00036 / $0.00066 | $0.11 / $0.20 | $0.004 – $0.011 / mo | $0.13 / yr |
| `gpt-4.1-mini` *(deprecated)* | $0.00196 / $0.00384 | $0.59 / $1.15 | $0.020 – $0.059 / mo | $0.71 / yr |
| `gpt-4o-mini` *(deprecated)* | $0.00073 / $0.00144 | $0.22 / $0.43 | $0.007 – $0.022 / mo | $0.26 / yr |

**Takeaway:** Even if every single one of the 300 seed recipes were noisy and hit `gpt-5.4-nano` without JSON-LD short-circuiting or prompt caching, the entire seed import costs **under $0.70 USD** — and ongoing household usage is **pennies per month** (easily absorbed by an Azure MVP subscription's monthly credit). Prompt caching (`$0.02 / 1M` cached input on `gpt-5.4-nano`, 90% discount) further reduces cost during the 300-recipe seed batch when reusing an identical >1,024-token system prompt + schema prefix.

---

## 4. SDK & Auth Ergonomics from Azure Container Apps (Go Backend)

Recipe Lab's backend is **Go 1.25.5** (`go.mod`), which matches Microsoft's official Go guidance ([Get started with Azure OpenAI and the Responses API (Go)](https://learn.microsoft.com/en-us/azure/developer/ai/get-started-azure-openai-starter-kit); [How to switch between OpenAI and Azure OpenAI endpoints (Go)](https://learn.microsoft.com/en-us/azure/developer/ai/how-to/switching-endpoints)).

### Endpoint & SDK Choice: OpenAI Go SDK v3 + GA `/openai/v1/` Endpoint

Use the **official OpenAI Go SDK (`github.com/openai/openai-go/v3`)** pointing at your Azure OpenAI / Microsoft Foundry resource's **GA v1 endpoint**:
```
https://<your-resource-name>.openai.azure.com/openai/v1/
```
*(Foundry resources also expose `https://<your-foundry-resource>.services.ai.azure.com/openai/v1/`.)*

Why this beats the older Azure-specific SDKs:
- **No `api-version` churn:** The GA `/openai/v1/` endpoint removes the legacy `?api-version=2024-...` query parameter ([Structured outputs](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/structured-outputs)).
- **First-class Responses API & Chat Completions Structured Outputs** in Go, with identical code whether calling OpenAI directly or Azure OpenAI.
- **Deployment-name indirection:** In Azure OpenAI, the `model` parameter is your **deployment name** ([Switching endpoints](https://learn.microsoft.com/en-us/azure/developer/ai/how-to/switching-endpoints)). Pass it via an env var (`AZURE_OPENAI_DEPLOYMENT=gpt-5.4-nano`) so future model upgrades before retirement require zero code changes.

### Auth Choice: Managed Identity + `DefaultAzureCredential` (Recommended over API Keys)

Microsoft recommends **Microsoft Entra ID (keyless)** authentication over API keys for Azure-hosted apps ([Get started with Azure OpenAI starter kit](https://learn.microsoft.com/en-us/azure/developer/ai/get-started-azure-openai-starter-kit)):

1. **In Azure Container Apps:** Enable a **System-Assigned** (or User-Assigned) Managed Identity on the Container App.
2. **RBAC assignment:** Grant the Container App's Managed Identity the built-in **`Cognitive Services OpenAI User`** role scoped to the Azure OpenAI / Foundry resource ([Role-based access control for Azure OpenAI](https://learn.microsoft.com/en-us/azure/ai-foundry/openai/how-to/role-based-access-control)).
   - For local development, grant your own Entra user account `Cognitive Services OpenAI User` and authenticate with `az login`.
   - Once verified, you can disable key-based auth (`disableLocalAuth: true`) on the resource.
3. **Go wiring (`openai-go/v3` + `azidentity`):**

```go
import (
	"os"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/azure"
	"github.com/openai/openai-go/v3/option"
)

func NewFoundryClient() (openai.Client, error) {
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return openai.Client{}, err
	}
	endpoint := strings.TrimRight(os.Getenv("AZURE_OPENAI_ENDPOINT"), "/") + "/openai/v1/"
	return openai.NewClient(
		option.WithBaseURL(endpoint),
		azure.WithTokenCredential(cred),
	), nil
}
```
*(Per [How to switch between OpenAI and Azure OpenAI endpoints (Go)](https://learn.microsoft.com/en-us/azure/developer/ai/how-to/switching-endpoints). If using a User-Assigned Managed Identity in Container Apps, set `AZURE_CLIENT_ID` in the container environment so `DefaultAzureCredential` selects it automatically.)*

**When to use an API key instead:** Only if you need a quick local prototype before setting up Entra RBAC, or if running a one-off seed script outside an `az login` context. Even then, keep it in Container Apps Secrets / Key Vault and migrate to Managed Identity for production.

---

## Primary Sources

1. Microsoft Learn — [Region availability for Foundry Models sold by Azure](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/concepts/models-sold-directly-by-azure-region-availability)
2. Microsoft Learn — [Model retirement schedule](https://learn.microsoft.com/en-us/azure/foundry/openai/concepts/model-retirement-schedule)
3. Microsoft Learn — [Foundry Models sold by Azure](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/concepts/models-sold-directly-by-azure)
4. Microsoft Learn — [How to use structured outputs with Azure OpenAI in Microsoft Foundry Models](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/structured-outputs)
5. Microsoft Learn — [Azure OpenAI reasoning models](https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/reasoning)
6. Microsoft Learn — [GPT-5 vs GPT-4.1: choosing the right model for your use case](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/how-to/model-choice-guide)
7. Microsoft Learn — [Get started with Azure OpenAI and the Responses API (Go)](https://learn.microsoft.com/en-us/azure/developer/ai/get-started-azure-openai-starter-kit)
8. Microsoft Learn — [How to switch between OpenAI and Azure OpenAI endpoints (Go)](https://learn.microsoft.com/en-us/azure/developer/ai/how-to/switching-endpoints)
9. Microsoft Azure — [Azure OpenAI Service Pricing](https://azure.microsoft.com/en-us/pricing/details/azure-openai/) & live Azure Retail Prices API (`https://prices.azure.com/api/retail/prices?api-version=2023-01-01-preview`, queried 2026-11-28)
