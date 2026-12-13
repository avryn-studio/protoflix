import { AlertTriangle, ArrowDownToLine, Check, Clapperboard, FileX, Film, Gauge, Music, Pause, Play, RotateCcw, ScanSearch, Tv, Users, X, Zap } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { playerPath, titlePath } from '../../lib/routes'
import { t } from '../../i18n'
import styles from './Downloads.module.css'
import { identify, withGuess } from './identify'
import { IdentifyDialog } from './IdentifyDialog'
import { destIcon, destName, displayTitle, duration, kindMeta, moving, rate, size, stateLabel, stepIndex, stepsOf } from './model'
import type { Item } from './model'
import type { Identified } from './identify'
import { Curve, MediaArt, Pieces, Recognition } from './visuals'

/** The title shown: the work the server found when the name says less (a hash, an episode's series), else the name read. */
const titleOf = (item: Item, media: Identified) => {
  const w = item.work
  if (!w || media.match) return displayTitle(media)
  if (w.kind === 'series' && media.parsed.season !== undefined) return displayTitle({ ...media, parsed: { ...media.parsed, title: w.title } })
  return w.title
}

/** Where a finished download opens: its work's page when known, else its library. */
const pageOf = (item: Item) =>
  item.work ? (item.work.kind === 'album' ? `/musique/album/${item.work.itemId}` : titlePath(item.work.itemId)) : item.destination === 'private' ? '/ma-bibliotheque' : '/films'

/* A download in progress (its card), and one that is done. */

export type CardAction = 'pause' | 'resume' | 'cancel' | 'retry' | 'movie' | 'series' | 'album'

/** What a card shows of what it is: the server's finding from the name, over the local reading. */
const mediaOf = (item: Item) => withGuess(identify(item.name, item.pick), item.guess)

/** The picture: the work its file became, else the one its name named (wide first), else none. */
const imageOf = (item: Item) => item.work?.image ?? item.guess?.backdrop ?? item.guess?.image

