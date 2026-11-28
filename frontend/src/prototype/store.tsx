import React, { createContext, useContext, useState } from 'react';
import { INITIAL_MEALS, INITIAL_RECIPES } from './mockData';
import type { ImportDraft, MealEntry, MealStatus, Recipe, RecipeVersion } from './types';

interface PrototypeStore {
  recipes: Recipe[];
  meals: MealEntry[];
  selectedRecipeId: string;
  selectedVersionId: string;
  selectRecipe: (recipeId: string, versionId?: string) => void;
  selectVersion: (versionId: string) => void;
  toggleCookNext: (recipeId: string) => void;
  toggleFavourite: (recipeId: string) => void;
  toggleTried: (recipeId: string) => void;
  startExperiment: (recipeId: string, sourceVersionId: string, name: string, whatChanged: string) => RecipeVersion | null;
  updateVersion: (recipeId: string, versionId: string, patch: Partial<RecipeVersion>) => void;
  makeVersionActive: (recipeId: string, versionId: string) => void;
  keepExperimentAsVariant: (recipeId: string, versionId: string, variantName: string) => void;
  archiveExperiment: (recipeId: string, versionId: string, archiveNote?: string) => void;
  addMealEntry: (entry: Omit<MealEntry, 'id'>) => void;
  updateMealStatus: (mealId: string, status: MealStatus, notes?: string) => void;
  saveImportedRecipe: (draft: ImportDraft) => Recipe;
  resetDemo: () => void;
}

const PrototypeStoreContext = createContext<PrototypeStore | null>(null);

export function formatScaledQty(qty: number | undefined, multiplier: number): string {
  if (qty === undefined) return '';
  const val = qty * multiplier;
  if (Number.isInteger(val)) return String(val);
  return String(Math.round(val * 10) / 10);
}

export function getActiveVersion(recipe: Recipe): RecipeVersion {
  return recipe.versions.find((v) => v.role === 'active') ?? recipe.versions[0];
}

export function formatDateLabel(iso: string): string {
  if (iso === '2026-11-28') return 'Today · Sat 28 Nov';
  if (iso === '2026-11-29') return 'Tomorrow · Sun 29 Nov';
  const d = new Date(iso + 'T12:00:00');
  return d.toLocaleDateString('en-NZ', { weekday: 'short', day: 'numeric', month: 'short' });
}

