import { AlertTriangle, ArrowUp, ChevronRight, CircleCheck, Film, Folder, FolderLock, FolderPlus, HardDrive, Keyboard, LoaderCircle, Network, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { ApiError } from '../../lib/api'
import { librariesApi } from '../../lib/serverAdmin'
import { errorText, folderReason } from '../../api/errors'
import { crumbs, folderName } from './folders'
import type { FolderListing, PathTest, WriteState } from '../../lib/serverAdmin'
import styles from './FolderPicker.module.css'
import { formatBytes, t } from '../../i18n'
import { filesystemLabel } from './filesystem'
import { folderText } from './folderText'
import { CopyButton } from './ui'


type Props = {
  /** The folder in view, which is the one chosen. */
  path: string
  onPath: (path: string) => void
  test: PathTest | null
  testing: boolean
}

/**
 * Choosing a folder on the server by looking at it: drives first, then
 * folders as tiles. A typed path stays possible (network shares, mounts).
 */
export function FolderPicker({ path, onPath, test, testing }: Props) {
  const [listing, setListing] = useState<{ for: string; data: FolderListing | null; error: string } | null>(null)
  const [unsupported, setUnsupported] = useState(false)
  const [typing, setTyping] = useState(false)
  const [typed, setTyped] = useState(path)
  // The panel open under the bar, for the folder it was opened in only.
  const [panel, setPanel] = useState<{ kind: 'make' | 'remove'; for: string } | null>(null)

  useEffect(() => {
    const ctl = new AbortController()
    librariesApi
      .browse(path, ctl.signal)
      .then((data) => setListing({ for: path, data, error: '' }))
      .catch((e) => {
        if (ctl.signal.aborted) return
        // A server without the explorer yet: the path is typed instead.
        if (!path && e instanceof ApiError && (e.status === 404 || e.status === 405)) setUnsupported(true)
        setListing({ for: path, data: null, error: errorText(e, 'browse') })
      })
    return () => ctl.abort()
  }, [path])

  // A long way: its end is where one is.
  const trailRef = useRef<HTMLElement>(null)
  useEffect(() => {
    const el = trailRef.current
    if (el) el.scrollLeft = el.scrollWidth
  }, [path, typing])

  const loading = !listing || listing.for !== path
  const data = loading ? null : listing.data
  const roots = !path
  const trail = crumbs(path)
  const manual = typing || unsupported
  const tf = t.manage.folders
  const ta = folderText()
  const open = data && !manual && panel?.for === path ? panel.kind : null
  const toggle = (kind: 'make' | 'remove') => setPanel(open === kind ? null : { kind, for: path })

  return (
    <div className={styles.picker}>
      <div className={styles.bar}>
        <button className={styles.up} disabled={roots || manual} onClick={() => onPath(data?.parent ?? '')} aria-label={tf.parent}>
          <ArrowUp size={16} />
        </button>
        {manual ? (
          <form
            className={styles.typeForm}
            onSubmit={(e) => {
              e.preventDefault()
              onPath(typed.trim())
            }}
          >
            <input
              className={styles.typeInput}
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              onBlur={() => typed.trim() !== path && onPath(typed.trim())}
              placeholder={tf.placeholder}
              spellCheck={false}
              autoFocus
              aria-label={tf.pathLabel}
            />
          </form>
        ) : (
          <nav ref={trailRef} className={styles.trail} aria-label={tf.location}>
            <button className={styles.crumb} data-here={roots || undefined} onClick={() => onPath('')}>
              <HardDrive size={14} aria-hidden="true" /> {tf.server}
            </button>
            {trail.map((c, i) => (
              <span key={c.path} className={styles.step}>
                <ChevronRight size={14} className={styles.sep} aria-hidden="true" />
                <button className={styles.crumb} data-here={i === trail.length - 1 || undefined} onClick={() => onPath(c.path)}>
                  {c.label}
                </button>
              </span>
            ))}
          </nav>
        )}
        {!roots && !manual && (
          <>
            <button className={styles.toggle} data-on={open === 'make' || undefined} aria-expanded={open === 'make'} disabled={!data} onClick={() => toggle('make')} title={ta.make}>
              <FolderPlus size={15} aria-hidden="true" />
              <span className={styles.toggleText}>{ta.make}</span>
            </button>
            <button className={styles.toggle} data-on={open === 'remove' || undefined} aria-expanded={open === 'remove'} disabled={!data} onClick={() => toggle('remove')} title={ta.remove} aria-label={ta.remove}>
              <Trash2 size={15} aria-hidden="true" />
            </button>
          </>
        )}
        {!unsupported && (
          <button
            className={styles.toggle}
            data-on={typing || undefined}
            onClick={() => {
              setTyped(path)
              setTyping((t) => !t)
            }}
            title={typing ? tf.toExplorer : tf.toTyping}
            aria-label={typing ? tf.explore : tf.type}
          >
            <Keyboard size={15} aria-hidden="true" />
            <span className={styles.toggleText}>{typing ? tf.explore : tf.type}</span>
          </button>
        )}
      </div>

      {open === 'make' && data && <MakeFolder listing={data} said={!!test?.write_problem} onDone={onPath} onClose={() => setPanel(null)} />}
      {open === 'remove' && data && <RemoveFolder listing={data} onDone={onPath} onClose={() => setPanel(null)} />}

      <div className={styles.view} aria-busy={loading}>
        {unsupported ? (
          <div className={styles.empty}>
            <Network size={28} strokeWidth={1.5} aria-hidden="true" />
            <p>{tf.unsupported}</p>
            <small>{tf.unsupportedHint}</small>
          </div>
        ) : loading ? (
          <div className={styles.grid} aria-hidden="true">
            {Array.from({ length: 8 }, (_, i) => (
              <span key={i} className={styles.ghost} style={{ '--i': i } as CSSProperties} />
            ))}
          </div>
        ) : !data ? (
          <div className={styles.empty} data-bad>
            <AlertTriangle size={26} strokeWidth={1.5} aria-hidden="true" />
            <p>{listing.error}</p>
            <button className={styles.link} onClick={() => onPath(trail.at(-2)?.path ?? '')}>
              {tf.goBack}
            </button>
          </div>
        ) : data.entries.length === 0 ? (
          <div className={styles.empty}>
            <Folder size={28} strokeWidth={1.5} aria-hidden="true" />
            <p>{tf.noSubfolder}</p>
            <small>{tf.noSubfolderHint}</small>
          </div>
        ) : (
          <>
            <ul className={styles.grid} data-roots={roots || undefined} key={path}>
              {data.entries.map((e, i) => {
                const media = e.media_hint ?? 0
                const Icon = !e.browsable ? FolderLock : e.disk?.network ? Network : roots ? HardDrive : media > 0 ? Film : Folder
                return (
                  <li key={e.path} style={{ '--i': Math.min(i, 24) } as CSSProperties}>
                    <button
                      className={styles.tile}
                      data-refused={!e.browsable || undefined}
                      data-media={media > 0 || undefined}
                      disabled={!e.browsable}
                      title={folderReason(e.reason_code, e.reason) ?? e.path}
                      onClick={() => onPath(e.path)}
                    >
                      <span className={styles.icon} aria-hidden="true">
                        <Icon size={roots ? 24 : 22} strokeWidth={1.6} />
                      </span>
                      <span className={styles.tileText}>
                        <span className={styles.tileName}>{roots ? rootName(e) : e.name}</span>
                        {/* A disk (V2): its size, and where it is when its name is not its path. */}
                        {e.disk ? (
                          <small>{diskLine(e)}</small>
                        ) : (
                          /* A root: « Lecteur » for a Windows drive; elsewhere its name is its path, said once. */
                          roots && e.browsable && !media && !e.refused && /^[a-zA-Z]:/.test(e.path) && <small>{tf.driveKind}</small>
                        )}
                        {/* Open it, but not as a library itself: why (« Déjà couvert par une bibliothèque… »), even when it holds media.
                            A whole disk goes without saying among the disks. */}
                        {e.browsable && e.refused && !(e.disk && e.reason_code === 'whole_drive') && <small>{folderReason(e.reason_code, e.reason)}</small>}
                        {!e.browsable ? (
                          <small>{folderReason(e.reason_code, e.reason) ?? tf.inaccessible}</small>
                        ) : (
                          !e.refused &&
                          media > 0 && (
                            <small className={styles.hint}>
                              {tf.media(media, !!e.hint_capped)}
                            </small>
                          )
                        )}
                      </span>
                    </button>
                  </li>
                )
              })}
            </ul>
            {data.truncated && <p className={styles.more}>{tf.truncated}</p>}
          </>
        )}
      </div>

      <Verdict path={path} test={test} testing={testing} />
    </div>
  )
}

type Entry = FolderListing['entries'][number]

/** A starting point's name: its label (« Films (D:) »), the system's disk, or a drive's letter. */
function rootName(e: Entry): string {
  const tf = t.manage.folders
  const letter = /^[a-zA-Z]:\\?$/.test(e.name) ? e.name[0].toUpperCase() : ''
  const label = e.disk?.label.trim()
  if (letter) return label ? tf.driveNamed(label, letter) : tf.drive(letter)
  if (label) return label
  if (e.disk?.system && e.path === '/') return tf.systemDisk
  return e.name
}

/** « 1,2 To libres sur 4 To », with where it is when the name hides it, and « partage réseau ». */
function diskLine(e: Entry): string {
  const tf = t.manage.folders
  const d = e.disk!
  const parts = [tf.diskSpace(formatBytes(d.free_bytes), formatBytes(d.total_bytes))]
  if (d.network) parts.unshift(tf.filesystems.network)
  if (rootName(e) !== e.path && !/^[a-zA-Z]:/.test(e.path)) parts.unshift(e.path)
  return parts.join(' · ')
}

/** What the server answered to making or removing a folder. */
const folderError = (e: unknown) => (e instanceof ApiError && folderText().refused[e.code]) || errorText(e, 'browse')

type PanelProps = { listing: FolderListing; onDone: (path: string) => void; onClose: () => void }

/** A new folder in the one in view, opened once made. `said`: the verdict below already tells how to open this one. */
function MakeFolder({ listing, said, onDone, onClose }: PanelProps & { said: boolean }) {
  const ta = folderText()
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  if (listing.write_problem)
    return said ? (
      <p className={styles.panel} role="status">
        <AlertTriangle size={15} aria-hidden="true" /> {ta.makeClosed}
      </p>
    ) : (
      <WriteNotice test={listing} text={ta.makeClosed} />
    )
  const make = async () => {
    setBusy(true)
    setError('')
    try {
      onDone((await librariesApi.makeFolder(listing.path, name.trim())).path)
    } catch (e) {
      setError(folderError(e))
      setBusy(false)
    }
  }
  return (
    <form
      className={styles.panel}
      onSubmit={(e) => {
        e.preventDefault()
        // The dialog around it may be a form of its own.
        e.stopPropagation()
        if (name.trim() && !busy) void make()
      }}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return
        e.stopPropagation()
        onClose()
      }}
    >
      <input
        className={styles.typeInput}
        value={name}
        onChange={(e) => {
          setName(e.target.value)
          setError('')
        }}
        placeholder={ta.makeName}
        aria-label={ta.makeName}
        aria-invalid={!!error || undefined}
        maxLength={255}
        spellCheck={false}
        autoComplete="off"
        autoFocus
      />
      <button type="submit" className={styles.go} disabled={busy || !name.trim()}>
        {busy && <LoaderCircle size={14} className={styles.spin} aria-hidden="true" />}
        {ta.makeSubmit}
      </button>
      <button type="button" className={styles.toggle} onClick={onClose}>
        {ta.cancel}
      </button>
      <small data-bad={!!error || undefined} role={error ? 'alert' : undefined}>
        {error || ta.makeIn(folderName(listing.path) || listing.path)}
      </small>
    </form>
  )
}

