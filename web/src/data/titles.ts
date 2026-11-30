/*
 * Title pages (synthetic demo data). Everything a title page shows comes
 * from here: the featured titles with their key art, and the catalogue
 * titles that only have a poster. Track lists mirror what the analysis
 * would report for a file with those badges; nothing here claims more.
 */
import { browseItems, featured, resume } from './mock'
import type { ArtworkSpec, MediaKind, MediaSummary, TechBadge } from './types'

export type Episode = {
  n: number
  title: string
  runtime: string
  /** 0..1 when started, 1 when watched. */
  progress?: number
  /** Crop of the key art used as a stand-in still. */
  focusX: number
  /** The episode's own still (server artwork URL), when there is one. */
  still?: string
}

export type Season = { n: number; episodes: Episode[] }

export type TitleDetail = {
  id: string
  kind: MediaKind
  title: string
  year: number
  genres: string[]
  extent: string
  synopsis: string
  badges: TechBadge[]
  artwork: ArtworkSpec
  tint: string
  backdrop?: string
  /** Size set of the backdrop: key art, or an episode still when that is all there is. */
  backdropKind?: 'backdrop' | 'still'
  logo?: string
  poster?: string
  focusX?: number
  resume?: MediaSummary['resume']
  credits: { role: string; names: string[] }[]
  file: {
    container: string
    size: string
    video: string
    /** The picture's real size (« 3840 × 1600 »), when the analysis gives it. */
    dimensions?: string
    audio: string[]
    subtitles: string[]
  }
  seasons?: Season[]
  /** Trailers and extras, as listed by the metadata provider. */
  trailers: Trailer[]
  /** Still downloading (ADR 0048): how far, and when it can be watched without waiting. */
  arrival?: { percent: number; watchable_in_s: number; paused: boolean }
}

/**
 * A trailer. The metadata provider (TMDB) lists the official uploads with their
 * language, served by YouTube (theater only: nothing covers YouTube's player).
 * Local trailers are files next to the title ("…-trailer.mkv"), played by
 * ProtoFlix itself: those are the only ones used as a background.
 */
export type Trailer = {
  id: string
  title: string
  kind: 'trailer' | 'teaser' | 'extra'
  lang: 'VF' | 'VOSTFR' | 'VO'
  source: 'youtube' | 'local'
  /** Local trailers: the file the server streams, and its type with codecs (for canPlayType). */
  src?: string
  mime?: string
  /** Server trailers: their language as a name (« Anglais »), absent when unknown. */
  label?: string
  /** Server trailers: already in the viewer's order, kept as they come. */
  ordered?: boolean
}

const yt = (id: string, title: string, lang: Trailer['lang']): Trailer => ({ id, title, kind: 'trailer', lang, source: 'youtube' })

/* Official uploads, French versions first where they exist. */
const trailers: Record<string, Trailer[]> = {
  m_dune2: [yt('xsTnE532KAo', 'Bande-annonce officielle 3', 'VF'), yt('dlo50NIhp3w', 'Bande-annonce officielle 1', 'VF'), yt('WUBQdC__fC4', 'Official Trailer', 'VO')],
  m_br2049: [yt('O4C5cwSbXZ8', 'Bande-annonce officielle', 'VF'), yt('gCcx85zbxz4', 'Official Trailer', 'VO'), yt('hbpREOCDCSY', 'Official Trailer 2', 'VO')],
  m_interstellar: [yt('HsPP6xSzQoE', 'Bande-annonce officielle', 'VF'), yt('0vxOhd4qlnA', 'Trailer 3', 'VO')],
  m_mandalorian: [yt('3QJypub6Yag', 'Bande-annonce', 'VF'), yt('Bm56LCqMXm8', 'Saison 3 · bande-annonce', 'VF'), yt('aOC8E8z_ifw', 'Official Trailer', 'VO')],
  m_arcane: [yt('8sQf3j_LTzk', 'Bande-annonce', 'VF'), yt('4Ps6nV4wiCE', 'Official Trailer', 'VO'), yt('s4cqzF6tMBQ', 'Season 2 · trailer', 'VO')],
}


