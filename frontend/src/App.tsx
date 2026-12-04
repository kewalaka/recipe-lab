import { FormEvent, useEffect, useState } from 'react';
import {
  ArrowLeft,
  Calendar,
  Clock,
  ExternalLink,
  FlaskConical,
  Plus,
  Settings,
  Trash2,
  User,
  Users,
  UtensilsCrossed,
} from 'lucide-react';
import { createRecipe, getRecipe, Recipe, SourceKind, updateRecipe } from './api';
import { LibraryView } from './components/LibraryView';
import { InlineTagEditor } from './components/InlineTagEditor';
import { MealsAndIdeasView } from './components/MealsAndIdeasView';

type Tab = 'meals' | 'library' | 'lab' | 'import' | 'new' | 'detail' | 'settings' | 'profile';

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

export function App() {
  const initialRecipeId = parseRecipeIdFromPath(window.location.pathname);

  const [tab, setTab] = useState<Tab>(initialRecipeId ? 'detail' : 'library');
  const [recipeId, setRecipeId] = useState<string | null>(initialRecipeId);
  const [recipe, setRecipe] = useState<Recipe | null>(null);
  const [loadingRecipe, setLoadingRecipe] = useState<boolean>(Boolean(initialRecipeId));
  const [loadError, setLoadError] = useState<string | null>(null);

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
  const [savingTags, setSavingTags] = useState(false);
  const [tagError, setTagError] = useState<string | null>(null);

  useEffect(() => {
    const onPopState = () => {
      const id = parseRecipeIdFromPath(window.location.pathname);
      if (id) {
        setRecipeId(id);
        setTab('detail');
      } else {
        setRecipeId(null);
        setTab('library');
      }
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  useEffect(() => {
    if (!recipeId) return;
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
  }, [recipeId]);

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

  return (
    <div className="min-h-screen bg-[#FAF7F2] text-stone-900 pb-28">
      {/* Top Bar */}
      <header className="max-w-4xl mx-auto px-6 pt-6 pb-4 flex items-center justify-between">
        <button
          type="button"
          onClick={() => navigateTab('library')}
          className="text-left cursor-pointer"
        >
          <span className="text-lg font-semibold tracking-tight text-stone-900">Recipe Lab</span>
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
              <article className="bg-white rounded-2xl p-6 sm:p-8 ring-1 ring-stone-200/80 space-y-6">
                <div className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-xs font-medium px-2.5 py-0.5 rounded-full bg-amber-100 text-amber-900">
                        {recipe.is_tried ? 'Tried' : 'Untried'}
                      </span>
                      <span className="text-xs font-medium px-2.5 py-0.5 rounded-full bg-stone-100 text-stone-700">
                        Active
                      </span>
                    </div>
                    <button
                      type="button"
                      aria-pressed={recipe.in_cook_next}
                      onClick={async () => {
                        const targetId = recipe.id;
                        const nextVal = !recipe.in_cook_next;
                        try {
                          const updated = await updateRecipe(targetId, {
                            in_cook_next: nextVal,
                          });
                          setRecipe((cur) => (cur && cur.id === targetId ? updated : cur));
                        } catch (err: unknown) {
                          setTagError(
                            err instanceof Error ? err.message : 'Could not update Cook Next'
                          );
                        }
                      }}
                      className={`text-xs font-medium px-3 py-1 rounded-full transition-colors cursor-pointer ${
                        recipe.in_cook_next
                          ? 'bg-stone-900 text-white'
                          : 'bg-stone-100 text-stone-700 hover:bg-stone-200'
                      }`}
                    >
                      {recipe.in_cook_next ? 'In Cook Next' : '+ Cook Next'}
                    </button>
                  </div>
                  <h1 className="text-3xl font-semibold tracking-tight text-stone-900">
                    {recipe.title}
                  </h1>
                  {recipe.description && (
                    <p className="text-stone-600 text-sm">{recipe.description}</p>
                  )}
                  <div className="pt-1 space-y-1.5">
                    <InlineTagEditor
                      tags={recipe.tags}
                      saving={savingTags}
                      onChangeTags={async (nextTags) => {
                        const targetId = recipe.id;
                        setSavingTags(true);
                        setTagError(null);
                        try {
                          const updated = await updateRecipe(targetId, { tags: nextTags });
                          setRecipe((current) =>
                            current && current.id === targetId ? updated : current
                          );
                        } catch (err: unknown) {
                          setTagError(
                            err instanceof Error ? err.message : 'Could not update tags'
                          );
                        } finally {
                          setSavingTags(false);
                        }
                      }}
                    />
                    {tagError && (
                      <p role="alert" className="text-xs text-red-700">
                        {tagError}
                      </p>
                    )}
                  </div>
                </div>

                <div className="flex flex-wrap gap-4 text-sm text-stone-600 border-y border-stone-100 py-3">
                  <span className="inline-flex items-center gap-1.5">
                    <Users className="w-4 h-4 text-stone-400" />
                    {recipe.active_version.servings}
                    {recipe.active_version.servings_unit
                      ? ` ${recipe.active_version.servings_unit}`
                      : ' servings'}
                  </span>
                  {recipe.active_version.prep_time_min != null && (
                    <span className="inline-flex items-center gap-1.5">
                      <Clock className="w-4 h-4 text-stone-400" />
                      Prep {recipe.active_version.prep_time_min}m
                    </span>
                  )}
                  {recipe.active_version.cook_time_min != null && (
                    <span className="inline-flex items-center gap-1.5">
                      <Clock className="w-4 h-4 text-stone-400" />
                      Cook {recipe.active_version.cook_time_min}m
                    </span>
                  )}
                </div>

                <div className="grid grid-cols-1 md:grid-cols-12 gap-8">
                  <div className="md:col-span-5 space-y-3">
                    <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                      Ingredients
                    </h2>
                    {recipe.active_version.ingredients.length === 0 ? (
                      <p className="text-sm text-stone-400">No ingredients listed.</p>
                    ) : (
                      <ul className="space-y-2 text-sm">
                        {recipe.active_version.ingredients.map((ing, idx) => (
                          <li key={idx} className="flex gap-2">
                            <span className="font-medium text-stone-900">
                              {[ing.qty, ing.unit].filter(Boolean).join(' ')}
                            </span>
                            <span className="text-stone-700">
                              {ing.item}
                              {ing.note ? (
                                <span className="text-stone-400"> ({ing.note})</span>
                              ) : null}
                            </span>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>

                  <div className="md:col-span-7 space-y-3">
                    <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                      Steps
                    </h2>
                    {recipe.active_version.steps.length === 0 ? (
                      <p className="text-sm text-stone-400">No steps listed.</p>
                    ) : (
                      <ol className="space-y-3 text-sm text-stone-800">
                        {recipe.active_version.steps.map((step, idx) => (
                          <li key={idx} className="flex gap-3">
                            <span className="font-semibold text-stone-400 tabular-nums">
                              {idx + 1}.
                            </span>
                            <span>{step.text}</span>
                          </li>
                        ))}
                      </ol>
                    )}
                  </div>
                </div>

                {recipe.active_version.notes && (
                  <div className="pt-4 border-t border-stone-100 space-y-1">
                    <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                      Notes
                    </h2>
                    <p className="text-sm text-stone-700 whitespace-pre-wrap">
                      {recipe.active_version.notes}
                    </p>
                  </div>
                )}

                {recipe.sources.length > 0 && (
                  <div className="pt-4 border-t border-stone-100 space-y-2">
                    <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                      Sources
                    </h2>
                    <ul className="space-y-1.5 text-sm">
                      {recipe.sources.map((src) => (
                        <li key={src.id} className="flex items-center gap-2 text-stone-700">
                          <span className="text-xs uppercase text-stone-400">{src.kind}</span>
                          {src.url ? (
                            <a
                              href={src.url}
                              target="_blank"
                              rel="noreferrer"
                              className="inline-flex items-center gap-1 underline decoration-stone-300 hover:decoration-stone-700"
                            >
                              {src.label}
                              <ExternalLink className="w-3.5 h-3.5 text-stone-400" />
                            </a>
                          ) : (
                            <span>{src.label}</span>
                          )}
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
              </article>
            )}
          </section>
        )}

        {tab === 'meals' && (
          <MealsAndIdeasView
            onSelectRecipe={(id) => {
              setRecipeId(id);
              window.history.pushState({}, '', `/recipes/${encodeURIComponent(id)}`);
              setTab('detail');
            }}
          />
        )}

        {tab === 'lab' && (
          <section className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 space-y-2">
            <h1 className="text-2xl font-semibold tracking-tight">Lab</h1>
            <p className="text-sm text-stone-500">
              Open cooking experiments and side-by-side comparisons will appear here.
            </p>
          </section>
        )}

        {tab === 'import' && (
          <section className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 space-y-3">
            <h1 className="text-2xl font-semibold tracking-tight">Import</h1>
            <p className="text-sm text-stone-500">
              Quick URL and text import is coming next. You can create a recipe manually in the meantime.
            </p>
            <button
              type="button"
              onClick={() => {
                resetForm();
                navigateTab('new');
              }}
              className="inline-flex items-center gap-2 rounded-full bg-stone-900 px-4 py-2 text-sm font-medium text-white hover:bg-stone-800 cursor-pointer"
            >
              <Plus className="w-4 h-4" />
              New Recipe
            </button>
          </section>
        )}

        {tab === 'settings' && (
          <section className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 space-y-2">
            <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
            <p className="text-sm text-stone-500">
              Cookbook title, household timezone, and JSON export will appear here.
            </p>
          </section>
        )}

        {tab === 'profile' && (
          <section className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 space-y-2">
            <h1 className="text-2xl font-semibold tracking-tight">Profile</h1>
            <p className="text-sm text-stone-500">
              Display name and Cook Mode wake-lock defaults will appear here.
            </p>
          </section>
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
            </button>
          );
        })}
      </nav>
    </div>
  );
}
