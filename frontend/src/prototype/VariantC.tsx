import { useState } from 'react';
import {
  Archive,
  ArrowLeft,
  Bookmark,
  Check,
  CheckCircle2,
  Command,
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
 * Variant C — "Workbench Table"
 * High-density, zero-fluff utility: compact top Planned/Cook Next strip,
 * crisp scannable recipe table (no photo clutter), 3-column Recipe Workbench
 * (Ingredients | Tap-to-focus Steps | Right Lab & Meal Log Inspector),
 * in-place Cook Mode, and ⌘K Quick Import modal.
 */
export function VariantC() {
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

  const [view, setView] = useState<'table' | 'workbench'>('table');
  const [query, setQuery] = useState('');
  const [showRetired, setShowRetired] = useState(false);
  const [importModalOpen, setImportModalOpen] = useState(false);
  const [cookMode, setCookMode] = useState(false);
  const [wakeLock, setWakeLock] = useState(true);
  const [scale, setScale] = useState(1);
  const [checkedIngs, setCheckedIngs] = useState<Record<string, boolean>>({});
  const [focusStep, setFocusStep] = useState<number | null>(0);
  const [expName, setExpName] = useState('');
  const [expWhatChanged, setExpWhatChanged] = useState('');
  const [showForkForm, setShowForkForm] = useState(false);

  const recipe = recipes.find((r) => r.id === selectedRecipeId) ?? recipes[0];
  const version =
    recipe.versions.find((v) => v.id === selectedVersionId) ?? getActiveVersion(recipe);

  const plannedMeals = meals.filter((m) => m.status === 'planned');
  const cookNext = recipes.filter((r) => r.inCookNext && !r.isRetired);
  const recipeMeals = meals.filter((m) => m.recipeId === recipe.id);

  const rows = recipes.filter((r) => {
    if (!showRetired && r.isRetired) return false;
    if (!query.trim()) return true;
    const q = query.toLowerCase();
    return (
      r.title.toLowerCase().includes(q) ||
      r.tags.some((t) => t.toLowerCase().includes(q))
    );
  });

  const openWorkbench = (id: string, versionId?: string) => {
    selectRecipe(id, versionId);
    setScale(1);
    setCheckedIngs({});
    setFocusStep(0);
    setView('workbench');
  };

  return (
    <div className="min-h-screen bg-white text-stone-900 flex flex-col pb-20">
      {/* Compact Command Strip */}
      <header className="h-12 border-b border-stone-200 px-4 flex items-center justify-between gap-3 bg-stone-50/70">
        <div className="flex items-center gap-3 min-w-0">
          {view === 'workbench' ? (
            <button
              type="button"
              onClick={() => {
                setCookMode(false);
                setView('table');
              }}
              className="inline-flex items-center gap-1.5 text-xs font-semibold text-stone-600 hover:text-stone-950 cursor-pointer"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
              All Recipes
            </button>
          ) : (
            <span className="text-sm font-bold tracking-tight">Recipe Lab</span>
          )}
          <span className="text-xs text-stone-400 hidden sm:inline">· Workbench</span>
        </div>

        <div className="flex items-center gap-2">
          {view === 'workbench' && (
            <button
              type="button"
              onClick={() => setCookMode((c) => !c)}
              className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-xs font-semibold cursor-pointer ${
                cookMode
                  ? 'bg-amber-600 text-white'
                  : 'border border-stone-300 bg-white text-stone-800 hover:bg-stone-100'
              }`}
            >
              {cookMode ? <Minimize2 className="w-3.5 h-3.5" /> : <Maximize2 className="w-3.5 h-3.5" />}
              {cookMode ? 'Exit Cook Mode' : 'Cook Mode'}
            </button>
          )}
          <button
            type="button"
            onClick={() => setImportModalOpen(true)}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-stone-900 text-white text-xs font-semibold hover:bg-stone-800 cursor-pointer"
          >
            <Command className="w-3 h-3" />
            Import
          </button>
        </div>
      </header>

      {/* VIEW 1: DENSE TABLE + TOP STRIP */}
      {view === 'table' && (
        <div className="max-w-6xl w-full mx-auto px-4 py-5 space-y-5">
          {/* Compact Top Strip: Planned + Cook Next */}
          <div className="grid md:grid-cols-2 gap-3">
            <div className="rounded-lg border border-stone-200 p-3 space-y-2 bg-stone-50/50">
              <div className="text-[11px] font-bold uppercase tracking-wider text-stone-500">
                Planned Meals ({plannedMeals.length})
              </div>
              <div className="space-y-1.5">
                {plannedMeals.map((m) => {
                  const mr = recipes.find((r) => r.id === m.recipeId);
                  if (!mr) return null;
                  return (
                    <div
                      key={m.id}
                      className="flex items-center justify-between gap-2 text-xs bg-white border border-stone-200 rounded px-2.5 py-1.5"
                    >
                      <button
                        type="button"
                        onClick={() => openWorkbench(mr.id, m.versionId)}
                        className="truncate text-left font-medium text-stone-900 hover:text-amber-700 cursor-pointer"
                      >
                        <span className="text-stone-400 mr-2">{formatDateLabel(m.date)}</span>
                        {mr.title}
                      </button>
                      <button
                        type="button"
                        onClick={() => updateMealStatus(m.id, 'cooked')}
                        className="text-[11px] font-semibold text-emerald-700 hover:underline shrink-0 cursor-pointer"
                      >
                        Cooked ✓
                      </button>
                    </div>
                  );
                })}
              </div>
            </div>

            <div className="rounded-lg border border-stone-200 p-3 space-y-2 bg-stone-50/50">
              <div className="text-[11px] font-bold uppercase tracking-wider text-stone-500">
                Cook Next Shortlist ({cookNext.length})
              </div>
              <div className="flex flex-wrap gap-1.5">
                {cookNext.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => openWorkbench(r.id)}
                    className="px-2.5 py-1.5 rounded bg-white border border-amber-300 text-xs font-medium text-stone-900 hover:bg-amber-50 cursor-pointer"
                  >
                    {r.title}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {/* Filter Bar */}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="relative flex-1 min-w-56 max-w-sm">
              <Search className="w-3.5 h-3.5 text-stone-400 absolute left-3 top-2.5" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Filter by title or tag…"
                className="w-full pl-8 pr-3 py-1.5 rounded-md border border-stone-200 text-xs focus:outline-none focus:ring-2 focus:ring-stone-900"
              />
            </div>
            <label className="inline-flex items-center gap-1.5 text-xs text-stone-600 cursor-pointer">
              <input
                type="checkbox"
                checked={showRetired}
                onChange={(e) => setShowRetired(e.target.checked)}
              />
              Show Retired
            </label>
          </div>

          {/* Crisp Utility Table */}
          <div className="border border-stone-200 rounded-lg overflow-hidden">
            <table className="w-full text-left border-collapse text-xs">
              <thead className="bg-stone-50 border-b border-stone-200 text-[11px] uppercase tracking-wider text-stone-500">
                <tr>
                  <th className="py-2.5 px-3 font-semibold">Recipe</th>
                  <th className="py-2.5 px-3 font-semibold">Status</th>
                  <th className="py-2.5 px-3 font-semibold">Lab</th>
                  <th className="py-2.5 px-3 font-semibold">Time</th>
                  <th className="py-2.5 px-3 font-semibold text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-stone-100">
                {rows.map((r) => {
                  const act = getActiveVersion(r);
                  const expCount = r.versions.filter((v) => v.role === 'experiment').length;
                  const varCount = r.versions.filter((v) => v.role === 'variant').length;
                  return (
                    <tr
                      key={r.id}
                      className={`hover:bg-stone-50 ${r.isRetired ? 'opacity-50' : ''}`}
                    >
                      <td className="py-2.5 px-3">
                        <button
                          type="button"
                          onClick={() => openWorkbench(r.id)}
                          className="font-semibold text-stone-900 hover:text-amber-700 text-left cursor-pointer"
                        >
                          {r.title}
                        </button>
                        <div className="flex gap-1 mt-0.5 text-[10px] text-stone-400">
                          {r.tags.slice(0, 3).map((t) => (
                            <span key={t}>#{t}</span>
                          ))}
                        </div>
                      </td>
                      <td className="py-2.5 px-3 whitespace-nowrap">
                        {r.isRetired ? (
                          <span className="px-1.5 py-0.5 rounded bg-stone-200 text-stone-600">
                            Retired
                          </span>
                        ) : r.isTried ? (
                          <span className="text-stone-600">Tried</span>
                        ) : (
                          <span className="px-1.5 py-0.5 rounded bg-stone-100 text-stone-700 font-medium">
                            Untried
                          </span>
                        )}
                      </td>
                      <td className="py-2.5 px-3 whitespace-nowrap">
                        {expCount > 0 && (
                          <span className="px-1.5 py-0.5 rounded bg-purple-100 text-purple-800 font-semibold mr-1">
                            {expCount} Exp
                          </span>
                        )}
                        {varCount > 0 && (
                          <span className="px-1.5 py-0.5 rounded bg-stone-100 text-stone-700">
                            {varCount} Var
                          </span>
                        )}
                        {expCount === 0 && varCount === 0 && (
                          <span className="text-stone-300">—</span>
                        )}
                      </td>
                      <td className="py-2.5 px-3 text-stone-500 whitespace-nowrap">
                        {(act.prepMin ?? 0) + (act.cookMin ?? 0)}m
                      </td>
                      <td className="py-2.5 px-3 text-right whitespace-nowrap space-x-1">
                        <button
                          type="button"
                          onClick={() => toggleCookNext(r.id)}
                          className={`px-2 py-1 rounded border text-[11px] cursor-pointer ${
                            r.inCookNext
                              ? 'bg-amber-100 border-amber-300 text-amber-900 font-semibold'
                              : 'border-stone-200 text-stone-500 hover:text-stone-900'
                          }`}
                        >
                          <Bookmark className="w-3 h-3 inline -mt-0.5 mr-0.5" />
                          Next
                        </button>
                        <button
                          type="button"
                          onClick={() => toggleFavourite(r.id)}
                          className="p-1 rounded border border-stone-200 cursor-pointer"
                          title="Favourite"
                        >
                          <Heart
                            className={`w-3 h-3 ${
                              r.isFavourite ? 'fill-rose-500 text-rose-500' : 'text-stone-400'
                            }`}
                          />
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* VIEW 2: 3-COLUMN RECIPE WORKBENCH */}
      {view === 'workbench' && (
        <div className="flex-1 grid grid-cols-1 lg:grid-cols-12 min-h-0">
          {/* Column 1: Ingredients */}
          <aside
            className={`${
              cookMode ? 'lg:col-span-4' : 'lg:col-span-3'
            } border-r border-stone-200 p-5 space-y-4 bg-stone-50/40`}
          >
            <div className="flex items-center justify-between">
              <h2 className="text-[11px] font-bold uppercase tracking-wider text-stone-500">
                Ingredients · Serves {formatScaledQty(version.servings, scale)}
              </h2>
              <div className="flex rounded border border-stone-200 bg-white text-[11px]">
                {[0.5, 1, 2].map((m) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setScale(m)}
                    className={`px-1.5 py-0.5 font-semibold cursor-pointer ${
                      scale === m ? 'bg-stone-900 text-white' : 'text-stone-500'
                    }`}
                  >
                    {m}×
                  </button>
                ))}
              </div>
            </div>

            {cookMode && (
              <button
                type="button"
                onClick={() => setWakeLock((w) => !w)}
                className={`w-full py-1.5 px-3 rounded-md text-xs font-medium flex items-center justify-center gap-1.5 cursor-pointer ${
                  wakeLock
                    ? 'bg-emerald-100 text-emerald-800'
                    : 'bg-stone-200 text-stone-600'
                }`}
              >
                <Sun className="w-3.5 h-3.5" />
                {wakeLock ? 'Screen Wake-Lock On' : 'Screen Wake-Lock Off'}
              </button>
            )}

            <ul className="space-y-1.5">
              {version.ingredients.map((ing) => {
                const done = !!checkedIngs[ing.id];
                return (
                  <li key={ing.id}>
                    <button
                      type="button"
                      onClick={() =>
                        setCheckedIngs((prev) => ({ ...prev, [ing.id]: !prev[ing.id] }))
                      }
                      className={`w-full text-left px-2.5 py-2 rounded-md flex items-start gap-2 cursor-pointer ${
                        cookMode ? 'text-base' : 'text-xs'
                      } ${
                        done
                          ? 'line-through text-stone-400 bg-stone-100/70'
                          : 'text-stone-800 hover:bg-stone-100'
                      }`}
                    >
                      <span
                        className={`mt-0.5 w-3.5 h-3.5 rounded border flex items-center justify-center shrink-0 ${
                          done ? 'bg-stone-900 border-stone-900 text-white' : 'border-stone-300'
                        }`}
                      >
                        {done && <Check className="w-2.5 h-2.5" />}
                      </span>
                      <span>
                        <strong className="font-semibold">
                          {formatScaledQty(ing.qty, scale)} {ing.unit}
                        </strong>{' '}
                        {ing.item}
                        {ing.originalText && !cookMode && (
                          <span className="block text-[10px] text-stone-400">
                            {ing.originalText}
                          </span>
                        )}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </aside>

          {/* Column 2: Steps */}
          <main
            className={`${
              cookMode ? 'lg:col-span-8' : 'lg:col-span-5'
            } p-6 space-y-4 border-r border-stone-200`}
          >
            <div>
              <h1 className={`${cookMode ? 'text-2xl' : 'text-xl'} font-bold text-stone-900`}>
                {recipe.title}
              </h1>
              <p className="text-xs text-stone-500 mt-0.5">
                {version.role === 'active'
                  ? 'Active version'
                  : `${version.role.toUpperCase()}: ${version.name}`}
              </p>
            </div>

            <ol className="space-y-2.5">
              {version.steps.map((st, idx) => {
                const focused = focusStep === idx;
                return (
                  <li key={st.id}>
                    <button
                      type="button"
                      onClick={() => setFocusStep(idx)}
                      className={`w-full text-left p-3.5 rounded-lg border transition-colors cursor-pointer flex gap-3 ${
                        focused
                          ? 'border-stone-900 bg-amber-50/50 text-stone-950'
                          : 'border-stone-200 text-stone-600 hover:border-stone-300'
                      }`}
                    >
                      <span className="font-mono text-xs font-bold text-stone-400 mt-0.5">
                        {String(idx + 1).padStart(2, '0')}
                      </span>
                      <span className={cookMode ? 'text-xl leading-relaxed' : 'text-sm leading-relaxed'}>
                        {st.text}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ol>

            {version.notes && (
              <p className="text-xs text-stone-600 bg-stone-50 border border-stone-200 rounded-md p-3">
                <strong>Notes:</strong> {version.notes}
              </p>
            )}
          </main>

          {/* Column 3: Right Lab & Meal Log Inspector (collapses in Cook Mode) */}
          {!cookMode && (
            <aside className="lg:col-span-4 p-5 space-y-6 bg-stone-50/40">
              {/* Versions & Lab */}
              <div className="space-y-2.5">
                <div className="flex items-center justify-between">
                  <h2 className="text-[11px] font-bold uppercase tracking-wider text-stone-500">
                    Versions & Lab
                  </h2>
                  <button
                    type="button"
                    onClick={() => setShowForkForm((s) => !s)}
                    className="inline-flex items-center gap-1 text-xs font-semibold text-purple-700 hover:underline cursor-pointer"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    Experiment
                  </button>
                </div>

                {showForkForm && (
                  <div className="p-3 rounded-lg bg-purple-50 border border-purple-200 space-y-2">
                    <input
                      value={expName}
                      onChange={(e) => setExpName(e.target.value)}
                      placeholder="Experiment label"
                      className="w-full rounded border border-purple-200 bg-white px-2.5 py-1.5 text-xs"
                    />
                    <input
                      value={expWhatChanged}
                      onChange={(e) => setExpWhatChanged(e.target.value)}
                      placeholder="What changed?"
                      className="w-full rounded border border-purple-200 bg-white px-2.5 py-1.5 text-xs"
                    />
                    <button
                      type="button"
                      onClick={() => {
                        startExperiment(recipe.id, version.id, expName, expWhatChanged);
                        setExpName('');
                        setExpWhatChanged('');
                        setShowForkForm(false);
                      }}
                      className="px-3 py-1.5 rounded bg-purple-700 text-white text-xs font-semibold cursor-pointer"
                    >
                      Fork & Open
                    </button>
                  </div>
                )}

                <div className="space-y-1.5">
                  {recipe.versions.map((v) => (
                    <button
                      key={v.id}
                      type="button"
                      onClick={() => selectVersion(v.id)}
                      className={`w-full text-left px-3 py-2 rounded-md border text-xs flex items-center justify-between cursor-pointer ${
                        v.id === version.id
                          ? 'border-stone-900 bg-white font-semibold'
                          : 'border-stone-200 bg-white/60 text-stone-600 hover:bg-white'
                      }`}
                    >
                      <span className="truncate">
                        {v.role === 'active' ? 'Active' : v.name}
                      </span>
                      <span
                        className={`text-[10px] uppercase px-1.5 py-0.5 rounded ${
                          v.role === 'experiment'
                            ? 'bg-purple-100 text-purple-800'
                            : v.role === 'active'
                            ? 'bg-emerald-100 text-emerald-800'
                            : 'bg-stone-100 text-stone-500'
                        }`}
                      >
                        {v.role}
                      </span>
                    </button>
                  ))}
                </div>

                {version.role === 'experiment' && (
                  <div className="p-3 rounded-lg border border-purple-200 bg-purple-50/70 space-y-2.5">
                    <label className="block text-[11px] font-semibold text-purple-900">
                      <FlaskConical className="w-3 h-3 inline mr-1 -mt-0.5" />
                      What changed
                    </label>
                    <textarea
                      rows={2}
                      value={version.whatChanged ?? ''}
                      onChange={(e) =>
                        updateVersion(recipe.id, version.id, { whatChanged: e.target.value })
                      }
                      className="w-full rounded border border-purple-200 bg-white p-2 text-xs"
                    />
                    <div className="flex flex-wrap gap-1.5">
                      <button
                        type="button"
                        onClick={() => makeVersionActive(recipe.id, version.id)}
                        className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded bg-emerald-600 text-white text-[11px] font-semibold cursor-pointer"
                      >
                        <CheckCircle2 className="w-3 h-3" />
                        Make Active
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          keepExperimentAsVariant(recipe.id, version.id, version.name ?? 'Variant')
                        }
                        className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded bg-white border border-purple-300 text-purple-900 text-[11px] font-semibold cursor-pointer"
                      >
                        <Sparkles className="w-3 h-3" />
                        Keep as Variant
                      </button>
                      <button
                        type="button"
                        onClick={() => archiveExperiment(recipe.id, version.id)}
                        className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded bg-white border border-stone-300 text-stone-600 text-[11px] cursor-pointer"
                      >
                        <Archive className="w-3 h-3" />
                        Archive
                      </button>
                    </div>
                  </div>
                )}
              </div>

              {/* Meal Log for this Recipe */}
              <div className="space-y-2.5 pt-4 border-t border-stone-200">
                <div className="flex items-center justify-between">
                  <h2 className="text-[11px] font-bold uppercase tracking-wider text-stone-500">
                    Meal Log ({recipeMeals.length})
                  </h2>
                  <button
                    type="button"
                    onClick={() =>
                      addMealEntry({
                        date: '2026-11-28',
                        recipeId: recipe.id,
                        versionId: version.id,
                        status: 'cooked',
                        cookedBy: 'Stu',
                      })
                    }
                    className="text-xs font-semibold text-emerald-700 hover:underline cursor-pointer"
                  >
                    + Log Cooked
                  </button>
                </div>
                {recipeMeals.length === 0 ? (
                  <p className="text-xs text-stone-400">No cooks logged yet.</p>
                ) : (
                  <ul className="space-y-1.5 text-xs">
                    {recipeMeals.map((m) => (
                      <li
                        key={m.id}
                        className="p-2.5 rounded-md bg-white border border-stone-200 space-y-0.5"
                      >
                        <div className="flex justify-between text-[11px] text-stone-400">
                          <span>{formatDateLabel(m.date)}</span>
                          <span className="capitalize font-medium text-stone-600">{m.status}</span>
                        </div>
                        {m.notes && <p className="text-stone-700">{m.notes}</p>}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </aside>
          )}
        </div>
      )}

      {/* ⌘K Quick Import Modal */}
      {importModalOpen && (
        <div className="fixed inset-0 z-40 bg-black/40 flex items-start justify-center pt-16 px-4">
          <div className="w-full max-w-xl bg-white rounded-2xl shadow-2xl border border-stone-200 overflow-hidden max-h-[80vh] flex flex-col">
            <div className="px-5 py-3.5 border-b border-stone-200 flex items-center justify-between">
              <span className="text-sm font-bold">Quick Import</span>
              <button
                type="button"
                onClick={() => setImportModalOpen(false)}
                className="p-1 rounded hover:bg-stone-100 cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="p-5 overflow-y-auto">
              <QuickImportFlow
                compact
                onDone={() => {
                  setImportModalOpen(false);
                  setView('workbench');
                }}
              />
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
