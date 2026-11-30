import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { AlertTriangle, ArrowRight, Check as CheckIcon, Clock, Copy, FilePlus2, Package, Sparkles, Trash2, Workflow } from 'lucide-react'
import { formatRelative, t, useLocale } from '../../../i18n'
import { errorText } from '../../../api/errors'
import { api } from '../../../lib/api'
import { Button } from '../../../design/primitives/Button'
import { buttonClass } from '../../../design/primitives/buttonClass'
import { Dialog } from '../../../design/primitives/Dialog'
import { Field, Select, TextInput } from '../../../design/primitives/Field'
import { toast } from '../../../design/primitives/toast'
import { Skeleton } from '../../../design/primitives/Skeleton'
import { PageHeader } from '../ui'
import { idFromName, newManifest, studioApi } from './api'
import type { DraftSummary, Example, Manifest } from './api'
import { familyOf, hueOf } from './families'
import { emptyGraph, pinOf } from './model'
import type { Card, Graph, Screen, WidgetSpec } from './model'
import { problemsOf } from './problems'
import { ScreenThumb } from './screens/ScreenThumb'
import styles from './Drafts.module.css'

/*
 * The first page of the editor: the drafts, each with what it looks like (its
 * first screen, drawn small) and where it stands (checked, installed); the
 * examples to start from, the easiest way to learn; the modules installed here
 * made without code; and « Nouveau module », a short dialog.
 */

/** A graph in small: its cards in their family's colour, its links. */
export function GraphPreview({ graph, cards }: { graph: Graph | null; cards: Record<string, Card> }) {
  const W = 260
  const H = 120
  const nodes = graph?.nodes ?? []
  if (!nodes.length) return <div className={styles.previewEmpty} aria-hidden="true" />
  const CW = 200
  const CH = 90
  const xs = nodes.map((n) => n.at?.[0] ?? 0)
  const ys = nodes.map((n) => n.at?.[1] ?? 0)
  const x1 = Math.min(...xs)
  const y1 = Math.min(...ys)
  const w = Math.max(...xs) + CW - x1
  const h = Math.max(...ys) + CH - y1
  const k = Math.min((W - 24) / w, (H - 24) / h, 0.5)
  const ox = (W - w * k) / 2
  const oy = (H - h * k) / 2
  const at = (id: string) => {
    const n = nodes.find((m) => m.id === id)
    return n ? [ox + ((n.at?.[0] ?? 0) - x1) * k, oy + ((n.at?.[1] ?? 0) - y1) * k] : null
  }
  return (
    // A big graph in small is a tangle of links: they fade so the cards' shape reads.
    <svg className={styles.preview} viewBox={`0 0 ${W} ${H}`} aria-hidden="true" data-dense={nodes.length > 12 || undefined}>
      {(graph?.links ?? []).map((l, i) => {
        const a = at(pinOf(l.from).node)
        const b = at(pinOf(l.to).node)
        if (!a || !b) return null
        const ax = a[0] + CW * k
        const ay = a[1] + (CH * k) / 2
        const by = b[1] + (CH * k) / 2
        const c = Math.max(8, Math.abs(b[0] - ax) / 2)
        return <path key={i} d={`M${ax},${ay} C${ax + c},${ay} ${b[0] - c},${by} ${b[0]},${by}`} className={styles.previewLink} />
      })}
      {nodes.map((n) => {
        const p = at(n.id)!
        return (
          <rect
            key={n.id}
            x={p[0]}
            y={p[1]}
            width={CW * k}
            height={CH * k}
            rx={3}
            /* i18n-ignore: CSS values */
            style={{ fill: hueOf(familyOf(cards[n.card])) }}
            className={styles.previewCard}
          />
        )
      })}
    </svg>
  )
}

