import { copyFileSync, mkdirSync, readFileSync, utimesSync } from 'node:fs'
import { join } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { Browser, Page } from '@playwright/test'
import { BASE_URL, STATE, STATE_DIR } from './env.ts'
import { FakeTv, invite, signIn, signInBrowser } from './tv.ts'
import type { Person } from './tv.ts'

/*
 * « Lire sur… » and the TV's remote, from the browser, on a real server with
 * a TV of the tests' own (tv.ts): what is sent, and what each refusal,
 * silence or disappearance shows.
 */

const ids = () => JSON.parse(readFileSync(join(STATE_DIR, 'items.json'), 'utf8')) as Record<string, string>
const titles = () => Object.fromEntries(Object.entries(ids()).map(([title, id]) => [id, title]))
const film = () => ids()['Essai Direct']
const shots = process.env.E2E_SHOTS
const shot = async (page: Page, name: string) => void (shots && (await page.waitForTimeout(1500), await page.screenshot({ path: join(shots, `${name}.png`) })))

let alex: Person
let tv: FakeTv

test.beforeAll(async () => {
  alex = await invite('Alex')
})
test.beforeEach(async () => {
  tv = await FakeTv.open(alex, 'Salon', titles())
})
test.afterEach(async () => {
  await tv.leave()
})

async function pageOf(browser: Browser, who: Person, options: Parameters<Browser['newContext']>[0] = {}) {
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] }, ...options })
  await signInBrowser(context, who)
  return context.newPage()
}
const bar = (page: Page) => page.getByRole('region', { name: /Télécommande de Salon|Salon remote/ })
const picker = (page: Page) => page.getByRole('dialog', { name: /Lire sur…|Play on…/ })
const last = (type: string) => tv.heard.filter((c) => c.type === type).at(-1)

test('depuis la fiche : la TV ouvre le film, la barre le pilote et revient après un rechargement', async ({ browser }) => {
  const page = await pageOf(browser, alex)
  await page.goto(`/titre/${film()}`)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await expect(picker(page).getByRole('button', { name: /Salon.*Prête/ })).toBeVisible()
  await shot(page, 'choix')
  await expect(picker(page)).toBeVisible()
  tv.opening = 2_000
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(page.getByText('Ouverture sur Salon…')).toBeVisible()
  await shot(page, 'ouverture')
  await expect(bar(page)).toContainText('Essai Direct')
  await expect(picker(page)).toHaveCount(0)
  expect(last('play')).toMatchObject({ item_id: film() })
  // The same account's TV knows where the film was left.
  expect(last('play')?.position_ms).toBeUndefined()
  await shot(page, 'barre')

  await bar(page).getByRole('button', { name: 'Pause' }).click()
  await expect.poll(() => tv.film?.playing).toBe(false)
  await bar(page).getByRole('button', { name: 'Lecture', exact: true }).click()
  await expect.poll(() => tv.film?.playing).toBe(true)
  await bar(page).getByRole('button', { name: 'Avancer de 10 secondes' }).click()
  await expect.poll(() => last('seek')?.delta_ms).toBe(10_000)

  // The keyboard on the film's line: three keys, one jump.
  const before = tv.heard.filter((c) => c.type === 'seek').length
  await bar(page).getByRole('slider', { name: 'Position' }).focus()
  for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowRight')
  await expect.poll(() => last('seek')?.position_ms ?? 0).toBeGreaterThan(38_000)
  expect(tv.heard.filter((c) => c.type === 'seek').length).toBe(before + 1)

  await page.reload()
  await expect(bar(page)).toContainText('Essai Direct')
  await page.goto('/films')
  await expect(bar(page)).toBeVisible()

  // Tracks, subtitles and volume, in the panel.
  await bar(page).getByRole('button', { name: 'Pistes, volume et autres commandes', exact: true }).click()
  const panel = page.getByRole('dialog', { name: 'Télécommande' })
  await panel.getByRole('radio', { name: 'English · 5.1' }).check()
  await expect.poll(() => last('audio')?.track).toBe('a2')
  await panel.getByRole('group', { name: 'Sous-titres' }).getByRole('radio', { name: 'Français' }).check()
  await expect.poll(() => last('subtitles')?.track).toBe('s1')
  await panel.getByRole('slider', { name: 'Volume de la TV' }).fill('65')
  await expect.poll(() => tv.volume).toBe(65)
  await panel.getByRole('button', { name: 'Couper le son' }).click()
  await expect.poll(() => tv.muted).toBe(true)
  await shot(page, 'panneau')
  await page.keyboard.press('Escape')

  await bar(page).getByRole('button', { name: 'Suivant' }).click()
  await expect(bar(page)).toContainText('Épisode suivant')
  await bar(page).getByRole('button', { name: 'Arrêter la lecture sur la TV' }).click()
  await expect(bar(page)).toHaveCount(0)
  expect(tv.film).toBeNull()
  await page.context().close()
})

