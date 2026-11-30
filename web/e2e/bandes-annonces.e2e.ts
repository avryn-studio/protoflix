import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import { STATE_DIR } from './env.ts'

/*
 * Trailers on a real server: « Essai Direct (2021)-trailer.mp4 » lies beside
 * its film (e2e/media.ts). The server links it by its name; the title page
 * offers it, plays it as it is (no YouTube, nothing to allow), and a film
 * without one shows no button. No metadata provider in these runs: no
 * YouTube video either.
 */

const items = (): Record<string, string> => JSON.parse(readFileSync(join(STATE_DIR, 'items.json'), 'utf8'))

test('la bande-annonce d’un film se lit depuis la fiche, sans passer par YouTube', async ({ page }) => {
  await page.goto(`/titre/${items()['Essai Direct']}`)
  await expect(page.getByRole('heading', { level: 1, name: /Essai Direct/i })).toBeVisible()

  // Listed under the film, said as a file of the library.
  const extras = page.getByRole('region', { name: 'Bandes-annonces' })
  await expect(extras.getByText('Fichiers de votre bibliothèque')).toBeVisible()

  // The card of the list (named after the trailer), then the button beside « Lecture ».
  await expect(extras.getByRole('button', { name: 'Bande-annonce' })).toBeVisible()
  await page.getByRole('button', { name: 'Bande-annonce', exact: true }).first().click()
  const theater = page.getByRole('dialog', { name: 'Bande-annonce de Essai Direct' })
  await expect(theater).toBeVisible()
  await expect(theater.getByText('Cette bande-annonce est hébergée sur YouTube')).toHaveCount(0)
  const video = theater.locator('video')
  await expect(video).toHaveAttribute('src', /\/api\/v1\/items\/[^/]+\/trailers\/[^/]+\/file$/)
  // It plays: the file came through, with the session's rights.
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime), { timeout: 20_000 }).toBeGreaterThan(0.5)

  await page.keyboard.press('Escape')
  await expect(theater).toHaveCount(0)
})

test('un film sans bande-annonce n’en propose pas', async ({ page }) => {
  await page.goto(`/titre/${items()['Essai Réassemblage']}`)
  await expect(page.getByRole('heading', { level: 1, name: /Essai Réassemblage/i })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Bande-annonce', exact: true })).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'Bandes-annonces' })).toHaveCount(0)
})
