import type { CSSProperties } from 'react'
import { t } from '../../../i18n'
import { Button } from '../../../design/primitives/Button'
import { Blocks } from '../../surfaces/SurfaceBlocks'
import type { Ctx } from '../../surfaces/SurfaceBlocks'
import type { Shown, useScreenActions } from './trial'
import styles from './Rendered.module.css'

/*
 * A screen of the module being written, as the site draws it: a trial's answer
 * goes through the server's own checks, then the site's own blocks. Its actions
 * run as trials too, so the pages can be walked through. The TV draws the same
 * blocks with its own design, at a distance: here it only gives the screen's
 * proportions and size of type.
 */

/** The screen itself, on the site's background or in the TV's proportions. */
export function Rendered({
  page,
  client,
  actions,
  params,
  setParams,
  reading,
}: {
  page: Shown | null
  client: 'web' | 'tv'
  actions: ReturnType<typeof useScreenActions>
  params: Record<string, string>
  setParams: (p: Record<string, string>) => void
  reading: boolean
}) {
  const ts = t.server.studio.preview
  const ctx: Ctx = {
    run: (a, values, done) => void actions.run(a, values, done),
    busy: actions.busy || reading,
    live: new Map(),
    params,
    setParam: (k, v) => {
      const next = { ...params }
      if (v === undefined) delete next[k]
      else next[k] = v
      setParams(next)
    },
    pending: reading,
    heading: true,
  }
  const asking = actions.asking
  return (
    <div className={styles.rendered}>
      {actions.message && (
        <p className={styles.message} role="status">
          {actions.message}
        </p>
      )}
      {asking && asking.a.type === 'invoke' && (
        <div className={styles.message} role="alertdialog" aria-label={asking.a.confirm}>
          <span>{asking.a.confirm}</span>
          <Button variant="secondary" size="sm" onClick={actions.cancel}>
            {ts.cancel}
          </Button>
          <Button variant={asking.a.destructive ? 'danger' : 'contrast'} size="sm" onClick={() => void actions.run(asking.a, asking.values, asking.done, true)}>
            {ts.confirm}
          </Button>
        </div>
      )}
      {actions.problem && (
        <p className={styles.problem} role="alert">
          {actions.problem}
        </p>
      )}
      <div className={styles.stage} data-client={client} data-reading={reading || undefined}>
        {/* i18n-ignore: CSS values */}
        <div className={styles.screen} style={{ '--hue': 'var(--hue-system)' } as CSSProperties}>
          {page?.title && <h1 className={styles.pageTitle}>{page.title}</h1>}
          {page && <Blocks blocks={actions.form ? [actions.form] : page.blocks} ctx={ctx} depth={1} />}
        </div>
      </div>
    </div>
  )
}
