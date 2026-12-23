import { Flame } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { useResource } from '../../api/store'
import { Select } from '../../design/primitives/Field'
import { toast } from '../../design/primitives/toast'
import { getLocale, t } from '../../i18n'
import { booksApi, timeResource } from './data'
import { streak, week } from './days'
import styles from './Habit.module.css'

const goals = [0, 5, 10, 15, 20, 30, 45, 60, 90]

/** The time read this week, for oneself alone: shown once there is some. */
export function Habit() {
  const tr = t.books.habit
  const time = useResource(timeResource)
  const [now] = useState(() => new Date())
  const [chosen, setChosen] = useState<number | null>(null)
  const got = time.data
  if (!got?.days.length) return null
  const goal = chosen ?? got.goal
  const days = week(got.days, now)
  const today = days[6].seconds
  const run = streak(got.days, goal, now)
  const most = Math.max(goal * 60, 600, ...days.map((d) => d.seconds))
  const said = (s: number) => (s < 60 ? (s ? tr.less : tr.none) : t.books.reader.minutes(Math.floor(s / 60)))
  const long = new Intl.DateTimeFormat(getLocale(), { weekday: 'long' })
  const short = new Intl.DateTimeFormat(getLocale(), { weekday: 'narrow' })
  const share = goal ? Math.min(1, today / (goal * 60)) : 0
  const choose = (minutes: number) => {
    setChosen(minutes)
    booksApi.setGoal(minutes).then(
      () => void time.refresh(),
      () => {
        setChosen(null)
        toast(tr.failed)
      },
    )
  }
  return (
    <section className={styles.habit} aria-label={tr.title}>
      <div className={styles.today} data-done={(goal > 0 && share >= 1) || undefined}>
        {goal > 0 && (
          <svg viewBox="0 0 64 64" className={styles.ring} aria-hidden="true">
            <circle cx="32" cy="32" r="28" />
            <circle cx="32" cy="32" r="28" pathLength={1} style={{ '--share': share } as CSSProperties} />
          </svg>
        )}
        <p>
          <b>{said(today)}</b>
          <span>{goal ? tr.todayOf(t.books.reader.minutes(goal)) : tr.today}</span>
        </p>
      </div>
      <ul className={styles.week} aria-label={tr.week} style={{ '--goal': goal ? (goal * 60) / most : -1 } as CSSProperties} data-goal={goal > 0 || undefined}>
        {days.map((d, i) => (
          <li key={i} data-now={i === 6 || undefined}>
            <span className="visually-hidden">{`${long.format(d.date)} : ${said(d.seconds)}`}</span>
            <span className={styles.tip} aria-hidden="true">
              {said(d.seconds)}
            </span>
            <span className={styles.slot} aria-hidden="true">
              <i data-none={!d.seconds || undefined} style={{ '--h': d.seconds / most, '--i': i } as CSSProperties} />
            </span>
            <small aria-hidden="true">{short.format(d.date)}</small>
          </li>
        ))}
      </ul>
      <div className={styles.facts}>
        {run > 1 && (
          <p>
            <Flame size={17} aria-hidden="true" /> {tr.streak(run)}
          </p>
        )}
        {got.finished > 0 && <p>{tr.finished(got.finished, now.getFullYear())}</p>}
        <Select aria-label={tr.goal} value={String(goal)} onChange={(e) => choose(Number(e.target.value))}>
          {[...new Set([...goals, goal])].sort((a, b) => a - b).map((g) => (
            <option key={g} value={g}>
              {g ? tr.perDay(t.books.reader.minutes(g)) : tr.noGoal}
            </option>
          ))}
        </Select>
      </div>
    </section>
  )
}
