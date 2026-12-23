import { mkdirSync, mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

/*
 * Choosing a folder that holds many: the list scrolls inside the dialog, and
 * the button that chooses stays on screen (it was pushed out of reach below a
 * long list, seen on 2026-12-15).
 */
for (const size of [{ width: 1280, height: 720 }, { width: 390, height: 700 }]) {
  test(`cent vingt dossiers en ${size.width} px : la liste défile et le bouton reste à portée`, async ({ page }) => {
    const root = mkdtempSync(join(tmpdir(), 'protoflix-dossiers-'))
    try {
      for (let i = 1; i <= 120; i++) mkdirSync(join(root, `Film ${String(i).padStart(3, '0')}`))
      await page.setViewportSize(size)
      await page.goto('/admin/bibliotheques')
      await page.getByRole('button', { name: 'Ajouter une bibliothèque' }).first().click()
      const dialog = page.getByRole('dialog')
      await dialog.getByRole('radio', { name: /Films/ }).click()
      await dialog.getByRole('button', { name: 'Saisir' }).click()
      await dialog.getByRole('textbox').fill(root)
      await dialog.getByRole('textbox').press('Enter')
      await expect(dialog.getByText('Film 001')).toBeVisible()
      await expect(dialog.getByRole('button', { name: 'Choisir ce dossier' })).toBeInViewport({ ratio: 1 })
      await dialog.getByText('Film 001').hover()
      await page.mouse.wheel(0, 20_000)
      await expect(dialog.getByText('Film 120')).toBeInViewport({ ratio: 1 })
      await expect(dialog.getByRole('button', { name: 'Choisir ce dossier' })).toBeInViewport({ ratio: 1 })
    } finally {
      rmSync(root, { recursive: true, force: true })
    }
  })
}

/* A folder the server may only read is said before the library is made, with
   the line that opens it; on a phone the buttons stay within reach. */
for (const size of [{ width: 1280, height: 720 }, { width: 390, height: 700 }]) {
  test(`un dossier fermé aux téléchargements le dit en ${size.width} px`, async ({ page }) => {
    const root = mkdtempSync(join(tmpdir(), 'protoflix-dossiers-'))
    const fix = `sudo setfacl -R -m 'u:protoflix:rwX,d:u:protoflix:rwX' '${root}' && sudo systemctl restart protoflix.service`
    try {
      await page.setViewportSize(size)
      await page.route('**/libraries/test-path', async (route) => {
        const res = await route.fetch()
        await route.fulfill({ response: res, json: { ...(await res.json()), write_problem: 'denied', write_docker: false, write_account: 'protoflix', write_fix: fix } })
      })
      await page.goto('/admin/bibliotheques')
      await page.getByRole('button', { name: 'Ajouter une bibliothèque' }).first().click()
      const dialog = page.getByRole('dialog')
      await dialog.getByRole('radio', { name: /Films/ }).click()
      await dialog.getByRole('button', { name: 'Saisir' }).click()
      await dialog.getByRole('textbox').fill(root)
      await dialog.getByRole('textbox').press('Enter')
      await expect(dialog.getByRole('note')).toContainText('ProtoFlix ne peut pas écrire ici.')
      await expect(dialog.getByText(fix)).toBeVisible()
      await expect(dialog.getByRole('button', { name: 'Choisir ce dossier' })).toBeEnabled()
      await expect(dialog.getByRole('button', { name: 'Choisir ce dossier' })).toBeInViewport({ ratio: 1 })
      await page.screenshot({ path: `test-results/dossier-ferme-${size.width}.png` })
    } finally {
      rmSync(root, { recursive: true, force: true })
    }
  })
}
