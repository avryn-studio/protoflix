import type * as Demo from '../history'
import { formatDate, formatTime } from '../../i18n'
import { perLocale, say } from '../localized'

const capitalize = (s: string) => s.charAt(0).toLocaleUpperCase() + s.slice(1)

/* The public demo's watch history (see open/mock.ts), most recent first, said in the demo's language. */
export const history: typeof Demo.history = perLocale(() => {
  const day = (daysAgo: number, h = 0, m = 0) => {
    const d = new Date()
    d.setDate(d.getDate() - daysAgo)
    d.setHours(h, m, 0, 0)
    return d
  }
  const browser = say('Ce navigateur', 'This browser')
  const tv = say('TV du salon', 'Living room TV')
  return [
    { key: 'h1', id: 'm_sintel', progress: 0.4, day: 'today', at: formatTime(day(0, 21, 40)), device: browser },
    { key: 'h2', id: 'm_caminandes', season: 1, episode: 2, progress: 0.3, day: 'yesterday', at: formatTime(day(1, 18, 5)), device: tv },
    { key: 'h3', id: 'm_bbb', progress: 1, day: 'week', at: capitalize(formatDate(day(4), { weekday: 'long' })), device: tv },
    { key: 'h4', id: 'm_ed', progress: 1, day: 'earlier', at: formatDate(day(43), { day: 'numeric', month: 'short' }), device: browser },
  ]
})
