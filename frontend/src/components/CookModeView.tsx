import { FormEvent, useCallback, useEffect, useRef, useState } from 'react';
import {
  ArrowLeft,
  Check,
  CheckCircle2,
  Clock,
  RotateCcw,
  Sun,
  Users,
} from 'lucide-react';
import {
  createMeal,
  HouseholdMember,
  listMeals,
  MealEntry,
  Recipe,
  RecipeVersion,
  updateMeal,
} from '../api';

export const COOK_SCALE_OPTIONS = [0.5, 1, 1.5, 2] as const;
export type CookScale = (typeof COOK_SCALE_OPTIONS)[number];

const COMMON_FRACTIONS: Array<{ frac: number; glyph: string }> = [
  { frac: 1 / 8, glyph: '⅛' },
  { frac: 1 / 4, glyph: '¼' },
  { frac: 1 / 3, glyph: '⅓' },
  { frac: 3 / 8, glyph: '⅜' },
  { frac: 1 / 2, glyph: '½' },
  { frac: 5 / 8, glyph: '⅝' },
  { frac: 2 / 3, glyph: '⅔' },
  { frac: 3 / 4, glyph: '¾' },
  { frac: 7 / 8, glyph: '⅞' },
];

/**
 * Formats a scaled quantity (ingredient quantity or servings count) cleanly.
 * - Returns '' when qty is null, undefined, or <= 0.
 * - Renders exact integers without decimals (e.g., 500 * 1.5 -> "750").
 * - Renders small values (< 20) whose fractional part closely matches (<= 0.005)
 *   a common culinary fraction (⅛, ¼, ⅓, ½, ⅔, ¾, etc.) using the Unicode
 *   fraction glyph (e.g., 0.5 -> "½", 1.5 -> "1½", 0.25 -> "¼") while keeping
 *   metric decimals like 0.35 or 0.65 as exact decimals.
 * - Never collapses a positive non-zero quantity to "0".
 */
export function formatScaledQty(
  qty: number | null | undefined,
  multiplier: number
): string {
  if (qty == null || Number.isNaN(qty) || qty <= 0) {
    return '';
  }
  const scaled = qty * multiplier;
  if (scaled <= 0) {
    return '';
  }
  const rounded = Math.round(scaled * 1000) / 1000;

  const nearestInt = Math.round(rounded);
  if (nearestInt > 0 && Math.abs(rounded - nearestInt) <= 0.005) {
    return String(nearestInt);
  }

  if (rounded < 20) {
    const whole = Math.floor(rounded + 0.005);
    const remainder = rounded - whole;
    for (const { frac, glyph } of COMMON_FRACTIONS) {
      if (Math.abs(remainder - frac) <= 0.005) {
        return whole > 0 ? `${whole}${glyph}` : glyph;
      }
    }
  }

  const twoDec = Number(scaled.toFixed(2));
  if (twoDec > 0 && Math.abs(scaled - twoDec) <= 0.0005) {
    return twoDec.toString();
  }
  const fourDec = Number(scaled.toFixed(4));
  if (fourDec > 0) {
    return fourDec.toString();
  }
  return Number(scaled.toPrecision(2)).toString();
}

/**
 * Resolves the exact RecipeVersion to cook from a Recipe, preferring a matching
 * versionId in recipe.versions or recipe.active_version, and falling back to
 * recipe.active_version.
 */
export function resolveCookVersion(
  recipe: Recipe,
  versionId?: string | null
): RecipeVersion {
  if (versionId) {
    if (recipe.versions && Array.isArray(recipe.versions)) {
      const found = recipe.versions.find((v) => v.id === versionId);
      if (found) return found;
    }
    if (recipe.active_version.id === versionId) {
      return recipe.active_version;
    }
  }
  return recipe.active_version;
}

interface WakeLockSentinelLike {
  released?: boolean;
  release: () => Promise<void>;
}

interface NavigatorWithWakeLock {
  wakeLock?: {
    request: (type: 'screen') => Promise<WakeLockSentinelLike>;
  };
}

