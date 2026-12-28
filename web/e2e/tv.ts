import { randomBytes } from 'node:crypto'
import { request } from '@playwright/test'
import type { APIRequestContext, BrowserContext } from '@playwright/test'
import { API_PORT, BASE_URL, STATE } from './env.ts'

/*
 * A TV for the tests (ADR 0044): signed in to the run's server, it announces
 * itself, hears commands on the event stream and obeys, as the TV app does.
 * It plays nothing: its film is a position that moves with the clock.
 */

const ORIGIN = { Origin: BASE_URL }
const csrfOf = async (c: APIRequestContext) => (await c.storageState()).cookies.find((x) => x.name.endsWith('protoflix_csrf'))?.value ?? ''

export type Person = { email: string; password: string; name: string }

/** A new account, made through an invitation; it lives for the run. */
export async function invite(name: string, locale = 'fr'): Promise<Person> {
  const admin = await request.newContext({ baseURL: BASE_URL, storageState: STATE, extraHTTPHeaders: ORIGIN })
  const inv = await admin.post('/api/v1/invitations', {
    headers: { 'X-CSRF-Token': await csrfOf(admin) },
    data: {
      role: 'adult',
      policy: { all_libraries: true, library_ids: [], age_limit: 'none', remote_access: true, remote_max_quality: 'original', quick_code_allowed: false, private_quota_bytes: 0, downloads_allowed: false },
    },
  })
  if (inv.status() !== 201) throw new Error(`e2e: invitation answered ${inv.status()}: ${await inv.text()}`)
  const { code } = (await inv.json()) as { code: string }
  await admin.dispose()
  const who = { email: `${randomBytes(5).toString('hex')}@protoflix.test`, password: randomBytes(12).toString('base64url'), name }
  const guest = await request.newContext({ baseURL: BASE_URL, storageState: { cookies: [], origins: [] }, extraHTTPHeaders: ORIGIN })
  const res = await guest.post(`/api/v1/invitations/by-code/${code}/accept`, {
    data: { email: who.email, password: who.password, display_name: name, locale, device: { name: 'Invitation', client: 'protoflix-web' }, session_mode: 'cookie' },
  })
  if (res.status() !== 201) throw new Error(`e2e: account answered ${res.status()}: ${await res.text()}`)
  await guest.dispose()
  return who
}

/** Signs a device in (a browser's context, or a TV's). */
export async function signIn(c: APIRequestContext, who: Person, device: string, client = 'protoflix-web') {
  const res = await c.post('/api/v1/auth/login', { headers: ORIGIN, data: { email: who.email, password: who.password, device: { name: device, client }, session_mode: 'cookie' } })
  if (!res.ok()) throw new Error(`e2e: sign-in answered ${res.status()}: ${await res.text()}`)
}
export const signInBrowser = (c: BrowserContext, who: Person) => signIn(c.request, who, 'Chrome')

export type Command = { id: string; pass?: string; as?: string; type: string; item_id?: string; parent_id?: string; up_next?: boolean; position_ms?: number; delta_ms?: number; track?: string; level?: number; step?: string; from: { account_name: string; device_name: string } }
type Track = { id: string; label: string; selected: boolean }

export class FakeTv {
  heard: Command[] = []
  requests: { id: string; from: { account_name: string } }[] = []
  /** obey: as the app; closed: cannot open; mute: hears and says nothing (frozen, or cut from the network). */
  mode: 'obey' | 'closed' | 'asleep' | 'mute' = 'obey'
  /** The app as of claude/diffusion-tv: tells what it received, and takes passes. */
  recent = false
  /** Its screen is off, and it says so. */
  sleeping = false
  /** Time from « play » to the film on screen. */
  opening = 400
  film: null | { id: string; title: string; subtitle?: string; at: number; since: number; playing: boolean; next: boolean } = null
  audio: Track[] = [
    { id: 'a1', label: 'Français · 5.1', selected: true },
    { id: 'a2', label: 'English · 5.1', selected: false },
  ]
  subtitles: Track[] = [
    { id: 'off', label: 'Désactivés', selected: true },
    { id: 's1', label: 'Français', selected: false },
  ]
  volume = 40
  muted = false
  private controller?: string
  private error?: string
  private timer?: ReturnType<typeof setInterval>
  private stop = new AbortController()

  private api: APIRequestContext
  private titles: Record<string, string>

  private constructor(api: APIRequestContext, titles: Record<string, string>) {
    this.api = api
    this.titles = titles
  }

  static async open(who: Person, name: string, titles: Record<string, string>) {
    const api = await request.newContext({ baseURL: BASE_URL, storageState: { cookies: [], origins: [] }, extraHTTPHeaders: ORIGIN })
    await signIn(api, who, name, 'androidtv')
    const tv = new FakeTv(api, titles)
    await tv.listen()
    await tv.announce()
    tv.timer = setInterval(() => void tv.announce(), 5_000)
    return tv
  }

