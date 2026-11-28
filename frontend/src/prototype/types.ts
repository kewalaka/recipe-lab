export type VersionRole = 'active' | 'variant' | 'experiment' | 'archived';

export interface Ingredient {
  id: string;
  group?: string;
  qty?: number;
  unit?: string;
  item: string;
  note?: string;
  originalText?: string;
}

export interface Step {
  id: string;
  section?: string;
  text: string;
}

export interface RecipeSource {
  id: string;
  kind: 'url' | 'wayback' | 'book' | 'person';
  label: string;
  url?: string;
}

export interface RecipeVersion {
  id: string;
  role: VersionRole;
  name?: string;
  servings: number;
  servingsUnit?: string;
  prepMin?: number;
  cookMin?: number;
  ingredients: Ingredient[];
  steps: Step[];
  notes: string;
  whatChanged?: string;
  parentVersionId?: string;
  createdBy: 'Stu' | 'Partner';
  createdAt: string;
}

export interface Recipe {
  id: string;
  title: string;
  description?: string;
  tags: string[];
  hasHeroPhoto: boolean;
  heroGradient: string;
  heroEmoji: string;
  sources: RecipeSource[];
  isFavourite: boolean;
  isRetired: boolean;
  isTried: boolean;
  inCookNext: boolean;
  versions: RecipeVersion[];
}

export type MealStatus = 'planned' | 'cooked' | 'skipped';

export interface MealEntry {
  id: string;
  date: string; // YYYY-MM-DD
  recipeId: string;
  versionId: string;
  status: MealStatus;
  cookedBy: 'Stu' | 'Partner';
  notes?: string;
}

export interface ImportDraft {
  title: string;
  description: string;
  servings: number;
  prepMin: number;
  cookMin: number;
  tags: string[];
  ingredients: Ingredient[];
  steps: Step[];
  notes: string;
  sources: RecipeSource[];
  keepHeroPhoto: boolean;
  heroGradient: string;
  heroEmoji: string;
  pinToCookNext: boolean;
  rawSourceSnippet: string;
  duplicateRecipeId?: string;
  retriedSmarterPass?: boolean;
}
