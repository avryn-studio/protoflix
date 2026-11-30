import { execFileSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { APIRequestContext, BrowserContext, Page } from '@playwright/test'
import { BASE_URL, STATE } from './env.ts'

/*
 * « Ma bibliothèque » on a real server (ADR 0018): an account with a quota
 * sends its own video, music and photos, they show only there, an upload cut
 * half-way goes on from where it stopped, and a deletion is asked for twice.
 * The account is made here through an invitation and lives only for the run.
 */

test.describe.configure({ mode: 'serial' })

const video = readFileSync(join(import.meta.dirname, '.media', 'Essai Direct (2021)', 'Essai Direct (2021).mp4'))
/** A real JPEG, made by FFmpeg (the server reads the type in the file, not in its name). */
const jpeg = execFileSync(process.env.PROTOFLIX_FFMPEG_PATH || 'ffmpeg', ['-v', 'error', '-f', 'lavfi', '-i', 'testsrc2=size=640x360', '-frames:v', '1', '-f', 'image2pipe', '-c:v', 'mjpeg', '-'])
const track = readFileSync(join(import.meta.dirname, '.music', 'Essai Orchestre', 'Matin clair (2024)', '01 Aube.flac'))

let admin: APIRequestContext
let context: BrowserContext
let page: Page

const csrfOf = async (c: { storageState: () => Promise<{ cookies: { name: string; value: string }[] }> }) =>
  (await c.storageState()).cookies.find((k) => k.name.endsWith('protoflix_csrf'))?.value ?? ''

test.beforeAll(async ({ browser }) => {
  admin = await request.newContext({
    baseURL: BASE_URL,
    storageState: STATE,
    extraHTTPHeaders: { Origin: BASE_URL },
  })
  const policy = {
    all_libraries: true,
    age_limit: 'none',
    remote_access: false,
    remote_max_quality: 'original',
    quick_code_allowed: false,
    quick_code_remote: false,
    private_quota_bytes: 200 * 1024 * 1024,
    downloads_allowed: false,
  }
  const inv = await admin.post('/api/v1/invitations', {
    data: { role: 'adult', policy },
    headers: { 'X-CSRF-Token': await csrfOf(admin) },
  })
  expect(inv.status(), await inv.text()).toBe(201)
  const { code } = (await inv.json()) as { code: string }
  context = await browser.newContext({
    storageState: { cookies: [], origins: [] },
  })
  page = await context.newPage()
  const res = await page.request.post(`/api/v1/invitations/by-code/${code}/accept`, {
    data: {
      email: `prive-${randomBytes(4).toString('hex')}@protoflix.test`,
      password: randomBytes(12).toString('base64url'),
      display_name: 'Camille',
      device: { name: 'Playwright', client: 'protoflix-web' },
      session_mode: 'cookie',
    },
    headers: { Origin: BASE_URL },
  })
  expect(res.status(), await res.text()).toBe(201)
})

test.afterAll(async () => {
  await context.close()
  await admin.dispose()
})

const input = () => page.locator('input[type="file"]')
const uploads = () => page.getByRole('complementary', { name: 'Envois' })

test('un espace vide, puis une vidéo envoyée qui n’apparaît que là', async () => {
  await page.goto('/ma-bibliotheque')
  await expect(page.getByRole('heading', { name: 'Votre espace est vide' })).toBeVisible()
  await expect(page.getByText(/libres/)).toBeVisible()

  // A file that is neither video nor sound: refused before a byte leaves.
  await input().setInputFiles({
    name: 'notes.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('rien à voir'),
  })
  await expect(uploads().getByText('Seules les photos, les vidéos et la musique sont acceptées')).toBeVisible()
  await uploads().getByRole('button', { name: 'Annuler l’envoi de notes.txt' }).click()

  await input().setInputFiles({
    name: 'Vacances au lac.mp4',
    mimeType: 'video/mp4',
    buffer: video,
  })
  await expect(uploads().getByText('Envoyé', { exact: true })).toBeVisible({
    timeout: 30_000,
  })
  const clip = page.getByRole('list', { name: 'Vidéos' }).getByRole('link', { name: 'Vacances au lac' })
  await expect(clip).toBeVisible({ timeout: 60_000 })

  // Private, even to its owner: not on the home page, not in the films.
  await page.goto('/')
  await expect(page.getByText('Vacances au lac')).toHaveCount(0)
  await page.goto('/ma-bibliotheque')
  await page.getByRole('list', { name: 'Vidéos' }).getByRole('link', { name: 'Vacances au lac' }).click()
  await expect(page.getByRole('heading', { level: 1, name: /Vacances au lac/i })).toBeVisible()
})

test('un envoi coupé à mi-chemin reprend où il s’était arrêté', async () => {
  // Half of the file sent, then the page gone (as a reload or a closed tab would leave it).
  const headers = {
    Origin: BASE_URL,
    'X-CSRF-Token': await csrfOf(page.request),
  }
  const open = await page.request.post('/api/v1/me/library/uploads', {
    data: { filename: '01 Aube.flac', size_bytes: track.length },
    headers,
  })
  expect(open.status(), await open.text()).toBe(201)
  const { id } = (await open.json()) as { id: string }
  const half = Math.floor(track.length / 2)
  const first = await page.request.patch(`/api/v1/me/library/uploads/${id}`, {
    data: track.subarray(0, half),
    headers: {
      ...headers,
      'Content-Type': 'application/offset+octet-stream',
      'Upload-Offset': '0',
    },
  })
  expect(first.status()).toBe(204)

  await page.goto('/ma-bibliotheque')
  await expect(uploads().getByText('Interrompu : choisissez à nouveau ce fichier pour reprendre')).toBeVisible()
  await input().setInputFiles({
    name: '01 Aube.flac',
    mimeType: 'audio/flac',
    buffer: track,
  })
  await expect(uploads().getByText('Envoyé', { exact: true })).toBeVisible({
    timeout: 30_000,
  })
  // One upload, not a second one beside it.
  await expect(uploads().getByRole('listitem')).toHaveCount(1)

  await page.getByRole('radio', { name: /Musique/ }).click()
  await expect(page.getByRole('link', { name: 'Matin clair, Essai Orchestre' })).toBeVisible({ timeout: 60_000 })
})

test('une photo se range dans Photos, s’ouvre en grand, puis se supprime', async () => {
  await page.goto('/ma-bibliotheque')
  await input().setInputFiles({ name: 'Plage.jpg', mimeType: 'image/jpeg', buffer: jpeg })
  await expect(uploads().getByText('Envoyé', { exact: true })).toBeVisible({ timeout: 30_000 })

  await page.getByRole('radio', { name: /Photos/ }).click()
  const open = page.getByRole('button', { name: 'Ouvrir Plage.jpg' })
  await expect(open).toBeVisible({ timeout: 15_000 })
  // The thumbnail is drawn: made by the server, with the session's rights.
  await expect.poll(() => open.locator('img').evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0)

  await open.click()
  const viewer = page.getByRole('dialog', { name: 'Photo Plage.jpg' })
  await expect(viewer.getByRole('img', { name: 'Plage.jpg' })).toBeVisible()
  await expect(viewer.getByText(/640 × 360/)).toBeVisible()
  await expect(viewer.getByText('1 sur 1')).toBeVisible()
  await expect(viewer.getByRole('link', { name: 'Télécharger l’original' })).toHaveAttribute('href', /\/api\/v1\/me\/library\/photos\/[^/]+\/file$/)

  await viewer.getByRole('button', { name: 'Supprimer Plage.jpg' }).click()
  await page.getByRole('dialog', { name: 'Supprimer « Plage.jpg » ?' }).getByRole('button', { name: 'Supprimer définitivement' }).click()
  await expect(page.getByText('« Plage.jpg » est supprimé')).toBeVisible()
  await expect(page.getByText('Aucune photo pour l’instant.')).toBeVisible({ timeout: 15_000 })
})

test('supprimer une vidéo le demande deux fois, puis l’efface', async () => {
  await page.goto('/ma-bibliotheque')
  const clip = page.getByRole('list', { name: 'Vidéos' }).getByRole('link', { name: 'Vacances au lac' })
  await expect(clip).toBeVisible()
  await page.getByRole('button', { name: 'Supprimer Vacances au lac' }).click()
  const dialog = page.getByRole('dialog', {
    name: 'Supprimer « Vacances au lac » ?',
  })
  await expect(dialog.getByText(/ne peut pas être annulé/)).toBeVisible()
  // Cancelled: nothing happens.
  await dialog.getByRole('button', { name: 'Annuler' }).click()
  await expect(clip).toBeVisible()

  await page.getByRole('button', { name: 'Supprimer Vacances au lac' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Supprimer définitivement' }).click()
  await expect(page.getByText('« Vacances au lac » est supprimé')).toBeVisible()
  await expect(clip).toHaveCount(0, { timeout: 15_000 })
})
