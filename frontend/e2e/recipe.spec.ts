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

// Minimal valid 2x2 RGB PNG for hero photo upload smoke test.
const samplePngBuffer = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAEklEQVR4nGO4U6Fxp0KDAUIBACxuBfGKodtLAAAAAElFTkSuQmCC',
  'base64'
);

test('Recipe Detail supports in-place editing, status toggles, and hero photo upload', async ({
  page,
}) => {
  await page.goto('/');

  // Create a baseline recipe.
  await page.getByRole('button', { name: 'New Recipe' }).click();
  await page.getByLabel('Title').fill('Crispy Gnocchi');
  await page.getByLabel('Description').fill('Pan-fried gnocchi with sage');
  await page.getByLabel('Ingredient 1 qty', { exact: false }).or(page.getByLabel('Ingredient 1 quantity')).fill('500');
  await page.getByLabel('Ingredient 1 unit').fill('g');
  await page.getByLabel('Ingredient 1 item').fill('potato gnocchi');
  await page.getByLabel('Step 1', { exact: true }).fill('Pan-fry gnocchi in butter.');
  await page.getByLabel('Source 1 label').fill('Family Notebook');
  await page.getByRole('button', { name: 'Save Recipe' }).click();

  await expect(page.getByRole('heading', { name: 'Crispy Gnocchi' })).toBeVisible();

  // Toggle Favourite, Tried, Cook Next, Retire -> Restore.
  await page.getByRole('button', { name: 'Favourite' }).click();
  await expect(page.getByRole('button', { name: 'Favourite' })).toHaveAttribute('aria-pressed', 'true');

  await page.getByRole('button', { name: 'Mark Tried' }).click();
  await expect(page.getByRole('button', { name: 'Mark Untried' })).toHaveAttribute('aria-pressed', 'true');

  await page.getByRole('button', { name: 'Cook Next' }).click();
  await expect(page.getByRole('button', { name: 'Cook Next' })).toHaveAttribute('aria-pressed', 'true');

  await page.getByRole('button', { name: 'Retire' }).click();
  await expect(page.getByRole('button', { name: 'Restore' })).toBeVisible();
  await page.getByRole('button', { name: 'Restore' }).click();
  await expect(page.getByRole('button', { name: 'Retire' })).toBeVisible();

  // Edit metadata, tags, Active version, and Sources in place.
  await page.getByRole('button', { name: 'Edit' }).click();
  await page.getByLabel('Title').fill('Brown Butter Sage Gnocchi');
  await page.getByLabel('Tags').fill('italian, weeknight');
  await page.getByLabel('Cook (min)').fill('12');
  await page.getByLabel('Notes').fill('Finish with grated parmesan.');
  await page.getByLabel('Source 1 label').fill('Updated Notebook');
  await page.getByRole('button', { name: 'Save changes' }).click();

  await expect(page.getByRole('heading', { name: 'Brown Butter Sage Gnocchi' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Remove tag italian' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Remove tag weeknight' })).toBeVisible();
  await expect(page.getByText('Cook 12m')).toBeVisible();
  await expect(page.getByText('Finish with grated parmesan.')).toBeVisible();
  await expect(page.getByText('Updated Notebook')).toBeVisible();

  // Upload a hero photo and verify it renders.
  await page.getByLabel('Hero photo file').setInputFiles({
    name: 'gnocchi.png',
    mimeType: 'image/png',
    buffer: samplePngBuffer,
  });
  const heroImg = page.getByRole('img', { name: 'Brown Butter Sage Gnocchi' });
  await expect(heroImg).toBeVisible();
  await expect(page.getByRole('button', { name: 'Replace photo' })).toBeVisible();

  // Reload and verify all edits, toggles, and hero photo persisted.
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Brown Butter Sage Gnocchi' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Favourite' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: 'Mark Untried' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: 'Cook Next' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('img', { name: 'Brown Butter Sage Gnocchi' })).toBeVisible();

  // Remove the hero photo and verify Add photo returns.
  await page.getByRole('button', { name: 'Remove photo' }).click();
  await expect(page.getByRole('button', { name: 'Add photo' })).toBeVisible();
});
