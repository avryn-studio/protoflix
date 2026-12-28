import { execFileSync, spawn } from 'node:child_process'
import type { ChildProcess } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { cpSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, utimesSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { APIRequestContext, Page } from '@playwright/test'
import { API_PORT, BASE_URL, STATE_DIR } from './env.ts'
import { fixtures } from './media.ts'

/*
 * A linked server goes off (ADR 0050): its titles stay, with the posters brought
 * here while it answered, greyed; its return gives them their colours back.
 */

const PEER_PORT = API_PORT + 101
const PEER = `http://127.0.0.1:${PEER_PORT}`
const TITLE = 'La Nuit des phares'
const token = randomBytes(9).toString('hex').toUpperCase()
let root = ''
let peer: ChildProcess
let paul: APIRequestContext

const tool = (name: string) => process.env[`PROTOFLIX_${name.toUpperCase()}_PATH`] ?? execFileSync(process.platform === 'win32' ? 'where' : 'which', [name], { encoding: 'utf8' }).split(/\r?\n/)[0].trim()

const said = async <T>(r: ReturnType<APIRequestContext['get']>): Promise<T> => {
  const x = await r
  if (!x.ok()) throw new Error(`${x.url()}: ${x.status()} ${await x.text()}`)
  return (x.status() === 204 ? null : await x.json()) as T
}

const csrfOf = async (c: APIRequestContext) => ({ 'X-CSRF-Token': (await c.storageState()).cookies.find((k) => k.name.endsWith('protoflix_csrf'))?.value ?? '' })

async function start() {
  const bin = process.env.E2E_SERVER_BIN ?? join(STATE_DIR, process.platform === 'win32' ? 'protoflix.exe' : 'protoflix')
  peer = spawn(bin, ['serve'], {
    env: {
      ...process.env, PROTOFLIX_HTTP_ADDR: `127.0.0.1:${PEER_PORT}`, PROTOFLIX_DATA_DIR: join(root, 'data'), PROTOFLIX_AUTO_MIGRATE: 'true', PROTOFLIX_LOG_LEVEL: 'error',
      PROTOFLIX_SETUP_TOKEN: token, PROTOFLIX_FEDERATION_LOOPBACK: 'true', PROTOFLIX_FFMPEG_PATH: tool('ffmpeg'), PROTOFLIX_FFPROBE_PATH: tool('ffprobe'),
    },
    stdio: ['ignore', 'inherit', 'inherit'],
  })
  await expect.poll(async () => (await paul.get('/livez').catch(() => null))?.ok() ?? false, { timeout: 150_000 }).toBe(true)
}

async function stop() {
  const gone = new Promise((done) => peer.once('exit', done))
  peer.kill()
  await Promise.race([gone, new Promise((done) => setTimeout(done, 10_000))])
}

test.beforeAll(async () => {
  test.setTimeout(240_000)
  root = mkdtempSync(join(tmpdir(), 'protoflix-e2e-n-'))
  const folder = join(root, 'films', `${TITLE} (2021)`)
  mkdirSync(folder, { recursive: true })
  const film = join(folder, `${TITLE} (2021).mp4`)
  cpSync(resolve(import.meta.dirname, '.media', fixtures[0].file), film)
  execFileSync(tool('ffmpeg'), ['-v', 'error', '-y', '-f', 'lavfi', '-i', 'gradients=size=600x900:c0=orange:c1=teal:duration=1:rate=1', '-frames:v', '1', join(folder, 'poster.jpg')])
  const old = new Date('2026-01-01T00:00:00Z')
  utimesSync(film, old, old)
  utimesSync(join(folder, 'poster.jpg'), old, old)

  paul = await request.newContext({ baseURL: PEER, extraHTTPHeaders: { Origin: PEER }, storageState: { cookies: [], origins: [] } })
  await start()
  await said(paul.post('/api/v1/setup', { data: { setup_token: token, email: 'paul@protoflix.test', password: randomBytes(18).toString('base64url'), display_name: 'Paul', device: { name: 'Playwright', client: 'protoflix-web' } } }))
  await said(paul.post('/api/v1/libraries', { headers: await csrfOf(paul), data: { name: 'Films', kind: 'movies', paths: [join(root, 'films')] } }))
  type Seen = { items: { artwork?: { kind: string }[]; duration_ms?: number }[] }
  await expect.poll(async () => {
    const it = (await said<Seen>(paul.get('/api/v1/items?kind=movie'))).items[0]
    return !!it?.duration_ms && !!it.artwork?.some((a) => a.kind === 'poster')
  }, { timeout: 120_000 }).toBe(true)
})

test.afterAll(async () => {
  await paul?.dispose()
  await stop()
  try {
    rmSync(root, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 })
  } catch {
    /* Windows still holds a file: the system clears its temporary folder */
  }
})