const credits: Record<string, TitleDetail['credits']> = {
  'The Mandalorian': [
    { role: 'Création', names: ['Jon Favreau'] },
    { role: 'Avec', names: ['Pedro Pascal', 'Katee Sackhoff', 'Carl Weathers'] },
  ],
  'Dune : Deuxième partie': [
    { role: 'Réalisation', names: ['Denis Villeneuve'] },
    { role: 'Avec', names: ['Timothée Chalamet', 'Zendaya', 'Rebecca Ferguson'] },
  ],
  'Blade Runner 2049': [
    { role: 'Réalisation', names: ['Denis Villeneuve'] },
    { role: 'Avec', names: ['Ryan Gosling', 'Harrison Ford', 'Ana de Armas'] },
  ],
  Interstellar: [
    { role: 'Réalisation', names: ['Christopher Nolan'] },
    { role: 'Avec', names: ['Matthew McConaughey', 'Anne Hathaway', 'Jessica Chastain'] },
  ],
  Arcane: [
    { role: 'Création', names: ['Christian Linke', 'Alex Yee'] },
    { role: 'Voix', names: ['Hailee Steinfeld', 'Ella Purnell', 'Kevin Alexander'] },
  ],
  'The Last of Us': [
    { role: 'Création', names: ['Craig Mazin', 'Neil Druckmann'] },
    { role: 'Avec', names: ['Pedro Pascal', 'Bella Ramsey'] },
  ],
  Severance: [
    { role: 'Création', names: ['Dan Erickson'] },
    { role: 'Avec', names: ['Adam Scott', 'Britt Lower', 'Patricia Arquette'] },
  ],
  Andor: [
    { role: 'Création', names: ['Tony Gilroy'] },
    { role: 'Avec', names: ['Diego Luna', 'Stellan Skarsgård', 'Genevieve O’Reilly'] },
  ],
  Fondation: [
    { role: 'Création', names: ['David S. Goyer', 'Josh Friedman'] },
    { role: 'Avec', names: ['Jared Harris', 'Lee Pace', 'Lou Llobell'] },
  ],
  Inception: [
    { role: 'Réalisation', names: ['Christopher Nolan'] },
    { role: 'Avec', names: ['Leonardo DiCaprio', 'Joseph Gordon-Levitt', 'Elliot Page'] },
  ],
  Avatar: [
    { role: 'Réalisation', names: ['James Cameron'] },
    { role: 'Avec', names: ['Sam Worthington', 'Zoe Saldaña', 'Sigourney Weaver'] },
  ],
  Matrix: [
    { role: 'Réalisation', names: ['Lana Wachowski', 'Lilly Wachowski'] },
    { role: 'Avec', names: ['Keanu Reeves', 'Carrie-Anne Moss', 'Laurence Fishburne'] },
  ],
  'Mad Max : Fury Road': [
    { role: 'Réalisation', names: ['George Miller'] },
    { role: 'Avec', names: ['Tom Hardy', 'Charlize Theron', 'Nicholas Hoult'] },
  ],
  'Avengers : Endgame': [
    { role: 'Réalisation', names: ['Anthony Russo', 'Joe Russo'] },
    { role: 'Avec', names: ['Robert Downey Jr.', 'Chris Evans', 'Scarlett Johansson'] },
  ],
  'Les Gardiens de la Galaxie': [
    { role: 'Réalisation', names: ['James Gunn'] },
    { role: 'Avec', names: ['Chris Pratt', 'Zoe Saldaña', 'Dave Bautista'] },
  ],
  'Black Panther': [
    { role: 'Réalisation', names: ['Ryan Coogler'] },
    { role: 'Avec', names: ['Chadwick Boseman', 'Michael B. Jordan', 'Lupita Nyong’o'] },
  ],
  'Hunger Games': [
    { role: 'Réalisation', names: ['Gary Ross'] },
    { role: 'Avec', names: ['Jennifer Lawrence', 'Josh Hutcherson', 'Liam Hemsworth'] },
  ],
  'Spider-Man : No Way Home': [
    { role: 'Réalisation', names: ['Jon Watts'] },
    { role: 'Avec', names: ['Tom Holland', 'Zendaya', 'Benedict Cumberbatch'] },
  ],
  'Iron Man': [
    { role: 'Réalisation', names: ['Jon Favreau'] },
    { role: 'Avec', names: ['Robert Downey Jr.', 'Gwyneth Paltrow', 'Jeff Bridges'] },
  ],
  'Avengers : Infinity War': [
    { role: 'Réalisation', names: ['Anthony Russo', 'Joe Russo'] },
    { role: 'Avec', names: ['Robert Downey Jr.', 'Chris Hemsworth', 'Josh Brolin'] },
  ],
}

