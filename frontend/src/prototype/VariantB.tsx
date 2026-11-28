import { useState } from 'react';
import {
  Archive,
  ArrowLeft,
  Bookmark,
  Calendar,
  Check,
  CheckCircle2,
  Clock,
  FlaskConical,
  Heart,
  History,
  Mail,
  Play,
  Plus,
  Search,
  Settings,
  Shuffle,
  Sparkles,
  Sun,
  User,
  UserPlus,
  UtensilsCrossed,
} from 'lucide-react';
import { QuickImportFlow } from './QuickImportFlow';
import {
  formatDateLabel,
  formatScaledQty,
  getActiveVersion,
  usePrototypeStore,
} from './store';

/**
 * Variant B — "Countertop Dock"
 * Warm editorial full-screen views with a tablet bottom dock
 * (Meals & Ideas | Library | Lab | Import), visual cards, multi-step focusable Cook Mode,
 * side-by-side Active vs. Experiment comparison in Lab, and instance-level personalisation.
 */
export function VariantB() {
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
    makeVersionActive,
    keepExperimentAsVariant,
    archiveExperiment,
    addMealEntry,
    updateMealStatus,
  } = usePrototypeStore();

  const [tab, setTab] = useState<
    'meals' | 'library' | 'lab' | 'import' | 'detail' | 'settings' | 'profile'
  >('meals');
  const [query, setQuery] = useState('');
  const [cookMode, setCookMode] = useState(false);
  const [focusStepIdx, setFocusStepIdx] = useState(0);
  const [scale, setScale] = useState(1);
  const [wakeLock, setWakeLock] = useState(true);
  const [checkedIngs, setCheckedIngs] = useState<Record<string, boolean>>({});
  const [newExpOpen, setNewExpOpen] = useState(false);
  const [expChange, setExpChange] = useState('');
  const [shuffleOffset, setShuffleOffset] = useState(0);
  const [historyFilter, setHistoryFilter] = useState('');
  const [showHistory, setShowHistory] = useState(false);
  const [appTitle, setAppTitle] = useState("Pete's Recipe Book");
  const [profileName, setProfileName] = useState('Stu');
  const [profileUnits, setProfileUnits] = useState<'metric' | 'imperial'>('metric');
  const [members, setMembers] = useState([
    { id: 'm1', name: 'Stu', email: 'stu@household.local', status: 'Active' as const },
    { id: 'm2', name: 'Pete', email: 'pete@household.local', status: 'Active' as const },
  ]);
  const [inviteEmail, setInviteEmail] = useState('');

  const memberTwoName = members[1]?.name ?? 'Pete';
  const displayMember = (who: 'Stu' | 'Partner') => (who === 'Partner' ? memberTwoName : profileName);

  const recipe = recipes.find((r) => r.id === selectedRecipeId) ?? recipes[0];
  const version =
    recipe.versions.find((v) => v.id === selectedVersionId) ?? getActiveVersion(recipe);

  const cookNextRecipes = recipes.filter((r) => r.inCookNext && !r.isRetired);
  const plannedMeals = meals.filter((m) => m.status === 'planned');
  const cookedMeals = meals.filter((m) => m.status === 'cooked');
  const activePool = recipes.filter((r) => !r.isRetired);
  const randomIdeas = [0, 1, 2]
    .map((i) => activePool[(shuffleOffset + i * 2) % activePool.length])
    .filter(Boolean);
  const openExperiments = recipes.flatMap((r) =>
    r.versions
      .filter((v) => v.role === 'experiment')
      .map((exp) => ({ recipe: r, exp, active: getActiveVersion(r) }))
  );

  const deriveExperimentTitle = (note: string) => {
    const clean = note.trim().replace(/[.?!]+$/, '');
    if (!clean) return 'Quick test';
    const words = clean.split(/\s+/).slice(0, 5).join(' ');
    return words.charAt(0).toUpperCase() + words.slice(1);
  };

  const openRecipe = (recipeId: string, versionId?: string) => {
    selectRecipe(recipeId, versionId);
    setFocusStepIdx(0);
    setScale(1);
    setCheckedIngs({});
    setTab('detail');
  };

  // Multi-step readable Cook Mode (all steps visible, tap to highlight active step)
  if (cookMode) {
    return (
      <div className="min-h-screen bg-[#FAF7F2] text-stone-900 flex flex-col pb-16">
        <header className="px-6 py-4 flex items-center justify-between border-b border-stone-200 bg-white sticky top-0 z-20">
          <button
            type="button"
            onClick={() => setCookMode(false)}
            className="inline-flex items-center gap-1.5 text-sm font-semibold text-stone-700 cursor-pointer"
          >
            <ArrowLeft className="w-4 h-4" />
            Back to recipe
          </button>
          <span className="text-sm font-bold text-stone-900 truncate max-w-xs sm:max-w-md">
            {recipe.title}
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setWakeLock((w) => !w)}
              className={`inline-flex items-center gap-1 px-3 py-1.5 rounded-full text-xs font-semibold cursor-pointer ${
                wakeLock ? 'bg-emerald-100 text-emerald-800' : 'bg-stone-100 text-stone-500'
              }`}
            >
              <Sun className="w-3.5 h-3.5" />
              {wakeLock ? 'Awake' : 'Sleep OK'}
            </button>
            <div className="flex rounded-full bg-stone-100 p-0.5 text-xs">
              {[0.5, 1, 2].map((m) => (
                <button
                  key={m}
                  type="button"
                  onClick={() => setScale(m)}
                  className={`px-2.5 py-1 rounded-full font-semibold cursor-pointer ${
                    scale === m ? 'bg-stone-900 text-white' : 'text-stone-500'
                  }`}
                >
                  {m}×
                </button>
              ))}
            </div>
          </div>
        </header>

        <div className="flex-1 grid grid-cols-1 md:grid-cols-12 max-w-6xl w-full mx-auto">
          {/* Pinned Ingredients Sidebar */}
          <aside className="md:col-span-4 border-r border-stone-200 bg-white/80 p-6 space-y-3">
            <div className="flex items-center justify-between">
              <h2 className="text-xs font-bold uppercase tracking-wider text-stone-400">
                Ingredients ({formatScaledQty(version.servings, scale)} servings)
              </h2>
              <button
                type="button"
                onClick={() => setCheckedIngs({})}
                className="text-xs text-stone-400 hover:text-stone-700 cursor-pointer"
              >
                Reset
              </button>
            </div>
            <ul className="space-y-2">
              {version.ingredients.map((ing) => {
                const done = !!checkedIngs[ing.id];
                return (
                  <li key={ing.id}>
                    <button
                      type="button"
                      onClick={() =>
                        setCheckedIngs((prev) => ({ ...prev, [ing.id]: !prev[ing.id] }))
                      }
                      className={`w-full text-left py-2.5 px-3 rounded-xl text-base flex items-center gap-2.5 cursor-pointer ${
                        done ? 'bg-stone-100 text-stone-400 line-through' : 'hover:bg-amber-50'
                      }`}
                    >
                      <span
                        className={`w-4 h-4 rounded-full border flex items-center justify-center shrink-0 ${
                          done ? 'bg-amber-600 border-amber-600 text-white' : 'border-stone-300'
                        }`}
                      >
                        {done && <Check className="w-3 h-3" />}
                      </span>
                      <span>
                        <strong>
                          {formatScaledQty(ing.qty, scale)} {ing.unit}
                        </strong>{' '}
                        {ing.item}
                        {ing.note ? <span className="text-stone-500">, {ing.note}</span> : null}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </aside>

          {/* All Steps Readable & Focusable */}
          <main className="md:col-span-8 p-6 sm:p-8 flex flex-col justify-between gap-6">
            <div className="space-y-3">
              <p className="text-xs font-bold uppercase tracking-widest text-amber-700">
                Steps · tap any step to highlight
              </p>
              <ol className="space-y-3">
                {version.steps.map((st, idx) => {
                  const focused = idx === focusStepIdx;
                  const done = idx < focusStepIdx;
                  return (
                    <li key={st.id}>
                      <button
                        type="button"
                        onClick={() => setFocusStepIdx(idx)}
                        className={`w-full text-left p-5 rounded-2xl border transition-all cursor-pointer flex gap-4 ${
                          focused
                            ? 'bg-white border-amber-500 ring-2 ring-amber-200 shadow-xs text-stone-950'
                            : done
                            ? 'bg-white/50 border-stone-200/70 text-stone-400'
                            : 'bg-white/80 border-stone-200 text-stone-700 hover:border-stone-300'
                        }`}
                      >
                        <span
                          className={`w-8 h-8 rounded-full flex items-center justify-center font-bold text-sm shrink-0 ${
                            focused
                              ? 'bg-amber-600 text-white'
                              : done
                              ? 'bg-emerald-100 text-emerald-700'
                              : 'bg-stone-100 text-stone-500'
                          }`}
                        >
                          {done ? <Check className="w-4 h-4" /> : idx + 1}
                        </span>
                        <span className="text-xl leading-relaxed font-medium">{st.text}</span>
                      </button>
                    </li>
                  );
                })}
              </ol>
            </div>

            <div className="flex justify-end pt-2">
              <button
                type="button"
                onClick={() => {
                  addMealEntry({
                    date: '2026-11-28',
                    recipeId: recipe.id,
                    versionId: version.id,
                    status: 'cooked',
                    cookedBy: 'Stu',
                  });
                  setCookMode(false);
                }}
                className="px-6 py-4 rounded-2xl bg-emerald-600 text-white font-semibold text-base flex items-center gap-2 hover:bg-emerald-700 cursor-pointer"
              >
                <CheckCircle2 className="w-5 h-5" />
                Finish & Log Cooked
              </button>
            </div>
          </main>
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-[#FAF8F5] text-stone-900 pb-36">
      <div className="max-w-5xl mx-auto px-6 py-8 space-y-8">
        {/* Quiet Top Header */}
        <header className="flex items-center justify-between">
          <span className="text-xs font-semibold uppercase tracking-widest text-amber-800/80">
            {appTitle}
          </span>
          <div className="flex items-center gap-1">
            {tab === 'meals' && (
              <button
                type="button"
                onClick={() => setShowHistory((s) => !s)}
                className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full text-xs font-medium cursor-pointer transition-colors ${
                  showHistory
                    ? 'bg-stone-900 text-white'
                    : 'text-stone-500 hover:text-stone-900 hover:bg-stone-200/50'
                }`}
              >
                <History className="w-3.5 h-3.5" />
                History
              </button>
            )}
            <button
              type="button"
              onClick={() => setTab(tab === 'settings' ? 'meals' : 'settings')}
              className={`p-2 rounded-full transition-colors cursor-pointer ${
                tab === 'settings'
                  ? 'bg-stone-900 text-white'
                  : 'text-stone-400 hover:text-stone-800 hover:bg-stone-200/50'
              }`}
              title="Settings"
            >
              <Settings className="w-4 h-4" />
            </button>
            <button
              type="button"
              onClick={() => setTab(tab === 'profile' ? 'meals' : 'profile')}
              className={`w-8 h-8 rounded-full text-xs font-semibold flex items-center justify-center transition-colors cursor-pointer ${
                tab === 'profile'
                  ? 'bg-amber-600 text-white'
                  : 'bg-amber-100 text-amber-900 hover:bg-amber-200'
              }`}
              title="Profile"
            >
              {profileName.slice(0, 1).toUpperCase()}
            </button>
          </div>
        </header>

        {/* TAB 1: MEALS & IDEAS */}
        {tab === 'meals' && (
          <div className="space-y-10">
            {showHistory && (
              <section className="rounded-3xl bg-white p-6 shadow-xs space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="text-sm font-semibold text-stone-800">
                    When did we last have…?
                  </h2>
                  <input
                    value={historyFilter}
                    onChange={(e) => setHistoryFilter(e.target.value)}
                    placeholder="Filter by dish or cook…"
                    className="rounded-full bg-stone-100 px-3.5 py-1.5 text-xs w-60 focus:outline-none focus:ring-2 focus:ring-amber-400"
                  />
                </div>
                <div className="divide-y divide-stone-100">
                  {cookedMeals
                    .filter((m) => {
                      const mr = recipes.find((r) => r.id === m.recipeId);
                      if (!historyFilter.trim()) return true;
                      const q = historyFilter.toLowerCase();
                      return (
                        mr?.title.toLowerCase().includes(q) ||
                        displayMember(m.cookedBy).toLowerCase().includes(q) ||
                        (m.notes ?? '').toLowerCase().includes(q)
                      );
                    })
                    .map((m) => {
                      const mr = recipes.find((r) => r.id === m.recipeId);
                      if (!mr) return null;
                      return (
                        <button
                          key={m.id}
                          type="button"
                          onClick={() => openRecipe(mr.id, m.versionId)}
                          className="w-full text-left py-2.5 flex items-baseline justify-between gap-3 hover:text-amber-700 cursor-pointer"
                        >
                          <div className="truncate">
                            <span className="text-sm font-medium text-stone-900">{mr.title}</span>
                            {m.notes && (
                              <span className="ml-2 text-xs text-stone-400">{m.notes}</span>
                            )}
                          </div>
                          <span className="text-xs text-stone-400 shrink-0">
                            {formatDateLabel(m.date)} · {displayMember(m.cookedBy)}
                          </span>
                        </button>
                      );
                    })}
                </div>
              </section>
            )}

            {/* Upcoming Planned */}
            <section className="space-y-4">
              <h1 className="text-2xl font-semibold tracking-tight text-stone-900">
                Upcoming Planned
              </h1>
              <div className="grid sm:grid-cols-2 lg:grid-cols-3 gap-4">
                {plannedMeals.map((m) => {
                  const mr = recipes.find((r) => r.id === m.recipeId);
                  const mv = mr?.versions.find((v) => v.id === m.versionId);
                  if (!mr) return null;
                  return (
                    <div
                      key={m.id}
                      className="rounded-3xl bg-white shadow-xs overflow-hidden flex flex-col justify-between"
                    >
                      <button
                        type="button"
                        onClick={() => openRecipe(mr.id, mv?.id)}
                        className={`h-24 bg-gradient-to-br ${mr.heroGradient} flex items-center justify-center text-4xl relative cursor-pointer`}
                      >
                        {mr.heroEmoji}
                        <span className="absolute top-3 left-3 px-2.5 py-0.5 rounded-full bg-white/90 text-[11px] font-medium text-stone-700">
                          {formatDateLabel(m.date)}
                        </span>
                      </button>
                      <div className="p-5 flex-1 flex flex-col justify-between gap-4">
                        <button
                          type="button"
                          onClick={() => openRecipe(mr.id, mv?.id)}
                          className="text-left block cursor-pointer"
                        >
                          <p className="text-base font-semibold text-stone-900 leading-snug hover:text-amber-800">
                            {mr.title}
                          </p>
                          {mv && mv.role !== 'active' && (
                            <p className="text-xs text-purple-700/80 mt-0.5">{mv.name}</p>
                          )}
                        </button>
                        <div className="flex items-center justify-between pt-1">
                          <button
                            type="button"
                            onClick={() => {
                              openRecipe(mr.id, mv?.id);
                              setCookMode(true);
                            }}
                            className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-full bg-stone-900 text-white text-xs font-medium cursor-pointer"
                          >
                            <Play className="w-3 h-3" />
                            Cook
                          </button>
                          <button
                            type="button"
                            onClick={() => updateMealStatus(m.id, 'cooked')}
                            className="text-xs text-stone-400 hover:text-emerald-700 font-medium cursor-pointer"
                          >
                            Mark cooked
                          </button>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>

            {/* Cook Next & Ideas */}
            <div className="grid md:grid-cols-2 gap-8">
              <section className="space-y-3">
                <h2 className="text-sm font-semibold text-stone-500">Cook Next</h2>
                <div className="rounded-3xl bg-white shadow-xs divide-y divide-stone-100">
                  {cookNextRecipes.map((r) => (
                    <button
                      key={r.id}
                      type="button"
                      onClick={() => openRecipe(r.id)}
                      className="w-full text-left px-4 py-3.5 hover:bg-stone-50/70 first:rounded-t-3xl last:rounded-b-3xl transition-colors cursor-pointer flex items-center justify-between gap-3"
                    >
                      <div className="flex items-center gap-3 min-w-0">
                        <div
                          className={`w-10 h-10 rounded-2xl bg-gradient-to-br ${r.heroGradient} flex items-center justify-center text-lg shrink-0`}
                        >
                          {r.heroEmoji}
                        </div>
                        <span className="text-sm font-medium text-stone-900 truncate">
                          {r.title}
                        </span>
                      </div>
                      <span className="text-xs text-stone-400 shrink-0">
                        {(getActiveVersion(r).prepMin ?? 0) + (getActiveVersion(r).cookMin ?? 0)}m
                      </span>
                    </button>
                  ))}
                </div>
              </section>

              <section className="space-y-3">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold text-stone-500">Ideas</h2>
                  <button
                    type="button"
                    onClick={() => setShuffleOffset((n) => n + 1)}
                    className="inline-flex items-center gap-1 text-xs font-medium text-amber-800 hover:text-amber-950 cursor-pointer"
                  >
                    <Shuffle className="w-3.5 h-3.5" />
                    Shuffle
                  </button>
                </div>
                <div className="rounded-3xl bg-white shadow-xs divide-y divide-stone-100">
                  {randomIdeas.map((r) => (
                    <div
                      key={r.id}
                      className="px-4 py-3.5 flex items-center justify-between gap-3"
                    >
                      <button
                        type="button"
                        onClick={() => openRecipe(r.id)}
                        className="text-left flex items-center gap-3 min-w-0 cursor-pointer"
                      >
                        <div
                          className={`w-10 h-10 rounded-2xl bg-gradient-to-br ${r.heroGradient} flex items-center justify-center text-lg shrink-0`}
                        >
                          {r.heroEmoji}
                        </div>
                        <span className="text-sm font-medium text-stone-900 hover:text-amber-800 truncate">
                          {r.title}
                        </span>
                      </button>
                      <button
                        type="button"
                        onClick={() => toggleCookNext(r.id)}
                        className={`text-xs font-medium shrink-0 cursor-pointer ${
                          r.inCookNext
                            ? 'text-amber-700'
                            : 'text-stone-400 hover:text-stone-800'
                        }`}
                      >
                        {r.inCookNext ? 'Pinned' : '+ Next'}
                      </button>
                    </div>
                  ))}
                </div>
              </section>
            </div>
          </div>
        )}

        {/* TAB 2: LIBRARY CARDS */}
        {tab === 'library' && (
          <div className="space-y-6">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <h1 className="text-2xl font-semibold tracking-tight">Library</h1>
              <div className="relative w-full sm:w-64">
                <Search className="w-4 h-4 text-stone-400 absolute left-3.5 top-2.5" />
                <input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="Search…"
                  className="w-full pl-10 pr-4 py-2 rounded-full bg-white shadow-xs text-sm focus:outline-none focus:ring-2 focus:ring-amber-400"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-5">
              {recipes
                .filter((r) => !r.isRetired)
                .filter((r) =>
                  query.trim()
                    ? r.title.toLowerCase().includes(query.toLowerCase()) ||
                      r.tags.some((t) => t.toLowerCase().includes(query.toLowerCase()))
                    : true
                )
                .map((r) => {
                  const hasExp = r.versions.some((v) => v.role === 'experiment');
                  const act = getActiveVersion(r);
                  return (
                    <button
                      key={r.id}
                      type="button"
                      onClick={() => openRecipe(r.id)}
                      className="text-left rounded-3xl bg-white overflow-hidden shadow-xs hover:shadow-md transition-shadow cursor-pointer flex flex-col"
                    >
                      {r.hasHeroPhoto && (
                        <div
                          className={`h-32 bg-gradient-to-br ${r.heroGradient} flex items-center justify-center text-4xl relative`}
                        >
                          {r.heroEmoji}
                          {r.isFavourite && (
                            <Heart className="w-4 h-4 fill-rose-500 text-rose-500 absolute top-3.5 right-3.5" />
                          )}
                        </div>
                      )}
                      <div className="p-5 space-y-2 flex-1 flex flex-col justify-between">
                        <h3 className="font-semibold text-stone-900 leading-snug">{r.title}</h3>
                        <div className="flex items-center justify-between pt-2 text-xs text-stone-400">
                          <span>{(act.prepMin ?? 0) + (act.cookMin ?? 0)} min</span>
                          {hasExp ? (
                            <span className="text-purple-700 font-medium">In Lab</span>
                          ) : r.inCookNext ? (
                            <span className="text-amber-700 font-medium">Cook Next</span>
                          ) : !r.isTried ? (
                            <span>Untried</span>
                          ) : null}
                        </div>
                      </div>
                    </button>
                  );
                })}
            </div>
          </div>
        )}

        {/* TAB 3: DEDICATED LAB (SIDE-BY-SIDE COMPARE) */}
        {tab === 'lab' && (
          <div className="space-y-6">
            <div>
              <p className="text-xs font-semibold uppercase tracking-widest text-purple-700">
                Cooking Lab
              </p>
              <h1 className="text-3xl font-bold tracking-tight">
                Open Experiments ({openExperiments.length})
              </h1>
            </div>

            {openExperiments.length === 0 ? (
              <div className="p-10 rounded-3xl bg-white border border-stone-200 text-center text-sm text-stone-500">
                No active experiments right now. Open any recipe to start one.
              </div>
            ) : (
              <div className="space-y-6">
                {openExperiments.map(({ recipe: r, exp, active }) => (
                  <div
                    key={exp.id}
                    className="rounded-3xl bg-white border border-purple-200 overflow-hidden shadow-xs"
                  >
                    <div className="px-5 py-4 bg-purple-50/70 border-b border-purple-100 flex flex-wrap items-center justify-between gap-3">
                      <div>
                        <button
                          type="button"
                          onClick={() => openRecipe(r.id, exp.id)}
                          className="text-lg font-semibold text-stone-900 hover:text-purple-800 cursor-pointer"
                        >
                          {r.title}: <span className="text-purple-700">{exp.name}</span>
                        </button>
                        <p className="text-xs text-stone-600 mt-0.5">{exp.whatChanged}</p>
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        <button
                          type="button"
                          onClick={() => makeVersionActive(r.id, exp.id)}
                          className="inline-flex items-center gap-1 px-3 py-1.5 rounded-full bg-emerald-600 text-white text-xs font-medium cursor-pointer"
                        >
                          <CheckCircle2 className="w-3.5 h-3.5" />
                          Make Active
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            keepExperimentAsVariant(r.id, exp.id, exp.name ?? 'Variant')
                          }
                          className="inline-flex items-center gap-1 px-3 py-1.5 rounded-full bg-white border border-purple-300 text-purple-900 text-xs font-medium cursor-pointer"
                        >
                          <Sparkles className="w-3.5 h-3.5" />
                          Keep as Variant
                        </button>
                        <button
                          type="button"
                          onClick={() => archiveExperiment(r.id, exp.id)}
                          className="inline-flex items-center gap-1 px-3 py-1.5 rounded-full bg-white border border-stone-300 text-stone-600 text-xs cursor-pointer"
                        >
                          <Archive className="w-3.5 h-3.5" />
                          Archive
                        </button>
                      </div>
                    </div>

                    {/* Side-by-side Active vs Experiment (Time, Ingredients, Method) */}
                    <div className="grid sm:grid-cols-2 divide-y sm:divide-y-0 sm:divide-x divide-stone-100 text-xs">
                      <div className="p-5 space-y-4">
                        <div className="flex items-center justify-between">
                          <p className="font-semibold uppercase tracking-wider text-stone-400">
                            Active
                          </p>
                          <span className="text-stone-500">
                            Prep {active.prepMin ?? 0} min, cook {active.cookMin ?? 0} min
                          </span>
                        </div>
                        <div className="space-y-1.5">
                          <p className="font-medium text-stone-400">Ingredients</p>
                          <ul className="space-y-1 text-stone-600">
                            {active.ingredients.map((i) => (
                              <li key={i.id}>
                                {i.qty} {i.unit} {i.item}
                              </li>
                            ))}
                          </ul>
                        </div>
                        <div className="space-y-1.5">
                          <p className="font-medium text-stone-400">Method</p>
                          <ol className="space-y-1.5 text-stone-600 list-decimal pl-4">
                            {active.steps.map((s) => (
                              <li key={s.id}>{s.text}</li>
                            ))}
                          </ol>
                        </div>
                      </div>

                      <div className="p-5 space-y-4 bg-purple-50/20">
                        <div className="flex items-center justify-between gap-2">
                          <p className="font-semibold uppercase tracking-wider text-purple-700">
                            Experiment
                          </p>
                          <span
                            className={
                              active.cookMin !== exp.cookMin || active.prepMin !== exp.prepMin
                                ? 'font-semibold text-purple-900 bg-purple-100/80 px-2 py-0.5 rounded-full'
                                : 'text-stone-500'
                            }
                          >
                            Prep {exp.prepMin ?? 0} min, cook {exp.cookMin ?? 0} min
                          </span>
                        </div>
                        <div className="space-y-1.5">
                          <p className="font-medium text-purple-700/80">Ingredients</p>
                          <ul className="space-y-1 text-stone-900">
                            {exp.ingredients.map((i) => {
                              const unchanged = active.ingredients.some(
                                (a) => a.item === i.item && a.qty === i.qty
                              );
                              return (
                                <li
                                  key={i.id}
                                  className={
                                    unchanged
                                      ? ''
                                      : 'font-semibold text-purple-900 bg-purple-100/70 px-1.5 py-0.5 rounded -mx-1.5'
                                  }
                                >
                                  {i.qty} {i.unit} {i.item}
                                </li>
                              );
                            })}
                          </ul>
                        </div>
                        <div className="space-y-1.5">
                          <p className="font-medium text-purple-700/80">Method</p>
                          <ol className="space-y-1.5 text-stone-900 list-decimal pl-4">
                            {exp.steps.map((s, idx) => {
                              const unchanged = active.steps[idx]?.text === s.text;
                              return (
                                <li
                                  key={s.id}
                                  className={
                                    unchanged
                                      ? ''
                                      : 'font-medium text-purple-900 bg-purple-100/60 px-1.5 py-0.5 rounded -mx-1.5'
                                  }
                                >
                                  {s.text}
                                </li>
                              );
                            })}
                          </ol>
                        </div>
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}

        {/* TAB 4: FULL-PAGE IMPORT STUDIO */}
        {tab === 'import' && (
          <div className="max-w-2xl mx-auto space-y-4">
            <div>
              <p className="text-xs font-semibold uppercase tracking-widest text-amber-700">
                Quick Import
              </p>
              <h1 className="text-3xl font-bold tracking-tight">Drop a link or paste text</h1>
            </div>
            <div className="rounded-3xl bg-white border border-stone-200 p-6 shadow-xs">
              <QuickImportFlow onDone={() => setTab('detail')} />
            </div>
          </div>
        )}

        {/* TAB 5: EDITORIAL RECIPE DETAIL */}
        {tab === 'detail' && (
          <div className="max-w-3xl mx-auto space-y-6">
            <button
              type="button"
              onClick={() => setTab('library')}
              className="inline-flex items-center gap-1.5 text-xs font-semibold text-stone-500 hover:text-stone-900 cursor-pointer"
            >
              <ArrowLeft className="w-4 h-4" />
              Back to Library
            </button>

            <div className="rounded-3xl bg-white border border-stone-200 overflow-hidden shadow-xs">
              {recipe.hasHeroPhoto && (
                <div
                  className={`h-44 bg-gradient-to-br ${recipe.heroGradient} flex items-center justify-center text-6xl`}
                >
                  {recipe.heroEmoji}
                </div>
              )}

              <div className="p-6 sm:p-8 space-y-6">
                <div className="space-y-2">
                  <div className="flex flex-wrap items-center gap-2 text-xs text-stone-500">
                    <span className="font-semibold text-amber-800">
                      {recipe.isTried ? 'Tried' : 'Untried'}
                    </span>
                    <span>·</span>
                    <span>
                      <Clock className="w-3.5 h-3.5 inline mr-0.5 -mt-0.5" />
                      {(version.prepMin ?? 0) + (version.cookMin ?? 0)} min
                    </span>
                    <span>·</span>
                    <span>Serves {formatScaledQty(version.servings, scale)}</span>
                  </div>
                  <h1 className="text-3xl font-bold tracking-tight text-stone-900">
                    {recipe.title}
                  </h1>
                  {recipe.description && (
                    <p className="text-sm text-stone-600">{recipe.description}</p>
                  )}
                </div>

                {/* Version switcher */}
                <div className="flex flex-wrap gap-2">
                  {recipe.versions.map((v) => (
                    <button
                      key={v.id}
                      type="button"
                      onClick={() => selectVersion(v.id)}
                      className={`px-3 py-1.5 rounded-full text-xs font-semibold cursor-pointer ${
                        v.id === version.id
                          ? 'bg-stone-900 text-white'
                          : 'bg-stone-100 text-stone-700 hover:bg-stone-200'
                      }`}
                    >
                      {v.role === 'active' ? 'Active' : `${v.role}: ${v.name}`}
                    </button>
                  ))}
                  <button
                    type="button"
                    onClick={() => setNewExpOpen((o) => !o)}
                    className="px-3 py-1.5 rounded-full border border-dashed border-purple-400 text-purple-700 text-xs font-semibold cursor-pointer"
                  >
                    + Experiment
                  </button>
                </div>

                {newExpOpen && (
                  <div className="p-4 rounded-2xl bg-purple-50/70 border border-purple-200 space-y-2.5">
                    <textarea
                      rows={2}
                      value={expChange}
                      onChange={(e) => setExpChange(e.target.value)}
                      placeholder="What do you want to try? The assistant will generate a short title."
                      className="w-full rounded-xl border border-purple-200 bg-white px-3 py-2 text-xs focus:outline-none focus:ring-2 focus:ring-purple-400"
                    />
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[11px] text-purple-700/80">
                        {expChange.trim()
                          ? `Suggested title: ${deriveExperimentTitle(expChange)}`
                          : 'Title is generated automatically'}
                      </span>
                      <button
                        type="button"
                        onClick={() => {
                          const title = deriveExperimentTitle(expChange);
                          startExperiment(recipe.id, version.id, title, expChange);
                          setExpChange('');
                          setNewExpOpen(false);
                        }}
                        className="px-4 py-1.5 rounded-full bg-purple-700 text-white text-xs font-medium cursor-pointer"
                      >
                        Start Experiment
                      </button>
                    </div>
                  </div>
                )}

                {/* Action strip */}
                <div className="flex flex-wrap gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setFocusStepIdx(0);
                      setCookMode(true);
                    }}
                    className="inline-flex items-center gap-1.5 px-5 py-2.5 rounded-full bg-amber-600 text-white text-xs font-semibold hover:bg-amber-700 cursor-pointer"
                  >
                    <Play className="w-3.5 h-3.5" />
                    Cook Mode
                  </button>
                  <button
                    type="button"
                    onClick={() => toggleCookNext(recipe.id)}
                    className={`inline-flex items-center gap-1.5 px-4 py-2.5 rounded-full text-xs font-semibold border cursor-pointer ${
                      recipe.inCookNext
                        ? 'bg-amber-100 border-amber-300 text-amber-900'
                        : 'border-stone-200 text-stone-700'
                    }`}
                  >
                    <Bookmark className="w-3.5 h-3.5" />
                    {recipe.inCookNext ? 'In Cook Next' : 'Cook Next'}
                  </button>
                  <button
                    type="button"
                    onClick={() => toggleFavourite(recipe.id)}
                    className="p-2.5 rounded-full border border-stone-200 cursor-pointer"
                  >
                    <Heart
                      className={`w-4 h-4 ${
                        recipe.isFavourite ? 'fill-rose-500 text-rose-500' : 'text-stone-400'
                      }`}
                    />
                  </button>
                </div>

                {/* Ingredients & Steps */}
                <div className="grid sm:grid-cols-12 gap-6 pt-2 border-t border-stone-100">
                  <div className="sm:col-span-5 space-y-3">
                    <h2 className="text-xs font-bold uppercase tracking-wider text-stone-400">
                      Ingredients
                    </h2>
                    <ul className="space-y-2 text-sm">
                      {version.ingredients.map((i) => (
                        <li key={i.id}>
                          <strong>
                            {formatScaledQty(i.qty, scale)} {i.unit}
                          </strong>{' '}
                          {i.item}
                          {i.note ? <span className="text-stone-500">, {i.note}</span> : null}
                        </li>
                      ))}
                    </ul>
                  </div>
                  <div className="sm:col-span-7 space-y-3">
                    <h2 className="text-xs font-bold uppercase tracking-wider text-stone-400">
                      Steps
                    </h2>
                    <ol className="space-y-3 text-sm leading-relaxed list-decimal pl-4">
                      {version.steps.map((s) => (
                        <li key={s.id}>{s.text}</li>
                      ))}
                    </ol>
                  </div>
                </div>
              </div>
            </div>
          </div>
        )}
        {/* TAB 6: SETTINGS PAGE (INSTANCE PERSONALISATION, HOUSEHOLD & INVITES, ACCOUNT) */}
        {tab === 'settings' && (
          <div className="max-w-2xl mx-auto space-y-8">
            <div className="flex items-center justify-between">
              <div>
                <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
                <p className="text-xs text-stone-500 mt-0.5">
                  Instance configuration & household access
                </p>
              </div>
              <button
                type="button"
                onClick={() => setTab('profile')}
                className="inline-flex items-center gap-1.5 text-xs font-medium text-amber-800 hover:text-amber-950 cursor-pointer"
              >
                <User className="w-3.5 h-3.5" />
                My Profile
              </button>
            </div>

            {/* Personalisation */}
            <section className="rounded-3xl bg-white p-6 shadow-xs space-y-4">
              <h2 className="text-sm font-semibold text-stone-800">Personalisation</h2>
              <label className="block space-y-1.5">
                <span className="text-xs text-stone-500">Cookbook title</span>
                <input
                  value={appTitle}
                  onChange={(e) => setAppTitle(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3.5 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-amber-400"
                />
              </label>
              <p className="text-xs text-stone-400">
                Stored in instance config. Keeps the Recipe Lab codebase generic while naming your
                own copy.
              </p>
            </section>

            {/* Household & Invites (no RBAC) */}
            <section className="rounded-3xl bg-white p-6 shadow-xs space-y-4">
              <div>
                <h2 className="text-sm font-semibold text-stone-800">Household & Invites</h2>
                <p className="text-xs text-stone-400 mt-0.5">
                  Everyone in the household has full shared access. No roles or permissions.
                </p>
              </div>
              <div className="divide-y divide-stone-100">
                {members.map((m) => (
                  <div key={m.id} className="py-3 flex items-center justify-between gap-3">
                    <div>
                      <p className="text-sm font-medium text-stone-900">{m.name}</p>
                      <p className="text-xs text-stone-400">{m.email}</p>
                    </div>
                    <span className="text-xs text-stone-400">{m.status}</span>
                  </div>
                ))}
              </div>
              <div className="flex gap-2 pt-1">
                <div className="relative flex-1">
                  <Mail className="w-4 h-4 text-stone-400 absolute left-3.5 top-2.5" />
                  <input
                    value={inviteEmail}
                    onChange={(e) => setInviteEmail(e.target.value)}
                    placeholder="Invite someone by email…"
                    className="w-full pl-10 pr-3.5 py-2 rounded-xl border border-stone-200 text-sm focus:outline-none focus:ring-2 focus:ring-amber-400"
                  />
                </div>
                <button
                  type="button"
                  onClick={() => {
                    if (!inviteEmail.trim()) return;
                    const nameGuess = inviteEmail.split('@')[0];
                    setMembers((prev) => [
                      ...prev,
                      {
                        id: `m-${Date.now()}`,
                        name: nameGuess.charAt(0).toUpperCase() + nameGuess.slice(1),
                        email: inviteEmail.trim(),
                        status: 'Active',
                      },
                    ]);
                    setInviteEmail('');
                  }}
                  className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-stone-900 text-white text-xs font-medium cursor-pointer"
                >
                  <UserPlus className="w-3.5 h-3.5" />
                  Invite
                </button>
              </div>
            </section>

            {/* Account Management */}
            <section className="rounded-3xl bg-white p-6 shadow-xs space-y-3">
              <h2 className="text-sm font-semibold text-stone-800">Account Management</h2>
              <div className="flex flex-wrap items-center justify-between gap-3 py-1 text-sm">
                <div>
                  <p className="font-medium text-stone-900">Export recipes & meal history</p>
                  <p className="text-xs text-stone-400">Download a portable JSON backup</p>
                </div>
                <button
                  type="button"
                  className="px-3.5 py-1.5 rounded-full border border-stone-200 text-xs font-medium text-stone-700 hover:bg-stone-50 cursor-pointer"
                >
                  Export
                </button>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-3 pt-3 border-t border-stone-100 text-sm">
                <div>
                  <p className="font-medium text-stone-900">Sign out</p>
                  <p className="text-xs text-stone-400">Signed in as stu@household.local</p>
                </div>
                <button
                  type="button"
                  className="px-3.5 py-1.5 rounded-full border border-stone-200 text-xs font-medium text-stone-600 hover:bg-stone-50 cursor-pointer"
                >
                  Sign out
                </button>
              </div>
            </section>
          </div>
        )}

        {/* TAB 7: PROFILE PAGE (PERSONAL IDENTITY & COOKING PREFERENCES) */}
        {tab === 'profile' && (
          <div className="max-w-2xl mx-auto space-y-8">
            <div className="flex items-center justify-between">
              <div>
                <h1 className="text-2xl font-semibold tracking-tight">Profile</h1>
                <p className="text-xs text-stone-500 mt-0.5">
                  Your display name and personal kitchen preferences
                </p>
              </div>
              <button
                type="button"
                onClick={() => setTab('settings')}
                className="inline-flex items-center gap-1.5 text-xs font-medium text-stone-500 hover:text-stone-900 cursor-pointer"
              >
                <Settings className="w-3.5 h-3.5" />
                Household Settings
              </button>
            </div>

            <section className="rounded-3xl bg-white p-6 shadow-xs space-y-5">
              <div className="flex items-center gap-4">
                <div className="w-14 h-14 rounded-full bg-amber-100 text-amber-900 text-xl font-semibold flex items-center justify-center">
                  {profileName.slice(0, 1).toUpperCase()}
                </div>
                <div className="flex-1">
                  <label className="block space-y-1">
                    <span className="text-xs text-stone-500">Display name</span>
                    <input
                      value={profileName}
                      onChange={(e) => setProfileName(e.target.value)}
                      className="w-full max-w-xs rounded-xl border border-stone-200 px-3.5 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-amber-400"
                    />
                  </label>
                </div>
              </div>

              <div className="pt-4 border-t border-stone-100 space-y-3">
                <h2 className="text-sm font-semibold text-stone-800">Cooking Preferences</h2>
                <div className="flex items-center justify-between">
                  <div>
                    <p className="text-sm font-medium text-stone-900">Preferred units</p>
                    <p className="text-xs text-stone-400">Used when importing or scaling recipes</p>
                  </div>
                  <div className="inline-flex rounded-full bg-stone-100 p-1 text-xs">
                    {(['metric', 'imperial'] as const).map((u) => (
                      <button
                        key={u}
                        type="button"
                        onClick={() => setProfileUnits(u)}
                        className={`px-3 py-1 rounded-full capitalize cursor-pointer ${
                          profileUnits === u
                            ? 'bg-white text-stone-900 font-medium shadow-xs'
                            : 'text-stone-500'
                        }`}
                      >
                        {u}
                      </button>
                    ))}
                  </div>
                </div>
                <div className="flex items-center justify-between pt-2">
                  <div>
                    <p className="text-sm font-medium text-stone-900">
                      Keep screen awake in Cook Mode
                    </p>
                    <p className="text-xs text-stone-400">Prevents tablet sleep while cooking</p>
                  </div>
                  <button
                    type="button"
                    onClick={() => setWakeLock((v) => !v)}
                    className={`px-3.5 py-1.5 rounded-full text-xs font-medium cursor-pointer ${
                      wakeLock ? 'bg-amber-100 text-amber-900' : 'bg-stone-100 text-stone-500'
                    }`}
                  >
                    {wakeLock ? 'On' : 'Off'}
                  </button>
                </div>
              </div>
            </section>
          </div>
        )}
      </div>

      {/* Calm Tablet Bottom Dock */}
      <nav className="fixed bottom-14 left-1/2 -translate-x-1/2 z-30 flex items-center gap-1 bg-white/95 backdrop-blur shadow-lg ring-1 ring-stone-200/80 rounded-full p-1.5">
        {(
          [
            ['meals', 'Meals & Ideas', Calendar],
            ['library', 'Library', UtensilsCrossed],
            ['lab', `Lab (${openExperiments.length})`, FlaskConical],
            ['import', 'Import', Plus],
          ] as const
        ).map(([key, label, Icon]) => {
          const active = tab === key;
          return (
            <button
              key={key}
              type="button"
              onClick={() => setTab(key)}
              className={`inline-flex items-center gap-2 px-4 py-2.5 rounded-xl text-xs font-semibold transition-colors cursor-pointer ${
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
