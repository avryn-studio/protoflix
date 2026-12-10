import { AlertTriangle, ArrowDownToLine, Check, Clapperboard, FileDown, Link2, Magnet, Upload, X, Zap } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'
import styles from './Downloads.module.css'
import { identify, magnetName, sourceName } from './identify'
import type { Match } from './identify'
import { hostOf, inspect } from './inspect'
import type { Host, Inspection } from './inspect'
import { destIcon, detect, displayTitle, kindMeta, size } from './model'
import type { Kind } from './model'
import { MediaArt, Recognition } from './visuals'

export type Destination = { id: string; label: string; hint: string }

/** What the form hands to the page to add. */
export type NewDownload = {
  kind: Kind
  link: string
  file: string | null
  dest: string
  /** The name read before anything is fetched (demo card). */
  name: string
  viaDebrid: boolean
  host?: string
  sizeMb?: number
  pick?: string
}

type Props = {
  /** A real server: it inspects the link itself; the demo inspects here. */
  live: boolean
  isAdmin: boolean
  torrents: boolean
  seeding: boolean
  debrid: { connected: boolean; torrents: boolean; hosters: boolean }
  /** Mega-Debrid's hosts and their states, when known. */
  hosts: Host[] | null
  destinations: Destination[]
  dragging: boolean
  /** A link or a .torrent file dropped on the page (k changes with each drop). */
  dropped: { link?: string; file?: string; k: number } | null
  error: string
  /** True once added: the form then empties. */
  onAdd: (d: NewDownload) => Promise<boolean>
}

export function AddForm({ live, isAdmin, torrents, seeding, debrid, hosts, destinations, dragging, dropped, error, onAdd }: Props) {
  const [link, setLink] = useState('')
  const [file, setFile] = useState<string | null>(null)
  const [dest, setDest] = useState('private')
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
  const viaDebrid = isTorrent ? torrentsViaDebrid : result?.route === 'debrid'
  const torrentBlocked = (isTorrent && !torrents && !torrentsViaDebrid) || (live && kind === 'torrent_file')
  const invalid = result?.route === 'invalid'
  const canAdd = !!kind && !torrentBlocked && !checking && !invalid
  // What the download will be called, read before anything is fetched.
  const candidate = file ?? (kind === 'magnet' ? magnetName(link) : result && 'name' in result ? result.name : '')
  const preview = candidate ? identify(candidate, pick?.name === candidate ? pick.key : undefined) : null
  // On a server: a pasted link whose host Mega-Debrid does not serve now goes direct, said before adding.
  const downHost = live && kind === 'url' && hostersOk ? hostOf(link, hosts ?? []) : undefined
  const hostDownNow = downHost?.status === 'down' ? downHost : undefined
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
            {file}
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
        {!live && (
          <Button type="button" variant="secondary" size="sm" onClick={() => fileInput.current?.click()}>
            <Upload size={15} aria-hidden="true" /> {tx.torrentFile}
          </Button>
        )}
        <input ref={fileInput} type="file" accept=".torrent" hidden onChange={(e) => e.target.files?.[0] && setFile(e.target.files[0].name)} />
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
              {live
                ? kind === 'torrent_file'
                  ? tx.torrentFileUnsupported
                  : tx.torrentsNeedDebrid
                : tx.torrentsOff}
            </span>
          )}
          {hostDownNow && <span className={styles.warn}>{tx.hostDownNow(hostDownNow.name)}</span>}
          {live && kind === 'url' && !error && <span className={styles.hintLine}>{tx.serverChecks}</span>}
          {!torrentBlocked && isTorrent && live && !viaDebrid && <span className={styles.hintLine}>{tx.viaClient}</span>}
          {!torrentBlocked && isTorrent && !(live && !viaDebrid) && (
            <span className={styles.hintLine}>{viaDebrid ? tx.viaDebrid : tx.bittorrent(seeding)}</span>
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
