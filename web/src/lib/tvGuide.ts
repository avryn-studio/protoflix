import type { Channel, Program } from '../data/tv'
import { formatTime, t } from '../i18n'

/* A channel line-up and its guide (demo or a live source), and the times it shows. */

const MIN = 60_000

/** A channel line-up with its schedule, and the lookups the TV page needs. */
export type TvData = {
  source: 'demo' | 'freebox'
  channels: Channel[]
  schedule: Program[]
  channelOf: (id: string) => Channel
  programsOf: (channelId: string) => Program[]
  /** What is on now; a placeholder hour when the guide has nothing. */
  onAir: (channelId: string, now: number) => Program
  upNext: (channelId: string, now: number, count?: number) => Program[]
}

export function makeTv(chs: Channel[], sched: Program[], source: TvData['source']): TvData {
  const byChannel = new Map<string, Program[]>()
  for (const p of [...sched].sort((x, y) => x.start - y.start)) {
    const list = byChannel.get(p.channel) ?? []
    list.push(p)
    byChannel.set(p.channel, list)
  }
  const programsOf = (id: string) => byChannel.get(id) ?? []
  const channelOf = (id: string) => chs.find((c) => c.id === id) ?? chs[0]
  return {
    source,
    channels: chs,
    schedule: sched,
    channelOf,
    programsOf,
    onAir: (id, now) => {
      const found = programsOf(id).find((p) => p.start <= now && p.end > now)
      if (found) return found
      const hour = new Date(now)
      hour.setMinutes(0, 0, 0)
      const start = hour.getTime()
      return { id: `${id}-unknown-${start}`, channel: id, title: channelOf(id).name, subtitle: t.tv.noProgramme, start, end: start + 60 * MIN }
    },
    upNext: (id, now, count = 3) =>
      programsOf(id)
        .filter((p) => p.start >= now)
        .slice(0, count),
  }
}

/** « 20 h 45 » — a time of day, in the interface's language. */
export const fmtHour = (t: number) => formatTime(t)
