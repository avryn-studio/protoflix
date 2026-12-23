import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, utimesSync } from 'node:fs'
import type { Server } from 'node:http'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { FILMS_KEY, filmDatabase, works } from './films.ts'
import { albums, fixtures } from './media.ts'
import { account, administrator, dropLibrary, fits } from './people.ts'

/*
 * « Demandes » (ADR 0071) from end to end, on a real server: a relative asks, the
 * administrator answers, the title arrives and its asker is told. The film database is
 * ours (films.ts).
 */

test.describe.configure({ mode: 'serial' })
// A server given already built has the real TMDB addresses: it is never asked.
test.skip(!!process.env.E2E_SERVER_BIN, 'needs the server built by the setup (films.ts)')

const [film, , series] = works
const dir = mkdtempSync(join(tmpdir(), 'protoflix-demandes-'))
const shots = process.env.E2E_SHOTS
const shot = async (page: Page, name: string) => {
  if (!shots) return
  await page.waitForTimeout(900) // the entrances end
  await page.screenshot({ path: join(shots, `demandes-${name}.png`), fullPage: true })
}
const said = (page: Page, text: string | RegExp) => expect(page.getByRole('status').filter({ hasText: text })).toBeVisible()
const bell = async (page: Page) => page.getByRole('button', { name: /^Notifications/ }).first().click()

let database: Server
let library = ''
let admin: Awaited<ReturnType<typeof administrator>>
let relative: Awaited<ReturnType<typeof account>>

test.beforeAll(async ({ browser }) => {
  const root = resolve(import.meta.dirname, '.music')
  const cover = albums.find((a) => a.cover)!
  database = await filmDatabase(readFileSync(join(root, cover.artist, `${cover.title} (${cover.year})`, 'cover.jpg')))
  admin = await administrator()
  const lib = await admin.send('POST', '/api/v1/libraries', { name: 'Arrivages', kind: 'movies', paths: [dir] })
  expect(lib.status(), await lib.text()).toBe(201)
  library = ((await lib.json()) as { id: string }).id
  relative = await account(browser, { width: 1280, height: 800 }, {}, { name: 'Camille' })
})

test.afterAll(async () => {
  await admin.send('PATCH', '/api/v1/admin/modules/requests', { enabled: false })
  await admin.send('PATCH', '/api/v1/admin/metadata-sources/metadata.tmdb', { enabled: false })
  await dropLibrary(admin, library)
  // The film database looked for the other films too: what waits for a choice is left as it is.
  const { items } = (await (await admin.api.get('/api/v1/admin/catalog/review')).json()) as { items: { item: { id: string } }[] }
  for (const { item } of items) expect((await admin.send('DELETE', `/api/v1/admin/catalog/review/${item.id}`)).ok()).toBe(true)
  await admin.api.dispose()
  await relative?.context.close()
  database.closeAllConnections()
  database.close()
  rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 })
})

