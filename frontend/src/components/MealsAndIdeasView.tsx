import { FormEvent, useCallback, useEffect, useRef, useState } from 'react';
import {
  Calendar,
  Check,
  ChefHat,
  Clock,
  History,
  Plus,
  Search,
  Shuffle,
  Sparkles,
  Star,
  Trash2,
  X,
} from 'lucide-react';
import {
  createMeal,
  deleteMeal,
  IdeasScope,
  listIdeas,
  listMeals,
  listRecipes,
  MealEntry,
  MealStatus,
  RecipeSummary,
  updateMeal,
  updateRecipe,
} from '../api';

interface MealsAndIdeasViewProps {
  onSelectRecipe: (id: string) => void;
  onStartCookMeal?: (meal: MealEntry) => void;
}

const IDEAS_SCOPES: Array<{ value: IdeasScope; label: string }> = [
  { value: 'all', label: 'All' },
  { value: 'untried', label: 'Untried' },
  { value: 'favourites', label: 'Favourites' },
];

export function MealsAndIdeasView({
  onSelectRecipe,
  onStartCookMeal,
}: MealsAndIdeasViewProps) {
  const [viewMode, setViewMode] = useState<'home' | 'history'>('home');
  const [todayDate, setTodayDate] = useState<string>(() =>
    new Date().toISOString().slice(0, 10)
  );

  // Upcoming Planned + Cook Next + Ideas state
  const [upcomingMeals, setUpcomingMeals] = useState<MealEntry[]>([]);
  const [cookNextRecipes, setCookNextRecipes] = useState<RecipeSummary[]>([]);
  const [ideas, setIdeas] = useState<RecipeSummary[]>([]);
  const [ideasScope, setIdeasScope] = useState<IdeasScope>('all');
  const [loadingHome, setLoadingHome] = useState(true);
  const [shufflingIdeas, setShufflingIdeas] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Plan / Log Meal modal or inline form state
  const [planFormOpen, setPlanFormOpen] = useState(false);
  const [planStatus, setPlanStatus] = useState<MealStatus>('planned');
  const [planRecipeId, setPlanRecipeId] = useState<string>('');
  const [planDate, setPlanDate] = useState('');
  const [planNotes, setPlanNotes] = useState('');
  const [allRecipes, setAllRecipes] = useState<RecipeSummary[]>([]);
  const [savingMeal, setSavingMeal] = useState(false);

  // History view state
  const [historyMeals, setHistoryMeals] = useState<MealEntry[]>([]);
  const [historyQuery, setHistoryQuery] = useState('');
  const [debouncedHistoryQuery, setDebouncedHistoryQuery] = useState('');
  const [loadingHistory, setLoadingHistory] = useState(false);

  // Request-generation guards and per-recipe in-flight plan guards
  const homeReqIdRef = useRef(0);
  const ideasReqIdRef = useRef(0);
  const historyReqIdRef = useRef(0);
  const planningInFlightRef = useRef<Set<string>>(new Set());
  const [planningRecipeIds, setPlanningRecipeIds] = useState<Record<string, boolean>>({});

  const loadIdeasOnly = useCallback(
    async (scope: IdeasScope) => {
      const reqId = ++ideasReqIdRef.current;
      setShufflingIdeas(true);
      try {
        const nextIdeas = await listIdeas({ scope });
        if (reqId !== ideasReqIdRef.current) return;
        setIdeas(nextIdeas);
      } catch (err: unknown) {
        if (reqId !== ideasReqIdRef.current) return;
        setError(err instanceof Error ? err.message : 'Could not load ideas');
      } finally {
        if (reqId === ideasReqIdRef.current) {
          setShufflingIdeas(false);
        }
      }
    },
    []
  );

  const loadHomeData = useCallback(
    async (scope: IdeasScope) => {
      const homeReqId = ++homeReqIdRef.current;
      const ideasReqId = ++ideasReqIdRef.current;
      setShufflingIdeas(false);
      setLoadingHome(true);
      setError(null);
      try {
        const [upcomingRes, cookNextRes, ideasRes, activeRecipesRes] = await Promise.all([
          listMeals({ upcoming: true }),
          listRecipes({ status: 'all', in_cook_next: true }),
          listIdeas({ scope }),
          listRecipes({ status: 'all', sort: 'az' }),
        ]);

        if (homeReqId !== homeReqIdRef.current) return;

        setTodayDate(upcomingRes.today);
        setPlanDate((cur) => cur || upcomingRes.today);
        setUpcomingMeals(upcomingRes.meals);
        setCookNextRecipes(cookNextRes);
        if (ideasReqId === ideasReqIdRef.current) {
          setIdeas(ideasRes);
        }
        setAllRecipes(activeRecipesRes);
        setPlanRecipeId((cur) => cur || (activeRecipesRes[0]?.id ?? ''));
      } catch (err: unknown) {
        if (homeReqId !== homeReqIdRef.current) return;
        setError(err instanceof Error ? err.message : 'Could not load Meals & Ideas');
      } finally {
        if (homeReqId === homeReqIdRef.current) {
          setLoadingHome(false);
        }
      }
    },
    []
  );

  useEffect(() => {
    void loadHomeData(ideasScope);
  }, [loadHomeData, ideasScope]);

  // Debounce history filter input
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedHistoryQuery(historyQuery.trim());
    }, 150);
    return () => window.clearTimeout(timer);
  }, [historyQuery]);

  const loadHistoryData = useCallback(async (q: string) => {
    const reqId = ++historyReqIdRef.current;
    setLoadingHistory(true);
    setError(null);
    try {
      const res = await listMeals({ status: 'cooked', q });
      if (reqId !== historyReqIdRef.current) return;
      setHistoryMeals(res.meals);
    } catch (err: unknown) {
      if (reqId !== historyReqIdRef.current) return;
      setError(err instanceof Error ? err.message : 'Could not load meal history');
    } finally {
      if (reqId === historyReqIdRef.current) {
        setLoadingHistory(false);
      }
    }
  }, []);

  useEffect(() => {
    if (viewMode === 'history') {
      void loadHistoryData(debouncedHistoryQuery);
    }
  }, [viewMode, debouncedHistoryQuery, loadHistoryData]);

  const handleMarkCooked = async (meal: MealEntry) => {
    setError(null);
    try {
      await updateMeal(meal.id, { status: 'cooked' });
      await loadHomeData(ideasScope);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not mark meal cooked');
    }
  };

  const handleDeleteMeal = async (mealId: string) => {
    setError(null);
    try {
      await deleteMeal(mealId);
      if (viewMode === 'history') {
        await loadHistoryData(debouncedHistoryQuery);
      } else {
        await loadHomeData(ideasScope);
      }
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not delete meal entry');
    }
  };

  const handlePinToCookNext = async (recipeId: string) => {
    setError(null);
    try {
      await updateRecipe(recipeId, { in_cook_next: true });
      await loadHomeData(ideasScope);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not add to Cook Next');
    }
  };

  const handleUnpinCookNext = async (recipeId: string) => {
    setError(null);
    try {
      await updateRecipe(recipeId, { in_cook_next: false });
      await loadHomeData(ideasScope);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not remove from Cook Next');
    }
  };

  const handleQuickPlanFromCookNext = async (recipe: RecipeSummary) => {
    if (planningInFlightRef.current.has(recipe.id)) return;
    planningInFlightRef.current.add(recipe.id);
    setPlanningRecipeIds((prev) => ({ ...prev, [recipe.id]: true }));
    setError(null);
    try {
      await createMeal({
        recipe_id: recipe.id,
        meal_date: todayDate,
        status: 'planned',
      });
      await updateRecipe(recipe.id, { in_cook_next: false });
      await loadHomeData(ideasScope);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not plan recipe');
    } finally {
      planningInFlightRef.current.delete(recipe.id);
      setPlanningRecipeIds((prev) => {
        const next = { ...prev };
        delete next[recipe.id];
        return next;
      });
    }
  };

  const handleSubmitPlanForm = async (e: FormEvent) => {
    e.preventDefault();
    setSavingMeal(true);
    setError(null);
    try {
      await createMeal({
        recipe_id: planRecipeId,
        meal_date: planDate || todayDate,
        status: planStatus,
        notes: planNotes.trim() || undefined,
      });
      setPlanFormOpen(false);
      setPlanNotes('');
      if (viewMode === 'history') {
        await loadHistoryData(debouncedHistoryQuery);
      }
      await loadHomeData(ideasScope);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not save meal entry');
    } finally {
      setSavingMeal(false);
    }
  };

  return (
    <section className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">
            {viewMode === 'history' ? 'Meal History' : 'Meals & Ideas'}
          </h1>
          <p className="text-sm text-stone-500 mt-0.5">
            {viewMode === 'history'
              ? 'When did we last have...? Search cooked meals, notes, and cooks.'
              : 'Plan upcoming meals, shortlist Cook Next, or shuffle dinner ideas.'}
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            aria-pressed={viewMode === 'history'}
            onClick={() => setViewMode((m) => (m === 'home' ? 'history' : 'home'))}
            className={`inline-flex items-center gap-2 rounded-full px-4 py-2 text-sm font-medium border transition-colors cursor-pointer ${
              viewMode === 'history'
                ? 'bg-stone-900 text-white border-stone-900'
                : 'bg-white text-stone-700 border-stone-200 hover:bg-stone-100'
            }`}
          >
            <History className="w-4 h-4" />
            {viewMode === 'history' ? 'Back to Meals & Ideas' : 'History'}
          </button>

          <button
            type="button"
            onClick={() => {
              setPlanStatus(viewMode === 'history' ? 'cooked' : 'planned');
              setPlanDate(todayDate);
              setPlanFormOpen((open) => !open);
            }}
            className="inline-flex items-center gap-1.5 rounded-full bg-stone-900 px-4 py-2 text-sm font-medium text-white hover:bg-stone-800 transition-colors cursor-pointer"
          >
            <Plus className="w-4 h-4" />
            {viewMode === 'history' ? 'Log Cooked Meal' : 'Plan Meal'}
          </button>
        </div>
      </div>

      {error && (
        <div
          role="alert"
          className="rounded-2xl bg-red-50 border border-red-200 p-4 text-sm text-red-800"
        >
          {error}
        </div>
      )}

      {planFormOpen && (
        <form
          onSubmit={handleSubmitPlanForm}
          aria-label="Meal entry form"
          className="bg-white rounded-2xl p-5 ring-1 ring-stone-200/80 space-y-4"
        >
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold text-stone-900">
              {planStatus === 'cooked' ? 'Log Cooked Meal' : 'Plan a Meal'}
            </h2>
            <button
              type="button"
              aria-label="Close meal form"
              onClick={() => setPlanFormOpen(false)}
              className="text-stone-400 hover:text-stone-700 cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label htmlFor="meal-recipe-select" className="block text-xs font-medium text-stone-600 mb-1">
                Recipe
              </label>
              <select
                id="meal-recipe-select"
                required
                value={planRecipeId}
                onChange={(e) => setPlanRecipeId(e.target.value)}
                className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm bg-white"
              >
                <option value="" disabled>
                  Select a recipe
                </option>
                {allRecipes.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.title}
                  </option>
                ))}
              </select>
            </div>

            <div>
              <label htmlFor="meal-date-input" className="block text-xs font-medium text-stone-600 mb-1">
                Date
              </label>
              <input
                id="meal-date-input"
                type="date"
                required
                value={planDate}
                onChange={(e) => setPlanDate(e.target.value)}
                className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 items-end">
            <div className="sm:col-span-2">
              <label htmlFor="meal-notes-input" className="block text-xs font-medium text-stone-600 mb-1">
                Notes
              </label>
              <input
                id="meal-notes-input"
                type="text"
                value={planNotes}
                onChange={(e) => setPlanNotes(e.target.value)}
                placeholder="e.g. doubled the garlic, kids loved it"
                className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
              />
            </div>

            <div>
              <label htmlFor="meal-status-select" className="block text-xs font-medium text-stone-600 mb-1">
                Status
              </label>
              <select
                id="meal-status-select"
                value={planStatus}
                onChange={(e) => setPlanStatus(e.target.value as MealStatus)}
                className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm bg-white"
              >
                <option value="planned">Planned</option>
                <option value="cooked">Cooked</option>
              </select>
            </div>
          </div>

          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setPlanFormOpen(false)}
              className="rounded-full px-4 py-1.5 text-xs font-medium text-stone-600 hover:bg-stone-100 cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={savingMeal}
              className="rounded-full bg-stone-900 px-4 py-1.5 text-xs font-semibold text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
            >
              {savingMeal ? 'Saving...' : 'Save Meal'}
            </button>
          </div>
        </form>
      )}

      {viewMode === 'history' ? (
        <div className="space-y-4" aria-label="Cooked meal history">
          <div className="relative">
            <Search className="w-4 h-4 text-stone-400 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              type="search"
              aria-label="Filter meal history"
              value={historyQuery}
              onChange={(e) => setHistoryQuery(e.target.value)}
              placeholder="Filter by recipe title, cook notes, or cooked by..."
              className="w-full rounded-full bg-white border border-stone-200 pl-10 pr-9 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
            />
            {historyQuery && (
              <button
                type="button"
                aria-label="Clear history filter"
                onClick={() => {
                  setHistoryQuery('');
                  setDebouncedHistoryQuery('');
                }}
                className="absolute right-3 top-1/2 -translate-y-1/2 text-stone-400 hover:text-stone-700 cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            )}
          </div>

          {loadingHistory ? (
            <div className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 text-sm text-stone-500">
              Loading cooked history...
            </div>
          ) : historyMeals.length === 0 ? (
            <div className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-center text-sm text-stone-500">
              {debouncedHistoryQuery
                ? 'No cooked meals match that filter.'
                : 'No cooked meals logged yet.'}
            </div>
          ) : (
            <div className="space-y-2.5">
              {historyMeals.map((m) => {
                const displayTitle = m.recipe_title;
                return (
                  <div
                    key={m.id}
                    className="bg-white rounded-2xl p-4 ring-1 ring-stone-200/80 flex flex-wrap items-center justify-between gap-3"
                  >
                    <div className="space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-xs font-semibold px-2.5 py-1 rounded-lg bg-emerald-50 text-emerald-800 tabular-nums">
                          {m.meal_date}
                        </span>
                        <button
                          type="button"
                          onClick={() => onSelectRecipe(m.recipe_id)}
                          className="font-semibold text-stone-900 hover:underline text-left cursor-pointer"
                        >
                          {displayTitle}
                        </button>
                        {m.cooked_by_name && (
                          <span className="text-xs text-stone-500">
                            Cooked by {m.cooked_by_name}
                          </span>
                        )}
                      </div>
                      {m.notes && <p className="text-sm text-stone-600">{m.notes}</p>}
                    </div>

                    <button
                      type="button"
                      aria-label={`Delete meal ${displayTitle}`}
                      onClick={() => handleDeleteMeal(m.id)}
                      className="p-2 text-stone-400 hover:text-stone-700 cursor-pointer"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      ) : loadingHome ? (
        <div className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-sm text-stone-500">
          Loading Meals & Ideas...
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-12 gap-5">
          {/* Left column: Upcoming Planned & Cook Next */}
          <div className="md:col-span-7 space-y-5">
            <div
              aria-label="Upcoming Planned"
              className="bg-white rounded-2xl p-5 ring-1 ring-stone-200/80 space-y-3"
            >
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500 flex items-center gap-1.5">
                  <Calendar className="w-4 h-4" />
                  Upcoming Planned
                </h2>
                <span className="text-xs text-stone-400">From {todayDate}</span>
              </div>

              {upcomingMeals.length === 0 ? (
                <p className="text-sm text-stone-500 py-2">
                  Nothing planned from today onwards. Pick a recipe from Cook Next or Ideas, or tap Plan Meal.
                </p>
              ) : (
                <div className="space-y-2">
                  {upcomingMeals.map((m) => {
                    const displayTitle = m.recipe_title;
                    return (
                      <div
                        key={m.id}
                        className="flex flex-wrap items-center justify-between gap-2 p-3 rounded-xl bg-stone-50"
                      >
                        <div className="flex items-center gap-3 min-w-0">
                          <span className="text-xs font-semibold px-2.5 py-1 rounded-lg bg-white text-stone-700 ring-1 ring-stone-200/70 tabular-nums shrink-0">
                            {m.meal_date}
                          </span>
                          <div className="min-w-0">
                            <button
                              type="button"
                              onClick={() => onSelectRecipe(m.recipe_id)}
                              className="font-medium text-sm text-stone-900 hover:underline truncate block text-left cursor-pointer"
                            >
                              {displayTitle}
                            </button>
                            {m.notes && (
                              <span className="text-xs text-stone-500 block truncate">
                                {m.notes}
                              </span>
                            )}
                          </div>
                        </div>

                        <div className="flex items-center gap-1.5">
                          <button
                            type="button"
                            aria-label={`Cook ${displayTitle}`}
                            onClick={() =>
                              onStartCookMeal ? onStartCookMeal(m) : onSelectRecipe(m.recipe_id)
                            }
                            className="inline-flex items-center gap-1 text-xs font-medium px-3 py-1.5 rounded-lg bg-stone-900 text-white hover:bg-stone-800 cursor-pointer"
                          >
                            <ChefHat className="w-3.5 h-3.5" />
                            Cook
                          </button>
                          <button
                            type="button"
                            aria-label={`Mark cooked ${displayTitle}`}
                            onClick={() => handleMarkCooked(m)}
                            className="inline-flex items-center gap-1 text-xs font-medium px-2.5 py-1.5 rounded-lg bg-emerald-50 text-emerald-800 ring-1 ring-emerald-200 hover:bg-emerald-100 cursor-pointer"
                          >
                            <Check className="w-3.5 h-3.5" />
                            Mark cooked
                          </button>
                          <button
                            type="button"
                            aria-label={`Remove planned ${displayTitle}`}
                            onClick={() => handleDeleteMeal(m.id)}
                            className="p-1.5 text-stone-400 hover:text-stone-700 cursor-pointer"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            <div
              aria-label="Cook Next"
              className="bg-white rounded-2xl p-5 ring-1 ring-stone-200/80 space-y-3"
            >
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                  Cook Next ({cookNextRecipes.length})
                </h2>
                <span className="text-xs text-stone-400">Cleared automatically when cooked</span>
              </div>

              {cookNextRecipes.length === 0 ? (
                <p className="text-sm text-stone-500 py-2">
                  Your Cook Next shortlist is empty. Tap + Next on an Idea or pin from any Recipe.
                </p>
              ) : (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  {cookNextRecipes.map((r) => {
                    const totalMin =
                      r.prep_time_min != null || r.cook_time_min != null
                        ? (r.prep_time_min ?? 0) + (r.cook_time_min ?? 0)
                        : null;
                    return (
                      <div
                        key={r.id}
                        className="p-3.5 rounded-xl bg-stone-50 flex flex-col justify-between gap-2.5"
                      >
                        <div>
                          <div className="flex items-center justify-between gap-1">
                            <span
                              className={`text-[11px] font-medium px-2 py-0.5 rounded-full ${
                                r.is_tried
                                  ? 'bg-emerald-50 text-emerald-800'
                                  : 'bg-amber-100 text-amber-900'
                              }`}
                            >
                              {r.is_tried ? 'Tried' : 'Untried'}
                            </span>
                            {totalMin != null && (
                              <span className="text-xs text-stone-400 inline-flex items-center gap-1">
                                <Clock className="w-3 h-3" />
                                {totalMin}m
                              </span>
                            )}
                          </div>
                          <button
                            type="button"
                            onClick={() => onSelectRecipe(r.id)}
                            className="font-medium text-sm text-stone-900 mt-1.5 hover:underline text-left cursor-pointer"
                          >
                            {r.title}
                          </button>
                        </div>

                        <div className="flex items-center justify-between gap-2 pt-1">
                          <button
                            type="button"
                            aria-label={`Plan ${r.title}`}
                            disabled={Boolean(planningRecipeIds[r.id])}
                            onClick={() => handleQuickPlanFromCookNext(r)}
                            className="text-xs font-semibold text-stone-800 bg-white px-2.5 py-1 rounded-lg ring-1 ring-stone-200 hover:bg-stone-100 disabled:opacity-50 cursor-pointer"
                          >
                            Plan
                          </button>
                          <button
                            type="button"
                            aria-label={`Remove ${r.title} from Cook Next`}
                            onClick={() => handleUnpinCookNext(r.id)}
                            className="text-xs text-stone-400 hover:text-stone-700 cursor-pointer"
                          >
                            Remove
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </div>

          {/* Right column: Ideas */}
          <div
            aria-label="Ideas"
            className="md:col-span-5 bg-white rounded-2xl p-5 ring-1 ring-stone-200/80 space-y-4 self-start"
          >
            <div className="flex items-center justify-between">
              <div>
                <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500 flex items-center gap-1.5">
                  <Sparkles className="w-4 h-4 text-amber-600" />
                  Ideas
                </h2>
                <p className="text-xs text-stone-400 mt-0.5">
                  Not sure what to make? Shuffle 3 from your library.
                </p>
              </div>
              <button
                type="button"
                disabled={shufflingIdeas}
                onClick={() => loadIdeasOnly(ideasScope)}
                className="inline-flex items-center gap-1.5 text-xs font-medium px-3 py-1.5 rounded-full bg-stone-100 hover:bg-stone-200 text-stone-700 disabled:opacity-50 cursor-pointer"
              >
                <Shuffle className="w-3.5 h-3.5" />
                Shuffle
              </button>
            </div>

            <div className="flex gap-1.5" role="group" aria-label="Ideas scope">
              {IDEAS_SCOPES.map((pill) => {
                const active = ideasScope === pill.value;
                return (
                  <button
                    key={pill.value}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setIdeasScope(pill.value)}
                    className={`text-xs px-3 py-1 rounded-full font-medium transition-colors cursor-pointer ${
                      active
                        ? 'bg-stone-900 text-white'
                        : 'bg-stone-100 text-stone-600 hover:bg-stone-200'
                    }`}
                  >
                    {pill.label}
                  </button>
                );
              })}
            </div>

            {ideas.length === 0 ? (
              <p className="text-sm text-stone-500 py-2">
                No matching ideas right now. Recipes already in Upcoming Planned or Cook Next are excluded.
              </p>
            ) : (
              <div className="space-y-2.5">
                {ideas.map((r) => {
                  const totalMin =
                    r.prep_time_min != null || r.cook_time_min != null
                      ? (r.prep_time_min ?? 0) + (r.cook_time_min ?? 0)
                      : null;
                  return (
                    <div
                      key={r.id}
                      className="p-3.5 rounded-xl border border-stone-200/80 flex items-center justify-between gap-3"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5">
                          <button
                            type="button"
                            onClick={() => onSelectRecipe(r.id)}
                            className="font-medium text-sm text-stone-900 hover:underline truncate text-left cursor-pointer"
                          >
                            {r.title}
                          </button>
                          {r.is_favourite && (
                            <Star
                              className="w-3.5 h-3.5 fill-amber-400 text-amber-400 shrink-0"
                              aria-label="Favourite"
                            />
                          )}
                        </div>
                        <div className="text-xs text-stone-500 mt-0.5 flex flex-wrap items-center gap-1.5">
                          <span>{r.is_tried ? 'Tried' : 'Untried'}</span>
                          {totalMin != null && <span>· {totalMin}m</span>}
                          {r.tags.length > 0 && <span>· {r.tags.slice(0, 2).join(', ')}</span>}
                        </div>
                      </div>
                      <button
                        type="button"
                        aria-label={`Add ${r.title} to Cook Next`}
                        onClick={() => handlePinToCookNext(r.id)}
                        className="text-xs font-medium px-2.5 py-1.5 rounded-lg bg-stone-100 hover:bg-stone-200 text-stone-700 shrink-0 cursor-pointer"
                      >
                        + Next
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
