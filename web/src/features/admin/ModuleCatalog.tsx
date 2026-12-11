import { AlertTriangle, Check, Download, PackageSearch, Plus, RefreshCw, Search as SearchIcon, SearchX, ShieldAlert, ShieldCheck, Trash2, Upload, X } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import type { CSSProperties, FormEvent } from 'react'
import { Button } from '../../design/primitives/Button'
import { IconButton } from '../../design/primitives/IconButton'
import { EmptyState } from '../../design/primitives/EmptyState'
import { toast } from '../../design/primitives/toast'
import { Dialog } from '../../design/primitives/Dialog'
import { Field, TextInput } from '../../design/primitives/Field'
import type { ModuleOffer, ModuleSource, ModuleStore } from '../../lib/moduleStore'
import { formatBytes, formatRelative, t } from '../../i18n'
import { OfferCapabilities } from './OfferCapabilities'
import { addedLabel } from './offerWords'
import parts from './ModuleParts.module.css'
import det from './ModuleDetail.module.css'
import { confinementReason } from '../../lib/moduleText'
import styles from './ModulesPage.module.css'
import { categoryLabel, offerLook } from './modulesMeta'
import { Family, Tile, TileState } from './ModuleTile'
import tiles from './ModuleTile.module.css'
import type { ModuleCategory } from '../../lib/catalog'

/*
 * Installing modules (ADR 0024): the catalogue the repositories offer, and
 * the repositories themselves. Nothing here calls a repository until asked,
 * and nothing is installed without seeing what it may do.
 */

const matches = (q: string, ...texts: string[]) => !q || texts.some((x) => x.toLocaleLowerCase().includes(q.toLocaleLowerCase()))

const offerKey = (o: ModuleOffer) => (o.token ? `fichier/${o.token}` : `${o.source}/${o.id}`)

/** What a tile says at its foot: what can be done with it, or that it is there. */
function OfferStatus({ o }: { o: ModuleOffer }) {
  const ts = t.server.modules.store
  if (o.update)
    return (
      <>
        <TileState tone="info">{ts.update}</TileState>
        <span className={`${tiles.meta} tabular`}>
          {o.installed_version} → {o.version}
        </span>
      </>
    )
  if (o.installed_version)
    return (
      <TileState tone="success" icon={Check}>
        {ts.installed}
      </TileState>
    )
  return (
    <span className={`${tiles.meta} tabular`}>
      {o.version} · {formatBytes(o.size)}
    </span>
  )
}

function OfferTile({ o, current, onOpen, i }: { o: ModuleOffer; current: boolean; onOpen: () => void; i: number }) {
  const ts = t.server.modules.store
  const { icon, hue } = offerLook(o)
  return (
    <Tile
      hue={hue}
      icon={icon}
      lit={!o.installed_version || o.update}
      name={o.name}
      text={o.description}
      i={i}
      current={current}
      onOpen={onOpen}
      badges={!o.official && <span className={parts.badge} data-tone="danger">{ts.unofficial}</span>}
      status={<OfferStatus o={o} />}
    />
  )
}

/**
 * One module on offer, before the yes: what it is, where it comes from,
 * what it may do, and the warnings, then the install. A module from
 * outside the official repository waits for the risk to be accepted.
 */
