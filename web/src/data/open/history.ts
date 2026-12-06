import type * as Demo from '../history'

/* The public demo's watch history (see open/mock.ts), most recent first. */
export const history: typeof Demo.history = [
  { key: 'h1', id: 'm_sintel', progress: 0.4, day: 'today', at: '21 h 40', device: 'Ce navigateur' },
  { key: 'h2', id: 'm_caminandes', season: 1, episode: 2, progress: 0.3, day: 'yesterday', at: '18 h 05', device: 'TV du salon' },
  { key: 'h3', id: 'm_bbb', progress: 1, day: 'week', at: 'Samedi', device: 'TV du salon' },
  { key: 'h4', id: 'm_ed', progress: 1, day: 'earlier', at: '24 oct.', device: 'Ce navigateur' },
]
