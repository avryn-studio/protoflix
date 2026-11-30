import { ArrowRight, Check, Cpu } from 'lucide-react'
import { useRef } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import type { TitleDetail } from '../../data/titles'
import { useSlidingIndicator } from '../../lib/motion'
import { fmtTime, qualities } from './playback'
import type { Chapter, Plan, QualityId } from './playback'
import styles from './Player.module.css'
import { Switch } from '../../design/primitives/Switch'
import { useFocusTrap } from '../../design/primitives/focusTrap'
import { formatNumber, t as dict } from '../../i18n'

export type SubPrefs = { size: 's' | 'm' | 'l'; background: boolean }
export type Tab = 'tracks' | 'quality' | 'chapters' | 'info'

const allTabs: Tab[] = ['tracks', 'quality', 'chapters', 'info']

const speeds = [0.75, 1, 1.25, 1.5] as const

function Option({ on, onClick, children, hint, order }: { on: boolean; onClick: () => void; children: ReactNode; hint?: ReactNode; order: number }) {
  return (
    <button className={styles.option} aria-pressed={on} onClick={onClick} style={{ '--i': order } as CSSProperties}>
      <span className={styles.check} aria-hidden="true">
        <Check size={15} strokeWidth={2.6} />
      </span>
      <span className={styles.optionText}>
        {children}
        {hint && <span className={styles.optionHint}>{hint}</span>}
      </span>
    </button>
  )
}

function Flow({ label, source, output, kept, order }: { label: string; source: string; output: string; kept: boolean; order: number }) {
  return (
    <li className={styles.flow} data-kept={kept || undefined} style={{ '--i': order } as CSSProperties}>
      <span className={styles.flowLabel}>{label}</span>
      <span className={styles.flowSource}>{source}</span>
      <span className={styles.flowLine} aria-hidden="true">
        <ArrowRight size={14} />
      </span>
      <span className={styles.flowOut}>
        <span className={styles.flowState}>{kept ? dict.player.sheet.kept : dict.player.sheet.converted}</span>
        {output}
      </span>
    </li>
  )
}

