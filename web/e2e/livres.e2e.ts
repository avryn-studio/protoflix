import { rmSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { expect, test } from '@playwright/test'
import type { FrameLocator, Page } from '@playwright/test'
import { makeBooks } from './books.ts'

/*
 * Books on a real server (ADR 0073): a library made in the console, an EPUB and a PDF
 * read in the ProtoFlix reader, the settings, and the same place found again. The first
 * chapter of the EPUB is hostile: nothing of it may run, load or call.
 */

test.describe.configure({ mode: 'serial' })

// One per server: two runs side by side do not wipe each other's books.
const dir = resolve(import.meta.dirname, `.books-${process.env.E2E_API_PORT ?? ''}`)
/** Pictures of each step, when a folder is given: looked at by eye. */
const shots = process.env.E2E_SHOTS
const shot = async (page: Page, name: string) => {
  if (shots) await page.screenshot({ path: join(shots, `${name}.png`) })
}
const text = (page: Page): FrameLocator => page.frameLocator('iframe[title^="Texte de"]')

test.beforeAll(() => {
  rmSync(dir, { recursive: true, force: true })
  makeBooks(dir)
})

async function openBook(page: Page, title: string) {
  await page.goto('/livres')
  await page.getByRole('link', { name: new RegExp(`^${title}`) }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: title })).toBeVisible()
}

test('une bibliothèque « Livres » : ajoutée dans la console, ses livres rangés à part', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('link', { name: 'Accueil' }).first()).toBeVisible()
  await expect(page.getByRole('link', { name: 'Livres', exact: true })).toHaveCount(0)

  await page.goto('/admin/bibliotheques')
  await page.getByRole('button', { name: 'Ajouter une bibliothèque' }).first().click()
  const wizard = page.getByRole('dialog', { name: 'Nouvelle bibliothèque' })
  await wizard.getByRole('radio', { name: /Livres/ }).click()
  const typed = wizard.getByRole('textbox', { name: 'Chemin du dossier' })
  if (!(await typed.isVisible().catch(() => false))) await wizard.getByRole('button', { name: /Saisir/ }).first().click()
  await typed.fill(dir)
  await typed.press('Enter')
  await wizard.getByRole('button', { name: 'Choisir ce dossier' }).click()
  await wizard.getByRole('button', { name: 'Créer la bibliothèque' }).click()
  await expect(wizard).toBeHidden()

  await expect
    .poll(async () => ((await (await page.request.get('/api/v1/books')).json()) as { total: number }).total, { timeout: 60_000, intervals: [1000] })
    .toBe(4)
  await page.goto('/')
  await page.getByRole('link', { name: 'Livres', exact: true }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: 'Livres' })).toBeVisible()
  for (const title of ['Le Phare à l’envers', 'La Gardienne', 'Carnet de bord', 'Livre verrouillé']) await expect(page.getByRole('link', { name: new RegExp(`^${title}`) }).first()).toBeVisible()
  await shot(page, 'livres')

  await page.getByRole('radio', { name: 'Séries' }).click()
  await page.getByRole('link', { name: /^Les Gardiens/ }).click()
  await expect(page.getByRole('link', { name: /n° 1/ })).toBeVisible()
  await expect(page.getByRole('link', { name: /^Carnet de bord/ })).toHaveCount(0)
})

