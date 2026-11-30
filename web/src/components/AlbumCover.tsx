import { Music } from 'lucide-react'
import { useId, useState } from 'react'
import type { ReactNode } from 'react'
import type { Album } from '../data/music'
import { t } from '../i18n'
import { Blank } from './Blank'

/**
 * An album's cover. On a server: the picture from the album's folder or
 * file, a plain ground while it loads or when there is none. In the demo:
 * art drawn from the album's palette and motif (fictional albums).
 */
export function AlbumCover(props: { album: Album; className?: string; bare?: boolean }) {
  // A server album: its own cover, or a plain ground when it has none (never a drawn sleeve).
  if (props.album.server) return <ServerCover {...props} />
  return <DrawnCover {...props} />
}

function ServerCover({ album, className }: { album: Album; className?: string }) {
  const [state, setState] = useState<'loading' | 'ok' | 'none'>('loading')
  return (
    <span className={className} style={{ position: 'relative', display: 'block', overflow: 'hidden' }} role="img" aria-label={t.catalog.album.cover(album.title)}>
      {state !== 'ok' && <Blank tint={album.palette[2]} loading={state === 'loading'} icon={state === 'none' ? Music : null} />}
      {state !== 'none' && album.cover && (
        <img
          src={album.cover}
          alt=""
          decoding="async"
          loading="lazy"
          draggable={false}
          style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: 'cover', opacity: state === 'ok' ? 1 : 0 }}
          onLoad={() => setState('ok')}
          onError={() => setState('none')}
        />
      )}
    </span>
  )
}

function DrawnCover({ album, className, bare }: { album: Album; className?: string; bare?: boolean }) {
  const uid = useId().replace(/:/g, '')
  const [bg, fg, accent] = album.palette
  const seed = album.id.length * 13 + album.title.charCodeAt(0)

  let art: ReactNode
  switch (album.motif) {
    case 'orb':
      art = (
        <>
          <defs>
            <radialGradient id={`o${uid}`} cx="38%" cy="34%" r="70%">
              <stop offset="0" stopColor={fg} />
              <stop offset="0.55" stopColor={accent} />
              <stop offset="1" stopColor={bg} stopOpacity="0" />
            </radialGradient>
          </defs>
          <circle cx={92 + (seed % 20)} cy="96" r="74" fill={`url(#o${uid})`} />
          <circle cx={150} cy={44} r="7" fill={fg} opacity="0.9" />
        </>
      )
      break
    case 'bands': {
      const heights = [22, 14, 30, 10, 26, 18, 34, 12, 34]
      let y = 0
      art = heights.map((h, i) => {
        const r = <rect key={i} x="0" y={y} width="200" height={h} fill={[bg, fg, accent][(i + seed) % 3]} />
        y += h
        return r
      })
      break
    }
    case 'grid':
      art = Array.from({ length: 49 }, (_, i) => {
        const x = 28 + (i % 7) * 24
        const y = 28 + Math.floor(i / 7) * 24
        const lit = i === (seed % 49) || i === ((seed * 3) % 49)
        return <circle key={i} cx={x} cy={y} r={lit ? 9 : 4} fill={lit ? accent : fg} opacity={lit ? 1 : 0.55} />
      })
      break
    case 'wave':
      art = Array.from({ length: 9 }, (_, i) => {
        const y0 = 40 + i * 16
        const amp = 6 + ((seed + i * 5) % 12)
        return (
          <path
            key={i}
            d={`M-10 ${y0} C 40 ${y0 - amp}, 60 ${y0 + amp}, 100 ${y0} S 160 ${y0 - amp}, 210 ${y0}`}
            fill="none"
            stroke={i % 3 === 1 ? accent : fg}
            strokeWidth={i % 3 === 1 ? 5 : 2.5}
            strokeLinecap="round"
            opacity={0.95 - i * 0.05}
          />
        )
      })
      break
    case 'rings':
      art = (
        <>
          {Array.from({ length: 7 }, (_, i) => (
            <circle key={i} cx="100" cy="112" r={14 + i * 14} fill="none" stroke={i % 2 ? fg : accent} strokeWidth={i === 2 ? 6 : 2} opacity={1 - i * 0.08} />
          ))}
          <circle cx="100" cy="112" r="8" fill={accent} />
        </>
      )
      break
    case 'type':
      art = (
        <>
          <rect x="0" y="128" width="200" height="72" fill={accent} opacity="0.9" />
          <text
            x="12"
            y="118"
            fill={fg}
            fontFamily="var(--font-sans)"
            fontWeight="800"
            fontSize="64"
            letterSpacing="-4"
            style={{ textTransform: 'lowercase' }}
          >
            {album.title.split(' ').slice(-1)[0].slice(0, 6)}
          </text>
        </>
      )
      break
  }

  return (
    // i18n-ignore: SVG attribute
    <svg viewBox="0 0 200 200" className={className} role="img" aria-label={t.catalog.album.cover(album.title)} preserveAspectRatio="xMidYMid slice">
      <rect width="200" height="200" fill={bg} />
      {art}
      {!bare && (
        <text x="12" y="188" fill={album.motif === 'type' ? bg : fg} fontFamily="var(--font-sans)" fontSize="9" fontWeight="650" letterSpacing="1.5" opacity="0.85">
          {album.artist.toUpperCase()}
        </text>
      )}
    </svg>
  )
}
