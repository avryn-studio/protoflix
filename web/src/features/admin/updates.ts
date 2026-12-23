import { useEffect, useRef, useState } from 'react'
import { api, ApiError } from '../../lib/api'
import { invalidate, put, resource, useResource } from '../../api/store'
import { optional } from '../../api/resources/admin'
import { translateModule } from '../../lib/moduleText'
import type { FeatureChange, ServerFeature } from './serverFeatures'

/*
 * Updates of the server and its web interface (ADR 0027): what the admin
 * screen reads of GET /admin/updates, the two clicks, and the restart that
 * follows an installation, watched from this side since the server is gone
 * for a while. No event is published for updates: the screen reads again
 * on its own while something moves.
 */

/** The updates' page, where an installation is followed. */
export const UPDATES_ANCHOR_ROUTE = '/admin/serveur/mises-a-jour' // i18n-ignore: route
/** Its anchor when it was a part of the server page: still followed. */
export const UPDATES_ANCHOR = 'mises-a-jour' // i18n-ignore: anchor

/* Shape of UpdateStatus (api/openapi.yaml). */
export type UpdateStatus = {
  current_version: string
  /** False for a Docker image or a manual launch: something else replaces the files. */
  managed: boolean
  /** Installed by hand: it looks and announces, its administrator installs (PROTOFLIX_SELF_UPDATE=check). */
  manual_install?: boolean
  enabled: boolean
  policy: 'notify' | 'auto' | ''
  state: 'idle' | 'available' | 'downloading' | 'waiting_for_playback' | 'applying'
  latest: { version: string; released_at: string; notes?: string; size_bytes: number } | null
  /** Download, 0 to 1. */
  progress: number
  last_check: string | null
  /** Technical, in English: shown as a detail under the screen's own words. */
  last_error?: string
  last_result: { from: string; to: string; ok: boolean; rolled_back: boolean; error?: string; finished_at: string } | null
  /** The function itself: its switch, its settings (policy, window_start, window_end, url), the hosts it contacts. */
  feature?: ServerFeature
  /** The apps this server hands out, and their channel (ADR 0063); null where it cannot take any. */
  apps?: AppUpdate[] | null
}

/* An app of UpdateStatus.apps: the build served, a newer one on the channel. */
export type AppUpdate = {
  platform: 'android-tv' | 'android-mobile'
  name: string
  served: { version_code: number; version_name: string; source: 'package' | 'channel' } | null
  latest: { version_code: number; version_name: string; min_server: string; released_at: string; notes?: string; size_bytes: number } | null
  state: 'idle' | 'available' | 'needs_server' | 'downloading'
  /** Technical, in English. */
  error?: string
}

/** In the interface's language: the feature's name and settings come from the dictionary. */
const said = (s: UpdateStatus): UpdateStatus => (s.feature ? { ...s, feature: translateModule(s.feature) } : s)

/** Switching them on or off is said by `modules.updated`: the status reads again. */
export const updatesResource = resource<[], UpdateStatus>({
  name: 'admin-updates',
  fetch: (_, signal) => api<UpdateStatus>('/api/v1/admin/updates', { signal }).then(said), // i18n-ignore: API path
  fresh: 60_000,
  events: { 'modules.updated': 'signal' },
})

/** The status, read again every so often while something moves (no event says it). */
export function useUpdates() {
  const snap = useResource(updatesResource)
  const state = snap.data?.state
  const taking = !!snap.data?.apps?.some((a) => a.state === 'downloading')
  const { refresh } = snap
  useEffect(() => {
    const every = state === 'downloading' || taking ? 1200 : state === 'waiting_for_playback' ? 5000 : 0
    if (!every) return
    const id = setInterval(() => void refresh().catch(() => {}), every)
    return () => clearInterval(id)
  }, [state, taking, refresh])
  return { ...optional(snap), refresh }
}

