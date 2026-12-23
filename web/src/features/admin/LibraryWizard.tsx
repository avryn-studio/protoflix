import { ArrowLeft, ArrowRight, BookOpen, Check, Clapperboard, FolderOpen, FolderPlus, Music, Tv, Video, X } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { Artwork } from '../../components/Artwork'
import { artFor } from '../../lib/library'
import { librariesApi } from '../../lib/serverAdmin'
import { FolderPicker } from './FolderPicker'
import { usePathTest } from './folders'
import styles from './LibraryWizard.module.css'
import { errorText } from '../../api/errors'
import { Dialog } from '../../design/primitives/Dialog'
import { t } from '../../i18n'

/* ---------- A sheet over the page ---------- */

/* ---------- Adding a library, in three steps ---------- */

export type KindId = 'movies' | 'series' | 'music' | 'books' | 'personal'

/** The kinds, with their label and text read at render (t.manage.wizard.kinds). */
const kindLooks: { id: KindId; icon: LucideIcon; hue: string }[] = [
  { id: 'movies', icon: Clapperboard, hue: '#ff5a5f' },
  { id: 'series', icon: Tv, hue: '#7c8cff' },
  { id: 'music', icon: Music, hue: '#d66bc4' },
  { id: 'books', icon: BookOpen, hue: 'var(--hue-books)' },
  { id: 'personal', icon: Video, hue: '#2fca7d' },
]
const kindsNow = () => kindLooks.map((k) => ({ ...k, ...t.manage.wizard.kinds[k.id] }))

const steps = ['kind', 'folder', 'name'] as const

