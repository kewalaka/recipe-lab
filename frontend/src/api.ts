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
  versions?: RecipeVersion[];
}

export interface RecipeSummary {
  id: string;
  title: string;
  description: string;
  hero_image_key: string | null;
  is_favourite: boolean;
  is_retired: boolean;
  is_tried: boolean;
  in_cook_next: boolean;
  in_the_lab?: boolean;
  open_experiment_count?: number;
  variant_count?: number;
  created_by: string;
  created_at: string;
  updated_at: string;
  tags: string[];
  servings: number;
  servings_unit: string;
  prep_time_min: number | null;
  cook_time_min: number | null;
}

export type LibraryStatus = 'all' | 'favourites' | 'untried' | 'tried' | 'in_the_lab' | 'retired';
export type LibrarySort =
  | 'recently_added'
  | 'az'
  | 'recently_cooked'
  | 'least_recently_cooked';

export type MealStatus = 'planned' | 'cooked' | 'skipped';
export type IdeasScope = 'all' | 'untried' | 'favourites';

export interface MealEntry {
  id: string;
  meal_date: string;
  recipe_id: string;
  recipe_title: string;
  hero_image_key: string | null;
  version_id: string;
  version_role: string;
  version_name: string;
  status: MealStatus;
  notes: string;
  cooked_by: string | null;
  cooked_by_name: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface CreateMealPayload {
  meal_date: string;
  recipe_id: string;
  version_id?: string;
  status?: MealStatus;
  notes?: string;
  cooked_by?: string | null;
}

export interface PatchMealPayload {
  meal_date?: string;
  version_id?: string;
  status?: MealStatus;
  notes?: string;
  cooked_by?: string | null;
}

export interface TagCount {
  name: string;
  count: number;
}

export interface TagsResponse {
  tags: TagCount[];
  starter_vocabulary: string[];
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
  sources: Array<{ kind: SourceKind; label: string; url: string; canonical_url?: string }>;
  tags?: string[];
  in_cook_next?: boolean;
  candidate_image_url?: string;
}

export interface PatchRecipePayload {
  is_favourite?: boolean;
  is_retired?: boolean;
  is_tried?: boolean;
  in_cook_next?: boolean;
  tags?: string[];
}

export interface ImportSourceDraft {
  kind: SourceKind;
  label: string;
  url: string;
  canonical_url?: string;
}

export interface DuplicateRecipeMatch {
  id: string;
  title: string;
}

export interface ImportDraft {
  title: string;
  description: string;
  servings: number;
  servings_unit: string;
  prep_time_min: number | null;
  cook_time_min: number | null;
  ingredients: Ingredient[];
  steps: Step[];
  notes: string;
  tags: string[];
  sources: ImportSourceDraft[];
  candidate_image_url?: string;
}

export interface ImportRequest {
  url?: string;
  text?: string;
  retry_smarter?: boolean;
  ignore_duplicate?: boolean;
  try_wayback?: boolean;
  attached_source?: ImportSourceDraft;
}

export interface ImportOkResponse {
  status: 'ok';
  draft: ImportDraft;
  raw_source: string;
  retried_smarter_pass: boolean;
  possible_duplicate: DuplicateRecipeMatch | null;
}

export interface ImportDuplicateResponse {
  status: 'duplicate';
  existing_recipe: DuplicateRecipeMatch;
}

export interface ImportDeadResponse {
  status: 'dead';
  url: string;
  reason: string;
  can_try_wayback: boolean;
}

export interface ImportBlockedResponse {
  status: 'blocked';
  url: string;
  reason: string;
  attached_source: ImportSourceDraft;
}

export interface ImportNotRecipeResponse {
  status: 'not_recipe';
  url?: string;
  reason: string;
  attached_source?: ImportSourceDraft;
}

export type ImportResponse =
  | ImportOkResponse
  | ImportDuplicateResponse
  | ImportDeadResponse
  | ImportBlockedResponse
  | ImportNotRecipeResponse;

export interface UpdateRecipePayload {
  title?: string;
  description?: string;
  is_favourite?: boolean;
  is_retired?: boolean;
  is_tried?: boolean;
  in_cook_next?: boolean;
  tags?: string[];
  sources?: Array<{ kind: SourceKind; label: string; url: string; canonical_url?: string }>;
}

export interface UpdateRecipeVersionPayload {
  name?: string;
  servings?: number;
  servings_unit?: string;
  prep_time_min?: number | null;
  cook_time_min?: number | null;
  ingredients?: Ingredient[];
  steps?: Step[];
  notes?: string;
  what_changed?: string;
}

export interface CreateExperimentPayload {
  what_changed: string;
  name?: string;
  parent_version_id?: string;
  notes?: string;
}

export interface LabCookLog {
  id: string;
  meal_date: string;
  notes: string;
  cooked_by: string | null;
  cooked_by_name: string;
}

export interface LabExperimentItem {
  recipe_id: string;
  recipe_title: string;
  hero_image_key: string | null;
  experiment: RecipeVersion;
  active_version: RecipeVersion;
  cook_count: number;
  cook_logs: LabCookLog[];
  cook_notes: string[];
}

export interface LabResponse {
  experiments: LabExperimentItem[];
  count: number;
}

export interface HouseholdMember {
  email: string;
  display_name: string;
  wake_lock_default: boolean;
  created_at: string;
  updated_at: string;
}

export interface PatchProfilePayload {
  display_name?: string;
  wake_lock_default?: boolean;
}

export interface InstanceSettings {
  cookbook_title: string;
  timezone: string;
  updated_at: string;
}

export interface PatchSettingsPayload {
  cookbook_title?: string;
  timezone?: string;
}

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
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

async function request(input: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(input, init);
  if (!res.ok) {
    throw new ApiError(await parseError(res), res.status);
  }
  return res;
}

async function requestJSON<T>(input: string, init?: RequestInit): Promise<T> {
  const res = await request(input, init);
  return (await res.json()) as T;
}

export async function createRecipe(payload: CreateRecipePayload): Promise<Recipe> {
  return requestJSON<Recipe>('/api/recipes', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    body: JSON.stringify(payload),
  });
}

