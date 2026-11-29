export interface Ingredient {
  group?: string;
  qty?: number | null;
  unit?: string;
  item: string;
  note?: string;
  original_text?: string;
}

export interface Step {
  section?: string;
  text: string;
}

export type SourceKind = 'url' | 'wayback' | 'book' | 'person';

export interface RecipeSource {
  id: string;
  kind: SourceKind;
  label: string;
  url: string;
  canonical_url: string;
  sort_order: number;
}

export interface RecipeVersion {
  id: string;
  recipe_id: string;
  role: 'active' | 'variant' | 'experiment' | 'archived';
  name: string;
  servings: number;
  servings_unit: string;
  prep_time_min: number | null;
  cook_time_min: number | null;
  ingredients: Ingredient[];
  steps: Step[];
  notes: string;
  what_changed: string;
  parent_version_id: string | null;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface Recipe {
  id: string;
  title: string;
  description: string;
  hero_image_key: string | null;
  is_favourite: boolean;
  is_retired: boolean;
  is_tried: boolean;
  in_cook_next: boolean;
  created_by: string;
  created_at: string;
  updated_at: string;
  tags: string[];
  sources: RecipeSource[];
  active_version: RecipeVersion;
}

export interface CreateRecipePayload {
  title: string;
  description?: string;
  servings?: number;
  servings_unit?: string;
  prep_time_min?: number | null;
  cook_time_min?: number | null;
  ingredients: Ingredient[];
  steps: Step[];
  notes?: string;
  sources: Array<{ kind: SourceKind; label: string; url: string }>;
}

async function parseError(res: Response): Promise<string> {
  try {
    const body = (await res.json()) as { error?: string };
    if (body.error) return body.error;
  } catch {
    // ignore non-JSON body
  }
  return `Request failed (${res.status})`;
}

export async function createRecipe(payload: CreateRecipePayload): Promise<Recipe> {
  const res = await fetch('/api/recipes', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    body: JSON.stringify(payload),
  });
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  return (await res.json()) as Recipe;
}

export async function getRecipe(id: string): Promise<Recipe> {
  const res = await fetch(`/api/recipes/${encodeURIComponent(id)}`);
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  return (await res.json()) as Recipe;
}
