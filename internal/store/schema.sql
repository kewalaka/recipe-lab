CREATE TABLE recipes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    parent_id UUID REFERENCES recipes(id),
    title TEXT NOT NULL,
    summary TEXT,
    influences JSONB,
    ingredients JSONB, -- Storing array of strings or objects
    method JSONB, -- Storing array of step objects
    metadata JSONB,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE experiments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    recipe_id UUID REFERENCES recipes(id) NOT NULL,
    notes TEXT,
    changes JSONB,
    rating INTEGER,
    verdict TEXT,
    date TIMESTAMPTZ DEFAULT NOW(),
    tags JSONB
);

CREATE INDEX idx_recipes_parent ON recipes(parent_id);
CREATE INDEX idx_experiments_recipe ON experiments(recipe_id);
