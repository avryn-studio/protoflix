import { expect, request } from '@playwright/test'
import type { APIRequestContext, Browser, Page } from '@playwright/test'
import { BASE_URL, STATE } from './env.ts'

/*
 * Who uses the server of the scenarios: its administrator, and adult accounts made for one
 * scenario. Their passwords exist only for the run.
 */

/** The administrator's calls, with what a change needs (origin and CSRF token). */
export async function administrator(): Promise<{ api: APIRequestContext; send: (method: string, path: string, data?: unknown, headers?: Record<string, string>) => ReturnType<APIRequestContext['fetch']> }> {
  const api = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  const csrf = (await api.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  return { api, send: (method, path, data, headers) => api.fetch(path, { method, data, headers: { 'X-CSRF-Token': csrf, ...headers } }) }
}

/** An adult account by invitation, signed in here, and on [devices] too. */
export async function account(
  browser: Browser,
  viewport = { width: 1280, height: 800 },
  more: { reducedMotion?: 'reduce'; hasTouch?: boolean } = {},
  { name = 'Alix', devices = [] as { name: string; client: string }[] } = {},
) {
  const admin = await administrator()
  const policy = { all_libraries: true, library_ids: [], age_limit: 'none', remote_access: true, remote_max_quality: 'original', quick_code_allowed: true, private_quota_bytes: 0, downloads_allowed: false }
  const res = await admin.send('POST', '/api/v1/invitations', { role: 'adult', policy })
  expect(res.status(), await res.text()).toBe(201)
  const { code } = (await res.json()) as { code: string }
  await admin.api.dispose()

  const email = `compte-${Date.now()}-${Math.round(Math.random() * 1e6)}@protoflix.test`
  const password = `Essai-${crypto.randomUUID()}`
  const visitor = () => request.newContext({ baseURL: BASE_URL, storageState: { cookies: [], origins: [] }, extraHTTPHeaders: { Origin: BASE_URL } })
  const guest = await visitor()
  expect((await guest.get(`/api/v1/invitations/by-code/${encodeURIComponent(code)}`)).ok()).toBe(true)
  const token = (await guest.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const accepted = await guest.post(`/api/v1/invitations/by-code/${encodeURIComponent(code)}/accept`, {
    headers: { 'X-CSRF-Token': token },
    data: { email, password, display_name: name, locale: 'fr', device: { name: 'Playwright', client: 'protoflix-web' } },
  })
  expect(accepted.status(), await accepted.text()).toBe(201)
  for (const device of devices) {
    const other = await visitor()
    const login = await other.post('/api/v1/auth/login', { data: { email, password, device, session_mode: 'cookie' } })
    expect(login.ok(), await login.text()).toBe(true)
    await other.dispose()
  }
  const context = await browser.newContext({ storageState: await guest.storageState(), viewport, ...more })
  await guest.dispose()
  return { context, page: await context.newPage(), password }
}

/** Nothing wider than the screen; what sticks out is named. */
export const fits = async (page: Page) =>
  expect(
    await page.evaluate(() => {
      const wide = document.documentElement.scrollWidth
      if (wide <= window.innerWidth) return []
      return [...document.querySelectorAll('body *')].filter((e) => e.getBoundingClientRect().right > window.innerWidth + 0.5).map((e) => `${window.innerWidth} px: ${e.tagName}.${e.className} ${Math.round(e.getBoundingClientRect().right)} ${e.textContent?.slice(0, 40)}`)
    }),
  ).toEqual([])

/** Takes a library of a scenario away: the others do not meet its titles. */
export async function dropLibrary(admin: Awaited<ReturnType<typeof administrator>>, library: string) {
  if (!library) return
  const res = await admin.send('DELETE', `/api/v1/libraries/${library}`, undefined, { 'X-Confirm-Delete': library })
  expect(res.status(), await res.text()).toBe(204)
}
