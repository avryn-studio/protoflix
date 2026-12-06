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

const base = import.meta.env.BASE_URL

const licence = (v: string) => ({ role: 'Licence', names: [`Creative Commons Attribution ${v}`, '© Blender Foundation'] })

const credits: Record<string, TitleDetail['credits']> = {
  m_sintel: [
    { role: 'Réalisation', names: ['Colin Levy'] },
    { role: 'Voix', names: ['Halina Reijn', 'Thom Hoffman'] },
    { role: 'Musique', names: ['Jan Morgenstern'] },
    licence('3.0'),
  ],
  m_tos: [
    { role: 'Réalisation', names: ['Ian Hubert'] },
    { role: 'Avec', names: ['Derek de Lint', 'Sergio Hasselbaink', 'Vanja Rukavina', 'Denise Rebergen'] },
    licence('3.0'),
  ],
  m_bbb: [
    { role: 'Réalisation', names: ['Sacha Goedegebure'] },
    { role: 'Musique', names: ['Jan Morgenstern'] },
    licence('3.0'),
  ],
  m_ed: [
    { role: 'Réalisation', names: ['Bassam Kurdali'] },
    { role: 'Voix', names: ['Tygo Gernandt', 'Cas Jansen'] },
    { role: 'Musique', names: ['Jan Morgenstern'] },
    licence('2.5'),
  ],
  m_caminandes: [{ role: 'Création', names: ['Pablo Vazquez'] }, licence('3.0')],
}

/* What ffprobe read from each published file. */
const files: Record<string, TitleDetail['file']> = {
  m_sintel: {
    container: 'Matroska (MKV)',
    size: '1,18 Go',
    video: '1080p · H.264',
    dimensions: '1920 × 818',
    audio: ['Anglais · AC-3 5.1'],
    subtitles: ['Allemand', 'Anglais', 'Espagnol', 'Français', 'Italien', 'Néerlandais', 'Polonais', 'Portugais', 'Russe', 'Vietnamien'],
  },
  m_tos: { container: 'QuickTime (MOV)', size: '584 Mo', video: '1080p · H.264', dimensions: '1920 × 800', audio: ['Anglais · MP3 stéréo'], subtitles: [] },
  m_bbb: { container: 'QuickTime (MOV)', size: '725 Mo', video: '1080p · H.264', dimensions: '1920 × 1080', audio: ['Sans dialogue · AAC 5.1'], subtitles: [] },
  m_ed: { container: 'QuickTime (MOV)', size: '327 Mo', video: '576p · H.264', dimensions: '1024 × 576', audio: ['Anglais · AAC stéréo'], subtitles: [] },
  m_caminandes: { container: 'MP4', size: '126 Mo', video: '1080p · H.264', dimensions: '1920 × 1080', audio: ['Sans dialogue · AAC stéréo'], subtitles: [] },
}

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
const seasons: Record<string, Season[]> = {
  m_caminandes: [{ n: 1, episodes: [{ n: 2, title: 'Gran Dillama', runtime: '2 min', progress: 0.3, focusX: 0.5, still: `${base}open/caminandes-still-800.webp` }] }],
}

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
