import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'

/*
 * The module library on a real server: a wall of tiles by family, searched
 * and filtered, each opening its panel from the side; the catalogue, the
 * same wall; the repositories, and adding one only after the warning.
 */

test('les modules : un mur à filtrer, la fiche dans un panneau, et l’adresse qui la garde', async ({ page }) => {
  await page.goto('/admin/modules')
  await expect(page.getByRole('heading', { level: 1, name: 'Modules' })).toBeVisible()
  await expect(page.getByRole('tab', { name: /Installés/ })).toHaveAttribute('aria-selected', 'true')

  // Searched: only what matches stays.
  await page.getByRole('searchbox', { name: 'Rechercher un module' }).fill('iptv')
  await expect(page.getByRole('button', { name: /Listes IPTV/ })).toBeVisible()
  await expect(page.getByRole('button', { name: /TV Freebox/ })).toHaveCount(0)

  // Chosen: its panel from the side, and in the address; closed, the address forgets it.
  await page.getByRole('button', { name: /Listes IPTV/ }).click()
  await expect(page).toHaveURL(/module=livetv\.iptv/)
  const panel = page.getByRole('dialog', { name: 'Listes IPTV' })
  await expect(panel.getByRole('heading', { level: 2, name: 'Listes IPTV' })).toBeVisible()
  await expect(panel.getByText('Intégré à ProtoFlix')).toBeVisible()
  await panel.getByRole('button', { name: 'Fermer' }).click()
  await expect(panel).toHaveCount(0)
  await expect(page).not.toHaveURL(/module=/)
  // The focus is back on its tile.
  await expect(page.getByRole('button', { name: /Listes IPTV/ })).toBeFocused()

  // Filtered: the switched-off ones.
  await page.getByRole('searchbox', { name: 'Rechercher un module' }).fill('')
  await page.getByRole('radio', { name: /Désactivés/ }).click()
  await expect(page.getByRole('button', { name: /Listes IPTV/ })).toBeVisible()
})

test('un réglage dit qu’il est enregistré ; les flèches et « / » se passent de la souris', async ({ page }) => {
  await page.goto('/admin/modules?module=downloads')
  const field = page.getByLabel(/Téléchargements simultanés/)
  const before = await field.inputValue()
  await field.fill(String(Number(before) === 4 ? 5 : 4))
  await field.blur()
  await expect(page.getByRole('status').getByText('Enregistré')).toBeVisible()
  // Put back as it was, for the other tests.
  await field.fill(before)
  await field.blur()
  await expect(page.getByRole('status').getByText('Enregistré')).toBeVisible()

  // Échap closes the panel; on the wall, → goes to the next tile (the archives, built in since 2026-12), Entrée opens it.
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.getByRole('button', { name: /^Téléchargements/ }).first().focus()
  await page.keyboard.press('ArrowRight')
  await expect(page.getByRole('button', { name: /^Archives/ })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/module=downloads\.archives/)
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  // « / » goes to the search.
  await page.locator('body').click({ position: { x: 5, y: 5 } })
  await page.keyboard.press('/')
  await expect(page.getByRole('searchbox', { name: 'Rechercher un module' })).toBeFocused()
})

