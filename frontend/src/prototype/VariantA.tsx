import { useState } from 'react';
import {
  Archive,
  Bookmark,
  Calendar,
  Check,
  CheckCircle2,
  ChefHat,
  Clock,
  FlaskConical,
  Heart,
  Maximize2,
  Minimize2,
  Plus,
  Search,
  Sparkles,
  Sun,
  X,
} from 'lucide-react';
import { QuickImportFlow } from './QuickImportFlow';
import {
  formatDateLabel,
  formatScaledQty,
  getActiveVersion,
  usePrototypeStore,
} from './store';

/**
 * Variant A — "Kitchen Split"
 * Master-detail iPad split view: persistent left rail (Library / Meals toggle)
 * + spacious right recipe canvas, version pill strip, full-screen Cook Mode,
 * and slide-over Quick Import sheet.
 */
export function VariantA() {
  const {
    recipes,
    meals,
    selectedRecipeId,
    selectedVersionId,
    selectRecipe,
    selectVersion,
    toggleCookNext,
    toggleFavourite,
    startExperiment,
    updateVersion,
    makeVersionActive,
    keepExperimentAsVariant,
    archiveExperiment,
    addMealEntry,
    updateMealStatus,
  } = usePrototypeStore();

  const [railTab, setRailTab] = useState<'library' | 'meals'>('library');
  const [filter, setFilter] = useState<'all' | 'next' | 'lab' | 'untried'>('all');
  const [query, setQuery] = useState('');
  const [cookMode, setCookMode] = useState(false);
  const [wakeLock, setWakeLock] = useState(true);
  const [scale, setScale] = useState(1);
  const [checkedIngs, setCheckedIngs] = useState<Record<string, boolean>>({});
  const [activeStepIdx, setActiveStepIdx] = useState(0);
  const [showImportDrawer, setShowImportDrawer] = useState(false);
  const [showNewExp, setShowNewExp] = useState(false);
  const [expName, setExpName] = useState('');
  const [expWhatChanged, setExpWhatChanged] = useState('');
  const [cookNoteInput, setCookNoteInput] = useState('');
  const [showLogPopover, setShowLogPopover] = useState(false);

  const recipe = recipes.find((r) => r.id === selectedRecipeId) ?? recipes[0];
  const version =
    recipe.versions.find((v) => v.id === selectedVersionId) ?? getActiveVersion(recipe);

  const filteredRecipes = recipes.filter((r) => {
    if (r.isRetired) return false;
    if (filter === 'next' && !r.inCookNext) return false;
    if (filter === 'lab' && !r.versions.some((v) => v.role === 'experiment')) return false;
    if (filter === 'untried' && r.isTried) return false;
    if (query.trim()) {
      const q = query.toLowerCase();
      return (
        r.title.toLowerCase().includes(q) ||
        r.tags.some((t) => t.toLowerCase().includes(q))
      );
    }
    return true;
  });

  const plannedMeals = meals.filter((m) => m.status === 'planned');
  const cookedMeals = meals.filter((m) => m.status === 'cooked');
  const versionMeals = meals.filter(
    (m) => m.recipeId === recipe.id && m.versionId === version.id
  );

  const toggleIng = (id: string) =>
    setCheckedIngs((prev) => ({ ...prev, [id]: !prev[id] }));

  const handleStartExp = () => {
    startExperiment(recipe.id, version.id, expName, expWhatChanged);
    setExpName('');
    setExpWhatChanged('');
    setShowNewExp(false);
  };

  if (cookMode) {
    return (
      <div className="min-h-screen bg-stone-950 text-stone-100 flex flex-col pb-16">
        <header className="flex items-center justify-between px-6 py-4 border-b border-stone-800">
          <div className="flex items-center gap-3 min-w-0">
            <span className="text-2xl">{recipe.heroEmoji}</span>
            <div className="truncate">
              <h1 className="text-xl font-bold truncate">{recipe.title}</h1>
              <p className="text-xs text-stone-400">
                {version.role === 'active' ? 'Active' : `${version.role}: ${version.name}`} · Serves{' '}
                {formatScaledQty(version.servings, scale)}
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2 shrink-0">
            <div className="flex items-center rounded-lg bg-stone-900 border border-stone-800 p-0.5 text-xs">
              {[0.5, 1, 1.5, 2].map((m) => (
                <button
                  key={m}
                  type="button"
                  onClick={() => setScale(m)}
                  className={`px-2.5 py-1.5 rounded-md font-semibold cursor-pointer ${
                    scale === m ? 'bg-amber-500 text-stone-950' : 'text-stone-400'
                  }`}
                >
                  {m}×
                </button>
              ))}
            </div>

            <button
              type="button"
              onClick={() => setWakeLock((v) => !v)}
              className={`inline-flex items-center gap-1.5 px-3 py-2 rounded-lg text-xs font-medium cursor-pointer ${
                wakeLock
                  ? 'bg-emerald-950 text-emerald-300 border border-emerald-800'
                  : 'bg-stone-900 text-stone-400 border border-stone-800'
              }`}
            >
              <Sun className="w-3.5 h-3.5" />
              {wakeLock ? 'Screen awake' : 'Wake lock off'}
            </button>

            <button
              type="button"
              onClick={() => setCookMode(false)}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-stone-800 hover:bg-stone-700 text-xs font-semibold cursor-pointer"
            >
              <Minimize2 className="w-3.5 h-3.5" />
              Exit Cook Mode
            </button>
          </div>
        </header>

        <div className="flex-1 grid grid-cols-1 md:grid-cols-12 gap-6 p-6 max-w-6xl w-full mx-auto">
          <aside className="md:col-span-4 space-y-3">
            <div className="flex items-center justify-between">
              <h2 className="text-xs font-semibold uppercase tracking-wider text-stone-400">
                Ingredients · tap to tick
              </h2>
              <button
                type="button"
                onClick={() => setCheckedIngs({})}
                className="text-xs text-stone-500 hover:text-stone-300 cursor-pointer"
              >
                Clear
              </button>
            </div>
            <ul className="space-y-2">
              {version.ingredients.map((ing) => {
                const done = !!checkedIngs[ing.id];
                return (
                  <li key={ing.id}>
                    <button
                      type="button"
                      onClick={() => toggleIng(ing.id)}
                      className={`w-full text-left px-4 py-3 rounded-xl border text-base transition-colors cursor-pointer flex items-start gap-3 ${
                        done
                          ? 'bg-stone-900/50 border-stone-800 text-stone-500 line-through'
                          : 'bg-stone-900 border-stone-800 text-stone-100 hover:border-amber-500/60'
                      }`}
                    >
                      <span
                        className={`mt-1 w-4 h-4 rounded border flex items-center justify-center shrink-0 ${
                          done ? 'bg-amber-500 border-amber-500 text-stone-950' : 'border-stone-600'
                        }`}
                      >
                        {done && <Check className="w-3 h-3" />}
                      </span>
                      <span>
                        <strong className="text-amber-300 font-semibold">
                          {formatScaledQty(ing.qty, scale)} {ing.unit}
                        </strong>{' '}
                        {ing.item}
                        {ing.note ? <span className="text-stone-400">, {ing.note}</span> : null}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </aside>

          <section className="md:col-span-8 space-y-4">
            <h2 className="text-xs font-semibold uppercase tracking-wider text-stone-400">
              Steps · tap a step to focus
            </h2>
            <ol className="space-y-3">
              {version.steps.map((st, idx) => {
                const focused = idx === activeStepIdx;
                return (
                  <li key={st.id}>
                    <button
                      type="button"
                      onClick={() => setActiveStepIdx(idx)}
                      className={`w-full text-left p-5 rounded-2xl border transition-all cursor-pointer flex gap-4 ${
                        focused
                          ? 'bg-stone-900 border-amber-500 ring-1 ring-amber-500/40 text-white'
                          : 'bg-stone-900/40 border-stone-800/80 text-stone-400 hover:text-stone-200'
                      }`}
                    >
                      <span
                        className={`w-8 h-8 rounded-full flex items-center justify-center font-bold text-sm shrink-0 ${
                          focused ? 'bg-amber-500 text-stone-950' : 'bg-stone-800 text-stone-400'
                        }`}
                      >
                        {idx + 1}
                      </span>
                      <span className="text-xl leading-relaxed">{st.text}</span>
                    </button>
                  </li>
                );
              })}
            </ol>
          </section>
        </div>
      </div>
    );
  }

  return (
    <div className="h-screen flex flex-col bg-stone-50 text-stone-900 overflow-hidden">
      {/* Slim Top Bar */}
      <header className="h-14 shrink-0 bg-white border-b border-stone-200 px-4 flex items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <ChefHat className="w-5 h-5 text-amber-600" />
          <span className="font-bold tracking-tight text-stone-900">Recipe Lab</span>
          <span className="hidden sm:inline text-xs text-stone-400">· Kitchen Split</span>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setShowImportDrawer(true)}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-stone-900 text-white text-xs font-semibold hover:bg-stone-800 cursor-pointer"
          >
            <Plus className="w-4 h-4" />
            Quick Import
          </button>
        </div>
      </header>

      {/* Split Master-Detail Body */}
      <div className="flex-1 flex min-h-0">
        {/* Left Rail */}
        <aside className="w-80 lg:w-96 shrink-0 bg-white border-r border-stone-200 flex flex-col min-h-0">
          <div className="p-3 border-b border-stone-100 space-y-2.5">
            <div className="grid grid-cols-2 rounded-lg bg-stone-100 p-0.5 text-xs font-semibold">
              <button
                type="button"
                onClick={() => setRailTab('library')}
                className={`py-1.5 rounded-md cursor-pointer ${
                  railTab === 'library' ? 'bg-white text-stone-900 shadow-xs' : 'text-stone-500'
                }`}
              >
                Library ({recipes.filter((r) => !r.isRetired).length})
              </button>
              <button
                type="button"
                onClick={() => setRailTab('meals')}
                className={`py-1.5 rounded-md cursor-pointer ${
                  railTab === 'meals' ? 'bg-white text-stone-900 shadow-xs' : 'text-stone-500'
                }`}
              >
                Meals ({plannedMeals.length} planned)
              </button>
            </div>

            {railTab === 'library' && (
              <>
                <div className="relative">
                  <Search className="w-4 h-4 text-stone-400 absolute left-3 top-2.5" />
                  <input
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder="Search title or tag…"
                    className="w-full pl-9 pr-3 py-2 rounded-lg bg-stone-100 text-xs focus:outline-none focus:ring-2 focus:ring-amber-500"
                  />
                </div>
                <div className="flex gap-1 overflow-x-auto">
                  {(
                    [
                      ['all', 'All'],
                      ['next', 'Cook Next'],
                      ['lab', 'In Lab'],
                      ['untried', 'Untried'],
                    ] as const
                  ).map(([key, label]) => (
                    <button
                      key={key}
                      type="button"
                      onClick={() => setFilter(key)}
                      className={`px-2.5 py-1 rounded-full text-[11px] font-medium whitespace-nowrap cursor-pointer ${
                        filter === key
                          ? 'bg-stone-900 text-white'
                          : 'bg-stone-100 text-stone-600 hover:bg-stone-200'
                      }`}
                    >
                      {label}
                    </button>
                  ))}
                </div>
              </>
            )}
          </div>

          <div className="flex-1 overflow-y-auto pb-20">
            {railTab === 'library' ? (
              <ul className="divide-y divide-stone-100">
                {filteredRecipes.map((r) => {
                  const isSel = r.id === recipe.id;
                  const hasExp = r.versions.some((v) => v.role === 'experiment');
                  return (
                    <li key={r.id}>
                      <button
                        type="button"
                        onClick={() => {
                          selectRecipe(r.id);
                          setScale(1);
                          setCheckedIngs({});
                        }}
                        className={`w-full text-left px-4 py-3 flex items-start gap-3 transition-colors cursor-pointer ${
                          isSel ? 'bg-amber-50/80 border-l-3 border-amber-500' : 'hover:bg-stone-50'
                        }`}
                      >
                        <span className="text-xl mt-0.5">{r.heroEmoji}</span>
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center justify-between gap-1">
                            <p className="text-sm font-semibold text-stone-900 truncate">{r.title}</p>
                            {r.isFavourite && <Heart className="w-3.5 h-3.5 fill-rose-500 text-rose-500 shrink-0" />}
                          </div>
                          <div className="flex flex-wrap items-center gap-1.5 mt-1 text-[11px]">
                            {r.inCookNext && (
                              <span className="px-1.5 py-0.5 rounded bg-amber-100 text-amber-800 font-medium">
                                Cook Next
                              </span>
                            )}
                            {hasExp && (
                              <span className="px-1.5 py-0.5 rounded bg-purple-100 text-purple-800 font-medium">
                                Experiment
                              </span>
                            )}
                            {!r.isTried && (
                              <span className="px-1.5 py-0.5 rounded bg-stone-200 text-stone-700">
                                Untried
                              </span>
                            )}
                          </div>
                        </div>
                      </button>
                    </li>
                  );
                })}
              </ul>
            ) : (
              <div className="p-3 space-y-5">
                <div className="space-y-2">
                  <h3 className="text-[11px] font-semibold uppercase tracking-wider text-stone-400">
                    Upcoming Planned
                  </h3>
                  {plannedMeals.map((m) => {
                    const mr = recipes.find((r) => r.id === m.recipeId);
                    const mv = mr?.versions.find((v) => v.id === m.versionId);
                    if (!mr) return null;
                    return (
                      <div
                        key={m.id}
                        className="p-3 rounded-xl border border-stone-200 bg-stone-50/70 space-y-2"
                      >
                        <div className="flex items-center justify-between text-[11px] text-stone-500">
                          <span className="font-medium text-stone-700">{formatDateLabel(m.date)}</span>
                          <span>{m.cookedBy}</span>
                        </div>
                        <button
                          type="button"
                          onClick={() => selectRecipe(mr.id, mv?.id)}
                          className="text-left block w-full cursor-pointer"
                        >
                          <p className="text-sm font-semibold text-stone-900 hover:text-amber-700">
                            {mr.title}
                          </p>
                          {mv && mv.role !== 'active' && (
                            <p className="text-xs text-purple-700">
                              {mv.role === 'experiment' ? 'Experiment' : 'Variant'}: {mv.name}
                            </p>
                          )}
                        </button>
                        <div className="flex gap-1.5">
                          <button
                            type="button"
                            onClick={() => updateMealStatus(m.id, 'cooked')}
                            className="px-2.5 py-1 rounded-lg bg-emerald-600 text-white text-[11px] font-medium cursor-pointer"
                          >
                            Mark Cooked
                          </button>
                          <button
                            type="button"
                            onClick={() => updateMealStatus(m.id, 'skipped')}
                            className="px-2.5 py-1 rounded-lg border border-stone-200 bg-white text-stone-600 text-[11px] cursor-pointer"
                          >
                            Skip
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>

                <div className="space-y-2">
                  <h3 className="text-[11px] font-semibold uppercase tracking-wider text-stone-400">
                    Recently Cooked
                  </h3>
                  {cookedMeals.map((m) => {
                    const mr = recipes.find((r) => r.id === m.recipeId);
                    if (!mr) return null;
                    return (
                      <button
                        key={m.id}
                        type="button"
                        onClick={() => selectRecipe(mr.id, m.versionId)}
                        className="w-full text-left p-2.5 rounded-lg hover:bg-stone-100 space-y-0.5 cursor-pointer"
                      >
                        <div className="flex items-center justify-between text-[11px] text-stone-400">
                          <span>{formatDateLabel(m.date)}</span>
                          <span>{m.cookedBy}</span>
                        </div>
                        <p className="text-xs font-semibold text-stone-800">{mr.title}</p>
                        {m.notes && <p className="text-xs text-stone-500 line-clamp-2">{m.notes}</p>}
                      </button>
                    );
                  })}
                </div>
              </div>
            )}
          </div>
        </aside>

        {/* Right Detail Canvas */}
        <main className="flex-1 overflow-y-auto p-6 lg:p-8 pb-24">
          <div className="max-w-4xl mx-auto space-y-6">
            {/* Title & Actions */}
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div className="space-y-1.5">
                <div className="flex items-center gap-2 text-xs text-stone-500">
                  <span>{recipe.isTried ? 'Tried' : 'Untried'}</span>
                  <span>·</span>
                  <span>
                    <Clock className="w-3.5 h-3.5 inline mr-0.5 -mt-0.5" />
                    {(version.prepMin ?? 0) + (version.cookMin ?? 0)} min
                  </span>
                  <span>·</span>
                  <span>Serves {formatScaledQty(version.servings, scale)}</span>
                </div>
                <h1 className="text-2xl lg:text-3xl font-bold tracking-tight text-stone-900">
                  {recipe.title}
                </h1>
                {recipe.description && (
                  <p className="text-sm text-stone-600">{recipe.description}</p>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={() => toggleCookNext(recipe.id)}
                  className={`inline-flex items-center gap-1.5 px-3 py-2 rounded-xl text-xs font-semibold border cursor-pointer ${
                    recipe.inCookNext
                      ? 'bg-amber-100 border-amber-300 text-amber-900'
                      : 'bg-white border-stone-200 text-stone-700 hover:bg-stone-100'
                  }`}
                >
                  <Bookmark className="w-3.5 h-3.5" />
                  {recipe.inCookNext ? 'In Cook Next' : 'Cook Next'}
                </button>

                <button
                  type="button"
                  onClick={() => toggleFavourite(recipe.id)}
                  className="p-2 rounded-xl border border-stone-200 bg-white hover:bg-stone-100 cursor-pointer"
                  title="Toggle Favourite"
                >
                  <Heart
                    className={`w-4 h-4 ${
                      recipe.isFavourite ? 'fill-rose-500 text-rose-500' : 'text-stone-400'
                    }`}
                  />
                </button>

                <button
                  type="button"
                  onClick={() => setShowLogPopover((v) => !v)}
                  className="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-stone-200 bg-white text-xs font-semibold text-stone-700 hover:bg-stone-100 cursor-pointer"
                >
                  <Calendar className="w-3.5 h-3.5" />
                  Log Meal
                </button>

                <button
                  type="button"
                  onClick={() => setCookMode(true)}
                  className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-amber-600 text-white text-xs font-semibold hover:bg-amber-700 shadow-xs cursor-pointer"
                >
                  <Maximize2 className="w-3.5 h-3.5" />
                  Cook Mode
                </button>
              </div>
            </div>

            {showLogPopover && (
              <div className="rounded-xl border border-stone-200 bg-white p-4 flex flex-wrap items-center gap-2 shadow-xs">
                <input
                  value={cookNoteInput}
                  onChange={(e) => setCookNoteInput(e.target.value)}
                  placeholder="Optional cook note (e.g. 'needed 5 min longer')…"
                  className="flex-1 min-w-48 rounded-lg border border-stone-200 px-3 py-1.5 text-xs"
                />
                <button
                  type="button"
                  onClick={() => {
                    addMealEntry({
                      date: '2026-11-28',
                      recipeId: recipe.id,
                      versionId: version.id,
                      status: 'cooked',
                      cookedBy: 'Stu',
                      notes: cookNoteInput || undefined,
                    });
                    setCookNoteInput('');
                    setShowLogPopover(false);
                  }}
                  className="px-3 py-1.5 rounded-lg bg-emerald-600 text-white text-xs font-semibold cursor-pointer"
                >
                  Log Cooked Today
                </button>
                <button
                  type="button"
                  onClick={() => {
                    addMealEntry({
                      date: '2026-11-30',
                      recipeId: recipe.id,
                      versionId: version.id,
                      status: 'planned',
                      cookedBy: 'Stu',
                      notes: cookNoteInput || undefined,
                    });
                    setCookNoteInput('');
                    setShowLogPopover(false);
                  }}
                  className="px-3 py-1.5 rounded-lg border border-stone-300 bg-white text-xs font-semibold cursor-pointer"
                >
                  Plan for Mon
                </button>
              </div>
            )}

            {/* Version Pill Strip */}
            <div className="flex flex-wrap items-center gap-2 border-y border-stone-200 py-3">
              {recipe.versions.map((v) => {
                const selected = v.id === version.id;
                const roleLabel =
                  v.role === 'active'
                    ? 'Active'
                    : v.role === 'variant'
                    ? `Variant: ${v.name}`
                    : v.role === 'experiment'
                    ? `Experiment: ${v.name}`
                    : `History: ${v.name}`;
                return (
                  <button
                    key={v.id}
                    type="button"
                    onClick={() => selectVersion(v.id)}
                    className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full text-xs font-medium cursor-pointer transition-colors ${
                      selected
                        ? v.role === 'experiment'
                          ? 'bg-purple-700 text-white'
                          : 'bg-stone-900 text-white'
                        : 'bg-white border border-stone-200 text-stone-700 hover:bg-stone-100'
                    }`}
                  >
                    {v.role === 'experiment' && <FlaskConical className="w-3.5 h-3.5" />}
                    {roleLabel}
                  </button>
                );
              })}

              <button
                type="button"
                onClick={() => setShowNewExp((s) => !s)}
                className="inline-flex items-center gap-1 px-3 py-1.5 rounded-full border border-dashed border-purple-400 text-purple-700 hover:bg-purple-50 text-xs font-semibold cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" />
                Start Experiment
              </button>
            </div>

            {/* New Experiment Inline Form */}
            {showNewExp && (
              <div className="rounded-2xl border border-purple-200 bg-purple-50/70 p-4 space-y-3">
                <p className="text-xs font-semibold text-purple-900">
                  Start Experiment from {version.role === 'active' ? 'Active' : version.name}
                </p>
                <div className="grid sm:grid-cols-2 gap-2">
                  <input
                    value={expName}
                    onChange={(e) => setExpName(e.target.value)}
                    placeholder="Short name (e.g. Air-fryer, Less salt)"
                    className="rounded-lg border border-purple-200 bg-white px-3 py-2 text-xs"
                  />
                  <input
                    value={expWhatChanged}
                    onChange={(e) => setExpWhatChanged(e.target.value)}
                    placeholder="What changed? (e.g. Swap cream for crème fraîche)"
                    className="rounded-lg border border-purple-200 bg-white px-3 py-2 text-xs"
                  />
                </div>
                <div className="flex gap-2">
                  <button
                    type="button"
                    onClick={handleStartExp}
                    className="px-3.5 py-1.5 rounded-lg bg-purple-700 text-white text-xs font-semibold cursor-pointer"
                  >
                    Create Experiment
                  </button>
                  <button
                    type="button"
                    onClick={() => setShowNewExp(false)}
                    className="px-3 py-1.5 text-xs text-stone-600 cursor-pointer"
                  >
                    Cancel
                  </button>
                </div>
              </div>
            )}

            {/* Experiment Banner */}
            {version.role === 'experiment' && (
              <div className="rounded-2xl border border-purple-200 bg-purple-50 p-4 space-y-3">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="space-y-1 flex-1 min-w-56">
                    <div className="flex items-center gap-2 text-xs font-semibold text-purple-800">
                      <FlaskConical className="w-4 h-4" />
                      Active Experiment · {versionMeals.filter((m) => m.status === 'cooked').length} cooks logged
                    </div>
                    <input
                      value={version.whatChanged ?? ''}
                      onChange={(e) =>
                        updateVersion(recipe.id, version.id, { whatChanged: e.target.value })
                      }
                      className="w-full bg-white/80 rounded-lg border border-purple-200 px-2.5 py-1.5 text-sm text-stone-800"
                      placeholder="What changed in this experiment?"
                    />
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    <button
                      type="button"
                      onClick={() => makeVersionActive(recipe.id, version.id)}
                      className="inline-flex items-center gap-1 px-3 py-2 rounded-lg bg-emerald-600 text-white text-xs font-semibold hover:bg-emerald-700 cursor-pointer"
                    >
                      <CheckCircle2 className="w-3.5 h-3.5" />
                      Make Active
                    </button>
                    <button
                      type="button"
                      onClick={() =>
                        keepExperimentAsVariant(recipe.id, version.id, version.name ?? 'Variant')
                      }
                      className="inline-flex items-center gap-1 px-3 py-2 rounded-lg bg-white border border-purple-300 text-purple-900 text-xs font-semibold hover:bg-purple-100 cursor-pointer"
                    >
                      <Sparkles className="w-3.5 h-3.5" />
                      Keep as Variant
                    </button>
                    <button
                      type="button"
                      onClick={() => archiveExperiment(recipe.id, version.id)}
                      className="inline-flex items-center gap-1 px-3 py-2 rounded-lg bg-white border border-stone-300 text-stone-600 text-xs font-medium hover:bg-stone-100 cursor-pointer"
                    >
                      <Archive className="w-3.5 h-3.5" />
                      Archive
                    </button>
                  </div>
                </div>
              </div>
            )}

            {/* Two-Column Ingredients & Steps */}
            <div className="grid grid-cols-1 md:grid-cols-12 gap-6 items-start">
              <section className="md:col-span-5 bg-white rounded-2xl border border-stone-200 p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <h2 className="text-xs font-bold uppercase tracking-wider text-stone-500">
                    Ingredients
                  </h2>
                  <div className="flex items-center rounded-lg bg-stone-100 p-0.5 text-[11px]">
                    {[0.5, 1, 2].map((m) => (
                      <button
                        key={m}
                        type="button"
                        onClick={() => setScale(m)}
                        className={`px-2 py-0.5 rounded font-semibold cursor-pointer ${
                          scale === m ? 'bg-white text-stone-900 shadow-xs' : 'text-stone-500'
                        }`}
                      >
                        {m}×
                      </button>
                    ))}
                  </div>
                </div>

                <ul className="space-y-2.5 text-sm">
                  {version.ingredients.map((ing) => {
                    const checked = !!checkedIngs[ing.id];
                    return (
                      <li key={ing.id}>
                        <button
                          type="button"
                          onClick={() => toggleIng(ing.id)}
                          className={`w-full text-left flex items-baseline justify-between gap-2 cursor-pointer ${
                            checked ? 'line-through text-stone-400' : 'text-stone-800'
                          }`}
                        >
                          <span>
                            <strong className="font-semibold">
                              {formatScaledQty(ing.qty, scale)} {ing.unit}
                            </strong>{' '}
                            {ing.item}
                            {ing.note ? <span className="text-stone-500">, {ing.note}</span> : null}
                          </span>
                          {ing.originalText && (
                            <span className="text-[11px] text-stone-400 shrink-0">
                              {ing.originalText}
                            </span>
                          )}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </section>

              <section className="md:col-span-7 space-y-4">
                <h2 className="text-xs font-bold uppercase tracking-wider text-stone-500">
                  Method
                </h2>
                <ol className="space-y-3">
                  {version.steps.map((st, idx) => (
                    <li
                      key={st.id}
                      className="bg-white rounded-2xl border border-stone-200 p-4 flex gap-3.5 text-[15px] leading-relaxed text-stone-800"
                    >
                      <span className="w-6 h-6 rounded-full bg-stone-100 text-stone-600 font-bold text-xs flex items-center justify-center shrink-0 mt-0.5">
                        {idx + 1}
                      </span>
                      <span>{st.text}</span>
                    </li>
                  ))}
                </ol>

                {version.notes && (
                  <div className="rounded-xl bg-amber-50/70 border border-amber-200/80 p-3.5 text-xs text-stone-700">
                    <strong className="text-stone-900">Notes:</strong> {version.notes}
                  </div>
                )}

                {recipe.sources.length > 0 && (
                  <div className="flex flex-wrap items-center gap-2 text-xs text-stone-400 pt-1">
                    <span>Sources:</span>
                    {recipe.sources.map((s) => (
                      <span key={s.id} className="px-2 py-0.5 rounded bg-stone-100 text-stone-600">
                        {s.label}
                      </span>
                    ))}
                  </div>
                )}
              </section>
            </div>
          </div>
        </main>
      </div>

      {/* Right Slide-Over Quick Import Sheet */}
      {showImportDrawer && (
        <div className="fixed inset-0 z-40 flex justify-end bg-black/30 backdrop-blur-[1px]">
          <div className="w-full max-w-lg bg-white h-full shadow-2xl flex flex-col">
            <div className="px-5 py-4 border-b border-stone-200 flex items-center justify-between">
              <h2 className="font-bold text-stone-900">Quick Import</h2>
              <button
                type="button"
                onClick={() => setShowImportDrawer(false)}
                className="p-1.5 rounded-lg hover:bg-stone-100 cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="flex-1 overflow-y-auto p-5 pb-20">
              <QuickImportFlow onDone={() => setShowImportDrawer(false)} />
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
