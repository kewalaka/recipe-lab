# Seed Bookmarks Audit (`seed/recipes_from_bookmarks.csv`)

- **Ticket:** [kewalaka/recipe-lab#3](https://github.com/kewalaka/recipe-lab/issues/3)
- **Primary sources:** `seed/recipes_from_bookmarks.csv` (360 data rows, 361 lines with header), live HTTP/HTML probes of all 286 unique URLs (2026-11-28, Chrome 130 `User-Agent`, following redirects, 12s timeout), and Wayback Machine Availability API (`https://archive.org/wayback/available`) for all 41 dead unique URLs.

## Executive Summary

Of **360 rows** in `seed/recipes_from_bookmarks.csv`, deduplicating exact URLs, scheme/fragment variants, and live redirects collapses the file to **277 canonical unique URLs** (**83 duplicate rows**, 23.1%). Of those 277 canonical URLs, **263 (94.9%)** are genuine recipes and **14 (5.1%)** are non-recipes (restaurants, shop homepages, unit conversion tables, recipe directories, multi-recipe roundups, and technique guides).

Among the **263 canonical recipe URLs**:
- **206 (78.3%) are live** (205 open HTTP 200 + 1 soft-paywalled NYT Cooking page that still embeds full `schema.org/Recipe` JSON-LD).
- **18 (6.8%) are bot/WAF-blocked** (HTTP 403/202, led by `taste.com.au` ×8 and `express.co.uk` ×3).
- **3 (1.1%) are hard-paywalled** (`telegraph.co.uk`, HTTP 402).
- **36 (13.7%) are dead** — 19 hard failures (404/410/DNS/timeout) and **17 soft-dead HTTP 200s** (redirected to generic homepages, hubs, or search results, e.g., retired `allrecipes.com.au`/`.co.uk`, `myrecipes.com`, `bite.co.nz`).
- **35 of 36 dead recipe URLs (97.2%)** have an archived snapshot available on the Wayback Machine.
- Across the **206 live canonical recipes**, **181 (87.9%)** expose `schema.org/Recipe` JSON-LD, **6 (2.9%)** expose `schema.org/Recipe` Microdata only, and **19 (9.2%)** are unstructured HTML (**90.8%** total structured).

---

## 1. Genuine Recipes vs. Non-Recipes

| Category | All Rows (n=360) | Unique Exact URLs (n=286) | Canonical URLs (n=277) |
| --- | ---: | ---: | ---: |
| **Genuine recipe** | 339 (94.2%) | 272 (95.1%) | 263 (94.9%) |
| **Non-recipe** | 21 (5.8%) | 14 (4.9%) | 14 (5.1%) |

### Non-Recipe Breakdown (14 canonical URLs / 21 rows)

| Subtype | Canonical URLs | Rows | Concrete Examples (CSV line) |
| --- | ---: | ---: | --- |
| Restaurant homepage / listing / menu | 4 | 7 | `pomme-frite.com/` (L3, L188); `pamplemousserestaurant.com/page1home.htm` (L4, L189); `thefoodplace.co.uk/restaurants/51931/...` (L2, L187); `theinnatkewgardens.com/food.htm` (L122) |
| Multi-recipe roundup / menu feature | 3 | 3 | `bbcgoodfood.com/howto/guide/10-steak-sauces-you-can-make-minutes` (L244); `stuff.co.nz/.../four-new-pasta-sauces...` (L315); `telegraph.co.uk/.../ultimate-easter-menu...` (L170) |
| Unit / temperature conversion table | 2 | 4 | `robinsons-fruit.com/recipes/conversion.html` (L48); `godecookery.com/goderec/equiv.htm` (L49) |
| Recipe directory / chef index | 2 | 3 | `nzlamb.com/content/recipes.html` (L56, parked domain); `cookingchanneltv.com/chefs/clarissa-dickson-wright-and-jennifer-paterson/recipes.html?offset=0` (L152) |
| Technique / time-temp guide | 2 | 3 | `bbc.com/food/techniques/how_to_make_beurre_blanc` (L25, video technique); `amazingfoodmadeeasy.com/sous-vide-times-temperatures/how-to-sous-vide/duck-leg` (L34) |
| Food shop / fishmonger homepage | 1 | 1 | `scottseafood.co.nz/` (L47) |

*Note:* Felicity Cloake's Guardian "How to cook the perfect..." columns (L13 egg fried rice, L28 devilled kidneys) and eHow's single-dish guide (L62 slow-cooked pork ribs) are counted as **genuine recipes** because each page is a single-dish recipe with ingredients and method, even though they lack `schema.org/Recipe` markup.

---

## 2. Link Health & Wayback Machine Recovery

| Status | All Rows (n=360) | Canonical All (n=277) | Canonical Recipes (n=263) |
| --- | ---: | ---: | ---: |
| **Live (HTTP 200)** | 269 (74.7%) | 212 (76.5%) | 205 (77.9%) |
| **Live — soft paywall w/ JSON-LD** | 1 (0.3%) | 1 (0.4%) | 1 (0.4%) |
| **Bot / WAF blocked (403 / 202)** | 22 (6.1%) | 19 (6.9%) | 18 (6.8%) |
| **Hard paywalled (402)** | 5 (1.4%) | 4 (1.4%) | 3 (1.1%) |
| **Dead (hard + soft)** | 63 (17.5%) | 41 (14.8%) | 36 (13.7%) |

### Failure Modes in Detail (Canonical Recipes)

1. **Soft-dead HTTP 200s (17 canonical recipes)** — a naive HTTP status check would misclassify these as live:
   - **Retired regional Allrecipes domains (6 URLs / 11 rows):** All 5 `allrecipes.com.au` URLs and 1 `allrecipes.co.uk` URL redirect to `https://www.allrecipes.com/` homepage (e.g., L14 Béarnaise, L22 Osso Bucco, L80 Greek Moussaka).
   - **Retired MyRecipes pages (3 URLs):** L139, L194, L237 redirect to `https://www.myrecipes.com/search?q=...`.
   - **Retired NZ/international hubs (7 URLs):** `bite.co.nz` (L70, L181) → `nzherald.co.nz/eatwell/`; `annabel-langbein.com` (L89) → `langbein.com/recipes`; `turbochef.com` (L96) → `turbochef.com/recipe-book/`; `recipes.co.nz` (L79) → `recipes.co.nz/beef-recipes/`; `food24.com` (L174) → `news24.com/life/food`; `sugarvine.com` (L52) → `sugarvine.com/blog/`.
   - **Closed storefront returning 200 (1 URL):** `jpmeatsandmore.co.uk/recipes/spicy-apricot-sauce/` (L302) serves `<title>This website is closed</title>`.
2. **Hard-dead failures (19 canonical recipes):**
   - **HTTP 404 (11):** e.g., `allrecipes.com/recipe/beef-wellington/` (L5), `juliegoodwin.com.au/beef-stroganoff-recipe/` (L23), `bbc.co.uk/food/recipes/roasted_leg_of_lamb_with_63091` (L55), `epicurious.com/recipes/recipe_views/views/108625` (L51), `womensweeklyfood.com.au/.../22181` (L30), `citymarket.coop/...` (L24), `errenskitchen.com/...` (L167), `mapleleaffarms.com/...` (L265), `linuxcentre.net/...` (L166), `reallancashireblackpuddings.co.uk/...` (L84), `frenchentree.com/...` (L60).
   - **HTTP 410 Gone (2):** `ourtableforseven.com/...` (L240), `eatingwell.com/recipe/250167/...` (L242).
   - **DNS failure (4):** `hub-uk.com` (L50), `sheepscreek.com` (L54), `southernfood.about.com` (L58), `eatwelldrinkbetter.com.au` (L145).
   - **Timeout / disconnect (2):** `waitrose.com` (L19, timeout), `lifestylefood.com.au` (L177, `RemoteDisconnected`).
3. **Bot/WAF blocks (18 canonical recipes):**
   - **HTTP 403 (15):** `taste.com.au` (8 URLs, Akamai "Access Denied"), `rasamalaysia.com` (L6, Cloudflare challenge), `tastesbetterfromscratch.com` (L357, Cloudflare challenge), `fairwaymarket.com` (L138, Cloudflare), `deliciousmagazine.co.uk` (L222, Cloudflare), `foodnetwork.com` (L32, Akamai), `bestrecipes.com.au` (L83, Akamai), `realfood.tesco.com` (L98, Akamai).
   - **HTTP 202 (3):** `express.co.uk` (L100, L102, L103 — empty-body AWS WAF JS challenge).
4. **Paywalls (3 hard + 1 soft):**
   - **Hard (HTTP 402):** 3 recipe URLs on `telegraph.co.uk` (L66, L267, L321) plus 1 non-recipe feature (L170).
   - **Soft (HTTP 200 with JSON-LD):** `cooking.nytimes.com/recipes/1015080-...` (L263) returns full `schema.org/Recipe` JSON-LD in raw HTML despite its subscriber paywall.

### Wayback Machine Recoverability (All 41 Dead Unique URLs Checked)

Queried `https://archive.org/wayback/available?url=...` for all **41** dead unique URLs (0 API errors):
- **Dead canonical recipes (36):** **35 / 36 (97.2%)** have an archived snapshot available (timestamps spanning 2007–2025).
- **Only unarchived dead recipe (1):** `http://www.frenchentree.com/languedoc-restaurants-wine/displayarticle.asp?id=25198&printversion=yes` (L60; the `&printversion=yes` query variant is unarchived).
- **All dead unique URLs including 5 non-recipes (41):** **39 / 41 (95.1%)** archived (the other miss is the dead restaurant listing `thefoodplace.co.uk`, L2).

---

## 3. Duplicates & Near-Duplicates

All 360 rows have an empty `description` column; 100 rows use `http://` and 260 use `https://`.

| Deduplication Layer | Extra Duplicate Rows | Remaining Unique |
| --- | ---: | ---: |
| Starting CSV rows | — | 360 |
| Exact URL duplicates (72 URLs repeated; 2 appear 3×) | −74 | 286 |
| Normalized URL duplicates (4 `http`/`https` pairs, 3 `#wprm`/`#tasty` anchor variants) | −7 | 279 |
| Live redirect-converged duplicates (`guardian.co.uk` → `theguardian.com`; old `bbcgoodfood.com/recipes/1052/...` → new slug) | −2 | 277 |
| **Total URL-level duplicates** | **−83 (23.1%)** | **277** |

- **Exact duplicate examples:** `allrecipes.com.au/recipe/5405/greek-moussaka.aspx` (L80, L143, L193 — 3×); `thelittleepicurean.com/2014/01/slow-cooker-asian-braised-beef.html` (L81, L144, L191 — 3×); 70 additional URLs duplicated 2× (consistent with importing overlapping bookmark folders).
- **Scheme / fragment variants (7 pairs):**
  - `http` vs `https`: `bbc.co.uk/.../cheshiresoupwithfrie_92118`, `bbc.co.uk/.../dauphinoisepotatoes_90205`, `food.com/.../normandy-pork-tenderloin-214781`, `hairybikers.com/recipes/view/steak-diane`.
  - Jump-to-recipe fragments: `lifeisbutadish.com/slow-cooker-brisket/#tasty-recipes-14719-jump-target`, `recipetineats.com/leek-and-potato-soup/#wprm-recipe-container-23935`, `scrummylane.com/greek-lamb-.../#wprm-recipe-container-5756`.
- **`group_key` duplicates:** 284 unique `group_key` values (76 extra rows across 73 repeated keys). Zero cases of a repeated `group_key` mapping to two different normalized URLs — `group_key` is purely a normalized title key and misses URL variants whose bookmark titles differed slightly (e.g., `bbcgoodfood.com` L9 vs newer bookmark).
- **Same-dish near-duplicates across different sites (~15–20 dish clusters):** Not true duplicates (distinct authors/versions), but worth surfacing during curation or keeping as variants:
  - *Beef Wellington*: `allrecipes.com` (dead 404) & `simplyrecipes.com` (live)
  - *Spaghetti Carbonara*: `bbcgoodfood.com`, `simplyrecipes.com`, `taste.com.au` (403)
  - *Devilled Kidneys*: `bbc.com` & `theguardian.com`
  - *Kedgeree*: `bbcgoodfood.com` & `jamieoliver.com`
  - *Bouillabaisse*: `simplyrecipes.com` & `bbcgoodfood.com`
  - *Seafood Risotto*: `jamieoliver.com` & `taste.com.au` (403)
  - *White Wine Sauce*: `myrecipes.com` (soft-dead) & `eatingwell.com` (live)
  - *Osso Bucco*: `allrecipes.com.au` (soft-dead) & `taste.com.au` (403)
  - *Pork Fillet Stuffed with Black Pudding*: `saturdaykitchenrecipes.com` (live) & `linuxcentre.net` (dead mirror of BBC Food)
  - *Slow Cooker Sausage Casserole*: `slowcookingperfected.com`, `slowcookerclub.com`, `tamingtwins.com`
  - *Slow Cooker Lamb Kleftiko*: `supergoldenbakes.com`, `womensweeklyfood.com.au`, `scrummylane.com`

---

## 4. Dominant Domains & Structured Data Coverage

The 360 rows span **143 unique domains**, led by UK, NZ, AU, and US mainstream recipe publishers:

| Domain | Rows | Unique URLs | Live | Live w/ JSON-LD | Blocked | Dead |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `bbc.co.uk` | 28 | 21 | 20 | 20 | 0 | 1 |
| `bbcgoodfood.com` | 25 | 20 | 20 | 19* | 0 | 0 |
| `recipetineats.com` | 20 | 17 | 17 | 17 | 0 | 0 |
| `allrecipes.com.au` | 10 | 5 | 0 | 0 | 0 | 5 |
| `allrecipes.com` | 9 | 8 | 7 | 7 | 0 | 1 |
| `taste.com.au` | 9 | 8 | 0 | 0 | 8 | 0 |
| `food.com` | 7 | 6 | 6 | 6 | 0 | 0 |
| `thespruceeats.com` | 7 | 6 | 6 | 6 | 0 | 0 |
| `jamieoliver.com` | 7 | 6 | 6 | 6 | 0 | 0 |
| `simplyrecipes.com` | 6 | 5 | 5 | 5 | 0 | 0 |
| `theguardian.com` | 5 | 3 | 3 | 0 | 0 | 0 |
| `epicurious.com` | 5 | 3 | 2 | 2 | 0 | 1 |
| `telegraph.co.uk` | 5 | 4 | 0 | 0 | 4 | 0 |
| `delish.com` | 5 | 4 | 4 | 4 | 0 | 0 |
| `deliaonline.com` | 4 | 2 | 2 | 0 (Microdata) | 0 | 0 |
| `dish.co.nz` | 4 | 3 | 3 | 0 | 0 | 0 |
| `nzherald.co.nz` | 4 | 4 | 4 | 3 | 0 | 0 |
| `eatingwell.com` | 4 | 3 | 2 | 2 | 0 | 1 |

*\*The 1 non-JSON-LD URL on `bbcgoodfood.com` is the non-recipe "10 steak sauces" roundup (L244); 100% of live BBC Good Food recipes emit JSON-LD.*

### `schema.org/Recipe` Coverage Across Live Canonical Recipes (n = 206)

| Structured Data Format | Count | Share | Notes |
| --- | ---: | ---: | --- |
| **`schema.org/Recipe` JSON-LD** | 181 | **87.9%** | Includes 2 sites (`loveandlemons.com`, `heinens.com`) using unquoted HTML5 `<script type=application/ld+json>` |
| **`schema.org/Recipe` Microdata only** | 6 | **2.9%** | `deliaonline.com` (×2), `hairybikers.com`, `luvaduck.com.au`, `foodlovers.co.nz`, `hillstreetgrocer.com` |
| **Unstructured HTML (no Recipe schema)** | 19 | **9.2%** | `theguardian.com` (×3), `dish.co.nz` (×3), `stuff.co.nz` (×2), `recipes.anovaculinary.com`, `nzherald.co.nz/viva`, `rickstein.com`, `allysongofton.co.nz`, `grouprecipes.com`, `ehow.com`, `healthylivingmarket.com`, `riversidefarms.co.nz`, `saturdaykitchenrecipes.com`, `tastefullysimple.com`, `tonychachere.com` |

---

## 5. Implications for Downstream Seed-Import Strategy (`#8`)

1. **Deduplicate before fetching:** Normalize scheme (`http` → `https`), strip `www.`, trailing slashes, and `#fragment` jump anchors, and also deduplicate post-redirect by canonical `final_url`. That immediately eliminates **83 redundant rows (23.1%)**.
2. **Filter out the 14 non-recipes upfront** (restaurants, shop homepages, conversion tables, directories, multi-recipe roundups, technique guides) — either via a curated exclusion list for this seed file or by flagging pages that lack a single recipe structure during import.
3. **Detect soft-dead HTTP 200 redirects explicitly:** Treat redirects from a deep recipe path to a site root (`/`, `/recipes`, `/eatwell/`, `/search?q=...`) or parked/closed pages as **dead**, not live — otherwise 17 dead recipes will silently import junk or fail extraction.
4. **JSON-LD + Microdata gets 90.8% of live recipes deterministically:** Build the primary extractor on a real HTML DOM parser (not quote-assuming regexes, because sites like `loveandlemons.com` omit quotes on `type=application/ld+json`) supporting JSON-LD (`@type: "Recipe"`, `@graph`, array `@type`) plus Microdata (`itemtype="...schema.org/Recipe"`). Reserve LLM/readability fallback for the remaining **19 unstructured live recipes (9.2%)**.
5. **Wayback Machine is a high-yield recovery path for dead links:** With **35/36 (97.2%)** dead recipes archived on `web.archive.org`, an automated Wayback fallback (fetching `https://web.archive.org/web/{timestamp}id_/{url}` and running the same JSON-LD/Microdata/LLM extractor) can recover almost the entire dead tail.
6. **Plan a separate path for WAF-blocked & paywalled URLs (21 canonical recipes):** Plain HTTP clients are blocked on `taste.com.au` (8), `express.co.uk` (3), Cloudflare-protected blogs (4), and `telegraph.co.uk` (3, HTTP 402). Options for `#8`: (a) Wayback Machine snapshots for WAF-blocked sites, (b) headless browser / user-pasted HTML / browser extension import for WAF/paywalled pages, or (c) skip with a clear "manual import needed" status in the import report.
