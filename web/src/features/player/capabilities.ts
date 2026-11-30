import type { components } from '../../api/schema'

/*
 * What this browser tells the server before a playback (POST /playback/sessions,
 * capabilities). By default only its profile: the server then sends H.264 SDR,
 * which every browser plays. When the browser proves, through its own decoder
 * (MediaCapabilities, for Media Source playback), that it plays HEVC — 10 bits,
 * 4K, and HDR10 on an HDR screen — the server may send the original picture
 * instead of converting it (frontend.md §3.9). A browser that then fails to
 * decode it falls back to H.264 for the rest of the visit.
 */

type Capabilities = components['schemas']['ClientCapabilities']
type VideoCap = NonNullable<Capabilities['video']>[number]

/** A browser that failed to decode the HEVC it claimed: not offered again during this visit. */
const FAILED = 'protoflix.hevc.failed' // i18n-ignore: storage key

const hevcFailed = () => {
  try {
    return sessionStorage.getItem(FAILED) === '1'
  } catch {
    return false
  }
}

/** The browser could not decode the HEVC sent to it: H.264 from now on, for this visit. */
export function forgetHevc() {
  try {
    sessionStorage.setItem(FAILED, '1')
  } catch {
    /* no storage: the next playback asks again */
  }
}

/** Whether a session sends the picture as HEVC (what a decode failure is then blamed on). */
export const sendsHevc = (s: { output?: { video_codec?: string } } | null) => s?.output?.video_codec === 'hevc'

// Codec strings: HEVC Main (8 bits) and Main 10, level 5.1 (4K) or 4.1 (1080p).
// i18n-ignore: codec strings
const HEVC = { main10_4k: 'hvc1.2.4.L153.B0', main10_hd: 'hvc1.2.4.L123.B0', main_4k: 'hvc1.1.6.L153.B0' }

async function decodes(codec: string, width: number, height: number, hdr = false) {
  const contentType = `video/mp4; codecs="${codec}"`
  if (typeof MediaSource === 'undefined' || !MediaSource.isTypeSupported(contentType)) return false
  if (!navigator.mediaCapabilities?.decodingInfo) return false
  try {
    const info = await navigator.mediaCapabilities.decodingInfo({
      type: 'media-source',
      video: {
        contentType,
        width,
        height,
        bitrate: width >= 3200 ? 40_000_000 : 15_000_000,
        framerate: 24,
        ...(hdr ? { hdrMetadataType: 'smpteSt2086' as const, colorGamut: 'rec2020' as const, transferFunction: 'pq' as const } : {}),
      },
    })
    return info.supported && info.smooth
  } catch {
    return false
  }
}

/** HEVC as this browser and screen play it; null when not proven. Asked once per visit. */
let hevcProbe: Promise<VideoCap | null> | null = null
export function probeHevc(): Promise<VideoCap | null> {
  hevcProbe ??= (async () => {
    const uhd = await decodes(HEVC.main10_4k, 3840, 2160)
    const tenBits = uhd || (await decodes(HEVC.main10_hd, 1920, 1080))
    const eightBits = await decodes(HEVC.main_4k, uhd ? 3840 : 1920, uhd ? 2160 : 1080)
    if (!tenBits && !eightBits) return null
    // HDR10 only on a screen that shows it: elsewhere the server's SDR conversion looks better.
    const screenHdr = typeof matchMedia === 'function' && matchMedia('(dynamic-range: high)').matches // i18n-ignore: media query
    const hdr = tenBits && screenHdr && (await decodes(uhd ? HEVC.main10_4k : HEVC.main10_hd, uhd ? 3840 : 1920, uhd ? 2160 : 1080, true))
    return {
      codec: 'hevc',
      max_width: uhd ? 3840 : 1920,
      max_height: uhd ? 2160 : 1080,
      bit_depths: tenBits ? (eightBits ? [8, 10] : [10]) : [8],
      ...(hdr ? { hdr: ['hdr10' as const] } : {}),
    }
  })()
  return hevcProbe
}

