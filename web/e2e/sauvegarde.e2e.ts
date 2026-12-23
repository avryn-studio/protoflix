import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, readdirSync, rmSync } from 'node:fs'
import { createServer } from 'node:http'
import type { Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, request, test } from '@playwright/test'
import type { BrowserContextOptions, Page } from '@playwright/test'
import { BASE_URL, STATE, STATE_DIR } from './env.ts'

/*
 * The off-site backup (ADR 0070), as an administrator sets it up: the key
 * kept in a file, a folder and an S3 storage (a fake one, here), a backup,
 * then the file checked with the key by the command.
 */

const password = `Essai-${Date.now()}-sauvegarde`
let session: BrowserContextOptions['storageState']
let bucket: Server
let secretsSeen = ''
const objects = new Map<string, Buffer>()
let refusing = false

test.describe.configure({ mode: 'serial' })

test.beforeAll(async () => {
  // An administrator whose password is known here.
  const admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: { Origin: BASE_URL } })
  const csrf = (await admin.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const inv = await admin.post('/api/v1/invitations', {
    headers: { 'X-CSRF-Token': csrf },
    data: { role: 'admin', password: process.env.E2E_ADMIN_PASSWORD, policy: { all_libraries: true, library_ids: [], age_limit: 'none', remote_access: true, remote_max_quality: 'original', quick_code_allowed: false, private_quota_bytes: 0, downloads_allowed: false } },
  })
  expect(inv.status(), await inv.text()).toBe(201)
  const code = ((await inv.json()) as { code: string }).code
  await admin.dispose()
  const guest = await request.newContext({ baseURL: BASE_URL, storageState: { cookies: [], origins: [] }, extraHTTPHeaders: { Origin: BASE_URL } })
  await guest.get(`/api/v1/invitations/by-code/${encodeURIComponent(code)}`)
  const token = (await guest.storageState()).cookies.find((c) => c.name.endsWith('protoflix_csrf'))?.value ?? ''
  const res = await guest.post(`/api/v1/invitations/by-code/${encodeURIComponent(code)}/accept`, {
    headers: { 'X-CSRF-Token': token },
    data: { email: `sauvegarde-${Date.now()}@protoflix.test`, password, display_name: 'Camille', locale: 'fr', device: { name: 'Playwright', client: 'protoflix-web' } },
  })
  expect(res.status(), await res.text()).toBe(201)
  session = await guest.storageState()
  await guest.dispose()

  bucket = createServer((req, res) => {
    const parts: Buffer[] = []
    req.on('data', (b: Buffer) => parts.push(b))
    req.on('end', () => {
      const url = new URL(req.url ?? '', 'http://x')
      const key = decodeURIComponent(url.pathname.replace('/coffre/', ''))
      if (refusing) return void res.writeHead(403).end('<Error><Code>AccessDenied</Code></Error>')
      if (req.method === 'PUT') objects.set(key, Buffer.concat(parts))
      else if (req.method === 'DELETE') objects.delete(key)
      else {
        const keys = [...objects].filter(([k]) => k.startsWith(url.searchParams.get('prefix') ?? ''))
        return void res.end(`<ListBucketResult>${keys.map(([k, b]) => `<Contents><Key>${k}</Key><Size>${b.length}</Size></Contents>`).join('')}</ListBucketResult>`)
      }
      res.end()
    })
  })
  await new Promise<void>((done) => bucket.listen(0, '127.0.0.1', done))
})

test.afterAll(() => void bucket?.close())

const shot = (page: Page, name: string) => page.screenshot({ path: `test-results/sauvegarde-${name}.png`, fullPage: true })

/** Nothing sticks out sideways. */
const fits = async (page: Page) => expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)