function isWakeLockSupported(): boolean {
  if (typeof navigator === 'undefined') return false;
  const nav = navigator as unknown as NavigatorWithWakeLock;
  return Boolean(nav.wakeLock && typeof nav.wakeLock.request === 'function');
}

export interface CookModeViewProps {
  recipe: Recipe;
  versionId?: string | null;
  plannedMeal?: MealEntry | null;
  currentMember: HouseholdMember | null;
  householdTimezone?: string | null;
  onExit: () => void;
  onCookLogged: (loggedMeal: MealEntry) => Promise<void> | void;
}

function localDateInTimezone(tz?: string | null): string {
  const targetTz = tz?.trim() || 'Pacific/Auckland';
  try {
    return new Intl.DateTimeFormat('en-CA', {
      timeZone: targetTz,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    }).format(new Date());
  } catch {
    return new Intl.DateTimeFormat('en-CA', {
      timeZone: 'Pacific/Auckland',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    }).format(new Date());
  }
}

export function CookModeView({
  recipe,
  versionId,
  plannedMeal,
  currentMember,
  householdTimezone,
  onExit,
  onCookLogged,
}: CookModeViewProps) {
  const version = resolveCookVersion(recipe, versionId ?? plannedMeal?.version_id);

  const [focusedStepIdx, setFocusedStepIdx] = useState<number>(0);
  const [scale, setScale] = useState<CookScale>(1);
  const [checkedIngredients, setCheckedIngredients] = useState<Record<number, boolean>>({});

  // Wake Lock state initialized from signed-in user's Profile wake_lock_default
  const [wakeLockEnabled, setWakeLockEnabled] = useState<boolean>(
    currentMember?.wake_lock_default ?? true
  );
  const memberDefaultAppliedRef = useRef<boolean>(Boolean(currentMember));
  const sentinelRef = useRef<WakeLockSentinelLike | null>(null);
  const wakeLockSupported = isWakeLockSupported();

  // Finish & Log Cooked state
  const [finishOpen, setFinishOpen] = useState<boolean>(false);
  const [cookNotes, setCookNotes] = useState<string>(plannedMeal?.notes ?? '');
  const [cookedBy, setCookedBy] = useState<string>(
    currentMember?.display_name || currentMember?.email || ''
  );
  const cookedByTouchedRef = useRef<boolean>(false);
  const submitInFlightRef = useRef<boolean>(false);
  const [submittingCook, setSubmittingCook] = useState<boolean>(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  // Sync wakeLockEnabled & cookedBy when currentMember finishes loading asynchronously
  useEffect(() => {
    if (!currentMember) return;
    if (!memberDefaultAppliedRef.current) {
      memberDefaultAppliedRef.current = true;
      setWakeLockEnabled(currentMember.wake_lock_default);
    }
    if (!cookedByTouchedRef.current && !cookedBy) {
      setCookedBy(currentMember.display_name || currentMember.email);
    }
  }, [currentMember, cookedBy]);

  // Reset step focus and ingredient ticks if the cooked version changes
  useEffect(() => {
    setFocusedStepIdx(0);
    setCheckedIngredients({});
  }, [version.id]);

  // Screen Wake Lock lifecycle: acquire when enabled, release on toggle-off or unmount,
  // and re-acquire on visibilitychange when returning to visible.
  useEffect(() => {
    let active = true;

    const releaseCurrent = async () => {
      const current = sentinelRef.current;
      sentinelRef.current = null;
      if (current) {
        try {
          await current.release();
        } catch {
          // Ignore release errors when browser already released the lock.
        }
      }
    };

    const acquire = async () => {
      if (!active || !wakeLockEnabled || !isWakeLockSupported()) return;
      if (typeof document !== 'undefined' && document.visibilityState !== 'visible') {
        return;
      }
      if (sentinelRef.current && !sentinelRef.current.released) {
        return;
      }
      try {
        const nav = navigator as unknown as NavigatorWithWakeLock;
        const sentinel = await nav.wakeLock!.request('screen');
        if (!active || !wakeLockEnabled) {
          await sentinel.release().catch(() => {});
          return;
        }
        sentinelRef.current = sentinel;
      } catch {
        // Degrade gracefully when permission is denied or wakeLock fails in headless/battery-saver mode.
      }
    };

    if (wakeLockEnabled) {
      void acquire();
    } else {
      void releaseCurrent();
    }

    const handleVisibilityChange = () => {
      if (document.visibilityState === 'visible' && wakeLockEnabled) {
        void acquire();
      }
    };

    document.addEventListener('visibilitychange', handleVisibilityChange);
    return () => {
      active = false;
      document.removeEventListener('visibilitychange', handleVisibilityChange);
      void releaseCurrent();
    };
  }, [wakeLockEnabled]);

  const toggleIngredient = useCallback((idx: number) => {
    setCheckedIngredients((prev) => ({
      ...prev,
      [idx]: !prev[idx],
    }));
  }, []);

  const resetChecklist = useCallback(() => {
    setCheckedIngredients({});
  }, []);

  const checkedCount = Object.values(checkedIngredients).filter(Boolean).length;

  const handleFinishCook = async (e: FormEvent) => {
    e.preventDefault();
    if (submitInFlightRef.current) return;
    submitInFlightRef.current = true;
    setSubmittingCook(true);
    setSubmitError(null);
    try {
      const trimmedCookedBy = cookedBy.trim();
      const defaultDisplay = (currentMember?.display_name || currentMember?.email || '').trim();
      const effectiveCookedBy =
        !cookedByTouchedRef.current &&
        currentMember?.email &&
        trimmedCookedBy !== '' &&
        trimmedCookedBy === defaultDisplay
          ? currentMember.email
          : trimmedCookedBy || null;
      const trimmedNotes = cookNotes.trim();
      let logged: MealEntry;

      if (plannedMeal) {
        logged = await updateMeal(plannedMeal.id, {
          status: 'cooked',
          version_id: version.id,
          notes: trimmedNotes,
          cooked_by: effectiveCookedBy,
        });
      } else {
        let mealDate = localDateInTimezone(householdTimezone);
        try {
          const { today } = await listMeals({ upcoming: true });
          if (today) mealDate = today;
        } catch {
          // Fall back to household timezone date if today lookup fails.
        }
        logged = await createMeal({
          meal_date: mealDate,
          recipe_id: recipe.id,
          version_id: version.id,
          status: 'cooked',
          notes: trimmedNotes || undefined,
          cooked_by: effectiveCookedBy,
        });
      }

      await onCookLogged(logged);
    } catch (err: unknown) {
      submitInFlightRef.current = false;
      setSubmittingCook(false);
      setSubmitError(err instanceof Error ? err.message : 'Could not log cooked meal');
    }
  };

  const versionBadgeLabel =
    version.role === 'active'
      ? 'Active'
      : version.name
      ? `${version.role.charAt(0).toUpperCase() + version.role.slice(1)}: ${version.name}`
      : version.role.charAt(0).toUpperCase() + version.role.slice(1);

  return (
    <div
      aria-label="Cook Mode"
      className="min-h-screen bg-[#FAF7F2] text-stone-900 flex flex-col"
    >
      {/* Distraction-free Sticky Countertop Header */}
      <header className="px-4 sm:px-6 py-3.5 flex flex-wrap items-center justify-between gap-3 border-b border-stone-200/80 bg-white/95 backdrop-blur sticky top-0 z-20">
        <div className="flex items-center gap-3 min-w-0">
          <button
            type="button"
            onClick={onExit}
            className="inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-sm font-semibold text-stone-700 hover:bg-stone-100 transition-colors cursor-pointer shrink-0"
          >
            <ArrowLeft className="w-4 h-4" />
            Exit Cook Mode
          </button>
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h1 className="text-base sm:text-lg font-semibold text-stone-900 truncate">
                {recipe.title}
              </h1>
              <span className="text-xs font-medium px-2 py-0.5 rounded-full bg-stone-100 text-stone-700 shrink-0">
                {versionBadgeLabel}
              </span>
            </div>
          </div>
        </div>

        <div className="flex items-center gap-2 sm:gap-3">
          {/* Screen Wake Lock toggle */}
          <button
            type="button"
            aria-label="Screen Wake Lock"
            aria-pressed={wakeLockEnabled}
            onClick={() => setWakeLockEnabled((prev) => !prev)}
            title={
              wakeLockSupported
                ? 'Keep screen awake while cooking'
                : 'Screen Wake Lock preference (browser API unsupported in this environment)'
            }
            className={`inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-semibold transition-colors cursor-pointer ${
              wakeLockEnabled
                ? 'bg-emerald-100 text-emerald-900 ring-1 ring-emerald-200'
                : 'bg-stone-100 text-stone-600 hover:bg-stone-200/70'
            }`}
          >
            <Sun className="w-3.5 h-3.5" />
            <span>{wakeLockEnabled ? 'Awake' : 'Sleep OK'}</span>
          </button>

          {/* Serving-size scaler (0.5x, 1x, 1.5x, 2x) */}
          <div
            role="group"
            aria-label="Scale servings"
            className="flex items-center rounded-full bg-stone-100 p-0.5 text-xs"
          >
            {COOK_SCALE_OPTIONS.map((mult) => {
              const active = scale === mult;
              return (
                <button
                  key={mult}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setScale(mult)}
                  className={`px-2.5 py-1 rounded-full font-semibold transition-colors cursor-pointer ${
                    active
                      ? 'bg-stone-900 text-white'
                      : 'text-stone-600 hover:text-stone-900'
                  }`}
                >
                  {mult}×
                </button>
              );
            })}
          </div>
        </div>
      </header>

      {/* Main Side-by-Side Tablet Layout (responsive on smaller screens) */}
      <div className="flex-1 grid grid-cols-1 md:grid-cols-12 max-w-6xl w-full mx-auto">
        {/* Persistent Side-by-Side Ingredients Checklist */}
        <aside
          aria-label="Ingredients checklist"
          className="md:col-span-4 border-b md:border-b-0 md:border-r border-stone-200/80 bg-white/80 p-5 sm:p-6 space-y-4 md:sticky md:top-[61px] md:self-start md:max-h-[calc(100vh-61px)] md:overflow-y-auto"
        >
          <div className="flex items-center justify-between gap-2">
            <div>
              <h2 className="text-xs font-bold uppercase tracking-wider text-stone-500">
                Ingredients
              </h2>
              <p className="text-xs text-stone-500 mt-0.5 inline-flex items-center gap-1">
                <Users className="w-3.5 h-3.5 text-stone-400" />
                <span>
                  {formatScaledQty(version.servings, scale)}{' '}
                  {version.servings_unit ? version.servings_unit : 'servings'}
                </span>
                {scale !== 1 && (
                  <span className="text-amber-800 font-medium">({scale}×)</span>
                )}
              </p>
            </div>

            <button
              type="button"
              onClick={resetChecklist}
              disabled={checkedCount === 0}
              className="inline-flex items-center gap-1 text-xs font-medium text-stone-500 hover:text-stone-900 disabled:opacity-40 cursor-pointer"
            >
              <RotateCcw className="w-3 h-3" />
              Reset
            </button>
          </div>

          {version.ingredients.length === 0 ? (
            <p className="text-sm text-stone-400">No ingredients listed.</p>
          ) : (
            <ul className="space-y-1.5">
              {version.ingredients.map((ing, idx) => {
                const checked = Boolean(checkedIngredients[idx]);
                const prevGroup = idx > 0 ? version.ingredients[idx - 1]?.group : undefined;
                const showGroupHeader = Boolean(ing.group && ing.group !== prevGroup);
                const scaledQty = formatScaledQty(ing.qty, scale);
                const qtyAndUnit = [scaledQty, ing.unit].filter(Boolean).join(' ');

                return (
                  <li key={idx} className="space-y-1">
                    {showGroupHeader && (
                      <p className="text-[11px] font-semibold uppercase tracking-wider text-stone-400 pt-2 px-1">
                        {ing.group}
                      </p>
                    )}
                    <button
                      type="button"
                      aria-pressed={checked}
                      onClick={() => toggleIngredient(idx)}
                      className={`w-full text-left py-2.5 px-3 rounded-xl text-base flex items-center gap-2.5 transition-colors cursor-pointer ${
                        checked
                          ? 'bg-stone-100 text-stone-400 line-through'
                          : 'hover:bg-amber-50/70 text-stone-800'
                      }`}
                    >
                      <span
                        className={`w-4 h-4 rounded-full border flex items-center justify-center shrink-0 ${
                          checked
                            ? 'bg-amber-600 border-amber-600 text-white'
                            : 'border-stone-300'
                        }`}
                      >
                        {checked && <Check className="w-3 h-3" />}
                      </span>
                      <span>
                        {qtyAndUnit && (
                          <strong className="font-semibold text-stone-900">
                            {qtyAndUnit}{' '}
                          </strong>
                        )}
                        <span>{ing.item}</span>
                        {ing.note ? (
                          <span className="text-stone-500"> ({ing.note})</span>
                        ) : null}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </aside>

        {/* All Steps Readable on One Scrollable View with Tap-to-Focus */}
        <main
          aria-label="Cooking steps"
          className="md:col-span-8 p-5 sm:p-8 flex flex-col justify-between gap-8"
        >
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="text-xs font-bold uppercase tracking-widest text-amber-800">
                Steps · tap any step to focus
              </p>
              {(version.prep_time_min != null || version.cook_time_min != null) && (
                <div className="flex items-center gap-3 text-xs text-stone-500">
                  {version.prep_time_min != null && (
                    <span className="inline-flex items-center gap-1">
                      <Clock className="w-3.5 h-3.5 text-stone-400" />
                      Prep {version.prep_time_min}m
                    </span>
                  )}
                  {version.cook_time_min != null && (
                    <span className="inline-flex items-center gap-1">
                      <Clock className="w-3.5 h-3.5 text-stone-400" />
                      Cook {version.cook_time_min}m
                    </span>
                  )}
                </div>
              )}
            </div>

            {version.steps.length === 0 ? (
              <div className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 text-sm text-stone-400">
                No steps listed for this version.
              </div>
            ) : (
              <ol className="space-y-3">
                {version.steps.map((step, idx) => {
                  const isFocused = idx === focusedStepIdx;
                  const isPrior = idx < focusedStepIdx;
                  const prevSection = idx > 0 ? version.steps[idx - 1]?.section : undefined;
                  const showSection = Boolean(step.section && step.section !== prevSection);

                  return (
                    <li key={idx} className="space-y-1.5">
                      {showSection && (
                        <p className="text-xs font-semibold uppercase tracking-wider text-stone-400 pt-2 px-1">
                          {step.section}
                        </p>
                      )}
                      <button
                        type="button"
                        aria-current={isFocused ? 'step' : undefined}
                        data-step-state={
                          isFocused ? 'active' : isPrior ? 'prior' : 'upcoming'
                        }
                        onClick={() => setFocusedStepIdx(idx)}
                        className={`w-full text-left p-5 rounded-2xl border transition-all cursor-pointer flex gap-4 items-start ${
                          isFocused
                            ? 'bg-white border-amber-500 ring-2 ring-amber-200 shadow-xs text-stone-950'
                            : isPrior
                            ? 'bg-white/50 border-stone-200/70 text-stone-400 opacity-75'
                            : 'bg-white/80 border-stone-200 text-stone-700 hover:border-stone-300'
                        }`}
                      >
                        <span
                          className={`w-8 h-8 rounded-full flex items-center justify-center font-bold text-sm shrink-0 tabular-nums ${
                            isFocused
                              ? 'bg-amber-600 text-white'
                              : isPrior
                              ? 'bg-emerald-100 text-emerald-700'
                              : 'bg-stone-100 text-stone-500'
                          }`}
                        >
                          {isPrior ? <Check className="w-4 h-4" /> : idx + 1}
                        </span>
                        <span className="text-lg sm:text-xl leading-relaxed font-medium">
                          {step.text}
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ol>
            )}

            {version.notes && (
              <div className="bg-amber-50/60 border border-amber-200/70 rounded-2xl p-4 space-y-1">
                <h3 className="text-xs font-bold uppercase tracking-wider text-amber-900">
                  Cook Notes
                </h3>
                <p className="text-sm text-stone-700 whitespace-pre-wrap">{version.notes}</p>
              </div>
            )}
          </div>

          {/* Finish & Mark Cooked Action */}
          <div className="pt-4 border-t border-stone-200/80">
            {!finishOpen ? (
              <div className="flex justify-end">
                <button
                  type="button"
                  onClick={() => setFinishOpen(true)}
                  className="px-6 py-3.5 rounded-2xl bg-emerald-600 text-white font-semibold text-base inline-flex items-center gap-2 hover:bg-emerald-700 transition-colors cursor-pointer"
                >
                  <CheckCircle2 className="w-5 h-5" />
                  Finish & Log Cooked
                </button>
              </div>
            ) : (
              <form
                onSubmit={handleFinishCook}
                aria-label="Finish and log cooked meal"
                className="bg-white rounded-2xl p-5 ring-1 ring-stone-200/80 space-y-4"
              >
                <div className="flex items-center justify-between">
                  <h3 className="text-sm font-semibold text-stone-900">
                    Log Cooked Meal Entry
                  </h3>
                  <span className="text-xs text-stone-500">
                    {plannedMeal ? `Planned for ${plannedMeal.meal_date}` : 'Logging for today'}
                  </span>
                </div>

                {submitError && (
                  <div
                    role="alert"
                    className="rounded-xl bg-red-50 border border-red-200 px-3.5 py-2.5 text-xs text-red-800"
                  >
                    {submitError}
                  </div>
                )}

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <div className="sm:col-span-2">
                    <label
                      htmlFor="cook-mode-notes"
                      className="block text-xs font-medium text-stone-600 mb-1"
                    >
                      Cook notes (optional)
                    </label>
                    <input
                      id="cook-mode-notes"
                      type="text"
                      value={cookNotes}
                      onChange={(e) => setCookNotes(e.target.value)}
                      placeholder="How did it turn out? Any tweaks?"
                      className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
                    />
                  </div>

                  <div>
                    <label
                      htmlFor="cook-mode-cooked-by"
                      className="block text-xs font-medium text-stone-600 mb-1"
                    >
                      Cooked by
                    </label>
                    <input
                      id="cook-mode-cooked-by"
                      type="text"
                      value={cookedBy}
                      onChange={(e) => {
                        cookedByTouchedRef.current = true;
                        setCookedBy(e.target.value);
                      }}
                      placeholder="Your name"
                      className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
                    />
                  </div>
                </div>

                <div className="flex justify-end gap-2 pt-1">
                  <button
                    type="button"
                    disabled={submittingCook}
                    onClick={() => setFinishOpen(false)}
                    className="rounded-full px-4 py-2 text-xs font-medium text-stone-600 hover:bg-stone-100 cursor-pointer"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={submittingCook}
                    className="inline-flex items-center gap-1.5 rounded-full bg-emerald-600 px-5 py-2 text-xs font-semibold text-white hover:bg-emerald-700 disabled:opacity-50 cursor-pointer"
                  >
                    <CheckCircle2 className="w-4 h-4" />
                    {submittingCook ? 'Logging...' : 'Confirm & Mark Cooked'}
                  </button>
                </div>
              </form>
            )}
          </div>
        </main>
      </div>
    </div>
  );
}
