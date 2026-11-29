import { expect, test } from '@playwright/test';

test('Library status pills, AND tag filtering, live search, and inline tag editing', async ({
  page,
  request,
}) => {
  // Seed recipes via API so Library browsing, status pills, tags, and FTS5 search are deterministic.
  const createRecipe = async (body: Record<string, unknown>) => {
    const res = await request.post('/api/recipes', { data: body });
    expect(res.ok()).toBeTruthy();
    return (await res.json()) as { id: string; title: string };
  };

  const pasta = await createRecipe({
    title: 'Garlic Butter Spaghetti',
    ingredients: [{ item: 'spaghetti' }, { item: 'parmesan' }],
    tags: ['italian', 'weeknight'],
  });
  const curry = await createRecipe({
    title: 'Chickpea Tikka Masala',
    ingredients: [{ item: 'garam masala' }],
    tags: ['indian', 'weeknight'],
  });
  const retired = await createRecipe({
    title: 'Retired Tomato Aspic',
    tags: ['retro'],
  });

  // Mark pasta as tried + favourite, and retire the third recipe.
  expect(
    (await request.patch(`/api/recipes/${pasta.id}`, { data: { is_tried: true, is_favourite: true } })).ok()
  ).toBeTruthy();
  expect(
    (await request.patch(`/api/recipes/${retired.id}`, { data: { is_retired: true } })).ok()
  ).toBeTruthy();

  await page.goto('/');

  // Default "All" view shows active recipes and excludes Retired.
  await expect(page.getByRole('heading', { name: 'Garlic Butter Spaghetti' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Chickpea Tikka Masala' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Retired Tomato Aspic' })).toBeHidden();

  // Status pills: Favourites, Untried, Retired, then back to All.
  await page.getByRole('button', { name: 'Favourites' }).click();
  await expect(page.getByRole('heading', { name: 'Garlic Butter Spaghetti' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Chickpea Tikka Masala' })).toBeHidden();

  await page.getByRole('button', { name: 'Untried' }).click();
  await expect(page.getByRole('heading', { name: 'Chickpea Tikka Masala' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Garlic Butter Spaghetti' })).toBeHidden();

  await page.getByRole('button', { name: 'Retired' }).click();
  await expect(page.getByRole('heading', { name: 'Retired Tomato Aspic' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Garlic Butter Spaghetti' })).toBeHidden();

  await page.getByRole('button', { name: 'All' }).click();

  // Compact searchable AND Tags popover + dismissible active tag pills.
  await page.getByRole('button', { name: 'Tags' }).click();
  const popover = page.getByRole('dialog', { name: 'Filter by tags' });
  await expect(popover).toBeVisible();

  await popover.getByRole('button', { name: /weeknight/ }).click();
  await popover.getByLabel('Filter tag options').fill('ital');
  await popover.getByRole('button', { name: /italian/ }).click();
  await page.keyboard.press('Escape');

  // AND filter (weeknight + italian) narrows to Garlic Butter Spaghetti.
  await expect(page.getByRole('heading', { name: 'Garlic Butter Spaghetti' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Chickpea Tikka Masala' })).toBeHidden();

  // Dismiss "italian" pill -> both weeknight recipes appear.
  await page.getByRole('button', { name: 'Remove tag filter italian' }).click();
  await expect(page.getByRole('heading', { name: 'Chickpea Tikka Masala' })).toBeVisible();
  await page.getByRole('button', { name: 'Remove tag filter weeknight' }).click();

  // Live debounced search by ingredient prefix ("garam").
  await page.getByLabel('Search recipes').fill('garam');
  await expect(page.getByRole('heading', { name: 'Chickpea Tikka Masala' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Garlic Butter Spaghetti' })).toBeHidden();

  // Open Recipe Detail and add a starter-vocabulary tag inline via autocomplete.
  await page.getByRole('heading', { name: 'Chickpea Tikka Masala' }).click();
  await expect(page).toHaveURL(new RegExp(`/recipes/${curry.id}$`));

  const addTagInput = page.getByLabel('Add tag');
  await addTagInput.click();
  await addTagInput.fill('veg');
  await page.getByRole('option', { name: 'vegetarian' }).click();
  await expect(page.getByRole('button', { name: 'Remove tag vegetarian' })).toBeVisible();
});
