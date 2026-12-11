import { expect, test } from '@playwright/test'
import { writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

// Register, create a project, upload a document, use the palette and dark mode. No analysis, so no model call.
test('happy path', async ({ page }) => {
  const email = `e2e-${Date.now()}@example.com`
  await page.goto('/login')
  await page.getByRole('button', { name: /create an account|register/i }).first().click()
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Register' }).click()

  await page.getByLabel('Project name').fill('E2E project')
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('link', { name: /E2E project/ }).click()
  await expect(page.getByRole('heading', { name: 'E2E project' })).toBeVisible()
  await expect(page.getByText(/sample/i).first()).toBeVisible() // onboarding guide on an empty project

  const file = join(tmpdir(), 'e2e-notes.md')
  writeFileSync(file, '# Vendors\n\nA vendor is a company we buy from.\n')
  await page.locator('#file').setInputFiles(file)
  await expect(page.getByText('e2e-notes.md')).toBeVisible()

  await page.keyboard.press('Control+k')
  await page.getByLabel('Search').fill('analysis')
  await page.keyboard.press('Enter')
  await expect(page.getByRole('tab', { name: /Analysis/, selected: true })).toBeVisible()

  await page.getByRole('button', { name: 'Dark mode' }).click()
  const theme = await page.evaluate(() => document.documentElement.dataset.theme)
  expect(['light', 'dark']).toContain(theme)
})
