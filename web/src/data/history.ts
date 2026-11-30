/*
 * Watch history (synthetic demo data), most recent first. Progress 1 means
 * finished; anything below is where the viewer stopped.
 */
export type HistoryEntry = {
  key: string
  id: string
  season?: number
  episode?: number
  progress: number
  day: 'today' | 'yesterday' | 'week' | 'earlier'
  at: string
  device: string
}

export const history: HistoryEntry[] = [
  { key: 'h1', id: 'm_mandalorian', season: 2, episode: 3, progress: 0.38, day: 'today', at: '21 h 40', device: 'Ce navigateur' },
  { key: 'h2', id: 'm_interstellar', progress: 0.57, day: 'today', at: '14 h 05', device: 'TV du salon' },
  { key: 'h3', id: 'm_tlou', season: 1, episode: 3, progress: 0.48, day: 'yesterday', at: '22 h 15', device: 'TV du salon' },
  { key: 'h4', id: 'm_severance', season: 1, episode: 9, progress: 0.62, day: 'yesterday', at: '20 h 30', device: 'Ce navigateur' },
  { key: 'h5', id: 'm_dune2', progress: 1, day: 'week', at: 'Samedi', device: 'TV du salon' },
  { key: 'h6', id: 'm_andor', season: 1, episode: 7, progress: 0.3, day: 'week', at: 'Vendredi', device: 'Tablette de Camille' },
  { key: 'h7', id: 'b_3', progress: 1, day: 'week', at: 'Jeudi', device: 'Ce navigateur' },
  { key: 'h8', id: 'm_foundation', season: 1, episode: 1, progress: 0.2, day: 'week', at: 'Mercredi', device: 'TV du salon' },
  { key: 'h9', id: 'm_arcane', season: 1, episode: 6, progress: 1, day: 'earlier', at: '28 oct.', device: 'TV du salon' },
  { key: 'h10', id: 'm_br2049', progress: 1, day: 'earlier', at: '24 oct.', device: 'Ce navigateur' },
  { key: 'h11', id: 'b_1', progress: 1, day: 'earlier', at: '19 oct.', device: 'Tablette de Camille' },
]