export const updatesApi = {
  check: () => api<UpdateStatus>('/api/v1/admin/updates/check', { method: 'POST' }).then(keep), // i18n-ignore: API path
  apply: (force = false) => api<UpdateStatus>('/api/v1/admin/updates/apply', { method: 'POST', body: { force } }).then(keep), // i18n-ignore: API path
  /** Takes the newer build of an app from the channel (ADR 0063); the download follows in the status. */
  takeApp: (platform: AppUpdate['platform']) =>
    api<UpdateStatus>(`/api/v1/admin/updates/apps/${platform}/take`, { method: 'POST' }).then(keep), // i18n-ignore: API path
  /** Switches them on or off, or changes a setting; the server checks its source at once. */
  configure: (change: FeatureChange) => api<UpdateStatus>('/api/v1/admin/updates', { method: 'PATCH', body: change }).then(keep), // i18n-ignore: API path
}

function keep(s: UpdateStatus) {
  const t = said(s)
  put(updatesResource, [], t)
  return t
}

/* ---------- What the screen shows ---------- */

export type Phase = 'unmanaged' | 'unavailable' | 'off' | 'current' | 'available' | 'downloading' | 'waiting' | 'applying'

export function phaseOf(s: UpdateStatus): Phase {
  if (!s.managed) return 'unmanaged'
  // It could replace its files, but cannot verify a release (no signing key in this build): the server says why.
  if (s.feature?.state === 'unavailable') return 'unavailable'
  if (!s.enabled) return 'off'
  switch (s.state) {
    case 'applying':
      return 'applying'
    case 'downloading':
      return 'downloading'
    case 'waiting_for_playback':
      return 'waiting'
  }
  return s.latest ? 'available' : 'current'
}

/** The leading number of a version: « v2.1.0 » → 2; NaN when there is none. */
export const majorOf = (v: string) => Number(/^v?(\d+)/.exec(v.trim())?.[1] ?? NaN)

/** Another major version: never installed on its own, said before the click. */
export const isMajor = (from: string, to: string) => {
  const a = majorOf(from)
  const b = majorOf(to)
  return Number.isFinite(a) && Number.isFinite(b) && a !== b
}

/** This very version already failed here: the automatic policy leaves it to a person. */
export const failedBefore = (s: UpdateStatus) => !!s.latest && !!s.last_result && !s.last_result.ok && s.last_result.to === s.latest.version

/** The installation hours, as the module's settings hold them (defaults of the server otherwise). */
export function windowOf(f: Pick<ServerFeature, 'settings'> | undefined): { start: number; end: number } {
  const v = (key: string, d: number) => {
    const s = f?.settings.find((x) => x.key === key)
    const n = Number(s?.value ?? s?.default ?? d)
    return Number.isFinite(n) ? n : d
  }
  return { start: v('window_start', 3), end: v('window_end', 6) }
}

/** Release notes as paragraphs and lists, plain text only (never HTML). */
export type Block = { kind: 'p'; text: string } | { kind: 'ul'; items: string[] }

