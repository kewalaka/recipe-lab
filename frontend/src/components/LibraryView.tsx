import { useEffect, useRef, useState } from 'react';
import { Check, Clock, FlaskConical, GitBranch, Plus, Search, Star, Tag, X } from 'lucide-react';
import {
  LibrarySort,
  LibraryStatus,
  listRecipes,
  listTags,
  RecipeSummary,
  TagCount,
} from '../api';

interface LibraryViewProps {
  onSelectRecipe: (id: string) => void;
  onNewRecipe: () => void;
}

const PRIMARY_STATUSES: Array<{ value: LibraryStatus; label: string }> = [
  { value: 'all', label: 'All' },
  { value: 'favourites', label: 'Favourites' },
  { value: 'untried', label: 'Untried' },
  { value: 'tried', label: 'Tried' },
  { value: 'in_the_lab', label: 'In the Lab' },
];

export function LibraryView({ onSelectRecipe, onNewRecipe }: LibraryViewProps) {
  const [status, setStatus] = useState<LibraryStatus>('all');
  const [sort, setSort] = useState<LibrarySort>('recently_added');
  const [selectedTags, setSelectedTags] = useState<string[]>([]);
  const [searchInput, setSearchInput] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');

  const [recipes, setRecipes] = useState<RecipeSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [activeTags, setActiveTags] = useState<TagCount[]>([]);
  const [tagsPopoverOpen, setTagsPopoverOpen] = useState(false);
  const [tagFilterInput, setTagFilterInput] = useState('');
  const popoverRef = useRef<HTMLDivElement>(null);

  // ~150ms debounced live search.
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(searchInput.trim());
    }, 150);
    return () => window.clearTimeout(timer);
  }, [searchInput]);

  // Load active tags with counts.
  useEffect(() => {
    let cancelled = false;
    listTags()
      .then((res) => {
        if (!cancelled) {
          setActiveTags(res.tags);
        }
      })
      .catch(() => {
        // Non-fatal: tag popover will simply show empty list.
      });
    return () => {
      cancelled = true;
    };
  }, []);

  // Load filtered/sorted/searched recipes.
  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    listRecipes({
      status,
      tags: selectedTags,
      // When searching, omit sort so weighted FTS5 BM25 ranking applies by default.
      sort: debouncedQuery ? undefined : sort,
      q: debouncedQuery,
    })
      .then((items) => {
        if (!cancelled) {
          setRecipes(items);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Could not load recipes');
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [status, sort, selectedTags, debouncedQuery]);

  // Close Tags popover on outside click or Escape.
  useEffect(() => {
    if (!tagsPopoverOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (popoverRef.current && !popoverRef.current.contains(e.target as Node)) {
        setTagsPopoverOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setTagsPopoverOpen(false);
      }
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [tagsPopoverOpen]);

  const toggleTag = (tagName: string) => {
    setSelectedTags((prev) =>
      prev.includes(tagName) ? prev.filter((t) => t !== tagName) : [...prev, tagName]
    );
  };

  const filteredTags = activeTags.filter((t) =>
    t.name.includes(tagFilterInput.trim().toLowerCase())
  );

  const hasFilters = status !== 'all' || selectedTags.length > 0 || debouncedQuery !== '';

  const clearFilters = () => {
    setStatus('all');
    setSelectedTags([]);
    setSearchInput('');
    setDebouncedQuery('');
  };

  return (
    <section className="space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Library</h1>
          <p className="text-sm text-stone-500 mt-0.5">
            Your household recipes, ready for the kitchen.
          </p>
        </div>
        <button
          type="button"
          onClick={onNewRecipe}
          className="inline-flex items-center gap-2 rounded-full bg-stone-900 px-4 py-2.5 text-sm font-medium text-white hover:bg-stone-800 transition-colors cursor-pointer"
        >
          <Plus className="w-4 h-4" />
          New Recipe
        </button>
      </div>

      {/* Search + Tags popover + Sort bar */}
      <div className="flex flex-col sm:flex-row gap-2.5">
        <div className="relative flex-1">
          <Search className="w-4 h-4 text-stone-400 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            type="search"
            aria-label="Search recipes"
            value={searchInput}
            onChange={(e) => setSearchInput(e.target.value)}
            placeholder="Search titles, ingredients, tags, notes..."
            className="w-full rounded-full bg-white border border-stone-200 pl-10 pr-9 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
          />
          {searchInput && (
            <button
              type="button"
              aria-label="Clear search"
              onClick={() => {
                setSearchInput('');
                setDebouncedQuery('');
              }}
              className="absolute right-3 top-1/2 -translate-y-1/2 text-stone-400 hover:text-stone-700 cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          )}
        </div>

        <div className="flex items-center gap-2">
          {/* Compact searchable AND Tags popover */}
          <div className="relative" ref={popoverRef}>
            <button
              type="button"
              aria-expanded={tagsPopoverOpen}
              onClick={() => setTagsPopoverOpen((open) => !open)}
              className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-2.5 text-sm font-medium border transition-colors cursor-pointer ${
                selectedTags.length > 0
                  ? 'bg-stone-900 text-white border-stone-900'
                  : 'bg-white text-stone-700 border-stone-200 hover:bg-stone-50'
              }`}
            >
              <Tag className="w-3.5 h-3.5" />
              Tags
              {selectedTags.length > 0 && (
                <span className="ml-0.5 rounded-full bg-white/20 px-1.5 py-0.2 text-xs tabular-nums">
                  {selectedTags.length}
                </span>
              )}
            </button>

            {tagsPopoverOpen && (
              <div
                role="dialog"
                aria-label="Filter by tags"
                className="absolute right-0 sm:left-0 sm:right-auto mt-2 w-64 rounded-2xl bg-white shadow-lg ring-1 ring-stone-200 p-3 z-20 space-y-2.5"
              >
                <input
                  type="text"
                  aria-label="Filter tag options"
                  value={tagFilterInput}
                  onChange={(e) => setTagFilterInput(e.target.value)}
                  placeholder="Filter tags..."
                  className="w-full rounded-xl border border-stone-200 px-3 py-1.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
                />
                <div className="max-h-56 overflow-y-auto space-y-0.5">
                  {filteredTags.length === 0 ? (
                    <p className="text-xs text-stone-400 px-2 py-2">
                      {activeTags.length === 0 ? 'No tags yet.' : 'No matching tags.'}
                    </p>
                  ) : (
                    filteredTags.map((tc) => {
                      const active = selectedTags.includes(tc.name);
                      return (
                        <button
                          key={tc.name}
                          type="button"
                          aria-pressed={active}
                          onClick={() => toggleTag(tc.name)}
                          className={`w-full flex items-center justify-between rounded-lg px-2.5 py-1.5 text-sm transition-colors cursor-pointer ${
                            active
                              ? 'bg-stone-900 text-white'
                              : 'text-stone-700 hover:bg-stone-100'
                          }`}
                        >
                          <span className="inline-flex items-center gap-2 truncate">
                            {active ? (
                              <Check className="w-3.5 h-3.5 shrink-0" />
                            ) : (
                              <span className="w-3.5 h-3.5 shrink-0" />
                            )}
                            <span className="truncate">{tc.name}</span>
                          </span>
                          <span
                            className={`text-xs tabular-nums ${
                              active ? 'text-stone-300' : 'text-stone-400'
                            }`}
                          >
                            {tc.count}
                          </span>
                        </button>
                      );
                    })
                  )}
                </div>
              </div>
            )}
          </div>

          <select
            aria-label="Sort recipes"
            disabled={debouncedQuery !== ''}
            value={debouncedQuery !== '' ? 'relevance' : sort}
            onChange={(e) => setSort(e.target.value as LibrarySort)}
            className="rounded-full bg-white border border-stone-200 px-3.5 py-2.5 text-sm text-stone-700 focus:outline-none focus:ring-2 focus:ring-stone-900/15 disabled:opacity-60 disabled:cursor-not-allowed cursor-pointer"
          >
            {debouncedQuery !== '' && <option value="relevance">Relevance</option>}
            <option value="recently_added">Recently added</option>
            <option value="recently_cooked">Recently cooked</option>
            <option value="least_recently_cooked">Least recently cooked</option>
            <option value="az">A–Z</option>
          </select>
        </div>
      </div>

      {/* Status pills (primary pills on left, tucked-away Retired on right) */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Status filter">
          {PRIMARY_STATUSES.map((pill) => {
            const active = status === pill.value;
            return (
              <button
                key={pill.value}
                type="button"
                aria-pressed={active}
                onClick={() => setStatus(pill.value)}
                className={`rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                  active
                    ? 'bg-stone-900 text-white'
                    : 'bg-white text-stone-600 ring-1 ring-stone-200/80 hover:bg-stone-100'
                }`}
              >
                {pill.label}
              </button>
            );
          })}
        </div>

        <button
          type="button"
          aria-pressed={status === 'retired'}
          onClick={() => setStatus((cur) => (cur === 'retired' ? 'all' : 'retired'))}
          className={`rounded-full px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
            status === 'retired'
              ? 'bg-stone-700 text-white'
              : 'text-stone-400 hover:text-stone-600 hover:bg-stone-200/50'
          }`}
        >
          Retired
        </button>
      </div>

      {/* Dismissible active tag pills */}
      {selectedTags.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5" aria-label="Active tag filters">
          {selectedTags.map((tagName) => (
            <span
              key={tagName}
              className="inline-flex items-center gap-1 rounded-full bg-stone-900 text-white pl-3 pr-2 py-1 text-xs font-medium"
            >
              #{tagName}
              <button
                type="button"
                aria-label={`Remove tag filter ${tagName}`}
                onClick={() => toggleTag(tagName)}
                className="rounded-full p-0.5 hover:bg-white/20 cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            </span>
          ))}
          {selectedTags.length > 1 && (
            <button
              type="button"
              onClick={() => setSelectedTags([])}
              className="text-xs text-stone-500 hover:text-stone-800 px-2 py-1 cursor-pointer"
            >
              Clear tags
            </button>
          )}
        </div>
      )}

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
          Loading recipes...
        </div>
      ) : recipes.length === 0 ? (
        <div className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-center space-y-3">
          {hasFilters ? (
            <>
              <p className="text-stone-600 text-sm">No recipes match these filters.</p>
              <button
                type="button"
                onClick={clearFilters}
                className="inline-flex items-center gap-2 rounded-full bg-stone-100 px-4 py-2 text-sm font-medium text-stone-800 hover:bg-stone-200 cursor-pointer"
              >
                Clear filters
              </button>
            </>
          ) : (
            <>
              <p className="text-stone-600 text-sm">
                Add your first Recipe to start building the household library.
              </p>
              <button
                type="button"
                onClick={onNewRecipe}
                className="inline-flex items-center gap-2 rounded-full bg-stone-900 px-4 py-2 text-sm font-medium text-white hover:bg-stone-800 cursor-pointer"
              >
                <Plus className="w-4 h-4" />
                Create a Recipe
              </button>
            </>
          )}
        </div>
      ) : (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
          {recipes.map((r) => {
            const totalMin =
              r.prep_time_min != null || r.cook_time_min != null
                ? (r.prep_time_min ?? 0) + (r.cook_time_min ?? 0)
                : null;
            return (
              <button
                key={r.id}
                type="button"
                onClick={() => onSelectRecipe(r.id)}
                className="text-left bg-white rounded-2xl p-5 ring-1 ring-stone-200/80 hover:ring-stone-300 hover:shadow-sm transition-all space-y-2.5 cursor-pointer"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span
                      className={`text-xs font-medium px-2.5 py-0.5 rounded-full ${
                        r.is_tried
                          ? 'bg-emerald-50 text-emerald-800'
                          : 'bg-amber-100 text-amber-900'
                      }`}
                    >
                      {r.is_tried ? 'Tried' : 'Untried'}
                    </span>
                    {r.is_retired && (
                      <span className="text-xs font-medium px-2 py-0.5 rounded-full bg-stone-200 text-stone-600">
                        Retired
                      </span>
                    )}
                    {(r.in_the_lab || (r.open_experiment_count ?? 0) > 0) && (
                      <span className="inline-flex items-center gap-1 text-xs font-medium px-2.5 py-0.5 rounded-full bg-amber-50 text-amber-800 ring-1 ring-amber-200/80">
                        <FlaskConical className="w-3 h-3" />
                        In the Lab
                      </span>
                    )}
                    {(r.variant_count ?? 0) > 0 && (
                      <span className="inline-flex items-center gap-1 text-xs font-medium px-2 py-0.5 rounded-full bg-stone-100 text-stone-600">
                        <GitBranch className="w-3 h-3 text-stone-400" />
                        {r.variant_count} {r.variant_count === 1 ? 'variant' : 'variants'}
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-2 text-xs text-stone-400">
                    {totalMin != null && (
                      <span className="inline-flex items-center gap-1">
                        <Clock className="w-3.5 h-3.5" />
                        {totalMin}m
                      </span>
                    )}
                    {r.is_favourite && (
                      <Star className="w-4 h-4 fill-amber-400 text-amber-400" aria-label="Favourite" />
                    )}
                  </div>
                </div>

                <div>
                  <h2 className="text-base font-semibold text-stone-900">{r.title}</h2>
                  {r.description && (
                    <p className="text-sm text-stone-500 mt-0.5 line-clamp-2">{r.description}</p>
                  )}
                </div>

                {r.tags.length > 0 && (
                  <div className="flex flex-wrap gap-1 pt-0.5">
                    {r.tags.map((t) => (
                      <span
                        key={t}
                        className="text-xs px-2 py-0.5 rounded-full bg-stone-100 text-stone-600"
                      >
                        {t}
                      </span>
                    ))}
                  </div>
                )}
              </button>
            );
          })}
        </div>
      )}
    </section>
  );
}
