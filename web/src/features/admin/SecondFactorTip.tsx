import { ArrowRight, ShieldCheck, X } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { t } from '../../i18n'
import { useMe } from '../../lib/serverSession'
import { isHomeAddress, useWelcome } from '../welcome/welcome'
import styles from './SecondFactorTip.module.css'

const KEY = 'protoflix.tip.second-factor' // i18n-ignore: storage key

/** Whether the tip was set aside on this browser, for this account. */
const setAside = (id: string) => {
  try {
    return localStorage.getItem(`${KEY}.${id}`) === '1'
  } catch {
    return false
  }
}

/**
 * A quiet tip on the overview (ADR 0060): the server answers from the
 * Internet (this page is open on an address outside the home, or the welcome
 * module has a public one) and the administrator has no double authentication.
 * Never a requirement: set aside once, it does not come back on this browser.
 */
export function SecondFactorTip() {
  const me = useMe()
  const welcome = useWelcome()
  const [hidden, setHidden] = useState(() => (me ? setAside(me.id) : false))
  if (!me || me.second_factor !== false || hidden) return null
  const reachable = !isHomeAddress(window.location.hostname) || !!welcome?.public_url
  if (!reachable) return null
  const tt = t.server.overview.secondFactorTip

  const dismiss = () => {
    try {
      localStorage.setItem(`${KEY}.${me.id}`, '1')
    } catch {
      // Private browsing: hidden for this visit only.
    }
    setHidden(true)
  }

  return (
    <aside className={styles.tip} aria-label={tt.label}>
      <ShieldCheck size={18} className={styles.icon} aria-hidden="true" />
      <p className={styles.text}>{tt.text}</p>
      <Link to="/compte#connexion" viewTransition className={styles.action}>
        {tt.action} <ArrowRight size={14} aria-hidden="true" />
      </Link>
      <button type="button" className={styles.close} onClick={dismiss} aria-label={tt.dismiss} title={tt.dismiss}>
        <X size={16} aria-hidden="true" />
      </button>
    </aside>
  )
}
