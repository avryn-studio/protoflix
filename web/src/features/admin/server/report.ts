/* Shape of GET /api/v1/admin/server (schema ServerHealth). */

export type Storage = {
  id: string
  label: string
  path: string
  used_bytes: number
  free_bytes?: number
  total_bytes?: number
  quota_bytes: number | null
  note?: string
}

export type Report = {
  version: string
  build: string
  uptime_ms: number
  os: string
  arch: string
  cpus: number
  go_version: string
  engine: { name: string; version?: string; state: 'ok' | 'missing' | 'broken'; path?: string }
  database: { name: string; version?: string; state: 'ok' | 'down' }
  /** `hardware`: the encoder of the hardware chain, tried at start-up; absent without one. */
  encoding: { software: 'available' | 'unavailable' | 'no_engine'; hardware?: string }
  accel: unknown[]
  storage: Storage[]
}

/** Under a tenth of the disk free: said before writing stops. */
export const isLow = (s: Storage) => !!s.total_bytes && (s.free_bytes ?? 0) / s.total_bytes < 0.1

/** The nearly full disks, once each: the server's folders often share one. */
export function lowDisks(storage: Storage[]): Storage[] {
  const seen = new Set<string>()
  return storage.filter((s) => {
    const disk = `${s.total_bytes}/${s.free_bytes}`
    if (!isLow(s) || seen.has(disk)) return false
    seen.add(disk)
    return true
  })
}
