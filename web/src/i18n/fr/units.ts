/* Units the shared formatters (i18n/format.ts) put after numbers. */
const units = {
  /** Decimal byte units, from the byte up. */
  bytes: ['o', 'Ko', 'Mo', 'Go', 'To', 'Po'],
  bitrate: { kbps: 'kb/s', mbps: 'Mb/s' },
  rate: (mbPerSecond: string) => `${mbPerSecond} Mo/s`,
  seconds: (s: number) => `${s} s`,
  minutes: (m: number) => `${m} min`,
  /** Time left in a film or an episode, formatted first (formatLeft): « 1 h 56 min restantes ». */
  left: (time: string, minutes: number) => `${time} ${minutes > 1 ? 'restantes' : 'restante'}`,
  minSec: (m: number, s: string) => `${m} min ${s} s`,
  hourMin: (h: number, m: string) => `${h} h ${m} min`,
  dayHour: (d: number, h: number) => `${d} j ${h} h`,
  underAMinute: 'Moins d’une minute',
  justNow: 'à l’instant',
  /** 20:45 said the French way: « 20 h 45 ». */
  timeOfDay: (hhmm: string) => hhmm.replace(':', ' h '),
}

export default units