function OfferDetail({ o, store, onBack, onOpenInstalled }: { o: ModuleOffer; store: ModuleStore; onBack: () => void; onOpenInstalled: (id: string) => void }) {
  const ts = t.server.modules.store
  const tc = t.server.modules.catalog
  const tm = t.server.modules
  const [accepted, setAccepted] = useState(false)
  // An update that asks for more is agreed to again, official or not.
  const widened = !!o.update && o.added_capabilities.length > 0
  const [acceptedWider, setAcceptedWider] = useState(false)
  const ready = (o.official || accepted) && (!widened || acceptedWider)
  const { icon: Glyph, hue } = offerLook(o)
  const installed = !!o.installed_version && !o.update
  const source = store.overview?.sources.find((s) => s.id === o.source)
  const facts: [string, string][] = [
    [tm.version, o.update && o.installed_version ? `${o.installed_version} → ${o.version}` : o.version],
    [tc.sizeLabel, formatBytes(o.size)],
    [tc.category, categoryLabel(o.category as ModuleCategory)?.title ?? o.category],
    [tc.from, o.token ? tc.fromFile : o.source_name],
  ]
  const install = () =>
    void store.install(o, !o.official && accepted).then((ok) => {
      if (!ok) return
      const td = t.server.modules.done
      // Done here: the panel gives way, and the notice says where it went.
      onBack()
      toast(o.update ? td.updated(o.name) : td.installed(o.name), { action: { label: td.open, run: () => onOpenInstalled(o.id) } })
    })

  return (
    <article className={det.detail} style={{ '--hue': hue } as CSSProperties} data-offer aria-labelledby="offer-name" key={offerKey(o)}>
      <span className={det.scene} aria-hidden="true">
        <Glyph className={det.glyph} strokeWidth={1.1} />
      </span>
      <IconButton label={t.common.close} variant="floating" size="sm" tooltip="none" /* i18n-ignore: a prop value */ className={det.close} onClick={onBack}>
        <X size={18} />
      </IconButton>
      <header className={det.detailHead}>
        <span className={det.bigMark} aria-hidden="true">
          <Glyph size={30} strokeWidth={1.8} />
        </span>
        <div className={det.detailTitle}>
          <h2 id="offer-name">{o.name}</h2>
          <p className={det.origin}>
            {source ? (source.official ? tm.sourcesView.official : tm.sourcesView.thirdParty) : o.source_name}
            {o.official ? <span className={parts.badge} data-tone="success">{tc.official}</span> : <span className={parts.badge} data-tone="danger">{ts.unofficial}</span>}
          </p>
        </div>
        {installed && (
          <div className={det.detailSwitch}>
            <Button variant="secondary" size="sm" icon={<Check size={15} />} onClick={() => onOpenInstalled(o.id)}>
              {tc.openInstalled}
            </Button>
          </div>
        )}
      </header>

      <div className={det.main}>
      <p className={det.detailDesc}>{o.description}</p>

      <dl className={det.facts}>
        {facts.map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd className="tabular">{v}</dd>
          </div>
        ))}
      </dl>

      <section className={det.section}>
        <h3>{ts.mayDo}</h3>
        <OfferCapabilities caps={o} official={o.official} />
      </section>

      {!installed && (
        // The yes comes last: after what it agrees to.
        <section className={det.decision} aria-label={o.update ? ts.update : ts.install}>
          {widened && (
            <div className={parts.callout} data-state="needs_setup">
              <ShieldAlert size={16} aria-hidden="true" />
              <span>
                {ts.widened(o.added_capabilities.map(addedLabel).join(', '))}
                <label className={parts.check}>
                  <input type="checkbox" checked={acceptedWider} onChange={(e) => setAcceptedWider(e.target.checked)} />
                  {ts.acceptWider}
                </label>
              </span>
            </div>
          )}
          {!o.official && (
            <div className={parts.callout} data-state="error">
              <ShieldAlert size={16} aria-hidden="true" />
              <span>
                {tm.notices.unofficialWarning}
                <label className={parts.check}>
                  <input type="checkbox" checked={accepted} onChange={(e) => setAccepted(e.target.checked)} />
                  {ts.acceptRisk}
                </label>
              </span>
            </div>
          )}
          {store.error && (
            <p className={`${parts.error} ${det.detailError}`} role="alert">
              {store.error}
            </p>
          )}
          <div className={det.decisionRow}>
            <p id="offer-pending" className={det.decisionHint}>
              {!ready ? ts.tickFirst : o.update ? ts.updateHint(o.installed_version ?? '', o.version) : ts.installHint}
            </p>
            <Button variant="contrast" icon={<Download size={16} />} busy={store.busy} disabled={!ready} aria-describedby="offer-pending" onClick={install}>
              {o.update ? ts.update : ts.install}
            </Button>
          </div>
        </section>
      )}

      </div>
    </article>
  )
}

/** Official updates that ask for nothing more: those can go all at once. */
const quietUpdate = (o: ModuleOffer) => o.update && o.official && o.added_capabilities.length === 0