export function Card({ item, hostQuota, order, ownerName, onAction }: { item: Item; hostQuota?: string; order: number; ownerName?: string; onAction: (a: CardAction, tmdb?: string, album?: { artist: string; album: string }) => void }) {
  // « Film or series? » may come with the work's TMDB id; left empty, it is skipped.
  const [tmdb, setTmdb] = useState('')
  // « Which album? »: starts from what the server proposes (tags, name) until edited; the artist may stay empty, the album may not.
  const [artistTyped, setArtist] = useState<string>()
  const [albumTyped, setAlbum] = useState<string>()
  const artist = artistTyped ?? item.albumHint?.artist ?? ''
  const album = albumTyped ?? item.albumHint?.album ?? ''
  const media = mediaOf(item)
  // Watch while it downloads: video already in the library, received in order (HTTP or sequential torrent).
  const m = media.match
  const watchable = !!m?.id && m.inLibrary && m.kind !== 'music' && item.state === 'downloading' && item.progress >= 0.05
  const { icon: KindIcon, label } = kindMeta(item.kind)
  const tx = t.downloads.card
  const DestIcon = destIcon[item.destination] ?? Clapperboard
  const torrent = item.kind !== 'url' && item.via !== 'debrid'
  const caching = item.state === 'caching'
  const shown = caching ? (item.cached ?? 0) : item.state === 'importing' ? 1 : item.progress
  const left = item.rateMbps ? ((1 - item.progress) * item.sizeMb) / item.rateMbps : 0
  const at = stepIndex(item)
  const r = 22
  const c = 2 * Math.PI * r

  return (
    <li className={styles.card} data-state={item.state} style={{ '--i': order } as CSSProperties}>
      <div className={styles.cardArt}>
        <MediaArt id={item.id} media={media} image={imageOf(item)} sizes="200px" className={styles.fill} />
        <span className={styles.cardShade} />
        <span className={styles.ringWrap}>
          <svg viewBox="0 0 52 52" className={styles.ring} aria-hidden="true">
            <circle cx="26" cy="26" r={r} className={styles.ringTrack} />
            <circle cx="26" cy="26" r={r} className={styles.ringFill} strokeDasharray={c} strokeDashoffset={c * (1 - shown)} />
          </svg>
          <span className={styles.ringPct}>
            {item.state === 'failed' ? <AlertTriangle size={16} /> : item.state === 'importing' ? <Check size={16} strokeWidth={3} /> : `${Math.round(shown * 100)}`}
          </span>
        </span>
        <span className={styles.kindChip}>
          <KindIcon size={12} aria-hidden="true" /> {label}
        </span>
        {item.via === 'debrid' && (
          <span className={styles.debridChip}>
            {/* i18n-ignore: brand */}
            <Zap size={11} aria-hidden="true" /> Mega-Debrid
          </span>
        )}
      </div>

      <div className={styles.cardBody}>
        <div className={styles.cardHead}>
          <span className={styles.name} title={titleOf(item, media)}>
            {titleOf(item, media)}
          </span>
          <span className={styles.state} data-state={item.state}>
            {moving(item.state) && <span className={styles.pulse} aria-hidden="true" />}
            {item.via === 'client' && item.state === 'caching' ? t.downloads.states.atClient : stateLabel(item.state)}
          </span>
        </div>

        {caching ? (
          <span className={styles.bar} data-live="" data-debrid="">
            <span style={{ transform: `scaleX(${item.cached ?? 0})` }} />
          </span>
        ) : torrent && item.state !== 'failed' && item.state !== 'queued' ? (
          <Pieces id={item.id} progress={item.state === 'importing' ? 1 : item.progress} />
        ) : (
          <span className={styles.bar} data-live={moving(item.state) || undefined}>
            <span style={{ transform: `scaleX(${item.state === 'importing' ? 1 : item.progress})` }} />
          </span>
        )}

        <span className={styles.rawName} title={item.name}>
          {item.name}
        </span>
        <Recognition media={media} />
        {item.choice && (
          <p className={styles.note2}>
            <AlertTriangle size={13} aria-hidden="true" /> {tx.choice}
          </p>
        )}
        {item.album && (
          <p className={styles.note2}>
            <AlertTriangle size={13} aria-hidden="true" /> {tx.whichAlbum}
          </p>
        )}
        {item.identify && <ToIdentify work={item.identify} />}
        {item.note && (
          <p className={styles.note2}>
            <RotateCcw size={13} aria-hidden="true" /> {item.note}
          </p>
        )}
        {item.slowed && (
          <p className={styles.note2}>
            <Gauge size={13} aria-hidden="true" /> {tx.slowed}
          </p>
        )}
        {!!item.sourceConnections && !item.slowed && (
          <p className={styles.note2}>
            <Gauge size={13} aria-hidden="true" /> {tx.sourceLimits(item.sourceConnections)}
          </p>
        )}
        {item.state === 'failed' ? (
          <p className={styles.error}>
            <AlertTriangle size={14} aria-hidden="true" /> {item.error}
          </p>
        ) : (
          <ol className={styles.steps} aria-label={tx.steps}>
            {stepsOf(item).map((s, i) => (
              <li key={s} data-state={i < at ? 'done' : i === at ? 'current' : 'todo'}>
                <span className={styles.stepDot} aria-hidden="true" />
                {s}
              </li>
            ))}
          </ol>
        )}

        <div className={styles.cardFoot}>
          {caching ? (
            <>
              <span className={styles.metric}>{tx.debridFetching(Math.round((item.cached ?? 0) * 100))}</span>
              {item.peers !== undefined && (
                <span className={styles.metric}>
                  <Users size={12} aria-hidden="true" /> {tx.peers(item.peers)}
                </span>
              )}
            </>
          ) : (
            <span className={styles.metric}>
              <b className="tabular">{size(item.sizeMb * Math.min(1, item.progress))}</b> / {size(item.sizeMb)}
            </span>
          )}
          <span className={styles.metric}>{item.source}</span>
          {hostQuota && <span className={styles.metric}>{hostQuota}</span>}
          {moving(item.state) && (
            <>
              <span className={styles.metric}>
                <ArrowDownToLine size={12} aria-hidden="true" />
                <b className="tabular">{rate(item.rateMbps)}</b>
              </span>
              <span className={styles.metric}>{tx.left(duration(left))}</span>
              {item.peers !== undefined && (
                <span className={styles.metric}>
                  <Users size={12} aria-hidden="true" /> {tx.peers(item.peers)}
                </span>
              )}
            </>
          )}
          <span className={styles.dest}>
            <DestIcon size={13} aria-hidden="true" /> {item.destLabel ?? destName(item.destination)}
            {ownerName && <span className={styles.owner}> · {ownerName}</span>}
          </span>
        </div>
      </div>

      {moving(item.state) && item.history.length > 1 && <Curve values={item.history} height={40} className={styles.cardCurve} />}

      <div className={styles.cardActions}>
        {watchable && !item.live && (
          <Link to={`${playerPath(m!.id!, media.parsed.season, media.parsed.episode)}${media.parsed.season ? '&' : '?'}dispo=${item.progress.toFixed(2)}`} className={styles.watch}>
            <Play size={13} fill="currentColor" strokeWidth={0} aria-hidden="true" /> {tx.watch}
          </Link>
        )}
        {(moving(item.state) || item.state === 'caching') && (
          <button className={styles.icon} onClick={() => onAction('pause')} aria-label={tx.pause}>
            <Pause size={16} />
          </button>
        )}
        {item.choice && (
          <>
            <input
              className={styles.tmdb}
              value={tmdb}
              onChange={(e) => setTmdb(e.target.value)}
              placeholder={tx.tmdb}
              aria-label={tx.tmdbHelp}
              title={tx.tmdbHelp}
              inputMode="url"
              maxLength={200}
            />
            <button className={styles.pill} onClick={() => onAction('movie', tmdb)}>
              <Film size={14} aria-hidden="true" /> {tx.isFilm}
            </button>
            <button className={styles.pill} onClick={() => onAction('series', tmdb)}>
              <Tv size={14} aria-hidden="true" /> {tx.isSeries}
            </button>
          </>
        )}
        {item.album && (
          <>
            <input className={styles.tmdb} value={artist} onChange={(e) => setArtist(e.target.value)} placeholder={tx.artist} aria-label={tx.artist} maxLength={200} />
            <input className={styles.tmdb} value={album} onChange={(e) => setAlbum(e.target.value)} placeholder={tx.albumName} aria-label={tx.albumName} maxLength={200} required />
            <button className={styles.pill} disabled={!album.trim()} onClick={() => onAction('album', undefined, { artist, album })}>
              <Music size={14} aria-hidden="true" /> {tx.fileAlbum}
            </button>
          </>
        )}
        {item.state === 'paused' && !item.choice && !item.album && (
          <button className={styles.icon} onClick={() => onAction('resume')} aria-label={tx.resume}>
            <Play size={16} />
          </button>
        )}
        {item.waitsForHost && (
          <button className={styles.pill} onClick={() => onAction('retry')}>
            <RotateCcw size={14} aria-hidden="true" /> {tx.tryNow}
          </button>
        )}
        {item.state === 'failed' && (
          <button className={styles.pill} onClick={() => onAction('retry')}>
            <RotateCcw size={14} aria-hidden="true" /> {tx.retry}
          </button>
        )}
        {item.state !== 'importing' && (
          <button className={styles.icon} onClick={() => onAction('cancel')} aria-label={t.common.cancel}>
            <X size={16} />
          </button>
        )}
      </div>
    </li>
  )
}

