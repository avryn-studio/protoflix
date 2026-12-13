/*
 * Link inspection, as the server does it before queueing (POST /downloads/inspect):
 * 1. a file host Mega-Debrid supports and currently serves → through Mega-Debrid;
 * 2. otherwise → direct, but only if the link really serves a file
 *    (type, size and name read from the response headers);
 * 3. anything else (a web page, a missing file, an unreachable host) → error.
 * Demo: decided from the URL alone; the server checks for real.
 */

import { t } from '../../i18n'

/** announced: only Mega-Debrid's list says it is served; working and refused: seen by the server; down: the list says so. */
export type HostStatus = 'announced' | 'working' | 'slow' | 'refused' | 'down'
/** domains: every machine name of the host (turbobit.net, trbt.cc…); host alone when absent. */
export type Host = {
  host: string
  name: string
  status: HostStatus
  domains?: string[]
  servedAt?: string | null
  refusedAt?: string | null
  /** null or absent: Mega-Debrid does not say. */
  quota?: { unlimited: boolean; bytes_per_day: number | null } | null
  /** Bytes this server received from it today. */
  usedToday?: number
}

/**
 * Hosts Mega-Debrid supports, with their current state (the server reads the
 * live list from the service and refreshes it).
 */
export const debridHosts: Host[] = [
  // i18n-ignore: host or file names (demo data)
  { host: '1fichier.com', name: '1fichier', status: 'announced', quota: { unlimited: true, bytes_per_day: null } },
  // i18n-ignore: host or file names (demo data)
  { host: 'uptobox.com', name: 'Uptobox', status: 'down' },
  // i18n-ignore: host or file names (demo data)
  { host: 'rapidgator.net', name: 'Rapidgator', status: 'slow' },
  // i18n-ignore: host or file names (demo data)
  { host: 'mega.nz', name: 'MEGA', status: 'announced', quota: { unlimited: true, bytes_per_day: null } },
  // i18n-ignore: host or file names (demo data)
  { host: 'turbobit.net', name: 'Turbobit', status: 'working', quota: { unlimited: false, bytes_per_day: 80e9 }, usedToday: 12.4e9 },
  // i18n-ignore: host or file names (demo data)
  { host: 'nitroflare.com', name: 'Nitroflare', status: 'announced', quota: { unlimited: true, bytes_per_day: null } },
  // i18n-ignore: host or file names (demo data)
  { host: 'mediafire.com', name: 'MediaFire', status: 'announced', quota: { unlimited: true, bytes_per_day: null } },
  // i18n-ignore: host or file names (demo data)
  { host: 'uploaded.net', name: 'Uploaded', status: 'announced', quota: { unlimited: true, bytes_per_day: null } },
  // i18n-ignore: host or file names (demo data)
  { host: 'katfile.com', name: 'Katfile', status: 'announced', quota: { unlimited: true, bytes_per_day: null } },
  // i18n-ignore: host or file names (demo data)
  { host: 'ddownload.com', name: 'DDownload', status: 'down', quota: { unlimited: false, bytes_per_day: 10e9 } },
]

/** The host of the list a link points to (the machine or one of its parents), if any. */
export function hostOf(raw: string, hosts: Host[]): Host | undefined {
  let host: string
  try {
    host = new URL(raw.trim()).hostname.toLowerCase().replace(/^www\./, '')
  } catch {
    return undefined
  }
  return hosts.find((h) => (h.domains ?? [h.host]).some((d) => host === d || host.endsWith(`.${d}`)))
}

/** Where the real file name came from: the link itself, or asked to Mega-Debrid / the host. */
export type NameSource = 'link' | 'debrid' | 'host'

export type Inspection =
  | { route: 'debrid'; host: string; name: string; nameSource: NameSource; sizeMb: number; type: string; note?: string }
  | { route: 'direct'; host: string; name: string; nameSource: NameSource; sizeMb: number; type: string; note?: string }
  /** hostDown: the host is down at Mega-Debrid (rather than the link not serving a file). */
  | { route: 'invalid'; host: string; reason: string; hostDown?: boolean }

type FileGroup = 'video' | 'audio' | 'archive' | 'disc' | 'image'