/** Removing the folder in view: an empty one only, asked first; otherwise why it stays. */
function RemoveFolder({ listing, onDone, onClose }: PanelProps) {
  const ta = folderText()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  if (listing.remove_problem)
    return (
      <p className={styles.panel} role="status">
        <AlertTriangle size={15} aria-hidden="true" />
        <span>{ta.keep[listing.remove_problem] ?? ta.keep.protected}</span>
      </p>
    )
  const remove = async () => {
    setBusy(true)
    setError('')
    try {
      await librariesApi.removeFolder(listing.path)
      onDone(listing.parent ?? '')
    } catch (e) {
      const code = e instanceof ApiError ? e.code.replace(/^folder_/, '') : ''
      setError(ta.keep[code] ?? folderError(e))
      setBusy(false)
    }
  }
  return (
    <div className={styles.panel} role="group" aria-label={ta.remove}>
      <span>{ta.removeAsk(folderName(listing.path))}</span>
      <button className={styles.go} data-danger disabled={busy} onClick={() => void remove()}>
        {busy && <LoaderCircle size={14} className={styles.spin} aria-hidden="true" />}
        {ta.removeSubmit}
      </button>
      <button className={styles.toggle} onClick={onClose} autoFocus>
        {ta.cancel}
      </button>
      {error && (
        <small data-bad role="alert">
          {error}
        </small>
      )}
    </div>
  )
}