test('depuis le lecteur : la TV reprend à la même place, le lecteur d’ici se ferme', async ({ browser }) => {
  const page = await pageOf(browser, alex)
  await page.goto(`/lecture/${film()}`)
  await expect.poll(() => page.locator('video').evaluate((v: HTMLVideoElement) => v.currentTime), { timeout: 30_000 }).toBeGreaterThan(3)
  await page.mouse.move(400, 300)
  await page.mouse.move(420, 320)
  tv.mode = 'closed'
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await expect(picker(page)).toBeVisible()
  // The player's shortcuts sleep while the window is open.
  await page.keyboard.press('Escape')
  await expect(picker(page)).toHaveCount(0)
  expect(page.url()).toContain('/lecture/')
  await page.mouse.move(440, 320)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(page.getByText('ProtoFlix n’est pas ouvert sur cette TV')).toBeVisible()
  // Over the film, not behind it: the player is inert then, so a click alone would not tell.
  const level = (sel: string) => page.locator(sel).evaluate((el: Element) => Number(getComputedStyle(el).zIndex))
  expect(await level('body > div:has(> [role=dialog])')).toBeGreaterThan(await level('div[class*=player]:has(video) >> nth=0'))
  expect(await page.locator('video').evaluate((v: HTMLVideoElement) => v.paused)).toBe(true)
  await shot(page, 'lecteur-echec')
  // Given up: it goes on here.
  await page.getByRole('button', { name: 'Continuer ici' }).click()
  await expect.poll(() => page.locator('video').evaluate((v: HTMLVideoElement) => v.paused)).toBe(false)

  tv.mode = 'obey'
  await page.mouse.move(400, 330)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  const at = await page.locator('video').evaluate((v: HTMLVideoElement) => v.currentTime)
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(bar(page)).toBeVisible()
  await expect(page).toHaveURL(new RegExp(`/titre/${film()}`))
  expect(Math.abs((last('play')?.position_ms ?? 0) / 1000 - at)).toBeLessThan(3)
  await page.context().close()
})

test('aucune TV, puis une TV qui arrive et repart', async ({ browser }) => {
  const sam = await invite('Sam')
  await tv.leave()
  const page = await pageOf(browser, sam)
  await page.goto(`/titre/${film()}`)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await expect(page.getByText('Aucune TV joignable')).toBeVisible()
  await shot(page, 'aucune-tv')
  tv = await FakeTv.open(sam, 'Salon', titles())
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(bar(page)).toBeVisible()
  await tv.leave()
  await expect(page.getByText('Salon n’est plus joignable')).toBeVisible()
  await expect(bar(page)).toHaveCount(0)
  tv = await FakeTv.open(alex, 'Salon', titles())
  await page.context().close()
})

