/*
 * The public demo's live TV (see open/mock.ts): the development demo's
 * invented channels, with the films and series channels showing the open
 * movies of the demo's library instead of works nobody may show here.
 */
import { makeTv } from '../../lib/tvGuide'
import type { TvData } from '../../lib/tvGuide'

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

export const channels: Channel[] = [
  { id: 'c1', number: 1, name: 'Horizon 1', short: 'H1', color: '#5b84ff', category: 'general' },
  { id: 'c2', number: 2, name: 'Cinéma Club', short: 'CC', color: '#d9a441', category: 'movies' },
  { id: 'c3', number: 3, name: 'Séries+', short: 'S+', color: '#a07cf0', category: 'series' },
  { id: 'c4', number: 4, name: 'Info 24', short: '24', color: '#ef7b5b', category: 'news' },
  { id: 'c5', number: 5, name: 'Arena Sport', short: 'AS', color: '#34c27a', category: 'sport' },
  { id: 'c6', number: 6, name: 'Découverte', short: 'Dé', color: '#3fb6b0', category: 'docs' },
  { id: 'c7', number: 7, name: 'Ludo', short: 'Lu', color: '#ffb347', category: 'kids' },
  { id: 'c8', number: 8, name: 'Scène Live', short: 'SL', color: '#ff5fae', category: 'music' },
]

type Slot = [title: string, minutes: number, subtitle?: string, art?: Program['art']]

const lineups: Record<string, Slot[]> = {
  c1: [
    ['Le journal', 40, 'Édition de la mi-journée'],
    ['Météo', 10],
    ['Le grand quiz', 50, 'Jeu'],
    ['Terres de France', 60, 'Magazine · Le Jura en hiver'],
    ['La maison du phare', 95, 'Téléfilm'],
    ['Ce soir', 75, 'Talk-show'],
  ],
  c2: [
    ['Sintel', 15, 'Film · 2010', { name: 'sintel-backdrop', kind: 'backdrop' }],
    ['Ciné-débat', 30, 'Magazine'],
    ['Tears of Steel', 12, 'Film · 2012', { name: 'tos-backdrop', kind: 'backdrop' }],
    ['Big Buck Bunny', 10, 'Film · 2008', { name: 'bbb-backdrop', kind: 'backdrop' }],
    ['Elephants Dream', 11, 'Film · 2006', { name: 'ed-backdrop', kind: 'backdrop' }],
    ['Les coulisses des films libres', 45, 'Documentaire'],
  ],
  c3: [
    ['Caminandes', 3, 'S1 Ép. 2 · Gran Dillama', { name: 'caminandes-still', kind: 'still' }],
    ['La maison du phare', 50, 'S2 Ép. 4'],
    ['Brigade de nuit', 55, 'S1 Ép. 2'],
    ['Les voisins', 26, 'S3 Ép. 11'],
    ['Caminandes', 3, 'S1 Ép. 2 · Gran Dillama', { name: 'caminandes-still', kind: 'still' }],
    ['Station polaire', 52, 'S1 Ép. 6'],
  ],
  c4: [
    ['Le journal', 30, 'Toutes les demi-heures'],
    ['Le point éco', 30],
    ['Le débat', 60, 'Invités et éditorialistes'],
    ['Flash', 15],
    ['Le journal du monde', 45],
  ],
  c5: [
    ['Football : Lyon – Nantes', 110, 'Championnat · 14e journée'],
    ['Tennis', 150, 'Quarts de finale'],
    ['Le magazine du rugby', 45],
    ['Cyclisme', 30, 'Résumé de l’étape'],
  ],
  c6: [
    ['Les routes de l’Atlas', 52, 'Documentaire'],
    ['Océans profonds', 55, 'Documentaire · Épisode 2'],
    ['Les bâtisseurs de cathédrales', 50, 'Histoire'],
    ['Vie sauvage', 45, 'Nature'],
  ],
  c7: [
    ['Dessins animés', 30],
    ['Les petits explorateurs', 25],
    ['Atelier créatif', 20],
    ['Mission planète', 25, 'Série animée'],
  ],
  c8: [
    ['Lumen Drift en concert', 90, 'Live · Satellites Tour'],
    ['Clips', 60, 'Nouveautés'],
    ['Session acoustique', 45, 'Clara Vey'],
    ['Top 20', 60],
  ],
}

const MIN = 60_000

/** The day's schedule for every channel, from 6 h before midnight to the end of tomorrow. */
function buildSchedule(): Program[] {
  const day = new Date()
  day.setHours(0, 0, 0, 0)
  const from = day.getTime() - 6 * 60 * MIN
  const to = day.getTime() + 48 * 60 * MIN
  const out: Program[] = []
  channels.forEach((c, ci) => {
    const lineup = lineups[c.id]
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

export const schedule = buildSchedule()


export const demoTv = makeTv(channels, schedule, 'demo')
