import { randomBytes } from 'node:crypto'
import { expect, request, test } from '@playwright/test'
import type { APIRequestContext, Page } from '@playwright/test'
import { BASE_URL, STATE } from './env.ts'

/*
 * The security decisions seen from the web client, on a real server:
 * an admin who came in with the quick code gives the password again before
 * managing the server; live TV is a right of each account, off for a child.
 * The accounts are made here, through invitations, and live only for the run.
 */

test.describe.configure({ mode: 'serial' })

let admin: APIRequestContext
let csrf = ''

test.beforeAll(async () => {
  admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
})

test.afterAll(async () => {
  await admin.dispose()
})

/** A new account through an invitation, signed in in this page's browser (cookie session). */
async function join(page: Page, role: 'admin' | 'child', policy?: Record<string, unknown>) {
  const inv = await admin.post('/api/v1/invitations', { data: { role, ...(role === 'admin' ? { password: process.env.E2E_ADMIN_PASSWORD } : {}), ...(policy ? { policy } : {}) }, headers: { 'X-CSRF-Token': csrf } })
  expect(inv.status(), await inv.text()).toBe(201)
  const { code } = (await inv.json()) as { code: string }
  const password = randomBytes(12).toString('base64url')
  const email = `${role}-${randomBytes(4).toString('hex')}@protoflix.test`
  const res = await page.request.post(`/api/v1/invitations/by-code/${code}/accept`, {
    data: { email, password, display_name: role === 'admin' ? 'Second admin' : 'Enfant', device: { name: 'Playwright', client: 'protoflix-web' }, session_mode: 'cookie' },
    headers: { Origin: BASE_URL },
  })
  expect(res.status(), await res.text()).toBe(201)
  const me = (await (await page.request.get('/api/v1/me')).json()) as { id: string; policy: { live_tv_allowed?: boolean } }
  return { id: me.id, password, policy: me.policy }
}

const pageCsrf = async (page: Page) => (await page.context().cookies()).find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''

test('code rapide : la gestion redemande le mot de passe, puis s’ouvre', async ({ browser }) => {
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } })
  const page = await context.newPage()
  const acc = await join(page, 'admin', {
    all_libraries: true,
    age_limit: 'none',
    remote_access: false,
    remote_max_quality: 'original',
    quick_code_allowed: true,
    quick_code_remote: false,
    private_quota_bytes: 0,
    downloads_allowed: false,
  })

  // A quick code on this device, then the session locked and opened again with it.
  const quick = await page.request.put('/api/v1/me/quick-code', { data: { code: '2580' }, headers: { Origin: BASE_URL, 'X-CSRF-Token': await pageCsrf(page) } })
  expect(quick.status(), await quick.text()).toBeLessThan(300)
  const lock = await page.request.post('/api/v1/auth/logout', { headers: { Origin: BASE_URL, 'X-CSRF-Token': await pageCsrf(page) } })
  expect(lock.status(), await lock.text()).toBeLessThan(300)
  const unlock = await page.request.post(`/api/v1/devices/current/accounts/${acc.id}/unlock`, {
    data: { method: 'quick_code', secret: '2580', session_mode: 'cookie' },
    headers: { Origin: BASE_URL },
  })
  expect(unlock.status(), await unlock.text()).toBeLessThan(300)

  await page.goto('/admin')
  await expect(page.getByRole('heading', { name: 'Confirmez votre mot de passe' })).toBeVisible()
  await page.getByLabel('Mot de passe').fill('pas-le-bon')
  await page.getByRole('button', { name: 'Ouvrir la gestion' }).click()
  await expect(page.getByText('Mot de passe incorrect.')).toBeVisible()

  await page.getByLabel('Mot de passe').fill(acc.password)
  await page.getByRole('button', { name: 'Ouvrir la gestion' }).click()
  await expect(page.getByRole('heading', { name: 'Confirmez votre mot de passe' })).toBeHidden()
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  await context.close()
})

test('TV : fermée par défaut à un enfant, ouverte depuis la gestion des comptes', async ({ browser, page }) => {
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } })
  const child = await join(await context.newPage(), 'child')
  expect(child.policy.live_tv_allowed).toBe(false)
  await context.close()

  // The admin opens it on the child's card: the server keeps it.
  await page.goto(`/admin/utilisateurs?u=${child.id}`)
  const tv = page.getByRole('switch', { name: 'TV en direct' })
  await expect(tv).toHaveAttribute('aria-checked', 'false')
  await tv.click()
  await expect
    .poll(async () => ((await (await admin.get(`/api/v1/accounts/${child.id}/policy`)).json()) as { live_tv_allowed?: boolean }).live_tv_allowed)
    .toBe(true)
})
