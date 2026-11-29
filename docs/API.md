# Recipe Lab HTTP API

All JSON API endpoints live under `/api/*` and return `{ "error": "..." }` on error.

## Authentication

- `GET /healthz` is unauthenticated.
- `/api/*` requires authentication and returns `401 { "error": "unauthorized" }` when unauthenticated.
- In local development (`APP_ENV=dev`), setting `DEV_USER_EMAIL` to an email present in `ALLOWED_EMAILS` authenticates requests as that household member.

## Health

### `GET /healthz`

Returns `200 OK` when SQLite is reachable, or `503 Service Unavailable` otherwise.

```json
{
  "status": "ok"
}
```

## Recipes

### `POST /api/recipes`

Creates a new **Recipe** (starting **Untried**, `is_tried: false`) with its **Active** **Recipe Version** and optional **Sources**, and transactionally indexes it in `recipes_fts`.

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
  "sources": [
    {
      "kind": "url",
      "label": "Kenji's Focaccia",
      "url": "https://example.com/focaccia"
    }
  ]
}
```

- `title` (required): non-empty string.
- `servings` (optional): defaults to `4` when omitted or `0`; must not be negative.
- `sources[].kind`: one of `url`, `wayback`, `book`, `person`; `sources[].label` is required.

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
  }
}
```

**Errors**: `400` on invalid JSON or validation failure, `401` when unauthenticated.

### `GET /api/recipes/{id}`

Returns a **Recipe** by ID with its **Active** **Recipe Version**, **Sources**, and `tags`.

**Response (`200 OK`)**: Same JSON shape as `POST /api/recipes`.

**Errors**: `401` when unauthenticated, `404 { "error": "recipe not found" }` if not found.

### `PATCH /api/recipes/{id}`

Partially updates a **Recipe**'s metadata, flat lowercase `tags`, **Sources**, and status flags (`is_favourite`, `is_tried`, `is_retired`, `in_cook_next`), and transactionally reindexes `recipes_fts`. Unused tags are pruned automatically.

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

- `prep_time_min` and `cook_time_min` may be set to `null` to clear the stored time.
- `servings`, `prep_time_min`, and `cook_time_min` must not be negative.

**Response (`200 OK`)**: Updated **Recipe Version** JSON.

**Errors**: `400` on invalid JSON or validation failure, `401` when unauthenticated, `404 { "error": "recipe version not found" }` if not found, `409 { "error": "archived recipe versions cannot be edited" }` when targeting an immutable `archived` version.

### `POST /api/recipes/{id}/image`

Uploads or replaces a **Recipe**'s optional single hero photo.

- **Request**: `multipart/form-data` with file field `image` (or `file`), accepting JPEG, PNG, or WebP up to 10 MB.
- Resizes images wider than `1600px` down to `1600px` preserving aspect ratio, encodes as JPEG, and stores in Azure Blob Storage (`AZURE_STORAGE_ACCOUNT` / `AZURE_IMAGES_CONTAINER`) in production or `LOCAL_IMAGES_DIR` in local dev.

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
