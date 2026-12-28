/*
 * What the player shows about a title: which episode, how long, where to
 * start, and the playback plan the server would choose for this browser.
 * Demo logic, mirroring the decision engine described for the backend:
 * a browser can't open MKV, so the best case is a remux; audio codecs it
 * can't decode are converted; a lower quality means a video transcode.
 */
import { health } from '../../data/mock'
import type { Episode, TitleDetail } from '../../data/titles'
import { formatClock, t as dict } from '../../i18n'
import type { ApiChapter } from '../../lib/library'

/** "2 h 46 min" / "42 min" → seconds. */
export function toSeconds(extent: string) {
  const h = extent.match(/(\d+)\s*h/)
  const m = extent.match(/(\d+)\s*min/) ?? extent.match(/h\s*(\d+)/)
  return ((h ? Number(h[1]) : 0) * 60 + (m ? Number(m[1]) : 0)) * 60
}

export type Playing = {
  title: string
  /** e.g. "S2 · Ép. 3 · Chapitre 11" */
  subtitle?: string
  duration: number
  start: number
  episode?: { season: number; ep: Episode }
  next?: { season: number; ep: Episode }
}

/** What a series goes on with: the started episode, else the first one not seen; null when all are. */
export function nextUp(t: TitleDetail): { season: number; ep: Episode } | null {
  const flat = (t.seasons ?? []).flatMap((s) => s.episodes.map((ep) => ({ season: s.n, ep })))
  return flat.find((x) => x.ep.progress !== undefined && x.ep.progress < 1) ?? flat.find((x) => x.ep.progress === undefined) ?? null
}

export function resolve(t: TitleDetail, s?: number, e?: number): Playing {
  if (!t.seasons) {
    const duration = toSeconds(t.extent) || 2 * 3600
    return { title: t.title, duration, start: t.resume ? Math.round(duration * t.resume.progress) : 0 }
  }
  const flat = t.seasons.flatMap((se) => se.episodes.map((ep) => ({ season: se.n, ep })))
  const chosen =
    flat.find((x) => x.season === s && x.ep.n === e) ??
    flat.find((x) => x.ep === nextUp(t)?.ep) ??
    flat[0]
  const duration = toSeconds(chosen.ep.runtime)
  const at = flat.indexOf(chosen)
  return {
    title: t.title,
    subtitle: dict.player.episodeLine(chosen.season, chosen.ep.n, chosen.ep.title),
    duration,
    start: chosen.ep.progress && chosen.ep.progress < 1 ? Math.round(duration * chosen.ep.progress) : 0,
    episode: chosen,
    next: flat[at + 1],
  }
}

const qualityIds = ['original', '1080-20', '1080-8', '720-4'] as const
export type QualityId = (typeof qualityIds)[number]

/** The demo's qualities, labelled in the interface's language. */
export const qualities = () => qualityIds.map((id) => ({ id, ...dict.player.demoQualities[id] }))

/** Audio codecs a desktop browser decodes itself; the rest must be converted. */
const browserAudio = /AAC|E-AC-3|AC-3|Opus|FLAC/
const lossless = /TrueHD|DTS-HD/

export type Plan = {
  mode: 'direct_play' | 'remux' | 'transcode'
  label: string
  video: { source: string; output: string; kept: boolean }
  audio: { source: string; output: string; kept: boolean }
  reasons: string[]
  bitrate: string
  encoder?: string
}

