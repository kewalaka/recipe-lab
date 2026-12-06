import { expect, test } from '@playwright/test';

test('Countertop Dock shell renders and creates + views a Recipe via unified Quick Import', async ({
  page,
}, testInfo) => {
  const uniqueTitle = `Sourdough Focaccia ${testInfo.retry}-${Date.now()}`;

  await page.goto('/');

  // Variant B Countertop Dock tabs are visible (3 primary tabs; Import is unified into + New Recipe).
  const nav = page.getByRole('navigation', { name: 'Primary navigation' });
  await expect(nav.getByRole('button', { name: 'Meals & Ideas' })).toBeVisible();
  await expect(nav.getByRole('button', { name: 'Library' })).toBeVisible();
  await expect(nav.getByRole('button', { name: 'Experiments' })).toBeVisible();
  await expect(nav.getByRole('button', { name: 'Import' })).toHaveCount(0);

  // Clicking "+ New Recipe" from Library opens Quick Import directly.
  await page.getByRole('button', { name: 'New Recipe' }).click();
  await expect(page.getByRole('heading', { name: 'Quick Import' })).toBeVisible();

  await page
    .getByLabel('Paste recipe text')
    .fill(
      `${uniqueTitle}\n\nIngredients:\n- 500 g strong bread flour\n\nMethod:\n1. Whisk flour, water, and starter until shaggy.`
    );
  await page.getByRole('button', { name: 'Extract Recipe' }).click();

  await expect(page.getByRole('form', { name: 'Review imported recipe' })).toBeVisible();
  await page.getByLabel('Description').fill('Overnight tray bake with rosemary');
  await page.getByLabel('Servings').fill('8');
  await page.getByLabel('Unit', { exact: true }).fill('slices');
  await page.getByLabel('Prep (min)').fill('30');
  await page.getByLabel('Cook (min)').fill('25');
  await page.getByLabel('Draft ingredient 1 note').fill('high protein');
  await page.getByLabel('Notes').fill('Finish with flaky sea salt.');

  await page.getByRole('button', { name: '+ Add source' }).click();
  await page.getByLabel('Draft source 1 label').fill('Kenji Focaccia');
  await page.getByLabel('Draft source 1 URL').fill('https://example.com/focaccia');

  await page.getByRole('button', { name: 'Save to Library' }).click();

  // Recipe detail renders with Untried status, Active version, ingredients, steps, and source.
  await expect(page).toHaveURL(/\/recipes\/.+/);
  await expect(page.getByRole('heading', { name: uniqueTitle })).toBeVisible();
  await expect(page.getByText('Untried')).toBeVisible();
  await expect(page.getByText('500 g')).toBeVisible();
  await expect(page.getByText('strong bread flour')).toBeVisible();
  await expect(page.getByText('Whisk flour, water, and starter until shaggy.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Kenji Focaccia' })).toBeVisible();

  // Reloading the page fetches the persisted recipe from GET /api/recipes/{id}.
  await page.reload();
  await expect(page.getByRole('heading', { name: uniqueTitle })).toBeVisible();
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

  // Redirects to saved Recipe detail view with Untried + Cook Next state and clean ingredients without Original line.
  await expect(page).toHaveURL(/\/recipes\/.+/);
  await expect(page.getByRole('heading', { name: expectedNormalizedTitle })).toBeVisible();
  await expect(page.getByText('Untried', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Cook Next' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByText('Original: 1 lb zucchini, grated')).toHaveCount(0);
});

test('Quick Import handles Stage 1 & 2 duplicates, dead/Wayback recovery, hero photo toggle, and blocked paste fallback', async ({
  page,
}, testInfo) => {
  const suffix = `${testInfo.retry}-${Date.now()}`;
  const existingTitle = `Anzac Biscuits ${suffix}`;
  const waybackTitle = `Archived Ginger Crunch ${suffix}`;
  const blockedTitle = `Paywalled Lamingtons ${suffix}`;
  const canonicalSlug = `anzac-biscuits-${suffix}`;

  // Seed an existing recipe via API (with X-Requested-With: fetch) to test real Stage 1 & Stage 2 duplicate checks.
  const seedRes = await page.request.post('/api/recipes', {
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    data: {
      title: existingTitle,
      description: 'Crisp golden oat biscuits',
      servings: 12,
      servings_unit: 'biscuits',
      ingredients: [{ qty: 150, unit: 'g', item: 'rolled oats' }],
      steps: [{ text: 'Bake at 180°C for 15 minutes.' }],
      sources: [
        {
          kind: 'url',
          label: 'Edmonds Cookery',
          url: `https://recipes.example.com/baking/${canonicalSlug}`,
        },
      ],
    },
  });
  expect(seedRes.ok()).toBeTruthy();

  // Intercept only the simulated external dead/Wayback and blocked URLs; pass all other /api/import calls through to the real Go backend.
  await page.route('/api/import', async (route) => {
    const body = route.request().postDataJSON() as {
      url?: string;
      text?: string;
      try_wayback?: boolean;
    };

    if (body.url === 'https://dead.example.com/recipes/ginger-crunch' && !body.try_wayback) {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          status: 'dead',
          url: body.url,
          reason: 'The recipe page returned HTTP 404 (not found).',
          can_try_wayback: true,
        }),
      });
      return;
    }

    if (body.url === 'https://dead.example.com/recipes/ginger-crunch' && body.try_wayback) {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          status: 'ok',
          draft: {
            title: waybackTitle,
            description: 'Recovered from the Internet Archive',
            servings: 12,
            servings_unit: 'slices',
            prep_time_min: 15,
            cook_time_min: 25,
            ingredients: [{ qty: 150, unit: 'g', item: 'butter' }],
            steps: [{ text: 'Bake shortbread base and pour over ginger icing.' }],
            notes: '',
            tags: ['baking', 'slice'],
            sources: [
              {
                kind: 'url',
                label: 'dead.example.com',
                url: 'https://dead.example.com/recipes/ginger-crunch',
                canonical_url: 'https://dead.example.com/recipes/ginger-crunch',
              },
              {
                kind: 'wayback',
                label: 'Wayback Machine',
                url: 'https://web.archive.org/web/20230615120000id_/https://dead.example.com/recipes/ginger-crunch',
                canonical_url:
                  'https://web.archive.org/web/20230615120000id_/https://dead.example.com/recipes/ginger-crunch',
              },
            ],
            candidate_image_url: 'https://dead.example.com/images/ginger-crunch.jpg',
          },
          raw_source: '<h1>Ginger Crunch</h1>',
          retried_smarter_pass: false,
          possible_duplicate: null,
        }),
      });
      return;
    }

    if (body.url === 'https://blocked.example.com/recipes/lamingtons') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          status: 'blocked',
          url: body.url,
          reason:
            'This site blocked automated access (paywall or bot protection). Copy and paste the recipe text below.',
          attached_source: {
            kind: 'url',
            label: 'blocked.example.com',
            url: 'https://blocked.example.com/recipes/lamingtons',
            canonical_url: 'https://blocked.example.com/recipes/lamingtons',
          },
        }),
      });
      return;
    }

    await route.continue();
  });

  await page.goto('/import');

  // 1. Stage 1 pre-fetch duplicate warning (scheme/www/trailing-slash/utm/wprm normalized by real Go backend).
  await page
    .getByLabel('Recipe URL')
    .fill(
      `http://www.recipes.example.com/baking/${canonicalSlug}/?utm_source=pinterest&fbclid=abc#wprm-recipe-container-99`
    );
  await page.getByRole('button', { name: 'Extract Recipe' }).click();

  const dupBanner = page.getByTestId('import-duplicate-banner');
  await expect(dupBanner).toBeVisible();
  await expect(dupBanner).toContainText('Already in your Library');
  await expect(dupBanner).toContainText(existingTitle);

  // 2. Dead URL -> Try Wayback Machine recovery attaches BOTH original URL and Wayback URL Sources + hero photo toggle.
  await page.getByLabel('Recipe URL').fill('https://dead.example.com/recipes/ginger-crunch');
  await page.getByRole('button', { name: 'Extract Recipe' }).click();

  const deadBanner = page.getByTestId('import-dead-banner');
  await expect(deadBanner).toBeVisible();
  await expect(deadBanner).toContainText('HTTP 404');

  await deadBanner.getByRole('button', { name: 'Try Wayback Machine' }).click();
  await expect(page.getByRole('form', { name: 'Review imported recipe' })).toBeVisible();
  await expect(page.getByLabel('Title')).toHaveValue(waybackTitle);
  await expect(page.getByLabel('Draft source 1 kind')).toHaveValue('url');
  await expect(page.getByLabel('Draft source 1 URL')).toHaveValue(
    'https://dead.example.com/recipes/ginger-crunch'
  );
  await expect(page.getByLabel('Draft source 2 kind')).toHaveValue('wayback');
  await expect(page.getByLabel('Draft source 2 URL')).toHaveValue(/web\.archive\.org\/web\//);

  // Candidate hero photo preview & keep/discard toggle works.
  const toggleBtn = page.getByTestId('toggle-candidate-image');
  await expect(toggleBtn).toHaveAttribute('aria-pressed', 'true');
  await expect(toggleBtn).toContainText('Discard photo');
  await toggleBtn.click();
  await expect(toggleBtn).toHaveAttribute('aria-pressed', 'false');
  await expect(toggleBtn).toContainText('Keep photo');

  // 3. Blocked URL drops straight into Paste recipe text with original URL pre-attached as a Source, and Stage 2 duplicate warning works.
  await page.getByLabel('Recipe URL').fill('https://blocked.example.com/recipes/lamingtons');
  await page.getByRole('button', { name: 'Extract Recipe' }).click();

  await expect(page.getByTestId('import-blocked-banner')).toBeVisible();
  await expect(page.getByTestId('attached-source-pill')).toContainText(
    'https://blocked.example.com/recipes/lamingtons'
  );
  await expect(page.getByLabel('Recipe URL')).toHaveValue('');

  // First extract with existingTitle to verify Stage 2 possible_duplicate banner on real backend.
  await page
    .getByLabel('Paste recipe text')
    .fill(
      `${existingTitle} Recipe!\n\nIngredients:\n- 200 g sponge cake\n\nMethod:\n1. Coat in chocolate icing.`
    );
  await page.getByRole('button', { name: 'Extract Recipe' }).click();
  await expect(page.getByTestId('possible-duplicate-banner')).toContainText(existingTitle);

  // Update title to unique blockedTitle and save; verify pre-attached Source from the blocked URL is persisted.
  await page.getByLabel('Title').fill(blockedTitle);
  await page.getByRole('button', { name: 'Save to Library' }).click();

  await expect(page).toHaveURL(/\/recipes\/.+/);
  await expect(page.getByRole('heading', { name: blockedTitle })).toBeVisible();
  await expect(page.getByRole('link', { name: 'blocked.example.com' })).toHaveAttribute(
    'href',
    'https://blocked.example.com/recipes/lamingtons'
  );
});