/** Images this server holds: read on its disk, asking for one would bring it. */
const kept = () => {
  const dir = join((JSON.parse(readFileSync(join(STATE_DIR, 'server.json'), 'utf8')) as { data: string }).data, 'cache', 'artwork')
  return existsSync(dir) ? readdirSync(dir).filter((f) => !f.startsWith('.')).length : 0
}

const card = (page: Page) => page.locator('[class*="card"]').filter({ has: page.getByRole('link', { name: new RegExp(`^${TITLE}`) }) }).first()
const filterOf = (page: Page) => card(page).locator('[data-shared-art]').evaluate((e) => getComputedStyle(e).filter)

/** The poster is drawn, not only asked for. */
const drawn = (page: Page) => card(page).locator('img').first().evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0)

test('un serveur lié s’éteint : ses titres restent, grisés, avec leur affiche', async ({ page }, info) => {
  test.setTimeout(240_000)
  const { code } = await said<{ code: string }>(paul.post('/api/v1/federation/invites', { headers: await csrfOf(paul), data: { label: 'Essais', addresses: [PEER] } }))
  const mine = { ...(await csrfOf(page.request)), Origin: BASE_URL }
  const link = await said<{ id: string }>(page.request.post('/api/v1/federation/links', { headers: mine, data: { code } }))
  const [theirs] = await said<{ id: string }[]>(paul.get('/api/v1/federation/links'))
  const [lib] = await said<{ id: string }[]>(paul.get('/api/v1/libraries'))
  await said(paul.put(`/api/v1/federation/links/${theirs.id}/grants`, { headers: await csrfOf(paul), data: [{ scope: 'library', target_id: lib.id, level: 'play' }] }))
  const sync = () => page.request.post(`/api/v1/federation/links/${link.id}/sync`, { headers: mine })
  const before = kept()
  try {
    expect((await sync()).ok()).toBe(true)

    // Nobody has looked at it: the poster comes by itself. Then the other server stops.
    await expect.poll(kept, { timeout: 60_000 }).toBeGreaterThan(before)
    await stop()
    expect((await sync()).status()).toBe(502)

    await page.goto('/films')
    await expect(card(page)).toHaveAttribute('data-offline', 'true')
    await expect(card(page).getByRole('link', { name: /ne répond pas/ })).toBeVisible()
    await expect.poll(() => drawn(page)).toBe(true)
    expect(await filterOf(page)).toContain('grayscale(1)')
    await card(page).screenshot({ path: info.outputPath('carte-grisee.png') })
    await page.screenshot({ path: info.outputPath('films-grises.png') })

    await card(page).getByRole('link', { name: new RegExp(`^${TITLE}`) }).click()
    await expect(page.getByText(/Ce titre se lira dès son retour/)).toBeVisible()
    await page.screenshot({ path: info.outputPath('fiche-grisee.png') })

    // Back: read again without anyone asking (it calls, or it is asked every two minutes).
    await start()
    await expect.poll(async () => {
      const it = (await said<{ items: { origin?: { offline?: boolean } }[] }>(page.request.get('/api/v1/items?origin=shared'))).items[0]
      return it?.origin?.offline ?? false
    }, { timeout: 150_000, intervals: [2000] }).toBe(false)
    await page.goto('/films')
    await expect(card(page)).toBeVisible()
    await expect(card(page)).not.toHaveAttribute('data-offline')
  } finally {
    await page.request.delete(`/api/v1/federation/links/${link.id}`, { headers: mine })
  }
})