/** Readable, but closed to downloads: said now rather than at the end of the first one. */
export function WriteNotice({ test, text }: { test: WriteState; text?: string }) {
  const tf = t.manage.folders
  const how = test.write_docker
    ? test.write_problem === 'read_only'
      ? tf.writeDockerReadOnly
      : tf.writeDockerDenied(test.write_account ?? '')
    : test.write_fix
      ? tf.writeFix
      : tf.writeDenied(test.write_account ?? '')
  return (
    <div className={styles.write} role="note">
      <p>
        <AlertTriangle size={15} aria-hidden="true" />
        <span>
          <b>{tf.writeTitle}</b> {text ?? tf.writeText} {how}
        </span>
      </p>
      {test.write_fix && (
        <div className={styles.fix}>
          <code>{test.write_fix}</code>
          <CopyButton text={test.write_fix} label={tf.writeCopy} />
        </div>
      )}
    </div>
  )
}

function Verdict({ path, test, testing }: { path: string; test: PathTest | null; testing: boolean }) {
  const tf = t.manage.folders
  if (!path) return <p className={styles.verdict}>{tf.openHint}</p>
  if (testing && !test)
    return (
      <p className={styles.verdict}>
        <LoaderCircle size={14} className={styles.spin} aria-hidden="true" /> {tf.checking}
      </p>
    )
  if (!test) return <p className={styles.verdict} />
  return test.usable ? (
    <>
      <p className={styles.verdict} data-ok>
        <CircleCheck size={15} aria-hidden="true" />
        <span>
          <b>{folderName(test.path) || test.path}</b>
          {tf.readable(filesystemLabel(test.filesystem), tf.entries(test.entries_sampled))}
        </span>
      </p>
      {test.write_problem && <WriteNotice test={test} />}
    </>
  ) : (
    <p className={styles.verdict} data-bad>
      <AlertTriangle size={15} aria-hidden="true" />
      {folderReason(test.problem_code, test.problem) ?? tf.unusable}
    </p>
  )
}
