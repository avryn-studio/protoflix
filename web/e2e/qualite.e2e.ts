import { execFileSync } from 'node:child_process'
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, statSync, truncateSync, utimesSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { fixtures } from './media.ts'
import { administrator, dropLibrary, fits } from './people.ts'

/*
 * « Contrôle qualité » (ADR 0072) on real files: a film cut half way, the same film twice,
 * a soundtrack whose title and label disagree, and a sound one. What it finds, putting a
 * finding aside and back, reading a file whole; and not a byte of the films changed.
 */

test.describe.configure({ mode: 'serial' })

const dir = mkdtempSync(join(tmpdir(), 'protoflix-qualite-'))
const shots = process.env.E2E_SHOTS
const shot = async (page: Page, name: string) => {
  if (!shots) return
  await page.waitForTimeout(900)
  await page.screenshot({ path: join(shots, `qualite-${name}.png`), fullPage: true })
}
const kind = (page: Page, name: string) => page.getByRole('region', { name: new RegExp(`^${name}`) })

const films = {
  cut: 'Essai Coupé (2016)/Essai Coupé (2016).mkv',
  one: 'Essai Double (2017)/Essai Double (2017).mkv',
  two: 'Essai Double (2017)/Essai Double (2017) - copie.mkv',
  label: 'Essai Étiquette (2018)/Essai Étiquette (2018).mkv',
}
const at = (f: string) => join(dir, ...f.split('/'))
const seen = () => Object.values(films).map((f) => [f, statSync(at(f)).size, statSync(at(f)).mtimeMs])

let library = ''
let before: ReturnType<typeof seen>
let admin: Awaited<ReturnType<typeof administrator>>

test.beforeAll(async () => {
  const source = resolve(import.meta.dirname, '.media', fixtures.find((f) => f.key === 'remux')!.file)
  for (const f of Object.values(films)) mkdirSync(join(at(f), '..'), { recursive: true })
  for (const f of [films.cut, films.one, films.two]) copyFileSync(source, at(f))
  truncateSync(at(films.cut), Math.round(statSync(source).size / 2))
  execFileSync(process.env.PROTOFLIX_FFMPEG_PATH || 'ffmpeg', ['-v', 'error', '-i', source, '-map', '0:v', '-map', '0:a', '-c', 'copy', '-metadata:s:a:0', 'language=eng', '-metadata:s:a:0', 'title=Français 5.1', at(films.label)])
  const old = new Date(Date.now() - 3_600_000)
  for (const f of Object.values(films)) utimesSync(at(f), old, old)
  before = seen()

  admin = await administrator()
  const lib = await admin.send('POST', '/api/v1/libraries', { name: 'Contrôle', kind: 'movies', paths: [dir] })
  expect(lib.status(), await lib.text()).toBe(201)
  library = ((await lib.json()) as { id: string }).id
  expect((await admin.send('POST', `/api/v1/libraries/${library}/scan`)).ok()).toBe(true)
})

test.afterAll(async () => {
  await admin.send('PATCH', '/api/v1/admin/modules/library.quality', { enabled: false })
  await dropLibrary(admin, library)
  await admin.api.dispose()
  rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 })
})

test('éteint, la page le dit ; allumé, il trouve ce qui cloche et le dit simplement', async ({ page }) => {
  test.slow()
  await page.goto('/admin/serveur/qualite')
  await expect(page.getByText('Le contrôle qualité est désactivé')).toBeVisible()
  const on = await admin.send('PATCH', '/api/v1/admin/modules/library.quality', { enabled: true })
  expect(on.ok(), await on.text()).toBe(true)
  await expect(page.getByRole('heading', { name: 'Contrôle', exact: true })).toBeVisible()
  await expect(async () => {
    const now = page.getByRole('button', { name: 'Contrôler maintenant' })
    if (await now.isEnabled()) await now.click()
    await expect(kind(page, 'Coupés')).toBeVisible({ timeout: 8_000 })
    await expect(kind(page, 'Doublons')).toBeVisible({ timeout: 1_000 })
    await expect(kind(page, 'Langues mal étiquetées')).toContainText('Essai Étiquette', { timeout: 1_000 })
  }).toPass({ timeout: 120_000 })

  const cut = kind(page, 'Coupés').getByRole('listitem')
  await expect(cut).toHaveCount(1)
  await expect(cut).toContainText('Essai Coupé')
  await expect(cut).toContainText(/S’arrête à .* annoncées/)
  const twice = kind(page, 'Doublons')
  await expect(twice).toContainText('Essai Double (2017).mkv')
  await expect(twice).toContainText('Essai Double (2017) - copie.mkv')
  await fits(page)
  await shot(page, 'constats')
  for (const width of [768, 390, 320]) {
    await page.setViewportSize({ width, height: 844 })
    await fits(page)
    await shot(page, `${width}`)
  }
})

test('un constat s’ignore, se retrouve et se reprend', async ({ page }) => {
  await page.goto('/admin/serveur/qualite')
  await page.getByRole('button', { name: /^Ignorer : Essai Double/ }).click()
  await expect(kind(page, 'Doublons')).toHaveCount(0)
  await page.getByRole('radio', { name: /^Ignorés/ }).click()
  await expect(kind(page, 'Doublons')).toBeVisible()
  await shot(page, 'ignores')
  await page.getByRole('button', { name: /^Reprendre : Essai Double/ }).click()
  await expect(kind(page, 'Doublons')).toHaveCount(0)
  await page.getByRole('radio', { name: /^À regarder/ }).click()
  await expect(kind(page, 'Doublons')).toBeVisible()
})

test('un fichier se lit en entier, et aucun film n’a changé', async ({ page }) => {
  test.setTimeout(300_000) // it runs at a low priority: a busy computer makes it wait
  await page.goto('/admin/serveur/qualite')
  const whole = page.getByRole('region', { name: 'Lire un fichier en entier' })
  await whole.getByRole('searchbox').fill('zzzz')
  await expect(whole.getByText('Aucun fichier trouvé.')).toBeVisible()
  await whole.getByRole('searchbox').fill('Étiquette')
  await whole.getByRole('button', { name: /Lire en entier/ }).click()
  await expect(whole.getByText(/Lu en entier .*sans erreur/)).toBeVisible({ timeout: 240_000 })
  await shot(page, 'lu')
  await kind(page, 'Coupés').getByRole('link', { name: /Voir le titre/ }).click()
  await expect(page.getByRole('heading', { level: 1, name: /Essai Coupé/ })).toBeVisible()
  expect(seen()).toEqual(before)
})
