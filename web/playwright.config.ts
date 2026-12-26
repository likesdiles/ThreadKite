import { defineConfig } from '@playwright/test'
export default defineConfig({
  testDir: 'tests',
  workers: process.env.CI_WEB_WORKERS === '2' ? 2 : 1,
  reporter: 'line',
  timeout: 35000,
  projects: [
    { name: 'chromium', use: { browserName: 'chromium' } },
    { name: 'webkit', use: { browserName: 'webkit', colorScheme: 'dark' } },
  ],
})
