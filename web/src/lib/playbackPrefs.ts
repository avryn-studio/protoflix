import { at, mutate, peek, resource, useResourceIf } from '../api/store'
import { normLanguage } from '../i18n/languages'
import { api, ApiError } from './api'
import { prefs as browserPrefs } from './account'
import { useServerSession } from './serverSession'

/*
 * The account's playback languages (frontend.md §3.8): audio and subtitle
 * languages in order of preference (BCP 47), and when to show subtitles.
 * They belong to the account: GET/PUT /me/preferences. Until the server
 * serves that route (planned), they are kept in this browser, per account,
 * and say so; the first copy comes from the browser's former choices.
 */

export type SubtitleMode = 'off' | 'forced_only' | 'always' | 'hearing_impaired'

export type PlaybackPreferences = {
  /** Empty: the version the title was made in (the file's default track). */
  audio_languages: string[]
  subtitle_languages: string[]
  subtitle_mode: SubtitleMode
}

export type AccountPreferences = PlaybackPreferences & {
  /** Where they live: the account (server), or this browser while the server lacks the route. */
  home: 'server' | 'browser'
  /**
   * What the server holds besides (max_quality_local…): PUT replaces the
   * whole record, so it is sent back unchanged.
   */
  rest?: Record<string, unknown>
}

// i18n-ignore: storage key
const key = (accountId: string) => `protoflix.playback.${accountId}`
/** Set once the browser's copy went to the account. */
// i18n-ignore: storage key
const movedKey = (accountId: string) => `protoflix.playback.moved.${accountId}`

/**
 * What the server answers when nothing was saved for the account (GET always answers): both
 * lists empty, whatever its default mode. An explicit « no subtitles » (off) is a choice: kept.
 */
const isDefault = (p: PlaybackPreferences) => !p.audio_languages?.length && !p.subtitle_languages?.length && p.subtitle_mode !== 'off'

/** The server takes 10 languages per list at most. */
export const MAX_LANGUAGES = 10

/** The former browser choices (VO/français/anglais, auto/…), as account preferences. */
export function fromBrowserChoices(p: { audio: 'original' | 'fr' | 'en'; subtitles: 'auto' | 'fr' | 'en' | 'off' }): PlaybackPreferences {
  return {
    audio_languages: p.audio === 'original' ? [] : [p.audio],
    subtitle_languages: p.subtitles === 'en' ? ['en'] : ['fr'],
    subtitle_mode: p.subtitles === 'off' ? 'off' : 'always',
  }
}

function readBrowser(accountId: string): PlaybackPreferences {
  try {
    const raw = localStorage.getItem(key(accountId))
    if (raw) return JSON.parse(raw) as PlaybackPreferences
  } catch {
    /* unreadable: the former choices below */
  }
  return fromBrowserChoices(browserPrefs.get())
}

/** Cleans what is saved: known languages only, each once, in BCP 47 short form. */
export function clean(p: PlaybackPreferences): PlaybackPreferences {
  const uniq = (l: string[]) => [...new Set(l.map(normLanguage).filter((x): x is string => !!x))]
  return { audio_languages: uniq(p.audio_languages), subtitle_languages: uniq(p.subtitle_languages), subtitle_mode: p.subtitle_mode }
}

/** The server does not serve the route (yet): the browser keeps them. */
const missing = (e: unknown) => e instanceof ApiError && (e.status === 404 || e.status === 405 || e.status === 501)

/** The fields this client edits; anything else the server keeps is carried along. */
const OWN = new Set(['audio_languages', 'subtitle_languages', 'subtitle_mode'])
const restOf = (p: Record<string, unknown>) => Object.fromEntries(Object.entries(p).filter(([k]) => !OWN.has(k)))

export const preferencesResource = resource<[string], AccountPreferences>({
  name: 'me.preferences',
  fetch: async ([accountId], signal) => {
    let p: PlaybackPreferences & Record<string, unknown>
    try {
      p = await api<PlaybackPreferences & Record<string, unknown>>('/api/v1/me/preferences', { signal })
    } catch (e) {
      if (missing(e)) return { ...readBrowser(accountId), home: 'browser' }
      throw e
    }
    // Once per account, when the server starts keeping them: what this browser kept (or its former
    // choices) goes to the account, if the server holds only its defaults; then the copy is dropped.
    // Otherwise the defaults (forced subtitles only) would replace what the person had chosen.
    if (!localStorage.getItem(movedKey(accountId))) {
      const kept = localStorage.getItem(key(accountId))
      if (isDefault(p)) {
        const value = { ...restOf(p), ...(kept ? clean(JSON.parse(kept) as PlaybackPreferences) : fromBrowserChoices(browserPrefs.get())) }
        await api<void>('/api/v1/me/preferences', { method: 'PUT', body: value, signal })
        p = value
      }
      localStorage.removeItem(key(accountId))
      localStorage.setItem(movedKey(accountId), '1')
    }
    return { ...clean(p), home: 'server', rest: restOf(p) }
  },
  fresh: 60_000,
})

/** The signed-in account's preferences; null outside a server session or while they load. */
export function usePlaybackPreferences(): AccountPreferences | null {
  const session = useServerSession()
  const id = session.state === 'signed_in' ? session.me.id : ''
  return useResourceIf(!!id, preferencesResource, id).data ?? null
}

/** The preferences already read, for the player's first choice (it waits for them). */
export const currentPreferences = (accountId: string) => peek(preferencesResource, accountId)

export async function savePreferences(accountId: string, next: PlaybackPreferences & { rest?: Record<string, unknown> }, home: AccountPreferences['home']) {
  const value = clean(next)
  const rest = next.rest ?? {}
  if (home === 'browser') {
    localStorage.setItem(key(accountId), JSON.stringify(value))
    await mutate(async () => undefined, { optimistic: [{ target: at(preferencesResource, accountId), update: () => ({ ...value, home }) }] })
    return
  }
  await mutate(() => api<void>('/api/v1/me/preferences', { method: 'PUT', body: { ...rest, ...value } }), {
    optimistic: [{ target: at(preferencesResource, accountId), update: () => ({ ...value, home, rest }) }],
  })
}
