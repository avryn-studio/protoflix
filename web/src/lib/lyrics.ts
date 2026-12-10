import { api } from './api'

/** A song's words (lot 6, ADR 0057): from a .lrc (timed) or .txt beside it on the server. */
export type LyricsLine = { at_ms?: number; text: string }
export type Lyrics = { synced: boolean; lines: LyricsLine[]; source: 'lrc' | 'txt' | 'youtube'; by?: string }

/** The lyrics of a library track; undefined when it has none (404). */
export async function fetchLyrics(trackId: string): Promise<Lyrics | undefined> {
  try {
    return await api<Lyrics>(`/api/v1/music/tracks/${encodeURIComponent(trackId)}/lyrics`) // i18n-ignore: API path
  } catch (e) {
    if (e && typeof e === 'object' && 'status' in e && e.status === 404) return undefined
    throw e
  }
}

/** The words YouTube Music shows for a passing song; undefined when it has none (404), the module is off (409) or too old (501). */
export async function fetchYouTubeLyrics(videoId: string): Promise<Lyrics | undefined> {
  try {
    const r = await api<{ lines: string[]; source?: string }>(`/api/v1/music/youtube/lyrics/${encodeURIComponent(videoId)}`) // i18n-ignore: API path
    return { synced: false, lines: r.lines.map((text) => ({ text })), source: 'youtube', by: r.source }
  } catch (e) {
    if (e && typeof e === 'object' && 'status' in e && (e.status === 404 || e.status === 409 || e.status === 501)) return undefined
    throw e
  }
}

/** The line sung at `ms`: the last whose moment has come; -1 before the first. */
export function lineAt(lines: LyricsLine[], ms: number): number {
  let lo = 0
  let hi = lines.length - 1
  let at = -1
  while (lo <= hi) {
    const mid = (lo + hi) >> 1
    if ((lines[mid].at_ms ?? 0) <= ms) {
      at = mid
      lo = mid + 1
    } else hi = mid - 1
  }
  return at
}
