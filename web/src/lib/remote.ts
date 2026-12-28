import { useSyncExternalStore } from 'react'
import { api, ApiError } from './api'
import { onAccountLeft } from './accountTraces'
import { device, useServerSession } from './serverSession'
import { invalidate, peek, put, RELOAD, resource, useResourceIf } from '../api/store'

/*
 * « Lire sur… » and the TV's remote, from this browser (ADR 0044). The
 * browser never speaks to the TV: commands go to the server, which relays
 * them, and what the TV shows comes back as `remote.state`.
 *
 * Two things live here: the TVs the server knows (a resource), and what this
 * tab asked of one of them: choosing, waiting for its agreement, opening,
 * failed. The second one is kept for the tab, so that a reload comes back to it.
 */

/* ---------- What a TV says of itself ---------- */

export type RemoteTrack = { id: string; label: string; selected: boolean }

export type RemoteState = {
  screen: 'home' | 'title' | 'player' | 'live' | 'music' | 'other'
  itemId?: string
  title?: string
  subtitle?: string
  image?: string
  playing: boolean
  positionMs?: number
  durationMs?: number
  audio: RemoteTrack[]
  subtitles: RemoteTrack[]
  volume?: number
  muted: boolean
  canNext: boolean
  canPrevious: boolean
  controller?: string
  error?: string
  /** The last command the TV received; only a TV that says `passes` tells it. */
  lastCommand?: string
  /** A recent TV: it tells what it received, and can play as another account. */
  passes: boolean
  /** ProtoFlix is on its screen; undefined: an older TV, not known. */
  front?: boolean
  /** Its screen is off, though it still answers. */
  asleep: boolean
}

export type Target = {
  id: string
  name: string
  account: string
  sameAccount: boolean
  allowed: boolean
  canLaunch: boolean
  /** It can play with this account, keeping its own signed in. */
  asMe: boolean
  /** Another account's TV, whose own next episode the server can choose. */
  upNext: boolean
  /** Paired with the server, which turns it on and opens ProtoFlix there when a title is sent. */
  paired: boolean
  /** Known, but off or disconnected. */
  offline: boolean
  seenAt: string
  state?: RemoteState
  /** When this browser heard it (its own clock: a TV's drifts). */
  heard: number
  /** When `state.positionMs` was true: when it was heard, or the moment of a command drawn ahead. */
  anchor: number
}

const SCREENS = ['home', 'title', 'player', 'live', 'music', 'other'] as const
const text = (v: unknown) => (typeof v === 'string' && v ? v : undefined)
const count = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? v : undefined)

const tracks = (v: unknown): RemoteTrack[] =>
  Array.isArray(v)
    ? v.flatMap((x: Record<string, unknown> | null) => (x && text(x.id) ? [{ id: x.id as string, label: text(x.label) ?? (x.id as string), selected: x.selected === true }] : []))
    : []

/**
 * The server relays a TV's state without reading it: any device may have
 * written it. Only known fields of the right kind are kept, and a picture
 * only from this server.
 */
export function readState(raw: unknown): RemoteState | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const s = raw as Record<string, unknown>
  const image = text(s.image)
  return {
    screen: SCREENS.find((x) => x === s.screen) ?? 'other',
    itemId: text(s.item_id),
    title: text(s.title),
    subtitle: text(s.subtitle),
    image: image && /^\/(?![/\\])/.test(image) ? image : undefined,
    playing: s.playing === true,
    positionMs: count(s.position_ms),
    durationMs: count(s.duration_ms) || undefined,
    audio: tracks(s.audio),
    subtitles: tracks(s.subtitles),
    volume: count(s.volume),
    muted: s.muted === true,
    canNext: s.can_next === true,
    canPrevious: s.can_previous === true,
    controller: text(s.controller),
    error: text(s.error),
    lastCommand: text(s.last_command),
    passes: s.passes === true,
    front: typeof s.front === 'boolean' ? s.front : undefined,
    asleep: s.asleep === true,
  }
}