/** A module's first drawn screen, in the order of its manifest. */
function firstScreen(manifest: Manifest | undefined, graph: Graph | null): { screen: Screen; placement?: string } | null {
  for (const sf of manifest?.surfaces ?? []) {
    const sc = graph?.screens?.[sf.name]
    if (sc) return { screen: sc, placement: sf.placement }
  }
  return null
}

type Look = { cards: Record<string, Card>; widgets: WidgetSpec[]; lang: string }

function DraftCard({
  draft,
  look,
  installed,
  onOpen,
  onDuplicate,
  onRemove,
  i,
}: {
  draft: DraftSummary
  look: Look
  /** The version installed on this server, if it is. */
  installed?: string
  onOpen: () => void
  onDuplicate: () => void
  onRemove: () => void
  i: number
}) {
  const ts = t.server.studio.drafts
  const [doc, setDoc] = useState<{ manifest: Manifest; graph: Graph } | null>(null)
  // Where it stands: undefined while checked, then the number of problems; -1 when it could not be checked.
  const [problems, setProblems] = useState<number | undefined>(undefined)
  // Removing asks twice: the first press arms the button, a second one removes.
  const [arming, setArming] = useState(false)
  const label = draft.name || draft.id
  useEffect(() => {
    let live = true
    studioApi
      .draft(draft.id)
      .then((d) => {
        if (!live) return
        const graph = { ...emptyGraph(), ...d.graph }
        setDoc({ manifest: d.manifest, graph })
        return studioApi.check(d.manifest, graph, draft.id).then((c) => live && setProblems(problemsOf(c).length))
      })
      .catch(() => live && setProblems(-1))
    return () => {
      live = false
    }
  }, [draft.id])
  const first = firstScreen(doc?.manifest, doc?.graph ?? null)
  const version = doc?.manifest.version as string | undefined
  return (
    <li className={styles.draftItem}>
      {/* i18n-ignore: CSS values */}
      <button type="button" className={styles.draft} onClick={onOpen} aria-label={ts.open(label)} style={{ ['--i' as string]: i }}>
        {first ? (
          <ScreenThumb
            screen={first.screen}
            placement={first.placement}
            specs={look.widgets}
            lang={look.lang}
            assetUrl={(name) => `/api/v1/admin/blueprints/drafts/${encodeURIComponent(draft.id)}/assets/${encodeURIComponent(name)}`}
          />
        ) : (
          <GraphPreview graph={doc?.graph ?? null} cards={look.cards} />
        )}
        <span className={styles.draftText}>
          <strong>{label}</strong>
          <span className={styles.states}>
            {problems === undefined ? null : problems < 0 ? (
              <span className={styles.state}>{ts.unchecked}</span>
            ) : problems === 0 ? (
              <span className={styles.state} data-tone="ok">
                <CheckIcon size={12} aria-hidden="true" />
                {ts.checked}
              </span>
            ) : (
              <span className={styles.state} data-tone="warning">
                <AlertTriangle size={12} aria-hidden="true" />
                {ts.problems(problems)}
              </span>
            )}
            {installed && (
              <span className={styles.state} data-tone={installed === version ? 'info' : 'neutral'}>
                <Package size={12} aria-hidden="true" />
                {installed === version ? ts.installedAs(installed) : ts.installedOlder(installed)}
              </span>
            )}
          </span>
          <span className={styles.when}>{ts.edited(formatRelative(draft.updated_at))}</span>
        </span>
        <ArrowRight className={styles.go} size={16} aria-hidden="true" />
      </button>
      <div
        className={styles.draftActions}
        data-arming={arming || undefined}
        onMouseLeave={() => setArming(false)}
        // Leaving the two buttons, by Tab or a click elsewhere, keeps the draft.
        onBlur={(e) => !e.currentTarget.contains(e.relatedTarget as Node | null) && setArming(false)}
      >
        {arming ? (
          <>
            {/* The safe choice has the focus: Enter twice never deletes. The keys make new buttons, so it takes it. */}
            <button key="keep" type="button" className={styles.draftAction} onClick={() => setArming(false)} autoFocus>
              {ts.keep}
            </button>
            <button key="sure" type="button" className={styles.draftAction} data-danger="true" onClick={onRemove}>
              <Trash2 size={14} aria-hidden="true" />
              {ts.removeSure}
            </button>
          </>
        ) : (
          <>
            <button key="duplicate" type="button" className={styles.draftAction} onClick={onDuplicate} aria-label={ts.duplicate(label)} title={ts.duplicateHint}>
              <Copy size={14} aria-hidden="true" />
            </button>
            <button key="remove" type="button" className={styles.draftAction} onClick={() => setArming(true)} aria-label={ts.remove(label)} title={ts.removeHint}>
              <Trash2 size={14} aria-hidden="true" />
            </button>
          </>
        )}
      </div>
    </li>
  )
}

