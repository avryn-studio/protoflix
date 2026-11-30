import type fr from '../fr/units'

const units: typeof fr = {
  bytes: ['B', 'KB', 'MB', 'GB', 'TB', 'PB'],
  bitrate: { kbps: 'kb/s', mbps: 'Mb/s' },
  rate: (mbPerSecond: string) => `${mbPerSecond} MB/s`,
  seconds: (s: number) => `${s}s`,
  minutes: (m: number) => `${m} min`,
  left: (time: string, _minutes: number) => `${time} left`,
  minSec: (m: number, s: string) => `${m}m ${s}s`,
  hourMin: (h: number, m: string) => `${h}h ${m}m`,
  dayHour: (d: number, h: number) => `${d}d ${h}h`,
  underAMinute: 'Under a minute',
  justNow: 'just now',
  timeOfDay: (hhmm: string) => hhmm,
}

export default units
