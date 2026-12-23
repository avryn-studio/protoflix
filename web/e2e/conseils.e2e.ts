import { randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { APIRequestContext, Browser, BrowserContext, Page } from '@playwright/test'
import { BASE_URL, STATE, STATE_DIR } from './env.ts'

/*
 * « Conseillé par un proche »: from a title's page to the home of another
 * account, which sets it aside; and a child whose limit hides the title hears
 * nothing of it, nor does the sender. On a computer and on a phone's width.
 */

const items = () => JSON.parse(readFileSync(join(STATE_DIR, 'items.json'), 'utf8')) as Record<string, string>

let admin: APIRequestContext
let csrf = ''
const contexts: BrowserContext[] = []

test.beforeAll(async () => {
  admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
})

test.afterAll(async () => {
  for (const c of contexts) await c.close()
  await admin.dispose()
})

/** A new account, signed in on its own page. */
async function someone(browser: Browser, name: string, role: 'adult' | 'child', viewport: { width: number; height: number }): Promise<Page> {
  const inv = await admin.post('/api/v1/invitations', { data: { role }, headers: { 'X-CSRF-Token': csrf } })
  expect(inv.ok(), await inv.text()).toBe(true)
  const { code } = (await inv.json()) as { code: string }
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] }, viewport })
  contexts.push(context)
  const page = await context.newPage()
  const res = await page.request.post(`/api/v1/invitations/by-code/${encodeURIComponent(code)}/accept`, {
    data: {
      email: `conseil-${randomBytes(4).toString('hex')}@protoflix.test`,
      password: randomBytes(12).toString('base64url'),
      display_name: name,
      device: { name: 'Playwright', client: 'protoflix-web' },
      session_mode: 'cookie',
    },
    headers: { Origin: BASE_URL },
  })
  expect(res.ok(), await res.text()).toBe(true)
  return page
}

/** Nothing wider than the screen. */
const fits = (page: Page) => expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)

for (const { width, height, title, friend, child } of [
  { width: 1280, height: 800, title: 'Essai Direct', friend: 'Maïa', child: 'Léo' },
  { width: 390, height: 844, title: 'Essai Réassemblage', friend: 'Inès', child: 'Hugo' },
]) {
  test(`conseiller un titre, le voir, l'écarter (${width} px)`, async ({ browser, page }, info) => {
    const viewport = { width, height }
    const shot = async (p: Page, name: string) => {
      await p.waitForTimeout(700) // entrances end
      await p.screenshot({ path: info.outputPath(`${name}-${width}.png`) })
    }
    const receiver = await someone(browser, friend, 'adult', viewport)
    const limited = await someone(browser, child, 'child', viewport)
    const shelf = receiver.getByRole('region', { name: 'Conseillé par un proche' })
    await receiver.goto('/')
    await expect(receiver.getByRole('navigation', { name: 'Catégories' })).toBeVisible()
    await expect(shelf).toHaveCount(0)

    await page.setViewportSize(viewport)
    await page.goto(`/titre/${items()[title]}`)
    const open = page.getByRole('button', { name: 'Conseiller à un proche' })
    await expect(open).toBeVisible()
    await fits(page)
    await shot(page, 'fiche')
    const send = async (to: string, note: string) => {
      await open.click()
      const dialog = page.getByRole('dialog', { name: `Conseiller « ${title} »` })
      await dialog.getByRole('radio', { name: to }).check({ force: true })
      await dialog.getByRole('textbox').fill(note)
      await shot(page, `envoi-${to}`)
      const answered = page.waitForResponse((r) => r.url().endsWith('/api/v1/me/advice') && r.request().method() === 'POST')
      await dialog.getByRole('button', { name: 'Envoyer' }).click()
      expect((await answered).status()).toBe(204) // the same for whoever may not see it
      await expect(dialog).toHaveCount(0)
      await expect(page.getByRole('status').filter({ hasText: `est envoyé à ${to}` })).toBeVisible()
    }
    const note = 'On en parlait dimanche : la scène du phare vaut le détour, regarde-le jusqu’au bout.'
    await send(friend, 'Un premier mot')
    // The home already open shows it by itself; sent again, one card with the latest note.
    await expect(shelf).toContainText('Un premier mot')
    await send(friend, note)
    await send(child, note)

    await expect(shelf).toContainText(note)
    await expect(shelf.getByRole('article')).toHaveCount(1)
    await expect(shelf).toContainText('Essais vous conseille')
    // At the head of the home: above the categories and every other row.
    const top = (await shelf.boundingBox())!.y
    expect((await receiver.getByRole('navigation', { name: 'Catégories' }).boundingBox())!.y).toBeGreaterThan(top)
    await expect(receiver.locator('#root section h2').first()).toHaveText('Conseillé par un proche')
    await fits(receiver)
    await shelf.scrollIntoViewIfNeeded()
    await shot(receiver, 'accueil')

    // The child's limit hides these films: no trace, on the page or from the server.
    await limited.goto('/')
    const got = (await (await limited.request.get('/api/v1/me/advice')).json()) as { items: unknown[] }
    expect(got.items).toEqual([])
    const notes = (await (await limited.request.get('/api/v1/me/notifications')).json()) as { items: { kind: string }[] }
    expect(notes.items.filter((n) => n.kind === 'advice.received')).toEqual([])
    // The receiver was notified once, of who and not of what.
    const told = (await (await receiver.request.get('/api/v1/me/notifications')).json()) as { items: { kind: string; params: Record<string, string> }[] }
    expect(told.items.filter((n) => n.kind === 'advice.received').map((n) => n.params)).toEqual([{ from: 'Essais' }])

    // It leads to the title, then goes once set aside, and stays gone.
    await shelf.getByRole('link', { name: `${title}, conseillé par Essais` }).click()
    await expect(receiver).toHaveURL(new RegExp(items()[title]))
    await receiver.goBack()
    await shelf.getByRole('button', { name: `Écarter « ${title} »` }).click()
    await expect(shelf).toHaveCount(0)
    await shot(receiver, 'ecarte')
    await receiver.reload()
    await expect(receiver.getByRole('navigation', { name: 'Catégories' })).toBeVisible()
    await expect(shelf).toHaveCount(0)
  })
}
