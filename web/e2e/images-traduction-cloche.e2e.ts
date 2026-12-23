import { execFileSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readdirSync, rmSync, utimesSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

/*
 * A library drawn with the posters of its own films; the AI translation set
 * in its module, no longer under the libraries; the bell saying that a film
 * wished for arrived.
 */

const ffmpeg = process.env.PROTOFLIX_FFMPEG_PATH ?? 'ffmpeg'
const films = ['Le Phare', 'Nuit claire', 'La Route du sel', 'Septembre', 'Les Falaises', 'Grand large', 'Après la pluie']
const colours = ['0x8a3b2f', '0x2f4a8a', '0xa8803a', '0x6b3a7a', '0x2f7a5f', '0x2f7a9a', '0x9a4a6a']

test('une bibliothèque montre les affiches de ses films, et la traduction par IA n’y est plus', async ({ page }) => {
  const root = mkdtempSync(join(tmpdir(), 'protoflix-affiches-'))
  let id = ''
  const call = (method: string, path: string, data?: unknown) =>
    page.evaluate(
      async ([m, p, d]) => {
        const csrf = document.cookie.match(/protoflix_csrf=([^;]+)/)?.[1] ?? ''
        const r = await fetch(p as string, { method: m as string, headers: { 'X-CSRF-Token': decodeURIComponent(csrf), 'Content-Type': 'application/json' }, body: d ? JSON.stringify(d) : undefined })
        return { status: r.status, body: r.status === 204 ? null : await r.json() }
      },
      [method, path, data] as const,
    )
  try {
    films.forEach((name, i) => {
      const dir = join(root, `${name} (${2001 + i})`)
      mkdirSync(dir)
      execFileSync(ffmpeg, ['-v', 'error', '-f', 'lavfi', '-i', 'testsrc2=size=320x180:rate=24:duration=2', '-c:v', 'libx264', '-preset', 'ultrafast', '-pix_fmt', 'yuv420p', join(dir, `${name} (${2001 + i}).mkv`)])
      execFileSync(ffmpeg, ['-v', 'error', '-f', 'lavfi', '-i', `gradients=size=400x600:c0=${colours[i]}:c1=0xd8b48a:x0=0:y0=0:x1=400:y1=600:seed=${i + 1}:duration=1:rate=1`, '-frames:v', '1', join(dir, 'poster.jpg')])
      // Written an hour ago: the scan leaves a file still being copied for later.
      const before = new Date(Date.now() - 3_600_000)
      for (const f of readdirSync(dir)) utimesSync(join(dir, f), before, before)
    })
    await page.goto('/admin/bibliotheques')
    const made = await call('POST', '/api/v1/libraries', { name: 'Affiches', kind: 'movies', paths: [root] })
    expect(made.status).toBe(201)
    id = made.body.id
    await expect
      .poll(async () => (await call('GET', `/api/v1/items?library_id=${id}`)).body.items.filter((x: { artwork?: { kind: string }[] }) => x.artwork?.some((a) => a.kind === 'poster')).length, { timeout: 60_000 })
      .toBe(films.length)

    for (const size of [{ width: 1280, height: 800 }, { width: 390, height: 800 }]) {
      await page.setViewportSize(size)
      await page.reload()
      const card = page.getByRole('article').filter({ has: page.getByRole('heading', { name: 'Affiches' }) })
      const covers = card.locator('[data-shape="poster"] img')
      await expect(covers).toHaveCount(films.length)
      await card.scrollIntoViewIfNeeded()
      // Those in sight are all drawn: none refused by the server.
      await expect.poll(() => covers.evaluateAll((els) => (els as HTMLImageElement[]).filter((el) => el.getBoundingClientRect().left < innerWidth && !el.naturalWidth).length)).toBe(0)
      await expect(covers).toHaveCount(films.length)
      await page.waitForTimeout(1200) // the deal of the covers ends
      await page.screenshot({ path: `test-results/bibliotheques-${size.width}.png` })
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    }
    await expect(page.getByText('Traduction des sous-titres par IA')).toHaveCount(0)
  } finally {
    if (id) await call('DELETE', `/api/v1/libraries/${id}`)
    rmSync(root, { recursive: true, force: true })
  }
})

test('la traduction par IA s’active et se règle dans son module', async ({ page }) => {
  await page.goto('/admin/modules?module=subtitles.ai')
  const panel = page.getByRole('dialog', { name: 'Traduction des sous-titres par IA' })
  await expect(panel.getByRole('heading', { level: 3, name: 'L’IA qui traduit' })).toHaveCount(0)
  await panel.getByRole('button', { name: 'Activer et choisir l’IA' }).click()
  // The flow says where the lines may go, then asks for the provider.
  const flow = page.getByRole('dialog').last()
  await expect(flow.getByText(/api\.anthropic\.com/).first()).toBeVisible()
  await page.screenshot({ path: 'test-results/traduction-activer.png' })
  await flow.getByRole('button', { name: /^(Activer|Continuer)/ }).last().click()
  // Only the chosen provider's settings are asked for.
  await expect(page.getByText('Clé API Claude').first()).toBeVisible()
  await expect(page.getByText('Clé API OpenAI')).toHaveCount(0)
  await page.getByRole('radio', { name: 'IA locale ou compatible OpenAI' }).last().click()
  await expect(page.getByText('Adresse', { exact: true }).first()).toBeVisible()
  await expect(page.getByText('Clé API Claude')).toHaveCount(0)
  await page.screenshot({ path: 'test-results/traduction-regler.png' })
})

test('la cloche dit qu’un film voulu est arrivé, et y mène', async ({ page }) => {
  await page.route('**/api/v1/me/notifications*', (route) =>
    route.fulfill({ json: { items: [{ id: 'ntf_1', kind: 'wish.arrived', params: { name: 'Le Phare', item: 'itm_x' }, at: new Date().toISOString() }] } }),
  )
  await page.goto('/')
  await page.getByRole('button', { name: /^Notifications/ }).first().click()
  await expect(page.getByText('Un film que vous vouliez est arrivé')).toBeVisible()
  await page.screenshot({ path: 'test-results/cloche.png' })
  await page.getByText('Un film que vous vouliez est arrivé').click()
  await expect(page).toHaveURL(/\/titre\/itm_x/)
})