/** An example (or an installed module) to start from: what it looks like, what it teaches, how long it takes. */
function StartCard({ e, look, text, action, onChoose, i }: { e: Example; look: Look; text: { name: string; what: string; learn?: string; minutes?: number }; action: string; onChoose: () => void; i: number }) {
  const ts = t.server.studio.drafts
  const screen = e.screen as unknown as Screen | undefined
  return (
    // i18n-ignore: CSS values
    <li className={styles.example} style={{ ['--i' as string]: i }}>
      <button type="button" className={styles.exampleButton} onClick={onChoose}>
        {screen?.blocks ? <ScreenThumb screen={screen} placement={e.placement} specs={look.widgets} lang={look.lang} /> : (
          // A module without a screen works behind the scenes: say so, rather than draw nothing.
          <div className={styles.previewEmpty}>
            <Workflow size={22} strokeWidth={1.6} aria-hidden="true" />
            <span>{ts.noScreen}</span>
          </div>
        )}
        <span className={styles.exampleBody}>
          <strong>{text.name}</strong>
          <span className={styles.exampleWhat}>{text.what}</span>
          {text.learn && <span className={styles.learn}>{ts.learn(text.learn)}</span>}
          <span className={styles.exampleFoot}>
            {text.minutes ? (
              <span className={styles.count}>
                <Clock size={12} aria-hidden="true" />
                {ts.minutes(text.minutes)}
              </span>
            ) : (
              <span />
            )}
            <span className={styles.use}>
              {action}
              <ArrowRight size={14} aria-hidden="true" />
            </span>
          </span>
        </span>
      </button>
    </li>
  )
}

