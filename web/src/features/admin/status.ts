import type { JobState, PlaybackMode, SessionState, SourceState, SupportLevel } from '../../data/types'
import { t } from '../../i18n'

export type Tone = 'success' | 'warning' | 'danger' | 'info' | 'violet' | 'neutral' | 'accent'

/* Each state's tone; its words come from the dictionary when read (t.server). */

const modeTone: Record<PlaybackMode, Tone> = { direct_play: 'success', remux: 'info', transcode: 'warning' }
export const modeMeta = (m: PlaybackMode): { label: string; tone: Tone; hint: string } => ({ ...t.server.modes[m], tone: modeTone[m] })

/** A finished play: a transcode that kept the picture is only its sound converted (« Son converti », as the player says). */
export const playModeMeta = (m: PlaybackMode, videoKept?: boolean | null) =>
  m === 'transcode' && videoKept === true ? { ...t.server.soundOnly, tone: 'info' as Tone } : modeMeta(m)

const sessionTone: Record<SessionState, Tone> = {
  negotiating: 'neutral',
  ready: 'neutral',
  playing: 'success',
  paused: 'neutral',
  seeking: 'info',
  stalled: 'danger',
}
export const sessionStateMeta = (s: SessionState): { label: string; tone: Tone } => ({ label: t.server.sessionStates[s], tone: sessionTone[s] })

const jobTone: Record<JobState, Tone> = {
  queued: 'neutral',
  running: 'info',
  succeeded: 'success',
  retry_wait: 'warning',
  failed: 'danger',
  cancelled: 'neutral',
  dead_letter: 'danger',
}
export const jobStateMeta = (s: JobState): { label: string; tone: Tone } => ({ label: t.server.jobStates[s], tone: jobTone[s] })

const sourceTone: Record<SourceState, Tone> = { online: 'success', unavailable: 'warning', permission_denied: 'danger', io_error: 'danger' }
export const sourceStateMeta = (s: SourceState): { label: string; tone: Tone } => ({ label: t.server.sourceStates[s], tone: sourceTone[s] })

const supportTone: Record<SupportLevel, Tone> = { validated: 'success', experimental: 'violet', detected: 'warning', unsupported: 'neutral' }
export const supportMeta = (l: SupportLevel): { label: string; tone: Tone; hint: string } => ({ ...t.server.support[l], tone: supportTone[l] })