test('un livre verrouillé est annoncé, sans bouton de lecture', async ({ page }) => {
  await openBook(page, 'Livre verrouillé')
  await expect(page.getByText('Ce livre est verrouillé par son vendeur')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Lire', exact: true })).toHaveCount(0)
  await shot(page, 'verrouille')
})

test('un EPUB : rien du livre ne s’exécute ni ne sort, les réglages changent la page', async ({ page }) => {
  const outside: string[] = []
  const errors: string[] = []
  page.on('request', (r) => {
    if (!r.url().startsWith('blob:') && new URL(r.url()).hostname !== 'localhost') outside.push(r.url())
  })
  page.on('pageerror', (e) => errors.push(e.message))
  await openBook(page, 'Le Phare à l’envers')
  await shot(page, 'fiche')
  await page.getByRole('link', { name: 'Lire', exact: true }).click()
  await expect(text(page).getByRole('heading', { name: 'Le registre' })).toBeVisible()
  await page.waitForTimeout(600)
  await shot(page, 'lecteur')

  // Nothing of the book runs, nothing leaves, and the frame has no origin to read the session with.
  const frame = page.frames().find((f) => f.url().includes('/books/frames/epub'))!
  expect(await frame.evaluate(() => ({ origin: self.origin, scripts: document.querySelectorAll('#pf script, #pf iframe, #pf [onerror], #pf [onload]').length, text: document.body.innerText.includes('piege') }))).toEqual({ origin: 'null', scripts: 0, text: false })
  expect(await frame.evaluate(() => fetch('/api/v1/me').then(() => 'answered', () => 'closed'))).toBe('closed')
  expect(await frame.evaluate(() => { try { return document.cookie } catch { return 'closed' } })).toBe('closed')
  expect(await frame.evaluate(() => { try { return parent.document.title } catch { return 'closed' } })).toBe('closed')
  expect(outside).toEqual([])
  await expect(page).toHaveTitle(/Le Phare à l’envers/)

  // Larger letters, paper, one column: the page follows at once.
  const size = () => frame.evaluate(() => Number.parseFloat(getComputedStyle(document.querySelector('#pf p')!).fontSize))
  const before = await size()
  await page.getByRole('button', { name: 'Affichage' }).click()
  const panel = page.getByRole('complementary', { name: 'Affichage' })
  await panel.getByRole('button', { name: 'Texte plus grand' }).click()
  await panel.getByRole('button', { name: 'Texte plus grand' }).click()
  await expect.poll(size).toBeGreaterThan(before * 1.15)
  await panel.getByRole('radio', { name: 'Sépia' }).click()
  await expect.poll(() => frame.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe('rgb(242, 230, 207)')
  await page.waitForTimeout(400)
  await shot(page, 'reglages')
  await page.keyboard.press('Escape')
  await expect(panel).toBeHidden()
  expect(errors).toEqual([])
})

test('l’EPUB reprend au même endroit, cherche, et garde un marque-page', async ({ page }) => {
  await openBook(page, 'Le Phare à l’envers')
  await page.getByRole('link', { name: /^(Lire|Reprendre)$/ }).click()
  await expect(text(page).getByRole('heading', { name: 'Le registre' })).toBeVisible()
  // The contents, then two pages on with the keyboard.
  await page.getByRole('button', { name: 'Sommaire' }).click()
  await shot(page, 'sommaire')
  await page.getByRole('complementary', { name: 'Sommaire' }).getByRole('button', { name: 'Cent marches' }).click()
  await expect(text(page).getByRole('heading', { name: 'Cent marches' })).toBeVisible()
  await page.waitForTimeout(300)
  if (await page.getByRole('complementary', { name: 'Sommaire' }).isVisible()) await page.getByRole('button', { name: 'Sommaire' }).click()
  await page.locator('iframe').focus()
  await page.keyboard.press('ArrowRight')
  await page.waitForTimeout(500)
  await page.keyboard.press('ArrowRight')
  await page.waitForTimeout(500)
  await page.keyboard.press('m')
  await expect(page.getByText('Marque-page posé.')).toBeVisible()

  const place = async () => {
    const list = (await (await page.request.get('/api/v1/books/reading')).json()) as { items: { title: string; progress: { place: number; offset: number; finished: boolean } }[] }
    return list.items.find((b) => b.title.startsWith('Le Phare'))?.progress
  }
  await expect.poll(async () => (await place())?.place).toBe(1)
  await expect.poll(async () => (await place())?.offset ?? 0).toBeGreaterThan(200)
  await page.waitForTimeout(1500)
  const left = (await place())!
  await page.getByRole('button', { name: 'Quitter la lecture' }).click({ force: true })
  await expect(page.getByRole('link', { name: 'Reprendre' })).toBeVisible()
  await shot(page, 'fiche-reprise')

  // Another device of the same account: the same words at the top of the page.
  await page.goto('/livres')
  const resume = page.getByRole('link', { name: /^Reprendre : Le Phare/ })
  await expect(resume).toBeVisible()
  await page.waitForTimeout(700)
  await shot(page, 'livres-reprise')
  await resume.click()
  await expect(page.getByRole('main', { name: 'Lecteur' })).toBeVisible()
  await page.waitForTimeout(1800)
  expect(await place()).toMatchObject({ place: left.place, offset: left.offset })
  await expect(page.getByRole('button', { name: 'Retirer le marque-page' })).toBeVisible()

  await page.keyboard.press('/')
  await page.getByRole('searchbox', { name: 'Mot ou phrase' }).fill('scintillement')
  await expect(page.getByText('1 passage', { exact: true })).toBeVisible()
  await shot(page, 'recherche')
  await page.getByRole('complementary').getByRole('button', { name: /scintillement/ }).click()
  await expect(text(page).getByText('Le mot introuvable était scintillement.')).toBeInViewport()
  await shot(page, 'passage')
  // Seeing the last page through a search is not having read the book.
  await page.waitForTimeout(1800)
  expect(await place()).toMatchObject({ place: 2, finished: false })
})

test('une lecture : chapitres enchaînés, mots surlignés, note du livre sans quitter la page', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  await openBook(page, 'La Gardienne')
  await page.getByRole('link', { name: /^(Lire|Reprendre)$/ }).click()
  await expect(text(page).getByRole('heading', { name: 'Un' })).toBeVisible()
  await expect(page.getByText(/chapitre · \d+ min$/)).toBeVisible()
  const frame = page.frames().find((f) => f.url().includes('/books/frames/epub'))!
  const choose = (words: string) =>
    frame.evaluate((w) => {
      const walk = document.createTreeWalker(document.querySelector('#pf')!, NodeFilter.SHOW_TEXT)
      while (walk.nextNode()) {
        const n = walk.currentNode as Text
        const at = n.data.indexOf(w)
        if (at < 0) continue
        getSelection()!.setBaseAndExtent(n, at, n, at + w.length)
        return
      }
      throw new Error(`absent : ${w}`)
    }, words)

  // Words chosen, a colour, then a note: kept on the server, painted without touching the text.
  await choose('une barque rentrait')
  const bar = page.getByRole('group', { name: 'Mots sélectionnés' })
  await expect(bar).toBeVisible()
  await page.waitForTimeout(400)
  await shot(page, 'selection')
  await bar.getByRole('button', { name: 'Écrire une note' }).click()
  const card = page.getByRole('group', { name: 'Note sur ce passage' })
  await card.getByRole('textbox').fill('Belle image.')
  await card.getByRole('button', { name: 'Surligner : Bleu' }).click()
  await page.waitForTimeout(300)
  await shot(page, 'note')
  await card.getByRole('button', { name: 'Fermer' }).click()
  await expect(card).toBeHidden()
  const id = page.url().match(/bok_[^/?]+/)![0]
  const notes = async () => ((await (await page.request.get(`/api/v1/books/${id}/notes`)).json()) as { items: { quote: string; note: string; color: string }[] }).items
  await expect.poll(notes).toMatchObject([{ quote: 'une barque rentrait', note: 'Belle image.', color: 'blue' }])
  expect(await frame.evaluate(() => (CSS as unknown as { highlights: Map<string, Set<unknown>> }).highlights.get('pf-blue')!.size)).toBe(1)

  // The next chapter comes by turning the pages; nothing of the last one stays.
  for (let i = 0; i < 6 && !(await text(page).getByRole('heading', { name: 'Deux' }).isVisible()); i++) {
    await page.keyboard.press('ArrowRight')
    await page.waitForTimeout(500)
  }
  await expect(text(page).getByRole('heading', { name: 'Deux' })).toBeVisible()
  await expect(text(page).locator('.pf-ghost')).toHaveCount(0)

  // The note of the book over its page, not instead of it.
  await text(page).getByRole('link', { name: '1' }).click()
  await expect(page.getByRole('group', { name: 'Note du livre' })).toContainText('Une lampe à huile, réglée chaque soir.')
  await page.waitForTimeout(400)
  await shot(page, 'note-du-livre')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('group', { name: 'Note du livre' })).toBeHidden()

  await text(page).getByRole('img', { name: 'Le phare au soir' }).click()
  await expect(page.getByRole('dialog', { name: 'Le phare au soir' })).toBeVisible()
  await page.waitForTimeout(500)
  await shot(page, 'image')
  await page.keyboard.press('Escape')

  // All of it found again from the contents, and back in the first chapter.
  await page.keyboard.press('n')
  const panel = page.getByRole('complementary', { name: 'Sommaire' })
  await page.waitForTimeout(500)
  await shot(page, 'notes')
  await panel.getByRole('button', { name: /une barque rentrait/ }).click()
  await expect(text(page).getByRole('heading', { name: 'Un' })).toBeAttached()
  await panel.getByRole('button', { name: 'Retirer le surlignage' }).click()
  await expect.poll(notes).toEqual([])
  await page.getByRole('button', { name: 'Annuler' }).click()
  await expect.poll(notes).toMatchObject([{ note: 'Belle image.', color: 'blue' }])
  await page.keyboard.press('Escape')

  // Night paper, dimmed and warmed.
  await page.getByRole('button', { name: 'Affichage' }).click()
  await page.getByRole('radio', { name: 'Nuit' }).click()
  await page.getByRole('slider', { name: 'Lumière chaude' }).fill('0.6')
  await page.waitForTimeout(500)
  await shot(page, 'nuit')
  await expect.poll(() => frame.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe('rgb(0, 0, 0)')
  await page.getByRole('main', { name: 'Lecteur' }).press('Home')
  await page.waitForTimeout(1600)
  expect(errors).toEqual([])
})

test('au doigt, sur un téléphone : la page suit, le chapitre d’après aussi', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await openBook(page, 'La Gardienne')
  await page.getByRole('link', { name: /^(Lire|Reprendre)$/ }).click()
  await expect(text(page).getByRole('heading', { name: 'Un' })).toBeVisible()
  await page.waitForTimeout(600)
  const touch = await page.context().newCDPSession(page)
  const swipe = async (picture?: string) => {
    await touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: 330, y: 420 }] })
    for (let x = 310; x >= 130; x -= 20) {
      await touch.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y: 420 }] })
      await page.waitForTimeout(16)
    }
    await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
    if (picture) {
      await page.waitForTimeout(90)
      await shot(page, picture)
    }
    await page.waitForTimeout(500)
  }
  await swipe()
  await shot(page, 'telephone-page')
  for (let i = 0; i < 8 && !(await text(page).getByRole('heading', { name: 'Deux' }).isVisible()); i++) await swipe(`telephone-glisse-${i}`)
  await expect(text(page).getByRole('heading', { name: 'Deux' })).toBeInViewport()
  await expect(text(page).locator('.pf-ghost')).toHaveCount(0)
  await text(page).getByRole('link', { name: '1' }).click()
  await page.waitForTimeout(500)
  await shot(page, 'telephone-note')
  await page.getByRole('group', { name: 'Note du livre' }).getByRole('button', { name: 'Fermer' }).click()
  await page.getByRole('main', { name: 'Lecteur' }).press('Home')
  await expect(text(page).getByRole('heading', { name: 'Un' })).toBeInViewport()
  await page.waitForTimeout(1600)
})

