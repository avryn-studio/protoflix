import { ArrowRight, Check, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { librariesResource } from '../../api/resources/admin'
import { useResourceIf } from '../../api/store'
import { t } from '../../i18n'
import { useServerSession } from '../../lib/serverSession'
import { firstSteps, keepSteps, keptSteps, setupFactsResource, stepsLeft } from './setupSteps'
import type { Step, StepId } from './setupSteps'
import { metadataSourcesResource } from './serverFeatures'
import styles from './FirstSteps.module.css'

/** Where the overview shows the list: the home's strip leads there. */
const ANCHOR = 'premiers-pas' // i18n-ignore: anchor

/**
 * The administrator's first steps, as the server reports them; null while they are
 * read, for anyone else, once all is done or set aside, or once hidden here (the list
 * on the overview, or only the home's line).
 */
function useFirstSteps(where: 'list' | 'strip') {
  const session = useServerSession()
  const me = session.state === 'signed_in' ? session.me : null
  const admin = me?.role === 'admin'
  const [kept, setKept] = useState(() => (me ? keptSteps(me.id) : {}))
  const off = !!kept.hidden || (where === 'strip' && !!kept.quiet)
  const libs = useResourceIf(admin && !off, librariesResource)
  const sources = useResourceIf(admin && !off, metadataSourcesResource)
  const facts = useResourceIf(admin && !off, setupFactsResource)
  if (!me || !admin || off || !libs.data || !facts.data) return null
  // The metadata sources may be unreadable (an older server): that step then waits, said as not done.
  const tmdb = sources.data?.find((s) => s.id === 'tmdb')?.state ?? null // i18n-ignore: source id
  const steps = firstSteps({ libraries: libs.data.filter((l) => l.kind !== 'private').length, tmdb, ...facts.data }, kept.skipped)
  const left = stepsLeft(steps)
  if (left === 0) return null
  const keep = (change: Parameters<typeof keepSteps>[1]) => {
    keepSteps(me.id, change)
    setKept(keptSteps(me.id))
  }
  return {
    steps,
    left,
    hide: () => keep(where === 'list' ? { hidden: true } : { quiet: true }),
    skip: (id: StepId) => keep({ skipped: [...(kept.skipped ?? []), id] }),
    resume: (id: StepId) => keep({ skipped: (kept.skipped ?? []).filter((s) => s !== id) }),
  }
}

/** The list, on the administration's overview. */
export function FirstSteps() {
  const f = useFirstSteps('list')
  const box = useRef<HTMLElement>(null)
  const shown = !!f
  // Reached from the home's line (#premiers-pas): brought into view once read.
  useEffect(() => {
    if (shown && window.location.hash === `#${ANCHOR}`) box.current?.scrollIntoView({ block: 'start' })
  }, [shown])
  if (!f) return null
  const tf = t.server.firstSteps
  const done = f.steps.length - f.left
  return (
    <section id={ANCHOR} ref={box} className={styles.card} aria-labelledby="first-steps">
      <header className={styles.head}>
        <div>
          <h2 id="first-steps" className={styles.title}>
            {tf.title}
            <span className={styles.count}>{tf.progress(done, f.steps.length)}</span>
          </h2>
          <p className={styles.lead}>{tf.lead}</p>
        </div>
        <button className={styles.close} onClick={f.hide} aria-label={tf.hideList} title={tf.hideList}>
          <X size={16} aria-hidden="true" />
        </button>
      </header>
      <div className={styles.meter} role="progressbar" aria-valuemin={0} aria-valuemax={f.steps.length} aria-valuenow={done} aria-label={tf.title}>
        <span style={{ transform: `scaleX(${done / f.steps.length})` }} />
      </div>
      <ol className={styles.steps}>
        {f.steps.map((s, i) => (
          <StepRow key={s.id} step={s} order={i} onSkip={() => f.skip(s.id)} onResume={() => f.resume(s.id)} />
        ))}
      </ol>
    </section>
  )
}

function StepRow({ step: s, order, onSkip, onResume }: { step: Step; order: number; onSkip: () => void; onResume: () => void }) {
  const tf = t.server.firstSteps
  const ts = tf.steps[s.id]
  const open = !s.done && !s.skipped
  return (
    <li className={styles.step} data-state={s.done ? 'done' : s.skipped ? 'skipped' : 'open'} style={{ '--i': order } as CSSProperties}>
      <span className={styles.mark} aria-hidden="true">
        {s.done ? <Check size={14} strokeWidth={3} /> : order + 1}
      </span>
      <div className={styles.text}>
        <p className={styles.stepTitle}>
          {ts.title}
          {s.optional && open && <span className={styles.optional}>{tf.optional}</span>}
        </p>
        {open && <p className={styles.stepText}>{ts.text}</p>}
      </div>
      {s.skipped && (
        <div className={styles.actions}>
          <button className={styles.secondary} onClick={onResume}>
            {tf.resume}
          </button>
        </div>
      )}
      {open && 'action' in ts && (
        <div className={styles.actions}>
          <Link to={s.to} viewTransition className={styles.action}>
            {ts.action}
            <ArrowRight size={14} aria-hidden="true" />
          </Link>
          {s.alt && 'alt' in ts && (
            <Link to={s.alt} viewTransition className={styles.secondary}>
              {ts.alt}
            </Link>
          )}
          {s.optional && (
            <button className={styles.secondary} onClick={onSkip}>
              {tf.skip}
            </button>
          )}
        </div>
      )}
    </li>
  )
}

/** On the home, for the administrator: one line that leads to the list. */
export function FirstStepsStrip() {
  const f = useFirstSteps('strip')
  if (!f) return null
  const tf = t.server.firstSteps
  return (
    <aside className={styles.strip} aria-label={tf.title}>
      <span className={styles.stripMeter} aria-hidden="true">
        <span style={{ transform: `scaleX(${(f.steps.length - f.left) / f.steps.length})` }} />
      </span>
      <span className={styles.stripText}>{tf.strip(f.left)}</span>
      <Link to={`/admin#${ANCHOR}`} viewTransition className={styles.stripAction}>
        {tf.stripAction}
        <ArrowRight size={14} aria-hidden="true" />
      </Link>
      <button className={styles.close} onClick={f.hide} aria-label={tf.hide} title={tf.hide}>
        <X size={15} aria-hidden="true" />
      </button>
    </aside>
  )
}