export function readTarget(raw: unknown, now = Date.now()): Target | undefined {
  const r = raw as Record<string, unknown> | null
  const id = text(r?.device_id)
  if (!r || !id) return undefined
  return {
    id,
    name: text(r.name) ?? id,
    account: text(r.account_name) ?? '',
    sameAccount: r.same_account === true,
    allowed: r.allowed === true,
    canLaunch: r.can_launch === true,
    asMe: r.as_me === true,
    upNext: r.up_next === true,
    paired: r.system === 'paired',
    offline: r.offline === true,
    seenAt: text(r.seen_at) ?? '',
    state: r.allowed === true ? readState(r.state) : undefined,
    heard: now,
    anchor: now,
  }
}

/** Something is on: a film, a channel or music, paused or not. */
export const isOn = (s: RemoteState | undefined) => s?.screen === 'player' || s?.screen === 'live' || s?.screen === 'music'

/** A TV that plays announces itself every 5 s: past this, what it shows is no longer known. */
export const SILENT_MS = 20_000
export const isSilent = (x: Target, now: number) => !!x.state?.playing && now - x.heard > SILENT_MS

/** Where the film is now: the last position heard, moved on while it plays, but not for a TV gone silent. */
export function positionOf(x: Target, now: number): number {
  const s = x.state
  if (!s || s.positionMs === undefined) return 0
  const since = s.playing ? Math.max(0, Math.min(now, x.heard + SILENT_MS) - x.anchor) : 0
  return Math.min(s.positionMs + since, s.durationMs ?? Infinity)
}

/* ---------- The TVs the server knows ---------- */

// i18n-ignore: API paths
const DEVICES = '/api/v1/remote/devices'

/**
 * Those that answer first, then those this account may drive. A TV signed in
 * or installed again is a new device: the former one, off for ever, is not
 * shown beside it.
 */
export function sorted(list: Target[]): Target[] {
  const ranked = list.slice().sort((a, b) => Number(a.offline) - Number(b.offline) || Number(b.allowed) - Number(a.allowed) || a.name.localeCompare(b.name))
  const same = (a: Target, b: Target) => a.name === b.name && a.account === b.account
  return ranked.filter((x, i) => !x.offline || ranked.findIndex((y) => same(x, y)) === i)
}

export const remoteResource = resource<[], Target[]>({
  name: 'remote.devices',
  fetch: async (_args, signal) => {
    // known: those that are off too, where the server can tell; an older one ignores it.
    const raw = await api<unknown>(`${DEVICES}?known=true`, { signal })
    const before: Target[] = peek(remoteResource) ?? []
    const list = (Array.isArray(raw) ? raw : []).flatMap((r) => {
      const x = readTarget(r)
      if (!x) return []
      // Read again without news from the TV: its position keeps counting from when it was heard.
      const old = before.find((b) => b.id === x.id)
      return [old && old.seenAt === x.seenAt ? { ...x, heard: old.heard, anchor: old.heard } : x]
    })
    // Once the list is in place, what this tab waits for may already be there (a reload).
    setTimeout(() => list.forEach(heard), 0)
    return sorted(list)
  },
  // Stands in for the stream when it is down.
  poll: 5_000,
  events: {
    'remote.state': (list, payload) => {
      const x = readTarget(payload)
      if (!x) return list
      // Read again: it may stay in the list, as off.
      if ((payload as { gone?: boolean }).gone) return RELOAD
      heard(x)
      return sorted([...list.filter((y) => y.id !== x.id), x])
    },
    'remote.answer': (list, payload) => {
      const a = payload as { request_id?: string; device_id?: string; accepted?: boolean } | undefined
      if (a?.device_id) answered(a.device_id, a.accepted === true)
      return list
    },
  },
})

/** The TVs, live. Undefined until the first answer, and where there is no server. */
export function useTargets() {
  const signedIn = useServerSession().state === 'signed_in'
  return useResourceIf(signedIn, remoteResource)
}

/* ---------- Commands ---------- */

export type Command =
  | { type: 'play'; item_id: string; parent_id?: string; position_ms?: number; as?: 'me'; up_next?: true }
  | { type: 'pause' | 'resume' | 'stop' | 'next' | 'previous' }
  | { type: 'seek'; position_ms: number }
  | { type: 'seek'; delta_ms: number }
  | { type: 'audio' | 'subtitles'; track: string }
  | { type: 'volume'; level: number }
  | { type: 'volume'; step: 'mute' | 'unmute' }

type Sent = { status: 'sent' | 'pending'; id: string; request_id?: string }
const post = (id: string, body: Command) => api<Sent>(`${DEVICES}/${encodeURIComponent(id)}/commands`, { method: 'POST', body })