test('à sa façon : règle, aperçu du curseur, luminosité au doigt, défilement tout seul, temps lu', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  await page.setViewportSize({ width: 390, height: 844 })
  await openBook(page, 'La Gardienne')
  await page.getByRole('link', { name: /^(Lire|Reprendre)$/ }).click()
  await expect(text(page).getByRole('heading', { name: 'Un' })).toBeVisible()
  // The first notice holds its words, and leaves the foot free.
  const notice = page.getByRole('status').locator('div', { hasText: 'Touchez un bord' })
  await expect(notice).toBeVisible()
  await page.waitForTimeout(500)
  const held = await notice.evaluate((e) => {
    const box = e.getBoundingClientRect()
    const words = e.querySelector('span')!.getBoundingClientRect()
    return { over: Math.max(box.left - words.left, words.right - box.right, box.top - words.top, words.bottom - box.bottom), width: box.width, foot: innerHeight - box.bottom }
  })
  expect(held.over).toBeLessThan(-4)
  expect(held.width).toBeGreaterThan(300)
  expect(held.foot).toBeGreaterThan(66)
  await shot(page, 'annonce')

  const frame = page.frames().find((f) => f.url().includes('/books/frames/epub'))!
  const touch = await page.context().newCDPSession(page)
  const drag = async (x: number, from: number, to: number, picture?: string) => {
    await touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y: from }] })
    for (let i = 1; i <= 10; i++) {
      await touch.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y: from + ((to - from) * i) / 10 }] })
      await page.waitForTimeout(16)
    }
    if (picture) await shot(page, picture)
    await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  }
  // A finger down the left edge dims the page, and turns nothing.
  const bright = () => page.evaluate(() => (JSON.parse(localStorage.getItem('protoflix.books.look') ?? '{}') as { bright?: number }).bright ?? 1)
  await drag(22, 300, 620, 'luminosite')
  await expect.poll(bright).toBeLessThan(0.75)
  await drag(22, 620, 200)
  await expect.poll(bright).toBe(1)

  // The slider shows what stands there; the book moves only once it is let go.
  const at = () => frame.evaluate(() => document.querySelector('#pf h1, #pf h2')?.textContent)
  const slider = (await page.getByRole('slider', { name: 'Avancement dans le livre' }).boundingBox())!
  await page.mouse.move(slider.x + 9, slider.y + slider.height / 2)
  await page.mouse.down()
  await page.mouse.move(slider.x + slider.width * 0.4, slider.y + slider.height / 2, { steps: 6 })
  await page.waitForTimeout(700)
  await expect(page.locator('q').first()).not.toBeEmpty()
  await shot(page, 'apercu')
  await page.mouse.move(slider.x + slider.width - 14, slider.y + slider.height / 2, { steps: 6 })
  await page.waitForTimeout(700)
  expect(await at()).toBe('Un')
  await page.mouse.up()
  await expect.poll(at).toBe('Deux')
  await page.getByRole('button', { name: 'Revenir où j’étais' }).click()
  await expect(text(page).getByRole('heading', { name: 'Un' })).toBeInViewport()

  // Three real lines in the light; a tap on the edge moves the light, then the page.
  await page.getByRole('button', { name: 'Affichage' }).click()
  const panel = page.getByRole('complementary', { name: 'Affichage' })
  await panel.getByRole('switch', { name: /Règle de lecture/ }).click()
  await page.keyboard.press('Escape')
  await expect(panel).toBeHidden()
  const light = () => frame.evaluate(() => {
    const b = document.getElementById('pf-ruler')!.getBoundingClientRect()
    return { top: Math.round(b.top), tall: Math.round(b.height) }
  })
  await page.waitForTimeout(400)
  const first = await light()
  for (let i = 0; i < 2; i++) {
    await page.keyboard.press('ArrowDown')
    await page.waitForTimeout(350)
  }
  const later = await light()
  expect(later.top).toBeGreaterThan(first.top + 60)
  expect(later.tall).toBeGreaterThan(60)
  expect(later.tall).toBeLessThan(110)
  await shot(page, 'regle')
  await page.keyboard.press('ArrowUp')
  await page.waitForTimeout(350)
  expect((await light()).top).toBeLessThan(later.top)

  // The text runs by itself, waits when asked, and stops.
  await page.keyboard.press('a')
  const bar = page.getByRole('region', { name: 'Défilement automatique' })
  await expect(bar).toBeVisible()
  await page.waitForTimeout(800)
  const down = () => frame.evaluate(() => scrollY)
  for (let i = 0; i < 9; i++) await bar.getByRole('button', { name: 'Plus vite' }).click()
  const start = await down()
  await expect.poll(down, { timeout: 8000 }).toBeGreaterThan(start + 20)
  await shot(page, 'defile-seul')
  await bar.getByRole('button', { name: 'Suspendre le défilement' }).click()
  await page.waitForTimeout(250)
  const paused = await down()
  await page.waitForTimeout(700)
  expect(await down()).toBe(paused)
  await bar.getByRole('button', { name: 'Arrêter le défilement' }).click()
  await expect(bar).toBeHidden()

  // Scrolling on at the end of a chapter brings the next one.
  await frame.evaluate(() => scrollTo(0, document.documentElement.scrollHeight))
  await page.waitForTimeout(300)
  await drag(200, 600, 300)
  await expect(text(page).getByRole('heading', { name: 'Deux' })).toBeInViewport()

  // As it was; then the time spent shows among the books, with a goal.
  await page.getByRole('button', { name: 'Affichage' }).click()
  await panel.getByRole('switch', { name: /Règle de lecture/ }).click()
  await panel.getByRole('radio', { name: 'Pages' }).click()
  await page.keyboard.press('Escape')
  await page.getByRole('main', { name: 'Lecteur' }).press('Home')
  await page.waitForTimeout(1600)
  await page.getByRole('button', { name: 'Quitter la lecture' }).click({ force: true })
  await expect.poll(async () => ((await (await page.request.get('/api/v1/books/time')).json()) as { days: { seconds: number }[] }).days[0]?.seconds ?? 0).toBeGreaterThan(5)
  // A week of reading, to look at.
  const id = page.url().match(/bok_[^/?]+/)![0]
  await page.evaluate(async (book) => {
    const token = document.cookie.match(/csrf[^=]*=([^;]+)/i)?.[1] ?? ''
    const day = new Date()
    const pad = (n: number) => String(n).padStart(2, '0')
    for (const [ago, seconds] of [[0, 840], [1, 1500]]) {
      const d = new Date(day.getFullYear(), day.getMonth(), day.getDate() - ago, 12)
      await fetch(`/api/v1/books/${book}/time`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': decodeURIComponent(token) }, body: JSON.stringify({ day: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`, seconds }) })
    }
  }, id)
  await page.goto('/livres')
  const habit = page.getByRole('region', { name: 'Votre lecture' })
  await expect(habit).toBeVisible()
  await habit.getByRole('combobox', { name: 'Objectif de lecture' }).selectOption('20')
  await expect(habit.getByText('aujourd’hui, sur 20 min')).toBeVisible()
  await expect(habit.getByText('2 jours de suite')).toHaveCount(0)
  await page.waitForTimeout(1200)
  await shot(page, 'habitude-390')
  await habit.getByRole('combobox', { name: 'Objectif de lecture' }).selectOption('10')
  await expect(habit.getByText('2 jours de suite')).toBeVisible()
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.waitForTimeout(700)
  await shot(page, 'habitude')
  expect(errors).toEqual([])
})