test('le catalogue se relit seul quand il date (une fois par heure au plus), et un dépôt tiers s’ajoute après l’avertissement', async ({ page }) => {
  // The owner's choice (2026-12-10): the modules screen reads the repositories again when what it knows is stale.
  const asked: string[] = []
  page.on('request', (r) => r.url().includes('/module-store/check') && asked.push(r.url()))
  await page.goto('/admin/modules?vue=catalogue')
  await expect(page.getByRole('tab', { name: /Dépôts/ })).toBeVisible()
  expect(asked.length).toBeLessThanOrEqual(1)

  await page.getByRole('tab', { name: /Dépôts/ }).click()
  await expect(page).toHaveURL(/vue=depots/)
  await expect(page.getByText('Dépôt officiel de ProtoFlix')).toBeVisible()
  await page.getByRole('button', { name: 'Ajouter un dépôt' }).click()
  const dialog = page.getByRole('dialog', { name: 'Ajouter un dépôt tiers' })
  await dialog.getByLabel('Nom').fill('Essai')
  await dialog.getByLabel('Adresse').fill('https://example.org/modules.json')
  await dialog.getByLabel('Clé publique').fill('ed25519:AAAA')
  const add = dialog.getByRole('button', { name: 'Ajouter un dépôt' })
  await expect(add).toBeDisabled()
  await dialog.getByLabel('J’ai compris, et j’en prends la responsabilité.').check()
  await expect(add).toBeEnabled()
  await dialog.getByRole('button', { name: 'Annuler' }).click()
  await expect(dialog).toHaveCount(0)
})

test('TMDB et MusicBrainz se règlent dans les bibliothèques, éteints tant qu’on ne dit pas oui', async ({ page }) => {
  await page.goto('/admin/bibliotheques#sources-metadonnees')
  const sources = page.getByRole('region', { name: 'Sources de métadonnées' })
  await expect(sources).toBeVisible()
  const tmdb = sources.getByRole('region', { name: /TMDB/ })
  await expect(tmdb.getByText('Désactivé')).toBeVisible()
  // Before the yes, the hosts it would contact are in view.
  await expect(tmdb.getByText(/api\.themoviedb\.org/).first()).toBeVisible()
  await expect(sources.getByRole('region', { name: /MusicBrainz/ })).toBeVisible()
  // No longer modules.
  await page.goto('/admin/modules')
  await expect(page.getByRole('button', { name: /TMDB|MusicBrainz/ })).toHaveCount(0)
})

test('TMDB intégré n’a rien à régler : ni panneau, ni étape des premiers pas ; éteint, son panneau revient', async ({ page }) => {
  // This server is built without the project's key: its answer, as a release gives it.
  let state = 'enabled'
  await page.route('**/api/v1/admin/metadata-sources', async (route) => {
    const real = (await (await route.fetch()).json()) as { items: { id: string }[] }
    await route.fulfill({ json: { items: real.items.map((f) => (f.id === 'metadata.tmdb' ? { ...f, state, state_detail: null, settings: [] } : f)) } })
  })
  const shots = process.env.E2E_SHOTS
  await page.goto('/admin/bibliotheques#sources-metadonnees')
  const sources = page.getByRole('region', { name: 'Sources de métadonnées' })
  await expect(sources.getByRole('region', { name: /MusicBrainz/ })).toBeVisible()
  await expect(sources.getByRole('region', { name: /^TMDB/ })).toHaveCount(0)
  await expect(page.getByText('Clé API TMDB')).toHaveCount(0)
  // TMDB's own mention stays: its terms ask for it.
  await expect(sources.getByText(/not endorsed, certified/)).toBeVisible()
  if (shots) await sources.screenshot({ path: `${shots}/sources.png`, animations: 'disabled' })

  await page.goto('/admin')
  const steps = page.getByRole('region', { name: /^Premiers pas/ })
  await expect(steps.getByRole('listitem')).toHaveCount(4)
  await expect(steps.getByText(/TMDB/)).toHaveCount(0)
  if (shots) await steps.screenshot({ path: `${shots}/premiers-pas.png`, animations: 'disabled' })

  // Turned off before: the way to turn it on again.
  state = 'disabled'
  await page.goto('/admin/bibliotheques#sources-metadonnees')
  await expect(sources.getByRole('region', { name: /^TMDB/ })).toBeVisible()
  await expect(page.getByText('Clé API TMDB')).toHaveCount(0)
})

