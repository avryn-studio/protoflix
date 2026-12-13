import { AlertTriangle, ArrowDownToLine, Check, Clapperboard, FileDown, Link2, Magnet, Upload, X, Zap } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { formatBytes, t } from '../../i18n'
import { MAX_TORRENT_FILE, type ApiDownloadRoute, type TorrentFile } from '../../lib/downloads'
import styles from './Downloads.module.css'
import { identify, magnetName, sourceName } from './identify'
import type { Match } from './identify'
import { quotaSpent, quotaText, seenAt, stateText } from './hosts'
import { hostOf, inspect } from './inspect'
import type { Host, Inspection } from './inspect'
import { destIcon, detect, displayTitle, kindMeta, size } from './model'
import type { Kind } from './model'
import { MediaArt, Recognition } from './visuals'
import { words } from './words'

export type Destination = { id: string; label: string; hint: string; free?: number }

/** Under this, the room left is shown as a warning: less than a 4K film. */
const LOW = 20e9

/** What the form hands to the page to add. */
export type NewDownload = {
  kind: Kind
  link: string
  file: TorrentFile | null
  dest: string
  /** The name read before anything is fetched (demo card). */
  name: string
  viaDebrid: boolean
  /** The route the person chose for a torrent; absent: the server decides. */
  route?: ApiDownloadRoute
  host?: string
  sizeMb?: number
  pick?: string
}

type Props = {
  /** A real server: it inspects the link itself; the demo inspects here. */
  live: boolean
  isAdmin: boolean
  torrents: boolean
  /** Torrents without Mega-Debrid go through the BitTorrent module, not a client. */
  directTorrents?: boolean
  seeding: boolean
  debrid: { connected: boolean; torrents: boolean; hosters: boolean }
  /** Mega-Debrid's hosts and their states, when known. */
  hosts: Host[] | null
  destinations: Destination[]
  dragging: boolean
  /** A link or a .torrent file dropped on the page (k changes with each drop). */
  dropped: { link?: string; file?: TorrentFile; k: number } | null
  error: string
  /** True once added: the form then empties. */
  onAdd: (d: NewDownload) => Promise<boolean>
}