export function plan(t: TitleDetail, audioIndex: number, quality: QualityId): Plan {
  const audio = t.file.audio[audioIndex] ?? t.file.audio[0]
  const codec = audio.split(' · ')[1] ?? audio
  const audioKept = browserAudio.test(codec) && !lossless.test(codec)
  const videoKept = quality === 'original'
  const hdr = /Dolby Vision|HDR10/.test(t.file.video)
  const accel = health.accel.find((a) => a.level === 'validated' && a.id !== 'sw')

  const tp = dict.player.plan
  const reasons: string[] = videoKept ? [tp.remuxReason] : []
  if (!audioKept) reasons.push(tp.audioReason(codec.split(' ')[0]))
  if (!videoKept) {
    reasons.push(tp.qualityReason)
    if (hdr) reasons.push(tp.hdrReason)
  }

  const q = qualities().find((x) => x.id === quality)!
  return {
    mode: videoKept && audioKept ? 'remux' : 'transcode',
    label: videoKept && audioKept ? tp.modes.remux : videoKept ? tp.audioTranscode : tp.modes.transcode,
    video: {
      source: t.file.video,
      output: videoKept ? tp.copy : `${q.label.split(' · ')[0]} · H.264${hdr ? ' · SDR' : ''}`,
      kept: videoKept,
    },
    audio: { source: audio, output: audioKept ? tp.copy : 'AAC 5.1 · 384 kb/s', kept: audioKept }, // i18n-ignore: codec and rate
    reasons,
    bitrate: videoKept ? (t.file.video.startsWith('2160') ? '≈ 58 Mb/s' : '≈ 12 Mb/s') : q.label.split(' · ')[1].replace('Mb/s', 'Mb/s'), // i18n-ignore: rates
    encoder: videoKept ? undefined : accel ? `${accel.api} · ${accel.device.split(' · ')[0]}` : tp.software,
  }
}

/** Placeholder subtitle cues, until the server sends the real track. */
export const cues: Record<string, string[]> = {
  // i18n-ignore: demo subtitle content in French (not interface text)
  fr: ['Tu es sûr de vouloir y aller ?', 'On n’a plus vraiment le choix.', 'Attends… Écoute.', 'Il est trop tard pour faire demi-tour.', 'Alors on y va ensemble.'],
  // i18n-ignore: demo subtitle content in English (not interface text)
  en: ['[wind howling]', 'Are you sure about this?', 'We don’t have a choice anymore.', '[distant rumbling]', 'Then we go together.'],
}

/** 1:02:03, 4:05 — a position in the video. */
export const fmtTime = (s: number) => formatClock(s)

export type Chapter = { start: number; end: number; name: string }

/** Films: eight chapters. Episodes: recap, intro, the episode, credits. */
export function chaptersFor(duration: number, episode: boolean): Chapter[] {
  const tc = dict.player.chapters
  if (episode) {
    return [
      { start: 0, end: 50, name: tc.recap },
      { start: 50, end: 110, name: tc.opening },
      { start: 110, end: duration - 20, name: tc.episode },
      { start: duration - 20, end: duration, name: tc.credits },
    ]
  }
  const n = 8
  return Array.from({ length: n }, (_, i) => ({ start: (duration * i) / n, end: (duration * (i + 1)) / n, name: tc.chapter(i + 1) }))
}

/** The chapter playing at `s` (seconds), if any; the last one holds its very end. */
export const chapterAt = (chapters: Chapter[], s: number) =>
  chapters.find((c, i) => s >= c.start && (s < c.end || (i === chapters.length - 1 && s === c.end)))

/**
 * A server version's chapters as the timeline draws them: in seconds, end to
 * end (the first from 0, each to the next one's start, the last to the end),
 * those past the end or out of order dropped. An untitled chapter keeps its
 * number in the file (« Chapitre 3 »). None: an empty list, never invented ones.
 */
/** A name a muxer gives by default (« Chapter 3 », « 00:12:41.000 », « 3 »): no name at all. */
const generic = (title: string) => /^\s*((chap(ter|itre)|kapitel|cap[ií]tulo|capitolo)\s*\d+|\d+|[\d:.]+)\s*$/i.test(title) // i18n-ignore: muxers' default names

export function serverChapters(list: ApiChapter[] | undefined, duration: number): Chapter[] {
  const kept: { start: number; n: number; title: string }[] = []
  ;(list ?? []).forEach((c, i) => {
    const start = Math.max(0, c.start_ms / 1000)
    const last = kept.at(-1)
    if (start >= duration || (last && start <= last.start)) return
    kept.push({ start, n: i + 1, title: generic(c.title) ? '' : c.title.trim() })
  })
  return kept.map((c, i) => ({
    start: i === 0 ? 0 : c.start,
    end: kept[i + 1]?.start ?? duration,
    name: c.title || dict.player.chapters.chapter(c.n),
  }))
}