test('un serveur lent ou en panne le dit, sans jamais montrer de modules de démonstration', async ({ page }) => {
  let fail = true
  await page.route('**/api/v1/admin/modules', async (route) => {
    if (fail) return route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ code: 'internal', detail: 'boom' }) })
    await new Promise((r) => setTimeout(r, 1500))
    return route.continue()
  })
  await page.goto('/admin/modules')
  await expect(page.getByText('Les modules n’ont pas pu être lus')).toBeVisible()
  await expect(page.getByText('Démonstration')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /Mega-Debrid/ })).toHaveCount(0)

  // Again, slowly: the list's shape while it comes, then the server's modules.
  fail = false
  await page.getByRole('button', { name: 'Réessayer' }).click()
  await expect(page.locator('[aria-busy="true"]').first()).toBeVisible()
  await expect(page.getByText('Démonstration')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /Listes IPTV/ })).toBeVisible()
})

/** The server's modules, all switched off: the filters' counts known in advance. */
async function allOff(page: Page) {
  await page.route('**/api/v1/admin/modules', async (route) => {
    const real = await (await route.fetch()).json()
    await route.fulfill({ json: real.map((m: object) => ({ ...m, state: 'disabled', state_detail: null })) })
  })
}

test('les filtres : un seul arrêt de tabulation, les flèches changent le choix', async ({ page }) => {
  await allOff(page)
  await page.goto('/admin/modules')
  const all = page.getByRole('radio', { name: /Tous/ })
  await all.focus()
  await page.keyboard.press('ArrowRight')
  // « Actifs » would show nothing: skipped.
  await expect(page.getByRole('radio', { name: /Désactivés/ })).toHaveAttribute('aria-checked', 'true')
  await expect(page.getByRole('radio', { name: /Désactivés/ })).toBeFocused()
  await page.keyboard.press('Home')
  await expect(all).toHaveAttribute('aria-checked', 'true')
  // Tab leaves the group at once: the next stop is a module, not another filter.
  await page.keyboard.press('Tab')
  await expect(page.locator(':focus')).not.toHaveAttribute('role', 'radio')
})

test('IPTV : ses listes se gèrent depuis sa fiche, dès l’activation', async ({ page }) => {
  await page.goto('/admin/modules?module=livetv.iptv')
  const panel = page.getByRole('dialog', { name: 'Listes IPTV' })
  await panel.getByRole('button', { name: /Activer et ajouter une liste/ }).click()
  // Its flow opens over the panel; Échap closes the flow only.
  const flow = page.getByRole('dialog').last()
  await expect(flow.getByText('Ajouter une liste')).toBeVisible()
  await flow.getByRole('button', { name: /^Activer/ }).click()
  await expect(flow.getByLabel('Adresse de la liste')).toBeVisible()
  await page.keyboard.press('Escape')

  // In the panel, once on: the playlists, with their form; and no field id twice on the page.
  await expect(panel.getByRole('heading', { level: 3, name: 'Listes' })).toBeVisible()
  await expect(panel.getByLabel('Adresse de la liste')).toBeVisible()
  const dupes = await page.evaluate(() => {
    const ids = [...document.querySelectorAll('[id]')].map((e) => e.id)
    return ids.filter((x, i) => ids.indexOf(x) !== i)
  })
  expect(dupes).toEqual([])

  // Back off, for the other tests.
  await panel.getByRole('switch', { name: 'Désactiver Listes IPTV' }).click()
  await expect(panel.getByRole('switch', { name: 'Activer Listes IPTV' })).toBeVisible()
})

test.describe('sur un téléphone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })
  test('ce qui demande une action se lit sur sa tuile, en toutes lettres', async ({ page }) => {
    await page.route('**/api/v1/admin/modules', async (route) => {
      const real = await (await route.fetch()).json()
      await route.fulfill({ json: real.map((m: { id: string }) => (m.id === 'livetv.iptv' ? { ...m, state: 'error', state_detail: 'Liste injoignable' } : m)) })
    })
    await page.goto('/admin/modules')
    // Its tile says it in words, beside the colour of its ring.
    const tile = page.getByRole('listitem').filter({ has: page.getByRole('button', { name: /^Listes IPTV/ }) })
    await expect(tile.getByText('En erreur')).toBeVisible()
  })
})

