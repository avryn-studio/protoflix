import { lazy, Suspense, useEffect, useRef } from 'react'
import { invalidate } from '../../api/store'
import { toast } from '../../design/primitives/toast'
import { closePicker, followRemote, isOn, openPicker, remoteResource, useActiveTarget, useCasting, useTargets } from '../../lib/remote'
import { setRemoteSignal } from '../../lib/remoteSignal'
import { useServerSession } from '../../lib/serverSession'
import { remoteText } from '../../lib/remoteText'
import { t } from '../../i18n'

// Opened on demand: out of the first load.
const RemotePicker = lazy(() => import('./RemotePicker').then((m) => ({ default: m.RemotePicker })))

/**
 * Mounted once, above every page (the player included): keeps the TVs live,
 * says what happens on them while nothing else does, and shows the choice
 * of a TV.
 */
export function RemoteRoot() {
  const session = useServerSession()
  const me = session.state === 'signed_in' ? session.me.id : null
  useEffect(() => {
    followRemote(me)
  }, [me])

  const { data } = useTargets()
  const { active, step, picker } = useCasting()
  const target = active ? data?.find((x) => x.id === active) : undefined

  // What the shell shows: the way to a TV, and the remote's place.
  const driving = !!useActiveTarget()
  const reachable = !!data?.some((x) => !x.offline)
  useEffect(() => setRemoteSignal({ reachable, driving }), [reachable, driving])
  useEffect(() => () => setRemoteSignal({ reachable: false, driving: false }), [])

  // The server forgets a TV that stops announcing itself without a word: asked again when it goes quiet.
  const heard = target?.heard
  useEffect(() => {
    if (!heard) return
    const id = window.setInterval(() => {
      if (Date.now() - heard > 40_000) invalidate(remoteResource)
    }, 15_000)
    return () => window.clearInterval(id)
  }, [heard])

  // It was playing and is gone, or no longer lets this account in: said once.
  const was = useRef<{ id: string; name: string } | null>(null)
  useEffect(() => {
    if (!data) return
    const before = was.current?.id === active ? was.current : null
    if (before && (!target || target.offline)) toast(remoteText().bar.lost(before.name))
    else if (before && target && !target.allowed) toast(remoteText().bar.withdrawn(before.name))
    was.current = target?.allowed && isOn(target.state) ? { id: target.id, name: target.name } : null
  }, [data, active, target])

  // Failed once the window was closed: said at the bottom, with the way back to it.
  useEffect(() => {
    if (step.at !== 'failed' || picker) return
    const { offer, problem } = step
    toast(remoteText().problem[problem].title, { action: { label: t.common.retry, run: () => openPicker(offer) } })
    closePicker()
  }, [step, picker])

  return picker ? (
    <Suspense fallback={null}>
      <RemotePicker key={picker.offer?.itemId ?? ''} offer={picker.offer} />
    </Suspense>
  ) : null
}
