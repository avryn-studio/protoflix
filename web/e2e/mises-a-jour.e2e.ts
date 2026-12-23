import { expect, test } from '@playwright/test'
import type { Page, Route } from '@playwright/test'

/*
 * Updates in one click (ADR 0027). The test server is built here, without a
 * signing key nor the installer's units: it says honestly that it cannot
 * update itself, and that is checked first. The rest plays the server's
 * answers (a release, the download, the restart, the way back) to follow
 * what the screen does at each step; the server cannot be made to restart
 * into another version from a test.
 */

test.describe.configure({ mode: 'serial' })

test('une installation lancée à la main le dit, et le module reste indisponible', async ({ page }) => {
  await page.goto('/admin/serveur/mises-a-jour')
  await expect(page.getByRole('heading', { name: 'Mises à jour gérées hors de ProtoFlix' })).toBeVisible()
  await expect(page.getByText(/Mettez-le à jour comme vous l’avez installé/)).toBeVisible()
  // On the server's map too, and nothing to settle: there is nothing this server could do about it.
  await page.goto('/admin/serveur')
  await expect(page.getByRole('link', { name: /^Mises à jour/ })).toContainText('Gérées hors de ProtoFlix')

  // A function of the server, not a module: the catalogue does not list it.
  await page.goto('/admin/modules')
  await expect(page.getByRole('heading', { level: 1, name: 'Modules' })).toBeVisible()
  await expect(page.getByRole('button', { name: /Mises à jour/ })).toHaveCount(0)
})

/* ---------- The server's answers, played ---------- */

type Status = {
  current_version: string
  managed: boolean
  enabled: boolean
  policy: string
  state: string
  latest: { version: string; released_at: string; notes?: string; size_bytes: number } | null
  progress: number
  last_check: string | null
  last_error?: string
  last_result: { from: string; to: string; ok: boolean; rolled_back: boolean; error?: string; finished_at: string } | null
  feature: { id: string; name: string; description: string; state: string; state_detail: string | null; capabilities: unknown; settings: { key: string; label: string; type: string; value?: unknown; choices?: unknown[]; min?: number; max?: number }[] }
}

const feature = (on: boolean, policy = 'notify'): Status['feature'] => ({
  id: 'system.updates',
  name: 'Mises à jour',
  description: '',
  state: on ? 'enabled' : 'disabled',
  state_detail: null,
  capabilities: { network: [{ host: 'updates.klarvi.fr', why: 'les versions publiées' }] },
  settings: [
    { key: 'policy', label: 'policy', type: 'choice', value: policy, choices: [{ value: 'notify', label: 'notify' }, { value: 'auto', label: 'auto' }] },
    { key: 'window_start', label: 'window_start', type: 'int', value: 3, min: 0, max: 23 },
    { key: 'window_end', label: 'window_end', type: 'int', value: 6, min: 0, max: 23 },
  ],
})

const release = {
  version: '1.3.0',
  released_at: '2026-11-06T10:00:00Z',
  size_bytes: 48_300_000,
  notes: 'Nouveautés\n- Ma bibliothèque reçoit vos vidéos et votre musique\n- Les bandes-annonces sur les fiches\n\nCorrections diverses.',
}

