import { expect, test } from '@playwright/test';

test('Meals & Ideas home: Ideas -> Cook Next -> Plan -> Mark cooked -> History filter & Library cooked sorts', async ({
  page,
  request,
}) => {
  // Unique per-attempt suffix for CI retry safety on shared webServer DB.
  const suffix = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
  const uniqueNoteToken = `smokedpaprika${suffix.replace(/[^a-z0-9]/gi, '')}`;

  const createRecipe = async (body: Record<string, unknown>) => {
    const res = await request.post('/api/recipes', {
      headers: { 'X-Requested-With': 'fetch' },
      data: body,
    });
    expect(res.ok()).toBeTruthy();
    return (await res.json()) as { id: string; title: string };
  };

  const gnocchi = await createRecipe({
    title: `Brown Butter Gnocchi ${suffix}`,
    tags: ['italian', 'weeknight'],
  });
  const tacos = await createRecipe({
    title: `Chipotle Black Bean Tacos ${suffix}`,
    tags: ['mexican'],
  });

  // Mark tacos as Tried + Favourite so we can test the Favourites scope in Ideas without putting an Untried card into the Favourites view during parallel tests.
  const favTacosRes = await request.patch(`/api/recipes/${tacos.id}`, {
    headers: { 'X-Requested-With': 'fetch' },
    data: { is_tried: true, is_favourite: true },
  });
  expect(favTacosRes.ok()).toBeTruthy();

  // Because GET /api/ideas?scope=favourites randomly samples up to 3 recipes, ensure deterministic E2E assertions
  // even when >3 favourites exist on a shared server or after retries by forwarding to the real backend and keeping
  // `tacos` in the 3-card sample while it remains eligible (not in Cook Next and not in Upcoming Planned).
  await page.route('**/api/ideas?scope=favourites', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as {
      ideas: Array<{ id: string; title: string; is_favourite: boolean; in_cook_next: boolean }>;
    };
    for (const idea of body.ideas) {
      expect(idea.is_favourite).toBe(true);
      expect(idea.in_cook_next).toBe(false);
    }
    if (!body.ideas.some((r) => r.id === tacos.id)) {
      const latestTacosRes = await request.get(`/api/recipes/${tacos.id}`);
      if (latestTacosRes.ok()) {
        const latestTacos = (await latestTacosRes.json()) as {
          id: string;
          title: string;
          description: string;
          hero_image_key: string | null;
          is_favourite: boolean;
          is_retired: boolean;
          is_tried: boolean;
          in_cook_next: boolean;
          created_by: string;
          created_at: string;
          updated_at: string;
          tags: string[];
          active_version: {
            servings: number;
            servings_unit: string;
            prep_time_min: number | null;
            cook_time_min: number | null;
          };
        };
        const upcomingRes = await request.get(`/api/meals?upcoming=1&recipe_id=${tacos.id}`);
        const upcomingData = upcomingRes.ok()
          ? ((await upcomingRes.json()) as { meals: Array<{ id: string }> })
          : { meals: [] };
        if (
          latestTacos.is_favourite &&
          !latestTacos.is_retired &&
          !latestTacos.in_cook_next &&
          upcomingData.meals.length === 0
        ) {
          const summary = {
            id: latestTacos.id,
            title: latestTacos.title,
            description: latestTacos.description,
            hero_image_key: latestTacos.hero_image_key,
            is_favourite: latestTacos.is_favourite,
            is_retired: latestTacos.is_retired,
            is_tried: latestTacos.is_tried,
            in_cook_next: latestTacos.in_cook_next,
            created_by: latestTacos.created_by,
            created_at: latestTacos.created_at,
            updated_at: latestTacos.updated_at,
            tags: latestTacos.tags,
            servings: latestTacos.active_version.servings,
            servings_unit: latestTacos.active_version.servings_unit,
            prep_time_min: latestTacos.active_version.prep_time_min,
            cook_time_min: latestTacos.active_version.cook_time_min,
          };
          body.ideas = [summary, ...body.ideas].slice(0, 3);
        }
      }
    }
    await route.fulfill({ response, json: body });
  });

  await page.goto('/');

  // Navigate to Meals & Ideas via Countertop Dock.
  const nav = page.getByRole('navigation', { name: 'Primary navigation' });
  await nav.getByRole('button', { name: 'Meals & Ideas' }).click();
  await expect(page.getByRole('heading', { name: 'Meals & Ideas' })).toBeVisible();

  // Filter Ideas to Favourites and verify `tacos` is shown.
  const ideasSection = page.getByLabel('Ideas', { exact: true });
  await ideasSection.getByRole('button', { name: 'Favourites', exact: true }).click();
  await expect(ideasSection.getByRole('button', { name: tacos.title, exact: true })).toBeVisible();

  // Pin `tacos` to Cook Next via "+ Next".
  await ideasSection.getByRole('button', { name: `Add ${tacos.title} to Cook Next` }).click();

  const cookNextSection = page.getByLabel('Cook Next', { exact: true });
  await expect(cookNextSection.getByRole('button', { name: tacos.title, exact: true })).toBeVisible();
  // Once in Cook Next, it is excluded from Ideas.
  await expect(ideasSection.getByRole('button', { name: tacos.title, exact: true })).toBeHidden();

  // Plan `tacos` from Cook Next into Upcoming Planned.
  await cookNextSection.getByRole('button', { name: `Plan ${tacos.title}` }).click();

  const upcomingSection = page.getByLabel('Upcoming Planned', { exact: true });
  await expect(upcomingSection.getByRole('button', { name: tacos.title, exact: true })).toBeVisible();

  // Mark `tacos` cooked from Upcoming Planned -> moves out of Upcoming Planned.
  await upcomingSection.getByRole('button', { name: `Mark cooked ${tacos.title}` }).click();
  await expect(upcomingSection.getByRole('button', { name: tacos.title, exact: true })).toBeHidden();

  // Log a cooked meal for Untried `gnocchi` with cook notes via the UI in History mode.
  await page.getByRole('button', { name: 'History' }).click();
  await expect(page.getByRole('heading', { name: 'Meal History' })).toBeVisible();

  await page.getByRole('button', { name: 'Log Cooked Meal' }).click();
  const mealForm = page.getByRole('form', { name: 'Meal entry form' });
  await mealForm.getByLabel('Recipe').selectOption(gnocchi.id);
  await mealForm.getByLabel('Notes').fill(`Finished with ${uniqueNoteToken}`);
  await mealForm.getByRole('button', { name: 'Save Meal' }).click();

  // History shows both cooked meals, and filtering by cook note narrows to gnocchi.
  const historyRegion = page.getByLabel('Cooked meal history');
  await expect(historyRegion.getByRole('button', { name: gnocchi.title, exact: true })).toBeVisible();
  await expect(historyRegion.getByRole('button', { name: tacos.title, exact: true })).toBeVisible();

  await historyRegion.getByLabel('Filter meal history').fill(uniqueNoteToken);
  await expect(historyRegion.getByRole('button', { name: gnocchi.title, exact: true })).toBeVisible();
  await expect(historyRegion.getByRole('button', { name: tacos.title, exact: true })).toBeHidden();

  // Switch to Library and verify FTS5 search matches meal_entries.notes AND cooked-recency sort options work.
  await nav.getByRole('button', { name: 'Library' }).click();
  await page.getByLabel('Search recipes').fill(uniqueNoteToken);
  await expect(page.getByRole('heading', { name: gnocchi.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: tacos.title })).toBeHidden();

  await page.getByRole('button', { name: 'Clear search' }).click();
  await page.getByLabel('Sort recipes').selectOption('recently_cooked');
  await expect(page.getByRole('heading', { name: gnocchi.title })).toBeVisible();
  await page.getByLabel('Sort recipes').selectOption('least_recently_cooked');
  await expect(page.getByRole('heading', { name: gnocchi.title })).toBeVisible();
});