/** « Nouveau module »: its name (the id follows it), and what it starts from. */
function NewModule({
  starts,
  initial,
  textOf,
  taken,
  onClose,
  onCreated,
}: {
  starts: Example[]
  initial: Example | null
  textOf: (e: Example) => { name: string }
  taken: Set<string>
  onClose: () => void
  onCreated: (id: string, fromExample: boolean) => void
}) {
  const ts = t.server.studio
  const td = ts.drafts
  const [from, setFrom] = useState(initial?.key ?? '')
  const [name, setName] = useState(initial ? textOf(initial).name : '')
  const [suffix, setSuffix] = useState(initial ? idFromName(textOf(initial).name) : '')
  // The id follows the name until the author writes one of their own.
  const [ownId, setOwnId] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const id = `x.${suffix}`
  const valid = /^[a-z0-9_]+(\.[a-z0-9_]+)*$/.test(suffix) && name.trim() !== '' && !taken.has(id)
  const create = async () => {
    setBusy(true)
    setError('')
    try {
      if (from) await studioApi.start(id, from, name.trim())
      else await studioApi.save(id, newManifest(id, name.trim()), emptyGraph())
      onCreated(id, !!from)
    } catch (e) {
      setError(errorText(e, 'modules'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog label={td.create} onClose={onClose} dismissable={!busy && !ownId && name === (initial ? textOf(initial).name : '')}>
      <form
        className={styles.newDraft}
        onSubmit={(e) => {
          e.preventDefault()
          if (valid) void create()
        }}
      >
        <h2>
          <FilePlus2 size={18} aria-hidden="true" />
          {td.create}
        </h2>
        <Field label={td.name}>
          <TextInput
            autoFocus
            value={name}
            maxLength={80}
            onChange={(e) => {
              setName(e.target.value)
              if (!ownId) setSuffix(idFromName(e.target.value))
            }}
          />
        </Field>
        <Field label={td.startFrom}>
          <Select
            value={from}
            onChange={(e) => {
              setFrom(e.target.value)
              const ex = starts.find((x) => x.key === e.target.value)
              if (ex && !name.trim()) {
                setName(textOf(ex).name)
                if (!ownId) setSuffix(idFromName(textOf(ex).name))
              }
            }}
          >
            <option value="">{td.blank}</option>
            {starts.map((x) => (
              <option key={x.key} value={x.key}>
                {textOf(x).name}
              </option>
            ))}
          </Select>
        </Field>
        {/* The identifier follows the name: shown only to who wants it, or when it is taken. */}
        <details className={styles.advanced} open={taken.has(id) || undefined}>
          <summary>{td.advanced}</summary>
          <Field label={td.id} hint={td.idHint} error={taken.has(id) ? td.idTaken : undefined}>
            <TextInput
              value={suffix}
              onChange={(e) => {
                setOwnId(e.target.value !== '')
                setSuffix(e.target.value.toLowerCase())
              }}
              maxLength={60}
              spellCheck={false}
              aria-label={td.id}
            />
          </Field>
        </details>
        {error && (
          <p className={styles.problem} role="alert">
            {error}
          </p>
        )}
        <div className={styles.dialogActions}>
          <Button variant="secondary" type="button" onClick={onClose}>
            {td.cancel}
          </Button>
          <Button variant="contrast" type="submit" disabled={!valid} busy={busy}>
            {td.start}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

export function Drafts({ onOpen }: { onOpen: (id: string, fromExample?: boolean) => void }) {
  const ts = t.server.studio
  const td = ts.drafts
  const locale = useLocale()
  const [list, setList] = useState<DraftSummary[] | null>(null)
  const [examples, setExamples] = useState<Example[]>([])
  // The modules installed here and made without code: starting points too.
  const [installed, setInstalled] = useState<Example[]>([])
  const [cards, setCards] = useState<Record<string, Card>>({})
  const [widgets, setWidgets] = useState<WidgetSpec[]>([])
  // The versions installed on this server, by module id.
  const [versions, setVersions] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  // « Nouveau module » open, from nothing (null) or from an example.
  const [creating, setCreating] = useState<{ from: Example | null } | null>(null)
  const reload = () =>
    studioApi
      .drafts()
      .then((r) => setList(r.drafts))
      .catch((e) => setError(errorText(e, 'modules')))
  useEffect(() => {
    studioApi
      .drafts()
      .then((r) => setList(r.drafts))
      .catch((e) => setError(errorText(e, 'modules')))
    studioApi
      .examples()
      .then((r) => {
        setExamples(r.examples)
        setInstalled(r.installed ?? [])
      })
      .catch(() => {})
    studioApi
      .cards()
      .then((r) => {
        setCards(Object.fromEntries(r.cards.map((c) => [c.kind, c])))
        setWidgets(r.widgets ?? [])
      })
      .catch(() => {})
    // i18n-ignore: API path
    api<{ id: string; installed?: { version: string } | null }[]>('/api/v1/admin/modules')
      .then((ms) => setVersions(Object.fromEntries(ms.filter((m) => m.installed).map((m) => [m.id, m.installed!.version]))))
      .catch(() => {})
  }, [])
  const look: Look = { cards, widgets, lang: locale.startsWith('fr') ? 'fr' : 'en' }
  const textOf = (e: Example) => td.exampleTexts[e.key] ?? { name: e.name, what: e.description }
  /** A free id near the one wished: « x.feed_copie », then « x.feed_copie_2 »… */
  const freeId = (wish: string) => {
    const taken = new Set((list ?? []).map((d) => d.id))
    let out = wish
    for (let n = 2; taken.has(out); n++) out = `${wish}_${n}`
    return out
  }
  const duplicate = async (d: DraftSummary) => {
    setError('')
    try {
      await studioApi.duplicate(d.id, freeId(`${d.id}_${td.copySuffix}`), td.copyName(d.name || d.id))
      await reload()
    } catch (e) {
      setError(errorText(e, 'modules'))
    }
  }
  const remove = async (d: DraftSummary) => {
    setError('')
    try {
      await studioApi.remove(d.id)
      setList((l) => (l ?? []).filter((x) => x.id !== d.id))
      toast(td.removed(d.name || d.id))
    } catch (e) {
      setError(errorText(e, 'modules'))
    }
  }
  const first = list !== null && list.length === 0
  const examplesSection = examples.length > 0 && (
    <section aria-labelledby="examples-title">
      <h2 id="examples-title">
        <Sparkles size={18} aria-hidden="true" />
        {td.examples}
      </h2>
      <p className={styles.help}>{td.examplesHelp}</p>
      <ul className={styles.examples}>
        {examples.map((e, i) => (
          <StartCard key={e.key} e={e} look={look} text={textOf(e)} action={td.useExample} onChoose={() => setCreating({ from: e })} i={i} />
        ))}
      </ul>
    </section>
  )
  return (
    <div className={styles.page}>
      <PageHeader
        title={ts.title}
        description={ts.description}
        actions={
          <>
            <Link to="/admin/modules" className={buttonClass('secondary', 'sm')}>
              {ts.backToModules}
            </Link>
            <Button variant="contrast" size="sm" onClick={() => setCreating({ from: null })}>
              <FilePlus2 size={14} aria-hidden="true" />
              {td.create}
            </Button>
          </>
        }
      />
      {error && (
        <p className={styles.problem} role="alert">
          {error}
        </p>
      )}
      {first ? (
        <>
          {/* A first visit: the examples first, they are the easiest way in. */}
          <p className={styles.welcome}>{td.welcome}</p>
          {examplesSection}
        </>
      ) : (
        <>
          <section aria-labelledby="drafts-title">
            <h2 id="drafts-title">{td.title}</h2>
            {list === null ? (
              <div className={styles.grid} role="status" aria-label={ts.loading}>
                <Skeleton shape="card" height={196} count={3} />
              </div>
            ) : (
              <ul className={styles.grid}>
                {list.map((d, i) => (
                  <DraftCard
                    key={d.id}
                    draft={d}
                    look={look}
                    installed={versions[d.id]}
                    onOpen={() => onOpen(d.id)}
                    onDuplicate={() => void duplicate(d)}
                    onRemove={() => void remove(d)}
                    i={i}
                  />
                ))}
              </ul>
            )}
          </section>
          {examplesSection}
        </>
      )}
      {installed.length > 0 && (
        <section aria-labelledby="installed-title">
          <h2 id="installed-title">
            <Package size={18} aria-hidden="true" />
            {td.installed}
          </h2>
          <p className={styles.help}>{td.installedHelp}</p>
          <ul className={styles.examples}>
            {installed.map((e, i) => (
              <StartCard key={e.key} e={e} look={look} text={textOf(e)} action={td.useInstalled} onChoose={() => setCreating({ from: e })} i={i} />
            ))}
          </ul>
        </section>
      )}
      {creating && (
        <NewModule
          starts={[...examples, ...installed]}
          initial={creating.from}
          textOf={textOf}
          taken={new Set((list ?? []).map((d) => d.id))}
          onClose={() => setCreating(null)}
          onCreated={(id, fromExample) => onOpen(id, fromExample)}
        />
      )}
    </div>
  )
}
