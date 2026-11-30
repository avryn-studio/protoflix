import type { Trailer } from '../data/titles'
import { languageName } from '../i18n'
import type { components } from '../api/schema'

/*
 * Trailers of a server title (GET /items/{id}, `trailers`). The server sorts
 * them for this viewer already (their languages first): the order is kept.
 * A file of the library is played as it is, never converted: it is offered
 * only when this browser says it can read it (the contract leaves that check
 * to the client).
 */

export type ApiTrailer = components['schemas']['Trailer']

// i18n-ignore-start: codec strings and MIME types
/** A codec string the browser understands for each name the server's analysis gives. */
const videoCodec: Record<string, string> = {
  h264: 'avc1.640028',
  hevc: 'hvc1.1.6.L120.90',
  av1: 'av01.0.08M.08',
  vp9: 'vp09.00.40.08',
  vp8: 'vp8',
}
const audioCodec: Record<string, string> = {
  aac: 'mp4a.40.2',
  mp3: 'mp4a.6B',
  opus: 'opus',
  vorbis: 'vorbis',
  flac: 'flac',
  ac3: 'ac-3',
  eac3: 'ec-3',
}
const containerType: Record<string, string> = {
  mp4: 'video/mp4',
  mov: 'video/mp4',
  m4v: 'video/mp4',
  webm: 'video/webm',
}
// i18n-ignore-end

/** The file's type with its codecs, for canPlayType; undefined when it cannot be said. */
export function mimeOf(t: Pick<ApiTrailer, 'container' | 'video_codec' | 'audio_codec'>): string | undefined {
  const container = containerType[(t.container ?? '').toLowerCase().split(',')[0].trim()]
  const video = videoCodec[(t.video_codec ?? '').toLowerCase()]
  if (!container || !video) return undefined
  const audio = t.audio_codec ? audioCodec[t.audio_codec.toLowerCase()] : ''
  if (audio === undefined) return undefined
  return `${container}; codecs="${[video, audio].filter(Boolean).join(', ')}"`
}

/** Whether this browser reads the file as it is ("maybe" counts: the codec strings are generic). */
export function canPlay(mime: string | undefined, probe = defaultProbe): boolean {
  return !!mime && probe(mime) !== ''
}

function defaultProbe(mime: string) {
  return typeof document === 'undefined' ? '' : document.createElement('video').canPlayType(mime)
}

/** The page's trailers: YouTube videos (played after consent) and the files this browser can read. */
export function toTrailers(list: ApiTrailer[] | undefined, locale: string, probe = defaultProbe): Trailer[] {
  const out: Trailer[] = []
  for (const x of list ?? []) {
    const own = !!x.language && x.language.toLowerCase() === locale
    const base = {
      id: x.id,
      title: x.name,
      kind: x.type === 'clip' ? ('extra' as const) : x.type,
      // « In the viewer's language » or not: what decides the subtitles of a YouTube video.
      lang: own ? ('VF' as const) : ('VO' as const),
      label: x.language ? languageName(x.language, locale) : undefined,
      ordered: true,
    }
    if (x.source === 'youtube' && x.youtube_key) out.push({ ...base, id: x.youtube_key, source: 'youtube' })
    if (x.source === 'local' && x.stream_url) {
      const mime = mimeOf(x)
      if (canPlay(mime, probe)) out.push({ ...base, source: 'local', src: x.stream_url, mime })
    }
  }
  return out
}
