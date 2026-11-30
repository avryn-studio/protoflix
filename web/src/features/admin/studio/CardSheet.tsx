import { Lightbulb, TriangleAlert } from 'lucide-react'
import { t } from '../../../i18n'
import { familyIcon, familyOf, hueOf } from './families'
import type { CardDoc } from './families'
import { label } from './model'
import type { Card, NodeInfo } from './model'
import { roleOf, rows } from './layout'
import { pinLabel, typeKind, typeLabel } from './pins'
import styles from './CardSheet.module.css'

/*
 * Everything about a card, for someone who has never seen one: what it does,
 * when to use it, how, what it takes and gives (each pin with its type, in its
 * colour), an example and the pitfall. Shown when the pointer stays on a card,
 * in the palette or on the canvas.
 */

type Props = {
  card: Card
  /** Its pins as the server gave them (they may follow its settings); the static ones otherwise. */
  info?: NodeInfo
  doc?: CardDoc
  locale: string
}

export function CardSheet({ card, info, doc, locale }: Props) {
  const ts = t.server.studio
  const tw = ts.workbench
  const family = familyOf(card)
  const Icon = familyIcon[family]
  const pins: NodeInfo = info ?? { inputs: card.inputs ?? [], outputs: card.outputs ?? [], exec_outputs: card.exec_outputs ?? [], exec: !card.pure && !card.event }
  const role = roleOf(card, pins)
  const { ins, outs } = rows(pins)
  const help = label(card.help, locale)
  const pinRow = ({ name, type, exec, optional }: { name: string; type: string; exec?: boolean; optional?: boolean }) => {
    const kind = exec ? 'exec' : typeKind(type).kind
    const list = !exec && typeKind(type).list
    const about = doc?.pins?.[name]
    return (
      <li key={name} className={styles.pin}>
        <span className={styles.dot} data-type={kind} data-list={list || undefined} aria-hidden="true" />
        <span className={styles.pinText}>
          <span className={styles.pinName}>
            {exec ? (name === 'exec' || name === 'then' ? tw.sheet.runs : pinLabel(name, true, undefined, card.kind)) : pinLabel(name, false, type)}
            {!exec && <span className={styles.type} data-type={kind}>{typeLabel(type)}</span>}
            {optional && <span className={styles.optional}>{tw.sheet.optional}</span>}
          </span>
          {about && <span className={styles.about}>{about}</span>}
        </span>
      </li>
    )
  }
  return (
    /* i18n-ignore: CSS values */
    <article className={styles.sheet} style={{ ['--hue' as string]: hueOf(family) }}>
      <header className={styles.head}>
        <span className={styles.icon} aria-hidden="true">
          <Icon size={18} />
        </span>
        <div className={styles.titles}>
          <h3 className={styles.title}>{label(card.label, locale)}</h3>
          <p className={styles.meta}>
            <span className={styles.chip}>{ts.families[family as keyof typeof ts.families] ?? family}</span>
            <span className={styles.chip} data-role={role}>
              {tw.roles[role]}
            </span>
          </p>
        </div>
      </header>
      <div className={styles.body}>
        <p className={styles.lead}>{doc?.what ?? help}</p>
        <p className={styles.role}>{tw.roleHelp[role]}</p>
        {doc?.when && (
          <section>
            <h4>{tw.sheet.when}</h4>
            <p>{doc.when}</p>
          </section>
        )}
        {!!doc?.how.length && (
          <section>
            <h4>{tw.sheet.how}</h4>
            <ol className={styles.steps}>
              {doc.how.map((h, i) => (
                <li key={i}>{h}</li>
              ))}
            </ol>
          </section>
        )}
        {(ins.length > 0 || outs.length > 0) && (
          <div className={styles.columns}>
            {ins.length > 0 && (
              <section>
                <h4>{tw.sheet.inputs}</h4>
                <ul className={styles.pins}>
                  {ins.map(pinRow)}
                </ul>
              </section>
            )}
            {outs.length > 0 && (
              <section>
                <h4>{tw.sheet.outputs}</h4>
                <ul className={styles.pins}>
                  {outs.map(pinRow)}
                </ul>
              </section>
            )}
          </div>
        )}
        {doc?.example && (
          <section className={styles.example}>
            <h4>
              <Lightbulb size={13} aria-hidden="true" />
              {tw.sheet.example}
            </h4>
            <p>{doc.example}</p>
          </section>
        )}
        {(doc?.tip || (doc && help && doc.what !== help)) && (
          <section className={styles.tip}>
            <h4>
              <TriangleAlert size={13} aria-hidden="true" />
              {tw.sheet.tip}
            </h4>
            {doc?.tip && <p>{doc.tip}</p>}
            {help && doc?.what !== help && <p>{help}</p>}
          </section>
        )}
      </div>
    </article>
  )
}
