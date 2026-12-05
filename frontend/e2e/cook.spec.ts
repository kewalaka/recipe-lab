import { expect, test } from '@playwright/test';
import { formatScaledQty, resolveCookVersion } from '../src/components/CookModeView';
import type { Recipe, RecipeVersion } from '../src/api';

test('unit: formatScaledQty and resolveCookVersion pure helpers', () => {
  expect(formatScaledQty(null, 1)).toBe('');
  expect(formatScaledQty(undefined, 2)).toBe('');
  expect(formatScaledQty(1, 0.5)).toBe('½');
  expect(formatScaledQty(0.5, 0.5)).toBe('¼');
  expect(formatScaledQty(0.5, 1.5)).toBe('¾');
  expect(formatScaledQty(1, 1.5)).toBe('1½');
  expect(formatScaledQty(2, 1.5)).toBe('3');
  expect(formatScaledQty(500, 0.5)).toBe('250');
  expect(formatScaledQty(500, 1.5)).toBe('750');
  expect(formatScaledQty(500, 2)).toBe('1000');
  expect(formatScaledQty(0.35, 1)).toBe('0.35');
  expect(formatScaledQty(0.7, 0.5)).toBe('0.35');
  expect(formatScaledQty(0.65, 1)).toBe('0.65');
  expect(formatScaledQty(1.35, 1)).toBe('1.35');
  expect(formatScaledQty(0.14, 1)).toBe('0.14');
  expect(formatScaledQty(0.004, 1)).toBe('0.004');
  expect(formatScaledQty(1 / 3, 1)).toBe('⅓');
  expect(formatScaledQty(2 / 3, 1)).toBe('⅔');

  const activeVer: RecipeVersion = {
    id: 'ver-active',
    recipe_id: 'rec-1',
    role: 'active',
    name: '',
    servings: 4,
    servings_unit: 'servings',
    prep_time_min: 10,
    cook_time_min: 20,
    ingredients: [],
    steps: [],
    notes: '',
    what_changed: '',
    parent_version_id: null,
    created_by: 'stu@example.com',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  };
  const variantVer: RecipeVersion = {
    ...activeVer,
    id: 'ver-variant',
    role: 'variant',
    name: 'Spicy',
    servings: 2,
  };
  const recipe: Recipe = {
    id: 'rec-1',
    title: 'Test Recipe',
    description: '',
    hero_image_key: null,
    is_favourite: false,
    is_retired: false,
    is_tried: false,
    in_cook_next: false,
    created_by: 'stu@example.com',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    tags: [],
    sources: [],
    active_version: activeVer,
    versions: [activeVer, variantVer],
  };

  expect(resolveCookVersion(recipe, null).id).toBe('ver-active');
  expect(resolveCookVersion(recipe, 'ver-variant').id).toBe('ver-variant');
  expect(resolveCookVersion(recipe, 'unknown-id').id).toBe('ver-active');
});