/** Known extensions: their group and the format's name (said in the language shown by typeName). */
const types: Record<string, [FileGroup, string]> = {
  mkv: ['video', 'MKV'],
  mp4: ['video', 'MP4'],
  avi: ['video', 'AVI'],
  mov: ['video', 'MOV'],
  m4v: ['video', 'M4V'],
  ts: ['video', 'TS'],
  webm: ['video', 'WebM'],
  mp3: ['audio', 'MP3'],
  flac: ['audio', 'FLAC'],
  m4a: ['audio', 'M4A'],
  zip: ['archive', 'ZIP'],
  rar: ['archive', 'RAR'],
  '7z': ['archive', '7z'],
  iso: ['disc', 'ISO'],
  jpg: ['image', 'JPEG'],
  png: ['image', 'PNG'],
}

const typeName = (ext: string) => {
  const [group, format] = types[ext]
  return t.downloads.inspect[group](format)
}

/*
 * Demo stand-in for the names Mega-Debrid returns for links that don't carry
 * one (1fichier, Uptobox…): its link-info call gives the real file name and size.
 */
// The public demo: the open movies' own files.
const hostedNames = import.meta.env.VITE_DEMO_OPEN === 'true' ? ['Sintel.2010.1080p.mkv', 'tears_of_steel_1080p.mov', 'big_buck_bunny_1080p_h264.mov'] : !(import.meta.env.VITE_DEMO === 'true') ? [] : [
  // i18n-ignore: host or file names (demo data)
  'Interstellar.2014.2160p.UHD.BluRay.x265.10bit.HDR.DTS-HD.MA.5.1-SWTYBLZ.mkv',
  // i18n-ignore: host or file names (demo data)
  'Daft.Punk-Random.Access.Memories-24BIT-WEB-FLAC-2013-MOD.zip',
  // i18n-ignore: host or file names (demo data)
  'Arcane.S02E03.MULTi.1080p.NF.WEB-DL.x264-AMB.mkv',
  // i18n-ignore: host or file names (demo data)
  'Stromae - Racine carrée (2013) [FLAC].zip',
  // i18n-ignore: host or file names (demo data)
  'Dune.2021.1080p.BluRay.x264-GRP.mkv',
  // i18n-ignore: host or file names (demo data)
  'Conference.Trous.Noirs.2024.1080p.WEB.mkv',
]

const typeOf = (name: string) => {
  const ext = name.split('.').pop()!.toLowerCase()
  return types[ext] ? typeName(ext) : t.downloads.inspect.file
}

const hash = (s: string) => {
  let h = 0
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) >>> 0
  return h
}

/** The file name a link points to, wherever the host puts it (path or query). */
function fileNameOf(url: URL) {
  const parts = decodeURIComponent(url.pathname + url.search)
    .split(/[/?&=]/)
    .filter(Boolean)
  return [...parts].reverse().find((p) => /\.[a-z0-9]{2,4}$/i.test(p)) ?? ''
}

export function inspect(raw: string, debridHosters: boolean): Inspection {
  let url: URL
  try {
    url = new URL(raw.trim())
  } catch {
    return { route: 'invalid', host: '', reason: t.downloads.inspect.badAddress }
  }
  const host = url.hostname.replace(/^www\./, '')
  const name = fileNameOf(url)
  const ext = name.includes('.') ? name.split('.').pop()!.toLowerCase() : ''
  const sizeMb = 300 + (hash(raw) % 7000)
  const known = debridHosts.find((h) => host === h.host || host.endsWith(`.${h.host}`))

  if (debridHosters && known && known.status !== 'down') {
    // No name in the link: Mega-Debrid's link info gives it.
    const real = name || (hostedNames[hash(raw) % hostedNames.length] ?? '')
    return {
      route: 'debrid',
      host,
      name: real,
      nameSource: name ? 'link' : 'debrid',
      sizeMb,
      type: typeOf(real),
      note: known.status === 'slow' ? t.downloads.inspect.hostSlow(known.name) : undefined,
    }
  }
  if (debridHosters && known && known.status === 'down') {
    // The host is down at Mega-Debrid: try directly, but only if it is a real file link.
    if (ext && types[ext] && !/^(uptobox|ddownload)/.test(host)) {
      return { route: 'direct', host, name, nameSource: 'link', sizeMb, type: typeName(ext), note: t.downloads.inspect.hostDownDirect(known.name) }
    }
    return { route: 'invalid', host, reason: t.downloads.inspect.hostDown(known.name), hostDown: true }
  }
  if (/\b404\b|introuvable|not-found/i.test(url.pathname)) {
    return { route: 'invalid', host, reason: t.downloads.inspect.notFound }
  }
  if (!ext || !types[ext]) {
    return { route: 'invalid', host, reason: t.downloads.inspect.webPage }
  }
  return { route: 'direct', host, name, nameSource: 'link', sizeMb, type: typeName(ext) }
}
