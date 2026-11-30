import styles from './Progress.module.css'

type Props = {
  value: number
  label?: string
  tone?: 'accent' | 'info' | 'success' | 'warning' | 'danger' | 'neutral'
  size?: 'xs' | 'sm'
}

export function Progress({ value, label, tone = 'accent', size = 'xs' }: Props) {
  const pct = Math.round(Math.max(0, Math.min(1, value)) * 100)
  return (
    <div
      className={`${styles.track} ${styles[size]}`}
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={pct}
      aria-label={label}
    >
      <div className={`${styles.fill} ${styles[tone]}`} style={{ width: `${pct}%` }} />
    </div>
  )
}
