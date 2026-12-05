import { ChangeEvent, FormEvent, useEffect, useRef, useState } from 'react';
import {
  Archive,
  Bookmark,
  Camera,
  Check,
  CheckCircle2,
  ChefHat,
  ChevronDown,
  ChevronRight,
  Clock,
  ExternalLink,
  FlaskConical,
  GitBranch,
  Heart,
  History,
  Pencil,
  Plus,
  RotateCcw,
  Trash2,
  Users,
} from 'lucide-react';
import {
  archiveVersion,
  createExperiment,
  deleteRecipeImage,
  getRecipe,
  keepVersionAsVariant,
  makeVersionActive,
  Recipe,
  recipeImageUrl,
  RecipeVersion,
  SourceKind,
  updateRecipe,
  updateRecipeVersion,
  uploadRecipeImage,
} from './api';
import { InlineTagEditor } from './components/InlineTagEditor';

interface IngredientDraft {
  group?: string;
  qty: string;
  unit: string;
  item: string;
  note: string;
  original_text?: string;
}

interface StepDraft {
  section?: string;
  text: string;
}

interface SourceDraft {
  kind: SourceKind;
  label: string;
  url: string;
  canonical_url?: string;
}

interface RecipeDetailProps {
  recipe: Recipe;
  selectedVersionId?: string | null;
  onSelectVersion?: (versionId: string) => void;
  onStartCook?: (versionId: string) => void;
  onRecipeChange: (recipeId: string, updater: (prev: Recipe) => Recipe) => void;
  onLabChanged?: () => void;
}

