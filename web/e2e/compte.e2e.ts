import { expect, test } from '@playwright/test'
import type { Browser, Page } from '@playwright/test'
import { account as anAccount, fits } from './people.ts'

/*
 * « Mon compte », on a real server and an account made for these scenarios:
 * the name and the colour, a section to the next, the password, the quick
 * code, the devices, one's data; then the same page on a phone, by the
 * keyboard, and with less motion.
 */

const PHONE = { width: 390, height: 844 }

/** Signed in here and on two other devices. */
const account = (browser: Browser, viewport?: { width: number; height: number }, more?: { reducedMotion?: 'reduce'; hasTouch?: boolean }) =>
  anAccount(browser, viewport, more, {
    devices: [
      { name: 'TV du salon', client: 'protoflix-tv' },
      { name: 'Téléphone', client: 'protoflix-mobile-android' },
    ],
  })

const saved = (page: Page) => expect(page.getByRole('status').filter({ hasText: 'Enregistré' })).toBeVisible()
const contents = (page: Page) => page.getByRole('navigation', { name: 'Rubriques du compte' })

test('le nom et la couleur se changent en tête de page et restent', async ({ browser }) => {
  const { context, page } = await account(browser)
  await page.goto('/compte')
  const name = page.getByLabel('Nom affiché')
  await name.fill('Alix Martin')
  await name.press('Enter')
  await saved(page)
  const colours = page.getByRole('radiogroup', { name: 'Couleur du profil' })
  await colours.getByRole('radio').nth(5).click()
  await expect(colours.getByRole('radio').nth(5)).toHaveAttribute('aria-checked', 'true')
  await saved(page)
  await page.reload()
  await expect(name).toHaveValue('Alix Martin')
  await expect(colours.getByRole('radio').nth(5)).toHaveAttribute('aria-checked', 'true')
  await context.close()
})

test('le sommaire dit l’état de chaque rubrique et mène à chacune', async ({ browser }) => {
  const { context, page } = await account(browser)
  await page.goto('/compte')
  await expect(page.getByRole('heading', { name: 'Lecture', level: 2 })).toBeVisible()
  await expect(contents(page).getByRole('link', { name: /Appareils/ })).toContainText('3 connectés')

  await contents(page).getByRole('link', { name: /Sous-titres/ }).click()
  await expect(page).toHaveURL(/#sous-titres$/)
  await expect(page.getByRole('heading', { name: 'Lecture', level: 2 })).toBeHidden()
  // The state in the list follows the choice.
  await page.getByRole('radio', { name: 'Aucun' }).click()
  await saved(page)
  await expect(contents(page).getByRole('link', { name: /Sous-titres/ })).toContainText('Aucun')
  await expect(page.getByLabel('Ajouter une langue à « Langues des sous-titres »')).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole('radio', { name: 'Aucun' })).toHaveAttribute('aria-checked', 'true')

  for (const [link, title] of [
    [/Connexion/, 'Connexion'],
    [/Mes données/, 'Vos données'],
    [/Appareils/, 'Appareils connectés'],
  ] as const) {
    await contents(page).getByRole('link', { name: link }).click()
    await expect(page.getByRole('heading', { name: title, level: 2 })).toBeVisible()
  }
  await context.close()
})