test('Cook Mode from Recipe Detail & Upcoming Planned: step focus, checklist, scaling, wake lock, and logging a cook', async ({
  page,
  request,
}) => {
  const suffix = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
  const recipeTitle = `Sourdough Pizza ${suffix}`;
  const plannedRecipeTitle = `Crispy Gyoza ${suffix}`;
  const cookNoteToken = `leopardcrust${suffix.replace(/[^a-z0-9]/gi, '')}`;

  // Ensure GET /api/me returns deterministic display_name and wake_lock_default=true even when running in parallel with settings.spec.ts.
  await page.route('**/api/me', async (route) => {
    if (route.request().method() === 'GET') {
      const response = await route.fetch();
      const body = (await response.json()) as Record<string, unknown>;
      await route.fulfill({
        response,
        json: {
          ...body,
          display_name: 'Stu',
          wake_lock_default: true,
        },
      });
      return;
    }
    await route.continue();
  });

  // Stub navigator.wakeLock on the page to verify lifecycle (request, release, visibilitychange re-acquire).
  await page.addInitScript(() => {
    const events: string[] = [];
    (window as unknown as { __wakeLockEvents: string[] }).__wakeLockEvents = events;
    Object.defineProperty(navigator, 'wakeLock', {
      configurable: true,
      value: {
        request: async (type: string) => {
          events.push(`request:${type}`);
          const sentinel = {
            released: false,
            release: async () => {
              sentinel.released = true;
              events.push('release');
            },
            addEventListener: () => {},
            removeEventListener: () => {},
          };
          return sentinel;
        },
      },
    });
  });

  // 1. Create a recipe with ingredients and 3 steps, pinned to Cook Next.
  const createRes = await request.post('/api/recipes', {
    headers: { 'X-Requested-With': 'fetch' },
    data: {
      title: recipeTitle,
      description: 'Neapolitan style dough',
      servings: 4,
      servings_unit: 'pizzas',
      prep_time_min: 20,
      cook_time_min: 10,
      ingredients: [
        { qty: 500, unit: 'g', item: '00 flour', note: 'sifted' },
        { qty: 1, unit: 'tsp', item: 'instant yeast' },
        { qty: 0.5, unit: 'cup', item: 'warm water' },
      ],
      steps: [
        { section: 'Dough', text: 'Autolyse flour and water for 30 minutes.' },
        { section: 'Dough', text: 'Knead in yeast and salt until smooth.' },
        { section: 'Bake', text: 'Bake on hot steel at 290C until blistered.' },
      ],
    },
  });
  expect(createRes.ok()).toBeTruthy();
  const createdRecipe = (await createRes.json()) as { id: string; active_version: { id: string } };

  await request.patch(`/api/recipes/${createdRecipe.id}`, {
    headers: { 'X-Requested-With': 'fetch' },
    data: { in_cook_next: true },
  });

  // Open Recipe Detail directly and launch Cook Mode.
  await page.goto(`/recipes/${encodeURIComponent(createdRecipe.id)}`);
  await expect(page.getByRole('heading', { name: recipeTitle })).toBeVisible();

  await page.getByRole('button', { name: 'Cook Mode' }).click();

  // Distraction-free Cook Mode hides primary navigation dock and shows Cook Mode header.
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toBeHidden();
  const cookRegion = page.getByLabel('Cook Mode');
  await expect(cookRegion).toBeVisible();
  await expect(cookRegion.getByRole('heading', { name: recipeTitle })).toBeVisible();

  // Wake Lock toggle initialized to On from profile wake_lock_default=true and requested sentinel.
  const wakeBtn = cookRegion.getByRole('button', { name: 'Screen Wake Lock' });
  await expect(wakeBtn).toHaveAttribute('aria-pressed', 'true');
  await expect
    .poll(() =>
      page.evaluate(() => (window as unknown as { __wakeLockEvents: string[] }).__wakeLockEvents)
    )
    .toContain('request:screen');

  // Toggle Wake Lock off -> releases sentinel; toggle back on -> requests again.
  await wakeBtn.click();
  await expect(wakeBtn).toHaveAttribute('aria-pressed', 'false');
  await expect
    .poll(() =>
      page.evaluate(() => (window as unknown as { __wakeLockEvents: string[] }).__wakeLockEvents)
    )
    .toContain('release');

  await wakeBtn.click();
  await expect(wakeBtn).toHaveAttribute('aria-pressed', 'true');

  // Serving-size scaling: 1x -> 0.5x -> 1.5x -> 2x.
  const checklist = cookRegion.getByLabel('Ingredients checklist');
  await expect(checklist).toContainText('4 pizzas');
  await expect(checklist).toContainText('500 g');
  await expect(checklist).toContainText('1 tsp');
  await expect(checklist).toContainText('½ cup');

  const scaleGroup = cookRegion.getByRole('group', { name: 'Scale servings' });
  await scaleGroup.getByRole('button', { name: '0.5×' }).click();
  await expect(checklist).toContainText('2 pizzas');
  await expect(checklist).toContainText('250 g');
  await expect(checklist).toContainText('½ tsp');
  await expect(checklist).toContainText('¼ cup');

  await scaleGroup.getByRole('button', { name: '1.5×' }).click();
  await expect(checklist).toContainText('6 pizzas');
  await expect(checklist).toContainText('750 g');
  await expect(checklist).toContainText('1½ tsp');
  await expect(checklist).toContainText('¾ cup');

  await scaleGroup.getByRole('button', { name: '2×' }).click();
  await expect(checklist).toContainText('8 pizzas');
  await expect(checklist).toContainText('1000 g');
  await expect(checklist).toContainText('2 tsp');
  await expect(checklist).toContainText('1 cup');

  // Ingredient checklist tap-to-tick and Reset.
  const flourItem = checklist.getByRole('button', { name: /00 flour/i });
  const yeastItem = checklist.getByRole('button', { name: /instant yeast/i });
  await expect(flourItem).toHaveAttribute('aria-pressed', 'false');
  await flourItem.click();
  await yeastItem.click();
  await expect(flourItem).toHaveAttribute('aria-pressed', 'true');
  await expect(yeastItem).toHaveAttribute('aria-pressed', 'true');

  await checklist.getByRole('button', { name: 'Reset' }).click();
  await expect(flourItem).toHaveAttribute('aria-pressed', 'false');
  await expect(yeastItem).toHaveAttribute('aria-pressed', 'false');

  // Step focus and gentle dimming of prior steps.
  const stepsSection = cookRegion.getByLabel('Cooking steps');
  const step1 = stepsSection.getByRole('button', { name: /Autolyse flour and water/i });
  const step2 = stepsSection.getByRole('button', { name: /Knead in yeast and salt/i });
  const step3 = stepsSection.getByRole('button', { name: /Bake on hot steel/i });

  await expect(step1).toHaveAttribute('data-step-state', 'active');
  await expect(step2).toHaveAttribute('data-step-state', 'upcoming');
  await expect(step3).toHaveAttribute('data-step-state', 'upcoming');

  await step3.click();
  await expect(step1).toHaveAttribute('data-step-state', 'prior');
  await expect(step2).toHaveAttribute('data-step-state', 'prior');
  await expect(step3).toHaveAttribute('data-step-state', 'active');
  await expect(step1).toHaveClass(/opacity-75/);

  // Finish & Log Cooked with cook notes and custom cooked_by.
  await cookRegion.getByRole('button', { name: 'Finish & Log Cooked' }).click();
  const logForm = cookRegion.getByRole('form', { name: 'Finish and log cooked meal' });
  await expect(logForm).toBeVisible();
  await expect(logForm.getByLabel('Cooked by')).toHaveValue('Stu');

  await logForm.getByLabel('Cooked by').fill('Stu & Pete');
  await logForm.getByLabel('Cook notes (optional)').fill(`Great char ${cookNoteToken}`);
  await logForm.getByRole('button', { name: 'Confirm & Mark Cooked' }).click();

  // Returns to Recipe Detail and updates recipe to Tried (and clears Cook Next).
  await expect(cookRegion).toBeHidden();
  await expect(page.getByRole('button', { name: 'Cook Mode' })).toBeVisible();
  const updatedRes = await request.get(`/api/recipes/${createdRecipe.id}`);
  const updatedRecipe = (await updatedRes.json()) as { is_tried: boolean; in_cook_next: boolean };
  expect(updatedRecipe.is_tried).toBe(true);
  expect(updatedRecipe.in_cook_next).toBe(false);

  // 2. Launch Cook Mode from an Upcoming Planned meal entry and transition it to cooked.
  const gyozaRes = await request.post('/api/recipes', {
    headers: { 'X-Requested-With': 'fetch' },
    data: {
      title: plannedRecipeTitle,
      servings: 2,
      ingredients: [{ qty: 12, unit: 'pcs', item: 'gyoza wrappers' }],
      steps: [{ text: 'Pan-fry and steam until crisp.' }],
    },
  });
  expect(gyozaRes.ok()).toBeTruthy();
  const gyoza = (await gyozaRes.json()) as { id: string; active_version: { id: string } };

  const upcomingRes = await request.get('/api/meals?upcoming=1');
  const { today } = (await upcomingRes.json()) as { today: string };

  const planRes = await request.post('/api/meals', {
    headers: { 'X-Requested-With': 'fetch' },
    data: {
      meal_date: today,
      recipe_id: gyoza.id,
      version_id: gyoza.active_version.id,
      status: 'planned',
      notes: 'Serve with black vinegar',
    },
  });
  expect(planRes.ok()).toBeTruthy();
  const plannedMeal = (await planRes.json()) as { id: string };

  const nav = page.getByRole('navigation', { name: 'Primary navigation' });
  await nav.getByRole('button', { name: 'Meals & Ideas' }).click();

  const upcomingSection = page.getByLabel('Upcoming Planned', { exact: true });
  await expect(upcomingSection.getByRole('button', { name: plannedRecipeTitle, exact: true })).toBeVisible();

  await upcomingSection.getByRole('button', { name: `Cook ${plannedRecipeTitle}` }).click();
  await expect(cookRegion.getByRole('heading', { name: plannedRecipeTitle })).toBeVisible();

  await cookRegion.getByRole('button', { name: 'Finish & Log Cooked' }).click();
  await expect(logForm.getByLabel('Cook notes (optional)')).toHaveValue('Serve with black vinegar');
  await logForm.getByRole('button', { name: 'Confirm & Mark Cooked' }).click();

  // Returns to Meals & Ideas and the planned meal has transitioned out of Upcoming Planned into cooked history.
  await expect(page.getByRole('heading', { name: 'Meals & Ideas' })).toBeVisible();
  await expect(upcomingSection.getByRole('button', { name: plannedRecipeTitle, exact: true })).toBeHidden();

  const cookedMealsRes = await request.get(`/api/meals?status=cooked&recipe_id=${gyoza.id}`);
  const cookedMeals = (await cookedMealsRes.json()) as { meals: Array<{ id: string; status: string }> };
  expect(cookedMeals.meals.some((m) => m.id === plannedMeal.id && m.status === 'cooked')).toBe(true);
});
