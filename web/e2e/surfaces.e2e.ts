import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'
import { BASE_URL, STATE, STATE_DIR } from './env.ts'

/*
 * Module surfaces (ADR 0030), drawn by the site from the examples the
 * server and the TV share (api/surfaces/examples): played here from those
 * files, then once against the real server.
 */

const examples = join(import.meta.dirname, '..', '..', 'api', 'surfaces', 'examples')
const example = (name: string) => JSON.parse(readFileSync(join(examples, name), 'utf8'))
const items = (): Record<string, string> => JSON.parse(readFileSync(join(STATE_DIR, 'items.json'), 'utf8'))
const json = (route: Route, body: unknown, headers: Record<string, string> = {}) => route.fulfill({ status: 200, contentType: 'application/json', headers, body: JSON.stringify(body) })

/** The server's surfaces, played: the shared list plus a page of requests, the shared pages, and the actions. */
async function serve(page: Page) {
  const seen: { url: string; ifNoneMatch?: string }[] = []
  const lives: string[] = []
  const actions: unknown[] = []
  const list = example('list.json')
  list.surfaces.push({ module: 'exemple.surfaces', name: 'requests', placement: 'nav', label: 'Demandes', icon: 'list', refresh_s: 0 })
  await page.route(/\/api\/v1\/surfaces\?/, (route) => json(route, list))
  await page.route(/\/api\/v1\/surfaces\/[^/]+\/[^/?]+(\?.*)?$/, (route) => {
    const url = new URL(route.request().url())
    const inm = route.request().headers()['if-none-match']
    seen.push({ url: url.pathname + url.search, ifNoneMatch: inm })
    // Unchanged: a 304, no body.
    if (inm === '"v1"') return route.fulfill({ status: 304 })
    const name = url.pathname.split('/').pop()
    const body =
      name === 'queue'
        ? example('downloads-queue.json')
        : name === 'v2'
          ? example('downloads-v2.json')
          : name === 'search'
            ? example('search.json')
            : name === 'requests' || name === 'missing'
              ? example('form.json')
              : example('title-and-player.json')
    return json(route, body, { ETag: '"v1"' })
  })
  // The direct: what changed of the live elements.
  await page.route(/\/api\/v1\/surfaces\/[^/]+\/[^/]+\/live\?/, (route) => {
    lives.push(route.request().url())
    return json(route, example('live.json'), { ETag: '"l1"' })
  })
  await page.route(/\/api\/v1\/surfaces\/.+\/actions\/.+/, async (route) => {
    actions.push({ url: route.request().url(), body: route.request().postDataJSON(), key: route.request().headers()['idempotency-key'] })
    return json(route, example('action-results.json').results[0])
  })
  return { seen, actions, lives }
}

