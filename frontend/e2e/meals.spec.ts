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
  expect(
    (
      await request.patch(`/api/recipes/${tacos.id}`, {
        headers: { 'X-Requested-With': 'fetch' },
        data: { is_tried: true, is_favourite: true },
      })
    ).ok()
  ).toBeTruthy();

  await page.goto('/');

  // Navigate to Meals & Ideas via Countertop Dock.
  const nav = page.getByRole('navigation', { name: 'Primary navigation' });
  await nav.getByRole('button', { name: 'Meals & Ideas' }).click();
  await expect(page.getByRole('heading', { name: 'Meals & Ideas' })).toBeVisible();

  // Filter Ideas to Favourites so `tacos` is deterministically shown in the 3-card Ideas list even if earlier tests seeded other recipes.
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