// Minimal valid 2x2 RGB PNG for hero photo upload smoke test.
const samplePngBuffer = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAEklEQVR4nGO4U6Fxp0KDAUIBACxuBfGKodtLAAAAAElFTkSuQmCC',
  'base64'
);

test('Recipe Detail supports in-place editing, status toggles, and hero photo upload', async ({
  page,
}, testInfo) => {
  const uniqueGnocchi = `Crispy Gnocchi ${testInfo.retry}-${Date.now()}`;
  const updatedGnocchi = `Brown Butter Sage Gnocchi ${testInfo.retry}-${Date.now()}`;

  // Seed baseline recipe via API with X-Requested-With: fetch.
  const createRes = await page.request.post('/api/recipes', {
    headers: {
      'Content-Type': 'application/json',
      'X-Requested-With': 'fetch',
    },
    data: {
      title: uniqueGnocchi,
      description: 'Pan-fried gnocchi with sage',
      servings: 4,
      servings_unit: 'servings',
      ingredients: [{ qty: 500, unit: 'g', item: 'potato gnocchi' }],
      steps: [{ text: 'Pan-fry gnocchi in butter.' }],
      sources: [{ kind: 'person', label: 'Family Notebook', url: '' }],
    },
  });
  expect(createRes.ok()).toBeTruthy();
  const created = (await createRes.json()) as { id: string };

  await page.goto(`/recipes/${encodeURIComponent(created.id)}`);
  await expect(page.getByRole('heading', { name: uniqueGnocchi })).toBeVisible();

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
  await page.getByLabel('Title').fill(updatedGnocchi);
  await page.getByLabel('Tags').fill('italian, weeknight');
  await page.getByLabel('Cook (min)').fill('12');
  await page.getByLabel('Notes').fill('Finish with grated parmesan.');
  await page.getByLabel('Source 1 label').fill('Updated Notebook');
  await page.getByRole('button', { name: 'Save changes' }).click();

  await expect(page.getByRole('heading', { name: updatedGnocchi })).toBeVisible();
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
  const heroImg = page.getByRole('img', { name: updatedGnocchi });
  await expect(heroImg).toBeVisible();
  await expect(page.getByRole('button', { name: 'Replace photo' })).toBeVisible();

  // Reload and verify all edits, toggles, and hero photo persisted.
  await page.reload();
  await expect(page.getByRole('heading', { name: updatedGnocchi })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Favourite' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: 'Mark Untried' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: 'Cook Next' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('img', { name: updatedGnocchi })).toBeVisible();

  // Remove the hero photo and verify Add photo returns.
  await page.getByRole('button', { name: 'Remove photo' }).click();
  await expect(page.getByRole('button', { name: 'Add photo' })).toBeVisible();
});