/** kind: already chosen (from the empty libraries page), the wizard opens on the folder. */
export function LibraryWizard({ onDone, onClose, kind }: { onDone: () => void; onClose: () => void; kind?: KindId }) {
  const [step, setStep] = useState(kind ? 1 : 0)
  const [kindId, setKind] = useState<KindId | null>(kind ?? null)
  const [path, setPath] = useState('')
  const [name, setName] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const { test, busy: testing } = usePathTest(path)
  const tw = t.manage.wizard
  const kinds = kindsNow()
  const k = kinds.find((x) => x.id === kindId)
  const shownName = name ?? k?.label ?? ''
  const canNext = step === 0 ? !!k : step === 1 ? !!test?.usable : !!shownName.trim()

  const create = () => {
    if (!k || !test?.usable) return
    setBusy(true)
    setError('')
    librariesApi
      .create({ name: shownName.trim(), kind: k.id, paths: [test.path] })
      .then(onDone)
      .catch((e) => {
        setError(errorText(e, 'libraries'))
        setBusy(false)
      })
  }
  const next = () => (step === 2 ? create() : setStep(step + 1))

  return (
    <Dialog label={tw.newLibrary} onClose={onClose} size="wide">
      <div className={styles.wizard} style={{ '--hue': k?.hue ?? '#8b8b93' } as CSSProperties}>
        <span className={styles.glow} aria-hidden="true" />
        <header className={styles.head}>
          <div>
            <p className={styles.kicker}>{tw.newLibrary}</p>
            <h2 className={styles.title}>{tw.questions[step]}</h2>
          </div>
          <ol className={styles.steps} aria-label={tw.stepsLabel}>
            {steps.map((s, i) => (
              <li key={s} data-state={i < step ? 'done' : i === step ? 'now' : 'todo'} aria-current={i === step ? 'step' : undefined}>
                <button disabled={i > step} onClick={() => setStep(i)}>
                  <span className={styles.dot}>{i < step ? <Check size={12} strokeWidth={3} /> : i + 1}</span>
                  {tw.steps[s]}
                </button>
              </li>
            ))}
          </ol>
          <button className={styles.close} onClick={onClose} aria-label={t.common.close}>
            <X size={18} />
          </button>
        </header>

        <div className={styles.body} key={step}>
          {step === 0 && (
            <div className={styles.kinds} role="radiogroup" aria-label={tw.kindLabel}>
              {kinds.map((x, i) => (
                <button
                  key={x.id}
                  role="radio"
                  aria-checked={kindId === x.id}
                  className={styles.kind}
                  style={{ '--hue': x.hue, '--i': i } as CSSProperties}
                  onClick={() => {
                    setKind(x.id)
                    setStep(1)
                  }}
                >
                  <span className={styles.art} data-type="drawn" aria-hidden="true">
                    {/* A drawn scene per kind: never demo posters on a real server (PRODUCT.md). */}
                    <Artwork spec={artFor(`library-kind-${x.id}`)} className={styles.drawn} />
                    <x.icon className={styles.glyph} strokeWidth={1} />
                    <span className={styles.artShade} />
                  </span>
                  <span className={styles.kindBody}>
                    <span className={styles.kindIcon}>
                      <x.icon size={18} strokeWidth={1.8} />
                    </span>
                    <span>
                      <b>{x.label}</b>
                      <small>{x.text}</small>
                    </span>
                    {kindId === x.id && <Check size={18} className={styles.kindCheck} />}
                  </span>
                </button>
              ))}
            </div>
          )}

          {step === 1 && (
            <div className={styles.pickWrap}>
              <FolderPicker path={path} onPath={setPath} test={test} testing={testing} />
            </div>
          )}

          {step === 2 && k && test && (
            <form
              className={styles.naming}
              onSubmit={(e) => {
                e.preventDefault()
                if (canNext && !busy) create()
              }}
            >
              <label className={styles.nameField}>
                <span>{tw.nameLabel}</span>
                <input value={shownName} onChange={(e) => setName(e.target.value)} maxLength={80} autoFocus placeholder={k.label} />
              </label>
              <div className={styles.summary}>
                <span className={styles.summaryIcon}>
                  <k.icon size={22} strokeWidth={1.7} />
                </span>
                <span className={styles.summaryText}>
                  <b>{shownName.trim() || k.label}</b>
                  <small>
                    {k.label} · <code>{test.path}</code>
                  </small>
                </span>
              </div>
              <p className={styles.note}>{tw.note}</p>
              {error && (
                <p className={styles.error} role="alert">
                  {error}
                </p>
              )}
            </form>
          )}
        </div>

        <footer className={styles.foot}>
          {step > 0 ? (
            <button className={styles.back} onClick={() => setStep(step - 1)}>
              <ArrowLeft size={16} aria-hidden="true" /> {t.common.back}
            </button>
          ) : (
            <span />
          )}
          {step > 0 && (
            <button className={styles.next} disabled={!canNext || busy} onClick={next}>
              {step === 1 ? (
                <>
                  <FolderOpen size={16} aria-hidden="true" /> {tw.chooseFolder}
                </>
              ) : (
                <>
                  <FolderPlus size={16} aria-hidden="true" /> {busy ? tw.creating : tw.create}
                </>
              )}
              {step === 1 && <ArrowRight size={16} aria-hidden="true" />}
            </button>
          )}
        </footer>
      </div>
    </Dialog>
  )
}

/* ---------- Adding a folder to an existing library ---------- */

export function AddFolder({ onPick, onClose }: { onPick: (path: string) => Promise<unknown>; onClose: () => void }) {
  const [path, setPath] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { test, busy: testing } = usePathTest(path)
  const tw = t.manage.wizard
  return (
    <Dialog label={tw.addFolder} onClose={onClose} size="wide">
      <div className={styles.wizard}>
        <header className={styles.head}>
          <div>
            <p className={styles.kicker}>{tw.addFolder}</p>
            <h2 className={styles.title}>{tw.otherFiles}</h2>
          </div>
          <button className={styles.close} onClick={onClose} aria-label={t.common.close}>
            <X size={18} />
          </button>
        </header>
        <div className={styles.body}>
          <div className={styles.pickWrap}>
            <FolderPicker path={path} onPath={setPath} test={test} testing={testing} />
          </div>
          {error && (
            <p className={styles.error} role="alert">
              {error}
            </p>
          )}
        </div>
        <footer className={styles.foot}>
          <button className={styles.back} onClick={onClose}>
            {t.common.cancel}
          </button>
          <button
            className={styles.next}
            disabled={!test?.usable || busy}
            onClick={() => {
              setBusy(true)
              setError('')
              onPick(test!.path).then(onClose, (e) => {
                setError(errorText(e, 'libraries'))
                setBusy(false)
              })
            }}
          >
            <FolderOpen size={16} aria-hidden="true" /> {busy ? tw.adding : tw.addThis}
          </button>
        </footer>
      </div>
    </Dialog>
  )
}
