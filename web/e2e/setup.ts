import { execFileSync, spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { request } from '@playwright/test'
import { albums, fixtures, makeFixtures, makeMusic } from './media.ts'
import { overlay } from './films.ts'
import { API_PORT, BASE_URL, STATE, STATE_DIR } from './env.ts'

/*
 * Before the scenarios: the real server binary on its own port and a
 * throwaway data directory, a first administrator, one library holding the
 * test films, scanned and analysed. Nothing touches the development server
 * (port 8096) or its data.
 *
 * Needs Go (to build the server) and FFmpeg: PROTOFLIX_FFMPEG_PATH and
 * PROTOFLIX_FFPROBE_PATH (absolute paths), else `ffmpeg` and `ffprobe` found on the PATH.
 */

const root = resolve(import.meta.dirname, '..', '..')
const media = join(root, 'web', 'e2e', '.media')
const music = join(root, 'web', 'e2e', '.music')

/** The tool's absolute path (the server takes no bare name): the variable, else the first one on the PATH. */
function tool(name: 'ffmpeg' | 'ffprobe') {
  const given = process.env[`PROTOFLIX_${name.toUpperCase()}_PATH`]
  if (given) return given
  const found = execFileSync(process.platform === 'win32' ? 'where' : 'which', [name], { encoding: 'utf8' }).split(/\r?\n/)[0].trim()
  if (!found) throw new Error(`e2e: ${name} is not on the PATH (or set PROTOFLIX_${name.toUpperCase()}_PATH)`)
  return found
}

async function waitFor<T>(what: string, fn: () => Promise<T | undefined>, ms: number): Promise<T> {
  const end = Date.now() + ms
  let last = ''
  for (;;) {
    const v = await fn().catch((e: unknown) => void (last = e instanceof Error ? e.message : String(e)))
    if (v !== undefined) return v
    if (Date.now() > end) throw new Error(`e2e: ${what} not ready after ${ms / 1000} s${last ? ` (${last})` : ''}`)
    await new Promise((r) => setTimeout(r, 500))
  }
}

export default async function setup() {
  mkdirSync(STATE_DIR, { recursive: true })
  mkdirSync(media, { recursive: true })
  makeFixtures(media, tool('ffmpeg'))
  makeMusic(music, tool('ffmpeg'))

  // The server: built once per run from the working tree, or a binary given by E2E_SERVER_BIN
  // (for instance built from the last commit while the tree holds unfinished server work).
  let bin = process.env.E2E_SERVER_BIN ?? ''
  if (!bin) {
    bin = join(STATE_DIR, process.platform === 'win32' ? 'protoflix.exe' : 'protoflix')
    execFileSync('go', ['build', '-overlay', overlay(), '-o', bin, './cmd/protoflix'], { cwd: join(root, 'server'), stdio: 'inherit' })
  }
  const data = mkdtempSync(join(tmpdir(), 'protoflix-e2e-'))
  // The code asked to create the first administrator: fixed for this run instead of read from the logs.
  const setupToken = randomBytes(9).toString('hex').toUpperCase()
  const server = spawn(bin, ['serve'], {
    env: {
      ...process.env,
      PROTOFLIX_HTTP_ADDR: `127.0.0.1:${API_PORT}`,
      PROTOFLIX_DATA_DIR: data,
      PROTOFLIX_AUTO_MIGRATE: 'true',
      PROTOFLIX_LOG_LEVEL: 'warn',
      PROTOFLIX_ALLOWED_ORIGINS: BASE_URL,
      PROTOFLIX_FFMPEG_PATH: tool('ffmpeg'),
      PROTOFLIX_FFPROBE_PATH: tool('ffprobe'),
      PROTOFLIX_SETUP_TOKEN: setupToken,
      // serveur.e2e.ts links two servers of this machine.
      PROTOFLIX_FEDERATION_LOOPBACK: 'true',
    },
    stdio: ['ignore', 'inherit', 'inherit'],
  })
  writeFileSync(join(STATE_DIR, 'server.json'), JSON.stringify({ pid: server.pid, data }))
  server.unref()

  // /livez is outside /api (not proxied by Vite): asked of the server itself.
  const direct = await request.newContext({ baseURL: `http://127.0.0.1:${API_PORT}` })
  await waitFor('server', async () => ((await direct.get('/livez')).ok() ? true : undefined), 60_000)
  await direct.dispose()
  // Everything else through the web origin, as the browser does: cookies for that origin, and
  // its Origin header (the server rejects a change without one: CSRF protection).
  const api = await request.newContext({ baseURL: BASE_URL, extraHTTPHeaders: { Origin: BASE_URL } })

  // A first administrator; its password exists only for this run.
  const password = randomBytes(18).toString('base64url')
  process.env.E2E_ADMIN_PASSWORD = password // for the scenarios that invite an administrator: the server asks for it again
  const setupRes = await api.post('/api/v1/setup', {
    data: { setup_token: setupToken, email: 'e2e@protoflix.test', password, display_name: 'Essais', device: { name: 'Playwright', client: 'protoflix-web' } },
  })
  if (setupRes.status() !== 201) throw new Error(`e2e: setup answered ${setupRes.status()}: ${await setupRes.text()}`)

  const csrf = (await api.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const lib = await api.post('/api/v1/libraries', {
    headers: { 'X-CSRF-Token': csrf },
    data: { name: 'Essais', kind: 'movies', paths: [media] },
  })
  if (lib.status() !== 201) throw new Error(`e2e: library answered ${lib.status()}: ${await lib.text()}`)

  // Scanned and analysed: three films, each version with its tracks read by the analysis.
  const ids = await waitFor(
    'catalogue',
    async () => {
      const page = (await (await api.get('/api/v1/items?kind=movie&limit=50')).json()) as { items: { id: string; title: string }[] }
      if (page.items.length < 3) return undefined
      for (const it of page.items) {
        const d = (await (await api.get(`/api/v1/items/${it.id}`)).json()) as { editions?: { versions?: { video?: unknown[] }[] }[] }
        if (!d.editions?.[0]?.versions?.[0]?.video?.length) return undefined
      }
      const ids = Object.fromEntries(page.items.map((i) => [i.title, i.id]))
      // Each film under its exact title (a technical word in a name is dropped by the scanner).
      const missing = fixtures.filter((f) => !ids[f.title]).map((f) => f.title)
      if (missing.length) throw new Error(`e2e: not in the catalogue under their title: ${missing.join(', ')} (found: ${Object.keys(ids).join(', ')})`)
      return ids
    },
    120_000,
  )
  writeFileSync(join(STATE_DIR, 'items.json'), JSON.stringify(ids))

  // The music library: both albums and their tracks, as the scan reads them.
  const mlib = await api.post('/api/v1/libraries', { headers: { 'X-CSRF-Token': csrf }, data: { name: 'Musique d’essai', kind: 'music', paths: [music] } })
  if (mlib.status() !== 201) throw new Error(`e2e: music library answered ${mlib.status()}: ${await mlib.text()}`)
  await waitFor(
    'music',
    async () => {
      const page = (await (await api.get('/api/v1/music/albums?limit=50')).json()) as { items: { title: string; track_count: number }[] }
      return albums.every((a) => page.items.some((x) => x.title === a.title && x.track_count === a.tracks.length)) ? true : undefined
    },
    120_000,
  )
  await api.storageState({ path: STATE })
  await api.dispose()
}

/** After the scenarios: the server stops and its data directory goes. */
export async function teardown() {
  const file = join(STATE_DIR, 'server.json')
  if (!existsSync(file)) return
  const { pid, data } = JSON.parse(readFileSync(file, 'utf8')) as { pid: number; data: string }
  try {
    process.kill(pid)
  } catch {
    /* already gone */
  }
  // Windows keeps the server's files locked a moment after it exits: retried, never failing the run.
  rmSync(file)
  try {
    rmSync(data, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 })
  } catch (e) {
    console.warn(`e2e: ${data} left behind (${e instanceof Error ? e.message : e})`)
  }
}
