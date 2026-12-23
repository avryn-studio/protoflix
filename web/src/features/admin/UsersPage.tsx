import { BookOpen, Check, Clapperboard, Copy, EyeOff, FolderLock, Gauge, Globe, KeyRound, Lock, Mail, Music, Power, Share2, Shield, ShieldCheck, Trash2, Tv, UserPlus, Video, X } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { Fragment, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { libraries, sessions } from '../../data/mock'
import { lockedFor, useAdminAccounts } from '../../lib/accounts'
import type { AdminAccounts } from '../../lib/accounts'
import { addInvite, inviteLink, ratingLabel, removeMember, revokeInvite, roleLabel, updateMember, useCurrentMember, useHousehold } from '../../lib/household'
import type { Member, Rating, Role } from '../../lib/household'
import styles from './UsersPage.module.css'
import { PageHeader, Segmented } from './ui'
import { Switch } from '../../design/primitives/Switch'
import { formatBitrate, formatRelative, t } from '../../i18n'
import { InviteShare } from '../welcome/InviteShare'
import { PasswordAsk } from './PasswordAsk'
import { PasswordResetCode } from './PasswordResetCode'
import { isHomeAddress, onPublic, useWelcome, useWelcomeChecks, welcomeText } from '../welcome/welcome'

const libIcon: Record<string, LucideIcon> = { movies: Clapperboard, series: Tv, music: Music, books: BookOpen, personal: Video }

/** Remote qualities: the resolutions as they are, the original said in words (read at render). */
const qualityLabel = (): Record<Member['remoteQuality'], string> => ({
  original: t.manage.users.qualities.original,
  '1080p': '1080p',
  '720p': '720p',
  '480p': '480p',
})

function Avatar({ m, size }: { m: { name: string; hue: string }; size: number }) {
  return (
    <span className={styles.avatar} style={{ '--hue': m.hue, width: size, height: size, fontSize: size * 0.42 } as CSSProperties} aria-hidden="true">
      {m.name[0]}
    </span>
  )
}

function Block({ icon: Icon, title, hint, children }: { icon: LucideIcon; title: string; hint?: string; children: ReactNode }) {
  return (
    <section className={styles.block}>
      <header className={styles.blockHead}>
        <span className={styles.blockIcon} aria-hidden="true">
          <Icon size={16} />
        </span>
        <div>
          <h3>{title}</h3>
          {hint && <p>{hint}</p>}
        </div>
      </header>
      {children}
    </section>
  )
}


/** What one member may see and do. Every change applies at once. */
function Detail({ m, me, admins, server, locked }: { m: Member; me: Member; admins: number; server: AdminAccounts | null; locked: boolean }) {
  const [confirm, setConfirm] = useState(false)
  const [confirmFactor, setConfirmFactor] = useState(false)
  const [promoting, setPromoting] = useState(false)
  const set = (patch: Partial<Member>) => (server ? server.update(m.id, patch) : updateMember(m.id, patch))
  const lastAdmin = m.role === 'admin' && admins <= 1
  // Who is watching what comes from the demo; the server never tells the admin.
  const live = server ? undefined : sessions.find((s) => s.user === m.name)
  const libs = server ? server.libraries : libraries
  const tu = t.manage.users
  const reset = server && m.id !== me.id && !m.disabled && !(locked && m.owner) && (
    <Block icon={KeyRound} title={tu.reset} hint={tu.resetHint}>
      <PasswordResetCode key={m.id} accountId={m.id} name={m.name} admin={m.role === 'admin'} />
    </Block>
  )

  return (
    <div className={styles.detail} key={m.id} style={{ '--hue': m.hue } as CSSProperties}>
      {/* Another administrator, for an admin who is not the owner: seen, not changed. */}
      <fieldset className={styles.settings} disabled={locked}>
      <header className={styles.detailHead}>
        <span className={styles.detailGlow} aria-hidden="true" />
        <Avatar m={m} size={72} />
        <div className={styles.detailWho}>
          <h2 className={styles.detailName}>
            {m.name}
            {m.id === me.id && <span className={styles.you}>{tu.you}</span>}
            {m.owner && <span className={styles.you}>{tu.owner}</span>}
          </h2>
          <p className={styles.detailMail}>{m.email}</p>
          <p className={styles.detailMeta}>
            {live ? (
              <span className={styles.liveNow}>
                <span className={styles.pulse} aria-hidden="true" />
                {tu.watching(live.title, live.device)}
              </span>
            ) : (
              <>
                {m.disabled ? tu.disabledAccount : tu.seenOn(m.lastSeen.toLowerCase(), m.device)}
              </>
            )}
          </p>
        </div>
        <Segmented
          label={tu.role}
          value={m.role}
          onChange={(r: Role) => {
            if (lastAdmin && r !== 'admin') return
            if (server && r === 'admin' && m.role !== 'admin') return setPromoting(true)
            setPromoting(false)
            set({ role: r, ...(r === 'child' ? { maxRating: '10' as Rating, remote: false } : {}) })
          }}
          options={(['admin', 'adult', 'child'] as Role[]).map((r) => ({ id: r, label: roleLabel[r] }))}
        />
      </header>
      {locked ? <p className={styles.note}>{tu.ownerOnly}</p> : lastAdmin && <p className={styles.note}>{tu.lastAdmin}</p>}
      {server && promoting && m.role !== 'admin' && (
        <PasswordAsk why={tu.promoteAsk(m.name)} action={tu.promote} onCancel={() => setPromoting(false)} run={(password) => server.promote(m.id, password).then(() => setPromoting(false))} />
      )}

      <Block icon={Clapperboard} title={tu.libraries} hint={tu.librariesHint}>
        <div className={styles.libs}>
          {libs.length === 0 && <p className={styles.note}>{tu.noLibraries}</p>}
          {libs.map((l) => {
            const Icon = libIcon[l.kind] ?? Clapperboard
            const on = m.libraries.includes(l.id)
            return (
              <button
                key={l.id}
                className={styles.lib}
                aria-pressed={on}
                onClick={() => set({ libraries: on ? m.libraries.filter((x) => x !== l.id) : [...m.libraries, l.id] })}
              >
                <Icon size={16} aria-hidden="true" />
                {l.name}
                <span className={styles.libCheck} aria-hidden="true">
                  <Check size={12} strokeWidth={3} />
                </span>
              </button>
            )
          })}
        </div>
      </Block>

      <Block icon={Shield} title={tu.parental} hint={tu.parentalHint}>
        <Segmented
          label={tu.ageLimit}
          value={m.maxRating}
          onChange={(r: Rating) => set({ maxRating: r })}
          // A child always keeps a limit: the server refuses none for one.
          options={(['all', '10', '12', '16', 'none'] as Rating[]).filter((r) => r !== 'none' || m.role !== 'child').map((r) => ({ id: r, label: ratingLabel[r] }))}
        />
        {server && m.liveTv !== undefined && (
          <div className={styles.row}>
            <span>
              {tu.liveTv}
              <small className={styles.rowHint}>{tu.liveTvHint}</small>
            </span>
            <Switch hue="var(--hue)" label={tu.liveTv} checked={m.liveTv} onChange={(v) => set({ liveTv: v })} />
          </div>
        )}
      </Block>

      <Block icon={Globe} title={tu.away} hint={tu.awayHint}>
        <div className={styles.row}>
          <span>{tu.allowRemote}</span>
          <Switch hue="var(--hue)" label={tu.allowRemote} checked={m.remote} onChange={(v) => set({ remote: v })} />
        </div>
        <div className={styles.row} data-off={!m.remote || undefined}>
          <span>{tu.maxQuality}</span>
          <select className={styles.select} aria-label={tu.maxQuality} value={m.remoteQuality} disabled={!m.remote} onChange={(e) => set({ remoteQuality: e.target.value as Member['remoteQuality'] })}>
            {Object.entries(qualityLabel()).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </select>
        </div>
      </Block>

      <Block icon={FolderLock} title={tu.privateSpace} hint={tu.privateHint}>
        <div className={styles.row}>
          <span>{tu.allowance}</span>
          <select className={styles.select} aria-label={tu.allowance} value={m.quotaGb} onChange={(e) => set({ quotaGb: Number(e.target.value) })}>
            {/* 0: no private space (the server's default); a value outside the list still shows as itself. */}
            {[...new Set([0, 20, 50, 100, 200, 500, 1000, m.quotaGb])].sort((x, y) => x - y).map((q) => (
              <option key={q} value={q}>
                {q === 0 ? t.common.none : q >= 1000 ? `${q / 1000} ${t.units.bytes[4]}` : `${q} ${t.units.bytes[3]}`}
              </option>
            ))}
          </select>
        </div>
      </Block>

      <Block icon={Lock} title={tu.signIn} hint={tu.signInHint}>
        <div className={styles.row}>
          <span>{tu.allowQuickCode}</span>
          <Switch hue="var(--hue)" label={tu.allowQuickCode} checked={m.quickCodeAllowed} onChange={(v) => set({ quickCodeAllowed: v, ...(v ? {} : { pin: false }) })} />
        </div>
        <div className={styles.row}>
          <span>{tu.allowDownloads}</span>
          <Switch hue="var(--hue)" label={tu.allowDownloads} checked={m.downloads} onChange={(v) => set({ downloads: v })} />
        </div>
        {server && m.offline !== undefined && (
          <div className={styles.row}>
            <span>
              {tu.allowOffline}
              <small className={styles.rowHint}>{tu.offlineHint}</small>
            </span>
            <Switch hue="var(--hue)" label={tu.allowOffline} checked={m.offline} onChange={(v) => set({ offline: v })} />
          </div>
        )}
      </Block>

      {!locked && reset}

      {server && m.id !== me.id && m.secondFactor !== undefined && !locked && (
        <Block icon={ShieldCheck} title={tu.secondFactor} hint={m.secondFactor ? tu.secondFactorOn : tu.secondFactorOff}>
          {m.secondFactor &&
            (confirmFactor ? (
              <div className={styles.factorConfirm}>
                <span>{tu.secondFactorConfirm(m.name)}</span>
                <Button
                  variant="danger" size="sm"
                  onClick={() => {
                    server.removeSecondFactor(m.id)
                    setConfirmFactor(false)
                  }}
                >
                  {tu.secondFactorRemove}
                </Button>
                <Button variant="secondary" size="sm" onClick={() => setConfirmFactor(false)}>
                  {t.common.cancel}
                </Button>
              </div>
            ) : (
              <Button variant="secondary" size="sm" onClick={() => setConfirmFactor(true)}>
                {tu.secondFactorRemove}
              </Button>
            ))}
        </Block>
      )}

      <p className={styles.privacy}>
        <EyeOff size={14} aria-hidden="true" />
        {tu.privacy(m.name)}
      </p>

      {server && m.id !== me.id && !lastAdmin && !locked && (
        <div className={styles.danger}>
          {m.disabled ? (
            <>
              <span>{tu.disabledNote}</span>
              <Button variant="secondary" size="sm" onClick={() => server.setDisabled(m.id, false)}>
                <Power size={15} aria-hidden="true" />
                {tu.reactivate}
              </Button>
            </>
          ) : confirm ? (
            <>
              <span>{tu.disableConfirm(m.name)}</span>
              <Button
                variant="danger" size="sm"
                onClick={() => {
                  server.setDisabled(m.id, true)
                  setConfirm(false)
                }}
              >
                {tu.disable}
              </Button>
              <Button variant="secondary" size="sm" onClick={() => setConfirm(false)}>
                {t.common.cancel}
              </Button>
            </>
          ) : (
            <button className={styles.ghostDanger} onClick={() => setConfirm(true)}>
              <Power size={15} aria-hidden="true" />
              {tu.disableAsk}
            </button>
          )}
        </div>
      )}

      {!server && m.id !== me.id && !lastAdmin && (
        <div className={styles.danger}>
          {confirm ? (
            <>
              <span>{tu.deleteConfirm(m.name)}</span>
              <Button variant="danger" size="sm" onClick={() => removeMember(m.id)}>
                {t.common.delete}
              </Button>
              <Button variant="secondary" size="sm" onClick={() => setConfirm(false)}>
                {t.common.cancel}
              </Button>
            </>
          ) : (
            <button className={styles.ghostDanger} onClick={() => setConfirm(true)}>
              <Trash2 size={15} aria-hidden="true" />
              {tu.deleteAsk}
            </button>
          )}
        </div>
      )}
      </fieldset>
      {/* A code for another administrator who forgot their password: any administrator gives one, but the
          owner's account takes one from the owner only (ADR 0056). */}
      {locked && reset}
    </div>
  )
}

function InviteForm({ from, server, onDone, onCreated }: { from: string; server: AdminAccounts | null; onDone: () => void; onCreated?: (link: string) => void }) {
  const [label, setLabel] = useState('')
  const [role, setRole] = useState<Role>('adult')
  const tu = t.manage.users
  return (
    <form
      className={styles.inviteForm}
      onSubmit={(e) => {
        e.preventDefault()
        if (!label.trim()) return
        if (server) {
          server.invite(label.trim(), role).then(
            (link) => {
              onCreated?.(link)
              onDone()
            },
            () => {},
          )
          return
        }
        addInvite(label.trim(), role, from)
        onDone()
      }}
    >
      <input autoFocus className={styles.input} placeholder={tu.invitePlaceholder} value={label} onChange={(e) => setLabel(e.target.value)} aria-label={tu.invitePlaceholder} />
      <Segmented
        label={tu.role}
        value={role}
        onChange={setRole}
        options={(['adult', 'child'] as Role[]).map((r) => ({ id: r, label: roleLabel[r] }))}
      />
      <Button type="submit" size="sm" disabled={!label.trim()}>
        {tu.createLink}
      </Button>
      <button type="button" className={styles.iconBtn} onClick={onDone} aria-label={t.common.close}>
        <X size={16} />
      </button>
    </form>
  )
}

export function UsersPage() {
  const demo = useHousehold()
  const server = useAdminAccounts()
  const { members, invites } = server ?? demo
  const me = useCurrentMember()
  const [params, setParams] = useSearchParams()
  const [inviting, setInviting] = useState(false)
  const [copied, setCopied] = useState<string | null>(null)
  // The welcome module (ADR 0040): invitations to share, and what each newcomer measured.
  const welcome = useWelcome()
  const checks = useWelcomeChecks()
  const [sharing, setSharing] = useState<string | null>(null)
  const speedOf = (id: string) => {
    const c = checks.get(id)
    if (!c) return null
    const tw = welcomeText()
    return (
      <span className={styles.speed} title={formatRelative(c.at)}>
        <Gauge size={12} aria-hidden="true" />
        {tw.speedOf(formatBitrate(c.down_bps), c.network === 'remote' ? tw.remote : tw.local)}
      </span>
    )
  }
  const selected = members.find((m) => m.id === params.get('u')) ?? members[0]
  const admins = members.filter((m) => m.role === 'admin').length
  const tu = t.manage.users

  const copy = (id: string, link: string) => {
    void navigator.clipboard?.writeText(link)
    setCopied(id)
    window.setTimeout(() => setCopied(null), 1600)
  }

  return (
    <>
      <PageHeader
        title={tu.title}
        description={tu.summary(members.length, invites.length)}
        actions={
          <Button icon={<UserPlus size={16} />} onClick={() => setInviting(true)}>
            {tu.inviteSomeone}
          </Button>
        }
      />

      {server?.error && (
        <p className={styles.error} role="alert">
          {server.error}
        </p>
      )}
      <div className={styles.layout}>
        <div className={styles.side}>
          <ul className={styles.members} aria-label={tu.accounts}>
            {members.map((m, i) => {
              const live = server ? undefined : sessions.find((s) => s.user === m.name)
              return (
                <li key={m.id} style={{ '--i': i, '--hue': m.hue } as CSSProperties} data-disabled={m.disabled || undefined}>
                  <button
                    className={styles.member}
                    aria-current={m.id === selected.id || undefined}
                    onClick={() => setParams({ u: m.id }, { replace: true, preventScrollReset: true })}
                  >
                    <Avatar m={m} size={44} />
                    <span className={styles.memberText}>
                      <span className={styles.memberName}>
                        {m.name}
                        {m.pin && <Lock size={12} className={styles.lock} aria-label={tu.pinProtected} />}
                      </span>
                      <span className={styles.memberMeta}>
                        {m.disabled ? (
                          tu.disabled
                        ) : live ? (
                          <span className={styles.liveNow}>
                            <span className={styles.pulse} aria-hidden="true" />
                            {tu.playing}
                          </span>
                        ) : (
                          tu.seen(m.lastSeen.toLowerCase())
                        )}
                        {' · '}
                        {tu.libraryCount(m.libraries.length)}
                      </span>
                      {speedOf(m.id)}
                    </span>
                    <span className={styles.role} data-role={m.role}>
                      {roleLabel[m.role]}
                    </span>
                  </button>
                </li>
              )
            })}
          </ul>

          <section className={styles.invites} aria-labelledby="invites">
            <header className={styles.invitesHead}>
              <h2 id="invites">{tu.invitations}</h2>
              {!inviting && (
                <button className={styles.linkBtn} onClick={() => setInviting(true)}>
                  <Mail size={14} aria-hidden="true" />
                  {tu.newInvite}
                </button>
              )}
            </header>
            {inviting && <InviteForm from={me.name} server={server} onDone={() => setInviting(false)} onCreated={welcome ? setSharing : undefined} />}
            {invites.length === 0 && !inviting && <p className={styles.empty}>{tu.noInvites}</p>}
            {(inviting || invites.length > 0) && !welcome?.public_url && isHomeAddress(window.location.hostname) && (
              // No public address known: links are built on this page's, which only works at home.
              <p className={styles.homeOnly}>{tu.inviteHomeOnly}</p>
            )}
            <ul className={styles.inviteList}>
              {invites.map((iv) => {
                const ivLink = server ? server.links[iv.id] : inviteLink(iv.code)
                return (
                  <Fragment key={iv.id}>
                    <li className={styles.invite}>
                      <span className={styles.inviteIcon} aria-hidden="true">
                        <Mail size={16} />
                      </span>
                      <span className={styles.memberText}>
                        <span className={styles.memberName}>{iv.label}</span>
                        <span className={styles.memberMeta}>
                          {[roleLabel[iv.role], iv.sent, iv.expires].filter(Boolean).join(' · ').toLowerCase()}
                        </span>
                      </span>
                      {(() => {
                        // The server shows an invitation's link once, when it is created.
                        const link = server ? server.links[iv.id] : inviteLink(iv.code)
                        return link ? (
                          <>
                            {welcome && (
                              <button className={styles.copy} aria-expanded={sharing === link} onClick={() => setSharing((s) => (s === link ? null : link))}>
                                <Share2 size={14} aria-hidden="true" />
                                {welcomeText().share}
                              </button>
                            )}
                            <button className={styles.copy} data-done={copied === iv.id || undefined} onClick={() => copy(iv.id, welcome ? onPublic(link, welcome) : link)}>
                              {copied === iv.id ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
                              {copied === iv.id ? t.common.copied : tu.copyLink}
                            </button>
                          </>
                        ) : (
                          <span className={styles.linkGone} title={tu.linkGoneHint}>
                            {tu.linkGone}
                          </span>
                        )
                      })()}
                      <button className={styles.iconBtn} onClick={() => (server ? server.revoke(iv.id) : revokeInvite(iv.id))} aria-label={tu.revoke(iv.label)}>
                        <X size={15} />
                      </button>
                    </li>
                    {welcome && ivLink && sharing === ivLink && (
                      <li className={styles.shareRow}>
                        <InviteShare link={ivLink} from={me.name} info={welcome} />
                      </li>
                    )}
                  </Fragment>
                )
              })}
            </ul>
          </section>
        </div>

        {selected && <Detail key={selected.id} m={selected} me={me} admins={admins} server={server} locked={!!server && lockedFor(selected, me.id, members)} />}
      </div>
    </>
  )
}
