import { toast } from '../../../design/primitives/toast'
import { usePlayer } from '../../../lib/player'
import { getLink, playQueue, trackIndex } from '../../../lib/ytmusic'
import type { YtItem } from '../../../lib/ytmusic'
import { t } from '../../../i18n'

/**
 * Plays a song or an album, downloaded first when it is not here yet. A song
 * of a row or a playlist (`list`) goes on with the next ones (ADR 0051).
 * `add` downloads without playing.
 *
 * With a server that keeps queues (ADR 0057), a song starts there: its radio
 * « mêmes goûts » follows, or the rest of `playlist` when it is one.
 */
export function usePlayYt() {
  const p = usePlayer()
  return async (it: YtItem, opts: { add?: boolean; list?: YtItem[]; playlist?: string } = {}) => {
    if (!it.link) return
    const ty = t.catalog.music.youtube
    if (opts.add) toast(ty.adding(it.title))
    try {
      if (!opts.add && it.kind === 'track') {
        const song = { video_id: it.id, title: it.title, artist: it.artist ?? it.subtitle ?? '', album: it.album, duration_ms: it.seconds ? it.seconds * 1000 : undefined, image: it.image }
        const started = opts.playlist ? await p.startQueue('playlist', opts.playlist, { start: it.id }) : await p.startQueue('track', it.id, { song })
        if (started) return
      }
      if (!opts.add && it.kind === 'track' && opts.list) {
        await playQueue(p.play, opts.list, Math.max(0, opts.list.indexOf(it)))
        return
      }
      const album = await getLink(it.link)
      if (opts.add) toast(ty.ready(it.title))
      else p.play(album, it.kind === 'track' ? trackIndex(album, it.title) : 0)
    } catch (e) {
      toast(e instanceof Error && e.message === 'no-library' ? ty.noMusicLibrary : ty.getFailed(it.title)) // i18n-ignore: internal code
    }
  }
}