/** A work the server did not surely recognise: said on the card, identified from there. */
function ToIdentify({ work }: { work: { itemId: string; title: string } }) {
  const [open, setOpen] = useState(false)
  const tx = t.downloads.card
  return (
    <div className={styles.toIdentify}>
      <p className={styles.note2}>
        <AlertTriangle size={13} aria-hidden="true" /> {tx.toIdentify(work.title)}
      </p>
      <button className={styles.pill} onClick={() => setOpen(true)}>
        <ScanSearch size={14} aria-hidden="true" /> {tx.identify}
      </button>
      {open && <IdentifyDialog itemId={work.itemId} title={work.title} onClose={() => setOpen(false)} />}
    </div>
  )
}

export function Done({ item, order }: { item: Item; order: number }) {
  const media = mediaOf(item)
  const DestIcon = destIcon[item.destination] ?? Clapperboard
  const tx = t.downloads.card
  const body = (
    <>
      <span className={styles.doneArt}>
        <MediaArt id={item.id} media={media} image={imageOf(item)} sizes="120px" className={styles.fill} />
        <span className={styles.doneCheck} aria-hidden="true">
          {item.work?.gone ? <FileX size={14} strokeWidth={2.5} /> : <Check size={16} strokeWidth={3} />}
        </span>
      </span>
      <span className={styles.doneText}>
        <span className={styles.name}>{titleOf(item, media)}</span>
        <span className={styles.doneMeta}>
          {item.work?.gone ? (
            tx.gone
          ) : (
            <>
              <DestIcon size={12} aria-hidden="true" /> {item.destLabel ?? destName(item.destination)}
            </>
          )}{' '}
          · {size(item.sizeMb)}
        </span>
      </span>
    </>
  )
  return (
    <li className={styles.done} style={{ '--i': order } as CSSProperties}>
      {item.work?.gone ? (
        // Its file was deleted since: nothing to open any more.
        <div className={styles.doneLink} data-gone="" title={tx.goneHint}>
          {body}
        </div>
      ) : (
        <Link to={pageOf(item)} viewTransition className={styles.doneLink} title={item.note}>
          {body}
        </Link>
      )}
      {item.identify && <ToIdentify work={item.identify} />}
    </li>
  )
}