/** Poster-only catalogue titles: their own short synopsis and colour. */
const catalogue: Record<string, { synopsis: string; tint: string }> = {
  Inception: {
    synopsis:
      'Un voleur capable de s’introduire dans les rêves reçoit une mission inverse : y implanter une idée sans que sa cible ne s’en aperçoive.',
    tint: '#5d6f86',
  },
  Avatar: {
    synopsis:
      'Sur la lune Pandora, un ancien marine prend le contrôle d’un corps Na’vi et finit par épouser la cause de ceux qu’il devait infiltrer.',
    tint: '#2f7f9e',
  },
  Matrix: {
    synopsis:
      'Un programmeur découvre que le monde qu’il connaît est une simulation et rejoint la poignée d’humains qui la combattent.',
    tint: '#3f8a4f',
  },
  'Mad Max : Fury Road': {
    synopsis:
      'Dans un désert post-apocalyptique, Max et l’Imperator Furiosa fuient un tyran à bord d’un camion de guerre lancé à pleine vitesse.',
    tint: '#c4692d',
  },
  'Avengers : Endgame': {
    synopsis:
      'Après la victoire de Thanos, les Avengers survivants tentent l’impossible pour ramener la moitié de l’univers disparue.',
    tint: '#6a4fa0',
  },
  'Les Gardiens de la Galaxie': {
    synopsis:
      'Un aventurier de l’espace hâbleur s’associe à une bande de marginaux pour protéger un orbe convoité par un fanatique.',
    tint: '#b0563c',
  },
  'Black Panther': {
    synopsis: 'Devenu roi du Wakanda, T’Challa voit son trône et son pays menacés par un rival venu de l’extérieur.',
    tint: '#6b4fa8',
  },
  'Hunger Games': {
    synopsis:
      'Volontaire à la place de sa sœur, Katniss Everdeen entre dans une arène télévisée où un seul participant peut survivre.',
    tint: '#b7782f',
  },
  'Spider-Man : No Way Home': {
    synopsis:
      'Son identité révélée, Peter Parker demande l’aide de Doctor Strange, mais le sort tourne mal et ouvre la porte au multivers.',
    tint: '#b33a3a',
  },
  'Iron Man': {
    synopsis:
      'Captif dans une grotte, un industriel de l’armement construit une armure pour s’échapper et décide de changer de vie.',
    tint: '#b5443a',
  },
  'Avengers : Infinity War': {
    synopsis: 'Les Avengers et leurs alliés tentent d’empêcher Thanos de réunir les six Pierres d’Infinité.',
    tint: '#7a4a9a',
  },
}