export function PrototypeStoreProvider({ children }: { children: React.ReactNode }) {
  const [recipes, setRecipes] = useState<Recipe[]>(INITIAL_RECIPES);
  const [meals, setMeals] = useState<MealEntry[]>(INITIAL_MEALS);
  const [selectedRecipeId, setSelectedRecipeId] = useState<string>(INITIAL_RECIPES[0].id);
  const [selectedVersionId, setSelectedVersionId] = useState<string>(INITIAL_RECIPES[0].versions[0].id);

  const selectRecipe = (recipeId: string, versionId?: string) => {
    setSelectedRecipeId(recipeId);
    const found = recipes.find((r) => r.id === recipeId);
    if (found) {
      setSelectedVersionId(versionId ?? getActiveVersion(found).id);
    }
  };

  const selectVersion = (versionId: string) => setSelectedVersionId(versionId);

  const toggleCookNext = (recipeId: string) => {
    setRecipes((prev) =>
      prev.map((r) => (r.id === recipeId ? { ...r, inCookNext: !r.inCookNext } : r))
    );
  };

  const toggleFavourite = (recipeId: string) => {
    setRecipes((prev) =>
      prev.map((r) => (r.id === recipeId ? { ...r, isFavourite: !r.isFavourite } : r))
    );
  };

  const toggleTried = (recipeId: string) => {
    setRecipes((prev) =>
      prev.map((r) => (r.id === recipeId ? { ...r, isTried: !r.isTried } : r))
    );
  };

  const startExperiment = (
    recipeId: string,
    sourceVersionId: string,
    name: string,
    whatChanged: string
  ): RecipeVersion | null => {
    const recipe = recipes.find((r) => r.id === recipeId);
    if (!recipe) return null;
    const source = recipe.versions.find((v) => v.id === sourceVersionId) ?? getActiveVersion(recipe);
    const newVersion: RecipeVersion = {
      ...source,
      id: `v-exp-${Date.now()}`,
      role: 'experiment',
      name: name.trim() || 'New Experiment',
      whatChanged: whatChanged.trim() || 'Testing tweaks',
      parentVersionId: source.id,
      ingredients: source.ingredients.map((i) => ({ ...i })),
      steps: source.steps.map((s) => ({ ...s })),
      notes: '',
      createdBy: 'Stu',
      createdAt: '2026-11-28',
    };
    setRecipes((prev) =>
      prev.map((r) => (r.id === recipeId ? { ...r, versions: [...r.versions, newVersion] } : r))
    );
    setSelectedRecipeId(recipeId);
    setSelectedVersionId(newVersion.id);
    return newVersion;
  };

  const updateVersion = (recipeId: string, versionId: string, patch: Partial<RecipeVersion>) => {
    setRecipes((prev) =>
      prev.map((r) =>
        r.id === recipeId
          ? {
              ...r,
              versions: r.versions.map((v) => (v.id === versionId ? { ...v, ...patch } : v)),
            }
          : r
      )
    );
  };

  const makeVersionActive = (recipeId: string, versionId: string) => {
    setRecipes((prev) =>
      prev.map((r) => {
        if (r.id !== recipeId) return r;
        return {
          ...r,
          versions: r.versions.map((v) => {
            if (v.id === versionId) {
              return { ...v, role: 'active', name: undefined };
            }
            if (v.role === 'active') {
              return { ...v, role: 'archived', name: `Previous Active (${v.createdAt})` };
            }
            return v;
          }),
        };
      })
    );
    setSelectedVersionId(versionId);
  };

  const keepExperimentAsVariant = (recipeId: string, versionId: string, variantName: string) => {
    setRecipes((prev) =>
      prev.map((r) =>
        r.id === recipeId
          ? {
              ...r,
              versions: r.versions.map((v) =>
                v.id === versionId
                  ? { ...v, role: 'variant', name: variantName.trim() || v.name || 'Saved Variant' }
                  : v
              ),
            }
          : r
      )
    );
  };

  const archiveExperiment = (recipeId: string, versionId: string, archiveNote?: string) => {
    setRecipes((prev) =>
      prev.map((r) => {
        if (r.id !== recipeId) return r;
        const nextVersions = r.versions.map((v) =>
          v.id === versionId
            ? {
                ...v,
                role: 'archived' as const,
                notes: archiveNote ? `${v.notes ? v.notes + ' — ' : ''}${archiveNote}` : v.notes,
              }
            : v
        );
        const active = nextVersions.find((v) => v.role === 'active') ?? nextVersions[0];
        if (selectedVersionId === versionId && active) {
          setSelectedVersionId(active.id);
        }
        return { ...r, versions: nextVersions };
      })
    );
  };

  const addMealEntry = (entry: Omit<MealEntry, 'id'>) => {
    const created: MealEntry = { ...entry, id: `m-${Date.now()}` };
    setMeals((prev) => [created, ...prev]);
    if (entry.status === 'cooked') {
      setRecipes((prev) =>
        prev.map((r) =>
          r.id === entry.recipeId ? { ...r, isTried: true, inCookNext: false } : r
        )
      );
    }
  };

  const updateMealStatus = (mealId: string, status: MealStatus, notes?: string) => {
    const target = meals.find((m) => m.id === mealId);
    setMeals((prev) =>
      prev.map((m) =>
        m.id === mealId ? { ...m, status, notes: notes !== undefined ? notes : m.notes } : m
      )
    );
    if (target && status === 'cooked') {
      setRecipes((prev) =>
        prev.map((r) =>
          r.id === target.recipeId ? { ...r, isTried: true, inCookNext: false } : r
        )
      );
    }
  };

  const saveImportedRecipe = (draft: ImportDraft): Recipe => {
    const activeVersionId = `v-imp-${Date.now()}`;
    const created: Recipe = {
      id: `r-imp-${Date.now()}`,
      title: draft.title.trim() || 'Untitled Recipe',
      description: draft.description,
      tags: draft.tags,
      hasHeroPhoto: draft.keepHeroPhoto,
      heroGradient: draft.heroGradient,
      heroEmoji: draft.heroEmoji,
      sources: draft.sources,
      isFavourite: false,
      isRetired: false,
      isTried: false,
      inCookNext: draft.pinToCookNext,
      versions: [
        {
          id: activeVersionId,
          role: 'active',
          servings: draft.servings,
          prepMin: draft.prepMin,
          cookMin: draft.cookMin,
          ingredients: draft.ingredients,
          steps: draft.steps,
          notes: draft.notes,
          createdBy: 'Stu',
          createdAt: '2026-11-28',
        },
      ],
    };
    setRecipes((prev) => [created, ...prev]);
    setSelectedRecipeId(created.id);
    setSelectedVersionId(activeVersionId);
    return created;
  };

  const resetDemo = () => {
    setRecipes(INITIAL_RECIPES);
    setMeals(INITIAL_MEALS);
    setSelectedRecipeId(INITIAL_RECIPES[0].id);
    setSelectedVersionId(INITIAL_RECIPES[0].versions[0].id);
  };

  return (
    <PrototypeStoreContext.Provider
      value={{
        recipes,
        meals,
        selectedRecipeId,
        selectedVersionId,
        selectRecipe,
        selectVersion,
        toggleCookNext,
        toggleFavourite,
        toggleTried,
        startExperiment,
        updateVersion,
        makeVersionActive,
        keepExperimentAsVariant,
        archiveExperiment,
        addMealEntry,
        updateMealStatus,
        saveImportedRecipe,
        resetDemo,
      }}
    >
      {children}
    </PrototypeStoreContext.Provider>
  );
}

export function usePrototypeStore() {
  const ctx = useContext(PrototypeStoreContext);
  if (!ctx) throw new Error('usePrototypeStore must be used inside PrototypeStoreProvider');
  return ctx;
}
