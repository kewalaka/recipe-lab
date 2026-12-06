import { useEffect, useRef, useState } from 'react';
import {
  Archive,
  Check,
  Clock,
  FlaskConical,
  GitBranch,
  Sparkles,
  Users,
} from 'lucide-react';
import {
  archiveVersion,
  getLab,
  Ingredient,
  keepVersionAsVariant,
  LabExperimentItem,
  makeVersionActive,
  updateRecipeVersion,
} from '../api';

interface LabViewProps {
  onSelectRecipe: (recipeId: string, versionId?: string) => void;
  onLabChanged?: (count: number) => void;
}

function formatIngredientLine(ing: Ingredient): string {
  const qtyUnit = [ing.qty != null ? String(ing.qty) : '', ing.unit ?? '']
    .filter(Boolean)
    .join(' ');
  const base = [qtyUnit, ing.item].filter(Boolean).join(' ');
  const withNote = ing.note ? `${base} (${ing.note})` : base;
  const group = ing.group?.trim();
  return group ? `${group}: ${withNote}` : withNote;
}

function computeOccurrenceDiffFlags(sourceLines: string[], targetLines: string[]): boolean[] {
  const counts = new Map<string, number>();
  for (const line of targetLines) {
    counts.set(line, (counts.get(line) ?? 0) + 1);
  }
  return sourceLines.map((line) => {
    const remaining = counts.get(line) ?? 0;
    if (remaining > 0) {
      counts.set(line, remaining - 1);
      return false;
    }
    return true;
  });
}

function computeOrderedStepDiffFlags(
  activeSteps: string[],
  expSteps: string[]
): { activeRemoved: boolean[]; expChanged: boolean[] } {
  const m = activeSteps.length;
  const n = expSteps.length;
  const dp: number[][] = Array.from({ length: m + 1 }, () => Array(n + 1).fill(0));

  for (let i = m - 1; i >= 0; i--) {
    for (let j = n - 1; j >= 0; j--) {
      if (activeSteps[i] === expSteps[j]) {
        dp[i][j] = 1 + dp[i + 1][j + 1];
      } else {
        dp[i][j] = Math.max(dp[i + 1][j], dp[i][j + 1]);
      }
    }
  }

  const activeRemoved = Array<boolean>(m).fill(true);
  const expChanged = Array<boolean>(n).fill(true);
  let i = 0;
  let j = 0;
  while (i < m && j < n) {
    if (activeSteps[i] === expSteps[j]) {
      activeRemoved[i] = false;
      expChanged[j] = false;
      i++;
      j++;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      i++;
    } else {
      j++;
    }
  }

  return { activeRemoved, expChanged };
}