/** What the analysis would list for a file with these badges. */
function fileFor(badges: TechBadge[]): TitleDetail['file'] {
  const uhd = badges.includes('4K UHD')
  const hdr = badges.includes('Dolby Vision') ? 'Dolby Vision' : badges.includes('HDR10') ? 'HDR10' : null
  const atmos = badges.includes('Dolby Atmos')
  const surround = atmos || badges.includes('5.1')
  return {
    container: 'Matroska (MKV)',
    size: uhd ? '58,4 Go' : '11,8 Go',
    video: uhd ? `2160p · HEVC Main 10${hdr ? ` · ${hdr}` : ''}` : '1080p · H.264 High',
    audio: atmos
      ? ['Anglais · TrueHD 7.1 Atmos', 'Français · E-AC-3 5.1', 'Anglais · AC-3 stéréo (commentaires)']
      : surround
        ? ['Anglais · DTS-HD MA 5.1', 'Français · AC-3 5.1']
        : ['Anglais · AAC stéréo', 'Français · AAC stéréo'],
    subtitles: ['Français (forcés)', 'Français', 'Anglais SDH'],
  }
}

/** Seasons of the two series. Episode names stay generic: the demo has no episode metadata. */
const seasonPlans: Record<string, { seasons: number; per: number; label: string; runtime: [number, number] }> = {
  'The Mandalorian': { seasons: 3, per: 8, label: 'Chapitre', runtime: [38, 52] },
  Arcane: { seasons: 2, per: 9, label: 'Épisode', runtime: [39, 44] },
  'The Last of Us': { seasons: 1, per: 9, label: 'Épisode', runtime: [44, 59] },
  Severance: { seasons: 1, per: 9, label: 'Épisode', runtime: [40, 57] },
  Andor: { seasons: 1, per: 12, label: 'Épisode', runtime: [40, 56] },
  Fondation: { seasons: 1, per: 10, label: 'Épisode', runtime: [54, 70] },
}

function seasonsFor(f: Pick<MediaSummary, 'kind' | 'title' | 'resume'>): Season[] | undefined {
  if (f.kind !== 'series') return undefined
  const plan = seasonPlans[f.title] ?? { seasons: 1, per: 8, label: 'Épisode', runtime: [40, 50] }
  // Where the viewer stands: from the resume label ("S2 Ép. 3"), else nothing watched.
  const at = f.resume?.label.match(/S(\d+) Ép\. (\d+)/)
  const [rs, re] = at ? [Number(at[1]), Number(at[2])] : [0, 0]
  let chapter = 0
  return Array.from({ length: plan.seasons }, (_, s) => ({
    n: s + 1,
    episodes: Array.from({ length: plan.per }, (_, e) => {
      chapter += 1
      const n = e + 1
      const before = s + 1 < rs || (s + 1 === rs && n < re)
      const current = s + 1 === rs && n === re
      const mins = plan.runtime[0] + ((chapter * 7) % (plan.runtime[1] - plan.runtime[0] + 1))
      return {
        n,
        title: plan.label === 'Chapitre' ? `Chapitre ${chapter}` : `Épisode ${n}`,
        runtime: `${mins} min`,
        progress: before ? 1 : current ? f.resume!.progress : undefined,
        focusX: ((chapter * 37) % 100) / 100,
      }
    }),
  }))
}

const fromFeatured = (f: MediaSummary): TitleDetail => ({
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
  logo: f.logo,
  poster: browseItems.find((b) => b.title === f.title)?.poster,
  focusX: f.focusX,
  resume: f.resume,
  credits: credits[f.title] ?? [],
  file: fileFor(f.badges),
  seasons: seasonsFor(f),
  trailers: trailers[f.id] ?? [],
})

/**
 * Series that only exist as episode stills in the demo (no key art, no
 * poster). Started ones carry the viewer's progress from the resume row.
 */
