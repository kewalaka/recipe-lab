import { FormEvent, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  FileText,
  Link2,
  Loader2,
  Pin,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
} from 'lucide-react';
import {
  createRecipe,
  ImportDraft,
  importRecipe,
  Recipe,
  SourceKind,
} from '../api';
import { InlineTagEditor } from './InlineTagEditor';

interface QuickImportViewProps {
  onRecipeSaved: (recipe: Recipe) => void;
  onManualEntry: () => void;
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

export function QuickImportView({ onRecipeSaved, onManualEntry }: QuickImportViewProps) {
  // Capture inputs
  const [urlInput, setUrlInput] = useState('');
  const [textInput, setTextInput] = useState('');
  const [extracting, setExtracting] = useState(false);
  const [retryingSmarter, setRetryingSmarter] = useState(false);
  const [extractError, setExtractError] = useState<string | null>(null);

  // Ephemeral review state (populated after POST /api/import)
  const [hasDraft, setHasDraft] = useState(false);
  const [rawSource, setRawSource] = useState('');
  const [retriedSmarterPass, setRetriedSmarterPass] = useState(false);
  const [sourceDrawerOpen, setSourceDrawerOpen] = useState(false);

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

  const populateDraft = (draft: ImportDraft, raw: string, retried: boolean) => {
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
        : urlInput.trim()
          ? [{ kind: 'url', label: 'Web Import', url: urlInput.trim() }]
          : []
    );
    setRawSource(raw || '');
    setRetriedSmarterPass(Boolean(retried));
    setSourceDrawerOpen(false);
    setHasDraft(true);
    setSaveError(null);
  };

  const runExtraction = async (retrySmarter: boolean) => {
    const trimmedUrl = urlInput.trim();
    const trimmedText = textInput.trim();
    if (!trimmedUrl && !trimmedText) {
      setExtractError('Paste a recipe URL or recipe text to get started.');
      return;
    }

    setExtracting(true);
    setRetryingSmarter(retrySmarter);
    setExtractError(null);
    try {
      const res = await importRecipe({
        url: trimmedUrl || undefined,
        text: trimmedUrl ? undefined : trimmedText,
        retry_smarter: retrySmarter,
      });
      populateDraft(res.draft, res.raw_source, res.retried_smarter_pass);
    } catch (err: unknown) {
      setExtractError(
        err instanceof Error ? err.message : 'Could not extract a recipe from that source.'
      );
    } finally {
      setExtracting(false);
      setRetryingSmarter(false);
    }
  };

  const handleExtractSubmit = async (e: FormEvent) => {
    e.preventDefault();
    await runExtraction(false);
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
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-stone-900">Quick Import</h1>
          <p className="text-sm text-stone-500">
            Paste a recipe link or raw text — measurements and terms are converted to NZ/UK metric for review before saving.
          </p>
        </div>
        <button
          type="button"
          onClick={onManualEntry}
          className="inline-flex items-center gap-1.5 rounded-full border border-stone-200 bg-white px-4 py-2 text-xs font-medium text-stone-700 hover:bg-stone-100 cursor-pointer"
        >
          <Plus className="w-3.5 h-3.5" />
          Blank Recipe Form
        </button>
      </div>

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
            <label
              htmlFor="import-text-input"
              className="inline-flex items-center gap-1.5 text-sm font-medium text-stone-700 mb-1.5"
            >
              <FileText className="w-4 h-4 text-stone-400" />
              Paste recipe text
            </label>
            <textarea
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
              {retryingSmarter
                ? 'Taking a closer look at the recipe structure…'
                : 'Reading recipe and converting measurements to NZ/UK metric…'}
            </div>
          ) : (
            <span className="text-xs text-stone-400">
              Nothing is saved to your Library until you review and confirm.
            </span>
          )}

          <button
            type="submit"
            disabled={extracting || (!urlInput.trim() && !textInput.trim())}
            className="inline-flex items-center gap-2 rounded-full bg-stone-900 px-5 py-2.5 text-sm font-medium text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
          >
            <Sparkles className="w-4 h-4" />
            {extracting ? 'Extracting…' : 'Extract Recipe'}
          </button>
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

            <button
              type="button"
              disabled={extracting}
              onClick={() => void runExtraction(true)}
              className="inline-flex items-center gap-1.5 rounded-full border border-stone-200 px-3.5 py-1.5 text-xs font-medium text-stone-700 hover:bg-stone-50 disabled:opacity-50 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${extracting ? 'animate-spin' : ''}`} />
              Try again
            </button>
          </div>

          {saveError && (
            <div
              role="alert"
              className="rounded-xl bg-red-50 border border-red-200 px-4 py-3 text-sm text-red-800"
            >
              {saveError}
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
