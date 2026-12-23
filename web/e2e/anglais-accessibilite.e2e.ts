import { expect, request, test } from '@playwright/test'
import type { APIRequestContext, Page } from '@playwright/test'
import { albums, fixtures } from './media.ts'
import { BASE_URL, STATE } from './env.ts'

/*
 * The audit of 2026-12-10 (docs/design/revue-v1.md, 7.13 to 7.16), run at each
 * change: every management page and the account page, for an administrator
 * who asked for English.
 * - No French left: words of the dictionaries, not of the data (film titles,
 *   library names), which are the server's and stay as they were written.
 * - What a screen reader needs: one `main`, a level-one heading, a name for
 *   every control and gauge, ARIA references that point to something, and an
 *   alternative text (even empty) for every image.
 */

let admin: APIRequestContext
let csrf = ''
const send = (method: 'PATCH' | 'PUT', path: string, data?: unknown) => admin.fetch(path, { method, data, headers: { 'X-CSRF-Token': csrf } })

const MODULES = ['requests', 'library.quality']

test.beforeAll(async () => {
  admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const res = await send('PATCH', '/api/v1/me', { locale: 'en' })
  expect(res.ok(), await res.text()).toBe(true)
  // On, so that their pages are read, not the note that says they are off.
  for (const id of MODULES) await send('PATCH', `/api/v1/admin/modules/${id}`, { enabled: true })
})

test.afterAll(async () => {
  for (const id of MODULES) await send('PATCH', `/api/v1/admin/modules/${id}`, { enabled: false })
  // Whatever happened, the administrator goes back to French for the other tests.
  await send('PATCH', '/api/v1/me', { locale: 'fr' })
  await admin.dispose()
})

/** The data the tests put on the server: written by people, never translated. */
const DATA = [
  ...fixtures.map((f) => f.title),
  ...albums.flatMap((a) => [a.title, a.artist, a.genre, ...a.tracks]),
  'Musique d’essai',
  'Essais',
]

/** Words that only French text has (as whole words), and its letters with accents and quotes. */
const FRENCH = /\b(le|la|les|des|du|une|aux|est|sont|pour|avec|dans|sur|pas|vos|votre|nous|vous|ou|mais|aucun|aucune|cette|ces)\b|[éèêàçùôîûœ«»]/i

/** The page's visible text, without what is marked as another language (a language's own name, « Français »). */
async function englishText(page: Page) {
  return page.evaluate(() => {
    const out: string[] = []
    const walk = (el: Element) => {
      const lang = el.getAttribute('lang')
      if (lang && !lang.startsWith('en')) return
      if (el instanceof HTMLElement && (el.hidden || getComputedStyle(el).display === 'none' || getComputedStyle(el).visibility === 'hidden')) return
      if (el.tagName === 'SCRIPT' || el.tagName === 'STYLE') return
      for (const n of el.childNodes) {
        if (n.nodeType === Node.TEXT_NODE) {
          const s = n.textContent?.trim()
          if (s) out.push(s)
        } else if (n instanceof Element) walk(n)
      }
      // Names given to the screen reader alone count too.
      for (const a of ['aria-label', 'title', 'placeholder', 'alt']) {
        const v = el.getAttribute(a)?.trim()
        if (v) out.push(v)
      }
    }
    walk(document.body)
    return out
  })
}

function frenchLeft(lines: string[]) {
  return lines
    .map((l) => DATA.reduce((s, d) => s.split(d).join(' '), l))
    .filter((l) => FRENCH.test(l))
}

/** What a screen reader would stumble on. */
async function accessibilityFaults(page: Page) {
  return page.evaluate(() => {
    const faults: string[] = []
    const visible = (el: Element) => !(el instanceof HTMLElement) || !!(el.offsetParent || el.getClientRects().length)
    const mains = document.querySelectorAll('main, [role=main]')
    if (mains.length !== 1) faults.push(`${mains.length} main`)
    if (!document.querySelector('h1, [role=heading][aria-level="1"]')) faults.push('no h1')

    // A control's name, as the accessibility tree computes it, approximately: what is read first.
    const nameOf = (el: Element): string => {
      const by = el.getAttribute('aria-labelledby')
      if (by) return by.split(/\s+/).map((id) => document.getElementById(id)?.textContent ?? '').join(' ').trim()
      const label = el.getAttribute('aria-label')?.trim()
      if (label) return label
      if (el instanceof HTMLInputElement || el instanceof HTMLSelectElement || el instanceof HTMLTextAreaElement || el instanceof HTMLMeterElement || el instanceof HTMLProgressElement) {
        const own = Array.from(el.labels ?? []).map((l) => l.textContent ?? '').join(' ').trim()
        if (own) return own
        if (el instanceof HTMLInputElement && ['submit', 'button', 'reset'].includes(el.type)) return el.value
        return el.getAttribute('title')?.trim() || (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement ? el.placeholder.trim() : '')
      }
      const text = (el.textContent ?? '').trim()
      if (text) return text
      const img = el.querySelector('img[alt], svg[aria-label]')
      return img?.getAttribute('alt')?.trim() || img?.getAttribute('aria-label')?.trim() || el.getAttribute('title')?.trim() || ''
    }
    const describe = (el: Element) => `${el.tagName.toLowerCase()}${el.id ? '#' + el.id : ''}${el.className && typeof el.className === 'string' ? '.' + el.className.split(/\s+/)[0] : ''}`

    const controls = 'button, a[href], input:not([type=hidden]), select, textarea, meter, progress, [role=button], [role=link], [role=checkbox], [role=switch], [role=radio], [role=tab], [role=slider], [role=progressbar], [role=meter], [role=combobox], [role=menuitem], [role=option]'
    for (const el of document.querySelectorAll(controls)) {
      if (!visible(el) || el.closest('[aria-hidden=true]')) continue
      // A radio inside a labelled group, an option of a listbox: named by their text, checked like the rest.
      if (!nameOf(el)) faults.push(`unnamed ${describe(el)}`)
    }
    for (const el of document.querySelectorAll('img')) {
      if (visible(el) && !el.hasAttribute('alt') && el.getAttribute('role') !== 'presentation' && !el.closest('[aria-hidden=true]')) faults.push(`img without alt ${el.getAttribute('src')?.slice(0, 60)}`)
    }
    for (const attr of ['aria-controls', 'aria-labelledby', 'aria-describedby', 'aria-owns', 'aria-activedescendant']) {
      for (const el of document.querySelectorAll(`[${attr}]`)) {
        for (const id of (el.getAttribute(attr) ?? '').split(/\s+/).filter(Boolean)) {
          if (!document.getElementById(id)) faults.push(`${attr}="${id}" on ${describe(el)} points to nothing`)
        }
      }
    }
    return faults
  })
}