/* ---------- What this tab asked for ---------- */

/** What « Lire sur… » offers: a film, or one episode of a series. */
export type Offer = {
  itemId: string
  /** The series of an episode: the TV goes on to the next one. */
  parentId?: string
  title: string
  subtitle?: string
  /** Sent from the player: from where it is there. Else the account it plays with knows its own place. */
  positionMs?: number
  /** A series sent without choosing the episode: a TV of another account goes on where that account is. */
  goOn?: boolean
  /** With this account's place and history, on a TV signed in to another one (Target.asMe). */
  asMe?: boolean
}

export type Problem = 'refused' | 'refused_lately' | 'no_answer' | 'closed' | 'asleep' | 'no_start' | 'silent' | 'cannot_play' | 'above_age' | 'too_old' | 'unreachable' | 'failed'

/** The episode is the TV's own: known only once it plays, so told from what was on before. */
type Elsewhere = { before?: string }

export type Step =
  | { at: 'idle' }
  | { at: 'sending' | 'waiting' | 'opening'; device: string; name: string; offer: Offer; since: number; command?: string; received?: boolean; elsewhere?: Elsewhere }
  | { at: 'failed'; device: string; name: string; offer: Offer; problem: Problem }

export type Casting = {
  /** The TV this tab drives: its bar stays while something is on there. */
  active: string | null
  step: Step
  /** What was last seen starting on the TV, counted: the player here gives way to it. */
  started: { itemId: string; n: number }
  /** The choice of a TV is open, for this title; null: to drive one, nothing to send. */
  picker: { offer: Offer | null } | null
}

/** The TV shows its question for 60 s; a little more, for the network. */
export const WAIT_MS = 65_000
/** From the command to the film on screen: the TV gives up opening ProtoFlix after 6 s, and may start from cold. */
export const OPEN_MS = 20_000

/** « Sent » is not « received »: a TV that hears a command says so within a moment. */
const ACK_MS = 3_000
const REREAD_MS = 1_500

const KEY = 'protoflix.remote' // i18n-ignore: storage key
const fresh = (): Casting => ({ active: null, step: { at: 'idle' }, started: { itemId: '', n: 0 }, picker: null })

let casting = fresh()
let account: string | null = null
let timer: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<() => void>()

function change(patch: Partial<Casting>) {
  casting = { ...casting, ...patch }
  clearTimeout(timer)
  const s = casting.step
  if (s.at === 'waiting' || s.at === 'opening') {
    const problem: Problem = s.at === 'waiting' ? 'no_answer' : 'no_start'
    const end = s.since + (s.at === 'waiting' ? WAIT_MS : OPEN_MS)
    const left = (at: number) => Math.max(0, at - Date.now())
    // A TV that tells what it receives, and told nothing: the list read once more, then said without waiting longer.
    timer =
      s.command && !s.received
        ? setTimeout(() => {
            invalidate(remoteResource)
            timer = setTimeout(() => fail('silent'), REREAD_MS)
          }, left(s.since + ACK_MS))
        : setTimeout(() => fail(problem), left(end))
  }
  try {
    // What waits for an answer and what failed are worth finding again; a command on its way is not.
    const step = s.at === 'sending' ? { at: 'idle' } : s
    if (!account || (!casting.active && step.at === 'idle')) sessionStorage.removeItem(KEY)
    else sessionStorage.setItem(KEY, JSON.stringify({ account, active: casting.active, step }))
  } catch {
    /* no storage: a reload forgets */
  }
  for (const fn of [...listeners]) fn()
}

/** The account signed in: finds again what this tab drove before a reload, if it was the same one. */
export function followRemote(id: string | null) {
  if (id === account) return
  account = id
  if (!id) return change(fresh())
  let kept: { account?: string; active?: string | null; step?: Step } = {}
  try {
    kept = JSON.parse(sessionStorage.getItem(KEY) ?? '{}') as typeof kept
  } catch {
    /* unreadable: as if nothing */
  }
  if (kept.account !== id) return change(fresh())
  const step = kept.step ?? { at: 'idle' }
  change({ ...fresh(), active: kept.active ?? null, step: step.at === 'failed' ? { at: 'idle' } : step })
}
onAccountLeft(() => change(fresh()))

