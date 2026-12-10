import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Logo } from '../../components/layout/Logo'
import { invitationApi } from '../../lib/accounts'
import type { InvitationInfo } from '../../lib/accounts'
import { acceptInvite, roleLabel, signOut, useHousehold } from '../../lib/household'
import type { Role } from '../../lib/household'
import { refreshServerSession, useServerSession } from '../../lib/serverSession'
import styles from './Login.module.css'
import own from './Invite.module.css'
import { NewAccount } from './NewAccount'
import { t } from '../../i18n'

/** What the page needs to know about an invitation, from the server or the demo. */
type Shown = { role: Role; from: string; name: string }

/**
 * Opening an invitation link: the same screen as the first run's, so that every
 * account starts alike. The account created is the person's own, on every device.
 */
export function InvitePage() {
  const { code = '' } = useParams()
  const navigate = useNavigate()
  const session = useServerSession()
  const { invites } = useHousehold()

  // On a server, the code is checked there (unknown, expired or used: 410).
  const [checked, setChecked] = useState<{ code: string; info: InvitationInfo | null } | null>(null)
  useEffect(() => {
    if (session.state !== 'signed_out' && session.state !== 'signed_in') return
    let alive = true
    invitationApi
      .lookup(code)
      .then((info) => alive && setChecked({ code, info }))
      .catch(() => alive && setChecked({ code, info: null }))
    return () => {
      alive = false
    }
  }, [code, session.state])

  const server = session.state === 'signed_out' || session.state === 'signed_in'
  const demoInvite = invites.find((i) => i.code === code)
  const info = checked?.code === code ? checked.info : undefined
  const shown: Shown | null | undefined = server
    ? info === undefined
      ? undefined // still checking
      : info && { role: info.role, from: info.server_name, name: '' }
    : demoInvite
      ? { role: demoInvite.role, from: demoInvite.from, name: demoInvite.label.split(' (')[0] }
      : null

  const ti = t.auth.invite
  if (session.state === 'checking' || shown === undefined) return <div className={styles.page} />

  // Unknown, expired or used.
  if (!shown)
    return (
      <Door>
        <h1 className={own.title}>{ti.notFound}</h1>
        <p className={own.lead}>{ti.notFoundText}</p>
        <Link to="/connexion" className={own.secondary}>
          {ti.haveAccount}
        </Link>
      </Door>
    )

  // Someone is signed in on this browser: the invitation is for someone else, or for them on another device.
  if (session.state === 'signed_in')
    return (
      <Door>
        <h1 className={own.title}>{ti.signedInTitle}</h1>
        <p className={own.lead}>{ti.signedInText(session.me.display_name)}</p>
        <button className={styles.submit} onClick={() => void signOut().then(() => refreshServerSession())}>
          {ti.signOutAndJoin}
        </button>
        <Link to="/" className={own.secondary}>
          {ti.keepAccount(session.me.display_name)}
        </Link>
      </Door>
    )

  return (
    <NewAccount
      welcome={ti.welcome(shown.from)}
      lead={ti.lead}
      aside={
        <>
          <p className={own.role}>{ti.as(roleLabel[shown.role])}</p>
          {info?.welcome?.message && <blockquote className={own.word}>{info.welcome.message}</blockquote>}
        </>
      }
      title={ti.title}
      initialName={shown.name}
      submitLabel={ti.join}
      busyLabel={ti.creating}
      footnote={ti.personal(server ? ti.inviter : shown.from)}
      submit={async (v) => {
        if (!server) {
          if (acceptInvite(code, v.name, v.email, v.color)) navigate('/', { viewTransition: true })
          return
        }
        await invitationApi.accept(code, { display_name: v.name, email: v.email, password: v.password, color: v.color })
        await refreshServerSession()
        // With the welcome module on, the newcomer is shown around first (ADR 0040).
        navigate(info?.welcome ? '/bienvenue' : '/', { viewTransition: true })
      }}
    />
  )
}

/** A short word at the door, in a card: an invitation that cannot be used here. */
function Door({ children }: { children: ReactNode }) {
  return (
    <main className={styles.page}>
      <div className={styles.brand}>
        <Logo />
      </div>
      <div className={own.card}>{children}</div>
    </main>
  )
}
