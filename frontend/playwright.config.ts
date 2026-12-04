import { defineConfig } from '@playwright/test';
import os from 'node:os';
import path from 'node:path';

const port = process.env.E2E_PORT ?? '8089';
const baseURL = process.env.E2E_BASE_URL ?? `http://127.0.0.1:${port}`;
const dbPath = path.join(os.tmpdir(), `recipelab-e2e-${process.pid}.db`);
const imagesDir = path.join(os.tmpdir(), `recipelab-e2e-images-${process.pid}`);

export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  retries: process.env.CI ? 1 : 0,
  use: {
    baseURL,
    viewport: { width: 1024, height: 768 },
  },
  webServer: process.env.E2E_BASE_URL
    ? undefined
    : {
        command: '../recipelab',
        url: `${baseURL}/healthz`,
        reuseExistingServer: false,
        timeout: 15_000,
        env: {
          ...process.env,
          APP_ENV: 'dev',
          PORT: port,
          DB_PATH: dbPath,
          LOCAL_IMAGES_DIR: imagesDir,
          ALLOWED_EMAILS: 'stu@example.com',
          DEV_USER_EMAIL: 'stu@example.com',
        },
      },
});
