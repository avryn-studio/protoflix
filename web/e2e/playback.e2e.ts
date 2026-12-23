import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { STATE_DIR } from './env.ts'

/*
 * Playback of real files (lot F4): the server decides direct play, remux or
 * conversion for this browser; the player plays, jumps, shows subtitles and
 * resumes. Films from e2e/media.ts, served by the run's own server.
 */

const items = (): Record<string, string> => JSON.parse(readFileSync(join(STATE_DIR, 'items.json'), 'utf8'))
const idOf = (title: string) => {
  const id = items()[title]
  if (!id) throw new Error(`e2e: no item "${title}" in the catalogue`)
  return id
}

type Session = { mode: 'direct_play' | 'remux' | 'transcode'; output?: { video_codec?: string } }

/** Opens the player and returns the session the server created for it. */
async function play(page: Page, title: string, query = '') {
  const created = page.waitForResponse((r) => r.request().method() === 'POST' && /\/api\/v1\/playback\/sessions$/.test(r.url()))
  await page.goto(`/lecture/${idOf(title)}${query}`)
  const session = (await (await created).json()) as Session
  return session
}

/** The film's position as the player shows it (the scrubber), in seconds. */
const position = async (page: Page) => Number(await page.getByRole('slider', { name: 'Position' }).getAttribute('aria-valuenow'))

/** The controls hide by themselves once the picture is there (842231c4): the pointer moves first, as a hand would. */
async function showControls(page: Page) {
  await page.mouse.move(400, 300)
  await page.mouse.move(420, 320)
}

/** The <video> really moves forward (not only a number on screen). */
async function expectPlaying(page: Page) {
  const video = page.locator('video')
  // Counted from the lowest time seen: a restart elsewhere may replace the stream meanwhile, whose clock starts again.
  let low = Infinity
  const moved = async () => {
    const t = await video.evaluate((v: HTMLVideoElement) => v.currentTime)
    low = Math.min(low, t)
    return t - low
  }
  await expect.poll(moved, { timeout: 30_000 }).toBeGreaterThan(1.5)
}

test('lecture directe : un MP4 H.264 + AAC est lu tel quel', async ({ page }) => {
  const s = await play(page, 'Essai Direct')
  expect(s.mode).toBe('direct_play')
  await expectPlaying(page)
})

test('remux : un MKV aux flux compatibles est réassemblé, pas réencodé', async ({ page }) => {
  const s = await play(page, 'Essai Réassemblage')
  expect(s.mode).toBe('remux')
  await expectPlaying(page)
})

test('transcodage : pour un navigateur sans HEVC, la vidéo HEVC est convertie et lue', async ({ page }) => {
  // As after a failed HEVC decode: this browser only declares its profile, H.264.
  await page.addInitScript(() => sessionStorage.setItem('protoflix.hevc.failed', '1'))
  const s = await play(page, 'Essai Conversion')
  expect(s.mode).toBe('transcode')
  await expectPlaying(page)
})

test('HEVC d’origine : un navigateur qui le décode reçoit la vidéo telle quelle, et la lit', async ({ page }) => {
  await page.goto('/')
  const decodes = await page.evaluate(() => typeof MediaSource !== 'undefined' && MediaSource.isTypeSupported('video/mp4; codecs="hvc1.1.6.L123.B0"'))
  test.skip(!decodes, 'this browser does not decode HEVC: nothing to prove here')
  const s = await play(page, 'Essai Conversion')
  // Copied, not converted: the picture the file holds.
  expect(s.mode).toBe('remux')
  await expectPlaying(page)
  // And a jump plays on from there, in HEVC too.
  await seekTo75(page)
  await expect.poll(() => position(page), { timeout: 30_000 }).toBeGreaterThan(60)
  await expectPlaying(page)
})

/** Seeks to 75 % of the bar (about 67 s of 90 s). */
async function seekTo75(page: Page) {
  const bar = page.getByRole('slider', { name: 'Position' })
  await page.mouse.move(960, 540)
  // The controls show once the pointer moves: click the bar only then.
  await expect(page.locator('[data-shown]')).toHaveCount(1)
  const box = (await bar.boundingBox())!
  await page.mouse.click(box.x + box.width * 0.75, box.y + box.height / 2)
}

test('saut : plus loin que la partie produite, la lecture repart à la position visée', async ({ page }) => {
  // A conversion (H.264), slower than the playback: the jump lands beyond what is produced.
  await page.addInitScript(() => sessionStorage.setItem('protoflix.hevc.failed', '1'))
  await play(page, 'Essai Conversion')
  await expectPlaying(page)
  await seekTo75(page)
  // 75 % of 90 s: around 67 s, and the picture goes on from there.
  await expect.poll(() => position(page), { timeout: 30_000 }).toBeGreaterThan(60)
  await expectPlaying(page)
  expect(await position(page)).toBeLessThan(90)
})