/** The catalogue: updates first, then what can be installed, then what already is; the one chosen in the side panel. */
export function CatalogView({ store, chosen, select, onSources, onOpenInstalled }: { store: ModuleStore; chosen: string | null; select: (key: string | null) => void; onSources: () => void; onOpenInstalled: (id: string) => void }) {
  const ts = t.server.modules.store
  const tc = t.server.modules.catalog
  const [q, setQ] = useState('')
  const [pending, setPending] = useState<ModuleOffer | null>(null)
  const [bulk, setBulk] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  const { overview } = store
  if (!overview) return null
  const offers = overview.offers.filter((o) => matches(q, o.name, o.description, o.source_name))
  const groups = [
    { key: 'updates', title: tc.updates, list: offers.filter((o) => o.update) },
    { key: 'available', title: tc.available, list: offers.filter((o) => !o.installed_version) },
    { key: 'installed', title: tc.alreadyInstalled, list: offers.filter((o) => o.installed_version && !o.update) },
  ].filter((g) => g.list.length > 0)
  const all = [pending, ...overview.offers].filter((o): o is ModuleOffer => !!o)
  // Its panel is open while it is in the address.
  const open = chosen ? all.find((o) => offerKey(o) === chosen) : undefined
  const quiet = overview.offers.filter(quietUpdate)
  const onFile = (f?: File) => {
    if (f)
      void store.upload(f).then((o) => {
        if (!o) return
        setPending(o)
        select(offerKey(o))
      })
  }
  const updateAll = async () => {
    setBulk(true)
    let done = 0
    for (const o of quiet) {
      if (!(await store.install(o, false))) break
      done++
    }
    setBulk(false)
    if (done) toast(t.server.modules.done.updatedMany(done))
  }
  const checked = !!overview.checked_at
  const noSource = overview.sources.length === 0
  const showList = checked && !noSource && overview.offers.length > 0
  let rank = 0

  return (
    <div className={styles.view} data-wall>
      <div className={styles.toolbar}>
        {showList && <Search value={q} onChange={setQ} label={tc.search} />}
        <div className={styles.toolbarEnd}>
          {checked && <span className={styles.checkedAt}>{tc.checkedAt(formatRelative(overview.checked_at!))}</span>}
          <Button variant="secondary" size="sm" icon={<Upload size={15} />} disabled={store.busy} onClick={() => file.current?.click()}>
            {ts.fromFile}
          </Button>
          {checked && !noSource && (
            <Button variant="secondary" size="sm" icon={<RefreshCw size={15} />} busy={store.busy && !bulk} disabled={store.busy} onClick={() => void store.check()}>
              {tc.recheck}
            </Button>
          )}
          <input
            ref={file}
            type="file"
            hidden
            aria-label={ts.fromFile}
            onChange={(e) => {
              onFile(e.target.files?.[0])
              e.target.value = ''
            }}
          />
        </div>
      </div>

      {!overview.confinement.files && (
        <div className={styles.notice}>
          <ShieldAlert size={18} aria-hidden="true" />
          <div>
            <b>{tc.confinedTitle}</b>
            <p>{tc.confinedText}</p>
            <details>
              <summary>{tc.why}</summary>
              <p>{t.server.modules.notices.noConfinement(confinementReason(overview.confinement.reason))}</p>
            </details>
          </div>
        </div>
      )}
      {store.error && !open && (
        <p className={parts.error} role="alert">
          {store.error}
        </p>
      )}

      {!showList && !pending ? (
        !checked || noSource ? (
          <div className={styles.discover}>
            <span className={styles.discoverIcon} aria-hidden="true">
              <PackageSearch size={30} strokeWidth={1.6} />
            </span>
            <h2>{tc.discoverTitle}</h2>
            <p>{noSource ? tc.noSource : tc.discoverText}</p>
            <div className={styles.discoverActions}>
              {noSource ? (
                <Button icon={<Plus size={16} />} onClick={onSources}>
                  {tc.goSources}
                </Button>
              ) : (
                <Button icon={<RefreshCw size={16} />} busy={store.busy} onClick={() => void store.check()}>
                  {tc.consult}
                </Button>
              )}
            </div>
          </div>
        ) : (
          <EmptyState
            icon={PackageSearch}
            title={ts.nothing}
            text={ts.nothingWhy}
            action={
              <Button variant="secondary" icon={<Plus size={16} />} onClick={onSources}>
                {tc.goSources}
              </Button>
            }
          />
        )
      ) : (
        <>
          {pending && (
            <Family id="offers-file" title={tc.fromFile}>
              <OfferTile o={pending} current={open === pending} onOpen={() => select(offerKey(pending))} i={rank++} />
            </Family>
          )}
          {groups.length === 0 && q && (
            <EmptyState
              icon={SearchX}
              title={t.server.modules.noResult}
              text={tc.noMatch(q)}
              action={
                <Button variant="secondary" size="sm" onClick={() => setQ('')}>
                  {t.server.modules.clearSearch}
                </Button>
              }
            />
          )}
          {groups.map((g) => (
            <Family
              key={g.key}
              id={`offers-${g.key}`}
              title={g.title}
              count={g.list.length}
              action={
                // Official updates that ask for nothing more go all at once, from their own family.
                g.key === 'updates' &&
                quiet.length > 1 && (
                  <Button size="sm" variant="contrast" icon={<Download size={15} />} busy={bulk} disabled={store.busy} onClick={() => void updateAll()}>
                    {tc.updateAll(quiet.length)}
                  </Button>
                )
              }
            >
              {g.list.map((o) => (
                <OfferTile key={offerKey(o)} o={o} current={o === open} onOpen={() => select(offerKey(o))} i={rank++} />
              ))}
            </Family>
          ))}
        </>
      )}
      {open && (
        <Dialog placement="side" size="wide" labelledBy="offer-name" onClose={() => select(null)}>
          <OfferDetail o={open} store={store} onBack={() => select(null)} onOpenInstalled={onOpenInstalled} />
        </Dialog>
      )}
    </div>
  )
}

