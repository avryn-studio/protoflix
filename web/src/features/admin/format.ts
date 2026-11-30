import { formatBitrate, formatBytes, formatClock, formatDuration, formatNumber, t } from '../../i18n'

/* The console's formatters, kept for the pages that import them: the shared ones (i18n/format.ts) underneath. */

export const fmtInt = (n: number) => formatNumber(n)

export const fmtBytes = (bytes: number) => formatBytes(bytes)

export const fmtClock = (seconds: number) => formatClock(seconds)

export const fmtDuration = (ms: number) => formatDuration(ms)

/** From kilobits per second. */
export const fmtBitrate = (kbps: number) => formatBitrate(kbps * 1000)

/** The hardware encoders FFmpeg names, said the way people know them (brand names: not translated). */
const encoders: Record<string, string> = {
  v4l2m2m: 'V4L2 M2M',
  vaapi: 'VA-API',
  qsv: 'Quick Sync', // i18n-ignore: brand name
  nvenc: 'NVENC',
  amf: 'AMF',
  videotoolbox: 'VideoToolbox',
  mediacodec: 'MediaCodec',
  rkmpp: 'Rockchip MPP', // i18n-ignore: brand name
}

/** h264_v4l2m2m → V4L2 M2M (H.264): the family after the codec prefix. */
export function hardwareOf(encoder?: string) {
  if (!encoder) return null
  const [codec, ...rest] = encoder.split('_')
  const family = rest.join('_')
  const known = encoders[family]
  const label = codec === 'hevc' ? 'HEVC' : codec === 'h264' ? 'H.264' : codec.toUpperCase()
  return { name: `${known ?? encoder} (${label})`, what: (known && t.server.encoders[family]) || encoder }
}
