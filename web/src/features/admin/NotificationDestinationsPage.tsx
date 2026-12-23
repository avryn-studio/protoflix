import { Bell, Check, Copy, KeyRound, MessageCircle, Pencil, Plus, Send, Trash2, TriangleAlert, Webhook } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { errorText } from '../../api/errors'
import { optional } from '../../api/resources/admin'
import { useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Field, TextInput } from '../../design/primitives/Field'
import { Segmented } from '../../design/primitives/Segmented'
import { Switch } from '../../design/primitives/Switch'
import { toast } from '../../design/primitives/toast'
import { formatRelative, t } from '../../i18n'
import { copyText } from './errorReports'
import styles from './NotificationDestinationsPage.module.css'
import { destinationsApi, destinationsResource, reasonText, refusalOf } from './notificationDestinations'
import type { Destination, DestinationInput, DestinationKind, FormField } from './notificationDestinations'
import { ConfirmActions, PageHeader, Pill } from './ui'

/*
 * Gestion › Serveur › Notifications ailleurs (ADR 0034): the administrator's
 * own destinations, what each one hears, a trial for each. What was typed as
 * an address or a token is never shown again: the server does not give it back.
 */

const KINDS: DestinationKind[] = ['discord', 'telegram', 'ntfy', 'webhook']
const icons: Record<DestinationKind, LucideIcon> = { discord: MessageCircle, telegram: Send, ntfy: Bell, webhook: Webhook }
/** Chosen at first: what an administrator wants to know at once. */
const FIRST = ['guardian.alert', 'job.failed', 'update.available'] // i18n-ignore: event kinds

type Secret = { name: string; value: string }

export function NotificationDestinationsPage() {
  const to = t.server.outside
  const probe = optional(useResource(destinationsResource))
  const [adding, setAdding] = useState(false)
  const [secret, setSecret] = useState<Secret | null>(null)

  const list = probe.state === 'ok' ? probe.data.destinations : []
  const open = adding || (probe.state === 'ok' && list.length === 0 && !secret)
  return (
    <>
      <PageHeader title={to.title} description={to.description} />
      {probe.state === 'loading' && <p className={styles.wait}>{to.reading}</p>}
      {probe.state === 'missing' && <p className={styles.wait}>{to.missing}</p>}
      {probe.state === 'failed' && <p className={styles.wait}>{to.failed}</p>}
      {probe.state === 'ok' && (
        <>
          {secret && <SecretOnce secret={secret} onDone={() => setSecret(null)} />}
          {list.length > 0 && (
            <ul className={styles.list} aria-label={to.listLabel}>
              {list.map((d) => (
                <Row key={d.id} d={d} events={probe.data.events} onSecret={setSecret} />
              ))}
            </ul>
          )}
          {open ? (
            <section className={styles.card} aria-labelledby="destination-add">
              <h2 id="destination-add" className={styles.cardTitle}>
                {to.addTitle}
              </h2>
              <DestinationForm events={probe.data.events} onSecret={setSecret} onDone={() => setAdding(false)} cancellable={list.length > 0} />
            </section>
          ) : (
            <Button variant="secondary" icon={<Plus size={16} aria-hidden="true" />} onClick={() => setAdding(true)}>
              {to.add}
            </Button>
          )}
          <p className={styles.privacy}>{to.privacy}</p>
        </>
      )}
    </>
  )
}

/** A webhook's signing secret, this once. */
function SecretOnce({ secret, onDone }: { secret: Secret; onDone: () => void }) {
  const to = t.server.outside
  const [copied, setCopied] = useState(false)
  const box = useRef<HTMLElement>(null)
  // Brought into view and announced: the one moment it is on screen.
  useEffect(() => box.current?.focus(), [secret])
  const copy = () => void copyText(secret.value).then((ok) => (ok ? setCopied(true) : toast(to.copyFailed)))
  return (
    <section ref={box} tabIndex={-1} className={styles.card} data-tone="warning" aria-labelledby="destination-secret">
      <h2 id="destination-secret" className={styles.cardTitle}>
        <KeyRound size={18} aria-hidden="true" />
        {to.secretTitle(secret.name)}
      </h2>
      <p className={styles.note}>{to.secretOnce}</p>
      <div className={styles.secretRow}>
        <code className={styles.secret}>{secret.value}</code>
        <Button variant="secondary" size="sm" icon={copied ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />} onClick={copy}>
          {copied ? to.copied : to.copy}
        </Button>
      </div>
      <div>
        <Button variant="primary" size="sm" onClick={onDone}>
          {to.secretKept}
        </Button>
      </div>
    </section>
  )
}

