import { expect, test } from '@playwright/test';
import fs from 'node:fs/promises';

test('Settings and Profile update instance config, member preferences, and trigger JSON backup export', async ({
  page,
  request,
}) => {
  const suffix = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
  const recipeTitle = `Exported Rosemary Focaccia ${suffix}`;

  // Explicitly seed starting member preferences and instance settings so CI retries start from a known baseline.
  const seedProfileRes = await request.patch('/api/me/profile', {
    data: { display_name: 'Stu', wake_lock_default: true },
  });
  expect(seedProfileRes.ok()).toBeTruthy();

  const seedSettingsRes = await request.patch('/api/settings', {
    data: { cookbook_title: 'Recipe Lab', timezone: 'Pacific/Auckland' },
  });
  expect(seedSettingsRes.ok()).toBeTruthy();

  const createRes = await request.post('/api/recipes', {
    data: {
      title: recipeTitle,
      description: 'Tray bake for backup export verification',
      servings: 6,
      servings_unit: 'pieces',
      ingredients: [{ qty: 450, unit: 'g', item: 'bread flour' }],
      steps: [{ text: 'Stretch and bake until golden.' }],
      sources: [{ kind: 'url', label: 'Kitchen Notes', url: 'https://example.com/rosemary' }],
      tags: ['baking', 'italian'],
    },
  });
  expect(createRes.ok()).toBeTruthy();

  await page.goto('/');

  // 1. Navigate to Profile via top-right action, update display name and Cook Mode wake-lock default.
  await page.getByRole('button', { name: 'Profile' }).click();
  await expect(page.getByRole('heading', { name: 'Profile' })).toBeVisible();

  const displayNameInput = page.getByLabel('Display name');
  await expect(displayNameInput).toBeVisible();
  await displayNameInput.fill('Stuart Mace');

  const wakeLockCheckbox = page.getByLabel('Keep screen awake in Cook Mode by default');
  await expect(wakeLockCheckbox).toBeChecked();
  await wakeLockCheckbox.uncheck();

  await page.getByRole('button', { name: 'Save Profile' }).click();
  await expect(page.getByRole('status')).toContainText('Profile saved');

  // Verify persisted profile via GET /api/me.
  const meRes = await request.get('/api/me');
  expect(meRes.ok()).toBeTruthy();
  const meData = (await meRes.json()) as { display_name: string; wake_lock_default: boolean };
  expect(meData.display_name).toBe('Stuart Mace');
  expect(meData.wake_lock_default).toBe(false);

  // 2. Navigate to Settings via top-right action, update cookbook title and timezone.
  await page.getByRole('button', { name: 'Settings' }).click();
  await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible();

  await page.getByLabel('Cookbook title').fill('Mace Household Cookbook');
  await page.getByLabel('Household timezone').fill('Australia/Sydney');
  await page.getByRole('button', { name: 'Save Settings' }).click();

  await expect(page.getByRole('status')).toContainText('Settings saved');
  await expect(page.locator('header')).toContainText('Mace Household Cookbook');

  // 3. Trigger one-click JSON backup download and verify exported contents.
  const downloadPromise = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Download JSON backup' }).click();
  const download = await downloadPromise;

  expect(download.suggestedFilename()).toMatch(/^recipe-lab-backup-\d{4}-\d{2}-\d{2}\.json$/);
  const downloadPath = await download.path();
  expect(downloadPath).toBeTruthy();
  const rawBackup = await fs.readFile(downloadPath!, 'utf8');
  const backup = JSON.parse(rawBackup) as {
    instance_config: { cookbook_title: string; timezone: string };
    tags: string[];
    recipes: Array<{ title: string; versions: unknown[]; sources: unknown[] }>;
    recipe_versions: unknown[];
    sources: unknown[];
    meal_entries: unknown[];
  };

  expect(backup.instance_config.cookbook_title).toBe('Mace Household Cookbook');
  expect(backup.instance_config.timezone).toBe('Australia/Sydney');
  expect(backup.tags).toEqual(expect.arrayContaining(['baking', 'italian']));
  const exportedRecipe = backup.recipes.find((r) => r.title === recipeTitle);
  expect(exportedRecipe).toBeDefined();
  expect(exportedRecipe!.versions.length).toBeGreaterThanOrEqual(1);
  expect(exportedRecipe!.sources.length).toBe(1);
  expect(Array.isArray(backup.recipe_versions)).toBe(true);
  expect(Array.isArray(backup.sources)).toBe(true);
  expect(Array.isArray(backup.meal_entries)).toBe(true);

  // Reset cookbook title back to Recipe Lab so subsequent tests sharing the server see the default.
  await request.patch('/api/settings', {
    data: { cookbook_title: 'Recipe Lab', timezone: 'Pacific/Auckland' },
  });
});
