import { AlertTriangle, ArrowRight, Power, ShieldAlert, Sparkles, Trash2, X } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { IconButton } from '../../design/primitives/IconButton'
import { Switch } from '../../design/primitives/Switch'
import type { Catalog, Module } from '../../lib/catalog'
import { oneClick, updateFor } from '../../lib/moduleStore'
import type { ModuleStore } from '../../lib/moduleStore'
import { noticeText } from '../../lib/moduleText'
import { t } from '../../i18n'
import { toast } from '../../design/primitives/toast'
import { Capabilities, Field } from './ModuleParts'
import parts from './ModuleParts.module.css'
import { ModuleSetup } from './ModuleSetup'
import { SurfaceSettings } from '../surfaces/SurfaceSettings'
import { ModuleSettingsSurfaces } from '../surfaces/Placements'
import styles from './ModuleDetail.module.css'
import { elsewhereOf, genericSettings, isEngine, lookOf, nextOf, setupOf, stateLabel } from './modulesMeta'
import { useToggle } from './moduleToggle'
import type { Open } from './moduleToggle'

/**
 * Everything about one module, in the panel its tile opens: what it is, its
 * switch, what it still needs, its settings, what it does once on, where it
 * comes from, and its data. Its head is its tile's band, lit while it is on.
 */
