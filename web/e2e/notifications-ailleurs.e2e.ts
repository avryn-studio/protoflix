import { createHmac } from 'node:crypto'
import { createServer } from 'node:http'
import type { IncomingHttpHeaders, Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'

/*
 * Notifications outside ProtoFlix (ADR 0034) on a real server: an administrator
 * adds a webhook and an ntfy topic, tries them, sees a refused one set aside
 * and brings it back. The services are fakes on this machine: nothing leaves it.
 */

type Hit = { path: string; headers: IncomingHttpHeaders; body: string }
const hits: Hit[] = []
let fake: Server
let origin = ''
let answer = 200

test.beforeAll(async () => {
  fake = createServer((rq, rs) => {
    let body = ''
    rq.on('data', (c: Buffer) => (body += c.toString('utf8')))
    rq.on('end', () => {
      hits.push({ path: rq.url ?? '', headers: rq.headers, body })
      rs.writeHead(answer).end()
    })
  })
  await new Promise<void>((done) => fake.listen(0, '127.0.0.1', done))
  origin = `http://127.0.0.1:${(fake.address() as AddressInfo).port}`
})

test.afterAll(async () => {
  await new Promise((done) => fake.close(done))
})

const sizes = [
  { width: 1280, height: 800 },
  { width: 390, height: 844 },
]

/** Nothing sticks out sideways. */
const fits = async (page: Page) => expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)

for (const viewport of sizes) {
  test(`notifications ailleurs à ${viewport.width} px`, async ({ page }, info) => {
    hits.length = 0
    answer = 200
    await page.setViewportSize(viewport)
    const shot = async (name: string) => {
      await fits(page)
      // Past the pill's slide and the buttons' fades.
      await page.waitForTimeout(400)
      await page.screenshot({ path: info.outputPath(`${name}.png`), fullPage: true })
    }

    await page.goto('/admin/serveur')
    const link = page.getByRole('link', { name: /^Notifications ailleurs/ })
    await link.scrollIntoViewIfNeeded()
    await shot('0-serveur')
    await link.click()
    await expect(page.getByRole('heading', { name: 'Notifications ailleurs' })).toBeVisible()

    // The four services in turn.
    for (const service of ['Discord', 'Telegram', 'ntfy', 'Webhook']) {
      await page.getByText(service, { exact: true }).first().click()
      await shot(`1-formulaire-${service.toLowerCase()}`)
    }

    // A home address is refused until the administrator says it is one.
    await page.getByLabel('Nom', { exact: true }).fill('Home Assistant')
    await page.getByLabel('Adresse', { exact: true }).fill(`${origin}/api/webhook/essai`)
    const form = page.locator('form').filter({ hasText: 'Ce qui est envoyé' })
    await form.getByRole('button', { name: 'Ajouter une destination' }).click()
    await expect(form.getByText('Une adresse en http n’est acceptée que sur le réseau de la maison.')).toBeVisible()
    await shot('2-adresse-refusee')
    await page.getByText('Cette adresse est sur le réseau de la maison').click()
    await form.getByRole('button', { name: 'Ajouter une destination' }).click()

    // The signing secret, once.
    const code = page.locator('code')
    await expect(code).toHaveText(/^pfwh_/)
    const secret = await code.innerText()
    await shot('3-secret')
    await page.getByRole('button', { name: 'C’est noté' }).click()
    await expect(code).toHaveCount(0)

    // A trial arrives, signed.
    await page.getByRole('button', { name: 'Envoyer un essai à « Home Assistant »' }).click()
    await expect.poll(() => hits.length).toBe(1)
    const h = hits[0]
    expect(h.path).toBe('/api/webhook/essai')
    const stamp = String(h.headers['x-protoflix-timestamp'])
    expect(h.headers['x-protoflix-signature'] === `sha256=${createHmac('sha256', secret).update(`${stamp}.${h.body}`).digest('hex')}`).toBe(true)
    await expect(page.getByText('Essai envoyé à « Home Assistant ».')).toBeVisible()
    await shot('4-essai')

    // Reloaded: the address is nowhere on the page, nor in the answers.
    const listed = page.waitForResponse((r) => r.url().endsWith('/admin/notification-destinations') && r.request().method() === 'GET')
    await page.reload()
    const text = await (await listed).text()
    expect(text.includes(origin) || text.includes(secret)).toBe(false)

    // A second one, ntfy, whose server refuses.
    await page.getByRole('button', { name: 'Ajouter une destination' }).click()
    await page.getByText('ntfy', { exact: true }).last().click()
    await page.getByLabel('Nom', { exact: true }).fill('Téléphone')
    await page.getByLabel('Adresse et sujet').fill(`${origin}/protoflix-essai`)
    await page.getByText('Cette adresse est sur le réseau de la maison').click()
    await form.getByRole('button', { name: 'Ajouter une destination' }).click()
    const phone = page.getByRole('listitem').filter({ hasText: 'Téléphone' })
    await expect(phone).toBeVisible()
    answer = 403
    await phone.getByRole('button', { name: /Envoyer un essai/ }).click()
    await expect(page.getByText(/L’essai vers «\sTéléphone\s» n’est pas arrivé/)).toBeVisible()
    await shot('5-essai-refuse')

    // Changing one: nothing typed before comes back.
    answer = 200
    await phone.getByRole('button', { name: /Modifier/ }).click()
    await expect(phone.getByLabel('Adresse et sujet')).toHaveValue('')
    await shot('6-modifier')
    await phone.getByRole('button', { name: 'Annuler' }).click()

    // Set aside by the server (five tries and half an hour in real life): the list says so.
    await page.route('**/admin/notification-destinations', async (route) => {
      const res = await route.fetch()
      const json = (await res.json()) as { destinations: { name: string; state: string; error: string }[] }
      for (const d of json.destinations) if (d.name === 'Téléphone') Object.assign(d, { state: 'set_aside', error: 'unauthorized', error_at: new Date().toISOString() })
      await route.fulfill({ response: res, json })
    })
    await page.reload()
    await expect(page.getByText('Mise de côté', { exact: true })).toBeVisible()
    await shot('7-mise-de-cote')
    await page.unroute('**/admin/notification-destinations')
    await page.reload()

    // Both removed, for the next width.
    for (const name of ['Téléphone', 'Home Assistant']) {
      const row = page.getByRole('listitem').filter({ hasText: name })
      await row.getByRole('button', { name: /^Retirer «/ }).click()
      if (name === 'Téléphone') await shot('8-retirer')
      await row.getByRole('button', { name: 'Retirer', exact: true }).click()
      await expect(row).toHaveCount(0)
    }
  })
}
