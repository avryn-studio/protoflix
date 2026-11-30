import { useId, useMemo } from 'react'
import type { CSSProperties } from 'react'
import type { ArtworkSpec } from '../data/types'
import styles from './Artwork.module.css'

/**
 * Procedural cinematic artwork.
 *
 * Placeholder visuals until the backend serves real ArtworkAssets
 * (posters, backdrops). Deterministic: the same `seed` always renders
 * the same scene, so layouts stay stable between renders.
 *
 * The scene is built in depth planes. An ancestor can set `--px` / `--py`
 * (-1..1, see `pointerVars`) and every plane shifts by its own depth,
 * which turns the flat illustration into a parallax diorama.
 */

function rng(seed: string) {
  let h = 2166136261
  for (let i = 0; i < seed.length; i++) {
    h ^= seed.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return () => {
    h += 0x6d2b79f5
    let t = h
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

const W = 1600
const H = 900
/** Overscan so parallax shifts never reveal an edge. */
const O = 80

function ridge(rand: () => number, baseY: number, amp: number, steps: number, jag: number) {
  const pts: string[] = [`${-O},${H + O}`]
  let y = baseY
  for (let i = 0; i <= steps; i++) {
    const x = -O + (i / steps) * (W + O * 2)
    y += (rand() - 0.5) * amp
    y = Math.min(baseY + amp, Math.max(baseY - amp * 1.4, y))
    const spike = rand() < jag ? -amp * (0.3 + rand() * 0.6) : 0
    pts.push(`${x.toFixed(1)},${(y + spike).toFixed(1)}`)
  }
  pts.push(`${W + O},${H + O}`)
  return pts.join(' ')
}

const depth = (d: number) => ({ '--d': d }) as CSSProperties

type Props = {
  spec: ArtworkSpec
  className?: string
  /** Where the focal glow sits, as a fraction of width. */
  focusX?: number
  /** Twinkling stars and the occasional shooting star. Use for hero scenes only. */
  alive?: boolean
}

export function Artwork({ spec, className, focusX, alive }: Props) {
  const uid = useId().replace(/:/g, '')
  const { palette, seed } = spec

  const scene = useMemo(() => {
    const rand = rng(seed)
    const stars = Array.from({ length: 90 }, () => ({
      x: rand() * W,
      y: rand() * H * 0.55,
      r: rand() * 1.4 + 0.2,
      o: rand() * 0.7 + 0.15,
      twinkle: rand() < 0.25,
      delay: rand() * 6,
      dur: 2.5 + rand() * 3.5,
    }))
    const layers = [
      ridge(rand, H * 0.6, 50, 26, 0.12),
      ridge(rand, H * 0.72, 40, 18, 0.08),
      ridge(rand, H * 0.86, 30, 12, 0.04),
    ]
    const towers = spec.skyline
      ? Array.from({ length: 34 }, (_, i) => {
          const w = 18 + rand() * 46
          const h = 80 + rand() * 330 * (1 - Math.abs(i - 17) / 26)
          return { x: (i / 34) * W + rand() * 20, w, h, lit: rand() < 0.35 }
        })
      : []
    const trees = spec.foliage
      ? Array.from({ length: 70 }, () => ({
          x: rand() * W,
          y: H * 0.7 + rand() * H * 0.3,
          r: 30 + rand() * 70,
        }))
      : []
    const meteor = { x: W * (0.35 + rand() * 0.3), y: H * (0.05 + rand() * 0.15), delay: 3 + rand() * 5 }
    return { stars, layers, towers, trees, meteor }
  }, [seed, spec.skyline, spec.foliage])

  const fx = (focusX ?? spec.glowX ?? 0.62) * W
  const planet = spec.planet

  return (
    <svg
      className={`${styles.svg} ${className ?? ''}`}
      viewBox={`0 0 ${W} ${H}`}
      // i18n-ignore: SVG attribute
      preserveAspectRatio="xMidYMid slice"
      aria-hidden="true"
      focusable="false"
      data-alive={alive || undefined}
    >
      <defs>
        <linearGradient id={`sky-${uid}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={palette.skyTop} />
          <stop offset="0.55" stopColor={palette.skyMid} />
          <stop offset="0.8" stopColor={palette.horizon} />
        </linearGradient>
        <radialGradient id={`glow-${uid}`} cx={fx / W} cy="0.62" r="0.55">
          <stop offset="0" stopColor={palette.glow} stopOpacity="0.95" />
          <stop offset="0.35" stopColor={palette.glow} stopOpacity="0.35" />
          <stop offset="1" stopColor={palette.glow} stopOpacity="0" />
        </radialGradient>
        {planet && (
          <radialGradient id={`planet-${uid}`} cx="0.3" cy="0.35" r="0.85">
            <stop offset="0" stopColor={planet.light} />
            <stop offset="0.55" stopColor={planet.dark} />
            <stop offset="1" stopColor={palette.skyTop} />
          </radialGradient>
        )}
        <linearGradient id={`mist-${uid}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={palette.glow} stopOpacity="0" />
          <stop offset="1" stopColor={palette.glow} stopOpacity="0.28" />
        </linearGradient>
        <linearGradient id={`meteor-${uid}`} x1="0" y1="0" x2="1" y2="0">
          <stop offset="0" stopColor="#fff" stopOpacity="0" />
          <stop offset="1" stopColor="#fff" stopOpacity="0.9" />
        </linearGradient>
      </defs>

      <rect x={-O} y={-O} width={W + O * 2} height={H + O * 2} fill={`url(#sky-${uid})`} />

      <g className={styles.plane} style={depth(4)}>
        {scene.stars.map((s, i) => (
          <circle
            key={i}
            cx={s.x}
            cy={s.y}
            r={s.r}
            fill="#fff"
            opacity={s.o}
            className={s.twinkle ? styles.twinkle : undefined}
            style={
              s.twinkle
                ? ({ animationDelay: `${s.delay}s`, animationDuration: `${s.dur}s` } as CSSProperties)
                : undefined
            }
          />
        ))}
        {alive && (
          <g
            className={styles.meteor}
            style={{ animationDelay: `${scene.meteor.delay}s` } as CSSProperties}
            transform={`translate(${scene.meteor.x} ${scene.meteor.y}) rotate(155)`}
          >
            <rect width="180" height="2" rx="1" fill={`url(#meteor-${uid})`} />
          </g>
        )}
      </g>

      {planet && (
        <g className={styles.plane} style={depth(10)}>
          <circle cx={planet.x * W} cy={planet.y * H} r={planet.r * W} fill={`url(#planet-${uid})`} />
          <circle
            cx={planet.x * W}
            cy={planet.y * H}
            r={planet.r * W}
            fill="none"
            stroke={planet.light}
            strokeOpacity="0.55"
            strokeWidth="3"
          />
        </g>
      )}
      {spec.moon && (
        <g className={styles.plane} style={depth(7)}>
          <circle
            cx={spec.moon.x * W}
            cy={spec.moon.y * H}
            r={spec.moon.r * W}
            fill={palette.glow}
            opacity="0.55"
          />
        </g>
      )}

      <rect x={-O} y={-O} width={W + O * 2} height={H + O * 2} fill={`url(#glow-${uid})`} />

      {scene.towers.length > 0 && (
        <g className={styles.plane} style={depth(16)} fill={palette.ridges[0]}>
          {scene.towers.map((t, i) => (
            <g key={i}>
              <rect x={t.x} y={H * 0.74 - t.h} width={t.w} height={t.h + 10} opacity={i % 3 === 0 ? 0.55 : 0.92} />
              {t.lit && (
                <rect
                  x={t.x + t.w * 0.3}
                  y={H * 0.74 - t.h + 18}
                  width={Math.max(3, t.w * 0.12)}
                  height={Math.max(3, t.w * 0.12)}
                  fill={palette.glow}
                  opacity="0.75"
                  className={styles.twinkle}
                  style={{ animationDelay: `${i * 0.37}s`, animationDuration: '5s' } as CSSProperties}
                />
              )}
            </g>
          ))}
        </g>
      )}

      {scene.layers.map((pts, i) => (
        <g key={i} className={styles.plane} style={depth(20 + i * 14)}>
          <polygon points={pts} fill={palette.ridges[i] ?? palette.ridges.at(-1)} />
        </g>
      ))}

      {scene.trees.length > 0 && (
        <g className={styles.plane} style={depth(56)} fill={palette.ridges[2]}>
          {scene.trees.map((t, i) => (
            <circle key={i} cx={t.x} cy={t.y} r={t.r} />
          ))}
        </g>
      )}

      <rect x={-O} y={H * 0.45} width={W + O * 2} height={H * 0.55 + O} fill={`url(#mist-${uid})`} />
    </svg>
  )
}
