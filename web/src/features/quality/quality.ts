import { api } from '../../lib/api'
import type { components } from '../../api/schema'
import { resource } from '../../api/store'
import { formatClock, formatList, formatNumber, languageName } from '../../i18n'
import { qualityText } from './text'

/*
 * Gestion › Contrôle qualité (ADR 0072): what the page reads, and how a finding
 * is said, kept apart so they can be tested.
 */

type S = components['schemas']
export type QualityOverview = S['QualityOverview']
export type QualityFinding = S['QualityFinding']
export type QualityFile = S['QualityFile']
export type QualityKind = QualityFinding['kind']
type Track = S['QualityTrack']

/** The server shows no more than these at once. */
export const maxFindings = 500

/** The state of the checks; quality.updated says it changed (no content). */
export const qualityResource = resource<[], QualityOverview>({
  name: 'quality',
  fetch: (_, signal) => api<QualityOverview>('/api/v1/admin/quality', { signal }), // i18n-ignore: API path
  fresh: 10_000,
  poll: 10_000,
  events: { 'quality.updated': 'signal' },
})

export const findingsResource = resource<[boolean], { items: QualityFinding[] }>({
  name: 'quality-findings',
  fetch: ([ignored], signal) => api<{ items: QualityFinding[] }>(`/api/v1/admin/quality/findings?ignored=${ignored}`, { signal }), // i18n-ignore: API path
  fresh: 15_000,
  events: { 'quality.updated': 'signal' },
})

export const qualityApi = {
  check: () => api<{ job_id: string }>('/api/v1/admin/quality/check', { method: 'POST' }), // i18n-ignore: API path
  ignore: (finding: string, on: boolean) => api<void>(`/api/v1/admin/quality/findings/${encodeURIComponent(finding)}/ignored`, { method: on ? 'PUT' : 'DELETE' }), // i18n-ignore: API path
  files: (q: string, signal?: AbortSignal) => api<{ items: QualityFile[] }>(`/api/v1/admin/quality/files?q=${encodeURIComponent(q)}`, { signal }), // i18n-ignore: API path
  read: (file: string) => api<{ job_id: string }>(`/api/v1/admin/quality/files/${encodeURIComponent(file)}/read`, { method: 'POST' }), // i18n-ignore: API path
}

export type Headline = 'empty' | 'found' | 'first' | 'good'

export function headline(ov: QualityOverview): Headline {
  if (ov.open > 0) return 'found'
  if (ov.files === 0) return 'empty'
  return ov.checked < ov.files && ov.can_read ? 'first' : 'good'
}

/** The findings of each kind, in the order the server gives: the most serious first. */
export function byKind(items: QualityFinding[]): { kind: QualityKind; items: QualityFinding[] }[] {
  const out = new Map<QualityKind, QualityFinding[]>()
  for (const f of items) out.set(f.kind, [...(out.get(f.kind) ?? []), f])
  return [...out].map(([kind, list]) => ({ kind, items: list }))
}

const clock = (ms: number) => formatClock(ms / 1000)

function trackName(tr?: Track): string {
  const names = qualityText().track
  return tr ? names[tr.kind](tr.number) : ''
}

/** What was seen, in a sentence, then its proofs. */
export function said(f: QualityFinding): { seen: string; proofs: string[] } {
  const s = qualityText().seen
  const e = f.evidence
  const proofs: string[] = []
  const title = e.track?.title
  if (title) proofs.push(qualityText().trackTitle(title))
  const track = trackName(e.track)
  switch (f.kind) {
    case 'unreadable':
      return { seen: s.unreadable, proofs }
    case 'truncated':
      return { seen: e.end_ms == null ? s.cutNothing(clock(e.declared_ms ?? 0)) : s.cutAt(clock(e.end_ms), clock(e.declared_ms ?? 0)), proofs }
    case 'damaged': {
      const at = formatList((e.at_ms ?? []).map(clock))
      return { seen: e.whole ? s.damagedWhole(e.errors ?? 0, formatNumber(e.errors ?? 0), at) : s.damagedParts(e.bad ?? 0, e.checked ?? 0, at), proofs }
    }
    case 'audio_offset': {
      const all = e.offset_ms ?? []
      const middle = [...all].sort((a, b) => a - b)[Math.floor(all.length / 2)] ?? 0
      proofs.push(s.offsetProof(formatList(all.map((v) => formatNumber(v)))))
      return { seen: s.offset(track, formatNumber(Math.abs(middle)), trackName(e.other_track), middle > 0), proofs }
    }
    case 'definition':
      return { seen: s.definition(`${e.width ?? '?'} × ${e.height ?? '?'}`, e.checked ?? 0, formatNumber(Math.max(...(e.contrast_db ?? [0])), 1)), proofs }
    case 'track_language': {
      const named = e.named_language ? languageName(e.named_language) : ''
      if (e.reason === 'contradicts_title') return { seen: s.contradicts(track, languageName(e.track?.language ?? ''), named), proofs }
      return { seen: named ? s.noLanguageNamed(track, named) : s.noLanguage(track), proofs }
    }
    case 'default_track':
      if (e.reason === 'several_defaults') return { seen: s.severalDefaults(e.bad ?? 0, e.checked ?? 0), proofs: [] }
      return { seen: e.reason === 'commentary_default' ? s.commentary(track) : s.forced(track), proofs }
    case 'duplicate':
      return { seen: (e.reason === 'identical_files' ? s.identical : s.same)(e.files?.length ?? 0), proofs }
  }
}

/** The title a file belongs to, else its own name. */
export function fileTitle(f: QualityFile): string {
  if (!f.title) return f.path.split(/[\\/]/).pop() ?? f.path
  if (f.season != null && f.episode != null) return `${f.title} · ${qualityText().episode(f.season, f.episode)}`
  return f.year ? `${f.title} (${f.year})` : f.title
}

/** Reading the whole file would tell more: it was judged on excerpts. */
export const worthReading = (f: QualityFinding) => f.kind === 'damaged' && !f.evidence.whole