test('sauts en rafale : la lecture va au dernier endroit demandé, sans message, et film en pause aussi', async ({ page }) => {
  await page.addInitScript(() => sessionStorage.setItem('protoflix.hevc.failed', '1'))
  const refused: number[] = []
  page.on('response', (r) => {
    if (r.request().method() === 'PATCH' && /\/playback\/sessions\//.test(r.url()) && !r.ok()) refused.push(r.status())
  })
  await play(page, 'Essai Conversion', '?t=0') // from the start, whatever the scenario before left
  await expectPlaying(page)
  const from = await position(page)
  for (let i = 0; i < 6; i++) await page.keyboard.press('ArrowRight')
  await expect.poll(() => position(page), { timeout: 30_000 }).toBeGreaterThan(from + 55)
  await expectPlaying(page)
  await expect(page.getByRole('alert')).toHaveCount(0)
  // Paused, every press counts too, even while the server restarts: more than enough of them for the start.
  await page.keyboard.press('Space')
  await expect.poll(() => page.locator('video').evaluate((v: HTMLVideoElement) => v.paused)).toBe(true)
  for (let i = 0; i < 14; i++) await page.keyboard.press('ArrowLeft')
  await expect.poll(() => position(page), { timeout: 30_000 }).toBe(0)
  await page.keyboard.press('Space')
  await expectPlaying(page)
  expect(await position(page)).toBeLessThan(30)
  await expect(page.getByRole('alert')).toHaveCount(0)
  expect(refused).toEqual([])
})

test('sous-titres : une piste texte s’affiche sur l’horloge du lecteur', async ({ page }) => {
  await play(page, 'Essai Réassemblage')
  await expectPlaying(page)
  // By the keyboard (the control bar hides while the mouse is still). A key during the
  // opening only skips it: pressed again until the panel opens.
  const panel = page.getByRole('dialog', { name: 'Réglages de lecture' })
  await expect
    .poll(async () => {
      if (!(await panel.isVisible())) await page.keyboard.press('i')
      return panel.isVisible()
    })
    .toBe(true)
  await panel.getByRole('tab', { name: 'Audio et sous-titres' }).click()
  await panel.getByRole('button', { name: /^Français/ }).click()
  await page.keyboard.press('Escape')
  await expect(page.getByText(/^Réplique \d+$/)).toBeVisible({ timeout: 20_000 })
})

test('reprise : un film quitté en cours revient dans « Reprendre » et repart où il était', async ({ page }) => {
  await play(page, 'Essai Réassemblage')
  await expectPlaying(page)
  await expect.poll(() => position(page), { timeout: 30_000 }).toBeGreaterThan(8)
  // Leaving through the application: the last position is sent on the way out.
  await showControls(page)
  await page.getByRole('button', { name: /Retour|Revenir/ }).first().click()
  await page.goto('/')
  const card = page.getByRole('link', { name: /^Reprendre Essai Réassemblage/ })
  await expect(card).toBeVisible()
  await card.click()
  await expect.poll(() => position(page), { timeout: 20_000 }).toBeGreaterThan(6)
})

test('langues du compte : les sous-titres préférés s’affichent dès le lancement, d’après le code de la piste', async ({ page }) => {
  // By default the account prefers French subtitles; the file tags its track `fre` (ffprobe).
  await play(page, 'Essai Réassemblage')
  await expectPlaying(page)
  await expect(page.getByText(/^Réplique \d+$/)).toBeVisible({ timeout: 20_000 })
})

test('qualité automatique : les signaux portent la mesure, et un conseil du serveur change le débit sans quitter la lecture', async ({ page }) => {
  await page.addInitScript(() => sessionStorage.setItem('protoflix.hevc.failed', '1'))
  // What the player says of the link; the server's first answer while it plays is advice to go down.
  const beats: { state: string; buffer_ms?: number; throughput_bps?: number }[] = []
  let advised = false
  await page.route('**/api/v1/playback/sessions/*/progress', async (route) => {
    const body = route.request().postDataJSON()
    beats.push(body)
    if (!advised && body.state === 'playing' && typeof body.buffer_ms === 'number' && body.position_ms >= 2000) {
      advised = true
      // The real server writes the position too: let it, then answer as it would on a slow link.
      await route.fetch()
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ adapt: { max_bitrate_bps: 2_000_000, direction: 'down', reason: 'throughput_low', throughput_bps: 1_500_000 } }) })
    }
    return route.continue()
  })
  const opened: { quality: string; start_position_ms: number; capabilities: { max_bitrate_bps?: number } }[] = []
  page.on('request', (r) => {
    if (r.method() === 'POST' && /\/api\/v1\/playback\/sessions$/.test(r.url())) opened.push(r.postDataJSON())
  })
  const s = await play(page, 'Essai Conversion')
  expect(s.mode).toBe('transcode')
  await expectPlaying(page)

  // The new session: still « auto », under the advised limit, from where the film was.
  // (In development React opens the first session twice: the advised one is the last.)
  await expect.poll(() => opened.some((o) => o.capabilities.max_bitrate_bps === 2_000_000), { timeout: 40_000 }).toBe(true)
  const asked = opened[opened.length - 1]
  expect(asked.quality).toBe('auto')
  expect(asked.capabilities.max_bitrate_bps).toBe(2_000_000)
  expect(asked.start_position_ms).toBeGreaterThan(0)
  await expect(page.getByText(/Connexion plus lente\s: qualité réduite/)).toBeVisible()
  await expectPlaying(page)

  // The heartbeats while it plays carry what is held ahead, and the segments' speed once two came.
  await expect.poll(() => beats.some((b) => b.state === 'playing' && (b.throughput_bps ?? 0) > 0), { timeout: 30_000 }).toBe(true)

  // « Automatique » says what it chose.
  await showControls(page)
  await page.getByRole('button', { name: 'Qualité et vitesse' }).click()
  await expect(page.getByText(/selon votre connexion/)).toBeVisible()
})