/** A server in a given state; `version` is what /server/info says, `null` while it is stopped. */
function play(page: Page, first: Partial<Status>) {
  const s: { status: Status; version: string | null; applied: unknown[]; patched: unknown[] } = {
    status: {
      current_version: '1.2.0',
      managed: true,
      enabled: true,
      policy: 'notify',
      state: 'idle',
      latest: null,
      progress: 0,
      last_check: new Date(Date.now() - 3 * 3600_000).toISOString(),
      last_result: null,
      feature: feature(first.enabled ?? true),
      ...first,
    },
    version: '1.2.0',
    applied: [],
    patched: [],
  }
  const json = (route: Route, body: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
  void page.route('**/api/v1/admin/updates', (route) => {
    if (s.version === null) return route.abort('connectionrefused')
    // Switched or set: what the server would answer.
    if (route.request().method() === 'PATCH') {
      const c = route.request().postDataJSON() as { enabled?: boolean; settings?: { policy?: string } }
      const enabled = c.enabled ?? s.status.enabled
      const policy = c.settings?.policy ?? s.status.policy
      s.patched.push(c)
      s.status = { ...s.status, enabled, policy, feature: feature(enabled, policy) }
    }
    return json(route, s.status)
  })
  void page.route('**/api/v1/admin/updates/apply', (route) => {
    s.applied.push(route.request().postDataJSON())
    s.status = { ...s.status, state: 'downloading', progress: 0.35 }
    return json(route, s.status, 202)
  })
  void page.route('**/api/v1/server/info', async (route) => {
    if (s.version === null) return route.abort('connectionrefused')
    const res = await route.fetch()
    return json(route, { ...(await res.json()), version: s.version })
  })
  return s
}

test('une nouvelle version s’installe en un clic, et la page revient dans la nouvelle', async ({ page }) => {
  const server = play(page, { state: 'available', latest: release })

  // Said where the admin looks first: the overview, and the window that asks (UpdatePrompt, 65155070).
  await page.goto('/admin')
  await expect(page.getByText('ProtoFlix 1.3.0 est disponible').first()).toBeVisible()

  // And on the server's map; the address the updates had before they got a page still leads to them.
  await page.goto('/admin/serveur')
  await expect(page.getByRole('link', { name: /^Mises à jour/ })).toContainText('1.3.0')
  await page.goto('/admin/serveur#mises-a-jour')
  await expect(page).toHaveURL(/\/admin\/serveur\/mises-a-jour$/)
  const panel = page.getByRole('region', { name: 'Mises à jour' })
  await expect(panel.getByRole('heading', { name: 'ProtoFlix 1.3.0 est disponible' })).toBeVisible()
  await expect(panel.getByText('48 Mo')).toBeVisible()
  await expect(panel.getByRole('listitem').filter({ hasText: 'Les bandes-annonces sur les fiches' })).toBeVisible()
  await expect(panel.getByText(/l’ancienne revient seule/)).toBeVisible()

  await panel.getByRole('button', { name: 'Installer' }).click()
  await expect(panel.getByRole('heading', { name: 'Téléchargement de ProtoFlix 1.3.0' })).toBeVisible()
  await expect(panel.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '35')
  expect(server.applied).toEqual([{ force: false }])

  // Downloaded and checked: the request goes to the installer.
  server.status = { ...server.status, state: 'applying', progress: 1 }
  const screen = page.getByRole('dialog', { name: 'Installation de ProtoFlix 1.3.0' })
  await expect(screen).toBeVisible()
  await expect(screen.getByText('Le serveur termine ce qu’il faisait')).toBeVisible()

  // Stopped while it installs.
  server.version = null
  await expect(screen.getByText(/Le serveur est arrêté le temps de l’installation/)).toBeVisible()
  await expect(screen.getByRole('listitem').filter({ hasText: 'Arrêt du serveur' })).toHaveAttribute('data-state', 'done')

  // Back in the new version: the page reloads with it.
  server.status = {
    ...server.status,
    current_version: '1.3.0',
    state: 'idle',
    latest: null,
    progress: 0,
    last_check: new Date().toISOString(),
    last_result: { from: '1.2.0', to: '1.3.0', ok: true, rolled_back: false, finished_at: new Date().toISOString() },
  }
  server.version = '1.3.0'
  await expect(page.getByRole('dialog', { name: 'ProtoFlix 1.3.0 est installé' })).toBeVisible()
  await page.waitForEvent('load', { timeout: 15_000 })
  await expect(panel.getByRole('heading', { name: 'ProtoFlix est à jour' })).toBeVisible()
  await expect(panel.getByText(/Passé de 1\.2\.0 à 1\.3\.0/)).toBeVisible()
})

test('pendant une lecture, l’installation attend, ou coupe après confirmation', async ({ page }) => {
  const server = play(page, { state: 'waiting_for_playback', latest: release })
  await page.goto('/admin/serveur/mises-a-jour')
  const panel = page.getByRole('region', { name: 'Mises à jour' })
  await expect(panel.getByRole('heading', { name: 'ProtoFlix 1.3.0 est prête à installer' })).toBeVisible()
  await expect(panel.getByText(/attend la fin/)).toBeVisible()

  await panel.getByRole('button', { name: 'Installer sans attendre' }).click()
  const dialog = page.getByRole('dialog', { name: 'Installer maintenant ?' })
  await expect(dialog.getByText(/s’arrêtent net/)).toBeVisible()
  await dialog.getByRole('button', { name: 'Annuler' }).click()
  await expect(dialog).toHaveCount(0)
  expect(server.applied).toEqual([])

  await panel.getByRole('button', { name: 'Installer sans attendre' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Couper les lectures et installer' }).click()
  await expect.poll(() => server.applied).toEqual([{ force: true }])
})

test('une version qui ne démarre pas est retirée, et la page le dit', async ({ page }) => {
  const server = play(page, { state: 'applying', latest: release })
  await page.goto('/admin/serveur/mises-a-jour')
  const screen = page.getByRole('dialog', { name: 'Installation de ProtoFlix 1.3.0' })
  await expect(screen).toBeVisible()

  server.version = null
  await expect(screen.getByText(/Le serveur est arrêté/)).toBeVisible()

  // The installer put the old version back.
  server.status = {
    ...server.status,
    state: 'available',
    last_result: { from: '1.2.0', to: '1.3.0', ok: false, rolled_back: true, error: 'protoflix did not answer as 1.3.0 within 5m0s', finished_at: new Date().toISOString() },
  }
  server.version = '1.2.0'
  const back = page.getByRole('dialog', { name: 'La mise à jour n’a pas pu s’installer' })
  await expect(back.getByText(/ProtoFlix 1\.2\.0 a été rétabli/)).toBeVisible()
  await back.getByText('Détail technique').click()
  await expect(back.getByText('protoflix did not answer as 1.3.0 within 5m0s')).toBeVisible()
  await back.getByRole('button', { name: 'Fermer' }).click()

  const panel = page.getByRole('region', { name: 'Mises à jour' })
  await expect(panel.getByText(/L’installation de 1\.3\.0 a échoué/)).toBeVisible()
  await expect(panel.getByRole('button', { name: 'Réessayer' })).toBeVisible()
})

test('coupées, elles disent ce qu’elles contacteront, se rallument en un clic et se règlent sur place', async ({ page }) => {
  const s = play(page, { enabled: false, last_check: null })
  await page.goto('/admin/serveur/mises-a-jour')
  await expect(page.getByRole('heading', { name: 'Recherche des mises à jour coupée' })).toBeVisible()
  await expect(page.getByText('Contacte updates.klarvi.fr')).toBeVisible()
  await page.getByRole('button', { name: 'Chercher les mises à jour' }).click()
  await expect(page.getByRole('heading', { name: 'ProtoFlix est à jour' })).toBeVisible()
  expect(s.patched).toEqual([{ enabled: true }])

  // The settings open in place; a change says it is saved.
  await page.getByRole('button', { name: 'Régler' }).click()
  const settings = page.getByRole('group', { name: 'Réglages des mises à jour' })
  await expect(settings).toBeVisible()
  await settings.getByRole('radio').last().click()
  await expect(settings.getByText('Enregistré')).toBeVisible()
  expect(s.patched).toContainEqual({ settings: { policy: 'auto' } })

  await settings.getByRole('button', { name: 'Ne plus chercher' }).click()
  await expect(page.getByRole('heading', { name: 'Recherche des mises à jour coupée' })).toBeVisible()
})