export const getCasting = () => casting
export const useCasting = () =>
  useSyncExternalStore(
    (fn) => {
      listeners.add(fn)
      return () => listeners.delete(fn)
    },
    getCasting,
    getCasting,
  )

export const openPicker = (offer: Offer | null) => change({ picker: { offer }, step: casting.step.at === 'failed' ? { at: 'idle' } : casting.step })
export const closePicker = () => change({ picker: null, step: casting.step.at === 'failed' ? { at: 'idle' } : casting.step })
/** The window closed by hand: an agreement is no longer waited for; an opening goes on behind it. */
export const dismissPicker = () => (casting.step.at === 'waiting' ? change({ picker: null, step: { at: 'idle' } }) : closePicker())
/** Back to the list of TVs. What was sent is not taken back: the server has no way to. */
export const forgetStep = () => change({ step: { at: 'idle' } })
/** Drives a TV already playing, changing nothing there. */
export const drive = (id: string) => change({ active: id, picker: null, step: { at: 'idle' } })
/** Puts the remote away; the TV goes on. */
export const letGo = () => change({ active: null })

function fail(problem: Problem) {
  const s = casting.step
  if (s.at === 'idle' || s.at === 'failed') return
  change({ step: { at: 'failed', device: s.device, name: s.name, offer: s.offer, problem } })
}

const PROBLEMS: Record<string, Problem | undefined> = {
  device_unreachable: 'unreachable',
  refused: 'refused_lately',
  not_for_this_tv: 'above_age',
  tv_too_old: 'too_old',
}
/** What the TV itself says went wrong. */
const TV_ERRORS: Record<string, Problem | undefined> = { cannot_launch: 'closed', screen_saver: 'asleep', cannot_play: 'cannot_play' }

const problemOf = (e: unknown): Problem => {
  const code = e instanceof ApiError ? e.code : ''
  return PROBLEMS[code] ?? 'failed'
}

const goesOn = (offer: Offer, target: Pick<Target, 'asMe' | 'upNext'>) => !!offer.goOn && target.upNext && !(offer.asMe && target.asMe)

/** `as` and `up_next` only to a TV that takes them: an older server refuses a field it does not know. */
export function playCommand(offer: Offer, target: Pick<Target, 'asMe' | 'upNext'>): Command {
  const from = offer.positionMs
  return {
    type: 'play',
    item_id: offer.itemId,
    parent_id: offer.parentId,
    position_ms: from === undefined ? undefined : Math.max(0, Math.round(from)),
    as: offer.asMe && target.asMe ? 'me' : undefined,
    up_next: goesOn(offer, target) || undefined,
  }
}

export async function sendTo(target: Target, offer: Offer) {
  const elsewhere = goesOn(offer, target) ? { before: target.state?.itemId } : undefined
  const step = { device: target.id, name: target.name, offer, since: Date.now(), elsewhere }
  change({ step: { at: 'sending', ...step } })
  // Closed or sent elsewhere meanwhile: this answer is for nobody.
  const mine = () => casting.step.at === 'sending' && casting.step.since === step.since
  try {
    const r = await post(target.id, playCommand(offer, target))
    if (!mine()) return
    if (r.status === 'pending') change({ step: { at: 'waiting', ...step, since: Date.now() } })
    else {
      // The TV may already have said it, quicker than this answer.
      const now = peek(remoteResource)?.find((y) => y.id === target.id)?.state
      const tells = target.state?.passes === true
      change({ active: target.id, step: { at: 'opening', ...step, since: Date.now(), command: tells ? r.id : undefined, received: now?.lastCommand === r.id } })
    }
  } catch (e) {
    if (mine()) fail(problemOf(e))
  }
}

/** A TV told its state: is what was sent there? */
export function heard(x: Target) {
  const s = casting.step
  // Late is still good: a film that shows after « n’a pas démarré » clears it.
  const late = s.at === 'failed' && (s.problem === 'no_start' || s.problem === 'silent')
  // « sending » too: the TV can be quicker than the server's answer to this browser.
  if ((s.at !== 'sending' && s.at !== 'opening' && !late) || s.device !== x.id) return
  // Said before this was sent, and read again with the list: the failure of another time.
  if (x.state?.error && !late && s.at !== 'failed' && x.heard >= s.since) {
    return fail(TV_ERRORS[x.state.error] ?? 'no_start')
  }
  const there = x.state?.itemId === s.offer.itemId || (s.at !== 'failed' && !!s.elsewhere && !!x.state?.itemId && x.state.itemId !== s.elsewhere.before)
  if (x.state?.screen === 'player' && there) {
    change({ active: x.id, step: { at: 'idle' }, picker: null, started: { itemId: s.offer.itemId, n: casting.started.n + 1 } })
  } else if (s.at === 'opening' && s.command && !s.received && x.state?.lastCommand === s.command) change({ step: { ...s, received: true } })
}

