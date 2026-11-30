import { formatDate, formatNumber, t } from '../../i18n'
import type { PrivatePhoto } from './uploads'

/* What the photo grid computes: shapes, months, places. */

/** The camera's clock (no zone), or the day it arrived. */
export const whenOf = (p: PrivatePhoto) => new Date(p.taken_at ?? p.created_at)

/** Width over height as the thumbnail shows it: EXIF 5 to 8 turn the picture a quarter. */
export const ratioOf = (p: Pick<PrivatePhoto, 'width' | 'height' | 'orientation'>) => {
  if (!p.width || !p.height) return 1
  const r = p.orientation >= 5 && p.orientation <= 8 ? p.height / p.width : p.width / p.height
  return Math.max(0.4, Math.min(3, r))
}

/** Months, newest first, each with its photos (the server's order kept inside). */
export function byMonth(list: PrivatePhoto[]): { key: string; label: string; photos: PrivatePhoto[] }[] {
  const groups = new Map<string, PrivatePhoto[]>()
  for (const p of [...list].sort((a, b) => whenOf(b).getTime() - whenOf(a).getTime())) {
    const d = whenOf(p)
    const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
    groups.set(key, [...(groups.get(key) ?? []), p])
  }
  return [...groups].map(([key, photos]) => {
    const label = formatDate(whenOf(photos[0]), { month: 'long', year: 'numeric' })
    return { key, label: label.charAt(0).toLocaleUpperCase() + label.slice(1), photos }
  })
}

/** « 48,8566° N · 2,3522° E », in the interface's numbers. */
export function coords(lat: number, lon: number) {
  const c = t.catalog.myLibrary.compass
  return `${formatNumber(Math.abs(lat), 4)}° ${lat >= 0 ? c.n : c.s} · ${formatNumber(Math.abs(lon), 4)}° ${lon >= 0 ? c.e : c.w}`
}