/* ---------- One destination ---------- */

function Row({ d, events, onSecret }: { d: Destination; events: string[]; onSecret: (s: Secret) => void }) {
  const to = t.server.outside
  const [mode, setMode] = useState<'show' | 'edit' | 'remove'>('show')
  const [busy, setBusy] = useState<'test' | 'toggle' | null>(null)
  const row = useRef<HTMLLIElement>(null)
  const Icon = icons[d.kind]
  const aside = d.state === 'set_aside'

  const run = (what: 'test' | 'toggle', work: Promise<unknown>) => {
    setBusy(what)
    work.catch((e: unknown) => toast(errorText(e, 'general'))).finally(() => setBusy(null))
  }
  const test = () => run('test', destinationsApi.test(d.id).then((why) => toast(why ? to.testFailed(d.name, reasonText(why)) : to.testSent(d.name))))
  const toggle = (enabled: boolean) => run('toggle', destinationsApi.change(d.id, { enabled }))
  const remove = () => {
    setMode('show')
    destinationsApi
      .remove(d.id)
      .then(() => toast(to.removed(d.name)))
      .catch((e: unknown) => toast(errorText(e, 'general')))
  }
  const close = () => {
    setMode('show')
    // Back to the button that opened the form.
    requestAnimationFrame(() => row.current?.querySelector<HTMLButtonElement>('button[data-edit]')?.focus())
  }

  return (
    <li ref={row} className={styles.card}>
      <div className={styles.head}>
        <span className={styles.icon} aria-hidden="true">
          <Icon size={18} strokeWidth={1.7} />
        </span>
        <span className={styles.text}>
          <span className={styles.name}>{d.name}</span>
          <span className={styles.detail}>
            {to.kinds[d.kind]}
            {d.local_network && ` · ${to.atHome}`}
            {` · ${d.last_sent_at ? to.lastSent(formatRelative(d.last_sent_at)) : to.neverSent}`}
          </span>
        </span>
        {aside ? <Pill tone="danger">{to.setAside}</Pill> : !d.enabled && <Pill tone="neutral">{to.off}</Pill>}
        <Switch checked={d.enabled} onChange={toggle} label={to.enabledLabel(d.name)} disabled={busy === 'toggle'} />
      </div>
      {aside && (
        <p className={styles.notice}>
          <TriangleAlert size={16} aria-hidden="true" />
          <span>
            {reasonText(d.error)} {to.setAsideHow}
          </span>
        </p>
      )}
      {mode === 'edit' ? (
        <DestinationForm d={d} events={events} onSecret={onSecret} onDone={close} cancellable />
      ) : (
        <>
          <p className={styles.detail}>{d.events.map((k) => to.events[k] ?? k).join(' · ')}</p>
          {mode === 'remove' ? (
            <div className={styles.actions} role="group" aria-label={to.removeAsk(d.name)}>
              <span className={styles.note}>{to.removeAsk(d.name)}</span>
              <ConfirmActions confirm={to.remove} onConfirm={remove} onCancel={() => setMode('show')} back={() => row.current?.querySelector<HTMLButtonElement>('button[data-remove]')} className={styles.actions} />
            </div>
          ) : (
            <div className={styles.actions}>
              <Button variant="secondary" size="sm" icon={<Send size={15} aria-hidden="true" />} busy={busy === 'test'} onClick={test} aria-label={to.testLabel(d.name)}>
                {to.test}
              </Button>
              <Button data-edit="" variant="ghost" size="sm" icon={<Pencil size={15} aria-hidden="true" />} onClick={() => setMode('edit')} aria-label={to.editLabel(d.name)}>
                {to.edit}
              </Button>
              <Button data-remove="" variant="ghost" size="sm" icon={<Trash2 size={15} aria-hidden="true" />} onClick={() => setMode('remove')} aria-label={to.removeLabel(d.name)}>
                {to.remove}
              </Button>
            </div>
          )}
        </>
      )}
    </li>
  )
}

/* ---------- Adding, changing ---------- */