test('éteint, rien ne s’en voit ; un administrateur l’allume dans Modules', async ({ page }) => {
  await relative.page.goto('/demandes')
  await expect(relative.page.getByText('Les demandes ne sont pas ouvertes sur ce serveur')).toBeVisible()
  await page.goto('/admin/demandes')
  await page.getByRole('main').getByRole('link', { name: 'Modules' }).click()
  const panel = page.getByRole('dialog', { name: 'Demandes' })
  await panel.getByRole('switch', { name: 'Activer Demandes' }).click()
  // It says what it will do first.
  await page.getByRole('dialog').last().getByRole('button', { name: /^Activer/ }).click()
  // It needs a source of films, set up in the libraries' page: the way there is a button, not a dead end.
  await page.getByRole('dialog').last().getByRole('link', { name: 'Régler TMDB' }).click()
  await expect(page).toHaveURL(/\/admin\/bibliotheques#sources-metadonnees$/)
  await expect(page.getByRole('heading', { name: 'Sources de métadonnées' })).toBeInViewport()
  await page.goto('/admin/modules?module=requests')
  await page.getByRole('dialog', { name: 'Demandes' }).getByRole('button', { name: 'Régler TMDB' }).click()
  await expect(page).toHaveURL(/\/admin\/bibliotheques#sources-metadonnees$/)
  const on = await admin.send('PATCH', '/api/v1/admin/metadata-sources/metadata.tmdb', { enabled: true, settings: { api_key: FILMS_KEY } })
  expect(on.ok(), await on.text()).toBe(true)
  await expect.poll(async () => (await admin.api.get('/api/v1/me/requests/search?q=sel')).status()).toBe(200)
  await shot(page, 'module')
})

test('un proche cherche un film et une saison, et les demande avec un mot', async () => {
  const { page } = relative
  await page.goto('/')
  await page.getByRole('button', { name: /Camille/ }).first().click()
  await page.getByRole('link', { name: 'Demandes' }).or(page.getByRole('menuitem', { name: 'Demandes' })).or(page.getByRole('button', { name: 'Demandes' })).first().click()
  await expect(page.getByRole('heading', { level: 1, name: 'Demandes' })).toBeVisible()
  await expect(page.getByText('Vous n’avez rien demandé')).toBeVisible()
  await shot(page, 'vide')

  await page.getByRole('searchbox', { name: 'Chercher un titre à demander' }).fill('Traversée')
  await expect(page.getByRole('button', { name: `Demander « ${film.name} »` })).toBeVisible()
  await fits(page)
  await shot(page, 'resultats')

  await page.getByRole('button', { name: `Demander « ${film.name} »` }).click()
  const ask = page.getByRole('dialog', { name: `Demander « ${film.name} »` })
  await ask.getByRole('textbox', { name: /Un mot/ }).fill('Pour <b>dimanche</b> soir')
  await shot(page, 'demander')
  await ask.getByRole('button', { name: 'Envoyer la demande' }).click()
  await expect(ask).toBeHidden()
  await said(page, 'est envoyée')
  const mine = page.getByRole('region', { name: 'Mes demandes' }).getByRole('listitem')
  await expect(mine.filter({ hasText: film.name })).toContainText('En attente')
  // Asked already: the result says so, and offers it no more.
  await expect(page.getByRole('button', { name: `Demander « ${film.name} »` })).toHaveCount(0)

  await page.getByRole('button', { name: `Demander « ${series.name} »` }).click()
  const season = page.getByRole('dialog', { name: `Demander « ${series.name} »` })
  await season.getByRole('combobox', { name: 'Ce que vous demandez' }).selectOption('2')
  await season.getByRole('button', { name: 'Envoyer la demande' }).click()
  await expect(season).toBeHidden()
  await expect(mine.filter({ hasText: 'Saison 2' })).toContainText('En attente')
  await expect(page.getByText('2 sur 10 en attente de réponse')).toBeVisible()
  await shot(page, 'envoyees')
})

test('l’administrateur est prévenu, accepte l’une et refuse l’autre avec un mot', async ({ page }) => {
  await page.goto('/')
  await bell(page)
  await expect(page.getByText('Demandé par Camille').first()).toBeVisible()
  await shot(page, 'cloche-admin')
  await page.getByText('Demandé par Camille').first().click()
  await expect(page).toHaveURL(/\/admin\/demandes$/)
  const entry = (name: string) => page.getByRole('main').locator('li[data-state]').filter({ hasText: name })
  // A note is text, never markup.
  await expect(entry(film.name)).toContainText('Pour <b>dimanche</b> soir')
  await fits(page)
  await shot(page, 'a-decider')
  await page.getByRole('button', { name: `Accepter « ${film.name} (${film.year}) »` }).click()
  await said(page, 'est accepté')
  await page.getByRole('button', { name: new RegExp(`^Refuser « ${series.name}.*saison 2`) }).click()
  const refuse = page.getByRole('dialog')
  await refuse.getByRole('textbox', { name: /Un mot/ }).fill('Plus de place sur le disque')
  await shot(page, 'refuser')
  await refuse.getByRole('button', { name: 'Refuser' }).click()
  await expect(refuse).toBeHidden()
  // Nothing left to decide: what is under way is one choice away.
  await page.getByRole('radio', { name: /Acceptées/ }).click()
  await expect(entry(film.name)).toBeVisible()
  await shot(page, 'acceptees')
  await page.getByRole('radio', { name: /Closes/ }).click()
  await expect(entry(series.name)).toContainText('Plus de place sur le disque')
})

test('le proche lit les réponses, sur son téléphone aussi', async () => {
  const { page } = relative
  await page.goto('/demandes')
  const mine = page.getByRole('region', { name: 'Mes demandes' }).getByRole('listitem')
  await expect(mine.filter({ hasText: film.name })).toContainText('Acceptée')
  await expect(mine.filter({ hasText: series.name })).toContainText('Plus de place sur le disque')
  await bell(page)
  await expect(page.getByText('Votre demande est acceptée')).toBeVisible()
  await expect(page.getByText('Votre demande est refusée')).toBeVisible()
  await shot(page, 'cloche-proche')
  await page.keyboard.press('Escape')
  for (const width of [768, 390, 320]) {
    await page.setViewportSize({ width, height: 844 })
    await page.goto('/demandes?q=travers%C3%A9e')
    await expect(page.getByRole('region', { name: 'Résultats' }).getByRole('listitem').first()).toBeVisible()
    await fits(page)
    await shot(page, `proche-${width}`)
  }
  await page.setViewportSize({ width: 1280, height: 800 })
})

test('le film arrive : la demande se ferme, le proche est prévenu et l’ouvre', async ({ page }) => {
  const to = join(dir, `${film.name} (${film.year})`)
  mkdirSync(to, { recursive: true })
  const file = join(to, `${film.name} (${film.year}).mp4`)
  copyFileSync(resolve(import.meta.dirname, '.media', fixtures[0].file), file)
  // Written an hour ago: the scan leaves a file still being copied for later.
  const before = new Date(Date.now() - 3_600_000)
  utimesSync(file, before, before)
  const scan = await admin.send('POST', `/api/v1/libraries/${library}/scan`)
  expect(scan.ok(), await scan.text()).toBe(true)

  const p = relative.page
  await p.goto('/demandes')
  await expect(p.getByRole('region', { name: 'Mes demandes' }).getByRole('listitem').filter({ hasText: film.name })).toContainText('Arrivée', { timeout: 60_000 })
  await bell(p)
  await expect(p.getByText('Le titre que vous attendiez est arrivé')).toBeVisible()
  await shot(p, 'arrivee')
  await p.getByText('Le titre que vous attendiez est arrivé').click()
  await expect(p.getByRole('heading', { level: 1, name: film.name })).toBeVisible()

  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/admin/demandes')
  await page.getByRole('radio', { name: /Closes/ }).click()
  await expect(page.getByRole('main').locator('li[data-state="arrived"]').filter({ hasText: film.name })).toBeVisible()
  await fits(page)
  await shot(page, 'admin-390')
})

test('une demande se retire, et la recherche du catalogue y mène', async () => {
  const { page } = relative
  await page.goto('/recherche?q=travers%C3%A9e')
  await page.getByRole('main').getByRole('link', { name: /[Dd]emand/ }).first().click()
  await expect(page).toHaveURL(/\/demandes\?q=/)
  await page.getByRole('button', { name: `Demander « ${works[1].name} »` }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Envoyer la demande' }).click()
  await page.getByRole('button', { name: `Retirer ma demande pour « ${works[1].name} (${works[1].year}) »` }).click()
  await said(page, 'est retirée')
  await expect(page.getByRole('region', { name: 'Mes demandes' }).getByRole('listitem').filter({ hasText: '1987' })).toHaveCount(0)
  // Withdrawn, it can be asked for again.
  await expect(page.getByRole('button', { name: `Demander « ${works[1].name} »` })).toBeVisible()
})
