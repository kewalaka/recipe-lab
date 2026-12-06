import { expect, test } from '@playwright/test';

test('Library status pills, AND tag filtering, live search, and inline tag editing', async ({
  page,
  request,
}) => {
  // Seed recipes with unique titles per attempt so Playwright retries on the same DB stay deterministic.
  const suffix = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
  const createRecipe = async (body: Record<string, unknown>) => {
    const res = await request.post('/api/recipes', { data: body });
    expect(res.ok()).toBeTruthy();
    return (await res.json()) as { id: string; title: string };
  };

  const pasta = await createRecipe({
    title: `Garlic Butter Spaghetti ${suffix}`,
    ingredients: [{ item: 'spaghetti' }, { item: 'parmesan' }],
    tags: ['italian', 'weeknight'],
  });
  const curry = await createRecipe({
    title: `Chickpea Tikka Masala ${suffix}`,
    ingredients: [{ item: 'garam masala' }],
    tags: ['indian', 'weeknight'],
  });
  const retired = await createRecipe({
    title: `Retired Tomato Aspic ${suffix}`,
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
  await expect(page.getByRole('heading', { name: pasta.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: curry.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: retired.title })).toBeHidden();

  // Status pills: Favourites, Untried, Retired, then back to All.
  await page.getByRole('button', { name: 'Favourites', exact: true }).click();
  await expect(page.getByRole('heading', { name: pasta.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: curry.title })).toBeHidden();

  await page.getByRole('button', { name: 'Untried' }).click();
  await expect(page.getByRole('heading', { name: curry.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: pasta.title })).toBeHidden();

  await page.getByRole('button', { name: 'Retired' }).click();
  await expect(page.getByRole('heading', { name: retired.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: pasta.title })).toBeHidden();

  await page.getByRole('button', { name: 'All' }).click();

  // Compact searchable AND Tags popover + dismissible active tag pills.
  await page.getByRole('button', { name: 'Tags' }).click();
  const popover = page.getByRole('dialog', { name: 'Filter by tags' });
  await expect(popover).toBeVisible();

  await popover.getByRole('button', { name: /weeknight/ }).click();
  await popover.getByLabel('Filter tag options').fill('ital');
  await popover.getByRole('button', { name: /italian/ }).click();
  await page.keyboard.press('Escape');

  // AND filter (weeknight + italian) narrows to pasta.
  await expect(page.getByRole('heading', { name: pasta.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: curry.title })).toBeHidden();

  // Dismiss "italian" pill -> both weeknight recipes appear.
  await page.getByRole('button', { name: 'Remove tag filter italian' }).click();
  await expect(page.getByRole('heading', { name: curry.title })).toBeVisible();
  await page.getByRole('button', { name: 'Remove tag filter weeknight' }).click();

  // Clicking a tag directly on a Library card filters by that tag without opening the recipe.
  const curryCard = page.locator('article', { hasText: curry.title });
  await curryCard.getByRole('button', { name: 'indian', exact: true }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole('heading', { name: curry.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: pasta.title })).toBeHidden();
  await page.getByRole('button', { name: 'Remove tag filter indian' }).click();

  // Clicking the favourite star directly on a Library card toggles favourite inline.
  await curryCard.getByRole('button', { name: `Add ${curry.title} to favourites` }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(
    curryCard.getByRole('button', { name: `Remove ${curry.title} from favourites` })
  ).toBeVisible();
  await curryCard.getByRole('button', { name: `Remove ${curry.title} from favourites` }).click();
  await expect(
    curryCard.getByRole('button', { name: `Add ${curry.title} to favourites` })
  ).toBeVisible();

  // Live debounced search by ingredient prefix ("garam").
  await page.getByLabel('Search recipes').fill('garam');
  await expect(page.getByRole('heading', { name: curry.title })).toBeVisible();
  await expect(page.getByRole('heading', { name: pasta.title })).toBeHidden();

  // Open Recipe Detail and add a starter-vocabulary tag inline via autocomplete.
  await page.getByRole('heading', { name: curry.title }).click();
  await expect(page).toHaveURL(new RegExp(`/recipes/${curry.id}$`));

  const addTagInput = page.getByLabel('Add tag');
  await addTagInput.click();
  await addTagInput.fill('veg');
  await page.getByRole('option', { name: 'vegetarian' }).click();
  await expect(page.getByRole('button', { name: 'Remove tag vegetarian' })).toBeVisible();
});
