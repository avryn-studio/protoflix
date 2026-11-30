import { AlertTriangle, ArrowUp, ChevronRight, CircleCheck, Film, Folder, FolderLock, HardDrive, Keyboard, LoaderCircle, Network } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import { ApiError } from '../../lib/api'
import { librariesApi } from '../../lib/serverAdmin'
import { errorText, folderReason } from '../../api/errors'
import { crumbs, folderName } from './folders'
import type { FolderListing, PathTest } from '../../lib/serverAdmin'
import styles from './FolderPicker.module.css'
import { t } from '../../i18n'
import { filesystemLabel } from './filesystem'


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

  const loading = !listing || listing.for !== path
  const data = loading ? null : listing.data
  const roots = !path
  const trail = crumbs(path)
  const manual = typing || unsupported
  const tf = t.manage.folders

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
          <nav className={styles.trail} aria-label={tf.location}>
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
        {!unsupported && (
          <button
            className={styles.toggle}
            data-on={typing || undefined}
            onClick={() => {
              setTyped(path)
              setTyping((t) => !t)
            }}
            title={typing ? tf.toExplorer : tf.toTyping}
          >
            <Keyboard size={15} aria-hidden="true" />
            {typing ? tf.explore : tf.type}
          </button>
        )}
      </div>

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
                const Icon = !e.browsable ? FolderLock : roots ? HardDrive : media > 0 ? Film : Folder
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
                        <span className={styles.tileName}>{roots && /^[a-zA-Z]:\\?$/.test(e.name) ? tf.drive(e.name[0].toUpperCase()) : e.name}</span>
                        {/* A root: « Lecteur » for a Windows drive; elsewhere its name is its path, said once. */}
                        {roots && e.browsable && !media && !e.refused && /^[a-zA-Z]:/.test(e.path) && <small>{tf.driveKind}</small>}
                        {/* Open it, but not as a library itself: why (« Déjà couvert par une bibliothèque… »). */}
                        {e.browsable && e.refused && !media && <small>{folderReason(e.reason_code, e.reason)}</small>}
                        {!e.browsable ? (
                          <small>{folderReason(e.reason_code, e.reason) ?? tf.inaccessible}</small>
                        ) : (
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
    <p className={styles.verdict} data-ok>
      <CircleCheck size={15} aria-hidden="true" />
      <span>
        <b>{folderName(test.path) || test.path}</b>
        {tf.readable(filesystemLabel(test.filesystem), tf.entries(test.entries_sampled))}
      </span>
    </p>
  ) : (
    <p className={styles.verdict} data-bad>
      <AlertTriangle size={15} aria-hidden="true" />
      {folderReason(test.problem_code, test.problem) ?? tf.unusable}
    </p>
  )
}
