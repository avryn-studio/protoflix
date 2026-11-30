import { Database, Globe, SlidersHorizontal, Zap } from 'lucide-react'
import { t } from '../../../i18n'
import type { Check, Manifest } from './api'
import { familyIcon, familyOf, hueOf } from './families'
import { label } from './model'
import type { Card, Scope } from './model'
import styles from './Inspector.module.css'

/*
 * The « Carte » tab when no card is chosen: the module at a glance, for someone
 * who opens a draft and wonders where to look. Where it starts (each start leads
 * to its card), what it reaches, what it keeps, what it asks the administrator.
 */

type Props = {
  scope: Scope
  cards: Record<string, Card>
  manifest: Manifest
  check: Check | null
  problems: number
  locale: string
  onGo: (id: string) => void
}

export function ModuleSummary({ scope, cards, manifest, check, problems, locale, onGo }: Props) {
  const ts = t.server.studio
  const tp = ts.panel
  const lang = locale.startsWith('fr') ? 'fr' : 'en'
  const starts = scope.nodes.filter((n) => cards[n.card]?.event)
  const caps = manifest.capabilities as { network_hosts?: { host: string }[]; network_configured?: { setting: string } } | undefined
  const settings = manifest.settings ?? []
  const configured = caps?.network_configured?.setting
  const hosts = [
    ...(caps?.network_hosts ?? []).map((h) => h.host),
    ...(configured ? [tp.configured(settings.find((s) => s.key === configured)?.label || configured)] : []),
  ]
  return (
    <section className={styles.summary} aria-label={tp.summary}>
      <header>
        <h2 className={styles.title}>{manifest.name || manifest.id}</h2>
        <p className={styles.meta}>
          {/* The whole module's count, as the header says it: every graph, not only this one. */}
          <span className={styles.chip}>{tp.cards(check?.analysis?.nodes ?? scope.nodes.length)}</span>
          {problems > 0 && <span className={styles.bad}>{tp.problems(problems)}</span>}
        </p>
      </header>
      <p className={styles.lead}>{tp.summaryHelp}</p>

      <div className={styles.block}>
        <h3>
          <Zap size={14} aria-hidden="true" />
          {tp.starts}
        </h3>
        {starts.length ? (
          <>
            {/* By screen: where it shows, and what makes it start. */}
            <ul className={styles.screensList}>
              {(manifest.surfaces ?? []).map((sf) => {
                const mine = starts.filter((n) => n.config?.surface === sf.name)
                return (
                  <li key={sf.name} className={styles.screenLine}>
                    <span className={styles.screenName}>
                      <strong>{sf.label?.[lang] || sf.name}</strong>
                      <span className={styles.place}>{ts.module.placements[sf.placement as keyof typeof ts.module.placements] ?? sf.placement}</span>
                    </span>
                    <span className={styles.screenStarts}>
                      {mine.length ? (
                        mine.map((n) => (
                          <button key={n.id} type="button" className={styles.startChip} onClick={() => onGo(n.id)}>
                            {n.config?.action ? tp.onAction(String(n.config.action)) : tp.onShow}
                          </button>
                        ))
                      ) : (
                        <span className={styles.place}>{tp.noLogic}</span>
                      )}
                    </span>
                  </li>
                )
              })}
            </ul>
            {/* What starts on its own: the check, a timer, a change of settings. */}
            {starts.some((n) => !n.config?.surface) && (
              <ul className={styles.starts}>
                {starts
                  .filter((n) => !n.config?.surface)
                  .map((n) => {
                    const card = cards[n.card]
                    const Icon = familyIcon[familyOf(card)]
                    return (
                      <li key={n.id}>
                        {/* i18n-ignore: CSS values */}
                        <button type="button" className={styles.start} style={{ ['--hue' as string]: hueOf(familyOf(card)) }} onClick={() => onGo(n.id)}>
                          <span className={styles.startIcon} aria-hidden="true">
                            <Icon size={14} />
                          </span>
                          <span>
                            <strong>{label(card?.label, locale)}</strong>
                          </span>
                        </button>
                      </li>
                    )
                  })}
              </ul>
            )}
          </>
        ) : (
          <p className={styles.none}>{tp.noStart}</p>
        )}
      </div>

      <div className={styles.block}>
        <h3>
          <Globe size={14} aria-hidden="true" />
          {tp.reaches}
        </h3>
        <p className={styles.none}>{hosts.length ? hosts.join(' · ') : tp.reachesNone}</p>
      </div>
      <div className={styles.block}>
        <h3>
          <Database size={14} aria-hidden="true" />
          {tp.keeps}
        </h3>
        <p className={styles.none}>{check?.analysis?.storage ? tp.keepsYes : tp.keepsNo}</p>
      </div>
      <div className={styles.block}>
        <h3>
          <SlidersHorizontal size={14} aria-hidden="true" />
          {tp.asks}
        </h3>
        <p className={styles.none}>{settings.length ? settings.map((s) => s.label || s.key).join(' · ') : tp.asksNone}</p>
      </div>
    </section>
  )
}
