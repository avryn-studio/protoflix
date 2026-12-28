import { ChevronRight, LoaderCircle, TriangleAlert, Tv, UserRound, X } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { EmptyState } from '../../design/primitives/EmptyState'
import { IconButton } from '../../design/primitives/IconButton'
import { closePicker, dismissPicker, drive, forgetStep, isOn, sendTo, useCasting, useTargets } from '../../lib/remote'
import type { Offer, Target } from '../../lib/remote'
import { remoteText } from '../../lib/remoteText'
import { t } from '../../i18n'
import styles from './RemotePicker.module.css'

/*
 * « Lire sur… »: which TV, then what happens there, in the same window: its
 * agreement, the opening, or why it did not work. It closes by itself once
 * the film is on the TV, and the remote takes over at the bottom.
 */

/** What a TV shows, and what sending to it asks for. */
function readyLine(x: Target): string {
  const tp = remoteText().picker
  if (x.offline || x.state?.asleep) return x.paired ? tp.willTurnOn : x.offline ? tp.off : tp.asleep
  const front = x.state?.front ?? (x.state?.screen === 'home' || x.state?.screen === 'title' ? true : undefined)
  if (front) return tp.idle
  return !x.canLaunch ? tp.mustBeOpen : front === false ? tp.willOpen : tp.idle
}

function lineOf(x: Target, offer: Offer | null): string {
  const tp = remoteText().picker
  if (x.offline) return offer && x.allowed ? readyLine(x) : tp.off
  const on = isOn(x.state)
  return [
    on ? (x.state?.title ? tp.showing(x.state.title) : tp.showingUnnamed) : !x.allowed ? '' : offer ? readyLine(x) : x.state?.asleep ? tp.asleep : tp.nothingOn,
    // Someone else's TV: whose resume point and history this will be.
    x.sameAccount ? '' : offer && x.allowed ? tp.onProfile(x.account) : tp.accountOf(x.account),
    x.allowed ? '' : offer ? tp.asks : tp.sendFirst,
  ]
    .filter(Boolean)
    .join(' · ')
}

function Choice({ x, offer, onPick, first }: { x: Target; offer: Offer | null; onPick: (asMe?: boolean) => void; first: boolean }) {
  const on = isOn(x.state)
  return (
    <li>
      <button className={styles.tv} onClick={() => onPick()} disabled={offer ? x.offline && !(x.allowed && x.paired) : !(x.allowed && on)} data-autofocus={first || undefined}>
        <span className={styles.tvIcon} data-on={on || undefined} aria-hidden="true">
          <Tv size={22} strokeWidth={1.7} />
        </span>
        <span className={styles.tvText}>
          <span className={styles.tvName}>{x.name}</span>
          <span className={styles.tvLine}>{lineOf(x, offer)}</span>
        </span>
        <ChevronRight size={18} className={styles.go} aria-hidden="true" />
      </button>
      {offer && x.asMe && (
        <button className={styles.asMe} onClick={() => onPick(true)}>
          <UserRound size={18} strokeWidth={1.7} aria-hidden="true" />
          <span className={styles.tvText}>
            <span className={styles.tvName}>{remoteText().picker.asMe(x.name)}</span>
            <span className={styles.tvLine}>{remoteText().picker.asMeLine}</span>
          </span>
          <ChevronRight size={18} className={styles.go} aria-hidden="true" />
        </button>
      )}
    </li>
  )
}

/** One thing said large, with what can be done about it. */
function Moment({ icon, title, text, note, children, alert }: { icon: ReactNode; title: string; text?: string; note?: string; children?: ReactNode; alert?: boolean }) {
  return (
    <div className={styles.moment}>
      <span className={styles.momentIcon} data-alert={alert || undefined} aria-hidden="true">
        {icon}
      </span>
      <div role={alert ? 'alert' : 'status'}>
        <h3 className={styles.momentTitle}>{title}</h3>
        {text && <p className={styles.momentText}>{text}</p>}
      </div>
      {children && <div className={styles.actions}>{children}</div>}
      {note && <p className={styles.note}>{note}</p>}
    </div>
  )
}

const wheel = <LoaderCircle size={26} className={styles.spin} />
const screen = <Tv size={26} strokeWidth={1.7} />

