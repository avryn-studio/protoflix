import { Minus, Pause, Play, Plus, X } from 'lucide-react'
import { t } from '../../i18n'
import { rolls } from './look'
import styles from './AloudBar.module.css'

/** The text running by itself: its speed at hand, over the foot of the page. */
export function RollBar({ running, rate, onToggle, onRate, onStop }: { running: boolean; rate: number; onToggle: () => void; onRate: (r: number) => void; onStop: () => void }) {
  const tr = t.books.reader.roll
  const to = (by: number) => onRate(Math.min(rolls.max, Math.max(rolls.min, Math.round((rate + by * rolls.step) * 10) / 10)))
  return (
    <section className={styles.bar} aria-label={tr.region} data-panel="">
      <button type="button" aria-label={tr.slower} title={tr.slower} disabled={rate <= rolls.min} onClick={() => to(-1)}>
        <Minus size={19} />
      </button>
      <button type="button" className={styles.play} aria-label={running ? tr.pause : tr.play} title={running ? tr.pause : tr.play} onClick={onToggle}>
        {running ? <Pause size={22} fill="currentColor" /> : <Play size={22} fill="currentColor" />}
      </button>
      <button type="button" aria-label={tr.faster} title={tr.faster} disabled={rate >= rolls.max} onClick={() => to(1)}>
        <Plus size={19} />
      </button>
      <output className={`${styles.rate} tabular`} aria-label={tr.speed}>
        {t.books.reader.aloud.times(rate)}
      </output>
      <button type="button" aria-label={tr.stop} title={tr.stop} onClick={onStop}>
        <X size={20} />
      </button>
    </section>
  )
}