export function RecipeDetail({
  recipe,
  selectedVersionId: externalVersionId,
  onSelectVersion,
  onStartCook,
  onRecipeChange,
  onLabChanged,
}: RecipeDetailProps) {
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [savingTags, setSavingTags] = useState(false);
  const [toggling, setToggling] = useState<string | null>(null);
  const [uploadingPhoto, setUploadingPhoto] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const allVersions: RecipeVersion[] =
    recipe.versions && recipe.versions.length > 0 ? recipe.versions : [recipe.active_version];

  const [internalVersionId, setInternalVersionId] = useState<string>(
    externalVersionId || recipe.active_version.id
  );
  const selectedVersionId = externalVersionId ?? internalVersionId;

  const chooseVersion = (vid: string) => {
    setInternalVersionId(vid);
    onSelectVersion?.(vid);
  };
  const [historyOpen, setHistoryOpen] = useState(false);
  const [showExperimentForm, setShowExperimentForm] = useState(false);
  const [experimentWhatChanged, setExperimentWhatChanged] = useState('');
  const [creatingExperiment, setCreatingExperiment] = useState(false);
  const [resolvingVersion, setResolvingVersion] = useState(false);
  const [expTitleDraft, setExpTitleDraft] = useState('');
  const [expWhatChangedDraft, setExpWhatChangedDraft] = useState('');

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const syncGenRef = useRef(0);
  const renamePromiseRef = useRef<Promise<void> | null>(null);

  const selectedVersion: RecipeVersion =
    allVersions.find((v) => v.id === selectedVersionId) ?? recipe.active_version;

  const variantVersions = allVersions.filter((v) => v.role === 'variant');
  const experimentVersions = allVersions.filter((v) => v.role === 'experiment');
  const historyVersions = allVersions.filter((v) => v.role === 'archived');

  useEffect(() => {
    setExpTitleDraft(selectedVersion.name);
  }, [selectedVersion.id, selectedVersion.name]);

  useEffect(() => {
    setExpWhatChangedDraft('');
    if (selectedVersion.role === 'archived') {
      setHistoryOpen(true);
    }
  }, [selectedVersion.id, selectedVersion.role]);

  // Edit form state (Active version only)
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [tagsText, setTagsText] = useState('');
  const [servings, setServings] = useState('');
  const [servingsUnit, setServingsUnit] = useState('');
  const [prepTimeMin, setPrepTimeMin] = useState('');
  const [cookTimeMin, setCookTimeMin] = useState('');
  const [notes, setNotes] = useState('');
  const [ingredients, setIngredients] = useState<IngredientDraft[]>([]);
  const [steps, setSteps] = useState<StepDraft[]>([]);
  const [sources, setSources] = useState<SourceDraft[]>([]);

  const syncFreshRecipe = async (nextSelectedVersionId?: string) => {
    const targetId = recipe.id;
    const gen = ++syncGenRef.current;
    const refreshed = await getRecipe(targetId);
    if (gen !== syncGenRef.current) return;
    onRecipeChange(targetId, () => refreshed);
    if (nextSelectedVersionId) {
      chooseVersion(nextSelectedVersionId);
    } else {
      chooseVersion(refreshed.active_version.id);
    }
    onLabChanged?.();
  };

  const handleStartExperiment = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = experimentWhatChanged.trim();
    if (!trimmed) return;
    setCreatingExperiment(true);
    setActionError(null);
    try {
      const parentId =
        selectedVersion.role === 'active' || selectedVersion.role === 'variant'
          ? selectedVersion.id
          : recipe.active_version.id;
      const created = await createExperiment(recipe.id, {
        what_changed: trimmed,
        parent_version_id: parentId,
      });
      setExperimentWhatChanged('');
      setShowExperimentForm(false);
      await syncFreshRecipe(created.id);
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not start experiment');
    } finally {
      setCreatingExperiment(false);
    }
  };

  const handleRenameExperimentInline = async () => {
    const trimmed = expTitleDraft.trim();
    if (!trimmed || trimmed === selectedVersion.name) return;
    const targetVid = selectedVersion.id;
    const task = (async () => {
      try {
        await updateRecipeVersion(recipe.id, targetVid, { name: trimmed });
        await syncFreshRecipe(targetVid);
      } catch (err: unknown) {
        setActionError(err instanceof Error ? err.message : 'Could not update title');
      }
    })();
    renamePromiseRef.current = task;
    try {
      await task;
    } finally {
      if (renamePromiseRef.current === task) {
        renamePromiseRef.current = null;
      }
    }
  };

  const handleIterateExperiment = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = expWhatChangedDraft.trim();
    if (!trimmed) return;
    setResolvingVersion(true);
    setActionError(null);
    try {
      if (renamePromiseRef.current) {
        await renamePromiseRef.current;
      }
      const payload: { what_changed: string; name?: string } = { what_changed: trimmed };
      if (expTitleDraft.trim() && expTitleDraft.trim() !== selectedVersion.name) {
        payload.name = expTitleDraft.trim();
      }
      await updateRecipeVersion(recipe.id, selectedVersion.id, payload);
      setExpWhatChangedDraft('');
      await syncFreshRecipe(selectedVersion.id);
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not update experiment');
    } finally {
      setResolvingVersion(false);
    }
  };

  const handleMakeSelectedActive = async () => {
    setResolvingVersion(true);
    setActionError(null);
    try {
      const targetVid = selectedVersion.id;
      if (renamePromiseRef.current) {
        await renamePromiseRef.current;
      }
      if (
        selectedVersion.role === 'experiment' &&
        expTitleDraft.trim() &&
        expTitleDraft.trim() !== selectedVersion.name
      ) {
        await updateRecipeVersion(recipe.id, targetVid, { name: expTitleDraft.trim() });
      }
      const promoted = await makeVersionActive(recipe.id, targetVid);
      await syncFreshRecipe(promoted.id);
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not make version Active');
    } finally {
      setResolvingVersion(false);
    }
  };

  const handleKeepSelectedAsVariant = async () => {
    setResolvingVersion(true);
    setActionError(null);
    try {
      if (renamePromiseRef.current) {
        await renamePromiseRef.current;
      }
      const nameToUse = expTitleDraft.trim() || selectedVersion.name;
      const variant = await keepVersionAsVariant(recipe.id, selectedVersion.id, {
        name: nameToUse,
      });
      await syncFreshRecipe(variant.id);
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not save as Variant');
    } finally {
      setResolvingVersion(false);
    }
  };

  const handleArchiveSelected = async () => {
    setResolvingVersion(true);
    setActionError(null);
    try {
      if (renamePromiseRef.current) {
        await renamePromiseRef.current;
      }
      await archiveVersion(recipe.id, selectedVersion.id);
      await syncFreshRecipe(recipe.active_version.id);
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not archive version');
    } finally {
      setResolvingVersion(false);
    }
  };

  const startEditing = () => {
    if (selectedVersion.role !== 'active') return;
    setActionError(null);
    setTitle(recipe.title);
    setDescription(recipe.description);
    setTagsText(recipe.tags.join(', '));
    setServings(String(selectedVersion.servings));
    setServingsUnit(selectedVersion.servings_unit);
    setPrepTimeMin(
      selectedVersion.prep_time_min != null ? String(selectedVersion.prep_time_min) : ''
    );
    setCookTimeMin(
      selectedVersion.cook_time_min != null ? String(selectedVersion.cook_time_min) : ''
    );
    setNotes(selectedVersion.notes);
    setIngredients(
      selectedVersion.ingredients.length > 0
        ? selectedVersion.ingredients.map((ing) => ({
            group: ing.group,
            qty: ing.qty != null ? String(ing.qty) : '',
            unit: ing.unit ?? '',
            item: ing.item,
            note: ing.note ?? '',
            original_text: ing.original_text,
          }))
        : [{ qty: '', unit: '', item: '', note: '' }]
    );
    setSteps(
      selectedVersion.steps.length > 0
        ? selectedVersion.steps.map((s) => ({ section: s.section, text: s.text }))
        : [{ text: '' }]
    );
    setSources(
      recipe.sources.length > 0
        ? recipe.sources.map((s) => ({
            kind: s.kind,
            label: s.label,
            url: s.url,
            canonical_url: s.canonical_url || undefined,
          }))
        : [{ kind: 'url', label: '', url: '' }]
    );
    setEditing(true);
  };

  const handleToggle = async (
    field: 'is_favourite' | 'is_tried' | 'in_cook_next' | 'is_retired',
    nextValue: boolean
  ) => {
    const targetId = recipe.id;
    setToggling(field);
    setActionError(null);
    try {
      const updated = await updateRecipe(targetId, { [field]: nextValue });
      onRecipeChange(targetId, (prev) => ({
        ...prev,
        [field]: updated[field],
        updated_at: updated.updated_at,
      }));
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not update status');
    } finally {
      setToggling(null);
    }
  };

  const handlePhotoSelect = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    const targetId = recipe.id;
    setUploadingPhoto(true);
    setActionError(null);
    try {
      const updated = await uploadRecipeImage(targetId, file);
      onRecipeChange(targetId, (prev) => ({
        ...prev,
        hero_image_key: updated.hero_image_key,
        updated_at: updated.updated_at,
      }));
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not upload photo');
    } finally {
      setUploadingPhoto(false);
    }
  };

  const handleRemovePhoto = async () => {
    const targetId = recipe.id;
    setUploadingPhoto(true);
    setActionError(null);
    try {
      await deleteRecipeImage(targetId);
      onRecipeChange(targetId, (prev) => ({ ...prev, hero_image_key: null }));
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not remove photo');
    } finally {
      setUploadingPhoto(false);
    }
  };

  const handleSaveEdit = async (e: FormEvent) => {
    e.preventDefault();
    const targetId = recipe.id;
    const targetVersionId = selectedVersion.id;
    setSaving(true);
    setActionError(null);
    try {
      const parsedServings = servings.trim() ? Number(servings) : 4;
      const parsedPrep = prepTimeMin.trim() ? Number(prepTimeMin) : null;
      const parsedCook = cookTimeMin.trim() ? Number(cookTimeMin) : null;

      const cleanIngredients = ingredients
        .filter((ing) => ing.item.trim() !== '')
        .map((ing) => ({
          group: ing.group,
          qty: ing.qty.trim() ? Number(ing.qty) : undefined,
          unit: ing.unit.trim() || undefined,
          item: ing.item.trim(),
          note: ing.note.trim() || undefined,
          original_text: ing.original_text,
        }));

      const cleanSteps = steps
        .filter((step) => step.text.trim() !== '')
        .map((step) => ({
          section: step.section,
          text: step.text.trim(),
        }));

      const parsedTags = tagsText
        .split(',')
        .map((t) => t.trim())
        .filter(Boolean);

      const cleanSources = sources
        .filter((s) => s.label.trim() !== '')
        .map((s) => ({
          kind: s.kind,
          label: s.label.trim(),
          url: s.url.trim(),
          canonical_url: s.canonical_url,
        }));

      const updatedRecipe = await updateRecipe(targetId, {
        title: title.trim(),
        description: description.trim(),
        tags: parsedTags,
        sources: cleanSources,
      });

      // Publish saved metadata immediately so a version PATCH failure never leaves stale metadata.
      onRecipeChange(targetId, (prev) => ({
        ...prev,
        title: updatedRecipe.title,
        description: updatedRecipe.description,
        tags: updatedRecipe.tags,
        sources: updatedRecipe.sources,
        updated_at: updatedRecipe.updated_at,
      }));

      const updatedVersion = await updateRecipeVersion(targetId, targetVersionId, {
        servings: parsedServings,
        servings_unit: servingsUnit.trim(),
        prep_time_min: parsedPrep,
        cook_time_min: parsedCook,
        ingredients: cleanIngredients,
        steps: cleanSteps,
        notes: notes.trim(),
      });

      onRecipeChange(targetId, (prev) => {
        const nextVersions = (prev.versions ?? [prev.active_version]).map((v) =>
          v.id === updatedVersion.id ? updatedVersion : v
        );
        return {
          ...prev,
          active_version:
            updatedVersion.role === 'active' ? updatedVersion : prev.active_version,
          versions: nextVersions,
        };
      });
      setEditing(false);
      onLabChanged?.();
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : 'Could not save changes');
    } finally {
      setSaving(false);
    }
  };

  return (
    <article className="bg-white rounded-2xl p-6 sm:p-8 ring-1 ring-stone-200/80 space-y-6">
      {actionError && (
        <div
          role="alert"
          className="rounded-xl bg-red-50 border border-red-200 px-4 py-3 text-sm text-red-800"
        >
          {actionError}
        </div>
      )}

      {/* Hidden file input for hero photo upload / replace */}
      <input
        ref={fileInputRef}
        type="file"
        accept="image/jpeg,image/png,image/webp"
        aria-label="Hero photo file"
        onChange={handlePhotoSelect}
        className="hidden"
      />

      {/* Optional Hero Photo */}
      {recipe.hero_image_key ? (
        <div className="space-y-2">
          <img
            src={recipeImageUrl(recipe.id, recipe.hero_image_key)}
            alt={recipe.title}
            className="w-full max-h-80 object-cover rounded-xl bg-stone-100"
          />
          <div className="flex items-center justify-end gap-2">
            <button
              type="button"
              disabled={uploadingPhoto}
              onClick={() => fileInputRef.current?.click()}
              className="inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium text-stone-700 bg-stone-100 hover:bg-stone-200/70 disabled:opacity-50 cursor-pointer"
            >
              <Camera className="w-3.5 h-3.5" />
              {uploadingPhoto ? 'Uploading...' : 'Replace photo'}
            </button>
            <button
              type="button"
              disabled={uploadingPhoto}
              onClick={handleRemovePhoto}
              className="inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium text-stone-600 hover:bg-stone-100 disabled:opacity-50 cursor-pointer"
            >
              <Trash2 className="w-3.5 h-3.5" />
              Remove photo
            </button>
          </div>
        </div>
      ) : (
        <div className="flex justify-end">
          <button
            type="button"
            disabled={uploadingPhoto}
            onClick={() => fileInputRef.current?.click()}
            className="inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium text-stone-600 bg-stone-100 hover:bg-stone-200/70 disabled:opacity-50 cursor-pointer"
          >
            <Camera className="w-3.5 h-3.5" />
            {uploadingPhoto ? 'Uploading...' : 'Add photo'}
          </button>
        </div>
      )}

      {editing ? (
        <form onSubmit={handleSaveEdit} className="space-y-6">
          <div className="space-y-4">
            <div>
              <label htmlFor="edit-title" className="block text-sm font-medium text-stone-700 mb-1">
                Title
              </label>
              <input
                id="edit-title"
                type="text"
                required
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
              />
            </div>

            <div>
              <label
                htmlFor="edit-description"
                className="block text-sm font-medium text-stone-700 mb-1"
              >
                Description
              </label>
              <textarea
                id="edit-description"
                rows={2}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
              />
            </div>

            <div>
              <label htmlFor="edit-tags" className="block text-sm font-medium text-stone-700 mb-1">
                Tags
              </label>
              <input
                id="edit-tags"
                type="text"
                value={tagsText}
                onChange={(e) => setTagsText(e.target.value)}
                placeholder="italian, weeknight, baking"
                className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
              />
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <div>
                <label
                  htmlFor="edit-servings"
                  className="block text-xs font-medium text-stone-600 mb-1"
                >
                  Servings
                </label>
                <input
                  id="edit-servings"
                  type="number"
                  step="any"
                  min="0"
                  value={servings}
                  onChange={(e) => setServings(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label
                  htmlFor="edit-servings-unit"
                  className="block text-xs font-medium text-stone-600 mb-1"
                >
                  Unit
                </label>
                <input
                  id="edit-servings-unit"
                  type="text"
                  value={servingsUnit}
                  onChange={(e) => setServingsUnit(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label htmlFor="edit-prep" className="block text-xs font-medium text-stone-600 mb-1">
                  Prep (min)
                </label>
                <input
                  id="edit-prep"
                  type="number"
                  min="0"
                  value={prepTimeMin}
                  onChange={(e) => setPrepTimeMin(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label htmlFor="edit-cook" className="block text-xs font-medium text-stone-600 mb-1">
                  Cook (min)
                </label>
                <input
                  id="edit-cook"
                  type="number"
                  min="0"
                  value={cookTimeMin}
                  onChange={(e) => setCookTimeMin(e.target.value)}
                  className="w-full rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
              </div>
            </div>
          </div>

          {/* Edit Ingredients */}
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-stone-800">Ingredients</h2>
              <button
                type="button"
                onClick={() =>
                  setIngredients((prev) => [...prev, { qty: '', unit: '', item: '', note: '' }])
                }
                className="text-xs font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
              >
                + Add ingredient
              </button>
            </div>
            {ingredients.map((ing, idx) => (
              <div key={idx} className="grid grid-cols-12 gap-2 items-center">
                <input
                  type="number"
                  step="any"
                  aria-label={`Ingredient ${idx + 1} quantity`}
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
                  aria-label={`Ingredient ${idx + 1} unit`}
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
                  aria-label={`Ingredient ${idx + 1} item`}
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
                  aria-label={`Ingredient ${idx + 1} note`}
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
                  aria-label={`Remove ingredient ${idx + 1}`}
                  onClick={() =>
                    setIngredients((prev) =>
                      prev.length > 1
                        ? prev.filter((_, i) => i !== idx)
                        : [{ qty: '', unit: '', item: '', note: '' }]
                    )
                  }
                  className="col-span-1 flex justify-center text-stone-400 hover:text-stone-700 cursor-pointer"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>

          {/* Edit Steps */}
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-stone-800">Steps</h2>
              <button
                type="button"
                onClick={() => setSteps((prev) => [...prev, { text: '' }])}
                className="text-xs font-medium text-stone-600 hover:text-stone-900 cursor-pointer"
              >
                + Add step
              </button>
            </div>
            {steps.map((step, idx) => (
              <div key={idx} className="flex gap-2 items-start">
                <span className="text-xs font-semibold text-stone-400 pt-2.5 w-5 text-right">
                  {idx + 1}.
                </span>
                <textarea
                  rows={2}
                  aria-label={`Step ${idx + 1}`}
                  value={step.text}
                  onChange={(e) =>
                    setSteps((prev) =>
                      prev.map((s, i) => (i === idx ? { ...s, text: e.target.value } : s))
                    )
                  }
                  className="flex-1 rounded-xl border border-stone-200 px-3 py-2 text-sm"
                />
                <button
                  type="button"
                  aria-label={`Remove step ${idx + 1}`}
                  onClick={() =>
                    setSteps((prev) =>
                      prev.length > 1 ? prev.filter((_, i) => i !== idx) : [{ text: '' }]
                    )
                  }
                  className="pt-2.5 text-stone-400 hover:text-stone-700 cursor-pointer"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>

          {/* Edit Notes */}
          <div>
            <label htmlFor="edit-notes" className="block text-sm font-medium text-stone-700 mb-1">
              Notes
            </label>
            <textarea
              id="edit-notes"
              rows={2}
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm"
            />
          </div>

          {/* Edit Sources */}
          {selectedVersion.role === 'active' && (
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
                    aria-label={`Source ${idx + 1} kind`}
                    value={src.kind}
                    onChange={(e) =>
                      setSources((prev) =>
                        prev.map((row, i) =>
                          i === idx ? { ...row, kind: e.target.value as SourceKind } : row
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
                    aria-label={`Source ${idx + 1} label`}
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
                    aria-label={`Source ${idx + 1} URL`}
                    placeholder="https://..."
                    value={src.url}
                    onChange={(e) =>
                      setSources((prev) =>
                        prev.map((row, i) => (i === idx ? { ...row, url: e.target.value } : row))
                      )
                    }
                    className="col-span-4 rounded-xl border border-stone-200 px-2.5 py-2 text-sm"
                  />
                  <button
                    type="button"
                    aria-label={`Remove source ${idx + 1}`}
                    onClick={() =>
                      setSources((prev) =>
                        prev.length > 1
                          ? prev.filter((_, i) => i !== idx)
                          : [{ kind: 'url', label: '', url: '' }]
                      )
                    }
                    className="col-span-1 flex justify-center text-stone-400 hover:text-stone-700 cursor-pointer"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              ))}
            </div>
          )}

          <div className="flex justify-end gap-3 pt-2">
            <button
              type="button"
              onClick={() => {
                setActionError(null);
                setEditing(false);
              }}
              className="rounded-full px-4 py-2 text-sm font-medium text-stone-600 hover:bg-stone-100 cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={saving}
              className="rounded-full bg-stone-900 px-5 py-2 text-sm font-medium text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
            >
              {saving ? 'Saving...' : 'Save changes'}
            </button>
          </div>
        </form>
      ) : (
        <>
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="space-y-2 flex-1 min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-xs font-medium px-2.5 py-0.5 rounded-full bg-amber-100 text-amber-900">
                  {recipe.is_tried ? 'Tried' : 'Untried'}
                </span>
                <span className="text-xs font-medium px-2.5 py-0.5 rounded-full bg-stone-100 text-stone-700">
                  Active
                </span>
                {recipe.is_retired && (
                  <span className="text-xs font-medium px-2.5 py-0.5 rounded-full bg-stone-200 text-stone-700">
                    Retired
                  </span>
                )}
              </div>
              <h1 className="text-3xl font-semibold tracking-tight text-stone-900">
                {recipe.title}
              </h1>
              {recipe.description && (
                <p className="text-stone-600 text-sm">{recipe.description}</p>
              )}
              <div className="pt-1">
                <InlineTagEditor
                  tags={recipe.tags}
                  saving={savingTags}
                  onChangeTags={async (nextTags) => {
                    const targetId = recipe.id;
                    setSavingTags(true);
                    setActionError(null);
                    try {
                      const updated = await updateRecipe(targetId, { tags: nextTags });
                      onRecipeChange(targetId, (prev) => ({
                        ...prev,
                        tags: updated.tags,
                        updated_at: updated.updated_at,
                      }));
                    } catch (err: unknown) {
                      setActionError(
                        err instanceof Error ? err.message : 'Could not update tags'
                      );
                    } finally {
                      setSavingTags(false);
                    }
                  }}
                />
              </div>
            </div>

            <div className="flex items-center gap-2">
              {onStartCook && selectedVersion.role !== 'archived' && (
                <button
                  type="button"
                  onClick={() => onStartCook(selectedVersion.id)}
                  className="inline-flex items-center gap-1.5 rounded-full bg-amber-600 px-4 py-2 text-sm font-semibold text-white hover:bg-amber-700 transition-colors cursor-pointer"
                >
                  <ChefHat className="w-4 h-4" />
                  Cook Mode
                </button>
              )}
              {selectedVersion.role === 'active' && (
                <button
                  type="button"
                  onClick={startEditing}
                  className="inline-flex items-center gap-1.5 rounded-full bg-stone-100 px-4 py-2 text-sm font-medium text-stone-800 hover:bg-stone-200/70 transition-colors cursor-pointer"
                >
                  <Pencil className="w-3.5 h-3.5" />
                  Edit
                </button>
              )}
            </div>
          </div>

          {/* One-tap status controls */}
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              aria-pressed={recipe.is_favourite}
              disabled={toggling === 'is_favourite'}
              onClick={() => handleToggle('is_favourite', !recipe.is_favourite)}
              className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer disabled:opacity-50 ${
                recipe.is_favourite
                  ? 'bg-rose-100 text-rose-900 ring-1 ring-rose-200'
                  : 'bg-stone-100 text-stone-700 hover:bg-stone-200/70'
              }`}
            >
              <Heart className={`w-3.5 h-3.5 ${recipe.is_favourite ? 'fill-rose-600 text-rose-600' : ''}`} />
              Favourite
            </button>

            <button
              type="button"
              aria-pressed={recipe.is_tried}
              disabled={toggling === 'is_tried'}
              onClick={() => handleToggle('is_tried', !recipe.is_tried)}
              className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer disabled:opacity-50 ${
                recipe.is_tried
                  ? 'bg-emerald-100 text-emerald-900 ring-1 ring-emerald-200'
                  : 'bg-stone-100 text-stone-700 hover:bg-stone-200/70'
              }`}
            >
              <CheckCircle2 className="w-3.5 h-3.5" />
              {recipe.is_tried ? 'Mark Untried' : 'Mark Tried'}
            </button>

            <button
              type="button"
              aria-pressed={recipe.in_cook_next}
              disabled={toggling === 'in_cook_next'}
              onClick={() => handleToggle('in_cook_next', !recipe.in_cook_next)}
              className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer disabled:opacity-50 ${
                recipe.in_cook_next
                  ? 'bg-amber-100 text-amber-900 ring-1 ring-amber-200'
                  : 'bg-stone-100 text-stone-700 hover:bg-stone-200/70'
              }`}
            >
              <Bookmark className={`w-3.5 h-3.5 ${recipe.in_cook_next ? 'fill-amber-700 text-amber-700' : ''}`} />
              Cook Next
            </button>

            <button
              type="button"
              aria-pressed={recipe.is_retired}
              disabled={toggling === 'is_retired'}
              onClick={() => handleToggle('is_retired', !recipe.is_retired)}
              className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer disabled:opacity-50 ${
                recipe.is_retired
                  ? 'bg-stone-900 text-white hover:bg-stone-800'
                  : 'bg-stone-100 text-stone-700 hover:bg-stone-200/70'
              }`}
            >
              {recipe.is_retired ? (
                <>
                  <RotateCcw className="w-3.5 h-3.5" />
                  Restore
                </>
              ) : (
                <>
                  <Archive className="w-3.5 h-3.5" />
                  Retire
                </>
              )}
            </button>
          </div>

          {/* Version Switcher & + Experiment */}
          <div className="space-y-3 border-t border-stone-100 pt-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div
                className="flex flex-wrap items-center gap-1.5"
                role="group"
                aria-label="Recipe versions"
              >
                <button
                  type="button"
                  aria-pressed={selectedVersion.id === recipe.active_version.id}
                  onClick={() => chooseVersion(recipe.active_version.id)}
                  className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                    selectedVersion.id === recipe.active_version.id
                      ? 'bg-stone-900 text-white'
                      : 'bg-stone-100 text-stone-700 hover:bg-stone-200/70'
                  }`}
                >
                  Active version
                  {recipe.active_version.name ? ` · ${recipe.active_version.name}` : ''}
                </button>

                {variantVersions.map((v) => {
                  const active = selectedVersion.id === v.id;
                  return (
                    <button
                      key={v.id}
                      type="button"
                      aria-pressed={active}
                      onClick={() => chooseVersion(v.id)}
                      className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                        active
                          ? 'bg-stone-900 text-white'
                          : 'bg-stone-100 text-stone-700 hover:bg-stone-200/70'
                      }`}
                    >
                      <GitBranch className="w-3 h-3" />
                      {v.name || 'Variant'}
                    </button>
                  );
                })}

                {experimentVersions.map((v) => {
                  const active = selectedVersion.id === v.id;
                  return (
                    <button
                      key={v.id}
                      type="button"
                      aria-pressed={active}
                      onClick={() => chooseVersion(v.id)}
                      className={`inline-flex items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                        active
                          ? 'bg-amber-800 text-white'
                          : 'bg-amber-50 text-amber-900 ring-1 ring-amber-200 hover:bg-amber-100/80'
                      }`}
                    >
                      <FlaskConical className="w-3 h-3" />
                      {v.name || 'Experiment'}
                    </button>
                  );
                })}

                {historyVersions.length > 0 && (
                  <button
                    type="button"
                    aria-expanded={historyOpen}
                    onClick={() => setHistoryOpen((prev) => !prev)}
                    className={`inline-flex items-center gap-1 rounded-full px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                      historyOpen || selectedVersion.role === 'archived'
                        ? 'bg-stone-200 text-stone-800'
                        : 'text-stone-500 hover:bg-stone-100 hover:text-stone-700'
                    }`}
                  >
                    <History className="w-3 h-3" />
                    History ({historyVersions.length})
                    {historyOpen ? (
                      <ChevronDown className="w-3 h-3" />
                    ) : (
                      <ChevronRight className="w-3 h-3" />
                    )}
                  </button>
                )}
              </div>

              {(selectedVersion.role === 'active' || selectedVersion.role === 'variant') && (
                <button
                  type="button"
                  onClick={() => setShowExperimentForm((prev) => !prev)}
                  className="inline-flex items-center gap-1.5 rounded-full bg-amber-100 px-3.5 py-1.5 text-xs font-semibold text-amber-900 hover:bg-amber-200/80 transition-colors cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" />
                  + Experiment
                </button>
              )}
            </div>

            {historyOpen && historyVersions.length > 0 && (
              <div
                aria-label="Archived history versions"
                className="flex flex-wrap items-center gap-1.5 rounded-xl bg-stone-50 p-2.5 ring-1 ring-stone-200/70"
              >
                <span className="text-xs font-medium text-stone-400 px-1.5">History:</span>
                {historyVersions.map((v, idx) => {
                  const active = selectedVersion.id === v.id;
                  return (
                    <button
                      key={v.id}
                      type="button"
                      aria-pressed={active}
                      onClick={() => chooseVersion(v.id)}
                      className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium transition-colors cursor-pointer ${
                        active
                          ? 'bg-stone-700 text-white'
                          : 'bg-white text-stone-600 ring-1 ring-stone-200 hover:bg-stone-100'
                      }`}
                    >
                      {v.name || `Archived #${idx + 1}`}
                    </button>
                  );
                })}
              </div>
            )}

            {showExperimentForm && (
              <form
                onSubmit={handleStartExperiment}
                aria-label="Start an Experiment"
                className="rounded-2xl bg-amber-50/70 border border-amber-200/80 p-4 space-y-3"
              >
                <div>
                  <label
                    htmlFor="experiment-what-changed"
                    className="block text-xs font-semibold uppercase tracking-wide text-amber-900 mb-1.5"
                  >
                    What do you want to try?
                  </label>
                  <textarea
                    id="experiment-what-changed"
                    rows={5}
                    required
                    value={experimentWhatChanged}
                    onChange={(e) => setExperimentWhatChanged(e.target.value)}
                    placeholder="Swap butter for brown butter, double the garlic, cut bake time by 5 mins — or paste a modified recipe..."
                    className="w-full min-h-[120px] rounded-xl border border-amber-300 bg-white px-3.5 py-2.5 text-sm text-stone-900 focus:outline-none focus:ring-2 focus:ring-amber-500/30"
                  />
                </div>
                <div className="flex justify-end gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setShowExperimentForm(false);
                      setExperimentWhatChanged('');
                    }}
                    className="rounded-full px-3.5 py-1.5 text-xs font-medium text-stone-600 hover:bg-amber-100/60 cursor-pointer"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={creatingExperiment || !experimentWhatChanged.trim()}
                    className="inline-flex items-center gap-1.5 rounded-full bg-stone-900 px-4 py-1.5 text-xs font-semibold text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
                  >
                    <FlaskConical className="w-3.5 h-3.5" />
                    {creatingExperiment ? 'Applying...' : 'Start Experiment'}
                  </button>
                </div>
              </form>
            )}

            {/* Selected Version Banner (Experiment / Variant / History) */}
            {selectedVersion.role === 'experiment' && (
              <div className="rounded-2xl bg-amber-50/80 border border-amber-200 p-4 space-y-4">
                <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                  <div className="space-y-1.5 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="inline-flex items-center gap-1 rounded-full bg-amber-200/80 px-2.5 py-0.5 text-xs font-semibold text-amber-950">
                        <FlaskConical className="w-3 h-3" />
                        Open Experiment
                      </span>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <label
                        htmlFor="detail-experiment-title"
                        className="text-xs font-medium text-amber-900"
                      >
                        Experiment title:
                      </label>
                      <input
                        id="detail-experiment-title"
                        type="text"
                        aria-label="Experiment title"
                        value={expTitleDraft}
                        onChange={(e) => setExpTitleDraft(e.target.value)}
                        onBlur={() => void handleRenameExperimentInline()}
                        className="rounded-lg border border-amber-300 bg-white px-2.5 py-1 text-sm font-semibold text-stone-900"
                      />
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      disabled={resolvingVersion}
                      onClick={() => void handleMakeSelectedActive()}
                      className="inline-flex items-center gap-1.5 rounded-full bg-emerald-700 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-emerald-800 disabled:opacity-50 cursor-pointer"
                    >
                      <Check className="w-3.5 h-3.5" />
                      Make Active
                    </button>
                    <button
                      type="button"
                      disabled={resolvingVersion}
                      onClick={() => void handleKeepSelectedAsVariant()}
                      className="inline-flex items-center gap-1.5 rounded-full bg-white px-3.5 py-1.5 text-xs font-semibold text-stone-800 ring-1 ring-amber-300 hover:bg-amber-100/50 disabled:opacity-50 cursor-pointer"
                    >
                      <GitBranch className="w-3.5 h-3.5" />
                      Keep as Variant
                    </button>
                    <button
                      type="button"
                      disabled={resolvingVersion}
                      onClick={() => void handleArchiveSelected()}
                      className="inline-flex items-center gap-1.5 rounded-full bg-white px-3 py-1.5 text-xs font-medium text-stone-700 ring-1 ring-amber-300 hover:bg-amber-100/50 disabled:opacity-50 cursor-pointer"
                    >
                      <Archive className="w-3.5 h-3.5" />
                      Archive
                    </button>
                  </div>
                </div>

                {selectedVersion.what_changed && (
                  <p className="text-sm text-amber-900 bg-white/80 border border-amber-200/80 rounded-xl px-3.5 py-2">
                    <span className="font-semibold">What changed:</span> {selectedVersion.what_changed}
                  </p>
                )}

                <form onSubmit={handleIterateExperiment} className="space-y-2">
                  <label
                    htmlFor="detail-experiment-tweaks"
                    className="block text-xs font-semibold uppercase tracking-wide text-amber-900"
                  >
                    Experiment notes &amp; tweaks
                  </label>
                  <textarea
                    id="detail-experiment-tweaks"
                    aria-label="Experiment notes and tweaks"
                    rows={4}
                    required
                    value={expWhatChangedDraft}
                    onChange={(e) => setExpWhatChangedDraft(e.target.value)}
                    placeholder="Describe another tweak or paste updated steps/ingredients..."
                    className="w-full min-h-[100px] rounded-xl border border-amber-300 bg-white px-3.5 py-2.5 text-sm text-stone-900 focus:outline-none focus:ring-2 focus:ring-amber-500/30"
                  />
                  <div className="flex justify-end">
                    <button
                      type="submit"
                      disabled={resolvingVersion || !expWhatChangedDraft.trim()}
                      className="inline-flex items-center gap-1.5 rounded-full bg-stone-900 px-4 py-1.5 text-xs font-semibold text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
                    >
                      <FlaskConical className="w-3.5 h-3.5" />
                      {resolvingVersion ? 'Updating...' : 'Update Experiment'}
                    </button>
                  </div>
                </form>
              </div>
            )}

            {selectedVersion.role === 'variant' && (
              <div className="rounded-2xl bg-stone-50 border border-stone-200 p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                <div className="space-y-1">
                  <div className="flex items-center gap-2">
                    <span className="inline-flex items-center gap-1 rounded-full bg-stone-200 px-2.5 py-0.5 text-xs font-semibold text-stone-800">
                      <GitBranch className="w-3 h-3" />
                      Saved Variant
                    </span>
                    <span className="text-sm font-semibold text-stone-900">
                      {selectedVersion.name}
                    </span>
                  </div>
                  {selectedVersion.what_changed && (
                    <p className="text-xs text-stone-600">
                      <span className="font-medium">What changed:</span>{' '}
                      {selectedVersion.what_changed}
                    </p>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    disabled={resolvingVersion}
                    onClick={() => void handleMakeSelectedActive()}
                    className="inline-flex items-center gap-1.5 rounded-full bg-stone-900 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
                  >
                    <Check className="w-3.5 h-3.5" />
                    Make Active
                  </button>
                  <button
                    type="button"
                    disabled={resolvingVersion}
                    onClick={() => void handleArchiveSelected()}
                    className="inline-flex items-center gap-1.5 rounded-full bg-white px-3 py-1.5 text-xs font-medium text-stone-700 ring-1 ring-stone-200 hover:bg-stone-100 disabled:opacity-50 cursor-pointer"
                  >
                    <Archive className="w-3.5 h-3.5" />
                    Archive
                  </button>
                </div>
              </div>
            )}

            {selectedVersion.role === 'archived' && (
              <div className="rounded-2xl bg-stone-100 border border-stone-200 p-4 space-y-1">
                <div className="flex items-center gap-2">
                  <span className="inline-flex items-center gap-1 rounded-full bg-stone-200 px-2.5 py-0.5 text-xs font-semibold text-stone-700">
                    <History className="w-3 h-3" />
                    History (Immutable)
                  </span>
                  <span className="text-sm font-semibold text-stone-800">
                    {selectedVersion.name || 'Archived Version'}
                  </span>
                </div>
                {selectedVersion.what_changed && (
                  <p className="text-xs text-stone-600">
                    <span className="font-medium">What changed:</span>{' '}
                    {selectedVersion.what_changed}
                  </p>
                )}
                <p className="text-xs text-stone-500">
                  Archived versions in History are read-only records of past versions and experiments.
                </p>
              </div>
            )}
          </div>

          <div className="flex flex-wrap gap-4 text-sm text-stone-600 border-y border-stone-100 py-3">
            <span className="inline-flex items-center gap-1.5">
              <Users className="w-4 h-4 text-stone-400" />
              {selectedVersion.servings}
              {selectedVersion.servings_unit
                ? ` ${selectedVersion.servings_unit}`
                : ' servings'}
            </span>
            {selectedVersion.prep_time_min != null && (
              <span className="inline-flex items-center gap-1.5">
                <Clock className="w-4 h-4 text-stone-400" />
                Prep {selectedVersion.prep_time_min}m
              </span>
            )}
            {selectedVersion.cook_time_min != null && (
              <span className="inline-flex items-center gap-1.5">
                <Clock className="w-4 h-4 text-stone-400" />
                Cook {selectedVersion.cook_time_min}m
              </span>
            )}
          </div>

          <div className="grid grid-cols-1 md:grid-cols-12 gap-8">
            <div className="md:col-span-5 space-y-3">
              <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                Ingredients
              </h2>
              {selectedVersion.ingredients.length === 0 ? (
                <p className="text-sm text-stone-400">No ingredients listed.</p>
              ) : (
                <ul className="space-y-2 text-sm">
                  {selectedVersion.ingredients.map((ing, idx) => (
                    <li key={idx} className="space-y-0.5">
                      <div className="flex gap-2">
                        <span className="font-medium text-stone-900">
                          {[ing.qty, ing.unit].filter(Boolean).join(' ')}
                        </span>
                        <span className="text-stone-700">
                          {ing.item}
                          {ing.note ? (
                            <span className="text-stone-400"> ({ing.note})</span>
                          ) : null}
                        </span>
                      </div>
                      {ing.original_text ? (
                        <p className="text-xs text-stone-400">
                          Original: <span className="italic">{ing.original_text}</span>
                        </p>
                      ) : null}
                    </li>
                  ))}
                </ul>
              )}
            </div>

            <div className="md:col-span-7 space-y-3">
              <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                Steps
              </h2>
              {selectedVersion.steps.length === 0 ? (
                <p className="text-sm text-stone-400">No steps listed.</p>
              ) : (
                <ol className="space-y-3 text-sm text-stone-800">
                  {selectedVersion.steps.map((step, idx) => (
                    <li key={idx} className="flex gap-3">
                      <span className="font-semibold text-stone-400 tabular-nums">
                        {idx + 1}.
                      </span>
                      <span>{step.text}</span>
                    </li>
                  ))}
                </ol>
              )}
            </div>
          </div>

          {selectedVersion.notes && (
            <div className="pt-4 border-t border-stone-100 space-y-1">
              <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                Notes
              </h2>
              <p className="text-sm text-stone-700 whitespace-pre-wrap">
                {selectedVersion.notes}
              </p>
            </div>
          )}

          {recipe.sources.length > 0 && (
            <div className="pt-4 border-t border-stone-100 space-y-2">
              <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">
                Sources
              </h2>
              <ul className="space-y-1.5 text-sm">
                {recipe.sources.map((src) => (
                  <li key={src.id} className="flex items-center gap-2 text-stone-700">
                    <span className="text-xs uppercase text-stone-400">{src.kind}</span>
                    {src.url ? (
                      <a
                        href={src.url}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 underline decoration-stone-300 hover:decoration-stone-700"
                      >
                        {src.label}
                        <ExternalLink className="w-3.5 h-3.5 text-stone-400" />
                      </a>
                    ) : (
                      <span>{src.label}</span>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </>
      )}
    </article>
  );
}