/** A key, short enough to read and compare: its start and its end. */
const shortKey = (k?: string) => {
  if (!k) return ''
  const [scheme, body = k] = k.includes(':') ? k.split(':', 2) : ['', k]
  const short = body.length > 16 ? `${body.slice(0, 8)}…${body.slice(-6)}` : body
  return scheme ? `${scheme}:${short}` : short
}

function SourceRow({ s, store }: { s: ModuleSource; store: ModuleStore }) {
  const ts = t.server.modules.store
  const tv = t.server.modules.sourcesView
  // Removed, then said; with its key known, put back as it was in one click.
  const remove = () =>
    void store.removeSource(s.id).then((ok) => {
      if (!ok) return
      const td = t.server.modules.done
      const key = s.public_key
      toast(td.sourceRemoved(s.name), key ? { action: { label: td.undo, run: () => void store.addSource(s.name, s.url, key) } } : {})
    })
  return (
    <li className={styles.source} data-official={s.official || undefined}>
      <span className={styles.sourceScene} aria-hidden="true">
        {s.official ? <ShieldCheck className={styles.sourceGlyph} strokeWidth={1.1} /> : <ShieldAlert className={styles.sourceGlyph} strokeWidth={1.1} />}
      </span>
      <div className={styles.sourceHead}>
        <span className={styles.sourceMark} aria-hidden="true">
          {s.official ? <ShieldCheck size={20} /> : <ShieldAlert size={20} />}
        </span>
        <div className={styles.sourceTitle}>
          <h3 className={styles.sourceName}>
            {s.name}
            {!s.official && <span className={parts.badge} data-tone="danger">{ts.unofficial}</span>}
          </h3>
          <span className={styles.sourceTrust}>{s.official ? tv.official : tv.thirdParty}</span>
        </div>
      </div>
      <dl className={styles.sourceFacts}>
        <div>
          <dt>{ts.sourceUrl}</dt>
          <dd className={styles.sourceUrl}>{s.url}</dd>
        </div>
        {s.public_key && (
          <div>
            <dt>{tv.key}</dt>
            <dd>
              <code>{shortKey(s.public_key)}</code>
            </dd>
          </div>
        )}
      </dl>
      {s.error && (
        // What it means first; the server's own words folded, for whoever must fix it.
        <div className={styles.sourceError}>
          <AlertTriangle size={15} aria-hidden="true" />
          <div>
            <b>{tv.failed}</b>
            <p>{tv.failedWhy}</p>
            <details>
              <summary>{tv.failedDetail}</summary>
              <code>{s.error}</code>
            </details>
          </div>
        </div>
      )}
      {!s.official && (
        <div className={styles.sourceFoot}>
          <Button variant="ghost" size="sm" icon={<Trash2 size={14} />} aria-label={ts.removeSource(s.name)} disabled={store.busy} onClick={() => remove()}>
            {t.server.modules.sourcesView.remove}
          </Button>
        </div>
      )}
    </li>
  )
}

