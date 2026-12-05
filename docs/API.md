# Recipe Lab HTTP API

All JSON API endpoints live under `/api/*` and return `{ "error": "..." }` on error.

## Authentication & Edge Security

### Edge Origin Verification (`X-Origin-Verify`)

- `APP_ENV` must be explicitly set to `prod` or `dev`; any unset or unrecognized value fails startup.
- In `APP_ENV=prod`, the server refuses to start unless `ORIGIN_VERIFY_SECRET`, `SESSION_SECRET`, and an `https://` `PUBLIC_BASE_URL` are configured.
- Whenever `ORIGIN_VERIFY_SECRET` is configured, every request except `GET /healthz` must include a matching `X-Origin-Verify` header (compared in constant time) or receives `403 { "error": "forbidden" }`.

### Auth Resolution Order (`/api/*`)

`GET /healthz`, `GET /privacy`, `GET /terms`, `GET /api/auth/login`, `GET /api/auth/callback`, `POST /api/auth/logout`, and `POST /api/preview-requests` are handled outside the authenticated `/api/*` middleware. All other `/api/*` endpoints resolve identity in this order:

1. **Static Bearer Token (Agent Access)**:
   - Checked first whenever an `Authorization` header is present.
   - Requires `AGENT_API_TOKEN` to be set, `Authorization: Bearer <token>` to match in constant time, and `AGENT_USER_EMAIL` to exist in `household_members`.
   - **Fail closed**: any invalid `Authorization` header, unset token, or non-member `AGENT_USER_EMAIL` returns `401 { "error": "unauthorized" }` immediately without falling back to cookies or `DEV_USER_EMAIL`.
   - Skips CSRF checks and tags structured logs with `auth_method: "bearer"`.
2. **Google OIDC Rolling Session Cookie**:
   - Signed `HttpOnly`, `SameSite=Lax` (`Secure` in `APP_ENV=prod`) cookie (`recipelab_session`) with a 30-day rolling expiry.
   - Every authenticated request re-checks `household_members` so removing a member from `ALLOWED_EMAILS` revokes existing sessions immediately (`401`).
   - State-changing requests (`POST`, `PUT`, `PATCH`, `DELETE`) enforce CSRF protection: either a matching `Origin` (or `Referer` when `Origin` is absent) against `PUBLIC_BASE_URL`, or a non-empty `X-Requested-With` header. Mismatches return `403 { "error": "csrf check failed" }`.
   - Tags structured logs with `auth_method: "cookie"`.
3. **Local Dev Bypass**:
   - Only active when `APP_ENV=dev`, `DEV_USER_EMAIL` is set to an allowlisted household member, and neither `Authorization` nor a session cookie is sent.
   - Tags structured logs with `auth_method: "dev"`.

## Auth Endpoints

### `GET /api/auth/login`

Starts Google OIDC sign-in by setting a short-lived `recipelab_oauth_state` cookie and redirecting (`302 Found`) to Google's authorization endpoint. Returns `503` if Google OIDC is not configured.

### `GET /api/auth/callback`

Validates the OAuth `state` parameter against `recipelab_oauth_state`, exchanges `code` for an ID token, verifies `email_verified: true` and membership in `household_members`, sets the 30-day rolling `recipelab_session` cookie, and redirects (`302 Found`) to `/`.

**Errors**: `400` on missing/mismatched `state` or missing `code`, `401` on OIDC exchange/verification failure, `403` on unverified email or non-member.

### `POST /api/auth/logout`

Clears the `recipelab_session` cookie and returns `204 No Content`. When a session cookie is present, enforces the same CSRF check (`Origin`/`Referer` match or `X-Requested-With`).

### `POST /api/preview-requests`

Unauthenticated endpoint for capturing private preview access requests from the public landing page. Enforces CSRF checks (`Origin`/`Referer` match or `X-Requested-With`), a 4 KiB request body cap, a hidden `website` honeypot field, and per-IP rate limiting (5 requests per 15 minutes).

**Request body (`application/json`)**

```json
{
  "name": "Alex Rivera",
  "email": "alex@example.com",
  "referral_code": "KITCHEN-FRIENDS"
}
```

- `name` (required): trimmed string, max 120 characters.
- `email` (required): valid email address, normalized to lowercase, max 254 characters.
- `referral_code` (optional): trimmed string, max 64 characters.

**Response (`201 Created`)**

```json
{
  "id": "b6d9f35c-...",
  "status": "received"
}
```

**Errors**: `400` on validation/JSON error, `403` on CSRF failure, `429` when rate-limited.

### `GET /api/preview-requests`

Authenticated endpoint returning captured private preview requests ordered newest first.

**Response (`200 OK`)**

```json
{
  "preview_requests": [
    {
      "id": "b6d9f35c-...",
      "name": "Alex Rivera",
      "email": "alex@example.com",
      "referral_code": "KITCHEN-FRIENDS",
      "created_at": "2026-12-06T00:00:00Z"
    }
  ]
}
```

### `GET /api/me`

Returns the currently authenticated household member.

**Response (`200 OK`)**

