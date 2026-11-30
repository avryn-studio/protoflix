import { Link2, Unlink } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { errorText } from '../../../api/errors'
import { invalidate, useResourceIf } from '../../../api/store'
import { Button } from '../../../design/primitives/Button'
import { Dialog } from '../../../design/primitives/Dialog'
import { toast } from '../../../design/primitives/toast'
import { dropLink, linkChanged, startLink, ytLinkResource } from '../../../lib/ytmusic'
import { t } from '../../../i18n'
import base from '../Music.module.css'
import styles from './YouTube.module.css'

/*
 * The listener's own YouTube account (ADR 0059): linked by a code typed on
 * google.com/device, for their suggestions, history, liked songs and
 * playlists only. The sound still comes through the module's own account;
 * nothing is written to theirs. Nothing shows with a module that does not
 * know it yet (before 1.0.9).
 */

/** The line under the suggestions' intro: link, or linked and unlink. */
export function OwnAccount({ admin, account }: { admin: boolean; account: boolean }) {
  const ty = t.catalog.music.youtube.own
  const snap = useResourceIf(true, ytLinkResource)
  const st = snap.data
  const [open, setOpen] = useState(false)
  const [unlinking, setUnlinking] = useState(false)
  const under = !!st && !st.linked && (st.asking || !!st.code || !!st.error)
  const waiting = !!st && !st.linked && (st.asking || (!!st.code && !st.error))
  const wasLinked = useRef<boolean | null>(null)

  // Read again while a link is under way; once linked, the suggestions are drawn from it.
  useEffect(() => {
    if (!st) return
    if (wasLinked.current !== null && wasLinked.current !== st.linked) {
      void linkChanged()
      if (st.linked) toast(ty.done)
    }
    wasLinked.current = st.linked
  }, [st, ty.done])
  useEffect(() => {
    if (!open && !waiting) return
    const id = window.setInterval(() => invalidate(ytLinkResource), 3000)
    return () => window.clearInterval(id)
  }, [open, waiting])

  if (st === null) {
    // A module before 1.0.9: only the module's own account, from its page.
    return admin && !account ? (
      <Link to="/admin/modules?module=downloads.ytmusic" className={base.artistLink}>
        {t.catalog.music.youtube.connect}
      </Link>
    ) : null
  }
  if (!st) return null
  if (st.linked) {
    return (
      <>
        <Button variant="ghost" size="sm" icon={<Unlink size={15} />} onClick={() => setUnlinking(true)}>
          {ty.unlink}
        </Button>
        {unlinking && (
          <UnlinkDialog
            onClose={() => {
              setUnlinking(false)
              setOpen(false) // the link dialog of before stays closed
            }}
          />
        )}
      </>
    )
  }
  return (
    <>
      <Button
        variant="secondary"
        size="sm"
        icon={<Link2 size={15} />}
        onClick={() => {
          setOpen(true)
          if (!under) void startLink().catch((e: unknown) => toast(errorText(e)))
        }}
      >
        {under ? ty.resume : ty.link}
      </Button>
      {open && <LinkDialog onClose={() => setOpen(false)} />}
    </>
  )
}

function LinkDialog({ onClose }: { onClose: () => void }) {
  const ty = t.catalog.music.youtube.own
  const st = useResourceIf(true, ytLinkResource).data
  const [busy, setBusy] = useState(false)
  const until = st?.until ? new Date(st.until) : null
  // An expired code comes back with its error (the module says so).
  const live = !!st?.code && !!until && !st.error
  return (
    <Dialog labelledBy="yt-own-title" onClose={onClose}>
      <div className={styles.own}>
        <h2 id="yt-own-title">{ty.title}</h2>
        <p className={styles.intro}>{ty.what}</p>
        {live && st ? (
          <>
            <p>{ty.steps(st.url ?? 'https://www.google.com/device' /* i18n-ignore: URL */)}</p>
            <p className={styles.ownCode} aria-label={ty.codeLabel}>
              {st.code}
            </p>
            <p className={styles.intro}>
              {ty.until(until.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }))} {ty.tvName}
            </p>
          </>
        ) : st?.error ? (
          <p className={styles.ownError} role="alert">
            {ty.failed(st.error)}
          </p>
        ) : (
          <p className={styles.intro} aria-busy="true">
            {ty.asking}
          </p>
        )}
        <p className={styles.ownTerms}>{ty.terms}</p>
        <footer>
          <Button
            variant="secondary"
            busy={busy}
            onClick={() => {
              setBusy(true)
              void dropLink()
                .catch(() => undefined)
                .finally(() => {
                  setBusy(false)
                  onClose()
                })
            }}
          >
            {t.common.cancel}
          </Button>
          {!live && st?.error && (
            <Button variant="primary" onClick={() => void startLink().catch((e: unknown) => toast(errorText(e)))}>
              {ty.again}
            </Button>
          )}
        </footer>
      </div>
    </Dialog>
  )
}

function UnlinkDialog({ onClose }: { onClose: () => void }) {
  const ty = t.catalog.music.youtube.own
  const [busy, setBusy] = useState(false)
  return (
    <Dialog labelledBy="yt-unlink-title" onClose={onClose}>
      <div className={styles.own}>
        <h2 id="yt-unlink-title">{ty.unlinkTitle}</h2>
        <p className={styles.intro}>{ty.unlinkText}</p>
        <footer>
          <Button variant="secondary" onClick={onClose} autoFocus>
            {t.common.cancel}
          </Button>
          <Button
            variant="danger"
            busy={busy}
            onClick={() => {
              setBusy(true)
              void dropLink()
                .then(() => toast(ty.unlinked))
                .catch((e: unknown) => toast(errorText(e)))
                .finally(() => {
                  setBusy(false)
                  onClose()
                })
            }}
          >
            {ty.unlink}
          </Button>
        </footer>
      </div>
    </Dialog>
  )
}