const stillSeries = [
  {
    id: 'm_tlou',
    title: 'The Last of Us',
    year: 2023,
    genres: ['Drame', 'Aventure'],
    synopsis:
      'Vingt ans après l’effondrement de la civilisation, un survivant endurci doit escorter une adolescente à travers des États-Unis dévastés.',
    still: 'tlou-still',
    tint: '#6f7a52',
    badges: ['4K UHD', 'Dolby Vision', '5.1'] as TechBadge[],
    focusX: 0.5,
  },
  {
    id: 'm_severance',
    title: 'Severance',
    year: 2022,
    genres: ['Thriller', 'Science-fiction'],
    synopsis:
      'Chez Lumon, des employés ont accepté une opération qui sépare leurs souvenirs de travail de leur vie privée, jusqu’à ce que l’un d’eux commence à douter.',
    still: 'severance-still',
    tint: '#3f6f8f',
    badges: ['4K UHD', 'Dolby Vision', 'Dolby Atmos'] as TechBadge[],
    focusX: 0.5,
  },
  {
    id: 'm_andor',
    title: 'Andor',
    year: 2022,
    genres: ['Science-fiction', 'Thriller'],
    synopsis:
      'Cinq ans avant la bataille de Scarif, un voleur sans cause se retrouve entraîné dans les débuts d’une rébellion contre l’Empire.',
    still: 'andor-still',
    tint: '#8a6a48',
    badges: ['4K UHD', 'HDR10', 'Dolby Atmos'] as TechBadge[],
    focusX: 0.5,
  },
  {
    id: 'm_foundation',
    title: 'Fondation',
    year: 2021,
    genres: ['Science-fiction', 'Drame'],
    synopsis:
      'Un mathématicien prédit la chute de l’Empire galactique et réunit une communauté d’exilés pour préserver le savoir de l’humanité.',
    still: 'foundation-still',
    tint: '#9a7a3e',
    badges: ['4K UHD', 'HDR10', '5.1'] as TechBadge[],
    focusX: 0.5,
  },
]

function fromStillSeries(x: (typeof stillSeries)[number]): TitleDetail {
  const r = resume.find((e) => e.mediaId === x.id)
  const label = r?.subtitle.split(' · ')[0]
  const base = { kind: 'series' as const, title: x.title, resume: r && label ? { label, remainingMin: r.remainingMin, progress: r.progress } : undefined }
  const seasons = seasonsFor(base)
  return {
    ...base,
    id: x.id,
    year: x.year,
    genres: x.genres,
    extent: seasons!.length > 1 ? `${seasons!.length} saisons` : '1 saison',
    synopsis: x.synopsis,
    badges: x.badges,
    artwork: r?.artwork ?? featured[0].artwork,
    tint: x.tint,
    backdrop: x.still,
    backdropKind: 'still',
    focusX: x.focusX,
    credits: credits[x.title] ?? [],
    file: fileFor(x.badges),
    seasons,
    trailers: [],
  }
}

/** Every series in the library, for the Séries catalogue. */
export function allSeries(): TitleDetail[] {
  return [...featured.filter((f) => f.kind === 'series').map(fromFeatured), ...stillSeries.map(fromStillSeries)]
}

const badgesFor = (badge?: string): TechBadge[] =>
  badge === '4K' ? ['4K UHD', '5.1'] : badge === 'HDR' ? ['4K UHD', 'HDR10', '5.1'] : ['1080p', '5.1']

/** Every title with a page, by id. A catalogue title that is also featured resolves to the featured one. */
export function getTitle(id: string): TitleDetail | undefined {
  const f = featured.find((x) => x.id === id)
  if (f) return fromFeatured(f)
  const st = stillSeries.find((x) => x.id === id)
  if (st) return fromStillSeries(st)
  const b = browseItems.find((x) => x.id === id)
  if (!b) return undefined
  const twin = featured.find((x) => x.title === b.title)
  if (twin) return fromFeatured(twin)
  const extra = catalogue[b.title]
  const [h, m] = b.runtime.split(' h ')
  const badges = badgesFor(b.badge)
  return {
    id: b.id,
    kind: 'movie',
    title: b.title,
    year: b.year,
    genres: [b.genre],
    extent: `${h} h ${m} min`,
    synopsis: extra?.synopsis ?? '',
    badges,
    artwork: b.artwork,
    tint: extra?.tint ?? '#5a5a62',
    poster: b.poster,
    credits: credits[b.title] ?? [],
    file: fileFor(badges),
    trailers: [],
  }
}


/** Catalogue titles sharing a genre with this one. */
export function similarTo(t: TitleDetail) {
  return browseItems.filter((b) => b.title !== t.title && t.genres.includes(b.genre))
}