```json
{
  "email": "stu@example.com",
  "display_name": "Stu",
  "wake_lock_default": true,
  "created_at": "2026-01-01T00:00:00Z",
  "updated_at": "2026-01-01T00:00:00Z"
}
```

**Errors**: `401` when unauthenticated.

### `PATCH /api/me/profile`

Updates the signed-in household member's personal profile (`display_name` and/or **Cook Mode** `wake_lock_default`) in `household_members`.

**Request body (`application/json`)**

```json
{
  "display_name": "Stuart Mace",
  "wake_lock_default": false
}
```

- `display_name` (optional): trimmed non-empty string.
- `wake_lock_default` (optional): boolean default for the **Cook Mode** Screen Wake Lock toggle.

**Response (`200 OK`)**: Full updated household member JSON (same shape as `GET /api/me`).

**Errors**: `400` on invalid JSON or empty `display_name`, `401` when unauthenticated, `403` on cookie CSRF failure.

## Settings & Backup Export

### `GET /api/settings`

Returns the household `instance_config` singleton (`cookbook_title` and IANA `timezone`).

**Response (`200 OK`)**

```json
{
  "cookbook_title": "Recipe Lab",
  "timezone": "Pacific/Auckland",
  "updated_at": "2026-01-01T00:00:00Z"
}
```

**Errors**: `401` when unauthenticated.

### `PATCH /api/settings`

Partially updates the household `instance_config` (`cookbook_title` and/or `timezone`). Validates `timezone` as a real IANA timezone identifier via `time.LoadLocation` before saving.

**Request body (`application/json`)**

```json
{
  "cookbook_title": "The Mace Kitchen",
  "timezone": "Australia/Sydney"
}
```

- `cookbook_title` (optional): trimmed non-empty string.
- `timezone` (optional): valid IANA timezone identifier (e.g. `Pacific/Auckland`, `Australia/Sydney`, `UTC`; rejects empty or `Local`).

**Response (`200 OK`)**: Full updated settings JSON (same shape as `GET /api/settings`).

**Errors**: `400` on invalid JSON, empty `cookbook_title`, or invalid IANA `timezone`, `401` when unauthenticated, `403` on cookie CSRF failure.

### `GET /api/export`

Returns a portable, indented JSON backup (`Content-Disposition: attachment; filename="recipe-lab-backup-YYYY-MM-DD.json"`) containing `instance_config`, active `tags`, all **Recipes** (each with its tags, **Sources**, **Active** version, and all **Recipe Versions**), plus top-level `recipe_versions`, `sources`, and `meal_entries`.

**Response (`200 OK`)**

```json
{
  "exported_at": "2026-03-05T18:00:00Z",
  "instance_config": {
    "cookbook_title": "Recipe Lab",
    "timezone": "Pacific/Auckland",
    "updated_at": "2026-01-01T00:00:00Z"
  },
  "tags": ["baking", "italian"],
  "recipes": [
    {
      "id": "uuid",
      "title": "Sourdough Focaccia",
      "description": "Overnight high-hydration tray bake",
      "hero_image_key": null,
      "is_favourite": false,
      "is_retired": false,
      "is_tried": false,
      "in_cook_next": false,
      "created_by": "stu@example.com",
      "created_at": "2026-01-01T00:00:00Z",
      "updated_at": "2026-01-01T00:00:00Z",
      "tags": ["baking", "italian"],
      "sources": [],
      "active_version": { "...": "..." },
      "versions": [{ "...": "..." }]
    }
  ],
  "recipe_versions": [{ "...": "..." }],
  "sources": [{ "...": "..." }],
  "meal_entries": [
    {
      "id": "uuid",
      "meal_date": "2026-03-05",
      "recipe_id": "uuid",
      "version_id": "uuid",
      "status": "cooked",
      "notes": "Turned out great",
      "cooked_by": "stu@example.com",
      "created_by": "stu@example.com",
      "created_at": "2026-03-05T18:00:00Z",
      "updated_at": "2026-03-05T18:00:00Z"
    }
  ]
}
```

**Errors**: `401` when unauthenticated.

## Health

### `GET /healthz`

Returns `200 OK` when SQLite is reachable, or `503 Service Unavailable` otherwise.

```json
{
  "status": "ok"
}
```

## Recipes

### `GET /api/recipes`

Lists **Recipes** in the **Library** with optional status filtering, multi-tag AND filtering, sorting, and weighted SQLite FTS5 prefix search.

**Query parameters**

- `status` (optional, default `all`):
  - `all`: all non-**Retired** **Recipes** (`is_retired = 0`).
  - `favourites`: non-**Retired** **Recipes** with `is_favourite = true`.
  - `untried`: non-**Retired** **Recipes** with `is_tried = false`.
  - `tried`: non-**Retired** **Recipes** with `is_tried = true`.
  - `in_the_lab` (or `in_lab`): non-**Retired** **Recipes** that have at least one open **Experiment** (`role = 'experiment'`).
  - `retired`: **Retired** **Recipes** (`is_retired = 1`).
