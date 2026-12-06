/*
 * The public demo's live TV (see open/mock.ts): the development demo's
 * invented channels, with the films and series channels showing the open
 * movies of the demo's library instead of works nobody may show here.
 */
import { makeTv } from '../../lib/tvGuide'
import type { TvData } from '../../lib/tvGuide'
import { t } from '../../i18n'
import { perLocale, say } from '../localized'

export type { TvData }

export type ChannelCategory = 'tnt' | 'general' | 'movies' | 'series' | 'news' | 'sport' | 'docs' | 'kids' | 'music' | 'regional' | 'international' | 'iptv'

export type Channel = {
  id: string
  number: number
  name: string
  short: string
  color: string
  category: ChannelCategory
  /** Logo URL (white on transparent), from the server. */
  logo?: string
}

export type Program = {
  id: string
  channel: string
  title: string
  subtitle?: string
  start: number
  end: number
  art?: { name: string; kind: 'backdrop' | 'still' }
  /** Programme picture from the guide (remote URL). */
  image?: string
}

/* The invented channels: their names said in the demo's language, like the rest of it. */
export const channels: Channel[] = perLocale(() => [
  { id: 'c1', number: 1, name: 'Horizon 1', short: 'H1', color: '#5b84ff', category: 'general' },
  { id: 'c2', number: 2, name: say('Cinéma Club', 'Cinema Club'), short: 'CC', color: '#d9a441', category: 'movies' },
  { id: 'c3', number: 3, name: say('Séries+', 'Series+'), short: 'S+', color: '#a07cf0', category: 'series' },
  { id: 'c4', number: 4, name: 'Info 24', short: '24', color: '#ef7b5b', category: 'news' },
  { id: 'c5', number: 5, name: 'Arena Sport', short: 'AS', color: '#34c27a', category: 'sport' },
  { id: 'c6', number: 6, name: say('Découverte', 'Discovery'), short: say('Dé', 'Di'), color: '#3fb6b0', category: 'docs' },
  { id: 'c7', number: 7, name: 'Ludo', short: 'Lu', color: '#ffb347', category: 'kids' },
  { id: 'c8', number: 8, name: say('Scène Live', 'Live Stage'), short: say('SL', 'LS'), color: '#ff5fae', category: 'music' },
])

type Slot = [title: string, minutes: number, subtitle?: string, art?: Program['art']]

const lineups = (): Record<string, Slot[]> => {
  const film = (year: number) => `${t.catalog.kinds.movie} · ${year}`
  const ep = (season: number, episode: number) => t.player.overlays.episodeShort(season, episode)
  const caminandes: Slot = ['Caminandes', 3, t.catalog.library.episode(1, 2, 'Gran Dillama'), { name: 'caminandes-still', kind: 'still' }]
  const doc = say('Documentaire', 'Documentary')
  const news = say('Le journal', 'The news')
  return {
    c1: [
      [news, 40, say('Édition de la mi-journée', 'Midday edition')],
      [say('Météo', 'Weather'), 10],
      [say('Le grand quiz', 'The big quiz'), 50, say('Jeu', 'Game show')],
      [say('Terres de France', 'Lands of France'), 60, say('Magazine · Le Jura en hiver', 'Magazine · The Jura in winter')],
      [say('La maison du phare', 'The Lighthouse House'), 95, say('Téléfilm', 'TV film')],
      [say('Ce soir', 'Tonight'), 75, 'Talk-show'],
    ],
    c2: [
      ['Sintel', 15, film(2010), { name: 'sintel-backdrop', kind: 'backdrop' }],
      [say('Ciné-débat', 'Film talk'), 30, 'Magazine'],
      ['Tears of Steel', 12, film(2012), { name: 'tos-backdrop', kind: 'backdrop' }],
      ['Big Buck Bunny', 10, film(2008), { name: 'bbb-backdrop', kind: 'backdrop' }],
      ['Elephants Dream', 11, film(2006), { name: 'ed-backdrop', kind: 'backdrop' }],
      [say('Les coulisses des films libres', 'Behind the open movies'), 45, doc],
    ],
    c3: [
      caminandes,
      [say('La maison du phare', 'The Lighthouse House'), 50, ep(2, 4)],
      [say('Brigade de nuit', 'Night Squad'), 55, ep(1, 2)],
      [say('Les voisins', 'The Neighbors'), 26, ep(3, 11)],
      caminandes,
      [say('Station polaire', 'Polar Station'), 52, ep(1, 6)],
    ],
    c4: [
      [news, 30, say('Toutes les demi-heures', 'Every half hour')],
      [say('Le point éco', 'Business update'), 30],
      [say('Le débat', 'The debate'), 60, say('Invités et éditorialistes', 'Guests and columnists')],
      ['Flash', 15],
      [say('Le journal du monde', 'World news'), 45],
    ],
    c5: [
      [say('Football : Lyon – Nantes', 'Football: Lyon – Nantes'), 110, say('Championnat · 14e journée', 'League · Matchday 14')],
      ['Tennis', 150, say('Quarts de finale', 'Quarter-finals')],
      [say('Le magazine du rugby', 'Rugby magazine'), 45],
      [say('Cyclisme', 'Cycling'), 30, say('Résumé de l’étape', 'Stage highlights')],
    ],
    c6: [
      [say('Les routes de l’Atlas', 'Roads of the Atlas'), 52, doc],
      [say('Océans profonds', 'Deep Oceans'), 55, say('Documentaire · Épisode 2', 'Documentary · Episode 2')],
      [say('Les bâtisseurs de cathédrales', 'The Cathedral Builders'), 50, say('Histoire', 'History')],
      [say('Vie sauvage', 'Wildlife'), 45, 'Nature'],
    ],
    c7: [
      [say('Dessins animés', 'Cartoons'), 30],
      [say('Les petits explorateurs', 'Little Explorers'), 25],
      [say('Atelier créatif', 'Craft Corner'), 20],
      [say('Mission planète', 'Mission Planet'), 25, say('Série animée', 'Animated series')],
    ],
    c8: [
      [say('Lumen Drift en concert', 'Lumen Drift live'), 90, 'Live · Satellites Tour'],
      ['Clips', 60, say('Nouveautés', 'New releases')],
      [say('Session acoustique', 'Acoustic session'), 45, 'Clara Vey'],
      ['Top 20', 60],
    ],
  }
}

const MIN = 60_000

/** The day's schedule for every channel, from 6 h before midnight to the end of tomorrow. */
function buildSchedule(): Program[] {
  const day = new Date()
  day.setHours(0, 0, 0, 0)
  const from = day.getTime() - 6 * 60 * MIN
  const to = day.getTime() + 48 * 60 * MIN
  const out: Program[] = []
  const all = lineups()
  channels.forEach((c, ci) => {
    const lineup = all[c.id]
    // Stagger the channels so their programmes don't all change on the hour.
    let t = from + ((ci * 17) % 60) * MIN
    let i = 0
    while (t < to) {
      const [title, minutes, subtitle, art] = lineup[i % lineup.length]
      out.push({ id: `${c.id}-${i}`, channel: c.id, title, subtitle, start: t, end: t + minutes * MIN, art })
      t += minutes * MIN
      i += 1
    }
  })
  return out
}

export const schedule: Program[] = perLocale(buildSchedule)

export const demoTv: TvData = perLocale(() => makeTv(channels, schedule, 'demo'))
