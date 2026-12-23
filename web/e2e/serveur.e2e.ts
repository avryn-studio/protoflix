import { spawn } from 'node:child_process'
import type { ChildProcess } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { APIRequestContext, Page } from '@playwright/test'
import { API_PORT, STATE_DIR } from './env.ts'

/*
 * Gestion › Serveur on a real server: its map, its sections, its settings,
 * and the links between servers, made with a second throwaway server of this
 * machine (ADR 0050).
 */

const PEER_PORT = API_PORT + 100
const PEER = `http://127.0.0.1:${PEER_PORT}`
let peer: ChildProcess
let data = ''
let bruno: APIRequestContext
let csrf = ''

const said = async <T>(r: ReturnType<APIRequestContext['get']>): Promise<T> => {
  const x = await r
  if (!x.ok()) throw new Error(`${x.url()}: ${x.status()} ${await x.text()}`)
  return (x.status() === 204 ? null : await x.json()) as T
}


test.beforeAll(async () => {
  test.setTimeout(180_000)
  data = mkdtempSync(join(tmpdir(), 'protoflix-e2e-b-'))
  const token = randomBytes(9).toString('hex').toUpperCase()
  const bin = process.env.E2E_SERVER_BIN ?? join(STATE_DIR, process.platform === 'win32' ? 'protoflix.exe' : 'protoflix')
  peer = spawn(bin, ['serve'], {
    env: { ...process.env, PROTOFLIX_HTTP_ADDR: `127.0.0.1:${PEER_PORT}`, PROTOFLIX_DATA_DIR: data, PROTOFLIX_AUTO_MIGRATE: 'true', PROTOFLIX_LOG_LEVEL: 'error', PROTOFLIX_SETUP_TOKEN: token, PROTOFLIX_FEDERATION_LOOPBACK: 'true' },
    stdio: ['ignore', 'inherit', 'inherit'],
  })
  bruno = await request.newContext({ baseURL: PEER, extraHTTPHeaders: { Origin: PEER }, storageState: { cookies: [], origins: [] } })
  await expect.poll(async () => (await bruno.get('/livez').catch(() => null))?.ok() ?? false, { timeout: 150_000 }).toBe(true)
  await said(bruno.post('/api/v1/setup', { data: { setup_token: token, email: 'bruno@protoflix.test', password: randomBytes(18).toString('base64url'), display_name: 'Bruno', device: { name: 'Playwright', client: 'protoflix-web' } } }))
  csrf = (await bruno.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  await said(bruno.put('/api/v1/admin/server/name', { headers: { 'X-CSRF-Token': csrf }, data: { name: 'Chez Bruno' } }))
})

test.afterAll(async () => {
  await bruno?.dispose()
  const gone = new Promise((done) => peer.once('exit', done))
  peer.kill()
  await Promise.race([gone, new Promise((done) => setTimeout(done, 10_000))])
  try {
    rmSync(data, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 })
  } catch {
    /* Windows still holds a file: the system clears its temporary folder */
  }
})

// A read dropped by leaving a page can make the server ask for an error report: put off, as an admin would.
test.beforeEach(async ({ page }) => {
  const later = page.getByRole('dialog', { name: /a rencontré/ }).getByRole('button', { name: 'Plus tard' })
  await page.addLocatorHandler(later, () => later.click())
})

const fits = async (page: Page) => expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)

/** The change reached the server: only then may the page be left. */
const saved = (page: Page, act: () => Promise<unknown>) => Promise.all([page.waitForResponse((r) => ['PUT', 'PATCH', 'POST'].includes(r.request().method()) && r.ok()), act()])

const onMap = (page: Page, name: string) => page.getByRole('navigation', { name: 'Sections du serveur' }).getByRole('link', { name: new RegExp(`^${name}`) })

const sections = [
  ['Lecture', 'lecture'],
  ['Conversion vidéo', 'conversion'],
  ['Stockage', 'stockage'],
  ['Gardien de la bibliothèque', 'gardien'],
  ['Mises à jour', 'mises-a-jour'],
  ['Erreurs récentes', 'erreurs'],
  ['Liens entre serveurs', 'liens'],
  ['Sauvegarde hors site', 'sauvegarde'],
  ['Notifications ailleurs', 'notifications'],
  ['Workers distants', 'workers'],
] as const