export function AddForm({ live, isAdmin, torrents, directTorrents, seeding, debrid, hosts, destinations, dragging, dropped, error, onAdd }: Props) {
  const [link, setLink] = useState('')
  const [file, setFile] = useState<TorrentFile | null>(null)
  const [dest, setDest] = useState('private')
  const [asked, setAsked] = useState<ApiDownloadRoute | 'auto'>('auto')
  const [pick, setPick] = useState<{ name: string; key: string } | null>(null)
  const [inspected, setInspected] = useState<{ link: string; result: Inspection } | null>(null)
  const [flash, setFlash] = useState(0)
  const fileInput = useRef<HTMLInputElement>(null)

  // A drop on the page fills the form (adjusted while rendering, once per drop).
  const [seenDrop, setSeenDrop] = useState(0)
  if (dropped && dropped.k !== seenDrop) {
    setSeenDrop(dropped.k)
    if (dropped.file) setFile(dropped.file)
    if (dropped.link) {
      setLink(dropped.link)
      setFile(null)
    }
  }

  // The demo inspects a pasted link, a moment after typing stops (as the server would).
  useEffect(() => {
    const value = link.trim()
    if (live || detect(value) !== 'url') return
    const id = window.setTimeout(() => setInspected({ link: value, result: inspect(value, debrid.connected && debrid.hosters) }), 650)
    return () => window.clearTimeout(id)
  }, [link, live, debrid.connected, debrid.hosters])

  const kind: Kind | null = file ? 'torrent_file' : detect(link.trim())
  const isTorrent = kind === 'magnet' || kind === 'torrent_file'
  const hostersOk = debrid.connected && debrid.hosters
  const torrentsViaDebrid = debrid.connected && debrid.torrents
  // Links: inspected. Torrents: Mega-Debrid when its route is on, else BitTorrent if enabled.
  const result = !live && kind === 'url' && inspected?.link === link.trim() ? inspected.result : null
  const checking = !live && kind === 'url' && !result
  // The ways a torrent can go, offered when there is a choice. « Automatique » : the
  // server's own order, with BitTorrent behind Mega-Debrid when it fails.
  const ways: ApiDownloadRoute[] = live && isTorrent ? [...(torrentsViaDebrid ? ['debrid' as const] : []), ...(directTorrents ? ['direct' as const] : []), ...(torrents ? ['client' as const] : [])] : []
  const way = ways.length > 1 && asked !== 'auto' && ways.includes(asked) ? asked : undefined
  const viaDebrid = way ? way === 'debrid' : isTorrent ? torrentsViaDebrid : result?.route === 'debrid'
  const torrentBlocked = isTorrent && !torrents && !directTorrents && !torrentsViaDebrid
  const invalid = result?.route === 'invalid'
  const tooBig = (file?.data?.size ?? 0) > MAX_TORRENT_FILE
  const canAdd = !!kind && !tooBig && !torrentBlocked && !checking && !invalid
  // What the download will be called, read before anything is fetched.
  const candidate = file?.name ?? (kind === 'magnet' ? magnetName(link) : result && 'name' in result ? result.name : '')
  const preview = candidate ? identify(candidate, pick?.name === candidate ? pick.key : undefined) : null
  // The pasted link's host: its state, its quota, and what will happen to the link, said before adding.
  const linkHost = kind === 'url' && hostersOk ? hostOf(link, hosts ?? []) : undefined
  const destId = destinations.some((d) => d.id === dest) ? dest : (destinations[0]?.id ?? '')

  const submit = async () => {
    if (!canAdd || !kind) return
    const added = await onAdd({
      kind,
      link: link.trim(),
      file,
      dest: destId,
      name: candidate,
      viaDebrid,
      route: way,
      host: result?.host,
      sizeMb: result && 'sizeMb' in result ? result.sizeMb : undefined,
      pick: pick?.name === candidate ? pick.key : undefined,
    })
    if (!added) return
    setLink('')
    setFile(null)
    setFlash(Date.now())
  }

  const tx = t.downloads.add
  const tw = words().way
  return (
    <form
      className={styles.add}
      data-drag={dragging || undefined}
      data-kind={kind ?? undefined}
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <div className={styles.inputWrap}>
        <span className={styles.inputIcon} aria-hidden="true">
          {kind === 'magnet' ? <Magnet size={22} /> : kind === 'torrent_file' ? <FileDown size={22} /> : <Link2 size={22} />}
        </span>
        {file ? (
          <span className={styles.fileChip}>
            {file.name}
            <button type="button" onClick={() => setFile(null)} aria-label={tx.removeFile}>
              <X size={14} />
            </button>
          </span>
        ) : (
          <input className={styles.input} placeholder={tx.placeholder} value={link} onChange={(e) => setLink(e.target.value)} aria-label={tx.link} />
        )}
        {kind && kind !== 'url' && (
          <span className={styles.detected} key={kind}>
            {tx.detected(kindMeta(kind).label)}
          </span>
        )}
        {checking && (
          <span className={styles.verdict} data-v="checking" key="checking">
            <span className={styles.spinner} aria-hidden="true" /> {tx.checking}
          </span>
        )}
        {result && (
          <span className={styles.verdict} data-v={result.route} key={result.route + result.host}>
            {result.route === 'debrid' && (
              <>
                {/* i18n-ignore: brand */}
                <Zap size={12} aria-hidden="true" /> Mega-Debrid · {result.host}
              </>
            )}
            {result.route === 'direct' && (
              <>
                <Check size={12} strokeWidth={3} aria-hidden="true" /> {result.type} · {size(result.sizeMb)}
              </>
            )}
            {result.route === 'invalid' && (
              <>
                <AlertTriangle size={12} aria-hidden="true" /> {result.hostDown ? tx.hostDown : tx.notAFile}
              </>
            )}
          </span>
        )}
        <Button type="button" variant="secondary" size="sm" onClick={() => fileInput.current?.click()}>
          <Upload size={15} aria-hidden="true" /> {tx.torrentFile}
        </Button>
        <input
          ref={fileInput}
          type="file"
          accept=".torrent"
          hidden
          onChange={(e) => {
            const f = e.target.files?.[0]
            if (f) setFile({ name: f.name, data: f })
            e.target.value = '' // the same file can be chosen again
          }}
        />
      </div>

      {preview && (
        <div className={styles.preview} key={candidate}>
          <span className={styles.previewArt}>
            <MediaArt id={candidate} media={preview} sizes="160px" className={styles.fill} />
          </span>
          <span className={styles.previewText}>
            <span className={styles.previewKicker}>
              {preview.match ? tx.recognised : tx.parsed}
              {result && 'nameSource' in result && result.nameSource !== 'link' && tx.nameFrom(tx.nameSource[result.nameSource])}
            </span>
            <b>{displayTitle(preview)}</b>
            <span className={styles.previewRaw}>{candidate}</span>
            <Recognition media={preview} />
            {preview.alternatives.length > 0 && (
              <span className={styles.alts}>
                <span className={styles.altsLabel}>{tx.notIt}</span>
                {preview.alternatives.map((a: Match) => (
                  <button type="button" key={a.key} className={styles.alt} onClick={() => setPick({ name: candidate, key: a.key })}>
                    {a.kind === 'music' ? `${a.by} · ${a.title}` : a.title} ({a.year}) <small>{sourceName(a.source)}</small>
                  </button>
                ))}
              </span>
            )}
          </span>
        </div>
      )}

      {live && isTorrent && (ways.length > 1 || (isAdmin && torrentsViaDebrid && !directTorrents)) && (
        <div className={styles.ways}>
          <span id="dl-way">{tw.label}</span>
          <div role="radiogroup" aria-labelledby="dl-way">
            {(ways.length > 1 ? (['auto', ...ways] as const) : ways).map((w) => (
              <button type="button" key={w} role="radio" aria-checked={ways.length < 2 || (way ?? 'auto') === w} onClick={() => setAsked(w)}>
                {tw[w]}
              </button>
            ))}
          </div>
          {isAdmin && !directTorrents && <Link to="/admin/modules">{tw.install}</Link>}
        </div>
      )}
      <div className={styles.addFoot}>
        <div className={styles.dests} role="radiogroup" aria-label={tx.destination}>
          {live && destinations.length === 0 && (
            <span className={styles.noDest}>
              {isAdmin
                ? tx.noDestAdmin
                : tx.noDestMember}
            </span>
          )}
          {destinations.map((d) => {
            const Icon = destIcon[d.id] ?? Clapperboard
            return (
              <button type="button" key={d.id} role="radio" aria-checked={destId === d.id} className={styles.dest2} onClick={() => setDest(d.id)}>
                <span className={styles.destIcon}>
                  <Icon size={16} aria-hidden="true" />
                </span>
                <span className={styles.destText}>
                  {d.label}
                  {d.hint && <small>{d.hint}</small>}
                  {d.free !== undefined && <small data-low={d.free < LOW || undefined}>{tx.free(formatBytes(d.free))}</small>}
                </span>
              </button>
            )
          })}
        </div>
        <div className={styles.submitZone}>
          {error && (
            <span className={styles.warn} role="alert">
              {error}
            </span>
          )}
          {torrentBlocked && (
            <span className={styles.warn}>
              {live ? tx.torrentsNeedDebrid : tx.torrentsOff}
            </span>
          )}
          {tooBig && <span className={styles.warn}>{tx.torrentFileTooBig}</span>}
          {linkHost && (
            <span className={styles.linkHost}>
              <span className={styles.hintLine}>
                <b>{linkHost.name}</b> · {stateText(linkHost)} · {quotaText(linkHost)}
              </span>
              {live && linkHost.status === 'down' && <span className={styles.warn}>{tx.hostDownNow(linkHost.name)}</span>}
              {live && linkHost.status === 'refused' && (
                <span className={styles.warn}>{tx.hostRefusedNow(linkHost.name, linkHost.refusedAt ? seenAt(linkHost.refusedAt) : '')}</span>
              )}
              {linkHost.status !== 'refused' && quotaSpent(linkHost) && <span className={styles.warn}>{tx.quotaSpent(linkHost.name)}</span>}
            </span>
          )}
          {live && kind === 'url' && !error && !linkHost && <span className={styles.hintLine}>{tx.serverChecks}</span>}
          {!torrentBlocked && isTorrent && live && !viaDebrid && <span className={styles.hintLine}>{way === 'client' || (!way && torrents) || !directTorrents ? tx.viaClient : tx.viaBitTorrent}</span>}
          {!torrentBlocked && isTorrent && !(live && !viaDebrid) && (
            <span className={styles.hintLine}>{way === 'debrid' ? tw.debridOnly : viaDebrid ? (directTorrents ? tx.viaDebridThenBitTorrent : tx.viaDebrid) : tx.bittorrent(seeding)}</span>
          )}
          {result?.route === 'debrid' && <span className={styles.hintLine}>{result.note ?? tx.hostSupported}</span>}
          {result?.route === 'direct' && (
            <span className={styles.hintLine}>
              {result.note ?? (hostersOk ? tx.directNotSupported : tx.direct)}
            </span>
          )}
          {invalid && <span className={styles.warn}>{result.reason}</span>}
          <Button type="submit" variant="contrast" size="lg" disabled={!canAdd}>
            <ArrowDownToLine size={17} aria-hidden="true" /> {tx.submit}
          </Button>
        </div>
      </div>
      {dragging && <div className={styles.dropHint}>{tx.dropHint}</div>}
      {flash > 0 && (
        <span className={styles.added} key={flash} role="status">
          {tx.added}
        </span>
      )}
    </form>
  )
}