test('à voix haute : la phrase dite se voit, la page et le chapitre suivent', async ({ page }) => {
  // A voice that says nothing: each sentence takes a moment.
  await page.addInitScript(() => {
    const said: string[] = []
    let now: ReturnType<typeof setTimeout>
    const voice = { name: 'Essai', lang: 'fr-FR', localService: true, default: true, voiceURI: 'essai' }
    Object.assign(window, { said, SpeechSynthesisUtterance: class { text: string; constructor(text: string) { this.text = text } } })
    Object.defineProperty(window, 'speechSynthesis', {
      value: {
        getVoices: () => [voice],
        addEventListener() {},
        removeEventListener() {},
        cancel: () => clearTimeout(now),
        speak(u: { text: string; onend: () => void }) {
          said.push(u.text)
          now = setTimeout(() => u.onend(), 70)
        },
      },
    })
  })
  await openBook(page, 'La Gardienne')
  await page.getByRole('link', { name: /^(Lire|Reprendre)$/ }).click()
  await expect(text(page).getByRole('heading', { name: 'Un' })).toBeVisible()
  await page.getByRole('button', { name: 'Écouter' }).click()
  const bar = page.getByRole('region', { name: 'Lecture à voix haute' })
  await expect(bar).toBeVisible()
  await page.waitForTimeout(500)
  await bar.getByRole('button', { name: 'Mettre en pause' }).click()
  const said = () => page.evaluate(() => (window as unknown as { said: string[] }).said)
  const first = await said()
  expect(first[0]).toBe('Un')
  await page.waitForTimeout(400)
  expect((await said()).length).toBe(first.length)
  await shot(page, 'ecoute')
  await bar.getByRole('button', { name: 'Reprendre l’écoute' }).click()
  await expect(text(page).getByRole('heading', { name: 'Deux' })).toBeInViewport()
  // To the end of the book, where it stops by itself; the call to the note is not read.
  await expect(bar).toBeHidden()
  const all = await said()
  expect(all).toContain('La lampe brûlait encore.')
  expect(all.at(-1)).toBe('Une lampe à huile, réglée chaque soir.')
  await page.getByRole('main', { name: 'Lecteur' }).press('Home')
  await page.waitForTimeout(1600)
})