export function RemotePicker({ offer }: { offer: Offer | null }) {
  const { step } = useCasting()
  const { data, error } = useTargets()
  // Already playing something else: replacing it is asked first.
  const [busy, setBusy] = useState<{ id: string; offer: Offer } | null>(null)
  const tp = remoteText().picker
  const ts = remoteText().step
  const taken = busy ? data?.find((x) => x.id === busy.id) : undefined

  const pick = (x: Target, asMe?: boolean) => {
    if (!offer) return drive(x.id)
    const what = { ...offer, asMe }
    if (isOn(x.state) && x.state?.itemId !== offer.itemId) setBusy({ id: x.id, offer: what })
    else void sendTo(x, what)
  }
  const again = (id: string, what: Offer) => {
    const x = data?.find((y) => y.id === id)
    if (x) void sendTo(x, what)
    else forgetStep()
  }

  let body: ReactNode
  if (step.at === 'sending' || step.at === 'opening') {
    body = <Moment icon={wheel} title={step.at === 'sending' ? ts.sending(step.name) : ts.opening(step.name)} text={step.received ? ts.received : ts.openingText} />
  } else if (step.at === 'waiting') {
    body = (
      <Moment icon={screen} title={ts.waiting(step.name)} text={ts.waitingText} note={ts.stopWaitingNote}>
        <Button variant="secondary" onClick={forgetStep} autoFocus>
          {ts.stopWaiting}
        </Button>
      </Moment>
    )
  } else if (step.at === 'failed') {
    const { device, offer: what, problem } = step
    const p = remoteText().problem[problem]
    const final = problem === 'refused' || problem === 'refused_lately' || problem === 'above_age' || problem === 'too_old'
    body = (
      <Moment alert icon={<TriangleAlert size={26} strokeWidth={1.7} />} title={p.title} text={p.text}>
        {!final && (
          <Button variant="contrast" onClick={() => again(device, what)} autoFocus>
            {t.common.retry}
          </Button>
        )}
        <Button variant="secondary" onClick={forgetStep} autoFocus={final}>
          {tp.otherTv}
        </Button>
        {what.positionMs !== undefined && (
          <Button variant="ghost" onClick={closePicker}>
            {ts.stayHere}
          </Button>
        )}
      </Moment>
    )
  } else if (busy && taken && isOn(taken.state)) {
    body = (
      <Moment icon={screen} title={tp.replace(taken.name)} text={taken.state?.title ? tp.replaceText(taken.state.title) : undefined}>
        <Button variant="contrast" onClick={() => void sendTo(taken, busy.offer)}>
          {tp.replaceYes}
        </Button>
        <Button variant="secondary" onClick={() => drive(taken.id)} autoFocus>
          {tp.driveInstead}
        </Button>
        <Button variant="ghost" onClick={() => setBusy(null)}>
          {tp.otherTv}
        </Button>
      </Moment>
    )
  } else if (!data) {
    body = error ? <EmptyState icon={TriangleAlert} title={tp.failed} /> : <Moment icon={wheel} title={tp.looking} />
  } else if (data.length === 0) {
    body = <EmptyState icon={Tv} title={tp.none} text={tp.noneText} />
  } else {
    body = (
      <ul className={styles.list}>
        {data.map((x, i) => (
          <Choice key={x.id} x={x} offer={offer} onPick={(asMe) => pick(x, asMe)} first={i === 0} />
        ))}
      </ul>
    )
  }

  return (
    <Dialog labelledBy="remote-picker" onClose={dismissPicker}>
      <div className={styles.window}>
        <header className={styles.head}>
          <div className={styles.heading}>
            <h2 id="remote-picker" className={styles.title}>
              {offer ? tp.title : tp.titleDrive}
            </h2>
            {offer && <p className={styles.what}>{[offer.title, offer.subtitle].filter(Boolean).join(' · ')}</p>}
          </div>
          {/* i18n-ignore: tooltip side */}
          <IconButton label={t.common.close} size="sm" tooltip="none" onClick={dismissPicker}>
            <X size={16} aria-hidden="true" />
          </IconButton>
        </header>
        {body}
      </div>
    </Dialog>
  )
}