- `in_cook_next` (optional): `true`/`1` or `false`/`0` to filter by **Cook Next** shortlist status (`in_cook_next`).
- `tag` (optional, repeatable or comma-separated): flat lowercase tag filter. Multiple tags are combined with **AND** logic (e.g. `?tag=italian&tag=pasta`).
- `sort` (optional):
  - `recently_added` (default when `q` is empty): newest `created_at` first with `A–Z` title tie-breaker.
  - `recently_cooked`: most recently cooked (`MAX(meal_entries.date)` where `status = 'cooked'` descending, never-cooked **Recipes** last, `A–Z` title tie-breaker).
  - `least_recently_cooked`: least recently cooked (never-cooked **Recipes** first, then oldest `MAX(meal_entries.date)` where `status = 'cooked'` ascending, `A–Z` title tie-breaker).
  - `az`: alphabetical by title (`A–Z`).
  - When `q` is non-empty and `sort` is omitted, results are ordered by weighted FTS5 BM25 ranking (`title: 10.0`, `tags: 6.0`, non-archived `ingredients: 4.0`, `sources: 3.0`, non-archived `notes: 2.0`, **Meal Entry** `cook_notes: 1.5`).
- `q` (optional): live search query with prefix matching on the final token across title, tags, non-archived ingredients, **Sources**, non-archived notes, and **Meal Entry** cook notes. Excludes **Retired** **Recipes** unless `status=retired`, and always excludes **History** (`archived` **Recipe Versions**).

**Response (`200 OK`)**

```json
{
  "recipes": [
    {
      "id": "uuid",
      "title": "Sourdough Focaccia",
      "description": "Overnight high-hydration tray bake",
      "hero_image_key": null,
      "is_favourite": false,
      "is_retired": false,
      "is_tried": false,
      "in_cook_next": false,
      "created_by": "stu@example.com",
      "created_at": "2026-01-01T00:00:00Z",
      "updated_at": "2026-01-01T00:00:00Z",
      "tags": ["baking", "italian"],
      "servings": 8,
      "servings_unit": "slices",
      "prep_time_min": 30,
      "cook_time_min": 25,
      "in_the_lab": false,
      "open_experiment_count": 0,
      "variant_count": 1
    }
  ]
}
```

**Errors**: `400` on invalid `status` or `sort`, `401` when unauthenticated.

### `POST /api/recipes`

Creates a new **Recipe** (starting **Untried**, `is_tried: false`) with its **Active** **Recipe Version**, optional **Sources**, and optional `tags` (normalized to trimmed lowercase single-word or hyphenated tokens, case-insensitively deduplicated), and transactionally indexes it in `recipes_fts`.

**Request body (`application/json`)**

```json
{
  "title": "Sourdough Focaccia",
  "description": "Overnight high-hydration tray bake",
  "servings": 8,
  "servings_unit": "slices",
  "prep_time_min": 30,
  "cook_time_min": 25,
  "ingredients": [
    {
      "group": "Dough",
      "qty": 500,
      "unit": "g",
      "item": "strong bread flour",
      "note": "high protein",
      "original_text": "1 lb 2 oz bread flour"
    }
  ],
  "steps": [
    {
      "section": "Mix",
      "text": "Whisk flour, water, and starter until shaggy."
    }
  ],
  "notes": "Finish with flaky sea salt.",
  "tags": ["baking", "italian"],
  "in_cook_next": true,
  "sources": [
    {
      "kind": "url",
      "label": "Kenji's Focaccia",
      "url": "https://example.com/focaccia",
      "canonical_url": "https://example.com/focaccia"
    }
  ]
}
```

- `title` (required): non-empty string.
- `servings` (optional): defaults to `4` when omitted or `0`; must not be negative.
- `in_cook_next` (optional): boolean, pins the newly created **Recipe** to the **Cook Next** queue when `true`.
- `candidate_image_url` (optional): candidate hero photo URL from `POST /api/import`. When provided, the server fetches the image via the shared SSRF-safe HTTP client (up to 10 MB), normalizes EXIF orientation, resizes to `1600px` max width, encodes as JPEG, and attaches `hero_image_key`. Any fetch, SSRF, decode, or storage failure is logged and never blocks saving the **Recipe**.
- `ingredients[].original_text` (optional): original source text preserved when an imported ingredient was converted to NZ/UK metric units or terminology.
- `sources[].kind`: one of `url`, `wayback`, `book`, `person`; `sources[].label` is required. `sources[].canonical_url` is computed automatically for `url`/`wayback` **Sources** when omitted.

**Response (`201 Created`)**

