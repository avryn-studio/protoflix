import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { STATE_DIR } from './env.ts'

/*
 * What breaks off during a playback (review before 1.4.0): the network, a
 * session the server ended or an administrator stopped, the end of the file,
 * and the music under a film. The run's own server, real files, a real browser.
 */

const idOf = (title: string) => (JSON.parse(readFileSync(join(STATE_DIR, 'items.json'), 'utf8')) as Record<string, string>)[title]

/** The film converted to H.264, from its start, and the sessions opened for it. */
async function convert(page: Page) {
  const opened: string[] = []
  page.on('response', async (r) => {
    if (r.request().method() === 'POST' && /\/api\/v1\/playback\/sessions$/.test(r.url()) && r.ok()) opened.push(((await r.json()) as { id: string }).id)
  })
  await page.addInitScript(() => sessionStorage.setItem('protoflix.hevc.failed', '1'))
  await page.goto(`/lecture/${idOf('Essai Conversion')}?depuis=0`)
  await expect.poll(() => time(page), { timeout: 30_000 }).toBeGreaterThan(1.5)
  return opened
}

const time = (page: Page) => page.locator('video').evaluate((v: HTMLVideoElement) => v.currentTime)
const rate = (page: Page, r: number) => page.locator('video').evaluate((v: HTMLVideoElement, r) => void (v.playbackRate = r), r)

/** The session that plays: the one whose progress the page reports (Vite's development build opens another, closed at once). */
function playingSession(page: Page) {
  const s = { id: '' }
  page.on('request', (r) => {
    const m = /\/playback\/sessions\/([^/]+)\/progress$/.exec(r.url())
    if (m) s.id = m[1]
  })
  return s
}

/** A call of the signed-in account, as the page makes them. */
const call = (page: Page, method: string, path: string) =>
  page.evaluate(
    async ([method, path]) => {
      const csrf = document.cookie.split('; ').find((c) => /protoflix_csrf=/.test(c))?.split('=').slice(1).join('=') ?? ''
      return (await fetch(path, { method, headers: { 'X-CSRF-Token': decodeURIComponent(csrf) } })).status
    },
    [method, path] as const,
  )

test('coupure du réseau : le film converti reprend seul, puis va jusqu’à son écran de fin', async ({ page, context }) => {
  test.setTimeout(150_000)
  // The player keeps little ahead, so that the cut is felt.
  await page.route(/\.m4s(\?|$)/, async (route) => {
    await new Promise((r) => setTimeout(r, 400))
    await route.continue().catch(() => {})
  })
  await convert(page)
  await context.setOffline(true)
  await rate(page, 4)
  // What was held is played, then nothing comes.
  await expect.poll(async () => page.locator('video').evaluate((v: HTMLVideoElement) => v.readyState), { timeout: 60_000 }).toBeLessThan(3)
  const stopped = await time(page)
  expect(stopped).toBeLessThan(80)
  await page.waitForTimeout(25_000) // past what hls.js tries by itself
  await context.setOffline(false)
  await expect.poll(() => time(page), { timeout: 40_000 }).toBeGreaterThan(stopped + 2)
  await page.unroute(/\.m4s(\?|$)/)
  // Faster to the end; the player puts its own speed back when a stream starts.
  await expect
    .poll(
      async () => {
        await rate(page, 8)
        return page.locator('[data-ended]').count()
      },
      { timeout: 60_000 },
    )
    .toBe(1)
})

test('session finie pendant une pause : le film repart au même endroit', async ({ page }) => {
  const live = playingSession(page)
  const opened = await convert(page)
  await page.keyboard.press(' ')
  await expect.poll(() => page.locator('video').evaluate((v: HTMLVideoElement) => v.paused)).toBe(true)
  const at = Number(await page.getByRole('slider', { name: 'Position' }).getAttribute('aria-valuenow'))
  expect(await call(page, 'DELETE', `/api/v1/playback/sessions/${live.id}`)).toBe(204)
  const before = opened.length
  await page.keyboard.press(' ')
  await expect.poll(() => opened.length, { timeout: 30_000 }).toBe(before + 1)
  await expect.poll(async () => Number(await page.getByRole('slider', { name: 'Position' }).getAttribute('aria-valuenow')), { timeout: 30_000 }).toBeGreaterThan(at + 1)
  expect(Number(await page.getByRole('slider', { name: 'Position' }).getAttribute('aria-valuenow'))).toBeLessThan(at + 25)
})

test('arrêt par un administrateur : la lecture s’arrête, le dit, et ne repart pas', async ({ page }) => {
  const live = playingSession(page)
  const opened = await convert(page)
  expect(await call(page, 'DELETE', `/api/v1/admin/sessions/${live.id}`)).toBe(204)
  const before = opened.length
  await expect(page.getByText('Un administrateur a arrêté cette lecture.')).toBeVisible({ timeout: 25_000 })
  await page.waitForTimeout(12_000)
  expect(opened.length).toBe(before)
})

/** Every <audio> the page makes, to hear what no control shows any more. */
const listen = (page: Page) =>
  page.addInitScript(() => {
    const all: HTMLAudioElement[] = []
    const Real = window.Audio
    window.Audio = class extends Real {
      constructor(src?: string) {
        super(src)
        all.push(this)
      }
    } as typeof Audio
    Object.assign(window, { heard: () => all.filter((a) => !a.paused && !a.ended).length })
  })
const heard = (page: Page) => page.evaluate(() => (window as unknown as { heard: () => number }).heard())

async function album(page: Page, name: string) {
  await page.goto('/musique')
  await page.getByRole('link', { name }).first().click()
  await page.getByRole('button', { name: 'Écouter', exact: true }).first().click()
  await expect.poll(() => heard(page), { timeout: 20_000 }).toBe(1)
}

test('la musique s’arrête quand un film s’ouvre', async ({ page }) => {
  await listen(page)
  await album(page, 'Matin clair, Essai Orchestre')
  // From inside the site, without loading the page again.
  await page.evaluate((to) => {
    history.pushState(null, '', to)
    dispatchEvent(new PopStateEvent('popstate', { state: null }))
  }, `/lecture/${idOf('Essai Direct')}`)
  await expect(page.locator('video')).toHaveCount(1)
  await expect.poll(() => heard(page)).toBe(0)
})

test('session finie pendant une pause : le morceau converti repart', async ({ page }) => {
  const live = playingSession(page)
  await listen(page)
  await album(page, 'Grandes ondes, Essai Radio')
  const mini = page.getByRole('region', { name: 'Lecteur audio' })
  await mini.getByRole('button', { name: 'Pause' }).click()
  await expect.poll(() => heard(page)).toBe(0)
  expect(await call(page, 'DELETE', `/api/v1/playback/sessions/${live.id}`)).toBe(204)
  const again = page.waitForResponse((r) => r.request().method() === 'POST' && /\/api\/v1\/playback\/sessions$/.test(r.url()) && r.ok())
  await mini.getByRole('button', { name: 'Lecture', exact: true }).click()
  await again
  await expect.poll(() => heard(page), { timeout: 20_000 }).toBe(1)
})