  private position() {
    const f = this.film
    return !f ? 0 : Math.max(0, Math.min(5_400_000, f.at + (f.playing ? Date.now() - f.since : 0)))
  }

  async announce() {
    if (this.mode === 'mute' || this.stop.signal.aborted) return
    const f = this.film
    const state = {
      screen: f ? 'player' : 'home',
      ...(f && { item_id: f.id, title: f.title, subtitle: f.subtitle, playing: f.playing, position_ms: this.position(), duration_ms: 5_400_000, audio: this.audio, subtitles: this.subtitles, can_next: f.next }),
      volume: this.volume,
      muted: this.muted,
      controller: this.controller,
      error: this.error,
      ...(this.recent && { passes: true, front: !this.sleeping, asleep: this.sleeping, last_command: this.heard.at(-1)?.id }),
    }
    this.error = undefined
    await this.api.put('/api/v1/remote/devices/current', { headers: { 'X-CSRF-Token': await csrfOf(this.api) }, data: { can_launch: true, state } }).catch(() => undefined)
  }

  /** Answers the account that asks, as the question on the TV does. */
  async answer(accept: boolean) {
    const r = this.requests.shift()
    if (!r) throw new Error('e2e: nobody asked')
    await this.api.post(`/api/v1/remote/requests/${r.id}`, { headers: { 'X-CSRF-Token': await csrfOf(this.api) }, data: { accept } })
  }

  /** Switched off properly: the server is told. */
  async leave() {
    if (this.stop.signal.aborted) return
    clearInterval(this.timer)
    this.stop.abort()
    await this.api.delete('/api/v1/remote/devices/current', { headers: { 'X-CSRF-Token': await csrfOf(this.api) } }).catch(() => undefined)
    await this.api.dispose()
  }

  private async listen() {
    const cookie = (await this.api.storageState()).cookies.map((c) => `${c.name}=${c.value}`).join('; ')
    const res = await fetch(`http://127.0.0.1:${API_PORT}/api/v1/events?topics=remote`, { headers: { Cookie: cookie, Accept: 'text/event-stream' }, signal: this.stop.signal })
    if (!res.ok || !res.body) throw new Error(`e2e: events answered ${res.status}`)
    const body = res.body
    void (async () => {
      const decoder = new TextDecoder()
      let text = ''
      for await (const part of body) {
        text += decoder.decode(part as Uint8Array, { stream: true }).replaceAll('\r', '')
        for (let end = text.indexOf('\n\n'); end >= 0; end = text.indexOf('\n\n')) {
          const block = text.slice(0, end).split('\n')
          text = text.slice(end + 2)
          const type = block.find((l) => l.startsWith('event:'))?.slice(6).trim()
          const data = block.filter((l) => l.startsWith('data:')).map((l) => l.slice(5)).join('\n')
          if (type === 'remote.command') this.obey(JSON.parse(data) as Command)
          if (type === 'remote.request') this.requests.push(JSON.parse(data) as FakeTv['requests'][number])
        }
      }
    })().catch(() => undefined)
  }

  private obey(c: Command) {
    this.heard.push(c)
    if (this.mode === 'mute') return
    this.controller = `${c.from.account_name} · ${c.from.device_name}`
    const at = this.position()
    const f = this.film
    const move = (ms: number) => f && Object.assign(f, { at: ms, since: Date.now() })
    if (c.type === 'play') {
      if (this.mode !== 'obey') this.error = this.mode === 'closed' ? 'cannot_launch' : 'screen_saver'
      else
        setTimeout(() => {
          this.film = { id: c.item_id!, title: this.titles[c.item_id!] ?? '?', at: c.position_ms ?? 0, since: Date.now(), playing: true, next: true }
          void this.announce()
        }, this.opening)
    } else if (c.type === 'pause' && f) {
      move(at)
      f.playing = false
    } else if (c.type === 'resume' && f) {
      move(at)
      f.playing = true
    } else if (c.type === 'seek') move(c.position_ms ?? at + (c.delta_ms ?? 0))
    else if (c.type === 'next' && f) Object.assign(f, { title: 'Épisode suivant', next: false, at: 0, since: Date.now() })
    else if (c.type === 'stop') this.film = null
    else if (c.type === 'audio') this.audio = this.audio.map((x) => ({ ...x, selected: x.id === c.track }))
    else if (c.type === 'subtitles') this.subtitles = this.subtitles.map((x) => ({ ...x, selected: x.id === c.track }))
    else if (c.type === 'volume') {
      if (c.level !== undefined) this.volume = c.level
      else this.muted = c.step === 'mute'
    }
    void this.announce()
  }
}
