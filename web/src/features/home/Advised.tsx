import { X } from 'lucide-react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { adviceResource } from '../../api/resources/me'
import type { ApiAdvice } from '../../api/resources/me'
import { at, mutate, useResource } from '../../api/store'
import { Photo } from '../../components/Photo'
import { Shelf } from '../../components/Shelf'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { api } from '../../lib/api'
import { toSummary } from '../../lib/library'
import { titlePath } from '../../lib/routes'
import styles from './Advised.module.css'

const target = at(adviceResource)

function dismiss(a: ApiAdvice) {
  mutate(() => api<void>(`/api/v1/me/advice/${encodeURIComponent(a.id)}`, { method: 'DELETE' }), {
    optimistic: [{ target, update: (l) => (l as ApiAdvice[]).filter((x) => x.id !== a.id) }],
  }).then(
    () => toast(t.catalog.home.advised.dismissed(a.item.title)),
    (e) => toast(errorText(e, 'general')),
  )
}

/** « Conseillé par un proche »: what other accounts of the server sent this one, with who and their note. */
export function Advised() {
  const list = useResource(adviceResource).data ?? []
  if (list.length === 0) return null
  const tx = t.catalog.home.advised
  return (
    <Shelf title={tx.title} columns={4} minItemWidth={260}>
      {list.map((a) => {
        const s = toSummary(a.item)
        const name = a.from.display_name
        return (
          <article key={a.id} className={styles.card}>
            <div className={styles.picture}>
              <Link to={titlePath(s.id)} viewTransition className={styles.frame} aria-label={tx.open(s.title, name)}>
                {/* i18n-ignore: CSS */}
                <Photo name={s.backdrop} kind="backdrop" sizes="(min-width: 1100px) 24vw, 70vw" fallback={s.artwork} tint={s.tint} focusX={s.focusX} className={styles.art} />
                <span className={styles.shade} aria-hidden="true" />
                <span className={styles.title}>{s.title}</span>
              </Link>
              {/* i18n-ignore: prop value */}
              <IconButton variant="floating" size="sm" tooltip="none" label={tx.dismiss(s.title)} className={styles.dismiss} onClick={() => dismiss(a)}>
                <X size={16} aria-hidden="true" />
              </IconButton>
            </div>
            <p className={styles.from}>
              <span className={styles.avatar} style={{ '--hue': a.from.color } as CSSProperties} aria-hidden="true">
                {[...name][0]}
              </span>
              <span className={styles.name}>{tx.from(name)}</span>
            </p>
            {a.note && <p className={styles.note}>{a.note}</p>}
          </article>
        )
      })}
    </Shelf>
  )
}