for (const size of [{ width: 390, height: 844 }, { width: 1280, height: 800 }]) {
  test(`livres en ${size.width} px : rien ne déborde, tout se lit au doigt et au clavier`, async ({ page }) => {
    await page.setViewportSize(size)
    const fits = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
    await page.goto('/livres')
    await expect(page.getByRole('link', { name: /^La Gardienne/ }).first()).toBeVisible()
    await page.waitForTimeout(700)
    await fits()
    await shot(page, `livres-${size.width}`)
    await page.getByRole('link', { name: /^La Gardienne/ }).first().click()
    await expect(page.getByRole('heading', { level: 1, name: 'La Gardienne' })).toBeVisible()
    await page.waitForTimeout(900)
    await fits()
    await shot(page, `fiche-${size.width}`)
    await page.getByRole('button', { name: 'Corriger la fiche' }).click()
    await expect(page.getByRole('dialog')).toBeVisible()
    await page.waitForTimeout(500)
    await shot(page, `correction-${size.width}`)
    await page.getByRole('dialog').getByRole('textbox', { name: 'Éditeur' }).fill('Presses d’Essai')
    await page.getByRole('dialog').getByRole('button', { name: 'Enregistrer' }).click()
    await expect(page.getByText('Presses d’Essai')).toBeVisible()

    await page.getByRole('link', { name: /^(Lire|Reprendre|Relire)$/ }).click()
    await expect(text(page).getByRole('heading', { name: 'Un' })).toBeVisible()
    await page.waitForTimeout(500)
    await shot(page, `lecteur-${size.width}`)
    await page.getByRole('button', { name: 'Affichage' }).click()
    await page.waitForTimeout(500)
    await fits()
    await shot(page, `reglages-${size.width}`)
    await page.getByRole('radio', { name: 'Clair' }).click()
    await page.getByRole('radio', { name: 'Défilement' }).click()
    await page.keyboard.press('Escape')
    await page.waitForTimeout(500)
    await shot(page, `defilement-${size.width}`)
    // A line of text keeps its length: neither the whole screen nor a ribbon.
    const line = await text(page).locator('p').first().evaluate((p) => p.getBoundingClientRect().width)
    expect(line).toBeGreaterThan(Math.min(size.width * 0.75, 540))
    expect(line).toBeLessThan(720)
    // To the end of the book, by the keys alone.
    await page.getByRole('main', { name: 'Lecteur' }).press('End')
    for (let i = 0; i < 4 && !(await page.getByRole('dialog', { name: 'Fin' }).isVisible()); i++) {
      await page.keyboard.press('PageDown')
      await page.waitForTimeout(500)
    }
    await expect(page.getByRole('dialog', { name: 'Fin' })).toBeVisible()
    await shot(page, `fin-${size.width}`)
    await page.getByRole('link', { name: 'Retour à la fiche' }).click()
    await expect(page.getByRole('link', { name: 'Relire' })).toBeVisible()
  })
}