function AddSourceDialog({ store, onClose }: { store: ModuleStore; onClose: () => void }) {
  const ts = t.server.modules.store
  const tv = t.server.modules.sourcesView
  const head = useId()
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [key, setKey] = useState('')
  const [accepted, setAccepted] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    void store.addSource(name, url, key).then((ok) => {
      if (!ok) return
      toast(t.server.modules.done.sourceAdded(name))
      onClose()
    })
  }
  return (
    <Dialog labelledBy={head} onClose={onClose} dismissable={!store.busy && !name && !url && !key}>
      <form className={styles.dialog} onSubmit={submit}>
        <h2 id={head}>{tv.addTitle}</h2>
        <Field label={ts.sourceName}>
          <TextInput value={name} required maxLength={80} onChange={(e) => setName(e.target.value)} data-autofocus />
        </Field>
        <Field label={ts.sourceUrl}>
          <TextInput value={url} required type="url" placeholder="https://" /* i18n-ignore: a scheme */ onChange={(e) => setUrl(e.target.value)} />
        </Field>
        <Field label={ts.sourceKey}>
          <TextInput value={key} required spellCheck={false} placeholder="ed25519:" /* i18n-ignore: a key format */ onChange={(e) => setKey(e.target.value)} />
        </Field>
        <div className={parts.callout} data-state="error">
          <ShieldAlert size={16} aria-hidden="true" />
          <span>
            {ts.sourceWarning}
            <label className={parts.check}>
              <input type="checkbox" checked={accepted} onChange={(e) => setAccepted(e.target.checked)} />
              {ts.acceptRisk}
            </label>
          </span>
        </div>
        {store.error && (
          <p className={parts.error} role="alert">
            {store.error}
          </p>
        )}
        <footer className={styles.dialogFoot}>
          <Button type="button" variant="ghost" onClick={onClose}>
            {t.common.cancel}
          </Button>
          <Button type="submit" disabled={!accepted} busy={store.busy}>
            {ts.addSource}
          </Button>
        </footer>
      </form>
    </Dialog>
  )
}

export function SourcesView({ store }: { store: ModuleStore }) {
  const tv = t.server.modules.sourcesView
  const [adding, setAdding] = useState(false)
  const { overview } = store
  if (!overview) return null
  return (
    <div className={styles.view}>
      <div className={styles.toolbar}>
        <p className={styles.lead}>{tv.lead}</p>
      </div>
      {store.error && !adding && (
        <p className={parts.error} role="alert">
          {store.error}
        </p>
      )}
      <ul className={styles.sources}>
        {overview.sources.map((s) => (
          <SourceRow key={s.id} s={s} store={store} />
        ))}
        {/* Adding one is a place of the wall, as adding a library is. */}
        <li className={styles.addSource}>
          <button onClick={() => setAdding(true)}>
            <span className={styles.addIcon} aria-hidden="true">
              <Plus size={20} />
            </span>
            <b>{tv.add}</b>
            <small>{overview.sources.length === 0 ? tv.none : tv.addHint}</small>
          </button>
        </li>
      </ul>
      {adding && <AddSourceDialog store={store} onClose={() => setAdding(false)} />}
    </div>
  )
}

/** The search field of a view's toolbar. */
export function Search({ value, onChange, label }: { value: string; onChange: (v: string) => void; label: string }) {
  return (
    <label className={styles.search}>
      <SearchIcon size={16} aria-hidden="true" />
      <input type="search" value={value} placeholder={label} aria-label={label} onChange={(e) => onChange(e.target.value)} />
    </label>
  )
}
