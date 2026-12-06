/*
 * The public demo's title pages (VITE_DEMO=open, see open/mock.ts). The
 * Blender Foundation's open movies: their credits and licence as the films
 * give them, and their file as ffprobe read it from the file the Blender
 * Foundation publishes (download.blender.org).
 */
import type * as Demo from '../titles'
import type { Season, TitleDetail, Trailer } from '../titles'
import { browseItems, featured } from './mock'
import type { MediaSummary } from '../types'
import { compareText, formatBytes, formatRuntime, languageName, t } from '../../i18n'
import { perLocale, say } from '../localized'

const base = import.meta.env.BASE_URL

const licence = (v: string) => ({ role: say('Licence', 'License'), names: [`Creative Commons Attribution ${v}`, '© Blender Foundation'] })

/* The roles as the films' credits give them; directing and creating as a server's credits say them. */
const credits = perLocale((): Record<string, TitleDetail['credits']> => {
  const roles = t.title.person.roles
  const voices = say('Voix', 'Voices')
  const music = say('Musique', 'Music')
  return {
    m_sintel: [
      { role: roles.director, names: ['Colin Levy'] },
      { role: voices, names: ['Halina Reijn', 'Thom Hoffman'] },
      { role: music, names: ['Jan Morgenstern'] },
      licence('3.0'),
    ],
    m_tos: [
      { role: roles.director, names: ['Ian Hubert'] },
      { role: say('Avec', 'Starring'), names: ['Derek de Lint', 'Sergio Hasselbaink', 'Vanja Rukavina', 'Denise Rebergen'] },
      licence('3.0'),
    ],
    m_bbb: [
      { role: roles.director, names: ['Sacha Goedegebure'] },
      { role: music, names: ['Jan Morgenstern'] },
      licence('3.0'),
    ],
    m_ed: [
      { role: roles.director, names: ['Bassam Kurdali'] },
      { role: voices, names: ['Tygo Gernandt', 'Cas Jansen'] },
      { role: music, names: ['Jan Morgenstern'] },
      licence('2.5'),
    ],
    m_caminandes: [{ role: roles.creator, names: ['Pablo Vazquez'] }, licence('3.0')],
  }
})

/*
 * What ffprobe read from each published file, labelled as a server's files
 * are (lib/library.ts): the language in words, the channels as 2.0 or 5.1,
 * the size in the interface's units. The films without speech have an
 * untagged track: their label says why there is no language.
 */
const files = perLocale((): Record<string, TitleDetail['file']> => {
  const english = languageName('eng')
  const noDialogue = say('Sans dialogue', 'No dialogue')
  const sintelSubs = ['ger', 'eng', 'spa', 'fre', 'ita', 'dut', 'pol', 'por', 'rus', 'vie'].map((l) => languageName(l)).sort(compareText)
  return {
    m_sintel: {
      container: 'Matroska (MKV)',
      size: formatBytes(1.18e9),
      video: '1080p · H.264',
      dimensions: '1920 × 818',
      audio: [`${english} · AC-3 5.1`],
      subtitles: sintelSubs,
    },
    m_tos: { container: 'QuickTime (MOV)', size: formatBytes(584e6), video: '1080p · H.264', dimensions: '1920 × 800', audio: [`${english} · MP3 2.0`], subtitles: [] },
    m_bbb: { container: 'QuickTime (MOV)', size: formatBytes(725e6), video: '1080p · H.264', dimensions: '1920 × 1080', audio: [`${noDialogue} · AAC 5.1`], subtitles: [] },
    m_ed: { container: 'QuickTime (MOV)', size: formatBytes(327e6), video: '576p · H.264', dimensions: '1024 × 576', audio: [`${english} · AAC 2.0`], subtitles: [] },
    m_caminandes: { container: 'MP4', size: formatBytes(126e6), video: '1080p · H.264', dimensions: '1920 × 1080', audio: [`${noDialogue} · AAC 2.0`], subtitles: [] },
  }
})

/* The teasers the Blender Foundation published next to two films: local trailers, played by ProtoFlix itself. */
const teaser = (id: string, title: string): Trailer => ({
  id,
  title,
  kind: 'teaser',
  lang: 'VO',
  source: 'local',
  src: `${base}medias/${id}.mp4`,
  mime: 'video/mp4; codecs="avc1.640028, mp4a.40.2"',
})
const trailers: Record<string, Trailer[]> = {
  m_tos: [teaser('teaser-tos', 'Teaser')],
  m_ed: [teaser('teaser-ed', 'Teaser')],
}

/* Caminandes: the library holds its second episode only, and says so. */
const seasons = perLocale((): Record<string, Season[]> => ({
  m_caminandes: [{ n: 1, episodes: [{ n: 2, title: 'Gran Dillama', runtime: formatRuntime(2 * 60_000), progress: 0.3, focusX: 0.5, still: `${base}open/caminandes-still-800.webp` }] }],
}))

const detail = (f: MediaSummary): TitleDetail => ({
  id: f.id,
  kind: f.kind,
  title: f.title,
  year: f.year,
  genres: f.genres,
  extent: f.extent,
  synopsis: f.synopsis,
  badges: f.badges,
  artwork: f.artwork,
  tint: f.tint ?? '#5a5a62',
  backdrop: f.backdrop,
  poster: browseItems.find((b) => b.id === f.id)?.poster,
  focusX: f.focusX,
  resume: f.resume,
  credits: credits[f.id] ?? [],
  file: files[f.id],
  seasons: seasons[f.id],
  trailers: trailers[f.id] ?? [],
})

export const allSeries: typeof Demo.allSeries = () => featured.filter((f) => f.kind === 'series').map(detail)

export const getTitle: typeof Demo.getTitle = (id) => {
  const f = featured.find((x) => x.id === id)
  return f ? detail(f) : undefined
}

export const similarTo: typeof Demo.similarTo = (t) => browseItems.filter((b) => b.title !== t.title && t.genres.includes(b.genre))
