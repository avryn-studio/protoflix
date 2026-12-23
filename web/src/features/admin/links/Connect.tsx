import { Copy as CopyIcon, Globe, House, Link2, Network, TriangleAlert, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link as RouterLink, useNavigate } from 'react-router-dom'
import { Button } from '../../../design/primitives/Button'
import { Field, TextInput } from '../../../design/primitives/Field'
import { toast } from '../../../design/primitives/toast'
import { t } from '../../../i18n'
import { copyText } from '../../../lib/clipboard'
import { federation } from '../../../lib/federation'
import type { Reach } from '../../../lib/federation'
import { useMe } from '../../../lib/serverSession'
import { linkError } from '../../links/errors'
import { routeOf } from '../server/sections'
import { refreshLinks } from './linkData'
import styles from './Links.module.css'

/*
 * Making a link (ADR 0050): an invitation to give, or one received. Each is
 * opened by its own address, above the links already there.
 */

/** How another server reaches this one, said before a code is made. */
export function ReachNote({ reach }: { reach: Reach }) {
  const tx = t.server.links.reach
  const pub = reach.addresses.find((a) => a.scope === 'public')
  const vpn = reach.addresses.filter((a) => a.scope === 'vpn').map((a) => a.address)
  const setPublic = (
    <p>
      <RouterLink to="/admin/modules">{tx.setPublic}</RouterLink>
    </p>
  )
  if (reach.from === 'internet' && pub) {
    return (
      <div className={styles.reach} data-tone="ok">
        <Globe size={18} aria-hidden="true" />
        <p>{tx.internet(pub.address)}</p>
      </div>
    )
  }
  if (reach.from === 'local' && vpn.length > 0) {
    return (
      <div className={styles.reach} data-tone="ok">
        <Network size={18} aria-hidden="true" />
        <div>
          <p>{tx.vpn(vpn.join(', '))}</p>
          <p className={styles.muted}>{tx.vpnHow}</p>
        </div>
      </div>
    )
  }
  if (reach.from !== 'local') {
    return (
      <div className={styles.reach} data-tone="warn">
        <TriangleAlert size={18} aria-hidden="true" />
        <div>
          <p>{tx.unverified(pub?.address ?? '')}</p>
          <p className={styles.muted}>{tx.unverifiedHow}</p>
          {setPublic}
        </div>
      </div>
    )
  }
  // Only at home: one line, the simplest way out, the rest folded (review V1, 3.7).
  return (
    <div className={styles.reach} data-tone="warn">
      <House size={18} aria-hidden="true" />
      <div>
        <p>{tx.local}</p>
        <p className={styles.muted}>{tx.simplest}</p>
        {reach.in_container && <p className={styles.muted}>{tx.container}</p>}
        <details className={styles.more}>
          <summary>{tx.more}</summary>
          <p className={styles.muted}>{tx.localHow}</p>
          {setPublic}
        </details>
      </div>
    </div>
  )
}

/** The panel of one of the two ways, under the page's title: the keyboard starts in it, a cross closes it. */
function Panel({ title, lead, children }: { title: string; lead: string; children: ReactNode }) {
  const head = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    head.current?.focus({ preventScroll: true })
  }, [])
  return (
    <section className={styles.panel} aria-labelledby="link-panel">
      <header>
        <div>
          <h2 id="link-panel" ref={head} tabIndex={-1}>
            {title}
          </h2>
          <p className={styles.muted}>{lead}</p>
        </div>
        <RouterLink to={routeOf('links')} className={styles.close} aria-label={t.common.close}>
          <X size={19} aria-hidden="true" />
        </RouterLink>
      </header>
      <div className={styles.stack}>{children}</div>
    </section>
  )
}

// The addresses last added to an invitation, kept in this browser.
const extraKey = 'protoflix.links.extraAddresses' // i18n-ignore: a storage key

export function InvitePanel({ reach }: { reach?: Reach }) {
  const tx = t.server.links.invite
  const account = useMe()
  const [label, setLabel] = useState('')
  const [extra, setExtra] = useState(() => localStorage.getItem(extraKey) ?? '')
  // null: open on its own when an address was added before, or when a container hides the machine's.
  const [more, setMore] = useState<boolean | null>(null)
  const moreOpen = more ?? (extra !== '' || (reach?.from === 'local' && !!reach.in_container))
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const create = async () => {
    setBusy(true)
    try {
      const added = extra.split(/[\s,;]+/).filter(Boolean)
      const r = await federation.invite(label, added)
      localStorage.setItem(extraKey, added.join(' '))
      setCode(r.code)
      setLabel('')
      refreshLinks()
    } catch (e) {
      toast(linkError(e))
    } finally {
      setBusy(false)
    }
  }
  const message = tx.message(account?.display_name ?? '', code)
  const copy = (text: string, done: string) => copyText(text).then((ok) => toast(ok ? done : tx.copyFailed))
  return (
    <Panel title={tx.title} lead={tx.lead}>
      {code ? (
        <div className={styles.code}>
          <Field label={tx.messageLabel} hint={tx.once}>
            <textarea className={styles.message} readOnly value={message} rows={8} onFocus={(e) => e.currentTarget.select()} />
          </Field>
          <div className={styles.actions}>
            <Button variant="contrast" icon={<CopyIcon size={16} aria-hidden="true" />} onClick={() => copy(message, tx.copiedMessage)} autoFocus>
              {tx.copyMessage}
            </Button>
            <Button variant="secondary" onClick={() => copy(code, tx.copied)}>
              {tx.copy}
            </Button>
          </div>
        </div>
      ) : (
        <>
          {reach && <ReachNote reach={reach} />}
          <Field label={tx.label} hint={tx.labelHint}>
            <TextInput value={label} maxLength={80} onChange={(e) => setLabel(e.target.value)} />
          </Field>
          {moreOpen && (
            <Field label={tx.extra} hint={tx.extraHint}>
              <TextInput
                value={extra}
                maxLength={400}
                placeholder="100.101.102.103:8097"
                spellCheck={false}
                onChange={(e) => {
                  setMore(true)
                  setExtra(e.target.value)
                }}
              />
            </Field>
          )}
          <div className={styles.actions}>
            <Button variant="contrast" onClick={create} busy={busy}>
              {tx.create}
            </Button>
            {!moreOpen && (
              <Button variant="ghost" onClick={() => setMore(true)}>
                {tx.extraOpen}
              </Button>
            )}
          </div>
        </>
      )}
    </Panel>
  )
}

export function AcceptPanel() {
  const tx = t.server.links.accept
  const navigate = useNavigate()
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const accept = async () => {
    setBusy(true)
    try {
      const l = await federation.accept(code, '')
      toast(tx.done(l.peer_name))
      refreshLinks()
      navigate(routeOf('links', l.id), { viewTransition: true })
    } catch (e) {
      toast(linkError(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Panel title={tx.title} lead={tx.lead}>
      <Field label={tx.code}>
        <textarea className={styles.codeText} value={code} rows={5} onChange={(e) => setCode(e.target.value)} spellCheck={false} />
      </Field>
      <div>
        <Button variant="contrast" onClick={accept} busy={busy} disabled={!code.trim()} icon={<Link2 size={16} aria-hidden="true" />}>
          {tx.action}
        </Button>
      </div>
    </Panel>
  )
}