test('la TV d’un autre compte : son accord, un refus, puis les deux pilotent', async ({ browser }) => {
  const lea = await invite('Léa')
  const page = await pageOf(browser, lea)
  await page.goto(`/titre/${film()}`)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await expect(picker(page).getByRole('button', { name: /Salon.*Compte de Alex.*demandera son accord/ })).toBeVisible()
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(page.getByText('Salon demande l’accord')).toBeVisible()
  await shot(page, 'accord')
  await expect.poll(() => tv.requests.length).toBe(1)
  await tv.answer(true)
  await expect(bar(page)).toBeVisible()
  // The TV's account keeps the place and the history: none is sent.
  expect(last('play')?.position_ms).toBeUndefined()

  // Alex drives the same TV, found from the rail.
  const other = await pageOf(browser, alex)
  await other.goto('/films')
  await other.getByRole('button', { name: 'Piloter une TV' }).click()
  await other.getByRole('dialog', { name: 'Piloter une TV' }).getByRole('button', { name: /Salon.*Lit Essai Direct/ }).click()
  await expect(bar(other)).toBeVisible()
  await bar(other).getByRole('button', { name: 'Pause' }).click()
  await expect(bar(page).getByRole('button', { name: 'Lecture', exact: true })).toBeVisible()
  await expect(bar(page)).toContainText('Piloté par Alex')
  await expect(bar(other)).not.toContainText('Piloté par')
  await shot(page, 'deux-personnes')

  // A refusal: said, and asking again at once does not ring the TV again.
  const noe = await invite('Noé')
  const third = await pageOf(browser, noe)
  await third.goto(`/titre/${film()}`)
  await third.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(third).getByRole('button', { name: /^Salon/ }).click()
  await expect.poll(() => tv.requests.length).toBe(1)
  await tv.answer(false)
  await expect(third.getByText('Vous pourrez lui redemander dans une heure.')).toBeVisible()
  await third.getByRole('button', { name: 'Choisir une autre TV' }).click()
  await picker(third).getByRole('button', { name: /^Salon/ }).click()
  await expect(third.getByText('Elle a refusé il y a moins d’une heure. Réessayez plus tard.')).toBeVisible()
  for (const p of [page, other, third]) await p.context().close()
})

test('une TV occupée : remplacer se demande', async ({ browser }) => {
  tv.film = { id: ids()['Essai Conversion'], title: 'Essai Conversion', at: 0, since: Date.now(), playing: true, next: false }
  await tv.announce()
  const page = await pageOf(browser, alex)
  await page.goto(`/titre/${film()}`)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(page).getByRole('button', { name: /Salon.*Lit Essai Conversion/ }).click()
  await expect(page.getByText('Salon est occupée')).toBeVisible()
  await shot(page, 'occupee')
  expect(tv.heard).toHaveLength(0)
  await page.getByRole('button', { name: 'Remplacer' }).click()
  await expect(bar(page)).toContainText('Essai Direct')
  await page.context().close()
})

test('silences : la TV ne démarre pas, puis ne réagit plus', async ({ browser }) => {
  test.setTimeout(240_000)
  const page = await pageOf(browser, alex)
  tv.mode = 'asleep'
  await page.goto(`/titre/${film()}`)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(page.getByText('La TV affiche son économiseur d’écran')).toBeVisible()
  tv.mode = 'mute'
  await page.getByRole('button', { name: 'Réessayer' }).click()
  await expect(page.getByText('La lecture n’a pas démarré')).toBeVisible({ timeout: 30_000 })
  tv.mode = 'obey'
  await page.getByRole('button', { name: 'Réessayer' }).click()
  await expect(bar(page)).toBeVisible()

  tv.mode = 'mute'
  await bar(page).getByRole('button', { name: 'Pause' }).click()
  await expect(page.getByRole('status').getByText('La TV ne répond pas')).toBeVisible()
  // What did not happen is not shown as done.
  await expect(bar(page).getByRole('button', { name: 'Pause' })).toBeVisible()
  await expect(bar(page)).toContainText('La TV ne répond pas', { timeout: 30_000 })
  // Unplugged: the server forgets it without a word, and the bar leaves with one.
  await expect(page.getByText('Salon n’est plus joignable')).toBeVisible({ timeout: 110_000 })
  await expect(bar(page)).toHaveCount(0)
  await page.context().close()
})

