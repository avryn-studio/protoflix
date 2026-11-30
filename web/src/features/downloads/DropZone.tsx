import { UploadCloud } from 'lucide-react'
import { useRef, useState } from 'react'
import type { DragEvent, ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { toast } from '../../design/primitives/toast'
import { formatBytes, t } from '../../i18n'
import { useActiveModules } from '../../lib/catalog'
import { addDrops, carriesFiles, dropTargets, group, readDrop, useDrops } from '../../lib/drops'
import type { DropKind, DropTarget, Group } from '../../lib/drops'
import { useCurrentMember } from '../../lib/household'
import { useOnServer } from '../../lib/library'
import { useServerLibraries } from '../../lib/serverAdmin'
import styles from './DropZone.module.css'

/*
 * Files dropped on Films, Séries and Musique (ADR 0047). The page's
 * libraries of its kind that this account may fill are the destination: one
 * is taken at once, several are asked. Nothing shows for an account that may
 * not download. What is dropped becomes downloads (lib/drops), sent in the
 * background and followed in the downloads queue.
 */

type Lib = DropTarget

export function DropZone({ kind, children }: { kind: DropKind; children: ReactNode }) {
  const live = useOnServer()
  const me = useCurrentMember()
  const mods = useActiveModules()
  const { libraries } = useServerLibraries()
  const isAdmin = me.role === 'admin'
  // i18n-ignore: module id
  const allowed = live && mods.has('downloads') && (isAdmin || me.downloads)
  const targets = dropTargets(libraries ?? [], kind, isAdmin)
  const [over, setOver] = useState(false)
  const [choosing, setChoosing] = useState<{ groups: Group[] } | null>(null)
  const depth = useRef(0)
  const navigate = useNavigate()

  if (!allowed) return <>{children}</>

  const send = async (groups: Group[], lib: Lib) => {
    const refused = await addDrops(groups, { library_id: lib.id })
    for (const r of refused) toast(t.downloads.drop.failed(r.name, r.why), { ms: 8000 })
    const sent = groups.filter((g) => !refused.some((r) => r.name === g.name))
    if (sent.length) {
      toast(sent.length === 1 ? t.downloads.drop.queued(sent[0].name) : t.downloads.drop.sending(sent.length), {
        action: { label: t.downloads.drop.open, run: () => navigate('/telechargements') }, // i18n-ignore: route
        ms: 6000,
      })
    }
  }

  const onDrop = (e: DragEvent) => {
    if (!carriesFiles(e.dataTransfer)) return
    e.preventDefault()
    depth.current = 0
    setOver(false)
    if (!targets.length) return
    void readDrop(e.dataTransfer).then((found) => {
      const { groups, skipped } = group(found)
      if (skipped) toast(t.downloads.drop.skipped(skipped), { ms: 5000 })
      if (!groups.length) return toast(t.downloads.drop.nothing)
      if (targets.length === 1) void send(groups, targets[0])
      else setChoosing({ groups })
    })
  }

  return (
    <div
      className={styles.zone}
      onDragEnter={(e) => {
        if (!carriesFiles(e.dataTransfer)) return
        depth.current++
        setOver(true)
      }}
      onDragOver={(e) => {
        if (!carriesFiles(e.dataTransfer)) return
        e.preventDefault()
        e.dataTransfer.dropEffect = targets.length ? 'copy' : 'none'
      }}
      onDragLeave={(e) => {
        if (!carriesFiles(e.dataTransfer)) return
        depth.current = Math.max(0, depth.current - 1)
        if (!depth.current) setOver(false)
      }}
      onDrop={onDrop}
    >
      {children}
      {over && (
        <div className={styles.overlay} data-none={targets.length ? undefined : ''} role="status">
          <div className={styles.card}>
            <UploadCloud size={40} strokeWidth={1.4} aria-hidden="true" />
            <p className={styles.title}>
              {targets.length === 0
                ? isAdmin
                  ? t.downloads.drop.noneAdmin
                  : t.downloads.drop.none
                : t.downloads.drop.here(targets.map((l) => l.name).join(' · '))}
            </p>
            {targets.length > 0 && <p className={styles.hint}>{t.downloads.drop.hint}</p>}
          </div>
        </div>
      )}
      {choosing && (
        <Dialog labelledBy="drop-which" onClose={() => setChoosing(null)}>
          <div className={styles.choose}>
            <h2 id="drop-which" className={styles.chooseTitle}>
              {t.downloads.drop.which}
            </h2>
            <ul className={styles.choices}>
              {targets.map((l, i) => (
                <li key={l.id}>
                  <Button
                    variant={i === 0 ? 'contrast' : 'secondary'}
                    size="md"
                    data-autofocus={i === 0 ? '' : undefined}
                    onClick={() => {
                      const g = choosing.groups
                      setChoosing(null)
                      void send(g, l)
                    }}
                  >
                    {l.name}
                  </Button>
                </li>
              ))}
            </ul>
            <Button variant="ghost" size="md" onClick={() => setChoosing(null)}>
              {t.downloads.drop.cancel}
            </Button>
          </div>
        </Dialog>
      )}
      <Sending />
    </div>
  )
}

/** The drops being sent from this tab: closing it stops them. */
function Sending() {
  const drops = useDrops().filter((d) => d.state === 'announcing' || d.state === 'waiting' || d.state === 'sending')
  if (!drops.length) return null
  const size = drops.reduce((s, d) => s + d.size, 0)
  const sent = drops.reduce((s, d) => s + d.sent, 0)
  return (
    <aside className={styles.sending} aria-live="polite">
      <p className={styles.sendingTitle}>{t.downloads.drop.sending(drops.length)}</p>
      <progress className={styles.bar} max={size || 1} value={sent} />
      <p className={styles.sendingHint}>
        {formatBytes(sent)} / {formatBytes(size)} · {t.downloads.drop.stay}
      </p>
    </aside>
  )
}