for (const width of [390, 1280, 1920]) {
  test(`chaque section s’ouvre depuis l’état du serveur, à ${width} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    for (const [name, slug] of sections) {
      await page.goto('/admin/serveur')
      await expect(page.getByRole('heading', { level: 1, name: 'Serveur' })).toBeVisible()
      await fits(page)
      await onMap(page, name).click()
      await expect(page).toHaveURL(new RegExp(`/admin/serveur/${slug}$`))
      await expect(page.getByRole('heading', { level: 1, name })).toBeVisible()
      await expect(page).toHaveTitle(new RegExp(name))
      await fits(page)
    }
    await page.goBack()
    await expect(page.getByRole('heading', { level: 1, name: 'Serveur' })).toBeVisible()
  })
}

test('le contrôle qualité a sa place sur la carte tant que son module est allumé', async ({ page }) => {
  await page.goto('/admin/serveur')
  await expect(onMap(page, 'Lecture')).toBeVisible()
  await expect(onMap(page, 'Contrôle qualité')).toHaveCount(0)
  const turn = async (enabled: boolean) => {
    const token = (await page.context().cookies()).find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
    const r = await page.request.patch('/api/v1/admin/modules/library.quality', { data: { enabled }, headers: { 'X-CSRF-Token': token, Origin: new URL(page.url()).origin } })
    expect(r.ok(), await r.text()).toBe(true)
  }
  await turn(true)
  try {
    await page.reload()
    await onMap(page, 'Contrôle qualité').click()
    await expect(page).toHaveURL(/\/admin\/serveur\/qualite$/)
    await expect(page.getByRole('heading', { level: 1, name: 'Contrôle qualité' })).toBeVisible()
    await expect(page).toHaveTitle(/Contrôle qualité/)
    await fits(page)
    await page.goBack()
    await expect(onMap(page, 'Contrôle qualité')).toBeFocused()
    if (process.env.E2E_SHOTS) await page.waitForTimeout(3000)
    if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/serveur-qualite.png` })
  } finally {
    await turn(false)
  }
})

test('au clavier : on entre dans une section, puis on retrouve sa place', async ({ page }) => {
  await page.goto('/admin/serveur')
  const storage = onMap(page, 'Stockage')
  await storage.focus()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('region', { name: 'Stockage' })).toBeFocused()
  await page.goBack()
  await expect(onMap(page, 'Stockage')).toBeFocused()
})

test('sans animations quand le système les refuse', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/admin/serveur')
  await expect(onMap(page, 'Stockage')).toBeVisible()
  // The page's own short fade between two addresses stays (index.css): it moves nothing.
  const moving = () =>
    page.evaluate(() =>
      document
        .getAnimations()
        .filter((a) => a.playState === 'running' && Number(a.effect?.getComputedTiming().duration) > 20 && !((a.effect as KeyframeEffect).pseudoElement ?? '').endsWith('(root)'))
        .map((a) => `${(a as CSSAnimation).animationName} ${(a.effect as KeyframeEffect).pseudoElement ?? (a.effect as KeyframeEffect).target?.className}`),
    )
  expect(await moving()).toEqual([])
  await onMap(page, 'Lecture').click()
  await expect(page.getByRole('heading', { level: 1, name: 'Lecture' })).toBeVisible()
  expect(await moving()).toEqual([])
})

test('les réglages principaux se changent sur place et restent', async ({ page }) => {
  await page.goto('/admin/serveur/general')
  await page.getByLabel('Nom du serveur').fill('Salon')
  await saved(page, () => page.getByRole('button', { name: 'Enregistrer' }).click())
  await page.goto('/admin/serveur')
  await expect(page.getByText('Salon', { exact: true })).toBeVisible()

  await page.goto('/admin/serveur/lecture')
  const first = page.getByRole('switch', { name: 'Priorité à la lecture' })
  await expect(first).toBeChecked()
  await saved(page, () => first.click())
  await expect(first).not.toBeChecked()
  await saved(page, () => page.getByRole('radio', { name: 'Jamais de pause' }).click())
  await expect(page.getByRole('radio', { name: 'Jamais de pause' })).toHaveAttribute('aria-checked', 'true')
  await page.reload()
  await expect(first).not.toBeChecked()
  await expect(page.getByRole('radio', { name: 'Jamais de pause' })).toHaveAttribute('aria-checked', 'true')
  await saved(page, () => first.click())
  await expect(first).toBeChecked()
  await saved(page, () => page.getByRole('radio', { name: 'Toujours la meilleure qualité' }).click())

  await page.goto('/admin/serveur/conversion')
  const eco = page.getByRole('radio', { name: /Économie d’énergie/ })
  await saved(page, () => eco.click())
  await expect(eco).toBeChecked()
  await page.reload()
  await expect(eco).toBeChecked()
  await saved(page, () => page.getByRole('radio', { name: /Performances modérées/ }).click())
})

