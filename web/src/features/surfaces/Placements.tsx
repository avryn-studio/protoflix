import { useState } from 'react'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { t } from '../../i18n'
import { surfaceIcon } from './icons'
import { ModuleOrigin, Surface } from './SurfaceBlocks'
import { useSurfaces } from './surfaces'
import styles from './Surfaces.module.css'

/*
 * Where module surfaces show in the site (ADR 0030): a row of the home, a
 * section and a button of a title's page, a line of the player's panel.
 * The nav placement is a menu entry (SideNav) and a page (SurfacePage).
 * Nothing shows on a server without surfaces, or in the demo. Each says
 * whose it is (audit V1, 5.3), so that none passes for the site's own.
 */

/** Home: one row per module surface, after the site's own. */
export function HomeSurfaces() {
  const list = useSurfaces('home')
  return (
    <>
      {list.map((s) => (
        <section key={`${s.module}/${s.name}`} className={`${styles.placement} ${styles.homeRow}`} aria-label={s.label}>
          <header className={styles.placementHead}>
            <h2 className={styles.placementTitle}>{s.label}</h2>
            <ModuleOrigin module={s.module} />
          </header>
          <Surface module={s.module} name={s.name} compact under={s.label} />
        </section>
      ))}
    </>
  )
}

/** A module's own settings (placement settings): on its page in the administration, never in the menu. */
export function ModuleSettingsSurfaces({ module }: { module: string }) {
  const list = useSurfaces('settings').filter((s) => s.module === module)
  return (
    <>
      {list.map((s) => (
        <section key={s.name} className={styles.placement} aria-label={s.label}>
          <h3 className={styles.placementTitle}>{s.label}</h3>
          <Surface module={s.module} name={s.name} compact />
        </section>
      ))}
    </>
  )
}

/** A title's page: a section per module surface, with the title as context. */
export function TitleSurfaces({ itemId }: { itemId: string }) {
  const list = useSurfaces('title')
  return (
    <>
      {list.map((s) => (
        <section key={`${s.module}/${s.name}`} className={styles.placement} aria-label={s.label}>
          <ModuleOrigin module={s.module} />
          <Surface module={s.module} name={s.name} context={{ item_id: itemId }} />
        </section>
      ))}
    </>
  )
}

/** A title's buttons: each opens its surface in a dialog, for this title. */
export function TitleActions({ itemId }: { itemId: string }) {
  // i18n-ignore: placement name
  const list = useSurfaces('title.action')
  const [open, setOpen] = useState<string | null>(null)
  const shown = list.find((s) => `${s.module}/${s.name}` === open)
  return (
    <>
      {list.map((s) => {
        const Icon = surfaceIcon(s.icon, s.icon_paths)
        return (
          <Button key={`${s.module}/${s.name}`} size="lg" variant="secondary" icon={<Icon size={18} />} onClick={() => setOpen(`${s.module}/${s.name}`)}>
            {s.label}
          </Button>
        )
      })}
      {shown && (
        <Dialog label={shown.label} onClose={() => setOpen(null)} size="wide">
          <div className={styles.dialog}>
            <header className={styles.placementHead}>
              <h2>{shown.label}</h2>
              <ModuleOrigin module={shown.module} />
            </header>
            <Surface module={shown.module} name={shown.name} context={{ item_id: itemId }} />
          </div>
        </Dialog>
      )}
    </>
  )
}

/**
 * The player's panel: a line per module surface, for what is playing and
 * where. The position is cut to 10 s slices, as the server keys its cache:
 * the surface is not asked again every second.
 */
export function PlayerSurfaces({ itemId, position }: { itemId: string; position: number }) {
  const list = useSurfaces('player')
  if (!list.length) return null
  const slice = Math.floor(Math.max(0, position) / 10) * 10_000
  return (
    <section className={styles.player} aria-label={t.catalog.surfaces.inPlayer}>
      {list.map((s) => (
        <div key={`${s.module}/${s.name}`} className={styles.playerLine}>
          <h3>
            {s.label}
            <ModuleOrigin module={s.module} />
          </h3>
          <Surface module={s.module} name={s.name} context={{ item_id: itemId, position_ms: slice }} compact />
        </div>
      ))}
    </section>
  )
}