/** The pages of the audit: management, its sub-pages, and the account. */
const PAGES = ['/admin', '/admin/bibliotheques', '/admin/identifier', '/admin/sessions', '/admin/taches', '/admin/utilisateurs', '/admin/serveur', '/admin/serveur/general', '/admin/serveur/lecture', '/admin/serveur/conversion', '/admin/serveur/stockage', '/admin/serveur/mises-a-jour', '/admin/serveur/liens', '/admin/serveur/liens/inviter', '/admin/serveur/liens/accepter', '/admin/serveur/notifications', '/admin/serveur/gardien', '/admin/serveur/sauvegarde', '/admin/serveur/erreurs', '/admin/serveur/workers', '/admin/serveur/qualite', '/admin/demandes', '/demandes', '/livres', '/admin/modules', '/compte', '/compte#sous-titres', '/compte#appareils', '/compte#connexion', '/compte#donnees']

async function audit(page: Page, path: string) {
  await page.goto(path)
  await auditHere(page, path)
}

/** The page as it stands now (after a click that opened something). */
async function auditHere(page: Page, path: string) {
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await expect(page.locator('main h1, main [role=heading][aria-level="1"]').first()).toBeVisible()
  // Lists and gauges fill in after the heading: settled before reading.
  await page.waitForLoadState('networkidle')
  await page.waitForTimeout(300)
  const french = frenchLeft(await englishText(page))
  const faults = await accessibilityFaults(page)
  expect.soft(french, `${path}: French text for an English administrator`).toEqual([])
  expect.soft(faults, `${path}: accessibility`).toEqual([])
}

for (const path of PAGES) {
  test(`in English, readable by a screen reader: ${path}`, async ({ page }) => {
    await audit(page, path)
  })
}

test('in English, readable by a screen reader: each module’s page', async ({ page }) => {
  const res = await admin.get('/api/v1/admin/modules')
  expect(res.ok(), await res.text()).toBe(true)
  const body = (await res.json()) as { id: string }[] | { items: { id: string }[] }
  const ids = (Array.isArray(body) ? body : body.items).map((m) => m.id)
  expect(ids.length).toBeGreaterThan(0)
  for (const id of ids) await audit(page, `/admin/modules?module=${encodeURIComponent(id)}`)
})

test('in English, readable by a screen reader: a remote worker’s token, then its revocation', async ({ page }) => {
  const name = `Audit ${Date.now()}`
  await page.goto('/admin/serveur/workers')
  await page.getByPlaceholder('Worker name').fill(name)
  await page.getByRole('button', { name: 'Add', exact: true }).click()
  // The token, shown this once: in English and readable, warning included.
  await expect(page.getByRole('region', { name: `The token of “${name}”` })).toBeVisible()
  await expect(page.getByText(/^pfw1_/)).toBeVisible()
  await auditHere(page, '/admin/serveur/workers (token)')
  await page.getByLabel('I have put this token somewhere safe').check()
  await page.getByRole('button', { name: 'Done' }).click()

  // The question before revoking, then the worker gone.
  await page.getByRole('button', { name: `Revoke “${name}”` }).click()
  await expect(page.getByRole('group', { name: new RegExp(`^Revoke “${name}”\?`) })).toBeVisible()
  await auditHere(page, '/admin/serveur/workers (revoke)')
  await page.getByRole('group', { name: new RegExp(`^Revoke “${name}”\?`) }).getByRole('button', { name: 'Revoke', exact: true }).click()
  await expect(page.getByText(name, { exact: true })).toHaveCount(0)
})