/** The TV's « Accepter » or « Refuser ». */
export function answered(id: string, accepted: boolean) {
  const s = casting.step
  if (s.at === 'waiting' && s.device === id) {
    // Accepted: the server has just sent the TV what was waiting.
    if (accepted) change({ active: id, step: { ...s, at: 'opening', since: Date.now() } })
    else fail('refused')
  } else if (accepted && !casting.active) change({ active: id })
}

/* ---------- Driving ---------- */

/** What a command will show on the TV, drawn at once; its next announcement has the last word. */
export function foresee(x: Target, c: Command, now = Date.now()): Target {
  const s = x.state
  if (!s) return x
  const at = positionOf(x, now)
  const to = (patch: Partial<RemoteState>): Target => ({ ...x, anchor: now, state: { ...s, positionMs: s.positionMs === undefined ? undefined : at, ...patch } })
  const within = (ms: number) => Math.max(0, Math.min(ms, s.durationMs ?? Infinity))
  const pick = (list: RemoteTrack[], id: string) => list.map((y) => ({ ...y, selected: y.id === id }))
  switch (c.type) {
    case 'pause':
      return to({ playing: false })
    case 'resume':
      return to({ playing: true })
    case 'seek':
      return to({ positionMs: within('position_ms' in c ? c.position_ms : at + c.delta_ms) })
    case 'audio':
      return to({ audio: pick(s.audio, c.track) })
    case 'subtitles':
      return to({ subtitles: pick(s.subtitles, c.track) })
    case 'volume':
      return to('level' in c ? { volume: c.level, muted: false } : { muted: c.step === 'mute' })
    default:
      return x
  }
}

/** The commands this tab sent, in order. */
let sent: string[] = []

/** Sends a remote's command. What failed is returned, for the bar to say it; `silent`: the TV did not react. */
export async function command(id: string, c: Command): Promise<Problem | 'silent' | null> {
  const list = peek(remoteResource)
  if (list) put(remoteResource, [], list.map((y) => (y.id === id ? foresee(y, c) : y)))
  try {
    const look = () => peek(remoteResource)?.find((y) => y.id === id)
    const before = look()
    const { id: mine } = await post(id, c)
    sent = [...sent.slice(-30), mine]
    // A recent TV tells the last command it received: this one, or one after it. An older one at least speaks.
    const reacted = () => {
      const now = look()
      if (!now) return true
      const last = now.state?.lastCommand
      if (!now.state?.passes || !last) return now.heard !== before?.heard
      const at = sent.indexOf(last)
      return at < 0 ? last !== before?.state?.lastCommand : at >= sent.indexOf(mine)
    }
    const pause = (ms: number) => new Promise((r) => setTimeout(r, ms))
    await pause(ACK_MS)
    if (reacted()) return null
    // The news may be what got lost. If not, what was drawn ahead did not happen: back to what the TV last said.
    invalidate(remoteResource)
    await pause(REREAD_MS)
    return reacted() ? null : 'silent'
  } catch (e) {
    invalidate(remoteResource)
    return problemOf(e)
  }
}

/** How the TV names this browser: another name there means someone else drives it too. */
export const driverName = (displayName: string) => `${displayName} · ${device().name}`

/** Who else drove the TV last, in a word: their name, or for this account's other devices, the device. */
export function otherDriver(controller: string | undefined, displayName: string): string | undefined {
  if (!controller || controller === driverName(displayName)) return undefined
  const [who, ...rest] = controller.split(' · ')
  return who === displayName && rest.length ? rest.join(' · ') : who
}

/** The TV this tab drives, while something is on there. */
export function useActiveTarget(): Target | undefined {
  const { active } = useCasting()
  const list = useTargets().data
  const x = active ? list?.find((y) => y.id === active) : undefined
  return x?.allowed && isOn(x.state) ? x : undefined
}