test('les liens ne sont que dans l’administration', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: /compte|Essais/i }).first().click()
  await expect(page.getByRole('menuitem', { name: /déconnecter/i }).or(page.getByRole('button', { name: /déconnecter/i })).first()).toBeVisible()
  await expect(page.getByText('Liens entre serveurs')).toHaveCount(0)
  for (const old of ['/liens', '/admin/liens']) {
    await page.goto(old)
    await expect(page).toHaveURL(/\/admin\/serveur\/liens$/)
    await expect(page.getByRole('heading', { level: 1, name: 'Liens entre serveurs' })).toBeVisible()
  }
})

test('inviter : un message prêt, une invitation en attente, puis reprise', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.goto('/admin/serveur/liens')
  await page.getByRole('link', { name: 'Inviter un serveur' }).click()
  await expect(page).toHaveURL(/liens\/inviter$/)
  await expect(page.getByRole('heading', { level: 2, name: 'Inviter un serveur' })).toBeFocused()
  await page.getByLabel('Pour qui').fill('Chez Alice')
  await page.getByRole('button', { name: 'Créer le code' }).click()
  await expect(page.getByRole('textbox').filter({ hasText: 'pf-' }).or(page.locator('textarea')).first()).toBeVisible()
  const pending = page.getByRole('region', { name: /attente/ })
  await expect(pending.getByText('Chez Alice')).toBeVisible()
  await pending.getByRole('button').click()
  await expect(pending).toHaveCount(0)
})

test('accepter, partager, limiter, suspendre, puis défaire un lien', async ({ page }) => {
  const { code } = await said<{ code: string }>(bruno.post('/api/v1/federation/invites', { headers: { 'X-CSRF-Token': csrf }, data: { label: 'Essais', addresses: [PEER] } }))
  await page.goto('/admin/serveur/liens/accepter')
  const box = page.getByRole('region', { name: 'Accepter une invitation' })
  await box.getByRole('textbox').fill(code)
  await box.getByRole('button').click()

  // Straight to the link just made.
  await expect(page.getByRole('heading', { level: 1, name: /Chez Bruno/ })).toBeVisible()
  await expect(page.getByText('Actif', { exact: true })).toBeVisible()
  const share = page.getByRole('region', { name: 'Ce que je partage' })
  await share.getByRole('combobox', { name: 'Essais' }).selectOption('play')
  type Grant = { scope: string; level: string }
  const [theirs] = await said<{ id: string }[]>(bruno.get('/api/v1/federation/links'))
  expect(theirs).toBeTruthy()
  const mine = page.url().split('/').at(-1)
  const grants = async () => (await (await page.request.get(`/api/v1/federation/links/${mine}/grants`)).json()) as Grant[]
  await expect.poll(async () => (await grants()).map((g) => g.level)).toEqual(['play'])

  const limits = page.getByRole('region', { name: 'Limites' })
  await saved(page, () => limits.getByRole('combobox', { name: 'Débit' }).selectOption('20'))
  await saved(page, () => limits.getByRole('switch').click())
  await page.reload()
  await expect(limits.getByRole('combobox', { name: 'Débit' })).toHaveValue('20')
  await expect(limits.getByRole('switch')).not.toBeChecked()

  await page.getByRole('button', { name: 'Suspendre' }).click()
  await expect(page.getByText('Suspendu', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Reprendre' }).click()
  await expect(page.getByText('Actif', { exact: true })).toBeVisible()

  // On the map, by its name.
  await page.goto('/admin/serveur')
  await expect(onMap(page, 'Liens entre serveurs')).toContainText('Chez Bruno')

  await page.goto('/admin/serveur/liens')
  await page.getByRole('link', { name: 'Ouvrir le lien avec Chez Bruno' }).click()
  await page.getByRole('button', { name: 'Défaire le lien' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Défaire le lien' }).click()
  await expect(page).toHaveURL(/\/liens$/)
  await expect(page.getByText('Aucun serveur lié pour l’instant')).toBeVisible()
})
