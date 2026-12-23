import { Pause, Play, SkipBack, SkipForward, X } from 'lucide-react'
import { t } from '../../i18n'
import { rates } from './aloud'
import type { Aloud, Rest } from './aloud'
import styles from './AloudBar.module.css'

/** The book read aloud: what is needed at hand, over the foot of the page. */
export function AloudBar({ aloud }: { aloud: Aloud }) {
  const tr = t.books.reader.aloud
  const playing = aloud.state === 'playing'
  const rests: Rest[] = ['off', '15', '30', 'chapter']
  return (
    <section className={styles.bar} aria-label={tr.region} data-panel="">
      <div className={styles.keys}>
        <button type="button" aria-label={tr.back} title={tr.back} onClick={() => aloud.step(-1)}>
          <SkipBack size={19} fill="currentColor" />
        </button>
        <button type="button" className={styles.play} aria-label={playing ? tr.pause : tr.play} title={playing ? tr.pause : tr.play} onClick={aloud.toggle}>
          {playing ? <Pause size={22} fill="currentColor" /> : <Play size={22} fill="currentColor" />}
        </button>
        <button type="button" aria-label={tr.on} title={tr.on} onClick={() => aloud.step(1)}>
          <SkipForward size={19} fill="currentColor" />
        </button>
      </div>
      <select aria-label={tr.rate} value={aloud.rate} onChange={(e) => aloud.keep({ rate: Number(e.target.value) })}>
        {rates.map((r) => (
          <option key={r} value={r}>
            {tr.times(r)}
          </option>
        ))}
      </select>
      <select aria-label={tr.sleep} value={aloud.rest} onChange={(e) => aloud.sleep(e.target.value as Rest)}>
        {rests.map((r) => (
          <option key={r} value={r}>
            {tr.rests[r]}
          </option>
        ))}
      </select>
      {aloud.voices.length > 1 && (
        <select className={styles.voice} aria-label={tr.voice} value={aloud.voice} onChange={(e) => aloud.keep({ voice: e.target.value })}>
          {aloud.voices.map((v) => (
            <option key={v.name} value={v.name}>
              {v.name.replace(/^Microsoft |^Google | - .*$/g, '')}
            </option>
          ))}
        </select>
      )}
      <button type="button" aria-label={tr.stop} title={tr.stop} onClick={aloud.stop}>
        <X size={20} />
      </button>
    </section>
  )
}
