import type { TechBadge as Badge } from '../../data/types'
import styles from './TechBadge.module.css'

function DolbyMark() {
  return (
    <svg viewBox="0 0 20 14" className={styles.dolby} aria-hidden="true">
      <path d="M0 0h4.5a7 7 0 0 1 0 14H0z M20 0h-4.5a7 7 0 0 0 0 14H20z" fill="currentColor" />
    </svg>
  )
}

export function TechBadge({ value }: { value: Badge }) {
  // i18n-ignore: brand names
  if (value === 'Dolby Vision' || value === 'Dolby Atmos') {
    const [brand, product] = value.split(' ')
    return (
      <span className={styles.dolbyBadge}>
        <DolbyMark />
        <b>{brand}</b>
        <span className={styles.light}>{product}</span>
      </span>
    )
  }
  return (
    <span className={`${styles.badge} ${value === '4K UHD' ? styles.uhd : ''}`}>{value}</span>
  )
}