```json
{
  "id": "uuid",
  "title": "Sourdough Focaccia",
  "description": "Overnight high-hydration tray bake",
  "hero_image_key": null,
  "is_favourite": false,
  "is_retired": false,
  "is_tried": false,
  "in_cook_next": false,
  "created_by": "stu@example.com",
  "created_at": "2026-01-01T00:00:00Z",
  "updated_at": "2026-01-01T00:00:00Z",
  "tags": [],
  "sources": [
    {
      "id": "uuid",
      "kind": "url",
      "label": "Kenji's Focaccia",
      "url": "https://example.com/focaccia",
      "canonical_url": "",
      "sort_order": 0
    }
  ],
  "active_version": {
    "id": "uuid",
    "recipe_id": "uuid",
    "role": "active",
    "name": "",
    "servings": 8,
    "servings_unit": "slices",
    "prep_time_min": 30,
    "cook_time_min": 25,
    "ingredients": [
      {
        "group": "Dough",
        "qty": 500,
        "unit": "g",
        "item": "strong bread flour",
        "note": "high protein"
      }
    ],
    "steps": [
      {
        "section": "Mix",
        "text": "Whisk flour, water, and starter until shaggy."
      }
    ],
    "notes": "Finish with flaky sea salt.",
    "what_changed": "",
    "parent_version_id": null,
    "created_by": "stu@example.com",
    "created_at": "2026-01-01T00:00:00Z",
    "updated_at": "2026-01-01T00:00:00Z"
  },
  "versions": [
    {
      "id": "uuid",
      "recipe_id": "uuid",
      "role": "active",
      "name": "",
      "servings": 8,
      "servings_unit": "slices",
      "prep_time_min": 30,
      "cook_time_min": 25,
      "ingredients": [
        {
          "group": "Dough",
          "qty": 500,
          "unit": "g",
          "item": "strong bread flour",
          "note": "high protein"
        }
      ],
      "steps": [
        {
          "section": "Mix",
          "text": "Whisk flour, water, and starter until shaggy."
        }
      ],
      "notes": "Finish with flaky sea salt.",
      "what_changed": "",
      "parent_version_id": null,
      "created_by": "stu@example.com",
      "created_at": "2026-01-01T00:00:00Z",
      "updated_at": "2026-01-01T00:00:00Z"
    }
  ]
}
```

**Errors**: `400` on invalid JSON or validation failure, `401` when unauthenticated.

### `GET /api/recipes/{id}`

Returns a **Recipe** by ID with its **Active** **Recipe Version** (`active_version`), all **Recipe Versions** (`versions`, ordered with `active` first, then `variant`, `experiment`, `archived`), **Sources**, and `tags`.

**Response (`200 OK`)**: Same JSON shape as `POST /api/recipes` (including `versions: [...]`).

**Errors**: `401` when unauthenticated, `404 { "error": "recipe not found" }` if not found.

### `PATCH /api/recipes/{id}`

Partially updates a **Recipe**'s metadata, flat lowercase `tags`, **Sources**, and status flags (`is_favourite`, `is_tried`, `is_retired`, `in_cook_next`), and transactionally reindexes `recipes_fts`. Unused tags (0 recipes) are pruned automatically inside the write transaction.

**Request body (`application/json`)** — all fields optional:

```json
{
  "title": "Rosemary Sourdough Focaccia",
  "description": "Crisp olive-oil tray bake",
  "tags": ["italian", "baking"],
  "is_favourite": true,
  "is_tried": true,
  "is_retired": false,
  "in_cook_next": true,
  "sources": [
    {
      "kind": "url",
      "label": "Kenji's Focaccia",
      "url": "https://example.com/focaccia"
    }
  ]
}
```

- When `title` is supplied, it must be non-empty.
- When `tags` is supplied, tags are normalized to lowercase hyphenated strings, deduplicated, and replace the Recipe's current tags.
- When `sources` is supplied, each entry requires `kind` (`url`, `wayback`, `book`, `person`) and non-empty `label`, and replaces the Recipe's current Sources in order.

**Response (`200 OK`)**: Full updated **Recipe** JSON (same shape as `GET /api/recipes/{id}`).

**Errors**: `400` on invalid JSON or validation failure, `401` when unauthenticated, `404 { "error": "recipe not found" }` if not found.

### `PATCH /api/recipes/{id}/versions/{vid}`

Edits an editable **Recipe Version** (`active`, `variant`, or `experiment`) in place without creating **History** entries, and transactionally reindexes `recipes_fts`.

**Request body (`application/json`)** — all fields optional:

```json
{
  "name": "High-Hydration Tray Bake",
  "what_changed": "Increased hydration and fermented overnight",
  "servings": 10,
  "servings_unit": "slices",
  "prep_time_min": 35,
  "cook_time_min": 25,
  "ingredients": [
    {
      "group": "Dough",
      "qty": 550,
      "unit": "g",
      "item": "strong bread flour"
    }
  ],
  "steps": [
    {
      "text": "Mix, bulk ferment overnight, dimple with olive oil, and bake."
    }
  ],
  "notes": "Add flaky sea salt and rosemary before baking."
}
```

- `name` and `what_changed` (optional): trimmed strings. For `variant` and `experiment` versions, `name` must not be empty when supplied.
- When `what_changed` is supplied on an open `experiment` version without manual `ingredients` or `steps`, the AI Experiment editor applies `what_changed` against the Experiment's base version (`parent_version_id`, or the Recipe's `active` version) to update `servings`, `servings_unit`, `prep_time_min`, `cook_time_min`, `ingredients`, `steps`, and `notes`.
- `prep_time_min` and `cook_time_min` may be set to `null` to clear the stored time.
- `servings`, `prep_time_min`, and `cook_time_min` must not be negative.

**Response (`200 OK`)**: Updated **Recipe Version** JSON.

