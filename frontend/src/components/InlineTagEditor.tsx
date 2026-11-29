import { KeyboardEvent, useEffect, useMemo, useRef, useState } from 'react';
import { Plus, X } from 'lucide-react';
import { listTags, TagCount } from '../api';

interface InlineTagEditorProps {
  tags: string[];
  saving: boolean;
  onChangeTags: (nextTags: string[]) => Promise<void>;
}

function normalizeTagInput(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/[\s_]+/g, '-')
    .replace(/[^\p{L}\p{N}-]/gu, '')
    .replace(/-+/g, '-')
    .replace(/^-+|-+$/g, '');
}

export function InlineTagEditor({ tags, saving, onChangeTags }: InlineTagEditorProps) {
  const [input, setInput] = useState('');
  const [open, setOpen] = useState(false);
  const [existingTags, setExistingTags] = useState<TagCount[]>([]);
  const [starterVocab, setStarterVocab] = useState<string[]>([]);
  const containerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let cancelled = false;
    listTags()
      .then((res) => {
        if (!cancelled) {
          setExistingTags(res.tags);
          setStarterVocab(res.starter_vocabulary);
        }
      })
      .catch(() => {
        // Non-fatal: user can still type custom tags.
      });
    return () => {
      cancelled = true;
    };
  }, [tags]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onPointerDown);
    return () => document.removeEventListener('mousedown', onPointerDown);
  }, [open]);

  const suggestions = useMemo(() => {
    const query = normalizeTagInput(input);
    const currentSet = new Set(tags);
    const seen = new Set<string>();
    const list: Array<{ name: string; count?: number }> = [];

    for (const tc of existingTags) {
      if (currentSet.has(tc.name) || seen.has(tc.name)) continue;
      if (query && !tc.name.includes(query)) continue;
      seen.add(tc.name);
      list.push({ name: tc.name, count: tc.count });
    }
    for (const word of starterVocab) {
      if (currentSet.has(word) || seen.has(word)) continue;
      if (query && !word.includes(query)) continue;
      seen.add(word);
      list.push({ name: word });
    }
    return list.slice(0, 12);
  }, [existingTags, starterVocab, tags, input]);

  const addTag = async (raw: string) => {
    if (saving) return;
    const norm = normalizeTagInput(raw);
    if (!norm || tags.includes(norm)) {
      setInput('');
      return;
    }
    setInput('');
    setOpen(false);
    await onChangeTags([...tags, norm]);
  };

  const removeTag = async (name: string) => {
    if (saving) return;
    await onChangeTags(tags.filter((t) => t !== name));
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      if (input.trim()) {
        void addTag(input);
      }
    } else if (e.key === 'Escape') {
      setOpen(false);
    }
  };

  const normalizedInput = normalizeTagInput(input);
  const canCreateCustom =
    normalizedInput !== '' &&
    !tags.includes(normalizedInput) &&
    !suggestions.some((s) => s.name === normalizedInput);

  return (
    <div className="flex flex-wrap items-center gap-1.5" ref={containerRef}>
      {tags.map((t) => (
        <span
          key={t}
          className="inline-flex items-center gap-1 rounded-full bg-stone-100 text-stone-700 pl-2.5 pr-1.5 py-0.5 text-xs font-medium"
        >
          {t}
          <button
            type="button"
            disabled={saving}
            aria-label={`Remove tag ${t}`}
            onClick={() => void removeTag(t)}
            className="rounded-full p-0.5 text-stone-400 hover:text-stone-800 hover:bg-stone-200/70 disabled:opacity-50 cursor-pointer"
          >
            <X className="w-3 h-3" />
          </button>
        </span>
      ))}

      <div className="relative">
        <div className="inline-flex items-center rounded-full border border-dashed border-stone-300 bg-white px-2.5 py-0.5 focus-within:border-stone-500">
          <Plus className="w-3 h-3 text-stone-400 mr-1" />
          <input
            type="text"
            aria-label="Add tag"
            disabled={saving}
            value={input}
            onFocus={() => setOpen(true)}
            onChange={(e) => {
              setInput(e.target.value);
              setOpen(true);
            }}
            onKeyDown={handleKeyDown}
            placeholder="Add tag..."
            className="w-24 sm:w-28 bg-transparent text-xs text-stone-800 placeholder:text-stone-400 focus:outline-none"
          />
        </div>

        {open && (suggestions.length > 0 || canCreateCustom) && (
          <div
            role="listbox"
            aria-label="Tag suggestions"
            className="absolute left-0 mt-1.5 w-52 rounded-xl bg-white shadow-lg ring-1 ring-stone-200 p-1.5 z-20 max-h-52 overflow-y-auto"
          >
            {canCreateCustom && (
              <button
                type="button"
                role="option"
                aria-selected={false}
                disabled={saving}
                onClick={() => void addTag(normalizedInput)}
                className="w-full text-left rounded-lg px-2.5 py-1.5 text-xs text-stone-800 hover:bg-stone-100 disabled:opacity-50 cursor-pointer"
              >
                Add <span className="font-semibold">#{normalizedInput}</span>
              </button>
            )}
            {suggestions.map((s) => (
              <button
                key={s.name}
                type="button"
                role="option"
                aria-selected={false}
                disabled={saving}
                onClick={() => void addTag(s.name)}
                className="w-full flex items-center justify-between rounded-lg px-2.5 py-1.5 text-xs text-stone-700 hover:bg-stone-100 disabled:opacity-50 cursor-pointer"
              >
                <span>{s.name}</span>
                {s.count != null && (
                  <span className="text-stone-400 tabular-nums">{s.count}</span>
                )}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
