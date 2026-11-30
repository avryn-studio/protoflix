import { ArrowDown } from 'lucide-react'
import { useId } from 'react'
import { formatNumber, t as i18n } from '../../i18n'
import type { planOf } from '../player/serverPlayback'
import styles from './TitlePage.module.css'

/*
 * How a title will play here, said before the click. The forecast comes
 * from the server's decision engine (plan-preview), the same one a playback
 * uses: kept as is, re-assembled, or converted, and why. Nothing here is
 * claimed that the server did not decide.
 */

type Plan = ReturnType<typeof planOf>

/** The line under the hero's buttons: what reaches this screen, and the first reason when something is converted. */
export function FidelityLine({ plan, videoKept, badges, details }: { plan: Plan; videoKept: boolean; badges: string[]; details?: string }) {
  // From the server's reasons, not from the source tracks (an episode's are not known here).
  const kept = videoKept
  const headline =
    plan.mode === 'direct_play'
      ? i18n.title.fidelity.direct
      : plan.mode === 'remux'
        ? i18n.title.fidelity.remux
        : kept
          ? i18n.title.fidelity.audio
          : i18n.title.fidelity.converted
  // Kept: the file's own qualities (the header's badges). Converted: what the server sends instead.
  const what = kept ? badges.join(' · ') : plan.video.output
  const why = plan.mode === 'transcode' ? plan.reasons[0] : undefined
  return (
    <p className={styles.fidelity} data-kept={kept || undefined}>
      <span className={styles.fidelityDot} aria-hidden="true" />
      <span className={styles.fidelityLabel}>{i18n.title.fidelity.label}</span>
      <b>{headline}</b>
      {what && <span className={styles.fidelityWhat}>{what}</span>}
      {details && (
        <a href={details} className={styles.fidelityMore}>
          {i18n.title.fidelity.details}
          <ArrowDown size={13} aria-hidden="true" />
        </a>
      )}
      {why && <span className={styles.fidelityWhy}>{why}</span>}
    </p>
  )
}

/** « 3840 × 1604 » → 2.39 (width over height); undefined when unknown. */
export function ratioOf(dimensions?: string) {
  const m = dimensions?.match(/(\d+)\D+(\d+)/)
  return m && Number(m[2]) ? Number(m[1]) / Number(m[2]) : undefined
}

/** « 2,39:1 », in the interface's language. */
export const ratioLabel = (r: number) => i18n.title.tech.ratio(formatNumber(r, 2))

/** The picture's shape inside a 16:9 screen: letterboxed above and below when wider, pillarboxed when narrower. */
export function AspectFrame({ ratio }: { ratio: number }) {
  const W = 64
  const H = 36
  const w = ratio >= 16 / 9 ? W : H * ratio
  const h = ratio >= 16 / 9 ? W / ratio : H
  return (
    <svg className={styles.diagram} viewBox={`0 0 ${W} ${H}`} aria-hidden="true">
      <rect x="0.5" y="0.5" width={W - 1} height={H - 1} rx="3" className={styles.diagramScreen} />
      <rect x={(W - w) / 2 + 2} y={(H - h) / 2 + 2} width={w - 4} height={h - 4} rx="1.5" className={styles.diagramPicture} />
    </svg>
  )
}

/** The range of light the file carries: standard, or high (HDR10, Dolby Vision) up to the bright end. */
export function RangeBand({ high }: { high: boolean }) {
  const id = useId()
  return (
    <svg className={styles.diagram} viewBox="0 0 64 36" aria-hidden="true">
      <defs>
        <linearGradient id={id} x1="0" x2="1">
          <stop offset="0" stopColor="currentColor" stopOpacity="0.08" />
          <stop offset="1" stopColor="currentColor" stopOpacity="0.95" />
        </linearGradient>
      </defs>
      <rect x="2" y="15" width="60" height="6" rx="3" className={styles.diagramTrack} />
      <rect x="2" y="15" width={high ? 60 : 22} height="6" rx="3" fill={`url(#${CSS.escape(id)})`} />
      <line x1="24" x2="24" y1="10" y2="26" className={styles.diagramTick} />
    </svg>
  )
}

/** Where the sound comes from: the listener, and the speakers the best track feeds (heights for Atmos). */
export function Speakers({ layout }: { layout: 0 | 1 | 2 | 3 }) {
  // 0 stereo, 1 5.1, 2 7.1, 3 Atmos (7.1 and heights).
  const ear = [
    [16, 8],
    [48, 8],
  ]
  const five = [
    [32, 5],
    [8, 22],
    [56, 22],
  ]
  const seven = [
    [14, 32],
    [50, 32],
  ]
  const spots = [...ear, ...(layout >= 1 ? five : []), ...(layout >= 2 ? seven : [])]
  return (
    <svg className={styles.diagram} viewBox="0 0 64 36" aria-hidden="true">
      <circle cx="32" cy="20" r="2.2" className={styles.diagramListener} />
      {spots.map(([x, y]) => (
        <rect key={`${x}-${y}`} x={x - 2.5} y={y - 2.5} width="5" height="5" rx="1.2" className={styles.diagramSpeaker} />
      ))}
      {layout === 3 &&
        [
          [22, 14],
          [42, 14],
          [22, 26],
          [42, 26],
        ].map(([x, y]) => <circle key={`h${x}-${y}`} cx={x} cy={y} r="2.6" className={styles.diagramHeight} />)}
    </svg>
  )
}
