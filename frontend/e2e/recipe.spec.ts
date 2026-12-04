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

test('Quick Import extracts pasted recipe text into review studio and saves to Library', async ({ page }, testInfo) => {
  const uniqueTitle = `Zucchini & Cilantro Fritters ${testInfo.retry}-${Date.now()}`;
  const expectedNormalizedTitle = uniqueTitle
    .replace('Zucchini', 'Courgette')
    .replace('Cilantro', 'Coriander');

  await page.goto('/import');
  await expect(page.getByRole('heading', { name: 'Quick Import' })).toBeVisible();

  await page.getByLabel('Paste recipe text').fill(
    `${uniqueTitle}\n\nIngredients:\n- 1 lb zucchini, grated\n- 1/2 cup chopped cilantro\n- 4 scallions, thinly sliced\n\nMethod:\n1. Preheat oven to 400°F.\n2. Squeeze liquid from zucchini, fold in herbs, and pan-fry until crisp.`,
  );

  await page.getByRole('button', { name: 'Extract Recipe' }).click();

  // Review studio renders with NZ/UK normalized title, converted metric units, muted Original text, and original source drawer.
  await expect(page.getByRole('form', { name: 'Review imported recipe' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Ingredients (NZ/UK Metric)' })).toBeVisible();
  await expect(page.getByLabel('Title')).toHaveValue(expectedNormalizedTitle);
  await expect(page.getByText('Original: 1 lb zucchini, grated')).toBeVisible();

  // Expand "View original source" drawer to verify raw source is inspectable.
  await page.getByRole('button', { name: 'View original source' }).click();
  await expect(page.locator('pre')).toContainText('1 lb zucchini, grated');

  // Pin to Cook Next and save to Library.
  await page.getByRole('checkbox', { name: /Pin to Cook Next/i }).check();
  await page.getByRole('button', { name: 'Save to Library' }).click();

  // Redirects to saved Recipe detail view with Untried + Cook Next badges and preserved Original text.
  await expect(page).toHaveURL(/\/recipes\/.+/);
  await expect(page.getByRole('heading', { name: expectedNormalizedTitle })).toBeVisible();
  await expect(page.getByText('Untried')).toBeVisible();
  await expect(page.getByText('Cook Next')).toBeVisible();
  await expect(page.getByText('Original: 1 lb zucchini, grated')).toBeVisible();
});