export function notesOf(notes: string | undefined): Block[] {
  const out: Block[] = []
  for (const raw of (notes ?? '').replace(/\r\n?/g, '\n').split('\n')) {
    const line = raw.trim()
    const item = /^[-*•]\s+(.*)$/.exec(line)
    const last = out[out.length - 1]
    if (!line) {
      if (last?.kind === 'p') out.push({ kind: 'p', text: '' })
      continue
    }
    if (item) {
      if (last?.kind === 'ul') last.items.push(item[1])
      else out.push({ kind: 'ul', items: [item[1]] })
    } else if (last?.kind === 'p' && last.text) last.text += ` ${line.replace(/^#+\s*/, '')}`
    else if (last?.kind === 'p') last.text = line.replace(/^#+\s*/, '')
    else out.push({ kind: 'p', text: line.replace(/^#+\s*/, '') })
  }
  return out.filter((b) => b.kind === 'ul' || b.text)
}

/* ---------- The restart, followed from here ---------- */

/*
 * Once the request is down, the root service stops this server, installs,
 * and starts it again; if the new version does not answer within 5 minutes
 * it puts the old one back (ADR 0027). From here, all that can be seen is
 * whether /server/info answers, and in which version.
 */
type Steps =
  /** Asked: the server still answers, the installer has not stopped it yet. */
  | { step: 'asked' }
  /** The server is gone: installing, or starting the new version. */
  | { step: 'down' }
  /** Back in the new version: the page reloads, the new interface comes with it. */
  | { step: 'done' }
  /** Back in the old version: the new one did not start and was taken back. */
  | { step: 'rolled_back'; error?: string }
  /** The installer never took the request (the server says why in last_error). */
  | { step: 'stuck'; error?: string }

export type Install = Steps & {
  from: string
  to: string
  /** Browser clock, for the time shown. */
  since: number
  /** The last attempt's end before this one: a new one is this installation's. */
  before?: string
}

/** Past this, the page says the wait is longer than it should be (the way back takes up to 5 minutes). */
export const LATE_MS = 7 * 60_000

type Probe = () => Promise<string>
type Status = () => Promise<UpdateStatus>

/** One look: what the server says now moves the installation to its next step. */
export async function nextStep(i: Install, probe: Probe, status: Status): Promise<Install> {
  if (i.step === 'done' || i.step === 'rolled_back' || i.step === 'stuck') return i
  let version: string
  try {
    version = await probe()
  } catch {
    return i.step === 'down' ? i : { ...i, step: 'down' }
  }
  if (version === i.to) return { ...i, step: 'done' }
  // Still the old version: not stopped yet, or back after the way back.
  const s = await status().catch(() => undefined)
  if (!s) return i // answering, but not the admin API yet: look again
  const r = s.last_result
  if (r && r.to === i.to && !r.ok && r.finished_at !== i.before) return { ...i, step: 'rolled_back', error: r.error }
  if (s.state !== 'applying') return i.step === 'down' ? { ...i, step: 'rolled_back' } : { ...i, step: 'stuck', error: s.last_error }
  return i.step === 'asked' ? i : { ...i, step: 'asked' }
}

// A server half-stopped may hold a request open: each look gives up after a few seconds.
const infoProbe: Probe = () => api<{ version: string }>('/api/v1/server/info', { signal: AbortSignal.timeout(5000) }).then((r) => r.version) // i18n-ignore: API path
const statusRead: Status = () => api<UpdateStatus>('/api/v1/admin/updates', { signal: AbortSignal.timeout(5000) }) // i18n-ignore: API path

/** Follows the installation from the moment the server says `applying` until it is back. */
export function useInstall(s: UpdateStatus | undefined, every = 2000) {
  const [install, setInstall] = useState<Install | null>(null)
  const current = useRef(install)
  useEffect(() => {
    current.current = install
  })

  // Started by the status itself: the click, another admin's click, or the automatic hours.
  const applying = s?.state === 'applying' && !!s.latest
  useEffect(() => {
    if (!applying || current.current || !s?.latest) return
    setInstall({ step: 'asked', from: s.current_version, to: s.latest.version, since: Date.now(), before: s.last_result?.finished_at })
  }, [applying, s?.current_version, s?.latest, s?.last_result])

  const step = install?.step
  useEffect(() => {
    // Over without the new version: the status shown under the screen is read again (it still says applying).
    if (step === 'rolled_back' || step === 'stuck') invalidate(updatesResource)
    if (!step || step === 'done' || step === 'rolled_back' || step === 'stuck') return
    // One look at a time: a server slow to answer is not asked twice.
    const run = { live: true, looking: false }
    const id = setInterval(() => {
      const i = current.current
      if (!i || run.looking) return
      run.looking = true
      void nextStep(i, infoProbe, statusRead)
        .then((n) => {
          if (run.live && n !== i) setInstall(n)
        })
        .finally(() => (run.looking = false))
    }, every)
    return () => {
      run.live = false
      clearInterval(id)
    }
  }, [step, every])

  return { install, dismiss: () => setInstall(null) }
}

/** The screen's words for a refused click. */
export function clickError(e: unknown, words: { source: string; noArtifact: string; needsSocket: string; busy: string; off: string; space: string; failed: string }) {
  if (!(e instanceof ApiError)) return words.failed
  switch (e.code) {
    case 'update_source_failed':
      return words.source
    case 'update_no_artifact':
      return words.noArtifact
    case 'update_needs_socket':
      return words.needsSocket
    case 'update_in_progress':
      return words.busy
    case 'update_disabled':
      return words.off
    case 'update_no_space':
      return words.space
  }
  return e.status === 0 ? e.message : words.failed
}
