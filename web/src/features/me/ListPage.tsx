import { Bookmark, Play, X } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Skeleton } from '../../design/primitives/Skeleton'
import { buttonClass } from '../../design/primitives/buttonClass'
import { getTitle } from '../../data/titles'
import { playerPath, titlePath } from '../../lib/routes'
import type { TitleDetail } from '../../data/titles'
import { myList, useMyList } from '../../lib/account'
import { toTitleDetail, useOnServer } from '../../lib/library'
import type { ApiItem } from '../../lib/library'
import { mediaSrc } from '../../lib/media'
import { pointerVars } from '../../lib/motion'
import { compareText, formatRelative, t } from '../../i18n'
import { Segmented } from '../admin/ui'
import styles from './Me.module.css'
import { Art, PageHead } from './parts'
import { Wishes } from './Wishes'

const pointer = pointerVars<HTMLElement>()
type Kind = 'all' | 'movie' | 'series'
type Sort = 'recent' | 'title'

/** Whole days since the title was added. */

function Card({ t: title, addedAt, order, leaving, onRemove }: { t: TitleDetail; addedAt?: number; order: number; leaving: boolean; onRemove: () => void }) {
  const navigate = useNavigate()
  const tl = t.account.list
  return (
    <li className={styles.card} data-leaving={leaving || undefined} style={{ '--i': order, '--tint': title.tint } as CSSProperties}>
      <Link to={titlePath(title.id)} viewTransition className={styles.cardFrame} aria-label={title.year > 0 ? `${title.title}, ${title.year}` : title.title} {...pointer}>
        <span className={styles.cardMedia}>
          {/* i18n-ignore: CSS sizes */}
          <Art t={title} sizes="(min-width: 1600px) 460px, 32vw" className={styles.fill} />
        </span>
        <span className={styles.cardShade} />
        <span className={styles.cardLight} />
        <span className={styles.cardKind}>{title.kind === 'series' ? tl.kindSeries : tl.kindFilm}</span>
        <span className={styles.cardBody}>
          {title.logo ? (
            <img {...mediaSrc(title.logo, 'logo')} sizes="220px" alt="" className={styles.cardLogo} decoding="async" />
          ) : (
            <span className={styles.cardTitle}>{title.title}</span>
          )}
          <span className={styles.cardMeta}>
            {[title.year || '', title.genres[0], title.extent].filter(Boolean).join(' · ')}
          </span>
        </span>
      </Link>
      <div className={styles.cardActions}>
        <IconButton size="md" variant="tone" tooltip="top" /* i18n-ignore: tooltip position */ label={title.resume ? tl.resume : tl.play} onClick={() => navigate(playerPath(title.id))}>
          <Play size={15} fill="currentColor" strokeWidth={0} aria-hidden="true" style={{ marginLeft: 2 }} />
        </IconButton>
        <IconButton size="md" tooltip="top" /* i18n-ignore: tooltip position */ label={tl.remove} onClick={onRemove}>
          <X size={17} aria-hidden="true" />
        </IconButton>
      </div>
      {addedAt !== undefined && <span className={styles.added}>{tl.added(formatRelative(addedAt))}</span>}
    </li>
  )
}

/** One title of the list, whichever home it comes from. */
type Row = { id: string; t: TitleDetail; order: number; addedAt?: number; item?: ApiItem }

export function ListPage() {
  const list = useMyList()
  const [kind, setKind] = useState<Kind>('all')
  const [sort, setSort] = useState<Sort>('recent')
  const [leaving, setLeaving] = useState<string | null>(null)

  // On a server, the account's list (the same in every browser); in the demo, this browser's.
  const onServer = useOnServer()
  const rows: Row[] = onServer
    ? list.items.filter((it) => it.title).map((it, order) => ({ id: it.id, t: toTitleDetail(it), order, item: it }))
    : list.entries
        .flatMap((e, order): Row[] => {
          const title = getTitle(e.id)
          return title ? [{ id: e.id, t: title, order, addedAt: e.addedAt }] : []
        })
  const count = (k: Kind) => rows.filter((r) => k === 'all' || r.t.kind === k).length
  const shown = rows
    .filter((r) => kind === 'all' || r.t.kind === kind)
    .sort((a, b) => (sort === 'title' ? compareText(a.t.title, b.t.title) : a.order - b.order))

  // Leave first (the card folds away), then drop it, with a way back.
  const removeOne = (r: Row) => {
    setLeaving(r.id)
    window.setTimeout(() => {
      void list.remove(r.id)
      setLeaving(null)
      const undo = onServer
        ? () => void list.add(r.id, r.item)
        : () => myList.set((l) => (l.some((e) => e.id === r.id) ? l : [...l.slice(0, r.order), { id: r.id, addedAt: r.addedAt ?? Date.now() }, ...l.slice(r.order)]))
      toast(t.account.list.removed(r.t.title), { action: { label: t.common.cancel, run: undo } })
    }, 320)
  }

  const loading = onServer && !list.ready && rows.length === 0
  const tl = t.account.list
  return (
    <div className={styles.page}>
      <PageHead
        title={tl.title}
        sub={loading ? ' ' : tl.count(rows.length)}
      >
        {/* Filters and order only when there is something to filter or order. */}
        {rows.length > 0 && (
          <>
            <Segmented
              label={tl.type}
              value={kind}
              onChange={setKind}
              options={[
                { id: 'all', label: t.common.all, count: count('all') },
                { id: 'movie', label: tl.films, count: count('movie') },
                { id: 'series', label: tl.series, count: count('series') },
              ]}
            />
            <Segmented
              label={tl.sort}
              value={sort}
              onChange={setSort}
              options={[
                { id: 'recent', label: tl.recent },
                { id: 'title', label: tl.byTitle },
              ]}
            />
          </>
        )}
      </PageHead>

      {loading ? (
        <ul className={styles.grid} aria-busy="true" aria-label={tl.loading}>
          {[0, 1, 2, 3, 4, 5].map((i) => (
            <li key={i}>
              <Skeleton shape="card" width="100%" />
            </li>
          ))}
        </ul>
      ) : shown.length > 0 ? (
        <ul className={styles.grid} key={`${kind}-${sort}`}>
          {shown.map((r, i) => (
            <Card key={r.id} t={r.t} addedAt={r.addedAt} order={Math.min(i, 10)} leaving={leaving === r.id} onRemove={() => removeOne(r)} />
          ))}
        </ul>
      ) : (
        <EmptyState
          icon={Bookmark}
          title={rows.length ? tl.emptyFiltered : tl.empty}
          text={onServer ? tl.emptyTextServer : tl.emptyText}
          action={
            <Link to="/films" viewTransition className={buttonClass('secondary', 'md')}>
              {t.shell.browseFilms}
            </Link>
          }
        />
      )}
      {onServer && <Wishes />}
    </div>
  )
}