test('une page de module : dans le menu, dessinée bloc par bloc, et son formulaire envoyé après confirmation', async ({ page }) => {
  const { actions } = await serve(page)
  await page.goto('/')
  // Its menu entry: « Demandes » is the site's own (ADR 0071), so the module's says whose it is.
  await page.getByRole('link', { name: 'Module « exemple.surfaces »' }).first().click()
  await expect(page).toHaveURL(/\/m\/exemple\.surfaces\/requests$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Demandes' })).toBeVisible()
  await expect(page.getByText('Demandez un titre')).toBeVisible()
  await expect(page.getByText('Aucune autre demande')).toBeVisible()
  await expect(page.getByText('Le service de recherche ne répond pas.')).toBeVisible()
  await expect(page.getByRole('button', { name: /Dune/ })).toBeVisible()

  // The field, not the music player's « Pas ce titre » (ADR 0057).
  await page.getByRole('textbox', { name: 'Titre' }).fill('Dune, deuxième partie')
  await page.getByRole('button', { name: 'Envoyer' }).click()
  const confirm = page.getByRole('dialog', { name: 'Envoyer cette demande ?' })
  await confirm.getByRole('button', { name: 'Confirmer' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Demande envoyée' })).toBeVisible()
  expect(actions).toHaveLength(1)
  const sent = actions[0] as { url: string; body: { values: Record<string, unknown> }; key?: string }
  // The server refuses an action that does not say which client sends it.
  expect(sent.url).toContain('/api/v1/surfaces/exemple.surfaces/requests/actions/send?client=web&blocks=')
  expect(sent.body.values).toMatchObject({ title: 'Dune, deuxième partie', kind: 'movie', season: 1, urgent: false })
  expect(sent.key).toBeTruthy()
})

test('la file des téléchargements : chiffres, sections, un bloc trop récent sauté ou signalé', async ({ page }) => {
  const { seen } = await serve(page)
  await page.goto('/m/downloads/queue')
  await expect(page.getByText('18,4 Mo/s')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'En cours' })).toBeVisible()
  await expect(page.getByText('The.Odyssey.2026.2160p.mkv')).toBeVisible()
  await expect(page.getByText(/Échec : ce n.est pas une vidéo/)).toBeVisible()
  // « hologram » skipped; « timeline » essential: the update is asked.
  await expect(page.getByText('A block this TV does not know')).toHaveCount(0)
  await expect(page.getByText('Mettez l’application à jour pour voir ceci.')).toBeVisible()
  // « Tous les comptes » opens the same page with its parameter.
  await page.getByRole('button', { name: 'Tous les comptes' }).click()
  await expect(page).toHaveURL(/p\.scope=all/)
  await expect.poll(() => seen.some((s) => s.url.includes('p.scope=all'))).toBe(true)
  // Read again after its refresh_s (5 s): with If-None-Match, answered 304.
  await expect.poll(() => seen.filter((s) => s.ifNoneMatch === '"v1"').length, { timeout: 15_000 }).toBeGreaterThan(0)
  await expect(page.getByText('The.Odyssey.2026.2160p.mkv')).toBeVisible()
})

test('sur la fiche d’un titre et à l’accueil : la section, le bouton, la rangée', async ({ page }) => {
  const { seen } = await serve(page)
  const id = items()['Essai Direct']
  await page.goto(`/titre/${id}`)
  await expect(page.getByText('Le désert a été filmé en Jordanie et à Abou Dhabi.')).toBeVisible()
  expect(seen.some((s) => s.url.includes(`item_id=${id}`))).toBe(true)
  // The title.action button opens its surface for this title.
  await page.getByRole('button', { name: /Où j.en étais/ }).first().click()
  await expect(page.getByRole('dialog', { name: /Où j.en étais/ })).toBeVisible()
  await page.keyboard.press('Escape')

  await page.goto('/')
  await expect(page.getByRole('region', { name: /Ce qu.il me manque/ })).toBeVisible()
})

test('une page riche (blocs version 2) : en-tête, carte en avant, direct, onglets, actions des lignes', async ({ page }) => {
  const { seen, actions, lives } = await serve(page)
  await page.goto('/m/downloads/v2')
  // The header is the page's title: one h1, its figures, the first one large.
  await expect(page.getByRole('heading', { level: 1, name: 'Téléchargements' })).toHaveCount(1)
  await expect(page.getByText('Les vôtres')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'L’Odyssée' }).or(page.getByRole('heading', { name: /L.Odyssée/ }))).toBeVisible()
  await expect(page.getByText('42 % · 12 min')).toBeVisible()
  await expect(page.getByRole('img', { name: /Débit : 18,4 Mo\/s/ })).toBeVisible()
  // The TV's notice is not here.
  await expect(page.getByText(/se fait depuis le site/)).toHaveCount(0)

  // The direct, every live_s (2 s): only what changed, without drawing the page again.
  await expect(page.getByText('44 % · 11 min')).toBeVisible({ timeout: 8000 })
  await expect(page.getByRole('img', { name: /Débit : 19,0 Mo\/s/ })).toBeVisible()
  expect(lives[0]).toContain('client=web&blocks=2')

  // A row's actions; « Annuler » asks first, in the module's words.
  const lost = page.getByRole('listitem').filter({ hasText: 'Lost.S01.1080p' })
  await expect(lost.getByText('Valentin')).toBeVisible()
  await lost.getByRole('button', { name: 'Annuler' }).click()
  const confirm = page.getByRole('dialog', { name: /Le fichier partiel est effacé/ })
  await confirm.getByRole('button', { name: 'Confirmer' }).click()
  await expect.poll(() => actions.length).toBe(1)
  expect((actions[0] as { url: string; body: { params: Record<string, string> } }).url).toContain('/actions/cancel')
  expect((actions[0] as { body: { params: Record<string, string> } }).body.params).toMatchObject({ id: 'dwn_01JD8XQ3R5V7W9Y1Z3A5C7E9G8' })

  // A link pasted, with its library.
  await page.getByLabel('Lien', { exact: true }).fill('magnet:?xt=urn:btih:0123456789abcdef')
  await page.getByLabel('Bibliothèque', { exact: true }).selectOption('lib2')
  await page.getByRole('button', { name: 'Télécharger' }).click()
  await expect.poll(() => actions.length).toBe(2)
  expect((actions[1] as { body: { values: Record<string, unknown> } }).body.values).toEqual({ link: 'magnet:?xt=urn:btih:0123456789abcdef', library: 'lib2' })
  await expect(page.getByLabel('Lien', { exact: true })).toHaveValue('')

  // A .torrent file, sent encoded within the action.
  await page.getByLabel('Fichier .torrent').setInputFiles({ name: 'ubuntu.torrent', mimeType: 'application/x-bittorrent', buffer: Buffer.from('d8:announce') })
  await expect(page.getByText('ubuntu.torrent')).toBeVisible()
  await page.getByRole('button', { name: 'Envoyer' }).click()
  await expect.poll(() => actions.length).toBe(3)
  expect((actions[2] as { body: { values: Record<string, unknown> } }).body.values).toEqual({ torrent: { name: 'ubuntu.torrent', data_base64: Buffer.from('d8:announce').toString('base64') } })

  // A tab: the page read again with its parameter, in the address.
  await page.getByRole('radio', { name: /Tous les comptes/ }).click()
  await expect(page).toHaveURL(/p\.scope=all/)
  await expect.poll(() => seen.some((x) => x.url.includes('/v2?') && x.url.includes('p.scope=all'))).toBe(true)
})