export async function getRecipe(id: string): Promise<Recipe> {
  return requestJSON<Recipe>(`/api/recipes/${encodeURIComponent(id)}`);
}

export async function updateRecipe(id: string, payload: UpdateRecipePayload): Promise<Recipe> {
  return requestJSON<Recipe>(`/api/recipes/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    body: JSON.stringify(payload),
  });
}

export async function updateRecipeVersion(
  recipeId: string,
  versionId: string,
  payload: UpdateRecipeVersionPayload
): Promise<RecipeVersion> {
  return requestJSON<RecipeVersion>(
    `/api/recipes/${encodeURIComponent(recipeId)}/versions/${encodeURIComponent(versionId)}`,
    {
      method: 'PATCH',
      headers: {
        'Content-Type': 'application/json',
        'X-Requested-With': 'fetch',
      },
      body: JSON.stringify(payload),
    }
  );
}

export async function createExperiment(
  recipeId: string,
  payload: CreateExperimentPayload
): Promise<RecipeVersion> {
  return requestJSON<RecipeVersion>(`/api/recipes/${encodeURIComponent(recipeId)}/experiments`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    body: JSON.stringify(payload),
  });
}

export async function getLab(signal?: AbortSignal): Promise<LabResponse> {
  return requestJSON<LabResponse>('/api/lab', signal ? { signal } : undefined);
}

export async function makeVersionActive(
  recipeId: string,
  versionId: string
): Promise<RecipeVersion> {
  return requestJSON<RecipeVersion>(
    `/api/recipes/${encodeURIComponent(recipeId)}/versions/${encodeURIComponent(versionId)}/make-active`,
    {
      method: 'POST',
      headers: {
        'X-Requested-With': 'fetch',
      },
    }
  );
}

export async function keepVersionAsVariant(
  recipeId: string,
  versionId: string,
  payload?: { name?: string }
): Promise<RecipeVersion> {
  return requestJSON<RecipeVersion>(
    `/api/recipes/${encodeURIComponent(recipeId)}/versions/${encodeURIComponent(versionId)}/keep-as-variant`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Requested-With': 'fetch',
      },
      body: JSON.stringify(payload ?? {}),
    }
  );
}

export async function archiveVersion(
  recipeId: string,
  versionId: string,
  payload?: { notes?: string }
): Promise<RecipeVersion> {
  return requestJSON<RecipeVersion>(
    `/api/recipes/${encodeURIComponent(recipeId)}/versions/${encodeURIComponent(versionId)}/archive`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Requested-With': 'fetch',
      },
      body: JSON.stringify(payload ?? {}),
    }
  );
}

export async function uploadRecipeImage(id: string, file: File): Promise<Recipe> {
  const form = new FormData();
  form.append('image', file);
  return requestJSON<Recipe>(`/api/recipes/${encodeURIComponent(id)}/image`, {
    method: 'POST',
    headers: {
      'X-Requested-With': 'fetch',
    },
    body: form,
  });
}

export async function deleteRecipeImage(id: string): Promise<void> {
  await request(`/api/recipes/${encodeURIComponent(id)}/image`, {
    method: 'DELETE',
    headers: {
      'X-Requested-With': 'fetch',
    },
  });
}

export function recipeImageUrl(id: string, key: string): string {
  return `/api/recipes/${encodeURIComponent(id)}/image?v=${encodeURIComponent(key)}`;
}

export async function listRecipes(params: {
  status?: LibraryStatus;
  in_cook_next?: boolean;
  tags?: string[];
  sort?: LibrarySort;
  q?: string;
}): Promise<RecipeSummary[]> {
  const sp = new URLSearchParams();
  if (params.status && params.status !== 'all') {
    sp.set('status', params.status);
  }
  if (params.in_cook_next !== undefined) {
    sp.set('in_cook_next', params.in_cook_next ? 'true' : 'false');
  }
  if (params.tags) {
    for (const tag of params.tags) {
      sp.append('tag', tag);
    }
  }
  if (params.sort) {
    sp.set('sort', params.sort);
  }
  if (params.q && params.q.trim() !== '') {
    sp.set('q', params.q.trim());
  }
  const qs = sp.toString();
  const res = await fetch(`/api/recipes${qs ? `?${qs}` : ''}`);
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  const data = (await res.json()) as { recipes: RecipeSummary[] };
  return data.recipes;
}

export async function listTags(): Promise<TagsResponse> {
  return requestJSON<TagsResponse>('/api/tags');
}

export async function listMeals(params: {
  status?: MealStatus;
  upcoming?: boolean;
  q?: string;
  recipe_id?: string;
}): Promise<{ meals: MealEntry[]; today: string }> {
  const sp = new URLSearchParams();
  if (params.status) sp.set('status', params.status);
  if (params.upcoming) sp.set('upcoming', '1');
  if (params.q && params.q.trim() !== '') sp.set('q', params.q.trim());
  if (params.recipe_id) sp.set('recipe_id', params.recipe_id);
  const qs = sp.toString();
  const res = await fetch(`/api/meals${qs ? `?${qs}` : ''}`);
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  return (await res.json()) as { meals: MealEntry[]; today: string };
}

export async function createMeal(payload: CreateMealPayload): Promise<MealEntry> {
  const res = await fetch('/api/meals', {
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
  return (await res.json()) as MealEntry;
}

export async function updateMeal(id: string, patch: PatchMealPayload): Promise<MealEntry> {
  const res = await fetch(`/api/meals/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    body: JSON.stringify(patch),
  });
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  return (await res.json()) as MealEntry;
}

