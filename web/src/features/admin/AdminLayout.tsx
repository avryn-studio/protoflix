import { Outlet } from 'react-router-dom'
import styles from './AdminLayout.module.css'
import { ServerSessionBanner } from './ServerSessionBanner'

/** The management console's navigation lives in the side rail (management mode). */
export function AdminLayout() {
  return (
    <div className={styles.layout}>
      <ServerSessionBanner />
      <Outlet />
    </div>
  )
}