test('une tuile se lit d’un trait : son nom et son état, puis ce qu’il fait ; le mur dit combien il en montre', async ({ page }) => {
  await allOff(page)
  await page.goto('/admin/modules')
  const row = page.getByRole('button', { name: 'Téléchargements, désactivé' })
  await expect(row).toBeVisible()
  await expect(row).toHaveAccessibleDescription(/Ajoutez un lien/)
  // A status to know, on the wall too.
  const tile = page.getByRole('listitem').filter({ has: row })
  await expect(tile.getByText('Expérimental')).toBeVisible()
  // Searching is heard as well as seen.
  await page.getByRole('searchbox', { name: 'Rechercher un module' }).fill('freebox')
  await expect(page.getByText('1 module', { exact: true })).toBeAttached()
  // A filter that would show nothing is greyed and skipped by the arrows.
  await page.getByRole('searchbox', { name: 'Rechercher un module' }).fill('')
  await expect(page.getByRole('radio', { name: /Actifs/ })).toHaveAttribute('aria-disabled', 'true')
})

test.describe('en 1920 × 1080', () => {
  test.use({ viewport: { width: 1920, height: 1080 } })

  test('la fiche se lit sans traverser l’écran : un panneau de côté, qui défile seul', async ({ page }) => {
    await page.goto('/admin/modules?module=downloads')
    const panel = page.getByRole('dialog', { name: 'Téléchargements' })
    const label = panel.getByText('Téléchargements simultanés', { exact: true })
    const field = panel.getByLabel(/Téléchargements simultanés/)
    await expect(field).toBeVisible()
    const a = (await label.boundingBox())!
    const b = (await field.boundingBox())!
    // From the end of the label's column to the field: 320 px at most (1 173 before).
    expect(b.x - (a.x + a.width)).toBeLessThanOrEqual(320)
    // The panel from the right edge, the wall still behind it.
    const box = (await panel.boundingBox())!
    expect(box.width).toBeLessThanOrEqual(880)
    expect(box.x + box.width).toBeGreaterThanOrEqual(1919)
  })

  test('le filtre « À régler » ne montre que ce qui demande une main', async ({ page }) => {
    await page.route('**/api/v1/admin/modules', async (route) => {
      const real = await (await route.fetch()).json()
      await route.fulfill({ json: real.map((m: { id: string }) => (m.id === 'livetv.iptv' ? { ...m, state: 'error', state_detail: 'Liste injoignable' } : { ...m, state: 'disabled' })) })
    })
    await page.goto('/admin/modules')
    await page.getByRole('radio', { name: /À régler/ }).click()
    await expect(page.getByRole('button', { name: /^Listes IPTV/ })).toBeVisible()
    await expect(page.getByRole('button', { name: /^Téléchargements/ })).toHaveCount(0)
    // What it needs, said once, in its panel.
    await page.getByRole('button', { name: /^Listes IPTV/ }).click()
    await expect(page.getByText('Liste injoignable')).toHaveCount(1)
  })
})

test('désactiver depuis le mur le dit, et « Annuler » le rallume', async ({ page }) => {
  // On first, through its flow (as an admin would), from its tile.
  await page.goto('/admin/modules')
  await page.getByRole('switch', { name: 'Activer Listes IPTV' }).click()
  await page.getByRole('dialog').getByRole('button', { name: /^Activer/ }).click()
  await page.keyboard.press('Escape')
  const row = page.getByRole('listitem').filter({ has: page.getByRole('button', { name: /^Listes IPTV/ }) })
  await row.getByRole('switch', { name: 'Désactiver Listes IPTV' }).click()
  const notice = page.getByRole('status').filter({ hasText: 'Listes IPTV désactivé' })
  await expect(notice).toBeVisible()
  await notice.getByRole('button', { name: 'Annuler' }).click()
  await expect(row.getByRole('switch', { name: 'Désactiver Listes IPTV' })).toBeVisible()
  // Off again, for the other tests.
  await row.getByRole('switch', { name: 'Désactiver Listes IPTV' }).click()
  await expect(row.getByRole('switch', { name: 'Activer Listes IPTV' })).toBeVisible()
})

