import { expect, test } from '@playwright/test';

test('Countertop Dock shell renders and creates + views a Recipe', async ({ page }) => {
  await page.goto('/');

  // Variant B Countertop Dock tabs are visible.
  const nav = page.getByRole('navigation', { name: 'Primary navigation' });
  await expect(nav.getByRole('button', { name: 'Meals & Ideas' })).toBeVisible();
  await expect(nav.getByRole('button', { name: 'Library' })).toBeVisible();
  await expect(nav.getByRole('button', { name: 'Lab' })).toBeVisible();
  await expect(nav.getByRole('button', { name: 'Import' })).toBeVisible();

  // Open New Recipe form from Library.
  await page.getByRole('button', { name: 'New Recipe' }).click();
  await expect(page.getByRole('heading', { name: 'New Recipe' })).toBeVisible();

  await page.getByLabel('Title').fill('Sourdough Focaccia');
  await page.getByLabel('Description').fill('Overnight tray bake with rosemary');
  await page.getByLabel('Servings').fill('8');
  await page.getByLabel('Unit', { exact: true }).fill('slices');
  await page.getByLabel('Prep (min)').fill('30');
  await page.getByLabel('Cook (min)').fill('25');

  await page.getByLabel('Ingredient 1 quantity').fill('500');
  await page.getByLabel('Ingredient 1 unit').fill('g');
  await page.getByLabel('Ingredient 1 item').fill('strong bread flour');
  await page.getByLabel('Ingredient 1 note').fill('high protein');

  await page.getByLabel('Step 1', { exact: true }).fill('Whisk flour, water, and starter until shaggy.');
  await page.getByLabel('Notes').fill('Finish with flaky sea salt.');

  await page.getByLabel('Source 1 label').fill('Kenji Focaccia');
  await page.getByLabel('Source 1 URL').fill('https://example.com/focaccia');

  await page.getByRole('button', { name: 'Save Recipe' }).click();

  // Recipe detail renders with Untried status, Active version, ingredients, steps, and source.
  await expect(page).toHaveURL(/\/recipes\/.+/);
  await expect(page.getByRole('heading', { name: 'Sourdough Focaccia' })).toBeVisible();
  await expect(page.getByText('Untried')).toBeVisible();
  await expect(page.getByText('500 g')).toBeVisible();
  await expect(page.getByText('strong bread flour')).toBeVisible();
  await expect(page.getByText('Whisk flour, water, and starter until shaggy.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Kenji Focaccia' })).toBeVisible();

  // Reloading the page fetches the persisted recipe from GET /api/recipes/{id}.
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Sourdough Focaccia' })).toBeVisible();
  await expect(page.getByText('Finish with flaky sea salt.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Kenji Focaccia' })).toBeVisible();
});