test('la clé, un dossier, un stockage S3, une sauvegarde, puis la copie vérifiée par la commande', async ({ browser }) => {
  const dir = mkdtempSync(join(tmpdir(), 'protoflix-sauvegarde-'))
  const context = await browser.newContext({ storageState: session, viewport: { width: 1280, height: 800 }, acceptDownloads: true })
  try {
    const page = await context.newPage()
    page.on('response', async (r) => {
      if (r.url().includes('/admin/backup')) secretsSeen += await r.text().catch(() => '')
    })
    await page.goto('/admin/serveur/sauvegarde')
    await expect(page.getByText('Rien n’est sauvegardé hors du serveur.')).toBeVisible()
    await expect(page.getByText('ne sont pas sauvegardés')).toBeVisible()
    await shot(page, 'fr-1280-vide')
    await page.setViewportSize({ width: 390, height: 844 })
    await fits(page)
    await page.getByRole('button', { name: 'Créer la clé' }).click()
    const key = (await page.locator('code[aria-label="Clé de récupération"]').textContent())!
    await fits(page)
    await page.setViewportSize({ width: 1280, height: 800 })
    const [saved] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Enregistrer' }).click()])
    const keyFile = join(dir, 'cle.txt')
    await saved.saveAs(keyFile)
    expect(readFileSync(keyFile, 'utf8')).toContain(key)
    await page.getByLabel('Dernier groupe de la clé').fill(key.slice(-4))
    await page.getByLabel('Votre mot de passe').fill('pas le bon mot de passe')
    await page.getByRole('button', { name: 'Utiliser cette clé' }).click()
    await expect(page.getByText('Mot de passe incorrect.')).toBeVisible()
    await page.getByLabel('Votre mot de passe').fill(password)
    await page.getByRole('button', { name: 'Utiliser cette clé' }).click()
    await expect(page.getByText('La clé est prête.')).toBeVisible()

    // A folder, typed; then the storage, refused once.
    const vault = mkdtempSync(join(dir, 'disque-'))
    await page.getByRole('button', { name: 'Ajouter une destination' }).click()
    await page.getByRole('button', { name: 'Saisir' }).click()
    await page.getByRole('textbox', { name: 'Chemin' }).fill(vault)
    await page.getByRole('textbox', { name: 'Chemin' }).press('Enter')
    await shot(page, 'fr-1280-dossier')
    await page.setViewportSize({ width: 390, height: 844 })
    await fits(page)
    await shot(page, 'fr-390-dossier')
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.getByLabel('Votre mot de passe').fill(password)
    await page.getByRole('button', { name: 'Tester et enregistrer' }).click()
    await expect(page.getByRole('listitem').filter({ hasText: vault })).toBeVisible()

    await page.getByRole('button', { name: 'Ajouter une destination' }).click()
    await page.getByRole('radio', { name: 'Stockage S3' }).click()
    await page.getByLabel('Adresse du stockage').fill(`http://127.0.0.1:${(bucket.address() as AddressInfo).port}`)
    await page.getByLabel('Bucket', { exact: true }).fill('coffre')
    await page.getByLabel('Dossier dans le bucket').fill('maison')
    await page.getByLabel('Clé d’accès').fill('ACCES-ESSAI')
    await page.getByLabel('Clé secrète').fill('secret-pour-essai')
    await page.getByLabel('Votre mot de passe').fill(password)
    refusing = true
    await page.getByRole('button', { name: 'Tester et enregistrer' }).click()
    await expect(page.getByText('Le stockage refuse ces clés')).toBeVisible()
    await shot(page, 'fr-1280-s3-refuse')
    await page.setViewportSize({ width: 390, height: 844 })
    await fits(page)
    await shot(page, 'fr-390-s3-refuse')
    await page.setViewportSize({ width: 1280, height: 800 })
    refusing = false
    await page.getByRole('button', { name: 'Tester et enregistrer' }).click()
    await expect(page.getByText('coffre/maison')).toBeVisible()

    await page.getByRole('button', { name: 'Sauvegarder maintenant' }).click()
    await expect(page.getByText('Tout est sauvegardé.')).toBeVisible({ timeout: 60_000 })
    await expect(page.getByText('1 copie sur 7')).toHaveCount(2)
    await shot(page, 'fr-1280-fait')
    await page.setViewportSize({ width: 390, height: 844 })
    await fits(page)
    await shot(page, 'fr-390-fait')

    // The same bytes in both places, that the kept key opens.
    const names = readdirSync(vault).filter((n) => n.endsWith('.pfbackup'))
    expect(names).toHaveLength(1)
    expect(objects.get(`maison/${names[0]}`)?.equals(readFileSync(join(vault, names[0])))).toBe(true)
    const bin = process.env.E2E_SERVER_BIN ?? join(STATE_DIR, process.platform === 'win32' ? 'protoflix.exe' : 'protoflix')
    expect(execFileSync(bin, ['backup', 'verify', '-key-file', keyFile, join(vault, names[0])], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] })).toContain(': ok')

    // A disk unplugged: the page says so, the storage is served.
    rmSync(vault, { recursive: true })
    await page.getByRole('button', { name: 'Sauvegarder maintenant' }).click()
    await expect(page.getByText('La dernière sauvegarde a échoué vers une destination.')).toBeVisible({ timeout: 60_000 })
    await expect(page.getByText('Le disque ou le partage n’est pas là')).toBeVisible()
    await shot(page, 'fr-390-echec')

    // The key kept is the right one.
    await page.getByRole('button', { name: 'Vérifier ma clé' }).click()
    await page.getByLabel('Clé de récupération', { exact: true }).and(page.getByRole('textbox')).fill(key.toLowerCase())
    await page.getByRole('button', { name: 'Vérifier', exact: true }).click()
    await expect(page.getByText('C’est la bonne clé')).toBeVisible()

    // In English.
    await page.goto('/compte')
    await page.getByRole('radiogroup', { name: 'Langue' }).getByRole('radio', { name: 'English' }).click()
    await expect(page.getByRole('heading', { name: 'My account' })).toBeVisible()
    await page.goto('/admin/serveur/sauvegarde')
    await expect(page.getByRole('heading', { name: 'Off-site backup' })).toBeVisible()
    await expect(page.getByText('The disk or share is not there')).toBeVisible()
    await fits(page)
    await shot(page, 'en-390')
    await page.getByRole('button', { name: 'Replace the key' }).click()
    await shot(page, 'en-390-cle')
    await page.setViewportSize({ width: 1280, height: 800 })
    await fits(page)
    await shot(page, 'en-1280-cle')

    for (const secret of [key, 'secret-pour-essai', password]) expect(secretsSeen).not.toContain(secret)
    expect(secretsSeen).toContain('coffre')
  } finally {
    await context.close()
    rmSync(dir, { recursive: true, force: true })
  }
})