test('plus loin sur un autre appareil : proposé sans bouger, puis rejoint', async ({ page }) => {
  await openBook(page, 'Le Phare à l’envers')
  const id = page.url().match(/bok_[^/?]+/)![0]
  const csrf = (await page.context().cookies()).find((c) => c.name.endsWith('protoflix_csrf'))!.value
  const headers = { 'X-CSRF-Token': csrf, Origin: new URL(page.url()).origin }
  const book = async () => (await (await page.request.get(`/api/v1/books/${id}`)).json()) as { files: { id: string; format: string }[]; progress?: { place: number; updated_at: string } }
  const file = (await book()).files.find((f) => f.format === 'epub')!.id
  const elsewhere = (place: number, offset: number, percent: number) =>
    page.request.put(`/api/v1/books/${id}/progress`, { headers, data: { file_id: file, place, offset, percent, finished: false } })

  // Begun here, then the television goes to the third chapter while this page is open.
  expect((await elsewhere(0, 0, 0)).ok()).toBe(true)
  await page.reload()
  await page.getByRole('link', { name: /^(Lire|Reprendre)$/ }).click()
  await expect(text(page).getByRole('heading', { name: 'Le registre' })).toBeVisible()
  await page.waitForTimeout(600)
  expect((await elsewhere(2, 0, 0.9)).ok()).toBe(true)
  await page.locator('iframe').focus()
  await page.keyboard.press('ArrowRight')

  const offer = page.getByRole('button', { name: 'Y aller' })
  await expect(offer).toBeVisible()
  await shot(page, 'ailleurs')
  // Nothing moved by itself: neither this page nor the place kept.
  await expect(text(page).getByRole('heading', { name: 'Cent marches' })).toHaveCount(0)
  expect((await book()).progress?.place).toBe(2)
  await offer.click()
  await expect(text(page).getByText('Le mot introuvable était scintillement.')).toBeAttached()
  await page.waitForTimeout(1800)
  expect((await book()).progress?.place).toBe(2)
})