test('petit écran, en anglais', async ({ browser }) => {
  const kim = await invite('Kim', 'en')
  await tv.leave()
  tv = await FakeTv.open(kim, 'Salon', titles())
  const page = await pageOf(browser, kim, { viewport: { width: 390, height: 844 } })
  await page.goto(`/titre/${film()}`)
  await page.getByRole('button', { name: 'Play on…' }).click()
  await shot(page, 'telephone-choix')
  await picker(page).getByRole('button', { name: /Salon.*Ready/ }).click()
  await expect(bar(page)).toBeVisible()
  await shot(page, 'telephone-barre')
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await bar(page).getByRole('button', { name: /Essai Direct/ }).click()
  const panel = page.getByRole('dialog', { name: 'Remote' })
  await panel.getByRole('button', { name: 'Back 10 seconds' }).click()
  await expect.poll(() => last('seek')?.delta_ms).toBe(-10_000)
  await shot(page, 'telephone-panneau')
  await panel.getByRole('button', { name: 'Close the remote' }).click()
  await expect(bar(page)).toHaveCount(0)
  expect(tv.film).not.toBeNull()
  await page.context().close()
})

test('une série : l’épisode à voir, et la série pour la suite', async ({ browser }) => {
  test.setTimeout(240_000)
  const root = join(STATE_DIR, 'series')
  const dir = join(root, 'Essai Série (2022)', 'Saison 01')
  mkdirSync(dir, { recursive: true })
  const source = join(import.meta.dirname, '.media', 'Essai Réassemblage (2020)', 'Essai Réassemblage (2020).mkv')
  const old = new Date(Date.now() - 3_600_000)
  for (const n of [1, 2]) {
    const file = join(dir, `Essai Série - S01E0${n}.mkv`)
    copyFileSync(source, file)
    utimesSync(file, old, old)
  }
  const admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  const csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const lib = await admin.post('/api/v1/libraries', { headers: { 'X-CSRF-Token': csrf }, data: { name: 'Séries d’essai', kind: 'series', paths: [root] } })
  expect(lib.status(), await lib.text()).toBe(201)
  let series = ''
  await expect
    .poll(async () => (series = ((await (await admin.get('/api/v1/items?kind=series&limit=5')).json()) as { items: { id: string }[] }).items[0]?.id ?? ''), { timeout: 150_000 })
    .not.toBe('')
  const page = await pageOf(browser, alex)
  await page.goto(`/titre/${series}`)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(bar(page)).toBeVisible()
  expect(last('play')?.item_id).not.toBe(series)
  expect(last('play')).toMatchObject({ parent_id: series })
  await page.context().close()

  // Another account's TV: the episode is the one that account is at, not the sender's.
  const first = last('play')!.item_id!
  const lea = await invite('Léa')
  const guest = await pageOf(browser, lea)
  await guest.goto(`/lecture/${series}`)
  const video = guest.locator('video')
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime), { timeout: 30_000 }).toBeGreaterThan(1)
  await video.evaluate((v: HTMLVideoElement) => void (v.currentTime = v.duration * 0.95))
  const going = async () => ((await (await guest.request.get('/api/v1/me/history?limit=5')).json()) as { items: unknown[] }).items.length
  await expect.poll(going, { timeout: 40_000 }).toBeGreaterThan(0)
  await guest.goto(`/titre/${series}`)
  await expect(guest.getByRole('link', { name: /S1 .*2/ }).or(guest.getByRole('button', { name: /S1 .*2/ })).first()).toBeVisible()
  await guest.getByRole('button', { name: 'Lire sur…' }).click()
  await expect(picker(guest)).toContainText('Ép. 2')
  await picker(guest).getByRole('button', { name: /^Salon/ }).click()
  await expect.poll(() => tv.requests.length).toBe(1)
  const before = tv.heard.length
  await tv.answer(true)
  await expect.poll(() => tv.heard.length).toBeGreaterThan(before)
  expect(last('play')?.item_id).toBe(first)
  await expect(bar(guest)).toBeVisible()
  await guest.getByRole('button', { name: 'Lire sur…' }).click()
  await expect(picker(guest).getByRole('button', { name: /Salon.*Sur le profil de Alex/ })).toBeVisible()
  await shot(guest, 'serie-autre-compte')
  await guest.context().close()
  const { id } = (await lib.json()) as { id: string }
  await admin.delete(`/api/v1/libraries/${id}`, { headers: { 'X-CSRF-Token': csrf } })
  await admin.dispose()
})

