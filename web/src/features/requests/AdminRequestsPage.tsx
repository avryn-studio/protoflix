import { Check, Hand, Search, X } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties, FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { adminRequestsResource, requestsApi } from '../../api/resources/requests'
import type { AdminTitleRequest } from '../../api/resources/requests'
import { invalidate, useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import { Dialog } from '../../design/primitives/Dialog'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Field } from '../../design/primitives/Field'
import { Segmented } from '../../design/primitives/Segmented'
import { Skeleton } from '../../design/primitives/Skeleton'
import { toast } from '../../design/primitives/toast'
import { formatList, formatRelative, t } from '../../i18n'
import { ApiError } from '../../lib/api'
import { useActiveModules } from '../../lib/catalog'
import { titlePath } from '../../lib/routes'
import { PageHeader } from '../admin/ui'
import styles from './Requests.module.css'
import { Poster, StateChip } from './parts'
import { NOTE_MAX, downloadSearch, requestError, whatOf, words } from './words'

/*
 * /admin/demandes (ADR 0071): what everyone asks for, to accept or refuse.
 * Nothing downloads by itself: from an accepted request, the search of the
 * downloads page opens on the title, when that module is there.
 */

type View = 'pending' | 'accepted' | 'closed'
const viewOf = (r: AdminTitleRequest): View => (r.state === 'pending' || r.state === 'accepted' ? r.state : 'closed')

export function AdminRequestsPage() {
  const w = words()
  const ta = w.admin
  const snap = useResource(adminRequestsResource)
  const active = useActiveModules()
  const [picked, setPicked] = useState<View | null>(null)
  const [refusing, setRefusing] = useState<AdminTitleRequest | null>(null)
  const all = snap.data ?? []
  const n = (v: View) => all.filter((r) => viewOf(r) === v).length
  // Opens on what needs an answer, else on what is under way; then the administrator's own choice.
  const view = picked ?? (n('pending') === 0 && n('accepted') > 0 ? 'accepted' : 'pending')
  const shown = all.filter((r) => viewOf(r) === view)
  // i18n-ignore: module ids
  const canFind = active.has('downloads') && active.has('search.torznab')

  // i18n-ignore: error code
  if (!snap.data && snap.error instanceof ApiError && snap.error.code === 'module_disabled') {
    return (
      <div className={styles.admin}>
        <PageHeader title={w.title} />
        <EmptyState
          icon={Hand}
          title={w.off}
          text={w.offText}
          action={
            <Link to="/admin/modules?module=requests" viewTransition className={buttonClass('secondary', 'md')}>
              {t.shell.nav.modules}
            </Link>
          }
        />
      </div>
    )
  }
  return (
    <div className={styles.admin}>
      <PageHeader title={w.title} description={ta.description} />
      {!snap.data && snap.status === 'error' ? (
        <EmptyState icon={Hand} title={requestError(snap.error)} />
      ) : !snap.data ? (
        <div className={styles.list} aria-busy="true">
          <Skeleton shape="card" width="100%" count={2} />
        </div>
      ) : (
        <>
          <Segmented
            label={ta.filter}
            value={view}
            onChange={setPicked}
            options={(['pending', 'accepted', 'closed'] as const).map((v) => ({ id: v, label: ta.views[v], count: n(v) }))}
          />
          {shown.length === 0 ? (
            <EmptyState icon={view === 'pending' ? Check : Hand} tone="calm" title={ta.empty[view]} text={ta.emptyText[view]} />
          ) : (
            <ul className={styles.list}>
              {shown.map((r, i) => (
                <Entry key={r.id} r={r} order={Math.min(i, 10)} canFind={canFind} onRefuse={() => setRefusing(r)} />
              ))}
            </ul>
          )}
        </>
      )}
      {refusing && <RefuseDialog r={refusing} onClose={() => setRefusing(null)} />}
    </div>
  )
}

