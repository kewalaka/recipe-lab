package store

const currentSchemaVersion = 2

const schemaV1SQL = `
CREATE TABLE IF NOT EXISTS instance_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  cookbook_title TEXT NOT NULL DEFAULT 'Recipe Lab',
  timezone TEXT NOT NULL DEFAULT 'Pacific/Auckland',
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS household_members (
  id TEXT NOT NULL DEFAULT '',
  email TEXT PRIMARY KEY,
  display_name TEXT NOT NULL,
  wake_lock_default INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS recipes (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  hero_image_key TEXT,
  is_favourite INTEGER NOT NULL DEFAULT 0,
  is_retired INTEGER NOT NULL DEFAULT 0,
  is_tried INTEGER NOT NULL DEFAULT 0,
  in_cook_next INTEGER NOT NULL DEFAULT 0,
  created_by TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS recipe_versions (
  id TEXT PRIMARY KEY,
  recipe_id TEXT NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK (role IN ('active', 'variant', 'experiment', 'archived')),
  name TEXT NOT NULL DEFAULT '',
  servings REAL NOT NULL DEFAULT 4,
  servings_unit TEXT NOT NULL DEFAULT '',
  prep_time_min INTEGER,
  cook_time_min INTEGER,
  ingredients_json TEXT NOT NULL,
  steps_json TEXT NOT NULL,
  notes TEXT NOT NULL DEFAULT '',
  what_changed TEXT NOT NULL DEFAULT '',
  parent_version_id TEXT REFERENCES recipe_versions(id) ON DELETE SET NULL,
  created_by TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_recipe_versions_one_active
  ON recipe_versions(recipe_id)
  WHERE role = 'active';

CREATE INDEX IF NOT EXISTS idx_recipe_versions_recipe_role
  ON recipe_versions(recipe_id, role);

CREATE TABLE IF NOT EXISTS recipe_sources (
  id TEXT PRIMARY KEY,
  recipe_id TEXT NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('url', 'wayback', 'book', 'person')),
  label TEXT NOT NULL,
  url TEXT NOT NULL DEFAULT '',
  canonical_url TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_recipe_sources_canonical_url
  ON recipe_sources(canonical_url)
  WHERE canonical_url != '';

CREATE TABLE IF NOT EXISTS tags (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE
);

CREATE TABLE IF NOT EXISTS recipe_tags (
  recipe_id TEXT NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
  tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
  PRIMARY KEY (recipe_id, tag_id)
);

CREATE TABLE IF NOT EXISTS pending_media_deletions (
  key TEXT PRIMARY KEY,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS meal_entries (
  id TEXT PRIMARY KEY,
  meal_date TEXT NOT NULL,
  recipe_id TEXT NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
  version_id TEXT NOT NULL REFERENCES recipe_versions(id) ON DELETE RESTRICT,
  status TEXT NOT NULL CHECK (status IN ('planned', 'cooked', 'skipped')),
  notes TEXT NOT NULL DEFAULT '',
  cooked_by TEXT,
  created_by TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_meal_entries_date_status ON meal_entries(meal_date DESC, status);
CREATE INDEX IF NOT EXISTS idx_meal_entries_recipe_status ON meal_entries(recipe_id, status, meal_date DESC);

CREATE VIRTUAL TABLE IF NOT EXISTS recipes_fts USING fts5(
  recipe_id UNINDEXED,
  title,
  tags,
  ingredients,
  sources,
  notes,
  cook_notes,
  tokenize = 'unicode61 remove_diacritics 2'
);
`

const schemaV2SQL = `
CREATE TABLE IF NOT EXISTS preview_requests (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT NOT NULL,
  referral_code TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_preview_requests_created_at
  ON preview_requests(created_at DESC);
`
