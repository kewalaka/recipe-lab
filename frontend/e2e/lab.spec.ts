import { expect, test } from '@playwright/test';

test('starts an experiment, inspects side-by-side diffs in Lab, and resolves into Variant, Active, and History', async ({
  page,
  request,
}, testInfo) => {
  const suffix = `${Date.now()}-${testInfo.retry}`;
  const recipeTitle = `Brown Butter Cookies ${suffix}`;

  // 1. Seed a base Recipe with timing, ingredient, and step
  const createResp = await request.post('/api/recipes', {
    headers: { 'X-Requested-With': 'fetch' },
    data: {
      title: recipeTitle,
      servings: 12,
      servings_unit: 'cookies',
      prep_time_min: 15,
      cook_time_min: 12,
      ingredients: [{ qty: 200, unit: 'g', item: 'caster sugar' }],
      steps: [{ text: 'Cream butter and sugar until fluffy.' }],
    },
  });
  expect(createResp.ok()).toBeTruthy();
  const createdRecipe = (await createResp.json()) as { id: string };

  await page.goto(`/recipes/${createdRecipe.id}`);
  await expect(page.getByRole('heading', { name: recipeTitle })).toBeVisible();

  // 2. Fork an open Experiment from the generous AI text box (no manual ingredient/step form)
  await page.getByRole('button', { name: '+ Experiment' }).click();
  await page
    .getByLabel('What do you want to try?')
    .fill('Brown the butter first, reduce sugar to 150g');
  await page.getByRole('button', { name: 'Start Experiment' }).click();

  await expect(page.getByText('Open Experiment')).toBeVisible();
  await expect(page.getByLabel('Experiment title')).toHaveValue('Brown the butter first reduce');
  await expect(page.getByRole('button', { name: 'Edit' })).toHaveCount(0);
  await expect(page.getByText('150 g')).toBeVisible();
  await expect(page.getByLabel('Experiment notes and tweaks')).toHaveValue('');

  // Iterate on the current Experiment via the blank notes/tweaks text box
  await page.getByLabel('Experiment notes and tweaks').fill('cut cook time by 2 mins');
  await page.getByRole('button', { name: 'Update Experiment' }).click();

  await expect(page.getByText('Cook 10m')).toBeVisible();
  await expect(page.getByText('150 g')).toBeVisible();
  await expect(
    page.getByText('Brown the butter first, reduce sugar to 150g; cut cook time by 2 mins')
  ).toBeVisible();
  await expect(page.getByTestId('lab-badge-count')).toBeVisible();

  // 3. Check the Library "Kitchen Experiments" filter pill
  const nav = page.getByRole('navigation', { name: 'Primary navigation' });
  await nav.getByRole('button', { name: 'Library' }).click();

  const statusGroup = page.getByRole('group', { name: 'Status filter' });
  await statusGroup.getByRole('button', { name: 'Kitchen Experiments' }).click();
  await expect(page.getByText(recipeTitle)).toBeVisible();

  // 4. Open the Experiments tab and inspect the side-by-side Active vs. Experiment diff
  await nav.getByRole('button', { name: 'Experiments' }).click();
  await expect(page.getByRole('heading', { name: 'Kitchen Experiments' })).toBeVisible();

  const expCard = page.locator('article').filter({ hasText: recipeTitle });
  await expect(expCard).toBeVisible();
  await expect(
    expCard.getByText('Brown the butter first, reduce sugar to 150g; cut cook time by 2 mins')
  ).toBeVisible();
  await expect(expCard.getByText('Cook: 12m')).toBeVisible();
  await expect(expCard.getByText('Cook: 10m')).toBeVisible();
  await expect(expCard.getByText('200 g caster sugar')).toBeVisible();
  await expect(expCard.getByText('150 g caster sugar')).toBeVisible();

  // Resolve first Experiment as a saved Variant directly from the Lab card
  await expCard.getByRole('button', { name: 'Keep as Variant' }).click();
  await expect(expCard).toHaveCount(0);

  // 5. Return to Library -> All, verify quiet variant count on card, and open Recipe Detail
  await nav.getByRole('button', { name: 'Library' }).click();
  await statusGroup.getByRole('button', { name: 'All' }).click();

  const libraryCard = page.locator('article').filter({ hasText: recipeTitle });
  await expect(libraryCard).toContainText('1 variant');
  await libraryCard.click();

  const versionGroup = page.getByRole('group', { name: 'Recipe versions' });
  await expect(
    versionGroup.getByRole('button', { name: 'Brown the butter first reduce' })
  ).toBeVisible();

  // Start a second Experiment and promote it with Make Active from the Lab tab
  await page.getByRole('button', { name: '+ Experiment' }).click();
  await page.getByLabel('What do you want to try?').fill('Add flaky sea salt before baking');
  await page.getByRole('button', { name: 'Start Experiment' }).click();
  await expect(page.getByText('Open Experiment')).toBeVisible();

  await nav.getByRole('button', { name: 'Experiments' }).click();
  const secondExpCard = page.locator('article').filter({ hasText: recipeTitle });
  await expect(secondExpCard).toBeVisible();
  await secondExpCard.getByRole('button', { name: 'Make Active' }).click();
  await expect(secondExpCard).toHaveCount(0);

  // 6. Verify promoted Active version and collapsible immutable History on Recipe Detail
  await nav.getByRole('button', { name: 'Library' }).click();
  await page.locator('article').filter({ hasText: recipeTitle }).click();

  await expect(
    versionGroup.getByRole('button', { name: /Active version · Add flaky sea salt before/ })
  ).toBeVisible();

  const historyToggle = versionGroup.getByRole('button', { name: 'History (1)' });
  await expect(historyToggle).toBeVisible();
  await historyToggle.click();

  const historyPanel = page.getByLabel('Archived history versions');
  await expect(historyPanel).toBeVisible();
  await historyPanel.getByRole('button', { name: /Previous Active|Original Active/ }).click();

  await expect(page.getByText('History (Immutable)')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Edit' })).toHaveCount(0);
});
