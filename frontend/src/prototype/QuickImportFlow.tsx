import { useState } from 'react';
import {
  AlertTriangle,
  Archive,
  Check,
  ChevronDown,
  ChevronUp,
  FileText,
  Image as ImageIcon,
  Link as LinkIcon,
  RefreshCw,
  Sparkles,
  X,
} from 'lucide-react';
import { MOCK_IMPORT_SCENARIOS } from './mockData';
import { usePrototypeStore } from './store';
import type { ImportDraft } from './types';

interface QuickImportFlowProps {
  onDone: (openedRecipeId?: string) => void;
  compact?: boolean;
}

type Stage = 'input' | 'loading' | 'duplicate' | 'dead' | 'blocked' | 'review';

export function QuickImportFlow({ onDone, compact }: QuickImportFlowProps) {
  const { recipes, saveImportedRecipe, selectRecipe } = usePrototypeStore();
  const [mode, setMode] = useState<'url' | 'text'>('url');
  const [urlInput, setUrlInput] = useState('');
  const [textInput, setTextInput] = useState('');
  const [attachedUrl, setAttachedUrl] = useState<string | null>(null);
  const [stage, setStage] = useState<Stage>('input');
  const [statusNote, setStatusNote] = useState('');
  const [duplicateId, setDuplicateId] = useState<string | null>(null);
  const [draft, setDraft] = useState<ImportDraft | null>(null);
  const [showRawSource, setShowRawSource] = useState(false);

  const runImport = (overrideInput?: string, forceText?: boolean) => {
    const val = (overrideInput ?? (forceText || mode === 'text' ? textInput : urlInput)).trim();
    if (!val) return;

    setStage('loading');
    setStatusNote('Reading recipe…');

    window.setTimeout(() => {
      if (forceText || mode === 'text') {
        const firstLine = val.split('\n')[0]?.trim().slice(0, 60) || 'Pasted Recipe';
        setDraft({
          title: firstLine.replace(/^#+\s*/, ''),
          description: 'Extracted from pasted text.',
          servings: 4,
          prepMin: 15,
          cookMin: 25,
          tags: ['imported', 'weeknight'],
          ingredients: [
            { id: 'pt-1', qty: 300, unit: 'g', item: 'spaghetti', originalText: '10 oz spaghetti' },
            { id: 'pt-2', qty: 45, unit: 'g', item: 'unsalted butter', originalText: '3 tbsp butter' },
            { id: 'pt-3', qty: 2, unit: 'tbsp', item: 'white miso paste' },
            { id: 'pt-4', qty: 50, unit: 'g', item: 'parmesan', note: 'finely grated' },
          ],
          steps: [
            { id: 'pts-1', text: 'Cook pasta in salted water, saving 120 ml pasta water.' },
            { id: 'pts-2', text: 'Whisk softened butter and miso with a splash of pasta water, then toss through pasta with parmesan.' },
          ],
          notes: '',
          sources: attachedUrl
            ? [{ id: 'src-att', kind: 'url', label: new URL(attachedUrl).hostname.replace('www.', ''), url: attachedUrl }]
            : [{ id: 'src-txt', kind: 'person', label: 'Pasted text' }],
          keepHeroPhoto: false,
          heroGradient: 'from-amber-100 to-stone-100',
          heroEmoji: '🍝',
          pinToCookNext: false,
          rawSourceSnippet: val,
        });
        setStage('review');
        return;
      }

      const lower = val.toLowerCase();
      if (lower.includes('carbonara') || lower.includes('bbcgoodfood.com/recipes/1052')) {
        setDuplicateId('r-carbonara');
        setStage('duplicate');
        return;
      }
      if (lower.includes('thefoodplace.co.uk') || lower.includes('404')) {
        setStage('dead');
        return;
      }
      if (lower.includes('nytimes.com') || lower.includes('paywall')) {
        setAttachedUrl(val);
        setStage('blocked');
        return;
      }

      setDraft({
        ...MOCK_IMPORT_SCENARIOS.live.draft,
        sources: [
          {
            id: 'src-live',
            kind: 'url',
            label: val.replace(/^https?:\/\/(www\.)?/, '').split('/')[0] || 'Web URL',
            url: val,
          },
        ],
      });
      setStage('review');
    }, 350);
  };

  const handleWayback = () => {
    setStage('loading');
    setStatusNote('Checking Wayback Machine…');
    window.setTimeout(() => {
      setDraft({ ...MOCK_IMPORT_SCENARIOS.dead.waybackDraft });
      setStage('review');
    }, 350);
  };

  const handleTryAgain = () => {
    if (!draft) return;
    setStage('loading');
    setStatusNote('Retrying with a smarter pass…');
    window.setTimeout(() => {
      setDraft({ ...draft, retriedSmarterPass: true });
      setStage('review');
    }, 350);
  };

  const handleSave = () => {
    if (!draft) return;
    const saved = saveImportedRecipe(draft);
    onDone(saved.id);
  };

  const dupRecipe = recipes.find((r) => r.id === duplicateId);

  if (stage === 'loading') {
    return (
      <div className="py-12 flex flex-col items-center justify-center text-stone-600 gap-3">
        <Sparkles className="w-6 h-6 text-amber-600 animate-pulse" />
        <p className="text-sm font-medium">{statusNote}</p>
      </div>
    );
  }

  if (stage === 'duplicate' && dupRecipe) {
    return (
      <div className="space-y-4">
        <div className="rounded-xl border border-amber-300 bg-amber-50 p-4 flex gap-3">
          <AlertTriangle className="w-5 h-5 text-amber-600 shrink-0 mt-0.5" />
          <div className="space-y-2 text-sm">
            <p className="font-semibold text-stone-900">
              Looks like you already have “{dupRecipe.title}”
            </p>
            <p className="text-stone-600">
              Matched existing Source before fetching. No AI cost used.
            </p>
            <div className="flex flex-wrap gap-2 pt-1">
              <button
                type="button"
                onClick={() => {
                  selectRecipe(dupRecipe.id);
                  onDone(dupRecipe.id);
                }}
                className="px-3 py-1.5 rounded-lg bg-stone-900 text-white text-xs font-medium cursor-pointer"
              >
                Open existing Recipe
              </button>
              <button
                type="button"
                onClick={() => {
                  setDraft({ ...MOCK_IMPORT_SCENARIOS.live.draft, title: `${dupRecipe.title} (Copy)` });
                  setStage('review');
                }}
                className="px-3 py-1.5 rounded-lg border border-stone-300 bg-white text-stone-700 text-xs font-medium cursor-pointer"
              >
                Save as new Recipe anyway
              </button>
            </div>
          </div>
        </div>
        <button
          type="button"
          onClick={() => setStage('input')}
          className="text-xs text-stone-500 hover:text-stone-800 cursor-pointer"
        >
          ← Back
        </button>
      </div>
    );
  }

  if (stage === 'dead') {
    return (
      <div className="space-y-4">
        <div className="rounded-xl border border-stone-300 bg-stone-50 p-4 space-y-3">
          <p className="text-sm font-semibold text-stone-900">Page not found (404)</p>
          <p className="text-xs text-stone-600">
            This link no longer responds. Try recovering an archived copy or paste the recipe text.
          </p>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              onClick={handleWayback}
              className="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg bg-amber-600 text-white text-xs font-medium hover:bg-amber-700 cursor-pointer"
            >
              <Archive className="w-3.5 h-3.5" />
              Try Wayback Machine
            </button>
            <button
              type="button"
              onClick={() => {
                setMode('text');
                setStage('input');
              }}
              className="px-3 py-2 rounded-lg border border-stone-300 bg-white text-xs font-medium cursor-pointer"
            >
              Paste recipe text
            </button>
          </div>
        </div>
      </div>
    );
  }

  if (stage === 'blocked') {
    return (
      <div className="space-y-3">
        <div className="rounded-xl border border-orange-200 bg-orange-50 p-3 text-xs text-orange-900">
          Site blocked direct fetch (paywall or bot check). Paste the recipe text below. The original URL is already attached as a Source.
        </div>
        <textarea
          rows={5}
          value={textInput}
          onChange={(e) => setTextInput(e.target.value)}
          placeholder="Paste ingredients and steps here…"
          className="w-full rounded-xl border border-stone-300 p-3 text-sm focus:outline-none focus:ring-2 focus:ring-amber-500"
        />
        <div className="flex items-center justify-between gap-2">
          <button
            type="button"
            onClick={() =>
              setTextInput('Miso Butter Pasta\n10 oz spaghetti\n3 tbsp butter\n2 tbsp white miso\n50g parmesan\nCook pasta, whisk butter & miso with pasta water, toss.')
            }
            className="text-xs text-amber-700 underline cursor-pointer"
          >
            Fill sample paste
          </button>
          <button
            type="button"
            onClick={() => runImport(textInput, true)}
            className="px-4 py-2 rounded-lg bg-stone-900 text-white text-xs font-medium cursor-pointer"
          >
            Extract Recipe
          </button>
        </div>
      </div>
    );
  }

  if (stage === 'review' && draft) {
    return (
      <div className="space-y-4">
        <div className="flex items-center justify-between gap-2">
          <div>
            <span className="text-[11px] uppercase tracking-wider font-semibold text-amber-700">
              Review before saving · Starts Untried
            </span>
            {draft.retriedSmarterPass && (
              <span className="ml-2 text-[11px] text-emerald-700 font-medium">
                ✓ Re-checked
              </span>
            )}
          </div>
          <button
            type="button"
            onClick={handleTryAgain}
            className="inline-flex items-center gap-1 text-xs text-stone-600 hover:text-stone-900 px-2 py-1 rounded-md border border-stone-200 cursor-pointer"
          >
            <RefreshCw className="w-3 h-3" />
            Try again
          </button>
        </div>

        <div className="space-y-2">
          <input
            value={draft.title}
            onChange={(e) => setDraft({ ...draft, title: e.target.value })}
            className="w-full text-lg font-bold text-stone-900 border-b border-stone-200 pb-1 focus:outline-none focus:border-amber-500"
          />
          <div className="flex flex-wrap items-center gap-2 text-xs text-stone-600">
            <span>Serves {draft.servings}</span>
            <span>·</span>
            <span>Prep {draft.prepMin}m</span>
            <span>·</span>
            <span>Cook {draft.cookMin}m</span>
            <span>·</span>
            {draft.sources.map((s) => (
              <span key={s.id} className="px-2 py-0.5 rounded-full bg-stone-100 text-stone-700">
                {s.label}
              </span>
            ))}
          </div>
        </div>

        <div className="flex items-center justify-between rounded-lg bg-stone-50 border border-stone-200 px-3 py-2 text-xs">
          <span className="flex items-center gap-2 text-stone-700">
            <ImageIcon className="w-4 h-4 text-stone-500" />
            Hero photo {draft.keepHeroPhoto ? '(detected, saved on Save)' : '(none)'}
          </span>
          <button
            type="button"
            onClick={() => setDraft({ ...draft, keepHeroPhoto: !draft.keepHeroPhoto })}
            className="text-amber-700 font-medium cursor-pointer"
          >
            {draft.keepHeroPhoto ? 'Discard photo' : 'Keep photo'}
          </button>
        </div>

        <div>
          <h4 className="text-xs font-semibold uppercase tracking-wider text-stone-500 mb-1.5">
            Ingredients (NZ/UK metric)
          </h4>
          <ul className="divide-y divide-stone-100 border border-stone-200 rounded-lg bg-white">
            {draft.ingredients.map((ing) => (
              <li key={ing.id} className="px-3 py-1.5 text-sm flex items-baseline justify-between gap-2">
                <span>
                  <strong className="font-semibold">
                    {ing.qty} {ing.unit}
                  </strong>{' '}
                  {ing.item}
                  {ing.note ? <span className="text-stone-500">, {ing.note}</span> : null}
                </span>
                {ing.originalText && (
                  <span className="text-xs text-stone-400 shrink-0">{ing.originalText}</span>
                )}
              </li>
            ))}
          </ul>
        </div>

        <div>
          <h4 className="text-xs font-semibold uppercase tracking-wider text-stone-500 mb-1.5">
            Steps ({draft.steps.length})
          </h4>
          <ol className="space-y-1.5 text-sm text-stone-700 list-decimal pl-5">
            {draft.steps.map((st) => (
              <li key={st.id}>{st.text}</li>
            ))}
          </ol>
        </div>

        <div className="flex flex-wrap gap-1.5">
          {draft.tags.map((tag) => (
            <span
              key={tag}
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-stone-100 text-stone-700 text-xs"
            >
              #{tag}
              <button
                type="button"
                onClick={() => setDraft({ ...draft, tags: draft.tags.filter((t) => t !== tag) })}
                className="text-stone-400 hover:text-stone-700 cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            </span>
          ))}
        </div>

        <button
          type="button"
          onClick={() => setShowRawSource((v) => !v)}
          className="flex items-center gap-1 text-xs text-stone-500 hover:text-stone-800 cursor-pointer"
        >
          {showRawSource ? <ChevronUp className="w-3.5 h-3.5" /> : <ChevronDown className="w-3.5 h-3.5" />}
          View original source
        </button>
        {showRawSource && (
          <pre className="text-[11px] bg-stone-100 text-stone-600 p-2.5 rounded-lg overflow-x-auto whitespace-pre-wrap">
            {draft.rawSourceSnippet}
          </pre>
        )}

        <div className="flex flex-wrap items-center justify-between gap-3 pt-2 border-t border-stone-200">
          <label className="inline-flex items-center gap-2 text-xs text-stone-700 cursor-pointer">
            <input
              type="checkbox"
              checked={draft.pinToCookNext}
              onChange={(e) => setDraft({ ...draft, pinToCookNext: e.target.checked })}
              className="rounded border-stone-300"
            />
            Pin to Cook Next
          </label>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setStage('input')}
              className="px-3 py-2 rounded-lg text-xs text-stone-600 hover:bg-stone-100 cursor-pointer"
            >
              Discard
            </button>
            <button
              type="button"
              onClick={handleSave}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-stone-900 text-white text-xs font-semibold hover:bg-stone-800 cursor-pointer"
            >
              <Check className="w-3.5 h-3.5" />
              Save Recipe
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div className="inline-flex rounded-lg bg-stone-100 p-0.5 text-xs font-medium">
        <button
          type="button"
          onClick={() => setMode('url')}
          className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md cursor-pointer ${
            mode === 'url' ? 'bg-white text-stone-900 shadow-xs' : 'text-stone-500'
          }`}
        >
          <LinkIcon className="w-3.5 h-3.5" />
          Paste URL
        </button>
        <button
          type="button"
          onClick={() => setMode('text')}
          className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md cursor-pointer ${
            mode === 'text' ? 'bg-white text-stone-900 shadow-xs' : 'text-stone-500'
          }`}
        >
          <FileText className="w-3.5 h-3.5" />
          Paste text
        </button>
      </div>

      {mode === 'url' ? (
        <div className="space-y-3">
          <div className="flex gap-2">
            <input
              type="url"
              value={urlInput}
              onChange={(e) => setUrlInput(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && runImport()}
              placeholder="https://…"
              className="flex-1 rounded-xl border border-stone-300 px-3 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-amber-500"
            />
            <button
              type="button"
              onClick={() => runImport()}
              className="px-4 py-2.5 rounded-xl bg-stone-900 text-white text-sm font-medium hover:bg-stone-800 cursor-pointer"
            >
              Import
            </button>
          </div>

          <div className="space-y-1.5">
            <p className="text-[11px] font-medium text-stone-400 uppercase tracking-wider">
              Try a scenario
            </p>
            <div className={`grid gap-1.5 ${compact ? 'grid-cols-1' : 'grid-cols-2'}`}>
              {Object.entries(MOCK_IMPORT_SCENARIOS).map(([key, sc]) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => {
                    setUrlInput(sc.input);
                    runImport(sc.input);
                  }}
                  className="text-left px-3 py-2 rounded-lg border border-stone-200 hover:border-amber-400 hover:bg-amber-50/40 text-xs text-stone-700 cursor-pointer"
                >
                  {sc.label}
                </button>
              ))}
            </div>
          </div>
        </div>
      ) : (
        <div className="space-y-3">
          <textarea
            rows={5}
            value={textInput}
            onChange={(e) => setTextInput(e.target.value)}
            placeholder="Paste a recipe from notes, email, or a paywalled site…"
            className="w-full rounded-xl border border-stone-300 p-3 text-sm focus:outline-none focus:ring-2 focus:ring-amber-500"
          />
          <div className="flex items-center justify-between">
            <button
              type="button"
              onClick={() =>
                setTextInput('Miso Butter Pasta\n10 oz spaghetti\n3 tbsp butter\n2 tbsp white miso\n50g parmesan\nCook pasta, whisk butter & miso with pasta water, toss.')
              }
              className="text-xs text-amber-700 underline cursor-pointer"
            >
              Fill sample text
            </button>
            <button
              type="button"
              onClick={() => runImport(textInput, true)}
              className="px-4 py-2 rounded-xl bg-stone-900 text-white text-sm font-medium hover:bg-stone-800 cursor-pointer"
            >
              Extract
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