test('une recherche (blocs version 2) : relue au repos de la frappe, sans perdre le champ', async ({ page }) => {
  const { seen } = await serve(page)
  await page.goto('/m/exemple.surfaces/search')
  await expect(page.getByRole('heading', { level: 1, name: 'Chercher un torrent' })).toBeVisible()
  const box = page.getByRole('searchbox', { name: 'Un titre, une année…' })
  await expect(box).toHaveValue('dune 2160p')
  await box.fill('o')
  await expect(page.getByText('Au moins 2 caractères')).toBeVisible()
  await box.fill('odyssée')
  await expect(page).toHaveURL(/p\.q=odyss%C3%A9e/)
  await expect.poll(() => seen.some((x) => x.url.includes('p.q=odyss%C3%A9e'))).toBe(true)
  // The page read again, the field kept with its focus.
  await expect(box).toBeFocused()
  await expect(page.getByText('Dune.Part.Two.2024.2160p.UHD.BluRay.REMUX')).toBeVisible()
})

test('dans la fiche d’un module : « Dans les applications », client par client', async ({ page }) => {
  const patches: unknown[] = []
  let tv = { enabled: false, audience: 'downloads_allowed', default: { enabled: false, audience: 'downloads_allowed' } }
  await page.route(/\/api\/v1\/admin\/surfaces\?module=downloads/, (route) =>
    json(route, {
      items: [
        {
          module: 'downloads',
          name: 'queue',
          placement: 'nav',
          label: 'Téléchargements',
          icon: 'download',
          module_enabled: true,
          audiences: ['downloads_allowed', 'admins'],
          clients: { web: { enabled: true, audience: 'downloads_allowed', default: { enabled: true, audience: 'downloads_allowed' } }, tv },
        },
      ],
    }),
  )
  await page.route(/\/api\/v1\/admin\/surfaces\/downloads\/queue$/, (route) => {
    const body = route.request().postDataJSON()
    patches.push(body)
    tv = { ...tv, enabled: body.enabled ?? tv.default.enabled }
    return json(route, {})
  })
  await page.goto('/admin/modules?module=downloads')
  const apps = page.getByRole('region', { name: 'Dans les applications' })
  await expect(apps.getByText('Une page du menu')).toBeVisible()
  await apps.getByRole('switch', { name: 'Afficher Téléchargements sur TV' }).click()
  await expect.poll(() => patches).toEqual([{ client: 'tv', enabled: true }])
  await expect(apps.getByRole('button', { name: 'Revenir à sa proposition' })).toBeVisible()
  await apps.getByRole('button', { name: 'Revenir à sa proposition' }).click()
  await expect.poll(() => patches.at(-1)).toEqual({ client: 'tv', enabled: null, audience: null })
})

test('contre le vrai serveur : la page Téléchargements des surfaces et ses réglages', async ({ page }) => {
  // On, as an admin would (through the web origin, with its CSRF token); its page is off on the site by default.
  const admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  const csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const headers = { 'X-CSRF-Token': csrf }
  expect((await admin.fetch('/api/v1/admin/modules/downloads', { method: 'PATCH', data: { enabled: true }, headers })).ok()).toBe(true)
  const before = await (await admin.get('/api/v1/admin/surfaces?module=downloads')).json()
  expect(before.items[0].clients.web.enabled).toBe(false)
  expect((await admin.fetch('/api/v1/admin/surfaces/downloads/queue', { method: 'PATCH', data: { client: 'web', enabled: true }, headers })).ok()).toBe(true)

  // Its page, drawn from the server's own answer (version 2): its header is the title, in the account's language.
  await page.goto('/m/downloads/queue')
  await expect(page.getByRole('heading', { level: 1, name: 'Téléchargements' })).toHaveCount(1)
  await expect(page.locator('main dl dt').first()).toBeVisible()

  // Its settings, as the server keeps them: the site on (as set here), the TV off.
  await page.goto('/admin/modules?module=downloads')
  const apps = page.getByRole('region', { name: 'Dans les applications' })
  await expect(apps).toBeVisible()
  await expect(apps.getByRole('switch', { name: /sur Site/ })).toBeChecked()
  await expect(apps.getByRole('switch', { name: /sur TV/ })).not.toBeChecked()

  // Back to what the module proposes.
  expect((await admin.fetch('/api/v1/admin/surfaces/downloads/queue', { method: 'PATCH', data: { client: 'web', enabled: null }, headers })).ok()).toBe(true)
  await admin.dispose()
})
