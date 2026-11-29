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