/* ---------- Bandwidth, for the « auto » quality ---------- */

const TEST = '/api/v1/playback/bandwidth-test' // i18n-ignore: API path
let measured: { bps: number; at: number } | null = null

/** What one read asks for: enough for a fast link to show its speed. */
const PROBE_BYTES = 4 * 1024 * 1024
/** The read stops there: a slow link is known by then, and the playback must not wait more. */
export const PROBE_MS = 2500
/**
 * The start of a read is not the link's pace: a burst lets it through at once (the modem's or
 * the operator's bucket, TCP's buffers), so the speed is read after it.
 */
const BURST_BYTES = 512 * 1024

/**
 * A link's speed from one read, as [time in ms since its first byte, bytes received so far]:
 * the pace after the burst; on a link too slow to get past it in time, all that came over all
 * the time taken. Null when nothing came.
 */
export function estimateBps(points: [number, number][]): number | null {
  const last = points[points.length - 1]
  if (!last || last[1] <= 0) return null
  const after = points.find(([, bytes]) => bytes >= BURST_BYTES)
  if (after && last[1] - after[1] >= 128 * 1024 && last[0] - after[0] >= 50) {
    return Math.round(((last[1] - after[1]) * 8 * 1000) / (last[0] - after[0]))
  }
  return Math.round((last[1] * 8 * 1000) / Math.max(last[0], 20))
}

/** The link's speed last measured during this visit, without measuring again; null if never. */
export const measuredBandwidth = (): number | null => measured?.bps ?? null

/**
 * The link's speed in bits per second: one read of the server's test file, followed as it
 * comes and stopped after PROBE_MS, latency set aside (timed from its first byte). Kept ten
 * minutes; null only when nothing came (the server then picks as before).
 */
export async function measureBandwidth(): Promise<number | null> {
  if (measured && performance.now() - measured.at < 10 * 60_000) return measured.bps
  const ctl = new AbortController()
  // A stalled read is cut too (no chunk comes to check the time): what came still counts.
  const timer = setTimeout(() => ctl.abort(), PROBE_MS + 500)
  const points: [number, number][] = []
  try {
    const t0 = performance.now()
    const r = await fetch(`${TEST}?bytes=${PROBE_BYTES}`, { cache: 'no-store', credentials: 'same-origin', signal: ctl.signal })
    if (!r.ok || !r.body) return null
    const first = performance.now()
    const reader = r.body.getReader()
    let got = 0
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      got += value.byteLength
      const now = performance.now()
      points.push([now - first, got])
      if (now - t0 > PROBE_MS) {
        void reader.cancel().catch(() => {})
        break
      }
    }
  } catch {
    // cut, or the link failed: what came is the measure
  } finally {
    clearTimeout(timer)
  }
  const bps = estimateBps(points)
  if (bps !== null) measured = { bps, at: performance.now() }
  return bps
}

/** What to send with a new session: the profile, HEVC when proven, the measured speed for « auto ». */
export async function capabilitiesFor(quality: string, profile: string): Promise<Capabilities> {
  const caps: Capabilities = { profile }
  const hevc = hevcFailed() ? null : await probeHevc()
  // H.264 always: the declared list narrows the profile, and a conversion needs an output.
  if (hevc) caps.video = [{ codec: 'h264', max_width: 3840, max_height: 2160, bit_depths: [8] }, hevc]
  if (quality === 'auto') {
    const bps = await measureBandwidth()
    if (bps) caps.max_bitrate_bps = bps
  }
  return caps
}

/**
 * What a session in « auto » declares under a limit the server advised (ADR 0026): the link is not
 * measured again; 0, the file as it is. No limit yet: measured, as capabilitiesFor('auto').
 */
export async function autoCapabilities(limit: number | null, profile: string): Promise<Capabilities> {
  if (limit === null) return capabilitiesFor('auto', profile)
  const caps = await capabilitiesFor('original', profile)
  if (limit > 0) caps.max_bitrate_bps = limit
  return caps
}
