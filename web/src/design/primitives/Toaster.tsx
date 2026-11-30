import { X } from 'lucide-react'
import { t } from '../../i18n'
import { dismissToast, useToast } from './toast'
import styles from './Toaster.module.css'

/** Where toast() notices appear; mounted once by the shell. */
export function Toaster() {
  const item = useToast()
  return (
    <div className={styles.region} role="status" aria-live="polite">
      {item && (
        <div className={styles.toast} key={item.id}>
          <span>{item.text}</span>
          {item.action && (
            <button
              className={styles.action}
              onClick={() => {
                item.action!.run()
                dismissToast()
              }}
            >
              {item.action.label}
            </button>
          )}
          <button className={styles.close} onClick={dismissToast} aria-label={t.common.close}>
            <X size={15} aria-hidden="true" />
          </button>
        </div>
      )}
    </div>
  )
}