test('mot de passe : refusé s’il est faux, changé s’il est juste ; code rapide défini puis retiré', async ({ browser }) => {
  const { context, page, password } = await account(browser)
  await page.goto('/compte#connexion')
  await page.getByRole('button', { name: 'Changer' }).click()
  const change = page.getByRole('button', { name: 'Enregistrer' })
  await page.getByLabel('Mot de passe actuel').fill('pas-le-bon')
  await page.getByLabel('Nouveau mot de passe').fill('court')
  await expect(change).toBeDisabled()
  const next = `Neuf-${crypto.randomUUID()}`
  await page.getByLabel('Nouveau mot de passe').fill(next)
  await change.click()
  await expect(page.getByRole('alert')).toBeVisible()
  await page.getByLabel('Mot de passe actuel').fill(password)
  await change.click()
  await expect(page.getByText('Modifié. Vos autres appareils devront se reconnecter.')).toBeVisible()
  // The others are out, and the list says so without a reload.
  await expect(contents(page).getByRole('link', { name: /Appareils/ })).toContainText('1 connecté')

  await page.getByRole('button', { name: 'Définir' }).click()
  await page.getByLabel('Nouveau code à 4 chiffres').fill('4821')
  await page.keyboard.press('Enter')
  await saved(page)
  await expect(page.getByText('Défini', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Retirer' }).click()
  await expect(page.getByText('Non défini', { exact: true })).toBeVisible()
  await context.close()
})

test('appareils : un seul, puis tous les autres après confirmation', async ({ browser }) => {
  const { context, page } = await account(browser)
  await page.goto('/compte#appareils')
  const rows = page.locator('#appareils li')
  await expect(rows).toHaveCount(3)
  await expect(rows.first()).toContainText('Cet appareil')
  await page.getByRole('button', { name: 'Déconnecter TV du salon' }).click()
  await expect(rows).toHaveCount(2)
  await saved(page)

  // One more device, to have several others: the question comes before anything is done.
  await page.getByRole('button', { name: 'Déconnecter Téléphone' }).click()
  await expect(page.getByText('Aucun autre appareil n’est connecté.')).toBeVisible()
  await page.getByRole('button', { name: 'Afficher le code QR' }).click()
  await expect(page.getByRole('img', { name: 'Code QR de connexion du téléphone' })).toBeVisible()
  await page.getByRole('button', { name: 'Masquer' }).click()
  await context.close()

  const again = await account(browser)
  await again.page.goto('/compte#appareils')
  const others = again.page.locator('#appareils li')
  await again.page.getByRole('button', { name: 'Déconnecter les autres appareils' }).click()
  await expect(others).toHaveCount(3)
  await again.page.getByRole('button', { name: 'Déconnecter ces 2 appareils' }).click()
  await expect(others).toHaveCount(1)
  await again.context.close()
})

test('mes données : l’archive demande le mot de passe, puis donne son lien', async ({ browser }) => {
  const { context, page, password } = await account(browser)
  await page.goto('/compte#donnees')
  await page.getByRole('button', { name: 'Télécharger mes données' }).click()
  await page.getByLabel('Mot de passe actuel').fill('pas-le-bon')
  await page.getByRole('button', { name: 'Préparer l’archive' }).click()
  await expect(page.getByRole('alert')).toHaveText('Mot de passe incorrect.')
  // Looked away and back: the form is still there.
  await contents(page).getByRole('link', { name: /Lecture/ }).click()
  await contents(page).getByRole('link', { name: /Mes données/ }).click()
  await page.getByLabel('Mot de passe actuel').fill(password)
  await page.getByRole('button', { name: 'Préparer l’archive' }).click()
  await expect(page.getByRole('link', { name: 'Télécharger', exact: true })).toHaveAttribute('href', '/api/v1/me/export/archive', { timeout: 30_000 })
  await context.close()
})

test('au téléphone : la liste, une rubrique, le retour ; rien ne déborde, cibles de 44 px', async ({ browser }) => {
  const { context, page } = await account(browser, PHONE, { hasTouch: true })
  await page.goto('/compte')
  await expect(page.getByRole('heading', { level: 2 })).toHaveCount(0)
  await fits(page)
  for (const [link, title] of [
    [/Lecture/, 'Lecture'],
    [/Sous-titres/, 'Sous-titres'],
    [/Appareils/, 'Appareils connectés'],
    [/Connexion/, 'Connexion'],
    [/Mes données/, 'Vos données'],
  ] as const) {
    await contents(page).getByRole('link', { name: link }).click()
    await expect(page.getByRole('heading', { name: title, level: 2 })).toBeFocused()
    await expect(contents(page)).toBeHidden()
    await fits(page)
    // Polled: a section slides in, and a button measured on the way is a hair under its size.
    const small = () => page.locator('main').evaluate((main) =>
      [...main.querySelectorAll('a, button, select, input, label:has(input[role=switch])')]
        .filter((el) => getComputedStyle(el).visibility !== 'hidden' && el.getClientRects().length && !el.matches('input[role=switch]'))
        .map((el) => ({ name: el.getAttribute('aria-label') ?? el.textContent?.slice(0, 40), r: el.getBoundingClientRect() }))
        .filter(({ r }) => r.height < 44 || r.width < 44)
        .map(({ name, r }) => `${name}: ${r.width.toFixed(2)}×${r.height.toFixed(2)}`),
    )
    await expect.poll(small, title).toEqual([])
    // The phone's own « back » undoes the step, like the button.
    if (title === 'Lecture') await page.goBack()
    else await page.getByRole('button', { name: 'Mon compte' }).click()
    await expect(contents(page).getByRole('link', { name: link })).toBeFocused()
  }
  await context.close()
})

test('au clavier : sommaire, choix et interrupteur ; mouvement réduit, rien ne bouge', async ({ browser }) => {
  const { context, page } = await account(browser, undefined, { reducedMotion: 'reduce' })
  await page.goto('/compte')
  await contents(page).getByRole('link', { name: /Sous-titres/ }).focus()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { name: 'Sous-titres', level: 2 })).toBeVisible()
  // Only what loops to say « in progress » may run; nothing enters, slides or grows.
  expect(await page.evaluate(() => document.querySelector('main')!.getAnimations({ subtree: true }).filter((a) => a.playState === 'running' && Number(a.effect?.getComputedTiming().duration) > 0).length)).toBe(0)
  const modes = page.getByRole('radiogroup', { name: 'Sous-titres' })
  await modes.getByRole('radio', { checked: true }).focus()
  await page.keyboard.press('Home')
  await expect(modes.getByRole('radio', { name: 'Aucun' })).toBeFocused()
  await expect(modes.getByRole('radio', { name: 'Aucun' })).toHaveAttribute('aria-checked', 'true')
  const background = page.getByRole('switch', { name: 'Fond derrière le texte' })
  await background.focus()
  await page.keyboard.press('Space')
  await expect(background).toBeChecked()
  await context.close()
})