export function ModuleDetail({ m, all, catalog, store, flow, onBack, onRemoved }: { m: Module; all: Module[]; catalog: Catalog; store: ModuleStore; flow: Open; onBack: () => void; onRemoved: (id: string) => void }) {
  const heading = useRef<HTMLHeadingElement>(null)
  const sw = useToggle(m, catalog, flow)
  const [purge, setPurge] = useState(false)
  const [understood, setUnderstood] = useState(false)
  const { hue, icon: Glyph } = lookOf(m)
  const name = (id: string) => all.find((x) => x.id === id)?.name ?? id
  const setup = setupOf(m.id)
  const fields = genericSettings(m)
  const next = nextOf(m.id)
  const elsewhere = elsewhereOf(m)
  const tm = t.server.modules
  const inst = m.installation
  const update = inst ? updateFor(store.overview, m.id) : undefined
  const navigate = useNavigate()
  const fault = m.state_detail && m.state !== 'disabled' && m.state !== 'enabled'
  const eraseWhy = useId()
  // Where it comes from is in the head; here, what it goes with and the way back to its previous version.
  const about = m.requires.length > 0 || (m.required_by ?? []).length > 0 || !!inst?.previous_version || !!store.error
  // One block for what it needs: switching on with its set-up, or finishing what is missing.
  // A module with its own screen shows that screen once on, and needs no button.
  const todo: { tone: 'warning' | 'neutral'; title: string; text: string; action: string; run: () => void } | null =
    setup && !sw.on
      ? { tone: 'neutral', title: setup.title, text: setup.lead, action: setup.enable, run: () => flow(m.id, 'enable') }
      : (m.state === 'needs_setup' || (m.state === 'error' && setup)) && !(setup && sw.on)
        ? { tone: 'warning', title: setup?.title ?? tm.finishSetup, text: m.state_detail ?? tm.missingSetting, action: elsewhere?.label ?? setup?.step ?? tm.finishSetup, run: () => (elsewhere ? navigate(elsewhere.to, { viewTransition: true }) : flow(m.id, setup ? 'setup' : 'settings')) }
        : null

  return (
    <article className={styles.detail} style={{ '--hue': hue } as CSSProperties} data-lit={sw.on || undefined} aria-labelledby="module-name" key={m.id}>
      <span className={styles.scene} aria-hidden="true">
        <Glyph className={styles.glyph} strokeWidth={1.1} />
      </span>
      <IconButton label={t.common.close} variant="floating" size="sm" tooltip="none" /* i18n-ignore: a prop value */ className={styles.close} onClick={onBack}>
        <X size={18} />
      </IconButton>

      <header className={styles.detailHead}>
        <span className={styles.bigMark} aria-hidden="true">
          <Glyph size={30} strokeWidth={1.8} />
        </span>
        <div className={styles.detailTitle}>
          <h2 id="module-name" ref={heading} tabIndex={-1}>
            {m.name}
          </h2>
          <p className={styles.origin}>
            {inst ? tm.store.versionFrom(inst.version, inst.source_name) : tm.builtIn}
            {m.support === 'experimental' && <span className={parts.badge}>{tm.experimental}</span>}
            {inst && !inst.official && <span className={parts.badge} data-tone="danger">{tm.thirdParty}</span>}
          </p>
        </div>
        <div className={styles.detailSwitch}>
          {!isEngine(m) && <Switch label={sw.on ? tm.disableName(m.name) : tm.enableName(m.name)} checked={sw.on} disabled={sw.busy || m.state === 'unavailable'} onChange={sw.toggle} />}
          <span className={parts.state} data-state={isEngine(m) && m.state === 'disabled' ? 'enabled' : m.state}>
            <span className={parts.stateDot} aria-hidden="true" />
            {isEngine(m) && m.state === 'disabled' ? tm.engineServes : stateLabel(m.state)}
          </span>
        </div>
      </header>

      <div className={styles.body}>
        <div className={styles.main}>
          <p className={styles.detailDesc}>{m.description}</p>

          {/* What it needs, said once: the server's words and the button that does it. */}
          {todo ? (
            <div className={styles.todo} data-tone={todo.tone}>
              {todo.tone === 'warning' ? <AlertTriangle size={18} aria-hidden="true" /> : <Power size={18} aria-hidden="true" />}
              <span>
                <b>{todo.title}</b>
                <small>{todo.text}</small>
              </span>
              <Button variant="contrast" size="sm" onClick={todo.run}>
                {todo.action}
              </Button>
            </div>
          ) : (
            fault && (
              <p className={parts.callout} data-state={m.state}>
                <AlertTriangle size={16} aria-hidden="true" />
                <span>{m.state_detail}</span>
              </p>
            )
          )}
          {/* A newer version, said here: in one click when it asks for nothing more, else the catalogue shows what changes. */}
          {update && inst && (
            <div className={styles.todo} data-tone="info">
              <Sparkles size={18} aria-hidden="true" />
              <span>
                <b>{tm.store.updateTitle(update.version, inst.version)}</b>
                <small>{oneClick(update) ? tm.store.updateOne : tm.store.updateWider}</small>
              </span>
              {oneClick(update) ? (
                <Button variant="contrast" size="sm" busy={store.busy} disabled={store.busy} onClick={() => void store.install(update, false).then((ok) => ok && toast(tm.done.updated(m.name)))}>
                  {tm.store.update}
                </Button>
              ) : (
                <Button variant="secondary" size="sm" onClick={() => navigate(`?vue=catalogue&module=${encodeURIComponent(`${update.source}/${update.id}`)}`)}>
                  {tm.store.seeChanges}
                </Button>
              )}
            </div>
          )}
          {m.notices?.map((n) => (
            <p key={n.code} className={parts.callout} data-state="error">
              <ShieldAlert size={16} aria-hidden="true" />
              <span>{noticeText(n)}</span>
            </p>
          ))}

          {setup && sw.on && (
            <section className={styles.section}>
              <h3>{setup.section}</h3>
              <ModuleSetup m={m} source={catalog.source} onSet={(s) => catalog.update(m.id, s)} onReady={catalog.reload} />
            </section>
          )}

          {fields.length > 0 && (
            <section className={styles.section}>
              <h3>{t.common.settings}</h3>
              <div className={parts.fields}>
                {fields.map((s) => (
                  <Field key={s.key} s={s} onSave={(v) => catalog.update(m.id, { [s.key]: v })} />
                ))}
              </div>
            </section>
          )}

          {next?.to && sw.on && m.state === 'enabled' && (
            <section className={styles.section}>
              <h3>{tm.then}</h3>
              <p className={styles.sectionText}>{next.text}</p>
              <Link to={next.to} className={styles.nextLink}>
                {next.label} <ArrowRight size={15} aria-hidden="true" />
              </Link>
            </section>
          )}

          <section className={styles.section}>
            <h3>{tm.whatItDoes}</h3>
            <Capabilities m={m} />
          </section>

          {m.state === 'enabled' && <ModuleSettingsSurfaces module={m.id} />}

          <div className={styles.section}>
            <SurfaceSettings module={m.id} />
          </div>
        </div>

        {/* Beside the main column on a wide screen, under it otherwise: where it comes from, what it goes with, its data. */}
        <aside className={styles.aside} aria-label={tm.about}>
          {about && (
          <section className={styles.section}>
            <h3>{tm.about}</h3>
            <dl className={styles.aboutList}>
              {m.requires.length > 0 && (
                <div>
                  <dt>{tm.needs}</dt>
                  <dd>{m.requires.map(name).join(', ')}</dd>
                </div>
              )}
              {(m.required_by ?? []).length > 0 && (
                <div>
                  <dt>{tm.neededBy}</dt>
                  <dd>{(m.required_by ?? []).map(name).join(', ')}</dd>
                </div>
              )}
            </dl>
            {inst?.previous_version && (
              <div className={styles.rollback}>
                <Button
                  variant="secondary"
                  size="sm"
                  busy={store.busy}
                  onClick={() => {
                    const back = inst.previous_version!
                    void store.rollback(m.id).then((ok) => ok && toast(tm.done.rolledBack(m.name, back)))
                  }}
                >
                  {tm.store.rollback(inst.previous_version)}
                </Button>
                <span className={parts.muted}>{tm.store.rollbackHint}</span>
              </div>
            )}
            {store.error && (
              <p className={parts.error} role="alert">
                {store.error}
              </p>
            )}
          </section>
          )}

          {/* An installed module leaves whole (program, settings, data); a built-in one only forgets its data. */}
          <section className={styles.section}>
            <h3>{inst ? tm.uninstall.title : tm.dangerTitle}</h3>
            {purge ? (
              <div className={styles.purge} role="group" aria-label={inst ? tm.uninstall.group(m.name) : tm.eraseGroup(m.name)}>
                {inst ? (
                  <p>{tm.uninstall.text(m.name)}</p>
                ) : (
                  <p>
                    {tm.eraseBefore}
                    <b>{m.name}</b>
                    {tm.eraseAfter}
                  </p>
                )}
                <label className={parts.check}>
                  <input type="checkbox" checked={understood} onChange={(e) => setUnderstood(e.target.checked)} />
                  {tm.understood}
                </label>
                <div className={styles.purgeActions}>
                  <Button
                    variant="danger"
                    size="sm"
                    disabled={!understood}
                    onClick={() =>
                      catalog.purge(m.id).then(
                        () => {
                          setPurge(false)
                          setUnderstood(false)
                          toast(inst ? tm.done.uninstalled(m.name) : tm.done.erased(m.name))
                          // Uninstalled, it leaves the list: the list says where to go. Erased, it stays: back to its name.
                          if (inst) onRemoved(m.id)
                          else window.requestAnimationFrame(() => heading.current?.focus())
                        },
                        () => {},
                      )
                    }
                  >
                    {inst ? tm.uninstall.confirm : tm.eraseForGood}
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => setPurge(false)}>
                    {t.common.cancel}
                  </Button>
                </div>
              </div>
            ) : (
              <div className={styles.dangerRow}>
                <span className={styles.sectionText} id={eraseWhy}>
                  {sw.on ? (inst ? tm.uninstall.offFirst : tm.switchOffFirst) : inst ? tm.uninstall.hint : tm.offKept}
                </span>
                <Button variant="ghost" size="sm" icon={<Trash2 size={14} />} disabled={sw.on} aria-describedby={eraseWhy} onClick={() => setPurge(true)} className={styles.eraseBtn}>
                  {inst ? tm.uninstall.action : tm.erase}
                </Button>
              </div>
            )}
          </section>
        </aside>
      </div>
    </article>
  )
}