function Entry({ r, order, canFind, onRefuse }: { r: AdminTitleRequest; order: number; canFind: boolean; onRefuse: () => void }) {
  const w = words()
  const ta = w.admin
  const what = whatOf(r)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const accept = async () => {
    setBusy(true)
    setError('')
    try {
      await requestsApi.decide(r.id, 'accepted')
      invalidate(adminRequestsResource)
      toast(ta.accepted(what))
    } catch (e) {
      setError(requestError(e))
    } finally {
      setBusy(false)
    }
  }
  // Here, but not for everyone who asked: another library, or an age limit.
  const without = r.item_id ? r.askers.filter((a) => !a.can_open).map((a) => a.display_name) : []
  return (
    <li className={styles.entry} style={{ '--i': order } as CSSProperties} data-state={r.state}>
      <Poster title={r.title} url={r.poster_url} />
      <div className={styles.what}>
        <b className={styles.name}>{r.title}</b>
        <span className={styles.meta}>
          {[r.year ?? '', r.season !== null ? w.season(r.season) : r.kind === 'series' ? w.wholeSeries : w.kinds.movie, ta.askers(r.askers.length)].filter(Boolean).join(' · ')}
        </span>
        <span className={styles.status}>
          <StateChip state={r.state} />
          {(r.arrived_at || r.decided_at) && <span className={styles.meta}>{r.arrived_at ? w.arrived(formatRelative(r.arrived_at)) : w.answered(formatRelative(r.decided_at))}</span>}
        </span>
        <ul className={styles.askers}>
          {r.askers.map((a) => (
            <li key={a.account_id}>
              <span className={styles.avatar} style={{ '--hue': a.color } as CSSProperties} aria-hidden="true">
                {[...a.display_name][0]}
              </span>
              <span>
                <b>{a.display_name}</b> <span className={styles.meta}>{formatRelative(a.asked_at)}</span>
                {a.note && <span className={styles.said}>{w.said(a.note)}</span>}
              </span>
            </li>
          ))}
        </ul>
        {r.reason && (
          <p className={styles.quote}>
            <span>{w.reason}</span>
            {r.reason}
          </p>
        )}
        {r.item_id && r.state !== 'arrived' && <p className={styles.meta}>{ta.here}</p>}
        {without.length > 0 && <p className={styles.warn}>{ta.cannotOpen(formatList(without))}</p>}
        {error && (
          <p role="alert" className={styles.error}>
            {error}
          </p>
        )}
        <div className={styles.actions}>
          {r.item_id && (
            <Link to={titlePath(r.item_id)} viewTransition className={buttonClass('secondary', 'sm')} aria-label={`${w.open}, ${r.title}`}>
              {w.open}
            </Link>
          )}
          {(r.state === 'pending' || r.state === 'refused') && (
            <Button variant={r.state === 'pending' ? 'contrast' : 'secondary'} size="sm" icon={<Check size={15} aria-hidden="true" />} busy={busy} onClick={() => void accept()} aria-label={ta.acceptThis(what)}>
              {r.state === 'pending' ? ta.accept : ta.acceptAfter}
            </Button>
          )}
          {r.state === 'accepted' && canFind && !r.item_id && (
            <Link to={`/telechargements?q=${encodeURIComponent(downloadSearch(r))}`} viewTransition className={buttonClass('contrast', 'sm')} aria-label={ta.findThis(what)}>
              <Search size={15} aria-hidden="true" />
              {ta.find}
            </Link>
          )}
          {(r.state === 'pending' || r.state === 'accepted') && (
            <Button variant="secondary" size="sm" icon={<X size={15} aria-hidden="true" />} disabled={busy} onClick={onRefuse} aria-label={ta.refuseThis(what)}>
              {ta.refuse}
            </Button>
          )}
        </div>
      </div>
    </li>
  )
}

function RefuseDialog({ r, onClose }: { r: AdminTitleRequest; onClose: () => void }) {
  const w = words()
  const tx = w.admin.refuseDialog
  const what = whatOf(r)
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const send = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await requestsApi.decide(r.id, 'refused', reason)
      invalidate(adminRequestsResource)
      toast(w.admin.refused(what))
      onClose()
    } catch (err) {
      setError(requestError(err))
      setBusy(false)
    }
  }
  return (
    <Dialog labelledBy="refuse-title" onClose={() => !busy && onClose()} dismissable={!busy && !reason}>
      <form className={styles.form} onSubmit={send}>
        <h2 id="refuse-title">{tx.title(what)}</h2>
        <p className={styles.text}>{tx.text}</p>
        <Field label={tx.reason} hint={reason.length > NOTE_MAX - 60 ? w.dialog.left(NOTE_MAX - reason.length) : undefined}>
          <textarea className={styles.note} value={reason} onChange={(e) => setReason(e.target.value)} placeholder={tx.placeholder} rows={3} maxLength={NOTE_MAX} data-autofocus />
        </Field>
        {error && (
          <p role="alert" className={styles.error}>
            {error}
          </p>
        )}
        <footer>
          <Button type="button" variant="secondary" size="md" onClick={onClose} disabled={busy}>
            {t.common.cancel}
          </Button>
          <Button type="submit" variant="danger" size="md" busy={busy}>
            {w.admin.refuse}
          </Button>
        </footer>
      </form>
    </Dialog>
  )
}
