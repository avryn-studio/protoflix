import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { APIRequestContext } from '@playwright/test'
import { BASE_URL, STATE, STATE_DIR } from './env.ts'

/*
 * Catalogue management (lot F6): a manual correction of a title survives a
 * new scan, and goes away when asked; the review queue says when it is empty
 * (no metadata provider in these runs, so nothing waits for a choice).
 */

test.describe.configure({ mode: 'serial' })

const items = (): Record<string, string> => JSON.parse(readFileSync(join(STATE_DIR, 'items.json'), 'utf8'))

let admin: APIRequestContext
let csrf = ''

test.beforeAll(async () => {
  admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
})

test.afterAll(async () => {
  await admin.dispose()
})

/** A full scan of the test library, until its job is done. */
async function rescan() {
  const libs = (await (await admin.get('/api/v1/libraries')).json()) as { id: string; name: string }[]
  const lib = libs.find((l) => l.name === 'Essais')!
  const since = Date.now()
  const res = await admin.post(`/api/v1/libraries/${lib.id}/scan`, { data: {}, headers: { 'X-CSRF-Token': csrf } })
  expect(res.status(), await res.text()).toBe(202)
  await expect
    .poll(
      async () => {
        const jobs = (await (await admin.get('/api/v1/jobs?limit=20&type=library.scan')).json()) as { items: { state: string; created_at: string }[] }
        return jobs.items.some((j) => Date.parse(j.created_at) >= since - 1000 && j.state === 'succeeded')
      },
      { timeout: 60_000 },
    )
    .toBe(true)
}

test('corriger une fiche : la correction survit à un nouveau scan, puis revient à l’automatique', async ({ page }) => {
  const id = items()['Essai Direct']
  await page.goto(`/titre/${id}`)
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Essai Direct')

  await page.getByRole('button', { name: 'Corriger la fiche' }).click()
  const panel = page.getByRole('dialog', { name: 'Corriger la fiche' })
  const title = panel.getByLabel('Titre', { exact: true })
  await expect(title).toHaveValue('Essai Direct')
  await title.fill('Essai Direct corrigé')
  await panel.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(panel).toBeHidden()
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Essai Direct corrigé')

  // A scan reads the file name again: the locked title stays.
  await rescan()
  await page.reload()
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Essai Direct corrigé')

  // Back to the automatic value: the name read from the file.
  await page.getByRole('button', { name: 'Corriger la fiche' }).click()
  // Only the corrected field is marked, and only it offers the way back.
  await expect(panel.getByText('Corrigé à la main')).toHaveCount(1)
  await expect(panel.getByRole('button', { name: 'Revenir à l’automatique' })).toHaveCount(1)
  await panel.getByRole('button', { name: 'Revenir à l’automatique' }).click()
  await panel.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(panel).toBeHidden()
  await expect(page.getByRole('heading', { level: 1 })).not.toContainText('corrigé')
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Essai Direct')
})

test('à identifier : la file vide le dit', async ({ page }) => {
  await page.goto('/admin/identifier')
  await expect(page.getByRole('heading', { name: 'À identifier' })).toBeVisible()
  // After the requests' scenarios, a film database has looked for the title made automatic
  // again above: it waits here, and leaves the queue as it is.
  const empty = page.getByText('Rien à identifier')
  const leave = page.getByRole('button', { name: 'Laisser tel quel' })
  await expect(empty.or(leave).first()).toBeVisible()
  if (!(await empty.isVisible())) {
    await expect(leave).toHaveCount(1)
    await leave.click()
  }
  await expect(empty).toBeVisible()
})

test('tâches : les terminées viennent du serveur, et le détail montre chaque tentative', async ({ page }) => {
  await page.goto('/admin/taches')
  await page.getByRole('radio', { name: /Terminées/ }).click()
  // A pass over the library is one row: its steps unfold under it.
  await page.getByRole('button', { name: /^Voir les étapes du passage sur « Essais »/ }).first().click()
  const scan = page.getByRole('button', { name: /^Détail de la tâche Scan/ }).first()
  await expect(scan).toBeVisible()
  await scan.click()
  const panel = page.getByRole('dialog')
  await expect(panel.getByText('Tentative 1')).toBeVisible()
  await expect(panel.getByText('Réussie').first()).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(panel).toBeHidden()
})

test('bibliothèques : « Copier le chemin » met le chemin complet dans le presse-papiers', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.goto('/admin/bibliotheques')
  const copy = page.getByRole('button', { name: /^Copier le chemin : / }).first()
  await expect(copy).toBeVisible()
  const path = ((await copy.getAttribute('aria-label')) ?? '').replace(/^Copier le chemin\s:\s/, '')
  await copy.click()
  await expect(page.getByRole('status').filter({ hasText: 'Chemin copié' })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(path)
})

test('mes langues : son et sous-titres dans l’ordre choisi, gardés au rechargement', async ({ page }) => {
  await page.goto('/compte')
  const audio = page.getByLabel('Ajouter une langue à « Langues du son »')
  await audio.selectOption({ label: 'Japonais' })
  await audio.locator('..').locator('..').getByRole('button', { name: 'Ajouter' }).click()
  await expect(page.getByRole('button', { name: 'Retirer Japonais' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('button', { name: 'Retirer Japonais' })).toBeVisible()
  // The subtitles' own languages are in their section.
  await page.goto('/compte#sous-titres')
  await expect(page.getByRole('button', { name: 'Retirer Français' })).toBeVisible()
  await page.goto('/compte#lecture')
  // Back as it was, for the other scenarios.
  await page.getByRole('button', { name: 'Retirer Japonais' }).click()
  await expect(page.getByRole('button', { name: 'Retirer Japonais' })).toHaveCount(0)
})
