import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'

/*
 * Music on a real server (ADR 0025): the library's albums, an album with its
 * cover and tracks, and a track that really plays: FLAC read directly, ALAC
 * converted by the server. The albums are made by the setup (e2e/media.ts).
 */

test.describe.configure({ mode: 'serial' })

/** Seconds shown by the mini-player, read from its slider. */
async function position(page: Page) {
  const text = (await page.getByRole('region', { name: 'Lecteur audio' }).getByRole('slider', { name: 'Position dans le morceau' }).getAttribute('aria-valuetext')) ?? ''
  const [m, s] = text.split(' sur ')[0].split(':').map(Number)
  return m * 60 + s
}

test('musique : les albums du serveur, avec l’entrée du menu', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('link', { name: 'Musique' }).first()).toBeVisible()
  // On the home, a tile beside films, series and TV: how many albums, and their own covers.
  const tile = page.getByRole('navigation', { name: 'Catégories' }).getByRole('link', { name: /^Musique/ })
  await expect(tile).toContainText(/\d+ albums/)
  await expect.poll(() => tile.locator('img[src*="/cover"]').evaluateAll((l) => l.filter((i) => (i as HTMLImageElement).naturalWidth > 0 && getComputedStyle(i).opacity === '1').length)).toBeGreaterThan(0)
  if (process.env.E2E_SHOTS) await page.getByRole('navigation', { name: 'Catégories' }).screenshot({ path: `${process.env.E2E_SHOTS}/tuiles.png` })
  await tile.click()
  await expect(page).toHaveURL(/\/musique$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Musique' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Matin clair, Essai Orchestre' }).first()).toBeVisible()
  await expect(page.getByRole('link', { name: 'Grandes ondes, Essai Radio' }).first()).toBeVisible()
  // The demo's playlists are not shown: only the account's own, none yet.
  await expect(page.getByRole('heading', { name: 'Vos playlists' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Playlists', exact: true })).toHaveCount(0)
})

test('un album en FLAC : sa pochette, ses titres, et la lecture qui avance', async ({ page }) => {
  await page.goto('/musique')
  await page.getByRole('link', { name: 'Matin clair, Essai Orchestre' }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: 'Matin clair' })).toBeVisible()
  await expect(page.getByText(/FLAC/).first()).toBeVisible()
  const tracks = page.getByRole('list', { name: 'Titres' }).getByRole('listitem')
  await expect(tracks).toHaveCount(3)
  // The cover from the album's folder.
  await expect.poll(() => page.locator('img[src*="/cover"]').first().evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0)

  await page.getByRole('button', { name: 'Écouter', exact: true }).first().click()
  const mini = page.getByRole('region', { name: 'Lecteur audio' })
  await expect(mini.getByText('Aube')).toBeVisible()
  await expect.poll(() => position(page), { timeout: 20_000 }).toBeGreaterThanOrEqual(2)
  await mini.getByRole('button', { name: 'Pause' }).click()
  const paused = await position(page)
  await page.waitForTimeout(1500)
  expect(await position(page)).toBe(paused)
  await mini.getByRole('button', { name: 'Fermer le lecteur' }).click()
})

test('un album en ALAC : converti par le serveur, il se lit aussi', async ({ page }) => {
  await page.goto('/musique')
  await page.getByRole('link', { name: 'Grandes ondes, Essai Radio' }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: 'Grandes ondes' })).toBeVisible()
  // No cover: no picture stands in for one.
  await expect(page.locator('section[aria-labelledby="album-title"] img[src*="/cover"]')).toHaveCount(0, { timeout: 10_000 })
  await page.getByRole('list', { name: 'Titres' }).getByRole('listitem').nth(1).getByRole('button').first().click()
  const mini = page.getByRole('region', { name: 'Lecteur audio' })
  await expect(mini.getByText('Modulation')).toBeVisible()
  await expect.poll(() => position(page), { timeout: 30_000 }).toBeGreaterThanOrEqual(2)
  await mini.getByRole('button', { name: 'Fermer le lecteur' }).click()
})

test('une playlist : créée depuis un album, réordonnée, lue, puis supprimée', async ({ page }) => {
  // A track of one album, then a whole other album.
  await page.goto('/musique')
  await page.getByRole('link', { name: 'Grandes ondes, Essai Radio' }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: 'Grandes ondes' })).toBeVisible()
  await page.getByRole('button', { name: 'Ajouter Modulation à une playlist' }).click()
  let dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Nouvelle playlist' }).click()
  dialog = page.getByRole('dialog', { name: 'Nouvelle playlist' })
  await dialog.getByLabel('Nom').fill('Essai route')
  await dialog.getByRole('button', { name: 'Créer et ajouter' }).click()
  await expect(page.getByText('Ajouté à Essai route')).toBeVisible()

  await page.goto('/musique')
  await page.getByRole('link', { name: 'Matin clair, Essai Orchestre' }).first().click()
  await page.getByRole('button', { name: 'Ajouter l’album Matin clair à une playlist' }).click()
  await page.getByRole('dialog').getByRole('button', { name: /Essai route/ }).click()
  await page.getByRole('button', { name: 'Voir' }).click()

  // Its page: four tracks, Modulation first.
  await expect(page.getByRole('heading', { level: 1, name: 'Essai route' })).toBeVisible()
  const rows = page.getByRole('list', { name: 'Titres' }).getByRole('listitem')
  await expect(rows).toHaveCount(4)
  await expect(rows.first()).toContainText('Modulation')
  await expect(rows.first()).toContainText('Grandes ondes')

  // Moved down, it stays there once read again from the server.
  await page.getByRole('button', { name: 'Descendre Modulation' }).click()
  await expect(rows.nth(1)).toContainText('Modulation')
  await expect(page.getByRole('button', { name: 'Descendre Modulation' })).toBeFocused()
  await page.reload()
  await expect(rows.nth(1)).toContainText('Modulation')

  // Removed, then put back where it was.
  await page.getByRole('button', { name: 'Retirer Aube de la playlist' }).click()
  await expect(rows).toHaveCount(3)
  await page.getByRole('button', { name: 'Annuler' }).click()
  await expect(rows).toHaveCount(4)
  await expect(rows.first()).toContainText('Aube')

  // It plays; the mini-player names the track's own album and leads back here.
  await page.getByRole('button', { name: 'Écouter', exact: true }).click()
  const mini = page.getByRole('region', { name: 'Lecteur audio' })
  await expect(mini.getByText('Essai Orchestre · Matin clair')).toBeVisible()
  await expect.poll(() => position(page), { timeout: 20_000 }).toBeGreaterThanOrEqual(1)
  await mini.getByRole('button', { name: 'Fermer le lecteur' }).click()

  // Renamed, listed on the music page, then deleted: the albums stay.
  await page.getByRole('button', { name: 'Renommer' }).click()
  dialog = page.getByRole('dialog', { name: 'Renommer la playlist' })
  await dialog.getByLabel('Nom').fill('Essai voyage')
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Essai voyage' })).toBeVisible()
  await page.goto('/musique')
  await expect(page.getByRole('link', { name: /Essai voyage/ })).toContainText('4 titres')
  await page.getByRole('link', { name: /Essai voyage/ }).click()
  await page.getByRole('button', { name: 'Supprimer la playlist' }).click()
  await page.getByRole('dialog', { name: 'Supprimer « Essai voyage » ?' }).getByRole('button', { name: 'Supprimer' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Musique' })).toBeVisible()
  await expect(page.getByRole('link', { name: /Essai voyage/ })).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Matin clair, Essai Orchestre' }).first()).toBeVisible()
})