test('une recherche sans résultat le dit, avec de quoi revenir à tout', async ({ page }) => {
  await page.goto('/admin/modules')
  await page.getByRole('searchbox', { name: 'Rechercher un module' }).fill('zzz')
  await expect(page.getByText('Aucun module trouvé')).toBeVisible()
  await expect(page.getByText(/Aucun module ne correspond à «.zzz.»/)).toBeVisible()
  await page.getByRole('button', { name: 'Effacer la recherche' }).click()
  await expect(page.getByRole('searchbox', { name: 'Rechercher un module' })).toHaveValue('')
  await expect(page.getByRole('button', { name: /^Téléchargements/ })).toBeVisible()
})

test('installer le dit, avec de quoi ouvrir le module ; désinstaller passe au suivant, focus compris', async ({ page }) => {
  const offer = { source: 'official', source_name: 'ProtoFlix', official: true, id: 'x.fanart', name: 'Fanart.tv', description: 'Logos et fonds.', category: 'metadata', version: '1.0.0', sequence: 1, size: 2_000_000, network: [], capabilities_digest: 'x', added_capabilities: [], update: false }
  let installed = false
  await page.route('**/api/v1/admin/module-store', (route) =>
    route.fulfill({ json: { confinement: { files: true }, checked_at: new Date().toISOString(), sources: [{ id: 'official', name: 'ProtoFlix', url: 'https://modules.protoflix.club', official: true }], offers: [installed ? { ...offer, installed_version: '1.0.0' } : offer] } }),
  )
  await page.route('**/api/v1/admin/module-store/install', (route) => {
    installed = true
    return route.fulfill({ status: 200, json: {} })
  })
  await page.route('**/api/v1/admin/modules', async (route) => {
    const real = await (await route.fetch()).json()
    const mine = { id: 'x.fanart', name: 'Fanart.tv', description: 'Logos et fonds.', category: 'metadata', support: 'validated', state: 'disabled', state_detail: null, requires: [], settings: [], capabilities: {}, installation: { version: '1.0.0', source: 'official', source_name: 'ProtoFlix', official: true } }
    await route.fulfill({ json: installed ? [...real, mine] : real })
  })
  await page.route('**/api/v1/admin/modules/x.fanart/purge', (route) => {
    installed = false
    return route.fulfill({ status: 204 })
  })

  // Nothing is installed from the wall: its panel first, what it may do, then the yes.
  await page.goto('/admin/modules?vue=catalogue')
  await page.getByRole('button', { name: /^Fanart\.tv/ }).click()
  await page.getByRole('dialog', { name: 'Fanart.tv' }).getByRole('button', { name: 'Installer' }).click()
  const notice = page.getByRole('status').filter({ hasText: 'Fanart.tv installé' })
  await expect(notice).toBeVisible()
  await notice.getByRole('button', { name: 'Ouvrir' }).click()
  await expect(page.getByRole('heading', { level: 2, name: 'Fanart.tv' })).toBeVisible()

  await page.getByRole('button', { name: 'Désinstaller…' }).click()
  await page.getByLabel('J’ai compris : cette action ne peut pas être annulée.').check()
  await page.getByRole('button', { name: 'Désinstaller définitivement' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Fanart.tv désinstallé' })).toBeVisible()
  await expect(page.getByRole('button', { name: /^Fanart\.tv/ })).toHaveCount(0)
  // Its panel closes, and the focus is on a tile of the wall, not lost on the page.
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.locator(':focus')).toHaveAttribute('data-row')
})