/** One sheet for every setting, tabs sliding between them. */
export function SettingsSheet({
  tab,
  onTab,
  t,
  audio,
  sub,
  prefs,
  quality,
  speed,
  plan,
  onAudio,
  onSub,
  onPrefs,
  onQuality,
  onSpeed,
  qualityList = qualities(),
  keep,
  chapters = [],
  position = 0,
  onSeek,
  onClose,
  extra,
}: {
  tab: Tab
  onTab: (t: Tab) => void
  t: TitleDetail
  audio: number
  sub: number
  prefs: SubPrefs
  quality: QualityId | string
  speed: number
  plan: Plan
  onAudio: (i: number) => void
  onSub: (i: number) => void
  onPrefs: (p: SubPrefs) => void
  onQuality: (q: QualityId & string) => void
  onSpeed: (s: number) => void
  /** The server's qualities on a real server; the demo's otherwise. */
  qualityList?: readonly { id: string; label: string; detail: string }[]
  /** « Toujours utiliser cette langue », under each list (a real server only). */
  keep?: { audio?: ReactNode; subtitles?: ReactNode }
  /** The file's chapters (a tab of their own when there are two or more), and where playback is. */
  chapters?: Chapter[]
  position?: number
  onSeek?: (seconds: number) => void
  onClose: () => void
  /** Under the playback plan: what modules show for this moment (their player surfaces). */
  extra?: ReactNode
}) {
  const tabs = allTabs.filter((x) => x !== 'chapters' || chapters.length > 1)
  const bar = useRef<HTMLDivElement>(null)
  // Focus goes in, Tab stays in, Escape closes, focus returns to the control that opened it.
  const box = useRef<HTMLDivElement>(null)
  useFocusTrap(box, onClose)
  const pill = useSlidingIndicator(bar, '[aria-selected="true"]', tab)
  const ts = dict.player.sheet

  return (
    <div ref={box} tabIndex={-1} className={styles.sheet} role="dialog" aria-label={ts.label} onClick={(e) => e.stopPropagation()}>
      <div className={styles.tabs} role="tablist" ref={bar}>
        <span className={styles.tabPill} style={pill} aria-hidden="true" />
        {tabs.map((id) => (
          <button key={id} role="tab" aria-selected={tab === id} className={styles.tab} onClick={() => onTab(id)}>
            {ts.tabs[id]}
          </button>
        ))}
      </div>

      <div className={styles.tabBody} key={tab}>
        {tab === 'chapters' && (
          <ol className={styles.chapterList}>
            {chapters.map((c, i) => {
              const here = position >= c.start && position < c.end
              return (
                <li key={c.start} style={{ '--i': Math.min(i, 12) } as CSSProperties}>
                  <button className={styles.chapterRow} data-on={here || undefined} aria-current={here || undefined} aria-label={ts.chapterAt(c.name, fmtTime(c.start))} onClick={() => onSeek?.(c.start)}>
                    <span className={styles.chapterNum}>{i + 1}</span>
                    <span className={styles.chapterName}>{c.name}</span>
                    <span className={styles.chapterTime}>{fmtTime(c.start)}</span>
                  </button>
                </li>
              )
            })}
          </ol>
        )}
        {tab === 'tracks' && (
          <>
            <div className={styles.columns}>
              <section>
                <h2 className={styles.sheetTitle}>{ts.audio}</h2>
                {t.file.audio.map((a, i) => {
                  const [lang, codec] = a.split(' · ')
                  return (
                    <Option key={a} on={audio === i} onClick={() => onAudio(i)} hint={codec} order={i}>
                      {lang}
                    </Option>
                  )
                })}
                {keep?.audio}
              </section>
              <section>
                <h2 className={styles.sheetTitle}>{ts.subtitles}</h2>
                <Option on={sub < 0} onClick={() => onSub(-1)} order={0}>
                  {ts.off}
                </Option>
                {t.file.subtitles.map((s, i) => (
                  <Option key={s} on={sub === i} onClick={() => onSub(i)} order={i + 1}>
                    {s}
                  </Option>
                ))}
                {keep?.subtitles}
              </section>
            </div>
            {!plan.audio.kept && <p className={styles.note}>{ts.audioConverted(plan.audio.output)}</p>}

            <section className={styles.subStyle}>
              <h2 className={styles.sheetTitle}>{ts.look}</h2>
              <div className={styles.subPreview} data-size={prefs.size} data-bg={prefs.background || undefined}>
                <span>{ts.preview}</span>
              </div>
              <div className={styles.styleRow}>
                <span>{ts.size}</span>
                <div className={styles.sizes} role="group" aria-label={ts.sizeLabel}>
                  {(['s', 'm', 'l'] as const).map((sz) => (
                    <button key={sz} aria-pressed={prefs.size === sz} className={styles.size} data-size={sz} onClick={() => onPrefs({ ...prefs, size: sz })}>
                      {/* i18n-ignore: sample letters */}
                      Aa
                    </button>
                  ))}
                </div>
              </div>
              <label className={styles.styleRow}>
                <span>{ts.background}</span>
                <Switch checked={prefs.background} onChange={(on) => onPrefs({ ...prefs, background: on })} hue="var(--tone)" />
              </label>
              <p className={styles.note}>{ts.remembered}</p>
            </section>
          </>
        )}

        {tab === 'quality' && (
          <div className={styles.columns}>
            <section>
              <h2 className={styles.sheetTitle}>{ts.quality}</h2>
              {qualityList.map((q, i) => (
                <Option key={q.id} on={quality === q.id} onClick={() => onQuality(q.id as QualityId)} hint={q.detail} order={i}>
                  {q.label}
                </Option>
              ))}
              {plan.encoder && (
                <p className={styles.note}>
                  <Cpu size={13} aria-hidden="true" /> {plan.encoder}
                </p>
              )}
            </section>
            <section>
              <h2 className={styles.sheetTitle}>{ts.speed}</h2>
              {speeds.map((s, i) => (
                <Option key={s} on={speed === s} onClick={() => onSpeed(s)} order={i}>
                  {s === 1 ? ts.normal : `×${formatNumber(s, 2)}`}
                </Option>
              ))}
            </section>
          </div>
        )}

        {tab === 'info' && (
          <>
            <div className={styles.infoHead}>
              <h2 className={styles.sheetTitle}>{ts.plan}</h2>
              <span className={styles.infoMode} data-mode={plan.mode}>
                {plan.label}
              </span>
            </div>
            <ul className={styles.flows}>
              <Flow label={ts.video} {...plan.video} order={0} />
              <Flow label={ts.audio} {...plan.audio} order={1} />
            </ul>
            <ul className={styles.reasons}>
              {plan.reasons.map((r) => (
                <li key={r}>{r}</li>
              ))}
            </ul>
            <dl className={styles.stats}>
              <div>
                <dt>{ts.bitrate}</dt>
                <dd>{plan.bitrate}</dd>
              </div>
              <div>
                <dt>{ts.client}</dt>
                <dd>{ts.browser}</dd>
              </div>
              {plan.encoder && (
                <div>
                  <dt>{ts.encoder}</dt>
                  <dd>{plan.encoder}</dd>
                </div>
              )}
            </dl>
            {extra}
          </>
        )}
      </div>
    </div>
  )
}