export function LabView({ onSelectRecipe, onLabChanged }: LabViewProps) {
  const [items, setItems] = useState<LabExperimentItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busyVersionId, setBusyVersionId] = useState<string | null>(null);
  const [titleDrafts, setTitleDrafts] = useState<Record<string, string>>({});

  const loadGenRef = useRef(0);
  const renamePromisesRef = useRef<Record<string, Promise<void> | undefined>>({});
  const onLabChangedRef = useRef(onLabChanged);
  onLabChangedRef.current = onLabChanged;

  const refreshLab = async (signal?: AbortSignal) => {
    const gen = ++loadGenRef.current;
    setLoading(true);
    setError(null);
    try {
      const data = await getLab(signal);
      if (gen !== loadGenRef.current) return;
      setItems(data.experiments);
      setTitleDrafts((prev) => {
        const next: Record<string, string> = {};
        for (const item of data.experiments) {
          next[item.experiment.id] = prev[item.experiment.id] ?? item.experiment.name;
        }
        return next;
      });
      setLoading(false);
      onLabChangedRef.current?.(data.count);
    } catch (err: unknown) {
      if (err instanceof DOMException && err.name === 'AbortError') return;
      if (gen !== loadGenRef.current) return;
      setError(err instanceof Error ? err.message : 'Could not load Lab experiments');
      setLoading(false);
    }
  };

  useEffect(() => {
    const controller = new AbortController();
    void refreshLab(controller.signal);
    return () => controller.abort();
  }, []);

  const handleRenameTitle = async (item: LabExperimentItem) => {
    const expId = item.experiment.id;
    const trimmed = (titleDrafts[expId] ?? item.experiment.name).trim();
    if (!trimmed || trimmed === item.experiment.name) return;
    const task = (async () => {
      try {
        const updated = await updateRecipeVersion(item.recipe_id, expId, { name: trimmed });
        setItems((prev) =>
          prev.map((entry) =>
            entry.experiment.id === expId ? { ...entry, experiment: updated } : entry
          )
        );
        setTitleDrafts((prev) => ({ ...prev, [expId]: updated.name }));
      } catch (err: unknown) {
        setError(err instanceof Error ? err.message : 'Could not update experiment title');
      }
    })();
    renamePromisesRef.current[expId] = task;
    try {
      await task;
    } finally {
      if (renamePromisesRef.current[expId] === task) {
        delete renamePromisesRef.current[expId];
      }
    }
  };

  const handleMakeActive = async (item: LabExperimentItem) => {
    const expId = item.experiment.id;
    setBusyVersionId(expId);
    setError(null);
    try {
      const pendingRename = renamePromisesRef.current[expId];
      if (pendingRename) {
        await pendingRename;
      }
      const draftTitle = (titleDrafts[expId] ?? item.experiment.name).trim();
      if (draftTitle && draftTitle !== item.experiment.name) {
        await updateRecipeVersion(item.recipe_id, expId, { name: draftTitle });
      }
      await makeVersionActive(item.recipe_id, expId);
      await refreshLab();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not promote experiment to Active');
    } finally {
      setBusyVersionId(null);
    }
  };

  const handleKeepAsVariant = async (item: LabExperimentItem) => {
    const expId = item.experiment.id;
    const variantName = (titleDrafts[expId] ?? item.experiment.name).trim() || item.experiment.name;
    setBusyVersionId(expId);
    setError(null);
    try {
      const pendingRename = renamePromisesRef.current[expId];
      if (pendingRename) {
        await pendingRename;
      }
      await keepVersionAsVariant(item.recipe_id, expId, { name: variantName });
      await refreshLab();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not save experiment as Variant');
    } finally {
      setBusyVersionId(null);
    }
  };

  const handleArchive = async (item: LabExperimentItem) => {
    const expId = item.experiment.id;
    setBusyVersionId(expId);
    setError(null);
    try {
      const pendingRename = renamePromisesRef.current[expId];
      if (pendingRename) {
        await pendingRename;
      }
      await archiveVersion(item.recipe_id, expId);
      await refreshLab();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not archive experiment');
    } finally {
      setBusyVersionId(null);
    }
  };

  return (
    <section className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-stone-900">Kitchen Experiments</h1>
          <p className="text-sm text-stone-500 mt-0.5">
            Open experiments compared side-by-side against the Active version.
          </p>
        </div>
        {items.length > 0 && (
          <span className="inline-flex items-center gap-1.5 rounded-full bg-amber-100 px-3 py-1 text-xs font-semibold text-amber-900">
            <FlaskConical className="w-3.5 h-3.5" />
            {items.length} open {items.length === 1 ? 'experiment' : 'experiments'}
          </span>
        )}
      </div>

      {error && (
        <div
          role="alert"
          className="rounded-2xl bg-red-50 border border-red-200 p-4 text-sm text-red-800"
        >
          {error}
        </div>
      )}

      {loading ? (
        <div className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-sm text-stone-500">
          Loading Kitchen Experiments...
        </div>
      ) : items.length === 0 ? (
        <div className="bg-white rounded-2xl p-10 ring-1 ring-stone-200/80 text-center space-y-2">
          <FlaskConical className="w-8 h-8 text-stone-300 mx-auto" />
          <p className="text-sm font-medium text-stone-700">No open experiments right now.</p>
          <p className="text-xs text-stone-500">
            Start an Experiment from any recipe in your Library to compare changes side-by-side.
          </p>
        </div>
      ) : (
        <div className="space-y-6">
          {items.map((item) => {
            const { active_version: active, experiment: exp } = item;
            const isBusy = busyVersionId === exp.id;
            const currentTitle = titleDrafts[exp.id] ?? exp.name;

            const prepDiff = (active.prep_time_min ?? null) !== (exp.prep_time_min ?? null);
            const cookDiff = (active.cook_time_min ?? null) !== (exp.cook_time_min ?? null);
            const servingsDiff =
              active.servings !== exp.servings ||
              (active.servings_unit || '') !== (exp.servings_unit || '');

            const activeIngLines = active.ingredients.map(formatIngredientLine);
            const expIngLines = exp.ingredients.map(formatIngredientLine);
            const activeIngRemoved = computeOccurrenceDiffFlags(activeIngLines, expIngLines);
            const expIngChanged = computeOccurrenceDiffFlags(expIngLines, activeIngLines);

            const activeSteps = active.steps.map((s) =>
              s.section?.trim() ? `${s.section.trim()}: ${s.text.trim()}` : s.text.trim()
            );
            const expSteps = exp.steps.map((s) =>
              s.section?.trim() ? `${s.section.trim()}: ${s.text.trim()}` : s.text.trim()
            );
            const { activeRemoved: activeStepRemoved, expChanged: expStepChanged } =
              computeOrderedStepDiffFlags(activeSteps, expSteps);

            return (
              <article
                key={exp.id}
                aria-label={`Experiment ${exp.name} for ${item.recipe_title}`}
                className="bg-white rounded-2xl ring-1 ring-stone-200/80 overflow-hidden shadow-xs"
              >
                {/* Experiment Header & Resolution Bar */}
                <div className="p-5 sm:p-6 bg-stone-50/70 border-b border-stone-200/80 space-y-4">
                  <div className="flex flex-col lg:flex-row lg:items-start justify-between gap-4">
                    <div className="space-y-2 flex-1 min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2.5 py-0.5 text-xs font-semibold text-amber-900">
                          <FlaskConical className="w-3 h-3" />
                          Open Experiment
                        </span>
                        <span className="text-xs font-medium text-stone-500">
                          {item.cook_count} {item.cook_count === 1 ? 'cook' : 'cooks'} logged
                        </span>
                      </div>

                      <div className="flex flex-wrap items-baseline gap-2">
                        <button
                          type="button"
                          onClick={() => onSelectRecipe(item.recipe_id, exp.id)}
                          className="text-xl font-semibold text-stone-900 hover:underline text-left cursor-pointer"
                        >
                          {item.recipe_title}
                        </button>
                      </div>

                      {/* Editable short title */}
                      <div className="flex flex-wrap items-center gap-2 pt-0.5">
                        <label
                          htmlFor={`lab-title-${exp.id}`}
                          className="text-xs font-medium text-stone-500"
                        >
                          Title:
                        </label>
                        <input
                          id={`lab-title-${exp.id}`}
                          type="text"
                          aria-label={`Experiment title for ${item.recipe_title}`}
                          value={currentTitle}
                          onChange={(e) =>
                            setTitleDrafts((prev) => ({ ...prev, [exp.id]: e.target.value }))
                          }
                          onBlur={() => void handleRenameTitle(item)}
                          className="rounded-lg border border-stone-200 bg-white px-2.5 py-1 text-sm font-medium text-stone-900 focus:outline-none focus:ring-2 focus:ring-amber-500/30"
                        />
                      </div>

                      {exp.what_changed && (
                        <p className="text-sm text-amber-900 bg-amber-50/80 border border-amber-200/70 rounded-xl px-3.5 py-2">
                          <span className="font-semibold">What changed:</span> {exp.what_changed}
                        </p>
                      )}
                    </div>

                    {/* One-tap Resolution Buttons */}
                    <div className="flex flex-wrap items-center gap-2 shrink-0">
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => void handleMakeActive(item)}
                        className="inline-flex items-center gap-1.5 rounded-full bg-emerald-700 px-4 py-2 text-xs font-semibold text-white hover:bg-emerald-800 disabled:opacity-50 transition-colors cursor-pointer"
                      >
                        <Check className="w-3.5 h-3.5" />
                        Make Active
                      </button>
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => void handleKeepAsVariant(item)}
                        className="inline-flex items-center gap-1.5 rounded-full bg-white px-4 py-2 text-xs font-semibold text-stone-800 ring-1 ring-stone-200 hover:bg-stone-100 disabled:opacity-50 transition-colors cursor-pointer"
                      >
                        <GitBranch className="w-3.5 h-3.5 text-stone-500" />
                        Keep as Variant
                      </button>
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => void handleArchive(item)}
                        className="inline-flex items-center gap-1.5 rounded-full bg-white px-3.5 py-2 text-xs font-medium text-stone-600 ring-1 ring-stone-200 hover:bg-stone-100 hover:text-stone-900 disabled:opacity-50 transition-colors cursor-pointer"
                      >
                        <Archive className="w-3.5 h-3.5" />
                        Archive
                      </button>
                    </div>
                  </div>

                  {/* Cook-log notes & Experiment trial notes */}
                  {(item.cook_logs.length > 0 || exp.notes) && (
                    <div className="rounded-xl bg-white p-3.5 ring-1 ring-stone-200/70 space-y-2 text-xs">
                      {exp.notes && (
                        <p className="text-stone-700">
                          <span className="font-semibold text-stone-900">Experiment notes:</span>{' '}
                          {exp.notes}
                        </p>
                      )}
                      {item.cook_logs.length > 0 && (
                        <div className="space-y-1">
                          <span className="font-semibold text-stone-700">Cook log notes:</span>
                          <ul className="space-y-1 text-stone-600">
                            {item.cook_logs.map((log) => (
                              <li key={log.id} className="flex flex-wrap gap-1.5">
                                <span className="font-medium text-stone-500 tabular-nums">
                                  {log.meal_date}
                                  {log.cooked_by_name ? ` (${log.cooked_by_name})` : ''}:
                                </span>
                                <span>{log.notes || 'Cooked (no note)'}</span>
                              </li>
                            ))}
                          </ul>
                        </div>
                      )}
                    </div>
                  )}
                </div>

                {/* Side-by-Side Diff Columns */}
                <div className="grid grid-cols-1 md:grid-cols-2 divide-y md:divide-y-0 md:divide-x divide-stone-200/80">
                  {/* Left: Active Version */}
                  <div className="p-5 sm:p-6 space-y-5 bg-stone-50/25">
                    <div className="flex items-center justify-between">
                      <span className="text-xs font-semibold uppercase tracking-wider text-stone-400">
                        Active Version
                      </span>
                      {active.name && (
                        <span className="text-xs text-stone-500">{active.name}</span>
                      )}
                    </div>

                    {/* Timings & Servings */}
                    <div className="space-y-1.5">
                      <h3 className="text-xs font-semibold uppercase tracking-wider text-stone-400">
                        Prep & Cook Time
                      </h3>
                      <div className="flex flex-wrap gap-2 text-xs text-stone-600">
                        <span className="inline-flex items-center gap-1 rounded-lg bg-stone-100 px-2.5 py-1">
                          <Clock className="w-3.5 h-3.5 text-stone-400" />
                          Prep: {active.prep_time_min != null ? `${active.prep_time_min}m` : '—'}
                        </span>
                        <span className="inline-flex items-center gap-1 rounded-lg bg-stone-100 px-2.5 py-1">
                          <Clock className="w-3.5 h-3.5 text-stone-400" />
                          Cook: {active.cook_time_min != null ? `${active.cook_time_min}m` : '—'}
                        </span>
                        <span className="inline-flex items-center gap-1 rounded-lg bg-stone-100 px-2.5 py-1">
                          <Users className="w-3.5 h-3.5 text-stone-400" />
                          {active.servings}
                          {active.servings_unit ? ` ${active.servings_unit}` : ' servings'}
                        </span>
                      </div>
                    </div>

                    {/* Active Ingredients */}
                    <div className="space-y-2">
                      <h3 className="text-xs font-semibold uppercase tracking-wider text-stone-400">
                        Ingredients
                      </h3>
                      {activeIngLines.length === 0 ? (
                        <p className="text-xs text-stone-400">No ingredients listed.</p>
                      ) : (
                        <ul className="space-y-1.5 text-sm">
                          {activeIngLines.map((line, idx) => {
                            const removed = activeIngRemoved[idx];
                            return (
                              <li
                                key={idx}
                                data-diff={removed ? 'removed' : 'unchanged'}
                                className={`rounded-lg px-2.5 py-1.5 ${
                                  removed
                                    ? 'bg-stone-100 text-stone-400 line-through'
                                    : 'text-stone-600'
                                }`}
                              >
                                {line}
                              </li>
                            );
                          })}
                        </ul>
                      )}
                    </div>

                    {/* Active Steps */}
                    <div className="space-y-2">
                      <h3 className="text-xs font-semibold uppercase tracking-wider text-stone-400">
                        Method Steps
                      </h3>
                      {activeSteps.length === 0 ? (
                        <p className="text-xs text-stone-400">No steps listed.</p>
                      ) : (
                        <ol className="space-y-2 text-sm">
                          {activeSteps.map((stepText, idx) => {
                            const removed = activeStepRemoved[idx];
                            return (
                              <li
                                key={idx}
                                data-diff={removed ? 'removed' : 'unchanged'}
                                className={`flex gap-2.5 rounded-lg px-2.5 py-1.5 ${
                                  removed
                                    ? 'bg-stone-100 text-stone-400 line-through'
                                    : 'text-stone-600'
                                }`}
                              >
                                <span className="font-semibold text-stone-400 tabular-nums">
                                  {idx + 1}.
                                </span>
                                <span>{stepText}</span>
                              </li>
                            );
                          })}
                        </ol>
                      )}
                    </div>
                  </div>

                  {/* Right: Experiment Version with highlighted diffs */}
                  <div className="p-5 sm:p-6 space-y-5 bg-amber-50/15">
                    <div className="flex items-center justify-between">
                      <span className="inline-flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wider text-amber-800">
                        <Sparkles className="w-3.5 h-3.5" />
                        Experiment: {exp.name}
                      </span>
                    </div>

                    {/* Timings & Servings Diff */}
                    <div className="space-y-1.5">
                      <h3 className="text-xs font-semibold uppercase tracking-wider text-stone-400">
                        Prep & Cook Time
                      </h3>
                      <div className="flex flex-wrap gap-2 text-xs">
                        <span
                          data-diff={prepDiff ? 'changed' : 'unchanged'}
                          className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1 ${
                            prepDiff
                              ? 'bg-amber-100 text-amber-950 ring-1 ring-amber-300 font-semibold'
                              : 'bg-stone-100 text-stone-700'
                          }`}
                        >
                          <Clock className="w-3.5 h-3.5" />
                          Prep: {exp.prep_time_min != null ? `${exp.prep_time_min}m` : '—'}
                          {prepDiff && (
                            <span className="ml-1 rounded bg-amber-200/80 px-1 py-0.2 text-[10px] uppercase">
                              Changed
                            </span>
                          )}
                        </span>
                        <span
                          data-diff={cookDiff ? 'changed' : 'unchanged'}
                          className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1 ${
                            cookDiff
                              ? 'bg-amber-100 text-amber-950 ring-1 ring-amber-300 font-semibold'
                              : 'bg-stone-100 text-stone-700'
                          }`}
                        >
                          <Clock className="w-3.5 h-3.5" />
                          Cook: {exp.cook_time_min != null ? `${exp.cook_time_min}m` : '—'}
                          {cookDiff && (
                            <span className="ml-1 rounded bg-amber-200/80 px-1 py-0.2 text-[10px] uppercase">
                              Changed
                            </span>
                          )}
                        </span>
                        <span
                          data-diff={servingsDiff ? 'changed' : 'unchanged'}
                          className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1 ${
                            servingsDiff
                              ? 'bg-amber-100 text-amber-950 ring-1 ring-amber-300 font-semibold'
                              : 'bg-stone-100 text-stone-700'
                          }`}
                        >
                          <Users className="w-3.5 h-3.5" />
                          {exp.servings}
                          {exp.servings_unit ? ` ${exp.servings_unit}` : ' servings'}
                        </span>
                      </div>
                    </div>

                    {/* Experiment Ingredients Diff */}
                    <div className="space-y-2">
                      <h3 className="text-xs font-semibold uppercase tracking-wider text-stone-400">
                        Ingredients
                      </h3>
                      {expIngLines.length === 0 ? (
                        <p className="text-xs text-stone-400">No ingredients listed.</p>
                      ) : (
                        <ul className="space-y-1.5 text-sm">
                          {expIngLines.map((line, idx) => {
                            const changed = expIngChanged[idx];
                            return (
                              <li
                                key={idx}
                                data-diff={changed ? 'changed' : 'unchanged'}
                                className={`flex items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 ${
                                  changed
                                    ? 'bg-amber-100/80 text-amber-950 ring-1 ring-amber-300/80 font-medium'
                                    : 'text-stone-800'
                                }`}
                              >
                                <span>{line}</span>
                                {changed && (
                                  <span className="shrink-0 rounded bg-amber-200/80 px-1.5 py-0.5 text-[10px] font-semibold uppercase text-amber-900">
                                    Changed
                                  </span>
                                )}
                              </li>
                            );
                          })}
                        </ul>
                      )}
                    </div>

                    {/* Experiment Method Steps Diff */}
                    <div className="space-y-2">
                      <h3 className="text-xs font-semibold uppercase tracking-wider text-stone-400">
                        Method Steps
                      </h3>
                      {expSteps.length === 0 ? (
                        <p className="text-xs text-stone-400">No steps listed.</p>
                      ) : (
                        <ol className="space-y-2 text-sm">
                          {expSteps.map((stepText, idx) => {
                            const changed = expStepChanged[idx];
                            return (
                              <li
                                key={idx}
                                data-diff={changed ? 'changed' : 'unchanged'}
                                className={`flex items-start justify-between gap-2.5 rounded-lg px-2.5 py-1.5 ${
                                  changed
                                    ? 'bg-amber-100/80 text-amber-950 ring-1 ring-amber-300/80 font-medium'
                                    : 'text-stone-800'
                                }`}
                              >
                                <span className="flex gap-2.5">
                                  <span className="font-semibold text-stone-400 tabular-nums">
                                    {idx + 1}.
                                  </span>
                                  <span>{stepText}</span>
                                </span>
                                {changed && (
                                  <span className="shrink-0 rounded bg-amber-200/80 px-1.5 py-0.5 text-[10px] font-semibold uppercase text-amber-900">
                                    Changed
                                  </span>
                                )}
                              </li>
                            );
                          })}
                        </ol>
                      )}
                    </div>
                  </div>
                </div>
              </article>
            );
          })}
        </div>
      )}
    </section>
  );
}