export async function deleteMeal(id: string): Promise<void> {
  const res = await fetch(`/api/meals/${encodeURIComponent(id)}`, {
    method: 'DELETE',
    headers: {
      'X-Requested-With': 'fetch',
    },
  });
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
}

export async function listIdeas(params?: {
  scope?: IdeasScope;
}): Promise<RecipeSummary[]> {
  const sp = new URLSearchParams();
  if (params?.scope) sp.set('scope', params.scope);
  const qs = sp.toString();
  const res = await fetch(`/api/ideas${qs ? `?${qs}` : ''}`);
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  const data = (await res.json()) as { ideas: RecipeSummary[] };
  return data.ideas;
}

export async function getMe(): Promise<HouseholdMember> {
  const res = await fetch('/api/me');
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  return (await res.json()) as HouseholdMember;
}

export async function updateProfile(patch: PatchProfilePayload): Promise<HouseholdMember> {
  const res = await fetch('/api/me/profile', {
    method: 'PATCH',
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    body: JSON.stringify(patch),
  });
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  return (await res.json()) as HouseholdMember;
}

export async function getSettings(): Promise<InstanceSettings> {
  const res = await fetch('/api/settings');
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  return (await res.json()) as InstanceSettings;
}

export async function updateSettings(patch: PatchSettingsPayload): Promise<InstanceSettings> {
  const res = await fetch('/api/settings', {
    method: 'PATCH',
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    body: JSON.stringify(patch),
  });
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  return (await res.json()) as InstanceSettings;
}

export async function downloadBackupExport(): Promise<void> {
  const res = await fetch('/api/export');
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
  const blob = await res.blob();
  const disposition = res.headers.get('Content-Disposition') ?? '';
  const match = disposition.match(/filename="([^"]+)"/);
  const filename = match ? match[1] : 'recipe-lab-backup.json';

  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  try {
    link.click();
  } finally {
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 40_000);
  }
}

export async function logout(): Promise<void> {
  const res = await fetch('/api/auth/logout', {
    method: 'POST',
    headers: {
      'X-Requested-With': 'fetch',
    },
  });
  if (!res.ok) {
    throw new Error(await parseError(res));
  }
}

export interface PreviewRequestPayload {
  name: string;
  email: string;
  referral_code?: string;
  website?: string;
}

export async function submitPreviewRequest(
  payload: PreviewRequestPayload
): Promise<{ id?: string; status: string }> {
  return requestJSON<{ id?: string; status: string }>('/api/preview-requests', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    body: JSON.stringify(payload),
  });
}

export async function importRecipe(payload: ImportRequest): Promise<ImportResponse> {
  const res = await fetch('/api/import', {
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
  return (await res.json()) as ImportResponse;
}

