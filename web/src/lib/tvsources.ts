import { persisted } from './store'

/*
 * Where live TV comes from, set by the admin for the whole server.
 * Freebox: the server pairs with the box through the Freebox OS API (the
 * owner confirms on the Freebox Server's own screen), then reads the
 * multiposte playlist on the local network and the box's programme guide.
 * Multiposte streams are RTSP: the server repackages them for browsers.
 */
export type FreeboxState = 'absent' | 'detected' | 'pending' | 'linked' | 'denied'

// i18n-ignore: storage key
export const tvSources = persisted('protoflix.tv', {
  freebox: {
    state: 'detected' as FreeboxState,
    model: 'Freebox Pop', // i18n-ignore: brand
    host: 'mafreebox.freebox.fr', // i18n-ignore: host name
    channels: 0,
    /** Which multiposte channels to show. */
    scope: 'all' as 'all' | 'tnt' | 'favorites',
    epg: true,
    pvr: false,
    /** Multiposte allows about two simultaneous streams on most lines. */
    maxStreams: 2,
  },
  tuner: false,
  m3u: '',
  xmltv: '',
})

export const useTvSources = () => tvSources.use()

/** Channel count the Freebox multiposte exposes per scope (demo figures). */
export const freeboxCounts = { all: 248, tnt: 27, favorites: 42 } as const
