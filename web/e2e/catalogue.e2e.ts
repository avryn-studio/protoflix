import { expect, test } from '@playwright/test'

/*
 * The catalogue pages filter on the server (GET /items, /items/facets): the
 * count is the server's total, a year narrows to its films, the sort is the
 * server's, and a quality no film has is not offered.
 */

const count = (page: import('@playwright/test').Page) => page.locator('header p').filter({ hasText: /dans vos bibliothèques|correspond/ })
// The poster's link (the banner's « En image : … » credit names the title too).
const card = (page: import('@playwright/test').Page, title: string) => page.getByRole('link', { name: new RegExp(`^${title}`) })

test('films : le serveur compte, filtre par année et trie', async ({ page }) => {
  await page.goto('/films')
  await expect(count(page)).toContainText('3 films dans vos bibliothèques')
  // No test film is 4K or HDR: the quality filter would empty the page, so it is not offered.
  await expect(page.getByRole('group', { name: 'Qualité' })).toBeHidden()

  await page.goto('/films?year=2019')
  await expect(count(page)).toContainText('1 film correspond')
  await expect(card(page, 'Essai Conversion')).toBeVisible()
  await expect(card(page, 'Essai Direct')).toHaveCount(0)
  await page.getByRole('button', { name: /Sortie en 2019/ }).click()
  await expect(count(page)).toContainText('3 films dans vos bibliothèques')

  await page.goto('/films?sort=title')
  const titles = page.getByRole('link', { name: /^Essai / })
  await expect(titles).toHaveCount(3)
  await expect(titles.first()).toHaveAccessibleName(/Essai Conversion/)
  await expect(titles.last()).toHaveAccessibleName(/Essai Réassemblage/)
})
