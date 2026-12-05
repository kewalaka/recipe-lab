import { FormEvent, useRef, useState } from 'react';
import {
  AlertTriangle,
  Archive,
  ArrowLeft,
  ChevronDown,
  ChevronRight,
  Copy,
  ExternalLink,
  FileText,
  Image as ImageIcon,
  Link2,
  Loader2,
  Pin,
  RefreshCw,
  ShieldAlert,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import {
  createRecipe,
  DuplicateRecipeMatch,
  ImportDraft,
  importRecipe,
  ImportSourceDraft,
  Recipe,
  SourceKind,
} from '../api';
import { InlineTagEditor } from './InlineTagEditor';

interface QuickImportViewProps {
  onRecipeSaved: (recipe: Recipe) => void;
  onOpenRecipe?: (id: string) => void;
  onBack?: () => void;
}

interface EditableIngredientRow {
  group: string;
  qty: string;
  unit: string;
  item: string;
  note: string;
  original_text: string;
}

interface EditableStepRow {
  section: string;
  text: string;
}

interface EditableSourceRow {
  kind: SourceKind;
  label: string;
  url: string;
  canonical_url?: string;
}

interface ExtractionRunOptions {
  retrySmarter?: boolean;
  ignoreDuplicate?: boolean;
  tryWayback?: boolean;
  overrideUrl?: string;
}

export function QuickImportView({
  onRecipeSaved,
  onOpenRecipe,
  onBack,
}: QuickImportViewProps) {
  const textInputRef = useRef<HTMLTextAreaElement | null>(null);

  // Capture inputs
  const [urlInput, setUrlInput] = useState('');
  const [textInput, setTextInput] = useState('');
  const [attachedSource, setAttachedSource] = useState<ImportSourceDraft | null>(null);
  const [extracting, setExtracting] = useState(false);
  const [retryingSmarter, setRetryingSmarter] = useState(false);
  const [tryingWayback, setTryingWayback] = useState(false);
  const [extractError, setExtractError] = useState<string | null>(null);

  // Discriminated non-ok outcome banners
  const [duplicateMatch, setDuplicateMatch] = useState<DuplicateRecipeMatch | null>(null);
  const [deadOutcome, setDeadOutcome] = useState<{
    url: string;
    reason: string;
    canTryWayback: boolean;
  } | null>(null);
  const [blockedNotice, setBlockedNotice] = useState<{
    url: string;
    reason: string;
  } | null>(null);
  const [notRecipeOutcome, setNotRecipeOutcome] = useState<{
    url?: string;
    reason: string;
    attachedSource?: ImportSourceDraft;
  } | null>(null);

  // Ephemeral review state (populated after POST /api/import returns status="ok")
  const [hasDraft, setHasDraft] = useState(false);
  const [rawSource, setRawSource] = useState('');
  const [retriedSmarterPass, setRetriedSmarterPass] = useState(false);
  const [possibleDuplicate, setPossibleDuplicate] = useState<DuplicateRecipeMatch | null>(null);
  const [candidateImageUrl, setCandidateImageUrl] = useState('');
  const [keepCandidateImage, setKeepCandidateImage] = useState(true);
  const [sourceDrawerOpen, setSourceDrawerOpen] = useState(false);
  const [lastDraftOptions, setLastDraftOptions] = useState<ExtractionRunOptions>({});

  // Editable draft fields
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [servings, setServings] = useState('4');
  const [servingsUnit, setServingsUnit] = useState('servings');
  const [prepTimeMin, setPrepTimeMin] = useState('');
  const [cookTimeMin, setCookTimeMin] = useState('');
  const [tags, setTags] = useState<string[]>([]);
  const [ingredients, setIngredients] = useState<EditableIngredientRow[]>([]);
  const [steps, setSteps] = useState<EditableStepRow[]>([]);
  const [notes, setNotes] = useState('');
  const [sources, setSources] = useState<EditableSourceRow[]>([]);
  const [pinToCookNext, setPinToCookNext] = useState(false);

  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);

  const clearOutcomeBanners = () => {
    setDuplicateMatch(null);
    setDeadOutcome(null);
    setBlockedNotice(null);
    setNotRecipeOutcome(null);
  };

  const switchToPasteWithSource = (source?: ImportSourceDraft | null, fallbackUrl?: string) => {
    const resolvedSource: ImportSourceDraft | null =
      source ||
      (fallbackUrl
        ? {
            kind: 'url',
            label: 'Web Import',
            url: fallbackUrl,
          }
        : null);
    if (resolvedSource) {
      setAttachedSource(resolvedSource);
    }
    setUrlInput('');
    setTimeout(() => {
      textInputRef.current?.focus();
    }, 0);
  };

  const populateDraft = (
    draft: ImportDraft,
    raw: string,
    retried: boolean,
    possibleDup: DuplicateRecipeMatch | null
  ) => {
    setTitle(draft.title || '');
    setDescription(draft.description || '');
    setServings(String(draft.servings > 0 ? draft.servings : 4));
    setServingsUnit(draft.servings_unit || 'servings');
    setPrepTimeMin(draft.prep_time_min != null ? String(draft.prep_time_min) : '');
    setCookTimeMin(draft.cook_time_min != null ? String(draft.cook_time_min) : '');
    setTags(draft.tags || []);
    setIngredients(
      draft.ingredients && draft.ingredients.length > 0
        ? draft.ingredients.map((ing) => ({
            group: ing.group || '',
            qty: ing.qty != null ? String(ing.qty) : '',
            unit: ing.unit || '',
            item: ing.item || '',
            note: ing.note || '',
            original_text: ing.original_text || '',
          }))
        : [{ group: '', qty: '', unit: '', item: '', note: '', original_text: '' }]
    );
    setSteps(
      draft.steps && draft.steps.length > 0
        ? draft.steps.map((s) => ({
            section: s.section || '',
            text: s.text,
          }))
        : [{ section: '', text: '' }]
    );
    setNotes(draft.notes || '');
    setSources(
      draft.sources && draft.sources.length > 0
        ? draft.sources.map((src) => ({
            kind: src.kind,
            label: src.label,
            url: src.url,
            canonical_url: src.canonical_url,
          }))
        : attachedSource
          ? [attachedSource]
          : urlInput.trim()
            ? [{ kind: 'url', label: 'Web Import', url: urlInput.trim() }]
            : []
    );
    setRawSource(raw || '');
    setRetriedSmarterPass(Boolean(retried));
    setPossibleDuplicate(possibleDup || null);
    const nextCandidateImg = (draft.candidate_image_url || '').trim();
    setCandidateImageUrl(nextCandidateImg);
    setKeepCandidateImage(Boolean(nextCandidateImg));
    setSourceDrawerOpen(false);
    setHasDraft(true);
    setSaveError(null);
  };

  const startBlankDraft = (initialSource?: ImportSourceDraft | null) => {
    clearOutcomeBanners();
    setExtractError(null);
    const fallbackUrl = urlInput.trim();
    const sourceToUse: ImportSourceDraft | null =
      initialSource ??
      attachedSource ??
      (fallbackUrl ? { kind: 'url', label: 'Web Import', url: fallbackUrl } : null);
    populateDraft(
      {
        title: '',
        description: '',
        servings: 4,
        servings_unit: 'servings',
        prep_time_min: null,
        cook_time_min: null,
        ingredients: [],
        steps: [],
        notes: '',
        tags: [],
        sources: sourceToUse ? [sourceToUse] : [],
      },
      textInput.trim(),
      false,
      null
    );
    setLastDraftOptions({});
  };

  const runExtraction = async (options: ExtractionRunOptions = {}) => {
    const retrySmarter = Boolean(options.retrySmarter);
    const ignoreDuplicate = Boolean(options.ignoreDuplicate);
    const tryWayback = Boolean(options.tryWayback);
    const trimmedUrl = (options.overrideUrl ?? urlInput).trim();
    const trimmedText = textInput.trim();

    const useTextExtraction = Boolean(trimmedText) && (!trimmedUrl || Boolean(attachedSource));

    if (!trimmedUrl && !trimmedText) {
      setExtractError('Paste a recipe URL or recipe text to get started.');
      return;
    }

    setExtracting(true);
    setRetryingSmarter(retrySmarter);
    setTryingWayback(tryWayback);
    setExtractError(null);
    if (!useTextExtraction) {
      clearOutcomeBanners();
    } else {
      setDuplicateMatch(null);
      setDeadOutcome(null);
      setNotRecipeOutcome(null);
    }

    try {
      const res = await importRecipe({
        url: useTextExtraction ? undefined : trimmedUrl || undefined,
        text: useTextExtraction ? trimmedText : undefined,
        retry_smarter: retrySmarter || undefined,
        ignore_duplicate: ignoreDuplicate || undefined,
        try_wayback: tryWayback || undefined,
        attached_source: useTextExtraction && attachedSource ? attachedSource : undefined,
      });

      switch (res.status) {
        case 'ok':
          clearOutcomeBanners();
          setLastDraftOptions({
            ignoreDuplicate: ignoreDuplicate || undefined,
            tryWayback: tryWayback || undefined,
            overrideUrl: options.overrideUrl,
          });
          populateDraft(
            res.draft,
            res.raw_source,
            res.retried_smarter_pass,
            res.possible_duplicate
          );
          break;
        case 'duplicate':
          setHasDraft(false);
          setDuplicateMatch(res.existing_recipe);
          break;
        case 'dead':
          setHasDraft(false);
          setDeadOutcome({
            url: res.url || trimmedUrl,
            reason: res.reason,
            canTryWayback: res.can_try_wayback,
          });
          break;
        case 'blocked':
          setHasDraft(false);
          setBlockedNotice({
            url: res.url || trimmedUrl,
            reason: res.reason,
          });
          switchToPasteWithSource(res.attached_source, res.url || trimmedUrl);
          break;
        case 'not_recipe':
          setHasDraft(false);
          setNotRecipeOutcome({
            url: res.url,
            reason: res.reason,
            attachedSource: res.attached_source,
          });
          break;
      }
    } catch (err: unknown) {
      setExtractError(
        err instanceof Error ? err.message : 'Could not extract a recipe from that source.'
      );
    } finally {
      setExtracting(false);
      setRetryingSmarter(false);
      setTryingWayback(false);
    }
  };

  const handleExtractSubmit = async (e: FormEvent) => {
    e.preventDefault();
    await runExtraction();
  };

  const handleSaveDraft = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setSaveError(null);
    try {
      const parsedServings = servings.trim() ? Number(servings) : 4;
      const parsedPrep = prepTimeMin.trim() ? Number(prepTimeMin) : null;
      const parsedCook = cookTimeMin.trim() ? Number(cookTimeMin) : null;

      const cleanIngredients = ingredients
        .filter((ing) => ing.item.trim() !== '')
        .map((ing) => ({
          group: ing.group.trim() || undefined,
          qty: ing.qty.trim() ? Number(ing.qty) : undefined,
          unit: ing.unit.trim() || undefined,
          item: ing.item.trim(),
          note: ing.note.trim() || undefined,
          original_text: ing.original_text.trim() || undefined,
        }));

      const cleanSteps = steps
        .filter((step) => step.text.trim() !== '')
        .map((step) => ({
          ...(step.section.trim() ? { section: step.section.trim() } : {}),
          text: step.text.trim(),
        }));

      const cleanSources = sources
        .filter((s) => s.label.trim() !== '')
        .map((s) => ({
          kind: s.kind,
          label: s.label.trim(),
          url: s.url.trim(),
          ...(s.canonical_url ? { canonical_url: s.canonical_url } : {}),
        }));

      const created = await createRecipe({
        title: title.trim(),
        description: description.trim(),
        servings: parsedServings,
        servings_unit: servingsUnit.trim() || 'servings',
        prep_time_min: parsedPrep,
        cook_time_min: parsedCook,
        ingredients: cleanIngredients,
        steps: cleanSteps,
        notes: notes.trim(),
        sources: cleanSources,
        tags,
        in_cook_next: pinToCookNext,
        ...(keepCandidateImage && candidateImageUrl
          ? { candidate_image_url: candidateImageUrl }
          : {}),
      });

      onRecipeSaved(created);
    } catch (err: unknown) {
      setSaveError(err instanceof Error ? err.message : 'Failed to save recipe');
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="space-y-6">
      <div className="space-y-2">
        {onBack && (
          <button
            type="button"
            onClick={onBack}
            className="inline-flex items-center gap-1.5 text-sm font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
          >
            <ArrowLeft className="w-4 h-4" />
            Back to Library
          </button>
        )}
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-stone-900">Quick Import</h1>
          <p className="text-sm text-stone-500">
            Paste a recipe link or raw text — measurements and terms are converted to NZ/UK metric for review before saving.
          </p>
        </div>
      </div>

      {/* Stage 1 Pre-Fetch Duplicate Card */}
      {duplicateMatch && (
        <div
          data-testid="import-duplicate-banner"
          role="region"
          aria-label="Duplicate recipe found"
          className="rounded-2xl border border-amber-200 bg-amber-50/90 p-5 space-y-3"
        >
          <div className="flex items-start gap-3">
            <Copy className="w-5 h-5 text-amber-700 shrink-0 mt-0.5" />
            <div className="space-y-1">
              <h2 className="text-sm font-semibold text-amber-950">
                Already in your Library
              </h2>
              <p className="text-sm text-amber-900">
                This URL matches{' '}
                <span className="font-semibold">{duplicateMatch.title}</span>.
              </p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2.5 pl-8">
            {onOpenRecipe && (
              <button
                type="button"
                onClick={() => onOpenRecipe(duplicateMatch.id)}
                className="inline-flex items-center gap-1.5 rounded-full bg-stone-900 px-4 py-2 text-xs font-semibold text-white hover:bg-stone-800 cursor-pointer"
              >
                <ExternalLink className="w-3.5 h-3.5" />
                Open existing recipe
              </button>
            )}
            <button
              type="button"
              disabled={extracting}
              onClick={() => void runExtraction({ ignoreDuplicate: true })}
              className="inline-flex items-center gap-1.5 rounded-full border border-amber-300 bg-white px-4 py-2 text-xs font-semibold text-amber-950 hover:bg-amber-100/60 disabled:opacity-50 cursor-pointer"
            >
              Import anyway
            </button>
          </div>
        </div>
      )}

      {/* Dead Link / Soft-Dead Redirect Card with Wayback Recovery */}
      {deadOutcome && (
        <div
          data-testid="import-dead-banner"
          role="region"
          aria-label="Dead recipe link"
          className="rounded-2xl border border-stone-200 bg-white p-5 ring-1 ring-stone-200/80 space-y-3"
        >
          <div className="flex items-start gap-3">
            <AlertTriangle className="w-5 h-5 text-amber-600 shrink-0 mt-0.5" />
            <div className="space-y-1">
              <h2 className="text-sm font-semibold text-stone-900">
                Recipe page unavailable
              </h2>
              <p className="text-sm text-stone-600">{deadOutcome.reason}</p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2.5 pl-8">
            {deadOutcome.canTryWayback && (
              <button
                type="button"
                disabled={extracting}
                onClick={() =>
                  void runExtraction({
                    tryWayback: true,
                    overrideUrl: deadOutcome.url,
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-full bg-stone-900 px-4 py-2 text-xs font-semibold text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
              >
                <Archive className="w-3.5 h-3.5" />
                Try Wayback Machine
              </button>
            )}
            <button
              type="button"
              onClick={() => {
                setDeadOutcome(null);
                switchToPasteWithSource(null, deadOutcome.url);
              }}
              className="inline-flex items-center gap-1.5 rounded-full border border-stone-200 bg-white px-4 py-2 text-xs font-semibold text-stone-700 hover:bg-stone-50 cursor-pointer"
            >
              <FileText className="w-3.5 h-3.5" />
              Paste recipe text
            </button>
          </div>
        </div>
      )}

      {/* Blocked Site Banner (auto-switched to Paste recipe text with pre-attached Source) */}
      {blockedNotice && (
        <div
          data-testid="import-blocked-banner"
          role="region"
          aria-label="Site blocked automated fetch"
          className="rounded-2xl border border-amber-200 bg-amber-50/90 p-5 space-y-2"
        >
          <div className="flex items-start gap-3">
            <ShieldAlert className="w-5 h-5 text-amber-700 shrink-0 mt-0.5" />
            <div className="space-y-1">
              <h2 className="text-sm font-semibold text-amber-950">
                Site blocked automated fetch — paste the recipe text below
              </h2>
              <p className="text-sm text-amber-900">{blockedNotice.reason}</p>
              <p className="text-xs text-amber-800">
                Original link attached as a Source: <span className="font-medium">{blockedNotice.url}</span>
              </p>
            </div>
          </div>
        </div>
      )}

      {/* Not a Recipe Card */}
      {notRecipeOutcome && (
        <div
          data-testid="import-not-recipe-banner"
          role="region"
          aria-label="Not a recipe"
          className="rounded-2xl border border-stone-200 bg-white p-5 ring-1 ring-stone-200/80 space-y-3"
        >
          <div className="flex items-start gap-3">
            <AlertTriangle className="w-5 h-5 text-stone-600 shrink-0 mt-0.5" />
            <div className="space-y-1">
              <h2 className="text-sm font-semibold text-stone-900">
                Doesn&apos;t look like a recipe
              </h2>
              <p className="text-sm text-stone-600">{notRecipeOutcome.reason}</p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2.5 pl-8">
            <button
              type="button"
              onClick={() => {
                const src = notRecipeOutcome.attachedSource;
                const url = notRecipeOutcome.url;
                setNotRecipeOutcome(null);
                switchToPasteWithSource(src, url);
              }}
              className="inline-flex items-center gap-1.5 rounded-full bg-stone-900 px-4 py-2 text-xs font-semibold text-white hover:bg-stone-800 cursor-pointer"
            >
              <FileText className="w-3.5 h-3.5" />
              Paste recipe text
            </button>
            <button
              type="button"
              disabled={extracting}
              onClick={() =>
                void runExtraction({
                  retrySmarter: true,
                  ignoreDuplicate: true,
                  overrideUrl: notRecipeOutcome.url || undefined,
                })
              }
              className="inline-flex items-center gap-1.5 rounded-full border border-stone-200 bg-white px-4 py-2 text-xs font-semibold text-stone-700 hover:bg-stone-50 disabled:opacity-50 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${extracting ? 'animate-spin' : ''}`} />
              Try again
            </button>
            <button
              type="button"
              onClick={() =>
                startBlankDraft(
                  notRecipeOutcome.attachedSource ||
                    (notRecipeOutcome.url
                      ? { kind: 'url', label: 'Web Import', url: notRecipeOutcome.url }
                      : null)
                )
              }
              className="inline-flex items-center gap-1.5 rounded-full border border-stone-200 bg-white px-4 py-2 text-xs font-semibold text-stone-700 hover:bg-stone-50 cursor-pointer"
            >
              Enter manually
            </button>
          </div>
        </div>
      )}

      {/* Capture Input Card */}
      <form
        onSubmit={handleExtractSubmit}
        aria-label="Import recipe source"
        className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 space-y-4"
      >
        {extractError && (
          <div
            role="alert"
            className="rounded-xl bg-red-50 border border-red-200 px-4 py-3 text-sm text-red-800"
          >
            {extractError}
          </div>
        )}

        <div className="space-y-4">
          <div>
            <label
              htmlFor="import-url-input"
              className="inline-flex items-center gap-1.5 text-sm font-medium text-stone-700 mb-1.5"
            >
              <Link2 className="w-4 h-4 text-stone-400" />
              Recipe URL
            </label>
            <input
              id="import-url-input"
              type="url"
              value={urlInput}
              disabled={extracting}
              onChange={(e) => {
                setUrlInput(e.target.value);
                if (extractError) setExtractError(null);
                if (e.target.value.trim()) {
                  setAttachedSource(null);
                  setBlockedNotice(null);
                }
              }}
              placeholder="https://example.com/recipes/crispy-potatoes"
              className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15 disabled:bg-stone-50"
            />
          </div>

          <div className="relative flex items-center py-0.5">
            <div className="flex-grow border-t border-stone-200/80" />
            <span className="flex-shrink mx-3 text-xs font-medium uppercase tracking-wider text-stone-400">
              or paste text
            </span>
            <div className="flex-grow border-t border-stone-200/80" />
          </div>

          <div>
            <div className="flex flex-wrap items-center justify-between gap-2 mb-1.5">
              <label
                htmlFor="import-text-input"
                className="inline-flex items-center gap-1.5 text-sm font-medium text-stone-700"
              >
                <FileText className="w-4 h-4 text-stone-400" />
                Paste recipe text
              </label>

              {attachedSource && (
                <span
                  data-testid="attached-source-pill"
                  className="inline-flex items-center gap-1.5 rounded-full bg-stone-100 px-3 py-1 text-xs font-medium text-stone-700"
                >
                  <Link2 className="w-3 h-3 text-stone-500" />
                  Source attached: {attachedSource.label} ({attachedSource.url})
                  <button
                    type="button"
                    aria-label="Remove attached source"
                    onClick={() => setAttachedSource(null)}
                    className="text-stone-400 hover:text-stone-700 cursor-pointer"
                  >
                    <X className="w-3.5 h-3.5" />
                  </button>
                </span>
              )}
            </div>
            <textarea
              ref={textInputRef}
              id="import-text-input"
              rows={6}
              value={textInput}
              disabled={extracting}
              onChange={(e) => {
                setTextInput(e.target.value);
                if (extractError) setExtractError(null);
              }}
              placeholder="Paste a recipe from a message, note, or cookbook..."
              className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15 disabled:bg-stone-50"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
          {extracting ? (
            <div
              role="status"
              aria-live="polite"
              className="inline-flex items-center gap-2 text-sm font-medium text-stone-600"
            >
              <Loader2 className="w-4 h-4 animate-spin text-stone-900" />
              {tryingWayback
                ? 'Checking the Wayback Machine for an archived snapshot…'
                : retryingSmarter
                  ? 'Taking a closer look at the recipe structure…'
                  : 'Reading recipe and converting measurements to NZ/UK metric…'}
            </div>
          ) : (
            <span className="text-xs text-stone-400">
              Nothing is saved to your Library until you review and confirm.
            </span>
          )}

          <div className="flex flex-wrap items-center gap-2.5">
            <button
              type="button"
              disabled={extracting}
              onClick={() => startBlankDraft()}
              className="inline-flex items-center gap-1.5 rounded-full border border-stone-200 px-4 py-2.5 text-sm font-medium text-stone-700 hover:bg-stone-50 disabled:opacity-50 cursor-pointer"
            >
              Enter manually
            </button>
            <button
              type="submit"
              disabled={extracting || (!urlInput.trim() && !textInput.trim())}
              className="inline-flex items-center gap-2 rounded-full bg-stone-900 px-5 py-2.5 text-sm font-medium text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
            >
              <Sparkles className="w-4 h-4" />
              {extracting ? 'Extracting…' : 'Extract Recipe'}
            </button>
          </div>
        </div>
      </form>

      {/* Ephemeral Draft Review Studio */}
      {hasDraft && (
        <form
          onSubmit={handleSaveDraft}
          aria-label="Review imported recipe"
          className="bg-white rounded-2xl p-6 sm:p-8 ring-1 ring-stone-200/80 space-y-6"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-stone-100 pb-4">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-xs font-semibold uppercase tracking-wider px-2.5 py-1 rounded-full bg-amber-100 text-amber-900">
                Draft Review · Starts Untried
              </span>
              {retriedSmarterPass && (
                <span className="text-xs font-medium px-2.5 py-1 rounded-full bg-stone-100 text-stone-700">
                  Took a closer second pass to structure this recipe
                </span>
              )}
            </div>

            {Boolean(
              rawSource || urlInput.trim() || textInput.trim() || lastDraftOptions.overrideUrl
            ) && (
              <button
                type="button"
                disabled={extracting}
                onClick={() =>
                  void runExtraction({
                    ...lastDraftOptions,
                    retrySmarter: true,
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-full border border-stone-200 px-3.5 py-1.5 text-xs font-medium text-stone-700 hover:bg-stone-50 disabled:opacity-50 cursor-pointer"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${extracting ? 'animate-spin' : ''}`} />
                Try again
              </button>
            )}
          </div>

          {/* Stage 2 Post-Extract Non-Blocking Possible Duplicate Warning */}
          {possibleDuplicate && (
            <div
              data-testid="possible-duplicate-banner"
              role="status"
              className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50/80 px-4 py-3 text-sm text-amber-950"
            >
              <div className="flex items-center gap-2">
                <AlertTriangle className="w-4 h-4 text-amber-700 shrink-0" />
                <span>
                  Possible duplicate: <span className="font-semibold">{possibleDuplicate.title}</span> is already in your Library.
                </span>
              </div>
              {onOpenRecipe && (
                <button
                  type="button"
                  onClick={() => onOpenRecipe(possibleDuplicate.id)}
                  className="inline-flex items-center gap-1 text-xs font-semibold text-amber-950 underline hover:text-amber-800 cursor-pointer"
                >
                  View existing recipe
                  <ExternalLink className="w-3 h-3" />
                </button>
              )}
            </div>
          )}

          {saveError && (
            <div
              role="alert"
              className="rounded-xl bg-red-50 border border-red-200 px-4 py-3 text-sm text-red-800"
            >
              {saveError}
            </div>
          )}

          {/* Candidate Hero Photo Preview & Keep/Discard Toggle */}
          {candidateImageUrl && (
            <div
              data-testid="candidate-hero-photo"
              className="rounded-xl border border-stone-200/80 bg-stone-50/60 p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-4"
            >
              <div className="flex items-center gap-3.5">
                {keepCandidateImage ? (
                  <img
                    src={candidateImageUrl}
                    alt="Candidate hero preview"
                    className="w-20 h-14 object-cover rounded-lg border border-stone-200 bg-stone-100 shrink-0"
                  />
                ) : (
                  <div className="w-20 h-14 rounded-lg border border-dashed border-stone-300 bg-stone-100 flex items-center justify-center text-stone-400 shrink-0">
                    <ImageIcon className="w-5 h-5" />
                  </div>
                )}
                <div className="space-y-0.5 min-w-0">
                  <p className="text-sm font-medium text-stone-800">
                    {keepCandidateImage ? 'Hero photo from source' : 'Hero photo discarded'}
                  </p>
                  <p className="text-xs text-stone-500 truncate max-w-md">
                    {keepCandidateImage
                      ? 'Downloaded and resized when you save this recipe.'
                      : 'This recipe will be saved without the source photo.'}
                  </p>
                </div>
              </div>
              <button
                type="button"
                data-testid="toggle-candidate-image"
                aria-pressed={keepCandidateImage}
                onClick={() => setKeepCandidateImage((prev) => !prev)}
                className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold border transition-colors cursor-pointer shrink-0 ${
                  keepCandidateImage
                    ? 'border-stone-200 bg-white text-stone-700 hover:bg-stone-100'
                    : 'border-stone-900 bg-stone-900 text-white hover:bg-stone-800'
                }`}
              >
                <ImageIcon className="w-3.5 h-3.5" />
                {keepCandidateImage ? 'Discard photo' : 'Keep photo'}
              </button>
            </div>
          )}

          {/* Core Metadata */}
          <div className="space-y-4">
            <div>
              <label htmlFor="import-title" className="block text-sm font-medium text-stone-700 mb-1">
                Title
              </label>
              <input
                id="import-title"
                type="text"
                required
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm font-medium focus:outline-none focus:ring-2 focus:ring-stone-900/15"
              />
            </div>

            <div>
              <label htmlFor="import-description" className="block text-sm font-medium text-stone-700 mb-1">
                Description
              </label>
              <textarea
                id="import-description"
                rows={2}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
              />
            </div>

            <div className="space-y-1.5">
              <span className="block text-xs font-medium text-stone-600">Suggested Tags</span>
              <InlineTagEditor
                tags={tags}
                saving={saving}
                onChangeTags={async (nextTags) => {
                  setTags(nextTags);
                }}
              />
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <div>
                <label htmlFor="import-servings" className="block text-xs font-medium text-stone-600 mb-1">
                  Servings
                </label>
                <input
                  id="import-servings"
                  type="number"
                  step="any"
                  min="0"
                  value={servings}
                  onChange={(e) => setServings(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label htmlFor="import-servings-unit" className="block text-xs font-medium text-stone-600 mb-1">
                  Unit
                </label>
                <input
                  id="import-servings-unit"
                  type="text"
                  value={servingsUnit}
                  onChange={(e) => setServingsUnit(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label htmlFor="import-prep" className="block text-xs font-medium text-stone-600 mb-1">
                  Prep (min)
                </label>
                <input
                  id="import-prep"
                  type="number"
                  min="0"
                  value={prepTimeMin}
                  onChange={(e) => setPrepTimeMin(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label htmlFor="import-cook" className="block text-xs font-medium text-stone-600 mb-1">
                  Cook (min)
                </label>
                <input
                  id="import-cook"
                  type="number"
                  min="0"
                  value={cookTimeMin}
                  onChange={(e) => setCookTimeMin(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
              </div>
            </div>
          </div>

          {/* Ingredients with inline muted original_text */}
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-stone-800">Ingredients (NZ/UK Metric)</h2>
              <button
                type="button"
                onClick={() =>
                  setIngredients((prev) => [
                    ...prev,
                    { group: '', qty: '', unit: '', item: '', note: '', original_text: '' },
                  ])
                }
                className="text-xs font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
              >
                + Add ingredient
              </button>
            </div>

            {ingredients.map((ing, idx) => (
              <div key={idx} className="space-y-1">
                <div className="grid grid-cols-12 gap-2 items-center">
                  <input
                    type="number"
                    step="any"
                    aria-label={`Draft ingredient ${idx + 1} quantity`}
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
                    aria-label={`Draft ingredient ${idx + 1} unit`}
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
                    aria-label={`Draft ingredient ${idx + 1} item`}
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
                    aria-label={`Draft ingredient ${idx + 1} note`}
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
                    aria-label={`Remove draft ingredient ${idx + 1}`}
                    onClick={() =>
                      setIngredients((prev) =>
                        prev.length > 1
                          ? prev.filter((_, i) => i !== idx)
                          : [{ group: '', qty: '', unit: '', item: '', note: '', original_text: '' }]
                      )
                    }
                    className="col-span-1 flex justify-center text-stone-400 hover:text-stone-700 cursor-pointer"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
                {ing.original_text && (
                  <p className="text-xs text-stone-400 pl-1">
                    Original: <span className="italic">{ing.original_text}</span>
                  </p>
                )}
              </div>
            ))}
          </div>

          {/* Steps */}
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-stone-800">Steps</h2>
              <button
                type="button"
                onClick={() => setSteps((prev) => [...prev, { section: '', text: '' }])}
                className="text-xs font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
              >
                + Add step
              </button>
            </div>
            {steps.map((stepRow, idx) => (
              <div key={idx} className="space-y-1">
                {stepRow.section && (
                  <p className="text-xs font-semibold uppercase tracking-wider text-stone-500 pl-7">
                    {stepRow.section}
                  </p>
                )}
                <div className="flex gap-2 items-start">
                  <span className="text-xs font-semibold text-stone-400 pt-2.5 w-5 text-right">
                    {idx + 1}.
                  </span>
                  <textarea
                    rows={2}
                    aria-label={`Draft step ${idx + 1}`}
                    value={stepRow.text}
                    onChange={(e) =>
                      setSteps((prev) =>
                        prev.map((s, i) => (i === idx ? { ...s, text: e.target.value } : s))
                      )
                    }
                    className="flex-1 rounded-xl border border-stone-200 px-3 py-2 text-sm"
                  />
                  <button
                    type="button"
                    aria-label={`Remove draft step ${idx + 1}`}
                    onClick={() =>
                      setSteps((prev) =>
                        prev.length > 1 ? prev.filter((_, i) => i !== idx) : [{ section: '', text: '' }]
                      )
                    }
                    className="pt-2.5 text-stone-400 hover:text-stone-700 cursor-pointer"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>

          {/* Notes */}
          <div>
            <label htmlFor="import-notes" className="block text-sm font-medium text-stone-700 mb-1">
              Notes
            </label>
            <textarea
              id="import-notes"
              rows={2}
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              placeholder="Optional cooking or storage notes"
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
                  aria-label={`Draft source ${idx + 1} kind`}
                  value={src.kind}
                  onChange={(e) =>
                    setSources((prev) =>
                      prev.map((row, i) =>
                        i === idx
                          ? { ...row, kind: e.target.value as SourceKind, canonical_url: undefined }
                          : row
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
                  aria-label={`Draft source ${idx + 1} label`}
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
                  aria-label={`Draft source ${idx + 1} URL`}
                  placeholder="https://..."
                  value={src.url}
                  onChange={(e) =>
                    setSources((prev) =>
                      prev.map((row, i) =>
                        i === idx ? { ...row, url: e.target.value, canonical_url: undefined } : row
                      )
                    )
                  }
                  className="col-span-4 rounded-xl border border-stone-200 px-2.5 py-2 text-sm"
                />
                <button
                  type="button"
                  aria-label={`Remove draft source ${idx + 1}`}
                  onClick={() =>
                    setSources((prev) => prev.filter((_, i) => i !== idx))
                  }
                  className="col-span-1 flex justify-center text-stone-400 hover:text-stone-700 cursor-pointer"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>

          {/* Collapsed "View original source" drawer */}
          {rawSource && (
            <div className="rounded-xl border border-stone-200/80 bg-stone-50/70">
              <button
                type="button"
                aria-expanded={sourceDrawerOpen}
                onClick={() => setSourceDrawerOpen((open) => !open)}
                className="w-full flex items-center justify-between px-4 py-3 text-xs font-semibold text-stone-600 hover:text-stone-900 cursor-pointer"
              >
                <span>View original source</span>
                {sourceDrawerOpen ? (
                  <ChevronDown className="w-4 h-4 text-stone-400" />
                ) : (
                  <ChevronRight className="w-4 h-4 text-stone-400" />
                )}
              </button>
              {sourceDrawerOpen && (
                <pre className="px-4 pb-4 pt-1 text-xs text-stone-600 whitespace-pre-wrap break-words max-h-64 overflow-y-auto border-t border-stone-200/60">
                  {rawSource}
                </pre>
              )}
            </div>
          )}

          {/* Save bar with Pin to Cook Next */}
          <div className="flex flex-wrap items-center justify-between gap-4 pt-3 border-t border-stone-100">
            <label className="inline-flex items-center gap-2 text-sm font-medium text-stone-700 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={pinToCookNext}
                onChange={(e) => setPinToCookNext(e.target.checked)}
                className="rounded border-stone-300 text-stone-900 focus:ring-stone-900"
              />
              <Pin className="w-4 h-4 text-stone-500" />
              Pin to Cook Next
            </label>

            <button
              type="submit"
              disabled={saving || !title.trim()}
              className="rounded-full bg-stone-900 px-6 py-2.5 text-sm font-medium text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
            >
              {saving ? 'Saving…' : 'Save to Library'}
            </button>
          </div>
        </form>
      )}
    </section>
  );
}