test('un PDF : repris où un autre écran l’a laissé, cherché, suivi, fini, dans son cadre fermé', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  await page.setViewportSize({ width: 1366, height: 800 })
  await openBook(page, 'Carnet de bord')
  const id = page.url().match(/bok_[^/?]+/)![0]
  const book = async () => (await (await page.request.get(`/api/v1/books/${id}`)).json()) as { cover_url: string | null; files: { id: string }[]; progress?: { place: number; percent: number; finished: boolean } }
  // The television stopped on the second page.
  await page.evaluate(async ([b, file]) => {
    const token = document.cookie.match(/csrf[^=]*=([^;]+)/i)?.[1] ?? ''
    await fetch(`/api/v1/books/${b}/progress`, { method: 'PUT', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': decodeURIComponent(token) }, body: JSON.stringify({ file_id: file, place: 1, offset: 0, percent: 0.5, finished: false }) })
  }, [id, (await book()).files[0].id])
  expect((await book()).progress).toMatchObject({ place: 1 })
  const beyond: string[] = []
  page.on('request', (r) => /^https?:/.test(r.url()) && new URL(r.url()).hostname !== new URL(page.url()).hostname && beyond.push(r.url()))
  await page.goto(`/livres/${id}/lire`)
  const leaf = text(page).locator('.pf-leaf:not(.pf-gone)')
  const foot = page.getByRole('main').locator('footer').first()
  await expect(leaf.locator('canvas')).toHaveCount(2) // two pages facing each other
  await expect(leaf).toContainText('Un cachalot au large')
  await page.waitForTimeout(500)
  await shot(page, 'pdf')

  // Neither the session nor the network from in there, and the file's own script never ran.
  const frame = page.frames().find((f) => f.url().includes('/books/frames/pdf'))!
  expect(await frame.evaluate(() => fetch('/api/v1/me').then(() => 'sorti', () => 'fermé'))).toBe('fermé')
  expect(await frame.evaluate(() => origin)).toBe('null')

  // Its contents, its links.
  await page.keyboard.press('t')
  await page.getByRole('button', { name: /Troisieme jour/ }).click()
  await expect(foot).toContainText('Page 3 sur 3')
  await page.keyboard.press('Escape')
  await page.keyboard.press('Home')
  await expect(foot).toContainText('Page 1 sur 3')
  await leaf.locator('.pf-links a').nth(1).click()
  await expect(page.getByText('https://example.org/phares')).toBeVisible()
  await page.getByRole('button', { name: 'Annuler' }).click()
  await leaf.locator('.pf-links a').first().click()
  await expect(foot).toContainText('Page 3 sur 3')
  await page.getByRole('button', { name: 'Revenir où j’étais' }).click()
  await expect(foot).toContainText('Page 1 sur 3')

  // Words found without their accents, and across the end of a line.
  await page.keyboard.press('/')
  await page.getByRole('searchbox').fill('lumière du phare nous guidait')
  await expect(page.getByText('1 passage', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: /Page 3/ }).click()
  await expect(foot).toContainText('Page 3 sur 3')
  await expect.poll(() => frame.evaluate(() => (CSS as unknown as { highlights: Map<string, Set<unknown>> }).highlights.get('pf-current')?.size)).toBeGreaterThan(1)
  await shot(page, 'pdf-trouve')
  await page.keyboard.press('Escape')

  // Its width, then larger, then the whole page again; white on black.
  const wide = () => leaf.locator('.pf-sheet').first().evaluate((e) => e.getBoundingClientRect().width)
  await page.getByRole('button', { name: 'Affichage' }).click()
  await page.waitForTimeout(500) // the page has given way to the panel
  const whole = await wide()
  expect(whole).toBeGreaterThan(100)
  const panel = page.getByRole('complementary', { name: 'Affichage' })
  await panel.getByRole('radio', { name: 'Largeur' }).click()
  await expect.poll(wide).toBeGreaterThan(whole * 1.3)
  await panel.getByRole('button', { name: 'Agrandir' }).click()
  await expect.poll(() => page.evaluate(() => (JSON.parse(localStorage.getItem('protoflix.books.look') ?? '{}') as { fit?: string }).fit)).toBe('real')
  await panel.getByRole('radio', { name: 'Page entière' }).click()
  await expect.poll(wide).toBeLessThan(whole + 3)
  const inverted = panel.getByRole('switch', { name: /Pages en blanc sur noir/ })
  await inverted.click()
  await expect.poll(() => frame.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe('rgb(0, 0, 0)')
  await shot(page, 'pdf-inverse')
  await inverted.click()
  await page.keyboard.press('Escape')

  // Read through to the end: finished, everywhere.
  await page.keyboard.press('Home')
  await expect(foot).toContainText('Page 1 sur 3')
  await expect(leaf.locator('canvas')).toHaveCount(2) // the panel gone, there is room for two again
  await page.keyboard.press('ArrowRight')
  await expect(foot).toContainText('Page 3 sur 3')
  await page.keyboard.press('ArrowRight')
  await expect(page.getByRole('heading', { name: 'Fin' })).toBeVisible()
  await expect.poll(async () => (await book()).progress).toMatchObject({ place: 2, percent: 1, finished: true })
  // Its first page has become its cover.
  await expect.poll(async () => (await book()).cover_url).toBeTruthy()
  expect(beyond).toEqual([])
  expect(errors).toEqual([])
})

test('un PDF au doigt : la page suit, deux doigts l’agrandissent', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await openBook(page, 'Carnet de bord')
  await page.goto(`${page.url().split('?')[0]}/lire?debut=1`)
  const leaf = text(page).locator('.pf-leaf:not(.pf-gone)')
  const foot = page.getByRole('main').locator('footer').first()
  await expect(leaf.locator('canvas')).toHaveCount(1)
  await page.waitForTimeout(600)
  const touch = await page.context().newCDPSession(page)
  const points = (type: string, at: [number, number][]) => touch.send('Input.dispatchTouchEvent', { type: type as 'touchStart', touchPoints: at.map(([x, y], id) => ({ x, y, id })) })
  await points('touchStart', [[330, 420]])
  for (let x = 310; x >= 130; x -= 20) {
    await points('touchMove', [[x, 420]])
    await page.waitForTimeout(16)
  }
  await shot(page, 'pdf-telephone-glisse')
  await points('touchEnd', [])
  await expect(foot).toContainText('Page 2 sur 3')
  await expect(text(page).locator('.pf-leaf')).toHaveCount(1)
  const wide = () => leaf.locator('.pf-sheet').evaluate((e) => e.getBoundingClientRect().width)
  const whole = await wide()
  const pinch = async (from: number, to: number) => {
    await points('touchStart', [[195 - from, 420], [195 + from, 420]])
    for (let i = 1; i <= 8; i++) {
      const d = from + ((to - from) * i) / 8
      await points('touchMove', [[195 - d, 420], [195 + d, 420]])
      await page.waitForTimeout(16)
    }
    await points('touchEnd', [])
  }
  await pinch(50, 110)
  await expect.poll(async () => (await wide()) / whole).toBeGreaterThan(2)
  await page.waitForTimeout(300)
  await shot(page, 'pdf-telephone-agrandi')
  await pinch(150, 40)
  await expect.poll(async () => Math.abs((await wide()) - whole)).toBeLessThan(3)
  await page.waitForTimeout(1600)
})
