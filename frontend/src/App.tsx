import { FormEvent, useCallback, useEffect, useRef, useState } from 'react';
import {
  ArrowLeft,
  Calendar,
  FlaskConical,
  Plus,
  Settings,
  Trash2,
  User,
  UtensilsCrossed,
} from 'lucide-react';
import {
  createRecipe,
  getLab,
  getMe,
  getRecipe,
  getSettings,
  HouseholdMember,
  InstanceSettings,
  MealEntry,
  Recipe,
  SourceKind,
} from './api';
import { CookModeView } from './components/CookModeView';
import { LibraryView } from './components/LibraryView';
import { LabView } from './components/LabView';
import { MealsAndIdeasView } from './components/MealsAndIdeasView';
import { QuickImportView } from './components/QuickImportView';
import { SettingsView } from './components/SettingsView';
import { ProfileView } from './components/ProfileView';
import { RecipeDetail } from './RecipeDetail';

type Tab = 'meals' | 'library' | 'lab' | 'import' | 'new' | 'detail' | 'cook' | 'settings' | 'profile';

interface IngredientDraft {
  qty: string;
  unit: string;
  item: string;
  note: string;
}

interface SourceDraft {
  kind: SourceKind;
  label: string;
  url: string;
}

function parseRecipeIdFromPath(pathname: string): string | null {
  const match = pathname.match(/^\/recipes\/([^/]+)$/);
  return match ? decodeURIComponent(match[1]) : null;
}

function parseTabFromPath(pathname: string): Tab {
  if (parseRecipeIdFromPath(pathname)) return 'detail';
  if (pathname === '/import') return 'import';
  return 'library';
}

