import { expect, request, test } from '@playwright/test'
import type { APIRequestContext, Browser } from '@playwright/test'
import { BASE_URL, STATE } from './env.ts'

/*
 * Languages of the interface (lot F7, frontend.md §3.8): two accounts of the
 * same server each see their own language, changing one leaves the other
 * alone, and the server's default language is the login screen's.
 */

test.describe.configure({ mode: 'serial' })

let admin: APIRequestContext
let csrf = ''

const send = (method: 'POST' | 'PUT', path: string, data?: unknown) => admin.fetch(path, { method, data, headers: { 'X-CSRF-Token': csrf } })

test.beforeAll(async () => {
  admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
})

test.afterAll(async () => {
  // Whatever happened, the server goes back to French for the other tests.
  await send('PUT', '/api/v1/admin/server/default-locale', { default_locale: 'fr' })
  await admin.dispose()
})

/** A person invited to the server, who asked for English, signed in in a browser of their own. */
async function englishGuest(browser: Browser) {
  const res = await send('POST', '/api/v1/invitations', {
    role: 'adult',
    policy: {
      all_libraries: true,
      library_ids: [],
      age_limit: 'none',
      remote_access: true,
      remote_max_quality: 'original',
      quick_code_allowed: false,
      private_quota_bytes: 0,
      downloads_allowed: false,
    },
  })
  expect(res.status(), await res.text()).toBe(201)
  const code = ((await res.json()) as { code: string }).code
  const guest = await request.newContext({ baseURL: BASE_URL, storageState: { cookies: [], origins: [] }, extraHTTPHeaders: { Origin: BASE_URL } })
  expect((await guest.get(`/api/v1/invitations/by-code/${encodeURIComponent(code)}`)).ok()).toBe(true)
  const token = (await guest.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const accepted = await guest.post(`/api/v1/invitations/by-code/${encodeURIComponent(code)}/accept`, {
    headers: { 'X-CSRF-Token': token },
    data: { email: `anglais-${Date.now()}@protoflix.test`, password: `Essai-${Date.now()}-en`, display_name: 'Sam', locale: 'en', device: { name: 'Playwright', client: 'protoflix-web' } },
  })
  expect(accepted.status(), await accepted.text()).toBe(201)
  const context = await browser.newContext({ storageState: await guest.storageState() })
  await guest.dispose()
  return context
}

test('deux comptes, deux langues : chacun voit la sienne, sans rien changer à l’autre', async ({ browser, page }) => {
  const context = await englishGuest(browser)
  const sam = await context.newPage()

  await sam.goto('/compte')
  await expect(sam.getByRole('heading', { name: 'Account and preferences' })).toBeVisible()
  await expect(sam.locator('html')).toHaveAttribute('lang', 'en')
  await expect(sam.getByRole('link', { name: 'Movies' }).first()).toBeVisible()

  await page.goto('/compte')
  await expect(page.getByRole('heading', { name: 'Compte et préférences' })).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('lang', 'fr')

  // Sam switches to French: kept on the account, the admin's page stays French.
  await sam.getByRole('radiogroup', { name: 'Language' }).getByRole('radio', { name: 'Français' }).click()
  await expect(sam.getByRole('heading', { name: 'Compte et préférences' })).toBeVisible()
  await sam.reload()
  await expect(sam.getByRole('heading', { name: 'Compte et préférences' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Compte et préférences' })).toBeVisible()

  // And back to English, for the rest of this account's life.
  await sam.getByRole('radiogroup', { name: 'Langue' }).getByRole('radio', { name: 'English' }).click()
  await expect(sam.getByRole('heading', { name: 'Account and preferences' })).toBeVisible()
  await context.close()
})

test('la langue par défaut du serveur est celle de l’écran de connexion', async ({ browser, page }) => {
  await page.goto('/admin/serveur')
  const choice = page.getByRole('radiogroup', { name: 'Langue par défaut du serveur' })
  await choice.getByRole('radio', { name: 'English' }).click()
  await expect(choice.getByRole('radio', { name: 'English' })).toHaveAttribute('aria-checked', 'true')

  // Someone with no account on this browser: the login screen speaks the server's language.
  const stranger = await browser.newContext({ storageState: { cookies: [], origins: [] }, locale: 'fr-FR' })
  const login = await stranger.newPage()
  await login.goto('/connexion')
  await expect(login.locator('html')).toHaveAttribute('lang', 'en')
  await stranger.close()

  // The admin's own account keeps its language.
  await page.reload()
  await expect(page.getByRole('radiogroup', { name: 'Langue par défaut du serveur' })).toBeVisible()
  await page.getByRole('radiogroup', { name: 'Langue par défaut du serveur' }).getByRole('radio', { name: 'Français' }).click()
  await expect(page.getByRole('radiogroup', { name: 'Langue par défaut du serveur' }).getByRole('radio', { name: 'Français' })).toHaveAttribute('aria-checked', 'true')
})