test('musique ici, film là-bas : les deux barres tiennent ensemble', async ({ browser }) => {
  const page = await pageOf(browser, alex)
  await page.goto(`/titre/${film()}`)
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(bar(page)).toBeVisible()
  await page.goto('/musique')
  await page.getByRole('link', { name: /Matin clair/ }).first().click()
  await page.getByRole('button', { name: 'Écouter', exact: true }).first().click()
  const music = page.getByRole('region', { name: 'Lecteur audio' })
  await expect(music).toBeVisible()
  await shot(page, 'deux-barres')
  const a = (await bar(page).boundingBox())!
  const b = (await music.boundingBox())!
  expect(a.y + a.height).toBeLessThanOrEqual(b.y)
  await page.context().close()
})

test('TV récente : reçu ou non, avec mon profil, éteinte', async ({ browser }) => {
  tv.recent = true
  tv.sleeping = true
  await tv.announce()
  const page = await pageOf(browser, alex)
  await page.goto(`/titre/${film()}`)
  // Its screen is off: said before anything is sent, then ready again by itself.
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await expect(picker(page).getByRole('button', { name: /Salon.*En veille/ })).toBeVisible()
  await shot(page, 'en-veille')
  tv.sleeping = false
  await tv.announce()
  await expect(picker(page).getByRole('button', { name: /Salon.*Prête/ })).toBeVisible()
  await page.keyboard.press('Escape')
  tv.opening = 2_500
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(page.getByText('Reçu, la lecture démarre…')).toBeVisible()
  await expect(bar(page)).toBeVisible()
  // Three quick presses, one TV: none is taken for lost.
  for (const name of ['Pause', 'Lecture', 'Pause']) await bar(page).getByRole('button', { name, exact: true }).click()
  await expect.poll(() => tv.film?.playing).toBe(false)
  await page.waitForTimeout(5_500)
  await expect(page.getByText('La TV ne répond pas')).toHaveCount(0)
  await bar(page).getByRole('button', { name: 'Arrêter la lecture sur la TV' }).click()
  await expect(bar(page)).toHaveCount(0)

  // Frozen: said within seconds.
  tv.mode = 'mute'
  await page.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(page).getByRole('button', { name: /^Salon/ }).click()
  await expect(picker(page).getByText('La TV ne répond pas')).toBeVisible({ timeout: 8_000 })
  await page.context().close()
  tv.mode = 'obey'

  // What only the new server knows.
  const server = await request.newContext({ baseURL: BASE_URL, storageState: { cookies: [], origins: [] } })
  const zoe = await invite('Zoé')
  await signIn(server, zoe, 'Chrome')
  const guest = await pageOf(browser, zoe)
  await guest.goto(`/titre/${film()}`)
  await guest.getByRole('button', { name: 'Lire sur…' }).click()
  await picker(guest).getByRole('button', { name: /^Salon/ }).click()
  await expect.poll(() => tv.requests.length).toBe(1)
  await tv.answer(true)
  await expect(bar(guest)).toBeVisible()
  const [seen] = (await (await server.get('/api/v1/remote/devices')).json()) as { as_me?: boolean }[]
  await server.dispose()
  await guest.getByRole('button', { name: 'Lire sur…' }).click()
  const mine = picker(guest).getByRole('button', { name: /Avec mon profil sur Salon/ })
  if (!seen.as_me) {
    await expect(picker(guest).getByRole('button', { name: /^Salon/ })).toBeVisible()
    await expect(mine).toHaveCount(0)
    test.info().annotations.push({ type: 'server', description: 'older server: own profile and TVs that are off not offered' })
    return guest.context().close()
  }
  await shot(guest, 'avec-mon-profil')
  await mine.click()
  await expect.poll(() => last('play')?.pass ?? '').not.toBe('')
  await expect(bar(guest)).toBeVisible()
  await tv.leave()
  await expect(guest.getByText('Salon n’est plus joignable')).toBeVisible()
  await guest.getByRole('button', { name: 'Lire sur…' }).click()
  await expect(picker(guest).getByRole('button', { name: /Salon.*Éteinte ou déconnectée/ })).toBeDisabled()
  await shot(guest, 'eteinte')
  tv = await FakeTv.open(alex, 'Salon', titles())
  await guest.context().close()
})