function DestinationForm({ d, events, onSecret, onDone, cancellable }: { d?: Destination; events: string[]; onSecret: (s: Secret) => void; onDone: () => void; cancellable: boolean }) {
  const to = t.server.outside
  const [kind, setKind] = useState<DestinationKind>(d?.kind ?? 'discord')
  const [name, setName] = useState(d?.name ?? '')
  const [url, setUrl] = useState('')
  const [token, setToken] = useState('')
  const [chat, setChat] = useState('')
  const [local, setLocal] = useState(d?.local_network ?? false)
  const [chosen, setChosen] = useState<string[]>(d?.events ?? FIRST.filter((k) => events.includes(k)))
  const [renew, setRenew] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field: FormField; text: string } | null>(null)
  const on = (field: FormField) => (error?.field === field ? error.text : undefined)
  const atHome = kind === 'ntfy' || kind === 'webhook'
  const tk = to.fields[kind]

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    const label = name.trim() || to.kinds[kind]
    const body: DestinationInput = { name: label, events: chosen, ...(atHome && { local_network: local }) }
    if (!d) body.kind = kind
    // Left empty when changing one: the server keeps what it has.
    if (kind !== 'telegram' && (!d || url.trim())) body.url = url.trim()
    if ((kind === 'telegram' || kind === 'ntfy') && (!d || token.trim())) body.token = token.trim()
    if (kind === 'telegram' && (!d || chat.trim())) body.chat = chat.trim()
    if (d && renew) body.renew_secret = true
    setBusy(true)
    setError(null)
    ;(d ? destinationsApi.change(d.id, body) : destinationsApi.add(body))
      .then((r) => {
        if (r.secret) onSecret({ name: r.destination.name, value: r.secret })
        toast(d ? to.saved(label) : to.added(label))
        onDone()
      })
      .catch((err: unknown) => {
        setError(refusalOf(err, kind) ?? { field: 'form', text: errorText(err, 'general') })
        setBusy(false)
      })
  }

  const keep = d ? to.keep : ''
  return (
    <form className={styles.form} onSubmit={submit} noValidate>
      {!d && (
        <div>
          <Segmented
            label={to.service}
            value={kind}
            onChange={(k) => {
              setKind(k)
              setError(null)
            }}
            options={KINDS.map((k) => ({ id: k, label: to.kinds[k] }))}
          />
        </div>
      )}
      <p className={styles.note}>{tk.how}</p>
      <Field label={to.name} error={on('name')}>
        <TextInput value={name} maxLength={64} placeholder={to.kinds[kind]} autoComplete="off" onChange={(e) => setName(e.target.value)} />
      </Field>
      {kind !== 'telegram' && (
        <Field label={tk.url} hint={keep} error={on('url')}>
          <TextInput type="url" value={url} placeholder={tk.urlExample} autoComplete="off" spellCheck={false} onChange={(e) => setUrl(e.target.value)} />
        </Field>
      )}
      {(kind === 'telegram' || kind === 'ntfy') && (
        <Field label={tk.token} hint={kind === 'ntfy' && d ? to.keepToken : keep} error={on('token')}>
          <TextInput type="password" value={token} autoComplete="new-password" spellCheck={false} onChange={(e) => setToken(e.target.value)} />
        </Field>
      )}
      {kind === 'telegram' && (
        <Field label={to.chat} hint={[to.chatHint, keep].filter(Boolean).join(' ')} error={on('chat')}>
          <TextInput value={chat} autoComplete="off" spellCheck={false} onChange={(e) => setChat(e.target.value)} />
        </Field>
      )}
      {atHome && (
        <label className={styles.choice}>
          <Switch checked={local} onChange={setLocal} />
          <span>
            {to.local}
            <span className={styles.detail}>{to.localHint}</span>
          </span>
        </label>
      )}
      {d?.kind === 'webhook' && (
        <label className={styles.choice}>
          <Switch checked={renew} onChange={setRenew} />
          <span>
            {to.renew}
            <span className={styles.detail}>{to.renewHint}</span>
          </span>
        </label>
      )}
      <fieldset className={styles.events} aria-describedby={on('events') ? 'destination-events-error' : undefined}>
        <legend>{to.eventsTitle}</legend>
        {events.map((k) => (
          <label key={k} className={styles.choice}>
            <Switch size="sm" checked={chosen.includes(k)} onChange={(yes) => setChosen(yes ? [...chosen, k] : chosen.filter((x) => x !== k))} />
            <span>{to.events[k] ?? k}</span>
          </label>
        ))}
        {on('events') && (
          <p id="destination-events-error" className={styles.error} role="alert">
            {on('events')}
          </p>
        )}
      </fieldset>
      {on('form') && (
        <p className={styles.error} role="alert">
          {on('form')}
        </p>
      )}
      <div className={styles.actions}>
        <Button type="submit" variant="primary" size="sm" busy={busy}>
          {d ? t.common.save : to.add}
        </Button>
        {cancellable && (
          <Button variant="ghost" size="sm" type="button" onClick={onDone}>
            {t.common.cancel}
          </Button>
        )}
      </div>
    </form>
  )
}