**Errors**: `400` on invalid JSON or validation failure, `401` when unauthenticated, `403` on cookie CSRF failure, `404 { "error": "recipe version not found" }` if not found, `409 { "error": "archived recipe versions cannot be edited" }` when targeting an immutable `archived` version, `422` when AI Experiment editing produces an invalid draft, `502` on upstream AI editor failure, `503` when the AI Experiment editor is not configured.

## Lab, Experiments, Variants & History

### `GET /api/lab`

Returns all open **Experiments** (`role = 'experiment'`) across non-**Retired** **Recipes**, paired with each **Recipe**'s current **Active** **Recipe Version** and cook-log counts/notes for the **Experiment**.

**Response (`200 OK`)**

```json
{
  "experiments": [
    {
      "recipe_id": "uuid",
      "recipe_title": "Sourdough Focaccia",
      "hero_image_key": null,
      "active_version": { "...": "..." },
      "experiment": { "...": "..." },
      "cook_count": 1,
      "cook_logs": [
        {
          "id": "uuid",
          "meal_date": "2026-06-11",
          "notes": "Great caramelised crust",
          "cooked_by": "stu@example.com",
          "cooked_by_name": "Stu"
        }
      ],
      "cook_notes": ["Great caramelised crust"]
    }
  ]
}
```

**Errors**: `401` when unauthenticated.

### `POST /api/recipes/{id}/experiments`

