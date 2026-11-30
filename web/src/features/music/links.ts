import { pointerVars } from '../../lib/motion'

import type { Album } from '../../data/music'
import type { ApiPlaylist } from '../../lib/playlists'
import { t } from '../../i18n'

export const albumPath = (id: string) => `/musique/album/${id}`

/** The music page filtered on an album's artist: by id on a server, by name in the demo. */
export const artistHref = (a: Album) => `/musique?artiste=${encodeURIComponent(a.artistId ?? a.artist)}#albums` // i18n-ignore: route

/** Pointer position on music cards, for their halo and tilt. */
export const musicPointer = pointerVars<HTMLElement>()

export const playlistPath = (id: string) => `/musique/playlist/${id}`

/** Totals of a playlist: « 12 titres · 48 min ». */
export function playlistLength(p: Pick<ApiPlaylist, 'track_count' | 'duration_ms'>) {
  const m = Math.round(p.duration_ms / 60_000)
  const time = m >= 60 ? `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, '0')}` : `${m} min`
  return p.track_count ? `${t.catalog.music.tracks(p.track_count)} · ${time}` : t.catalog.music.tracks(0)
}
