import { mkdirSync, mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { APIRequestContext, Browser } from '@playwright/test'
import { BASE_URL, STATE } from './env.ts'

/*
 * Downloads (lot F5): adding a direct link to a chosen library, a link the
 * server refuses, and libraries closed to downloads.
 *
 * - The server never downloads from a private or local address (link_refused,
 *   on purpose): a link to this machine is therefore the refusal case. A
 *   completed download would need a public address: not tested here.
 * - Each invited person signs in from a browser of their own: a context with
 *   no cookie at all. Given the run's signed-in state, it would carry the
 *   administrator's device cookie, and a second account on one device locks
 *   the first (shared screen, on purpose).
 */

test.describe.configure({ mode: 'serial' })

const LINK = 'http://127.0.0.1:9/Essai.Telecharge.2018.mp4'

let admin: APIRequestContext
let csrf = ''
let closed = ''
let dir = ''

/** A change as the admin, through the web origin (Origin header and CSRF token, as the browser). */
const send = (method: 'POST' | 'PATCH' | 'DELETE', path: string, data?: unknown) =>
  admin.fetch(path, { method, data, headers: { 'X-CSRF-Token': csrf } })

async function library(name: string, open: boolean) {
  const path = join(dir, name)
  mkdirSync(path)
  const res = await send('POST', '/api/v1/libraries', { name, kind: 'movies', paths: [path] })
  expect(res.status(), await res.text()).toBe(201)
  const id = ((await res.json()) as { id: string }).id
  if (open) expect((await send('PATCH', `/api/v1/libraries/${id}`, { accepts_downloads: true })).ok()).toBe(true)
  return id
}

/** An invitation to an adult account allowed to download, to the given libraries (all when none). */
async function invite(libraryIds?: string[]) {
  const res = await send('POST', '/api/v1/invitations', {
    role: 'adult',
    policy: {
      all_libraries: !libraryIds,
      library_ids: libraryIds ?? [],
      age_limit: 'none',
      remote_access: true,
      remote_max_quality: 'original',
      quick_code_allowed: false,
      private_quota_bytes: 0,
      downloads_allowed: true,
    },
  })
  expect(res.status(), await res.text()).toBe(201)
  return ((await res.json()) as { code: string }).code
}

/** The invited person creates their account, in a browser of their own; returns their page. */
async function join_(browser: Browser, code: string, who: string) {
  // A browser of their own: no cookie at all (not the run's signed-in state, which carries the admin's device).
  const guest = await request.newContext({ baseURL: BASE_URL, storageState: { cookies: [], origins: [] }, extraHTTPHeaders: { Origin: BASE_URL } })
  // As the invitation page does: reading the invitation first gives the CSRF token for the answer.
  expect((await guest.get(`/api/v1/invitations/by-code/${encodeURIComponent(code)}`)).ok()).toBe(true)
  const token = (await guest.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const res = await guest.post(`/api/v1/invitations/by-code/${encodeURIComponent(code)}/accept`, {
    headers: { 'X-CSRF-Token': token },
    data: { email: `${who}@protoflix.test`, password: `Essai-${Date.now()}-${who}`, display_name: who, device: { name: 'Playwright', client: 'protoflix-web' } },
  })
  expect(res.status(), await res.text()).toBe(201)
  const context = await browser.newContext({ storageState: await guest.storageState() })
  await guest.dispose()
  return context
}

let codes: { closedOnly: string; all: string }

test.beforeAll(async () => {
  admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  expect((await send('PATCH', '/api/v1/admin/modules/downloads', { enabled: true })).ok()).toBe(true)
  // Their own libraries, in a throwaway folder: nothing lands among the test films.
  dir = mkdtempSync(join(tmpdir(), 'protoflix-e2e-dl-'))
  await library('Ouverte', true)
  closed = await library('Fermée', false)
  codes = { closedOnly: await invite([closed]), all: await invite() }
})

test.afterAll(async () => {
  // The server and its data go at the end of the run (teardown); only the folder is ours.
  await admin.dispose()
  rmSync(dir, { recursive: true, force: true })
})

test('lien direct : ajouté à la file, vers la bibliothèque choisie', async ({ page }) => {
  await page.goto('/telechargements')
  await page.getByLabel('Lien à télécharger').fill(LINK)
  // An administrator may file anywhere, closed libraries included.
  await page.getByRole('radio', { name: /Fermée/ }).click()
  await page.getByRole('button', { name: 'Télécharger' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Ajouté à la file' })).toBeVisible()
  const card = page.locator('li').filter({ hasText: 'Essai.Telecharge.2018.mp4' })
  await expect(card).toBeVisible()
  await expect(card).toContainText('Fermée')
})

test('refus : une adresse locale est refusée, et la carte le dit en clair', async ({ page }) => {
  await page.goto('/telechargements')
  const card = page.locator('li').filter({ hasText: 'Essai.Telecharge.2018.mp4' })
  await expect(card).toContainText('Lien refusé : il mène à une adresse privée ou locale', { timeout: 30_000 })
  // Our words, never the server's own message.
  await expect(card).not.toContainText('adresse privée ou locale, ou protocole non pris en charge')
})

test('destination fermée : sans bibliothèque ouverte, le compte le sait et ne peut rien ajouter', async ({ browser }) => {
  const context = await join_(browser, codes.closedOnly, 'invite-ferme')
  const page = await context.newPage()
  await page.goto('/telechargements')
  await expect(page.getByText('Aucune bibliothèque n’accepte encore de téléchargements')).toBeVisible()
  await expect(page.getByRole('radio')).toHaveCount(0)
  await context.close()
})

test('destination fermée : seules les bibliothèques ouvertes sont proposées', async ({ browser }) => {
  const context = await join_(browser, codes.all, 'invite-tout')
  const page = await context.newPage()
  await page.goto('/telechargements')
  await expect(page.getByRole('radio', { name: /Ouverte/ })).toBeVisible()
  await expect(page.getByRole('radio', { name: /Fermée/ })).toHaveCount(0)
  await context.close()
})

test('torrent : le module BitTorrent suffit, sans Mega-Debrid ni client', async ({ page }) => {
  const magnet = 'magnet:?xt=urn:btih:08ada5a7a6183aae1e09d831df6748d566095a10&dn=Essai'
  await page.goto('/telechargements')
  await page.getByLabel('Lien à télécharger').fill(magnet)
  await expect(page.getByText('Les torrents passent par Mega-Debrid, par le module BitTorrent')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Télécharger' })).toBeDisabled()

  // The module seen as installed and on: the form opens, and says what it exposes.
  await page.route('**/api/v1/modules', async (route) => {
    const res = await route.fetch()
    await route.fulfill({ response: res, json: [...((await res.json()) as string[]), 'downloads.bittorrent'] })
  })
  await page.reload()
  await page.getByLabel('Lien à télécharger').fill(magnet)
  await expect(page.getByText('votre adresse IP est visible des autres participants')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Télécharger' })).toBeEnabled()
})