Forks an **Active** version or **Variant** into a new open **Experiment** (`role = 'experiment'`) from a free-text `what_changed` note. Uses the AI Experiment editor (Azure AI Foundry in `prod`, deterministic rule-based editor in `dev`) to apply the described tweaks or pasted recipe changes against the parent version (`parent_version_id`, defaulting to the **Recipe**'s current **Active** version), producing structured `servings`, `servings_unit`, `prep_time_min`, `cook_time_min`, `ingredients`, `steps`, `notes`, and an editable short `name` (when `name` is omitted), and transactionally reindexes `recipes_fts`.

**Request body (`application/json`)**

```json
{
  "what_changed": "Swap butter for brown butter, double the garlic, cut bake time by 5 mins",
  "name": "Brown Butter & 2x Garlic",
  "parent_version_id": "uuid"
}
```

- `what_changed` (required): non-empty string describing the tweaks, notes, or modified recipe being tried.
- `name` (optional): custom short title; generated from the AI edit / `what_changed` when omitted.
- `parent_version_id` (optional): ID of an `active` or `variant` **Recipe Version** on the same **Recipe**; defaults to the current `active` version.

**Response (`201 Created`)**: Newly created `experiment` **Recipe Version** JSON.

**Errors**: `400` on missing `what_changed` or invalid `parent_version_id`, `401` when unauthenticated, `403` on cookie CSRF failure, `404` if recipe or parent version is not found, `422` when AI Experiment editing produces an invalid draft, `502` on upstream AI editor failure, `503` when the AI Experiment editor is not configured.

### `POST /api/recipes/{id}/versions/{vid}/make-active`

Atomically demotes the **Recipe**'s current **Active** version (`role = 'active'`) to `archived` in **History** (assigned a fallback title if its `name` was blank) and promotes the target **Experiment** or **Variant** (`{vid}`) to `active` in a single SQLite write transaction. Preserves all existing `meal_entries` links (`version_id` references remain unchanged), enforces the single-**Active** invariant (`idx_recipe_versions_one_active`), and transactionally reindexes `recipes_fts` (excluding `archived` versions).

**Response (`200 OK`)**: Promoted `active` **Recipe Version** JSON.

**Errors**: `400` when targeting an `archived` version, `401` when unauthenticated, `403` on cookie CSRF failure, `404` if recipe or version is not found.

### `POST /api/recipes/{id}/versions/{vid}/keep-as-variant`

Converts an open **Experiment** (`role = 'experiment'`) into a named **Variant** (`role = 'variant'`) alongside the **Active** version, and transactionally reindexes `recipes_fts`.

**Request body (`application/json`, optional)**

```json
{
  "name": "Air Fryer Crisp"
}
```

- `name` (optional): overrides the **Variant**'s name; falls back to the **Experiment**'s existing `name` (or auto-generated title from `what_changed`).

**Response (`200 OK`)**: Updated `variant` **Recipe Version** JSON.

**Errors**: `400` if version is not an `experiment` or resulting `name` is empty, `401` when unauthenticated, `403` on cookie CSRF failure, `404` if recipe or version is not found.

### `POST /api/recipes/{id}/versions/{vid}/archive`

Moves an **Experiment** or **Variant** to immutable **History** (`role = 'archived'`) and transactionally reindexes `recipes_fts` so **History** content is excluded from **Library** search. The **Active** version cannot be archived directly (`400 Bad Request`).

**Response (`200 OK`)**: Updated `archived` **Recipe Version** JSON.

**Errors**: `400 { "error": "cannot archive the active version" }` when targeting the `active` version, `401` when unauthenticated, `403` on cookie CSRF failure, `404` if recipe or version is not found.

### `POST /api/recipes/{id}/image`

Uploads or replaces a **Recipe**'s optional single hero photo.

- **Request**: `multipart/form-data` with file field `image`, accepting JPEG, PNG, or WebP up to 10 MB.
- Normalizes JPEG EXIF orientation, resizes images wider than `1600px` down to `1600px` preserving aspect ratio, encodes as JPEG, and stores in Azure Blob Storage (`AZURE_STORAGE_ACCOUNT` / `AZURE_IMAGES_CONTAINER`) in production or `LOCAL_IMAGES_DIR` in local dev.

**Response (`200 OK`)**: Full updated **Recipe** JSON with `hero_image_key` populated.

**Errors**: `400` on missing, corrupt, or unsupported image, `401` when unauthenticated, `404` if recipe not found, `413` if upload exceeds 10 MB.

### `GET /api/recipes/{id}/image`

Serves the **Recipe**'s hero photo to authenticated household members.

**Response (`200 OK`)**:
- `Content-Type: image/jpeg`
- `Cache-Control: private, max-age=86400`
- Raw JPEG bytes.

**Errors**: `401` when unauthenticated, `404` if recipe or hero photo is not found.

### `DELETE /api/recipes/{id}/image`

Removes the **Recipe**'s hero photo and clears `hero_image_key`.

**Response (`204 No Content`)**

**Errors**: `401` when unauthenticated, `404 { "error": "recipe not found" }` if recipe not found.

## Quick Import

### `POST /api/import`

Fetches a recipe URL (via an SSRF-safe HTTP client blocking loopback, RFC 1918 private, link-local, CGNAT, and cloud metadata IPs on both initial dial and redirects, with a 15-second timeout and 5 MB response body limit) or accepts pasted recipe text, extracts `schema.org/Recipe` JSON-LD (flattening `@graph` arrays and unquoted `<script type=application/ld+json>` attributes) with cleaned readable text fallback, and structures an **ephemeral** recipe draft via Azure AI Foundry (`gpt-5.4-nano` with `reasoning_effort: "none"` and strict `json_schema` Structured Outputs, automatically retrying once with `gpt-5.4-mini` on schema failure or empty ingredients/steps).

- **Ephemeral Draft Contract**: `POST /api/import` **never** writes to SQLite. The user reviews and edits the returned `draft` in the Quick Import studio before explicitly saving via `POST /api/recipes` (starting **Untried**, with optional `in_cook_next: true`).
- **NZ/UK Metric & Culinary Normalization**: US imperial weights/volumes (`oz`, `lb`, `fl oz`, `pt`, `qt`, butter sticks, and convertible non-trivial cups) and temperatures (`°F`) are converted to NZ/UK metric (`g`, `kg`, `ml`, `L`, `°C`, preserving `tsp`/`tbsp`), and US culinary terms are normalized to NZ/UK equivalents (`cilantro` → `coriander`, `scallions` → `spring onions`, `arugula` → `rocket`, `eggplant` → `aubergine`, `zucchini` → `courgette`, `bell pepper` → `capsicum`, `all-purpose flour` → `plain flour`, `heavy cream` → `cream`, `broiling` → `grilling`, etc.). Whenever an ingredient is converted or renamed, `original_text` preserves the verbatim source line.

**Request body (`application/json`)**

```json
{
  "url": "https://example.com/coriander-chicken-tacos",
  "text": "",
  "retry_smarter": false,
  "ignore_duplicate": false,
  "try_wayback": false,
  "attached_source": {
    "kind": "url",
    "label": "example.com",
    "url": "https://example.com/coriander-chicken-tacos",
    "canonical_url": "https://example.com/coriander-chicken-tacos"
  }
}
```

- Provide either `url` (`http://` or `https://`) or `text` (non-empty pasted recipe text).
- `retry_smarter` (optional): when `true` (triggered by the user clicking **"Try again"** in the review UI), skips `gpt-5.4-nano` and runs the extraction directly with `gpt-5.4-mini`.
- `ignore_duplicate` (optional): when `true`, bypasses the Stage 1 pre-fetch canonical URL duplicate check and extracts the recipe anyway.
- `try_wayback` (optional): when `true`, queries the Wayback Machine availability/CDX API via the SSRF-safe HTTP client, fetches the closest archived HTTP 200 snapshot, extracts the recipe, and attaches both the original `url` **Source** and the archived `wayback` **Source** to `draft.sources`.
- `attached_source` (optional): preserves the original URL **Source** on the resulting `draft.sources` when extracting pasted recipe text after a `blocked`, `dead`, or `not_recipe` URL outcome.

**Discriminated Domain Outcomes (`200 OK`)**

All 5 domain outcomes return `200 OK` discriminated by `status`:

1. **`status: "ok"`** — Structured recipe draft ready for review, with optional Stage 2 normalized-title `possible_duplicate` warning (`{ "id": "...", "title": "..." } | null`) and optional `draft.candidate_image_url`:

```json
{
  "status": "ok",
  "draft": {
    "title": "Coriander Lime Chicken Tacos",
    "description": "Charred chicken thighs with fresh coriander and spring onions.",
    "servings": 4,
    "servings_unit": "servings",
    "prep_time_min": 15,
    "cook_time_min": 12,
    "ingredients": [
      {
        "group": "",
        "qty": 680,
        "unit": "g",
        "item": "boneless chicken thighs",
        "note": "cut into bite-size pieces",
        "original_text": "1.5 lbs boneless chicken thighs"
      },
      {
        "group": "",
        "qty": 30,
        "unit": "g",
        "item": "fresh coriander",
        "note": "chopped",
        "original_text": "1/2 cup chopped cilantro"
      }
    ],
    "steps": [
      {
        "section": "",
        "text": "Preheat grill or cast-iron pan to 200°C (400°F)."
      }
    ],
    "notes": "Serve with warm corn tortillas.",
    "tags": ["mexican", "chicken", "dinner", "weeknight", "quick"],
    "sources": [
      {
        "kind": "url",
        "label": "Example Kitchen",
        "url": "https://example.com/coriander-chicken-tacos",
        "canonical_url": "https://example.com/coriander-chicken-tacos"
      }
    ],
    "candidate_image_url": "https://example.com/images/tacos.jpg"
  },
  "raw_source": "{ ... }",
  "retried_smarter_pass": false,
  "possible_duplicate": null
}
```

2. **`status: "duplicate"`** — Stage 1 pre-fetch canonical URL match against an existing non-**Retired** **Recipe** (normalized across `http`/`https`, `www.`, trailing `/`, tracking query params `utm_*`/`fbclid`/`gclid`, and `#wprm`/`#tasty`/`#recipe` fragments) with zero upstream HTTP fetch and zero AI cost:

```json
{
  "status": "duplicate",
  "existing_recipe": {
    "id": "uuid",
    "title": "Coriander Lime Chicken Tacos"
  }
}
```

3. **`status: "dead"`** — Upstream `404`/`410`/`5xx`/DNS/timeout failure, closed storefront notice, or soft-dead redirect (deep recipe URL redirecting to `/`, a generic category/hub page, or `/search`):

```json
{
  "status": "dead",
  "url": "https://example.com/recipes/old-tacos",
  "reason": "That recipe link redirected to a generic landing or search page instead of a recipe.",
  "can_try_wayback": true
}
```

4. **`status: "blocked"`** — Upstream `401`/`402`/`403`/`202`/`429` paywall, WAF/Cloudflare challenge, or JS-only shell. Returns `attached_source` so the client can transition straight to **"Paste recipe text"** with the original URL pre-attached:

```json
{
  "status": "blocked",
  "url": "https://example.com/recipes/paywalled-tacos",
  "reason": "This site blocked automated access (paywall or bot protection). Copy and paste the recipe text below — we have already attached the original link as a Source.",
  "attached_source": {
    "kind": "url",
    "label": "example.com",
    "url": "https://example.com/recipes/paywalled-tacos",
    "canonical_url": "https://example.com/recipes/paywalled-tacos"
  }
}
```

5. **`status: "not_recipe"`** — Extractor determined `is_recipe == false` (or no structured recipe could be extracted):

```json
{
  "status": "not_recipe",
  "url": "https://example.com/articles/cast-iron-seasoning",
  "reason": "This looks like an article about cast-iron seasoning rather than a recipe.",
  "attached_source": {
    "kind": "url",
    "label": "How to Season Cast Iron",
    "url": "https://example.com/articles/cast-iron-seasoning",
    "canonical_url": "https://example.com/articles/cast-iron-seasoning"
  }
}
```

**Errors**: `400` on missing/invalid input or SSRF-blocked non-public URL, `401` when unauthenticated, `413` when the upstream response body exceeds the 5 MB limit, `502` when AI extraction fails unexpectedly, `503` when recipe import is not configured.

## Meals & Ideas

### `GET /api/meals`

Lists **Meal Entries** with optional `upcoming` filter (`status = 'planned'` and `meal_date >= today` in `instance_config.timezone`), `status` filter, `recipe_id` filter, and text filtering (`q` across linked **Recipe** title, cook `notes`, and `cooked_by` display name or email). Also returns `today` (`YYYY-MM-DD`) evaluated in the household timezone (`instance_config.timezone`, defaulting to `Pacific/Auckland`).

When `upcoming=1` (or `upcoming=true`), entries are ordered chronologically (`meal_date ASC, created_at ASC`). Otherwise entries are ordered newest-first (`meal_date DESC, created_at DESC`).

**Query parameters**

- `upcoming` (optional): `1` or `true` to return **Upcoming Planned** entries (`status = 'planned'` and `meal_date >= today` in `instance_config.timezone`).
- `status` (optional): `planned`, `cooked`, or `skipped`.
- `recipe_id` (optional): filter entries linked to a specific **Recipe** ID.
- `q` (optional): case-insensitive substring filter across **Recipe** title, `notes`, and `cooked_by` name/email.

**Response (`200 OK`)**

```json
{
  "today": "2026-06-10",
  "meals": [
    {
      "id": "uuid",
      "meal_date": "2026-06-10",
      "recipe_id": "uuid",
      "recipe_title": "Sourdough Focaccia",
      "hero_image_key": null,
      "version_id": "uuid",
      "version_role": "active",
      "version_name": "",
      "status": "planned",
      "notes": "Serve with soup",
      "cooked_by": null,
      "cooked_by_name": "",
      "created_by": "stu@example.com",
      "created_at": "2026-06-10T00:00:00Z",
      "updated_at": "2026-06-10T00:00:00Z"
    }
  ]
}
```

**Errors**: `400` on invalid `upcoming` or `status`, `401` when unauthenticated.

### `POST /api/meals`

Creates a **Meal Entry** linked to a **Recipe** (`recipe_id`) on a calendar `meal_date` (`YYYY-MM-DD`).
- If `version_id` is omitted, defaults to the **Recipe**'s **Active** **Recipe Version** (`role = 'active'`).
- When `status` is `"cooked"`, atomically sets `recipes.is_tried = 1` and `recipes.in_cook_next = 0`, defaults `cooked_by` to the authenticated household member when `cooked_by` is omitted (an explicit `"cooked_by": null` preserves `null`), and re-indexes `recipes_fts` (including `meal_entries.notes` in `cook_notes`) inside the same SQLite write transaction.

**Request body (`application/json`)**

```json
{
  "meal_date": "2026-06-10",
  "recipe_id": "uuid",
  "version_id": "uuid",
  "status": "planned",
  "notes": "Double the garlic"
}
```

**Response (`201 Created`)**: Full **Meal Entry** JSON object.

**Errors**: `400` on missing/invalid `meal_date` (`YYYY-MM-DD`), missing `recipe_id`, invalid `status`, or invalid `version_id`; `401` when unauthenticated; `404` when `recipe_id` does not exist.

### `PATCH /api/meals/{id}`

Partially updates a **Meal Entry** (`meal_date`, `version_id`, `status`, `notes`, `cooked_by`).
- Transitioning `status` into `"cooked"` (`prevStatus != "cooked"`) atomically marks the linked **Recipe** as **Tried** (`is_tried = 1`), clears **Cook Next** (`in_cook_next = 0`), and defaults `cooked_by` to the authenticated household member when `cooked_by` is omitted and not already set.
- Editing an already-`"cooked"` entry (for example updating `notes` or `meal_date`) does not re-clear **Cook Next** or overwrite `cooked_by`. Supplying `"cooked_by": null` explicitly clears `cooked_by` to `null`. Every update re-indexes `recipes_fts` in the same SQLite transaction.

**Request body (`application/json`)**

```json
{
  "status": "cooked",
  "notes": "Crisped nicely at 230C"
}
```

**Response (`200 OK`)**: Updated **Meal Entry** JSON object.

**Errors**: `400` on invalid `meal_date`, `version_id`, or `status`; `401` when unauthenticated; `404 { "error": "meal entry not found" }` if not found.

### `DELETE /api/meals/{id}`

Deletes a **Meal Entry** and transactionally re-indexes the linked **Recipe** in `recipes_fts`. Returns `204 No Content`.

**Errors**: `401` when unauthenticated, `404 { "error": "meal entry not found" }` if not found.

### `GET /api/ideas`

Returns up to 3 random active (`is_retired = 0`) **Recipes** for the **Ideas** card on **Meals & Ideas**, automatically excluding any **Recipe** already in **Cook Next** (`in_cook_next = 1`) or scheduled in **Upcoming Planned** (`status = 'planned'` with `meal_date >= today` in `instance_config.timezone`).

**Query parameters**

- `scope` (optional, default `all`):
  - `all`: all eligible non-**Retired** **Recipes**.
  - `untried`: eligible non-**Retired** **Recipes** with `is_tried = false`.
  - `favourites`: eligible non-**Retired** **Recipes** with `is_favourite = true`.

**Response (`200 OK`)**

```json
{
  "ideas": [
    {
      "id": "uuid",
      "title": "Chickpea Tikka Masala",
      "description": "",
      "hero_image_key": null,
      "is_favourite": true,
      "is_retired": false,
      "is_tried": true,
      "in_cook_next": false,
      "created_by": "stu@example.com",
      "created_at": "2026-01-01T00:00:00Z",
      "updated_at": "2026-01-01T00:00:00Z",
      "tags": ["indian", "weeknight"],
      "servings": 4,
      "servings_unit": "",
      "prep_time_min": null,
      "cook_time_min": null
    }
  ]
}
```

**Errors**: `400` on invalid `scope`, `401` when unauthenticated.

## Tags

### `GET /api/tags`

Returns all active tags (those attached to at least one **Recipe**, sorted by recipe count descending then `A–Z`) along with the 30-tag flat lowercase starter vocabulary.

**Response (`200 OK`)**

```json
{
  "tags": [
    { "name": "weeknight", "count": 4 },
    { "name": "italian", "count": 2 }
  ],
  "starter_vocabulary": [
    "breakfast", "lunch", "dinner", "side", "dessert", "baking", "snack", "sauce",
    "italian", "asian", "indian", "mexican", "mediterranean", "middle-eastern", "british",
    "chicken", "beef", "pork", "lamb", "seafood", "vegetarian", "vegan", "pasta", "noodles", "rice",
    "weeknight", "quick", "slow-cook", "one-pot", "bbq"
  ]
}
```

**Errors**: `401` when unauthenticated.
