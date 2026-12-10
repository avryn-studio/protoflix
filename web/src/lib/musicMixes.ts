import { resource } from '../api/store'
import type { Album } from '../data/music'
import { api } from './api'
import { toAlbum } from './music'
import type { ApiAlbum } from './music'

/** A mix of the day (lot 6): the radio of an artist listened to lately, drawn by the server so every device shows the same. */
export type DailyMix = { n: number; artistId: string; artist: string; album: Album }

type ApiMix = { n: number; artist: { id: string; name: string }; album: ApiAlbum }

/** Today's mixes, changing at the listener's own midnight. */
export const dailyMixesResource = resource<[], DailyMix[]>({
  name: 'music.mixes',
  fetch: (_, signal) =>
    // getTimezoneOffset is minutes west of UTC; the server wants east.
    api<{ mixes: ApiMix[] }>(`/api/v1/music/mixes?tz_offset=${-new Date().getTimezoneOffset()}`, { signal }).then((r) => // i18n-ignore: API path
      r.mixes.map((m) => ({ n: m.n, artistId: m.artist.id, artist: m.artist.name, album: toAlbum(m.album) })),
    ),
  fresh: 10 * 60_000,
})