export function App() {
  const initialRecipeId = parseRecipeIdFromPath(window.location.pathname);

  const [tab, setTab] = useState<Tab>(parseTabFromPath(window.location.pathname));
  const [recipeId, setRecipeId] = useState<string | null>(initialRecipeId);
  const [selectedVersionId, setSelectedVersionId] = useState<string | null>(null);
  const [recipe, setRecipe] = useState<Recipe | null>(null);
  const [loadingRecipe, setLoadingRecipe] = useState<boolean>(Boolean(initialRecipeId));
  const [loadError, setLoadError] = useState<string | null>(null);
  const [openExperimentCount, setOpenExperimentCount] = useState(0);
  const labCountGenRef = useRef(0);
  const [cookPlannedMeal, setCookPlannedMeal] = useState<MealEntry | null>(null);
  const [cookOriginTab, setCookOriginTab] = useState<'detail' | 'meals'>('detail');

  const refreshLabCount = useCallback(async () => {
    const gen = ++labCountGenRef.current;
    try {
      const res = await getLab();
      if (gen !== labCountGenRef.current) return;
      setOpenExperimentCount(res.experiments.length);
    } catch {
      // Non-fatal: badge falls back to current count.
    }
  }, []);

  // New Recipe form state
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [servings, setServings] = useState('4');
  const [servingsUnit, setServingsUnit] = useState('');
  const [prepTimeMin, setPrepTimeMin] = useState('');
  const [cookTimeMin, setCookTimeMin] = useState('');
  const [notes, setNotes] = useState('');
  const [ingredients, setIngredients] = useState<IngredientDraft[]>([
    { qty: '', unit: '', item: '', note: '' },
  ]);
  const [steps, setSteps] = useState<string[]>(['']);
  const [sources, setSources] = useState<SourceDraft[]>([
    { kind: 'url', label: '', url: '' },
  ]);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [instanceSettings, setInstanceSettings] = useState<InstanceSettings | null>(null);
  const [currentMember, setCurrentMember] = useState<HouseholdMember | null>(null);
  const [signedOut, setSignedOut] = useState(false);

  useEffect(() => {
    let cancelled = false;
    getSettings()
      .then((loaded) => {
        if (!cancelled) setInstanceSettings(loaded);
      })
      .catch(() => {
        // Non-fatal: header falls back to default title.
      });
    getMe()
      .then((loaded) => {
        if (!cancelled) setCurrentMember(loaded);
      })
      .catch(() => {
        // Non-fatal: profile loads on demand.
      });
    void refreshLabCount();
    return () => {
      cancelled = true;
    };
  }, [refreshLabCount]);

  useEffect(() => {
    const onPopState = () => {
      const id = parseRecipeIdFromPath(window.location.pathname);
      if (id) {
        setRecipeId(id);
        setTab('detail');
      } else {
        setRecipeId(null);
        setTab(parseTabFromPath(window.location.pathname));
      }
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  useEffect(() => {
    if (tab !== 'detail' || !recipeId) return;
    let cancelled = false;
    setLoadingRecipe(true);
    setLoadError(null);
    getRecipe(recipeId)
      .then((loaded) => {
        if (!cancelled) {
          setRecipe(loaded);
          setLoadingRecipe(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setLoadError(err instanceof Error ? err.message : 'Could not load recipe');
          setRecipe(null);
          setLoadingRecipe(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [tab, recipeId]);

  const navigateTab = (next: Tab) => {
    if (next !== 'detail' && window.location.pathname !== '/') {
      window.history.pushState({}, '', '/');
    }
    setTab(next);
  };

  const resetForm = () => {
    setTitle('');
    setDescription('');
    setServings('4');
    setServingsUnit('');
    setPrepTimeMin('');
    setCookTimeMin('');
    setNotes('');
    setIngredients([{ qty: '', unit: '', item: '', note: '' }]);
    setSteps(['']);
    setSources([{ kind: 'url', label: '', url: '' }]);
    setSubmitError(null);
  };

  const handleSubmitRecipe = async (e: FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setSubmitError(null);
    try {
      const parsedServings = servings.trim() ? Number(servings) : 4;
      const parsedPrep = prepTimeMin.trim() ? Number(prepTimeMin) : null;
      const parsedCook = cookTimeMin.trim() ? Number(cookTimeMin) : null;

      const cleanIngredients = ingredients
        .filter((ing) => ing.item.trim() !== '')
        .map((ing) => ({
          qty: ing.qty.trim() ? Number(ing.qty) : undefined,
          unit: ing.unit.trim() || undefined,
          item: ing.item.trim(),
          note: ing.note.trim() || undefined,
        }));

      const cleanSteps = steps
        .filter((text) => text.trim() !== '')
        .map((text) => ({ text: text.trim() }));

      const cleanSources = sources
        .filter((s) => s.label.trim() !== '')
        .map((s) => ({
          kind: s.kind,
          label: s.label.trim(),
          url: s.url.trim(),
        }));

      const created = await createRecipe({
        title: title.trim(),
        description: description.trim(),
        servings: parsedServings,
        servings_unit: servingsUnit.trim(),
        prep_time_min: parsedPrep,
        cook_time_min: parsedCook,
        ingredients: cleanIngredients,
        steps: cleanSteps,
        notes: notes.trim(),
        sources: cleanSources,
      });

      resetForm();
      setRecipe(created);
      setRecipeId(created.id);
      window.history.pushState({}, '', `/recipes/${encodeURIComponent(created.id)}`);
      setTab('detail');
    } catch (err: unknown) {
      setSubmitError(err instanceof Error ? err.message : 'Failed to save recipe');
    } finally {
      setSubmitting(false);
    }
  };

  if (signedOut) {
    return (
      <div className="min-h-screen bg-[#FAF7F2] text-stone-900 flex items-center justify-center px-6">
        <div className="max-w-md w-full bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-center space-y-4">
          <h1 className="text-xl font-semibold tracking-tight text-stone-900">Signed out</h1>
          <p className="text-sm text-stone-500">
            Your session has ended and cached household member data has been cleared.
          </p>
          <a
            href="/api/auth/login"
            className="inline-flex items-center justify-center rounded-full bg-stone-900 px-5 py-2.5 text-sm font-medium text-white hover:bg-stone-800 transition-colors"
          >
            Sign in with Google
          </a>
        </div>
      </div>
    );
  }

  if (tab === 'cook') {
    return (
      <div className="min-h-screen bg-[#FAF7F2] text-stone-900">
        {loadingRecipe || !recipe ? (
          <div className="max-w-5xl mx-auto px-6 py-12">
            {loadError ? (
              <div
                role="alert"
                className="bg-red-50 rounded-2xl p-6 border border-red-200 text-sm text-red-800 space-y-3"
              >
                <p>{loadError}</p>
                <button
                  type="button"
                  onClick={() => navigateTab(cookOriginTab)}
                  className="px-4 py-2 rounded-full bg-stone-900 text-white text-xs font-semibold cursor-pointer"
                >
                  Back
                </button>
              </div>
            ) : (
              <div className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-sm text-stone-500">
                Loading Cook Mode...
              </div>
            )}
          </div>
        ) : (
          <CookModeView
            key={`${recipe.id}:${selectedVersionId ?? recipe.active_version.id}`}
            recipe={recipe}
            versionId={selectedVersionId}
            plannedMeal={cookPlannedMeal}
            currentMember={currentMember}
            householdTimezone={instanceSettings?.timezone}
            onExit={() => {
              setCookPlannedMeal(null);
              if (cookOriginTab === 'meals') {
                navigateTab('meals');
              } else {
                setTab('detail');
              }
            }}
            onCookLogged={async () => {
              const targetRecipeId = recipe.id;
              const origin = cookOriginTab;
              setCookPlannedMeal(null);
              if (origin === 'meals') {
                navigateTab('meals');
              } else {
                setTab('detail');
              }
              try {
                const refreshed = await getRecipe(targetRecipeId);
                setRecipe((prev) => (prev && prev.id === targetRecipeId ? refreshed : prev));
              } catch {
                // Non-fatal: keep existing recipe state.
              }
            }}
          />
        )}
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-[#FAF7F2] text-stone-900 pb-28">
      {/* Top Bar */}
      <header className="max-w-4xl mx-auto px-6 pt-6 pb-4 flex items-center justify-between">
        <button
          type="button"
          onClick={() => navigateTab('library')}
          className="text-left cursor-pointer"
        >
          <span className="text-lg font-semibold tracking-tight text-stone-900">
            {instanceSettings?.cookbook_title ?? 'Recipe Lab'}
          </span>
        </button>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => navigateTab('settings')}
            aria-label="Settings"
            className={`p-2 rounded-full transition-colors cursor-pointer ${
              tab === 'settings'
                ? 'bg-stone-900 text-white'
                : 'text-stone-500 hover:bg-stone-200/60 hover:text-stone-900'
            }`}
          >
            <Settings className="w-4 h-4" />
          </button>
          <button
            type="button"
            onClick={() => navigateTab('profile')}
            aria-label="Profile"
            className={`p-2 rounded-full transition-colors cursor-pointer ${
              tab === 'profile'
                ? 'bg-stone-900 text-white'
                : 'text-stone-500 hover:bg-stone-200/60 hover:text-stone-900'
            }`}
          >
            <User className="w-4 h-4" />
          </button>
        </div>
      </header>

      <main className="max-w-4xl mx-auto px-6">
        {tab === 'library' && (
          <LibraryView
            onSelectRecipe={(id) => {
              setSelectedVersionId(null);
              setCookPlannedMeal(null);
              setRecipeId(id);
              window.history.pushState({}, '', `/recipes/${encodeURIComponent(id)}`);
              setTab('detail');
            }}
            onNewRecipe={() => {
              resetForm();
              navigateTab('new');
            }}
          />
        )}

        {tab === 'new' && (
          <section className="space-y-6">
            <div className="flex items-center gap-3">
              <button
                type="button"
                onClick={() => navigateTab('library')}
                className="inline-flex items-center gap-1.5 text-sm font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
              >
                <ArrowLeft className="w-4 h-4" />
                Back
              </button>
              <h1 className="text-2xl font-semibold tracking-tight">New Recipe</h1>
            </div>

            <form
              onSubmit={handleSubmitRecipe}
              className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 space-y-6"
            >
              {submitError && (
                <div
                  role="alert"
                  className="rounded-xl bg-red-50 border border-red-200 px-4 py-3 text-sm text-red-800"
                >
                  {submitError}
                </div>
              )}

              <div className="space-y-4">
                <div>
                  <label htmlFor="recipe-title" className="block text-sm font-medium text-stone-700 mb-1">
                    Title
                  </label>
                  <input
                    id="recipe-title"
                    type="text"
                    required
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    placeholder="Sourdough Focaccia"
                    className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
                  />
                </div>

                <div>
                  <label htmlFor="recipe-description" className="block text-sm font-medium text-stone-700 mb-1">
                    Description
                  </label>
                  <textarea
                    id="recipe-description"
                    rows={2}
                    value={description}
                    onChange={(e) => setDescription(e.target.value)}
                    placeholder="Short summary of the recipe"
                    className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
                  />
                </div>

                <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                  <div>
                    <label htmlFor="recipe-servings" className="block text-xs font-medium text-stone-600 mb-1">
                      Servings
                    </label>
                    <input
                      id="recipe-servings"
                      type="number"
                      step="any"
                      min="0"
                      value={servings}
                      onChange={(e) => setServings(e.target.value)}
                      className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                    />
                  </div>
                  <div>
                    <label htmlFor="recipe-servings-unit" className="block text-xs font-medium text-stone-600 mb-1">
                      Unit
                    </label>
                    <input
                      id="recipe-servings-unit"
                      type="text"
                      value={servingsUnit}
                      onChange={(e) => setServingsUnit(e.target.value)}
                      placeholder="slices"
                      className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                    />
                  </div>
                  <div>
                    <label htmlFor="recipe-prep" className="block text-xs font-medium text-stone-600 mb-1">
                      Prep (min)
                    </label>
                    <input
                      id="recipe-prep"
                      type="number"
                      min="0"
                      value={prepTimeMin}
                      onChange={(e) => setPrepTimeMin(e.target.value)}
                      placeholder="15"
                      className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                    />
                  </div>
                  <div>
                    <label htmlFor="recipe-cook" className="block text-xs font-medium text-stone-600 mb-1">
                      Cook (min)
                    </label>
                    <input
                      id="recipe-cook"
                      type="number"
                      min="0"
                      value={cookTimeMin}
                      onChange={(e) => setCookTimeMin(e.target.value)}
                      placeholder="25"
                      className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                    />
                  </div>
                </div>
              </div>

              {/* Ingredients */}
              <div className="space-y-3">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold text-stone-800">Ingredients</h2>
                  <button
                    type="button"
                    onClick={() =>
                      setIngredients((prev) => [...prev, { qty: '', unit: '', item: '', note: '' }])
                    }
                    className="text-xs font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
                  >
                    + Add ingredient
                  </button>
                </div>
                {ingredients.map((ing, idx) => (
                  <div key={idx} className="grid grid-cols-12 gap-2 items-center">
                    <input
                      type="number"
                      step="any"
                      aria-label={`Ingredient ${idx + 1} quantity`}
                      placeholder="Qty"
                      value={ing.qty}
                      onChange={(e) =>
                        setIngredients((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, qty: e.target.value } : row))
                        )
                      }
                      className="col-span-2 rounded-xl border border-stone-200 px-2.5 py-2 text-sm"
                    />
                    <input
                      type="text"
                      aria-label={`Ingredient ${idx + 1} unit`}
                      placeholder="Unit"
                      value={ing.unit}
                      onChange={(e) =>
                        setIngredients((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, unit: e.target.value } : row))
                        )
                      }
                      className="col-span-2 rounded-xl border border-stone-200 px-2.5 py-2 text-sm"
                    />
                    <input
                      type="text"
                      aria-label={`Ingredient ${idx + 1} item`}
                      placeholder="Ingredient"
                      value={ing.item}
                      onChange={(e) =>
                        setIngredients((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, item: e.target.value } : row))
                        )
                      }
                      className="col-span-5 rounded-xl border border-stone-200 px-2.5 py-2 text-sm"
                    />
                    <input
                      type="text"
                      aria-label={`Ingredient ${idx + 1} note`}
                      placeholder="Note"
                      value={ing.note}
                      onChange={(e) =>
                        setIngredients((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, note: e.target.value } : row))
                        )
                      }
                      className="col-span-2 rounded-xl border border-stone-200 px-2.5 py-2 text-sm"
                    />
                    <button
                      type="button"
                      aria-label={`Remove ingredient ${idx + 1}`}
                      onClick={() =>
                        setIngredients((prev) =>
                          prev.length > 1 ? prev.filter((_, i) => i !== idx) : [{ qty: '', unit: '', item: '', note: '' }]
                        )
                      }
                      className="col-span-1 flex justify-center text-stone-400 hover:text-stone-700 cursor-pointer"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                ))}
              </div>

              {/* Steps */}
              <div className="space-y-3">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold text-stone-800">Steps</h2>
                  <button
                    type="button"
                    onClick={() => setSteps((prev) => [...prev, ''])}
                    className="text-xs font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
                  >
                    + Add step
                  </button>
                </div>
                {steps.map((stepText, idx) => (
                  <div key={idx} className="flex gap-2 items-start">
                    <span className="text-xs font-semibold text-stone-400 pt-2.5 w-5 text-right">
                      {idx + 1}.
                    </span>
                    <textarea
                      rows={2}
                      aria-label={`Step ${idx + 1}`}
                      placeholder="Describe this step"
                      value={stepText}
                      onChange={(e) =>
                        setSteps((prev) => prev.map((s, i) => (i === idx ? e.target.value : s)))
                      }
                      className="flex-1 rounded-xl border border-stone-200 px-3 py-2 text-sm"
                    />
                    <button
                      type="button"
                      aria-label={`Remove step ${idx + 1}`}
                      onClick={() =>
                        setSteps((prev) => (prev.length > 1 ? prev.filter((_, i) => i !== idx) : ['']))
                      }
                      className="pt-2.5 text-stone-400 hover:text-stone-700 cursor-pointer"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                ))}
              </div>

              {/* Notes */}
              <div>
                <label htmlFor="recipe-notes" className="block text-sm font-medium text-stone-700 mb-1">
                  Notes
                </label>
                <textarea
                  id="recipe-notes"
                  rows={2}
                  value={notes}
                  onChange={(e) => setNotes(e.target.value)}
                  placeholder="Optional cooking notes"
                  className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm"
                />
              </div>

              {/* Sources */}
              <div className="space-y-3">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold text-stone-800">Sources</h2>
                  <button
                    type="button"
                    onClick={() =>
                      setSources((prev) => [...prev, { kind: 'url', label: '', url: '' }])
                    }
                    className="text-xs font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
                  >
                    + Add source
                  </button>
                </div>
                {sources.map((src, idx) => (
                  <div key={idx} className="grid grid-cols-12 gap-2 items-center">
                    <select
                      aria-label={`Source ${idx + 1} kind`}
                      value={src.kind}
                      onChange={(e) =>
                        setSources((prev) =>
                          prev.map((row, i) =>
                            i === idx ? { ...row, kind: e.target.value as SourceKind } : row
                          )
                        )
                      }
                      className="col-span-3 rounded-xl border border-stone-200 px-2.5 py-2 text-sm bg-white"
                    >
                      <option value="url">Web URL</option>
                      <option value="book">Book</option>
                      <option value="person">Person</option>
                      <option value="wayback">Wayback</option>
                    </select>
                    <input
                      type="text"
                      aria-label={`Source ${idx + 1} label`}
                      placeholder="Source label"
                      value={src.label}
                      onChange={(e) =>
                        setSources((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, label: e.target.value } : row))
                        )
                      }
                      className="col-span-4 rounded-xl border border-stone-200 px-2.5 py-2 text-sm"
                    />
                    <input
                      type="text"
                      aria-label={`Source ${idx + 1} URL`}
                      placeholder="https://..."
                      value={src.url}
                      onChange={(e) =>
                        setSources((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, url: e.target.value } : row))
                        )
                      }
                      className="col-span-4 rounded-xl border border-stone-200 px-2.5 py-2 text-sm"
                    />
                    <button
                      type="button"
                      aria-label={`Remove source ${idx + 1}`}
                      onClick={() =>
                        setSources((prev) =>
                          prev.length > 1 ? prev.filter((_, i) => i !== idx) : [{ kind: 'url', label: '', url: '' }]
                        )
                      }
                      className="col-span-1 flex justify-center text-stone-400 hover:text-stone-700 cursor-pointer"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                ))}
              </div>

              <div className="flex justify-end gap-3 pt-2">
                <button
                  type="button"
                  onClick={() => navigateTab('library')}
                  className="rounded-full px-4 py-2 text-sm font-medium text-stone-600 hover:bg-stone-100 cursor-pointer"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={submitting}
                  className="rounded-full bg-stone-900 px-5 py-2 text-sm font-medium text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
                >
                  {submitting ? 'Saving...' : 'Save Recipe'}
                </button>
              </div>
            </form>
          </section>
        )}

        {tab === 'detail' && (
          <section className="space-y-6">
            <button
              type="button"
              onClick={() => navigateTab('library')}
              className="inline-flex items-center gap-1.5 text-sm font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
            >
              <ArrowLeft className="w-4 h-4" />
              Back to Library
            </button>

            {loadingRecipe && (
              <div className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-sm text-stone-500">
                Loading recipe...
              </div>
            )}

            {loadError && (
              <div
                role="alert"
                className="bg-red-50 rounded-2xl p-6 border border-red-200 text-sm text-red-800"
              >
                {loadError}
              </div>
            )}

            {!loadingRecipe && recipe && (
              <RecipeDetail
                key={`${recipe.id}:${recipe.active_version.id}`}
                recipe={recipe}
                selectedVersionId={selectedVersionId}
                onSelectVersion={(vid) => setSelectedVersionId(vid)}
                onStartCook={(vid) => {
                  setSelectedVersionId(vid);
                  setCookPlannedMeal(null);
                  setCookOriginTab('detail');
                  setTab('cook');
                }}
                onRecipeChange={(targetId, updater) =>
                  setRecipe((prev) => (prev && prev.id === targetId ? updater(prev) : prev))
                }
                onLabChanged={() => void refreshLabCount()}
              />
            )}
          </section>
        )}

        {tab === 'meals' && (
          <MealsAndIdeasView
            onSelectRecipe={(id) => {
              setSelectedVersionId(null);
              setCookPlannedMeal(null);
              setRecipeId(id);
              window.history.pushState({}, '', `/recipes/${encodeURIComponent(id)}`);
              setTab('detail');
            }}
            onStartCookMeal={(meal) => {
              setSelectedVersionId(meal.version_id);
              setCookPlannedMeal(meal);
              setCookOriginTab('meals');
              const hasRequestedVersion =
                recipe &&
                recipe.id === meal.recipe_id &&
                (recipe.active_version.id === meal.version_id ||
                  Boolean(recipe.versions?.some((v) => v.id === meal.version_id)));
              if (hasRequestedVersion) {
                setTab('cook');
              } else {
                setLoadingRecipe(true);
                setLoadError(null);
                setRecipe(null);
                setRecipeId(meal.recipe_id);
                setTab('cook');
                getRecipe(meal.recipe_id)
                  .then((loaded) => {
                    setRecipe(loaded);
                    setLoadingRecipe(false);
                  })
                  .catch((err: unknown) => {
                    setLoadError(
                      err instanceof Error ? err.message : 'Could not load recipe'
                    );
                    setRecipe(null);
                    setLoadingRecipe(false);
                  });
              }
            }}
          />
        )}

        {tab === 'lab' && (
          <LabView
            onSelectRecipe={(id, versionId) => {
              setSelectedVersionId(versionId ?? null);
              setRecipeId(id);
              window.history.pushState({}, '', `/recipes/${encodeURIComponent(id)}`);
              setTab('detail');
            }}
            onLabChanged={() => void refreshLabCount()}
          />
        )}

        {tab === 'import' && (
          <QuickImportView
            onRecipeSaved={(created) => {
              setRecipe(created);
              setRecipeId(created.id);
              window.history.pushState({}, '', `/recipes/${encodeURIComponent(created.id)}`);
              setTab('detail');
            }}
            onManualEntry={() => {
              resetForm();
              navigateTab('new');
            }}
          />
        )}

        {tab === 'settings' && (
          <SettingsView
            settings={instanceSettings}
            onSettingsChange={setInstanceSettings}
            onSignedOut={() => {
              setCurrentMember(null);
              setInstanceSettings(null);
              setRecipe(null);
              setSignedOut(true);
            }}
          />
        )}

        {tab === 'profile' && (
          <ProfileView
            member={currentMember}
            onMemberChange={setCurrentMember}
          />
        )}
      </main>

      {/* Variant B Countertop Bottom Dock */}
      <nav
        aria-label="Primary navigation"
        className="fixed bottom-6 left-1/2 -translate-x-1/2 z-30 flex items-center gap-1 bg-white/95 backdrop-blur shadow-lg ring-1 ring-stone-200/80 rounded-full p-1.5"
      >
        {(
          [
            ['meals', 'Meals & Ideas', Calendar],
            ['library', 'Library', UtensilsCrossed],
            ['lab', 'Lab', FlaskConical],
            ['import', 'Import', Plus],
          ] as const
        ).map(([key, label, Icon]) => {
          const active =
            tab === key || (key === 'library' && (tab === 'detail' || tab === 'new'));
          return (
            <button
              key={key}
              type="button"
              onClick={() => navigateTab(key)}
              className={`inline-flex items-center gap-2 px-4 py-2.5 rounded-full text-xs font-semibold transition-colors cursor-pointer ${
                active ? 'bg-stone-900 text-white' : 'text-stone-600 hover:bg-stone-100'
              }`}
            >
              <Icon className="w-4 h-4" />
              {label}
              {key === 'lab' && openExperimentCount > 0 && (
                <span
                  data-testid="lab-badge-count"
                  className={`inline-flex items-center justify-center rounded-full px-1.5 py-0.5 text-[10px] font-bold leading-none ${
                    active ? 'bg-amber-400 text-stone-950' : 'bg-amber-600 text-white'
                  }`}
                >
                  {openExperimentCount}
                </span>
              )}
            </button>
          );
        })}
      </nav>
    </div>
  );
}
